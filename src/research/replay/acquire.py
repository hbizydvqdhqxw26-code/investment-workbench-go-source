"""TickFlow historical bars: immutable request evidence and resumable Parquet shards."""
from __future__ import annotations

import argparse
import calendar
from collections import Counter
from datetime import date, datetime, timedelta, timezone
import gzip
import hashlib
import importlib.metadata
import json
import math
import os
from pathlib import Path
import re
import sqlite3
import subprocess
import sys
import time
import uuid
from contextlib import contextmanager

ROOT = Path(__file__).resolve().parents[1]
TZ = timezone(timedelta(hours=8))
FIELDS = ('timestamp', 'open', 'high', 'low', 'close', 'volume', 'amount')
CLOCKS = [f'{m // 60:02d}:{m % 60:02d}' for a, b in [(575, 690), (785, 900)] for m in range(a, b + 1, 5)]
SCHEMA_VERSION = 1


def now():
    return datetime.now(TZ).isoformat()


def digest(path):
    with Path(path).open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def save(path, value):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    temp = path.with_name(path.name + f'.tmp-{os.getpid()}')
    temp.write_text(json.dumps(value, ensure_ascii=False, indent=2, allow_nan=False) + '\n', encoding='utf-8')
    # Windows readers/indexers may briefly deny replacement of an open destination.
    for attempt in range(6):
        try:
            os.replace(temp, path)
            break
        except PermissionError:
            if attempt == 5:
                raise
            time.sleep(0.1 * (attempt + 1))


def load(path):
    return json.loads(Path(path).read_text(encoding='utf-8'))


def read_manifest(root, *, expected_hash=None):
    root = Path(root)
    if expected_hash is None:
        manifest = load(root/'manifest.json')
    else:
        raw = (root/'manifest.json').read_bytes()
        if hashlib.sha256(raw).hexdigest() != expected_hash:
            raise ValueError(f'Changed dataset manifest: {root.name}')
        manifest = json.loads(raw)
    plan = load(root/'plan.json')
    if manifest['status'] != 'acquired':
        raise ValueError('Historical acquisition is incomplete')
    return manifest, plan


@contextmanager
def readonly(db):
    c = sqlite3.connect(Path(db).resolve().as_uri() + '?mode=ro', uri=True)
    try:
        c.row_factory = sqlite3.Row
        c.execute('PRAGMA query_only=ON')
        c.execute('BEGIN')
        yield c
    finally:
        c.close()


def tf_symbol(symbol):
    if not re.fullmatch(r'(sh|sz|bj)[0-9]{6}', symbol):
        raise ValueError('Invalid archive symbol: ' + symbol)
    return symbol[2:] + '.' + symbol[:2].upper()


def local_symbol(symbol):
    if not re.fullmatch(r'[0-9]{6}\.(SH|SZ|BJ)', symbol):
        raise ValueError('Invalid TickFlow symbol: ' + symbol)
    return symbol[-2:].lower() + symbol[:6]


def archive_universe(db, sample=False):
    with readonly(db) as c:
        day = c.execute('SELECT max(date) FROM market_members').fetchone()[0]
        rows = [dict(r) for r in c.execute('SELECT DISTINCT m.symbol, i.name FROM market_members m '
                'JOIN instruments i ON i.symbol=m.symbol WHERE m.date=? AND i.kind=\'stock\' ORDER BY m.symbol', (day,))]
        if sample:
            rank = c.execute("SELECT symbol,count(DISTINCT date) n FROM minutes WHERE date BETWEEN '2026-10-01' AND '2026-10-31' GROUP BY symbol ORDER BY n DESC,symbol").fetchall()
            allowed = {r['symbol'] for r in rows}
            selected = {r['symbol'] for prefix in ['bj', 'sh60', 'sh68', 'sz00', 'sz30']
                        for r in [r for r in rank if r['symbol'] in allowed and r['symbol'].startswith(prefix)][:4]}
            rows = [r for r in rows if r['symbol'] in selected]
            if len(rows) != 20:
                raise ValueError('The stratified smoke universe must have 20 stocks')
        dates = [r[0] for r in c.execute('SELECT DISTINCT date FROM daily_bars ORDER BY date')]
    return {'source': 'market_members identity only, latest date; instruments.kind=stock', 'date': day,
            'scope': 'latest-observed stocks; historical delisted universe not guaranteed',
            'members': [{**r, 'tickflow_symbol': tf_symbol(r['symbol'])} for r in rows],
            'calendar_source': 'daily_bars distinct dates, observational calendar', 'calendar': dates}


def windows(start, end, period):
    cursor, last = date.fromisoformat(start), date.fromisoformat(end)
    while cursor <= last:
        if period == '5m':
            month = ((cursor.month - 1) // 3 + 1) * 3
            stop = date(cursor.year, month, calendar.monthrange(cursor.year, month)[1])
        else:
            stop = date(cursor.year, 12, 31)
        stop = min(stop, last)
        yield cursor.isoformat(), stop.isoformat()
        cursor = stop + timedelta(days=1)


def ms(day, end=False):
    value = datetime.combine(date.fromisoformat(day), datetime.min.time(), TZ)
    if end:
        value += timedelta(days=1, milliseconds=-1)
    return int(value.timestamp() * 1000)


class Provider:
    _last_request = 0.0

    @property
    def last(self):
        return Provider._last_request

    @last.setter
    def last(self,value):
        Provider._last_request=value

    def __init__(self):
        # The existing SDK is MIT licensed; reuse it without changing either environment.
        try:
            from tickflow import TickFlow
        except ImportError:
            sys.path.append(str(ROOT / 'tmp/tickflow-probe/.venv/Lib/site-packages'))
            from tickflow import TickFlow
        key_result = subprocess.run([sys.executable, '-X', 'utf8', str(ROOT / 'tools/api_keys.py'), 'get', 'tickflow'],
                                    cwd=ROOT, capture_output=True)
        if key_result.returncode:
            raise RuntimeError('Credential lookup failed; secret output suppressed')
        key = key_result.stdout.decode('utf-8').rstrip('\r\n')
        if not key:
            raise RuntimeError('Credential lookup returned empty')
        self.client = TickFlow(api_key=key, base_url='https://api.tickflow.org', timeout=120, max_retries=0,
                               default_headers={'Accept-Encoding': 'gzip'})
        self.version = importlib.metadata.version('tickflow')

    def call(self, kind, symbols, params):
        if not 1 <= len(symbols) <= 100:
            raise ValueError('Each request must contain 1..100 symbols')
        for attempt in range(4):
            time.sleep(max(0, 2.1 - (time.monotonic() - self.last)))
            self.last = time.monotonic()
            try:
                if kind == 'factors':
                    return self.client.klines.ex_factors(symbols)
                if kind == 'single':
                    return self.client.klines.get(symbols[0],**params)
                return self.client.klines.batch(symbols, batch_size=100, max_workers=1, **params)
            except Exception as e:
                # Exception bodies/URLs may contain credentials; persist only class and HTTP status.
                status = getattr(e, 'status_code', None)
                safe = f'{type(e).__name__} HTTP={status}'
                if status in (400, 401, 403, 404) or attempt == 3:
                    raise RuntimeError('TickFlow request failed: ' + safe) from None
                print(json.dumps({'retry': attempt + 1, 'error': safe}), flush=True)
                time.sleep(min(30, 3 * 2 ** attempt))
        raise AssertionError('Retry loop exhausted')


def factor_issues(events):
    issues=[]
    for i,event in enumerate(events):
        if not isinstance(event,dict):
            issues.append({'index':i,'reason':'invalid_event_structure'});continue
        timestamp=event.get('timestamp');factor=event.get('ex_factor')
        try:
            if isinstance(timestamp,bool) or not isinstance(timestamp,(int,float)) or not math.isfinite(timestamp): raise ValueError()
            datetime.fromtimestamp(timestamp/1000,TZ)
        except (ValueError,OverflowError,OSError):
            issues.append({'index':i,'reason':'invalid_timestamp'})
        if isinstance(factor,bool) or not isinstance(factor,(int,float)) or not math.isfinite(factor) or factor<=0:
            issues.append({'index':i,'reason':'invalid_factor_value'})
    return issues


def normalize(payload, symbols, start, end, period, fetched_at, request_id):
    import pandas as pd
    if not isinstance(payload, dict) or set(payload) - set(symbols):
        raise ValueError('Unexpected response symbols or structure')
    frames, empty, missing_keys, issues = [], [], [], []
    for symbol in symbols:
        if symbol not in payload:
            missing_keys.append(symbol)
            continue
        block = payload[symbol]
        if block == {} or block is None:
            empty.append(symbol)
            continue
        if not isinstance(block, dict) or any(k not in block for k in FIELDS):
            raise ValueError('Missing column: ' + symbol)
        if any(not isinstance(block[k], list) for k in FIELDS):
            raise ValueError('Column is not an array: ' + symbol)
        n = len(block['timestamp'])
        if any(len(block[k]) != n for k in FIELDS):
            raise ValueError('Unequal column lengths: ' + symbol)
        if n >= 5000:
            raise ValueError('Potential count truncation: ' + symbol)
        if not n:
            empty.append(symbol)
            continue
        for key in FIELDS:
            for v in block[key]:
                if v is not None and (isinstance(v, bool) or not isinstance(v, (int, float)) or not math.isfinite(v)):
                    raise ValueError('Nonfinite or nonnumeric value: ' + symbol + '/' + key)
        if any(v is None or int(v) != v for v in block['timestamp']):
            raise ValueError('Invalid timestamp: ' + symbol)
        frame = pd.DataFrame({k: block[k] for k in FIELDS})
        stamps = pd.to_datetime(frame['timestamp'], unit='ms', utc=True).dt.tz_convert('Asia/Shanghai')
        frame['date'] = stamps.dt.strftime('%Y-%m-%d')
        frame['time'] = stamps.dt.strftime('%H:%M')
        if not frame['date'].between(start, end).all():
            raise ValueError('Source returned dates outside requested window: ' + symbol)
        if frame['timestamp'].duplicated().any() or (period == '1d' and frame['date'].duplicated().any()):
            raise ValueError('Duplicate source bar: ' + symbol)
        if period == '5m' and (not frame['time'].isin(CLOCKS).all() or (stamps.dt.second != 0).any()):
            raise ValueError('Source returned bars off the 48-slot grid: ' + symbol)
        bad = (frame[list(FIELDS)].isna().any(axis=1) |
               (frame[['open', 'high', 'low', 'close']] <= 0).any(axis=1) |
               (frame['low'] > frame[['open', 'close']].min(axis=1)) |
               (frame['high'] < frame[['open', 'close']].max(axis=1)) |
               (frame['volume'] < 0) | (frame['amount'] < 0))
        for row in frame.loc[bad].to_dict('records'):
            issues.append({'symbol': symbol, 'date': row['date'], 'time': row['time'], 'reason': 'null_or_invalid_ohlcv'})
        frame['symbol'] = local_symbol(symbol)
        frame['source_symbol'] = symbol
        frame['source'] = 'tickflow'
        frame['period'] = period
        frame['adjustment'] = 'none'
        frame['volume_unit'] = 'hands'
        frame['amount_unit'] = 'yuan'
        frame['fetched_at'] = fetched_at
        frame['source_version'] = request_id
        frame['quality'] = bad.map({True: 'invalid_ohlcv', False: 'ok'})
        frames.append(frame)
    if not frames:
        return pd.DataFrame(), {'empty_symbols': empty, 'missing_response_symbols': missing_keys, 'issues': issues}
    result = pd.concat(frames, ignore_index=True).sort_values(['symbol', 'date', 'time'], kind='stable')
    result['timestamp'] = result['timestamp'].astype('int64')
    for k in FIELDS[1:]:
        result[k] = result[k].astype('float64')
    return result, {'empty_symbols': empty, 'missing_response_symbols': missing_keys, 'issues': issues}


def inspect_coverage(frame, symbols, dates, period):
    actual_dates = sorted(frame['date'].unique().tolist()) if len(frame) else []
    counts = Counter(zip(frame['source_symbol'], frame['date'])) if len(frame) else Counter()
    expected = 48 if period == '5m' else 1
    gaps = [{'symbol': s, 'date': d, 'actual_bars': counts.get((s, d), 0), 'expected_bars': expected,
             'reason': 'unknown_listing_suspension_delisting_retention_or_source_gap'}
            for s in symbols for d in sorted(set(dates) | set(actual_dates)) if counts.get((s, d), 0) != expected]
    return {'trading_dates': actual_dates, 'calendar_missing_dates': sorted(set(dates) - set(actual_dates)),
            'calendar_extra_dates': sorted(set(actual_dates) - set(dates)), 'incomplete_symbol_days': len(gaps),
            'missing_bars': sum(max(0, x['expected_bars'] - x['actual_bars']) for x in gaps), 'gaps': gaps}


def write_shards(root, frame, request_id):
    import pyarrow as pa
    import pyarrow.parquet as pq
    entries = []
    if not len(frame):
        return entries
    for month, part in frame.groupby(frame['date'].str[:7], sort=True):
        path = root / f'year={month[:4]}' / f'month={month[5:]}' / f'{request_id}.parquet'
        path.parent.mkdir(parents=True, exist_ok=True)
        temp = path.with_suffix('.parquet.tmp')
        table = pa.Table.from_pandas(part.reset_index(drop=True), preserve_index=False)
        pq.write_table(table, temp, compression='zstd', row_group_size=65536)
        if pq.ParquetFile(temp).metadata.num_rows != len(part):
            raise ValueError('Parquet row conservation failed')
        os.replace(temp, path)
        entries.append({'path': path.relative_to(root).as_posix(), 'sha256': digest(path), 'rows': len(part),
                        'symbols': part.symbol.nunique(), 'dates': sorted(part.date.unique().tolist()),
                        'month': month})
    return entries


def valid_receipt(root, receipt):
    for entry in receipt.get('files', []):
        path = root / entry['path']
        if not path.is_file() or digest(path) != entry['sha256']:
            return False
    return True


@contextmanager
def exclusive(root):
    root = Path(root)
    root.mkdir(parents=True, exist_ok=True)
    with (root / '.writer.lock').open('a+b') as handle:
        handle.seek(0)
        if os.name == 'nt':
            import msvcrt
            handle.write(b'0'); handle.flush(); handle.seek(0)
            try:
                msvcrt.locking(handle.fileno(), msvcrt.LK_NBLCK, 1)
            except OSError:
                raise RuntimeError('Another writer holds this dataset') from None
            try:
                yield
            finally:
                handle.seek(0); msvcrt.locking(handle.fileno(), msvcrt.LK_UNLCK, 1)
        else:
            import fcntl
            fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
            try:
                yield
            finally:
                fcntl.flock(handle, fcntl.LOCK_UN)


def acquire(root, universe, start, end, period, force=False, factors=True, retry_omitted=False):
    with exclusive(root):
        return _acquire(root, universe, start, end, period, force, factors, retry_omitted)


def _acquire(root, universe, start, end, period, force=False, factors=True, retry_omitted=False):
    root = Path(root)
    if start > end or period not in ('5m', '1d'):
        raise ValueError('Invalid interval or period')
    if end > datetime.now(TZ).date().isoformat():
        raise ValueError('Future acquisition is not allowed')
    if end == datetime.now(TZ).date().isoformat() and datetime.now(TZ).strftime('%H:%M') < '15:40':
        raise ValueError('Current-day acquisition opens at 15:40 Asia/Shanghai')
    root.mkdir(parents=True, exist_ok=True)
    plan = {'schema_version': SCHEMA_VERSION, 'period': period, 'adjustment': 'none', 'start': start, 'end': end,
            'universe': universe, 'batch_size': 100, 'interval_seconds': 2.1, 'count': 5000,
            'time_basis': 'bar interval end; Asia/Shanghai; historical data acquired now',
            'auction': '09:30 included in 09:35; no 13:00 bar'}
    plan_path = root / 'plan.json'
    if plan_path.exists():
        if load(plan_path) != plan:
            raise ValueError('Existing dataset has a different immutable plan; select a new output directory')
    else:
        save(plan_path, plan)
    symbols = [r['tickflow_symbol'] for r in universe['members']]
    manifest = {'plan': 'plan.json', 'plan_sha256': digest(plan_path), 'status': 'running', 'requests': [],
                'updated_at': now(), 'period': period, 'source': 'tickflow', 'adjustment': 'none'}
    provider = None
    previous_manifest = load(root / 'manifest.json') if (root / 'manifest.json').exists() else None
    work = []
    manifest['window_universe'] = []
    for lo, hi in windows(start, end, period):
        eligible = [r['tickflow_symbol'] for r in universe['members'] if not r.get('listing_date') or r['listing_date'] <= hi]
        manifest['window_universe'].append({'start': lo, 'end': hi, 'eligible_symbols': len(eligible),
                                           'before_listing_count': len(symbols)-len(eligible)})
        work += [('bars', lo, hi, i, eligible[i:i+100]) for i in range(0, len(eligible), 100)]
    if factors:
        work += [('factors', start, end, i, symbols[i:i+100]) for i in range(0, len(symbols), 100)]
    for index, (kind, lo, hi, batch, syms) in enumerate(work):
        slot = f'{kind}-{lo}-{hi}-{batch:05d}'
        checkpoint = root / '_requests' / f'{slot}.json'
        if checkpoint.exists() and not force:
            rec = load(checkpoint)
            if not valid_receipt(root, rec):
                raise ValueError('Stored evidence hash mismatch: ' + slot)
            if not (retry_omitted and kind=='bars' and rec.get('quality',{}).get('missing_response_symbols')):
                manifest['requests'].append(rec)
                continue
        if provider is None:
            provider = Provider()
        stamp = datetime.now(TZ).strftime('%Y%m%dT%H%M%S') + '-' + uuid.uuid4().hex[:8]
        request_id = slot + '-' + stamp
        params = {'period': period, 'adjust': 'none', 'start_time': ms(lo), 'end_time': ms(hi, True), 'count': 5000}
        try:
            requested_at = now()
            payload = provider.call(kind, syms, {} if kind == 'factors' else params)
            batch_payload=payload
            singles=[]
            if kind=='bars' and isinstance(payload,dict) and not set(payload)-set(syms):
                payload=dict(payload)
                for symbol in syms:
                    if symbol in payload: continue
                    began=now();single=provider.call('single',[symbol],params)
                    singles.append({'symbol':symbol,'requested_at':began,'fetched_at':now(),'response':single})
                    # Only an explicit columnar single response can resolve a missing batch key.
                    if isinstance(single,dict) and all(isinstance(single.get(k),list) for k in FIELDS):
                        payload[symbol]=single
            fetched_at = now()
            evidence = {'source': 'tickflow', 'sdk_version': provider.version, 'symbols': syms,
                        'parameters': {} if kind == 'factors' else params, 'requested_at': requested_at,
                        'fetched_at': fetched_at, 'data': payload}
            if singles:
                evidence.update(batch_response=batch_payload,single_responses=singles)
            raw_path = root / '_raw' / f'{request_id}.json.gz'
            raw_path.parent.mkdir(parents=True, exist_ok=True)
            with gzip.open(raw_path, 'wt', encoding='utf-8') as f:
                json.dump(evidence, f, ensure_ascii=False, allow_nan=False)
            rec = {'id': request_id, 'kind': kind, 'start': lo, 'end': hi, 'symbols': syms,
                   'parameters': evidence['parameters'], 'requested_at': requested_at, 'fetched_at': fetched_at,
                   'sdk_version': provider.version, 'files': [{'path': raw_path.relative_to(root).as_posix(), 'sha256': digest(raw_path)}]}
            if kind == 'bars':
                frame, quality = normalize(payload, syms, lo, hi, period, fetched_at, request_id)
                quality['batch_missing_response_symbols']=[s for s in syms if s not in batch_payload]
                quality['resolved_by_single_response']=[r['symbol'] for r in singles if r['symbol'] in payload]
                coverage = inspect_coverage(frame, syms, [d for d in universe['calendar'] if lo <= d <= hi], period)
                quality_path = root / '_quality' / f'{request_id}.json'
                save(quality_path, {**quality, **coverage})
                rec.update({'quality': {k: v for k, v in quality.items() if k != 'issues'},
                            'invalid_bars': len(quality['issues']), 'rows': len(frame),
                            'coverage': {k: v for k, v in coverage.items() if k != 'gaps'},
                            'quality_path': quality_path.relative_to(root).as_posix()})
                rec['files'] += write_shards(root, frame, request_id)
                rec['files'].append({'path': quality_path.relative_to(root).as_posix(), 'sha256': digest(quality_path)})
            else:
                if not isinstance(payload, dict) or set(payload) - set(syms):
                    raise ValueError('Unexpected factor response')
                if any(not isinstance(v, list) for v in payload.values()):
                    raise ValueError('Factor history is not a list')
                rec['invalid_factor_events']=[{'symbol':s,**issue} for s,events in payload.items() for issue in factor_issues(events)]
                rec['empty_symbols'] = [s for s in syms if s in payload and payload[s] == []]
                rec['missing_response_symbols'] = [s for s in syms if s not in payload]
                rec['rows'] = sum(len(v) for v in payload.values())
            save(root / '_receipts' / f'{request_id}.json', rec)
            save(checkpoint, rec)
            manifest['requests'].append(rec)
            manifest['updated_at'] = now()
            save(root / 'manifest.json', manifest)
            print(json.dumps({'completed': index + 1, 'total': len(work), 'kind': kind, 'window': [lo, hi],
                              'symbols': len(syms), 'rows': rec['rows'], 'invalid_bars': rec.get('invalid_bars', 0)}), flush=True)
        except Exception as e:
            manifest.update({'status': 'failed', 'failed_slot': slot, 'error': type(e).__name__, 'updated_at': now()})
            save(root / 'manifest.json', manifest)
            raise
    if provider is None and not force and previous_manifest and previous_manifest.get('status') == 'acquired' and previous_manifest.get('requests') == manifest['requests'] and previous_manifest.get('plan_sha256') == manifest['plan_sha256']:
        return previous_manifest
    manifest.update({'status': 'acquired', 'updated_at': now(),
                     'rows': sum(r['rows'] for r in manifest['requests'] if r['kind'] == 'bars'),
                     'empty_response_count': sum(len(r.get('quality', {}).get('empty_symbols', [])) for r in manifest['requests']),
                     'missing_response_count': sum(len(r.get('quality', {}).get('missing_response_symbols', [])) + len(r.get('missing_response_symbols', [])) for r in manifest['requests']),
                     'missing_factor_response_count': sum(len(r.get('missing_response_symbols', [])) for r in manifest['requests'] if r['kind'] == 'factors')})
    manifest['snapshot'] = '_manifests/' + datetime.now(TZ).strftime('%Y%m%dT%H%M%S') + '-' + uuid.uuid4().hex[:8] + '.json'
    save(root / manifest['snapshot'], manifest)
    save(root / 'manifest.json', manifest)
    if provider:
        provider.client.close()
    return manifest


def frames(root, columns=None, *, manifest=None):
    import pyarrow.parquet as pq
    root = Path(root)
    manifest = load(root / 'manifest.json') if manifest is None else manifest
    if manifest['status'] != 'acquired':
        raise ValueError('Dataset acquisition is incomplete: ' + str(root))
    for rec in manifest['requests']:
        for f in rec['files']:
            if f['path'].endswith('.parquet'):
                yield pq.ParquetFile(root / f['path']).read(columns=columns).to_pandas()


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--db', default=str(ROOT / 'market_archive/market.sqlite'))
    ap.add_argument('--output', required=True)
    ap.add_argument('--start', required=True)
    ap.add_argument('--end', required=True)
    ap.add_argument('--period', choices=['5m', '1d'], default='5m')
    ap.add_argument('--sample', action='store_true')
    ap.add_argument('--universe-from', help='Use the exact frozen universe of an existing dataset')
    ap.add_argument('--identity-from', help='Frozen TickFlow identity JSON; skip annual windows before evidenced listing dates')
    ap.add_argument('--force', action='store_true', help='Fetch a new revision; previous raw and Parquet files remain frozen')
    ap.add_argument('--no-factors', action='store_true')
    args = ap.parse_args()
    plan_path = Path(args.output) / 'plan.json'
    if plan_path.exists():
        universe = load(plan_path)['universe']
    elif args.universe_from:
        universe = load(Path(args.universe_from) / 'plan.json')['universe']
    else:
        universe = archive_universe(args.db, args.sample)
    if args.identity_from and not plan_path.exists():
        identity = load(args.identity_from)
        lookup = {r['symbol']: r for r in identity['data']}
        for member in universe['members']:
            listing = lookup.get(member['tickflow_symbol'], {}).get('ext', {}).get('listing_date')
            if listing:
                member['listing_date'] = date.fromisoformat(listing).isoformat()
        universe['identity_evidence'] = {'path': str(Path(args.identity_from).resolve()), 'sha256': digest(args.identity_from),
                                         'fetched_at': identity['fetched_at'], 'purpose': 'historical listing boundary from currently supplied metadata'}
    result = acquire(args.output, universe, args.start, args.end, args.period, args.force, not args.no_factors)
    print(json.dumps({k: v for k, v in result.items() if k != 'requests'}, ensure_ascii=False))


if __name__ == '__main__':
    main()
