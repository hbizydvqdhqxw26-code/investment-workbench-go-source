"""Repeatable daily acquisition. Publish each validated day with one atomic manifest pointer."""
from __future__ import annotations

import argparse
from datetime import date, datetime, timedelta
import json
from pathlib import Path
import time
import uuid

from acquire import ROOT, TZ, Provider, acquire, archive_universe, exclusive, load, save, digest, now, local_symbol
from reconcile import reconcile
from published_inputs import verify_publication


def date_range(first, last):
    d, end = date.fromisoformat(first), date.fromisoformat(last)
    while d <= end:
        yield d.isoformat()
        d += timedelta(days=1)


def stage_state(index, day, state):
    if index['days'].get(day, {}).get('status') == 'published':
        index.setdefault('attempts', {})[day] = state
    else:
        index['days'][day] = state


def update(root, start, through, universe, calendar, calendar_evidence, force=False):
    """Staged files are invisible to consumers until a completed day pointer is published."""
    root = Path(root)
    clock = datetime.now(TZ)
    if through > clock.date().isoformat():
        raise ValueError('Future daily update is not allowed')
    if through == clock.date().isoformat() and clock.strftime('%H:%M') < '15:40':
        raise ValueError('Current-day update opens at 15:40 Asia/Shanghai')
    with exclusive(root):
        index_path = root/'manifest.json'
        index = load(index_path) if index_path.exists() else {'schema_version': 1, 'source': 'tickflow', 'start': start, 'days': {}}
        first = min(index['start'], start)
        index['start'] = first
        for day in date_range(first, through):
            prior = index['days'].get(day)
            pending = index.get('attempts', {}).get(day)
            work_state = pending or prior
            if prior and prior['status'] == 'published' and not force and not pending:
                # No writes or network request on a repeated published day.
                verify_publication(root, prior)
                continue
            if day not in calendar:
                # Calendar is observational: an absent weekday is not asserted to be a holiday.
                reason = 'weekend' if date.fromisoformat(day).weekday() >= 5 else 'unobserved_calendar_weekday'
                value = {'status': 'calendar_unavailable', 'reason': reason, 'calendar_evidence': calendar_evidence}
                if work_state and work_state.get('attempt') and work_state['status'] != 'published':
                    value['attempt'] = work_state['attempt']
                if work_state != value:
                    stage_state(index, day, value); save(index_path, index)
                continue
            attempt = root/'_staging'/day
            repair_missing=bool(not force and work_state and (work_state.get('repair_missing') or
                                (work_state.get('status')=='validation_failed' and work_state.get('comparison',{}).get('passed')
                                 and work_state.get('omitted_response_count'))))
            if repair_missing:
                attempt=root/work_state['attempt']
                if (attempt/'published.json').exists(): raise ValueError('Cannot repair a published immutable attempt')
            elif work_state and work_state.get('attempt') and work_state['status'] not in ('published', 'validation_failed'):
                attempt = root/work_state['attempt']
            elif force or (work_state and work_state['status'] == 'validation_failed') or (attempt/'published.json').exists():
                attempt = root/'_staging'/f'{day}-{uuid.uuid4().hex[:10]}'
            plan = attempt/'5m'/'plan.json'
            if plan.exists():
                frozen=load(plan)['universe']
            else:
                frozen={**universe,'members':[r for r in universe['members'] if not r.get('listing_date') or r['listing_date']<=day],
                        'excluded_before_listing':[r['symbol'] for r in universe['members'] if r.get('listing_date') and r['listing_date']>day]}
            rec = {'status': 'running', 'attempt': attempt.relative_to(root).as_posix(), 'calendar_evidence': calendar_evidence,
                   'repair_missing':repair_missing, 'symbols_requested':len(frozen['members']),
                   'rows_5m':None, 'rows_1d':None}
            if prior and prior['status'] == 'published':
                rec['previous_publication'] = prior
            stage_state(index, day, rec); save(index_path, index)
            try:
                # Separate request checkpoints permit retry without publishing a partial day.
                m = acquire(attempt/'5m', frozen, day, day, '5m', factors=True,retry_omitted=repair_missing)
                rec['rows_5m']=m['rows']
                d = acquire(attempt/'1d', frozen, day, day, '1d', factors=False,retry_omitted=repair_missing)
                rec['rows_1d']=d['rows']
                comparison = reconcile(attempt/'5m', attempt/'1d', attempt/'validation')
                # Factor availability controls reference-price facts, independently of raw OHLCV completeness.
                factor_missing=sorted({s for r in m['requests'] if r['kind']=='factors' for s in r.get('missing_response_symbols',[])})
                factor_invalid=[v for r in m['requests'] if r['kind']=='factors' for v in r.get('invalid_factor_events',[])]
                gaps={period:{key:sorted({s for r in manifest['requests'] if r['kind']=='bars'
                                          for s in r['quality'][key]})
                              for key in ('missing_response_symbols','empty_symbols')}
                      for period,manifest in (('5m',m),('1d',d))}
                omitted=sum(len(g['missing_response_symbols']) for g in gaps.values())
                capture={'symbols_requested':len(frozen['members']),
                         'symbols_with_bars':comparison['daily_symbol_days'],
                         'rows_5m':m['rows'],'rows_1d':d['rows'],'bar_response_gaps':gaps,
                         'absent_both_periods':sorted(set(gaps['5m']['empty_symbols']) & set(gaps['1d']['empty_symbols'])),
                         'absence_reason':'no source bars; suspension/listing/delisting not independently established',
                         'factor_quality':{'status':'partial' if factor_missing or factor_invalid else 'response_complete',
                                           'invalid_events':factor_invalid,'missing_symbols':factor_missing,'missing_count':len(factor_missing),
                                           'reason':'missing keys remain unknown; factor-dependent facts require separately valid reference prices'}}
                rec.update(capture)
                if omitted or not comparison['passed']:
                    rec.update({'status': 'validation_failed', 'reason': 'omitted_response_or_daily_5m_mismatch',
                                'comparison': comparison, 'omitted_response_count': omitted,
                                'repair_missing':bool(comparison['passed'] and omitted),'retry_on_next_run': True})
                    stage_state(index, day, rec); save(index_path, index)
                    continue
                pub = {'status': 'published', 'source': 'tickflow', 'date': day, 'published_at': now(),
                       **capture,
                       'publication_scope':'completed raw daily and 5m prices/quantities; not certification of adjustment factors or historical universe',
                       'comparison': comparison,
                       'files': [{'path': str((attempt/period/'manifest.json').relative_to(root).as_posix()),
                                  'sha256': digest(attempt/period/'manifest.json')} for period in ['5m','1d']],
                       'attempt': attempt.relative_to(root).as_posix(), 'calendar_evidence': calendar_evidence}
                save(attempt/'published.json', pub)
                # Only this atomic replacement makes both completed periods visible together.
                index['days'][day] = pub
                index.get('attempts', {}).pop(day, None)
                save(index_path, index)
                print(json.dumps({'date': day, 'status': 'published', 'symbols': pub['symbols_with_bars'],
                                  'unavailable_symbols': len(pub['absent_both_periods'])}), flush=True)
            except Exception as exc:
                rec.update({'status': 'failed', 'error_type': type(exc).__name__})
                stage_state(index, day, rec); save(index_path, index)
                raise
        return index


def refresh_universe(root, db):
    """Acquire current stock identities, not quote values; retain the exact metadata response."""
    provider = Provider()
    raw = []
    try:
        for exchange in ['SH','SZ','BJ']:
            time.sleep(max(0, 2.1-(time.monotonic()-provider.last)))
            provider.last = time.monotonic()
            try:
                values = provider.client.exchanges.get_instruments(exchange, instrument_type='stock')
            except Exception as exc:
                raise RuntimeError('Stock identity request failed: '+type(exc).__name__) from None
            if not isinstance(values,list) or not values:
                raise ValueError('Empty exchange stock identity response')
            raw += values
        time.sleep(max(0, 2.1-(time.monotonic()-provider.last)))
        try:
            pool=provider.client.universes.get('CN_Equity_A')
        except Exception as exc:
            raise RuntimeError('Current A-share universe request failed: '+type(exc).__name__) from None
        symbols=pool.get('symbols')
        if not isinstance(symbols,list) or not symbols or len(set(symbols))!=len(symbols) or pool.get('symbol_count')!=len(symbols):
            raise ValueError('Current A-share universe count or identities invalid')
        active=set(symbols)
    finally:
        provider.client.close()
    members = []
    excluded = []
    for r in raw:
        s = r.get('symbol','')
        # A-share membership comes from the provider's named pool, including newer code ranges.
        if s not in active:
            excluded.append(s); continue
        members.append({'symbol': local_symbol(s), 'tickflow_symbol': s, 'name': r.get('name'),
                        'listing_date': r.get('listing_date') or r.get('ext',{}).get('listing_date')})
    if len({r['symbol'] for r in members}) != len(members):
        raise ValueError('Duplicate current universe identities')
    baseline = archive_universe(db)
    missing_metadata=sorted(active-{r['tickflow_symbol'] for r in members})
    stamp = datetime.now(TZ).strftime('%Y%m%dT%H%M%S')+'-'+uuid.uuid4().hex[:8]
    path = Path(root)/'_universe'/f'{stamp}.json'
    save(path, {'source': 'tickflow exchanges stock metadata and CN_Equity_A', 'fetched_at': now(),
                'data': raw, 'active_pool':pool, 'excluded': excluded,'missing_matching_metadata':missing_metadata,
                'removed_since_archive':sorted({r['tickflow_symbol'] for r in baseline['members']}-active),
                'added_since_archive':sorted(active-{r['tickflow_symbol'] for r in baseline['members']})})
    if missing_metadata:
        raise ValueError('Current universe lacks matching A-share exchange metadata: '+','.join(missing_metadata[:20])+'; evidence='+path.as_posix())
    return {'source': 'tickflow exchanges stock metadata intersect CN_Equity_A', 'date': datetime.now(TZ).date().isoformat(),
            'scope': 'currently returned A-share identities; no historical membership assertion',
            'members': sorted(members,key=lambda r:r['symbol']), 'calendar': baseline['calendar'],
            'calendar_source': baseline['calendar_source'], 'metadata_path': path.as_posix(), 'metadata_sha256': digest(path)}


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--root', default=str(ROOT/'replay/data/daily-updates'))
    ap.add_argument('--db', default=str(ROOT/'market_archive/market.sqlite'))
    ap.add_argument('--start', help='First date to manage; retained for automatic catch-up on later runs')
    ap.add_argument('--through', default=datetime.now(TZ).date().isoformat())
    ap.add_argument('--calendar-from', help='Use an acquired daily dataset calendar; default fetches Shanghai index daily dates')
    ap.add_argument('--universe-from', help='Use a frozen dataset universe for historical acceptance runs; default refreshes current metadata')
    ap.add_argument('--force', action='store_true')
    args = ap.parse_args()
    index_path = Path(args.root)/'manifest.json'
    index = load(index_path) if index_path.exists() else None
    start = min(args.start or args.through, index['start']) if index else (args.start or args.through)
    clock = datetime.now(TZ)
    if args.through > clock.date().isoformat() or (args.through == clock.date().isoformat() and clock.strftime('%H:%M') < '15:40'):
        raise ValueError('Daily update requires a completed day and runs after 15:40')
    if index and not args.force and all((index['days'].get(d,{}).get('status') == 'published' and d not in index.get('attempts', {}))
                                        or date.fromisoformat(d).weekday() >= 5 for d in date_range(start,args.through)):
        for d in date_range(start,args.through):
            if index['days'].get(d,{}).get('status') == 'published':
                verify_publication(args.root,index['days'][d])
        print(json.dumps({'status': 'unchanged', 'network_requests': 0})); return
    if not args.calendar_from:
        args.calendar_from = str(Path(args.root)/'_calendar'/uuid.uuid4().hex)
        calendar_universe = {'members': [{'symbol':'sh000001', 'tickflow_symbol':'000001.SH', 'name':'上证指数'}],
                             'calendar': [], 'source':'exchange index dates used only as calendar evidence'}
        acquire(args.calendar_from,calendar_universe,start,args.through,'1d',factors=False)
        time.sleep(2.1)
    calendar_manifest = load(Path(args.calendar_from)/'manifest.json')
    if calendar_manifest['status'] != 'acquired' or calendar_manifest['period'] != '1d':
        raise ValueError('Calendar requires a completed daily dataset')
    calendar = sorted({d for r in calendar_manifest['requests'] if r['kind']=='bars' for d in r['coverage']['trading_dates']})
    evidence = {'path': str(Path(args.calendar_from)/'manifest.json'), 'sha256': digest(Path(args.calendar_from)/'manifest.json'),
                'basis': 'observed daily bar dates; absent weekdays remain unknown'}
    universe = load(Path(args.universe_from)/'plan.json')['universe'] if args.universe_from else refresh_universe(args.root,args.db)
    result = update(args.root,start,args.through,universe,calendar,evidence,args.force)
    print(json.dumps({'statuses': {k:v['status'] for k,v in result['days'].items()},
                      'attempt_statuses':{k:v['status'] for k,v in result.get('attempts',{}).items()}}, ensure_ascii=False))
    for day in date_range(start,args.through):
        state=result.get('attempts',{}).get(day) or result['days'].get(day,{})
        if state.get('status')=='published': continue
        if state.get('status')=='calendar_unavailable' and state.get('reason')=='weekend': continue
        return 2
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
