"""Read unadjusted single-security OHLCV from the pinned local TickFlow acquisition."""
import argparse
from datetime import date, datetime, timedelta
import json

from acquire import CLOCKS, TZ, tf_symbol, read_manifest
from published_inputs import overlay, publication_index, publication_summary
from indexed_inputs import dataset_index, indexed_manifest, manifest_dates, supplement_rows


def historical_bars(root, query, updates_root=None, index_path=None, dataset_root=None):
    from bars import read_range

    code, period = query['code'], query['period']
    first, last, clock = (query[key] for key in ('start_date', 'end_date', 'time'))
    index = dataset_index(index_path, dataset_root, period, root)
    inputs = indexed_manifest(*index['entries'][0]) if index else None
    frame, meta = read_range(root, first, last, clock, symbols=[code], inputs=inputs, verify_parquet=bool(index))
    if meta['period'] != period:
        raise ValueError('原料周期与查询周期不符')
    symbol = tf_symbol(code)
    publication = publication_index(updates_root, required=True)
    frame, meta, _ = overlay(frame, meta, updates_root, first, last, clock,
                             publication=publication, symbols=[code])
    overrides = meta.get('published_requests', {})
    supplements, sources, supplement_dates, supplement_bounds, anomalies = [], [], set(), [], []
    if index:
        base = index['entries'][0][0]
        published_sources = {
            pub['date']: {
                'path': f"published:{pub['publication']['attempt']}/{period}",
                'source_revision': pub['dataset_revision'],
                'manifest_sha256': next(item['sha256'] for item in pub['publication']['files']
                                        if item['path'].endswith(f'/{period}/manifest.json')),
            } for pub in meta.get('published_day_overrides', [])
        }
        frame['dataset'] = frame['date'].map(
            lambda day: published_sources.get(day, base)['path'])
        frame, supplements, sources, supplement_dates, supplement_bounds = supplement_rows(
            frame, index, first, last, clock, code)
        anomalies = [item for item in index['anomalies']
                     if item['symbol'] == code and first <= item['date'] <= last]
    calendar = {day for day in meta['calendar'] if first <= day <= last} | set(overrides) | supplement_dates
    trading = sorted(calendar)
    requests = meta['matched_requests']

    def active_requests(day):
        selected = overrides.get(day, [rec for rec in requests if rec['start'] <= day <= rec['end']])
        return selected + [rec for _, rec in supplements if rec['start'] <= day <= rec['end']]

    missing_responses = []
    empty_responses = []
    # Split base request windows around replaced days to avoid attributing base
    # quality to a day wholly superseded by a publication.
    def add_quality(rec, start, end):
        window = {'start_date': start, 'end_date': end}
        quality = rec.get('quality', {})
        if symbol in quality.get('missing_response_symbols', []):
            missing_responses.append(window)
        if symbol in quality.get('empty_symbols', []):
            empty_responses.append(window)

    for rec in requests:
        start, end = max(first, rec['start']), min(last, rec['end'])
        for day in sorted(overrides):
            if start <= day <= end:
                prior = (date.fromisoformat(day) - timedelta(days=1)).isoformat()
                if start <= prior:
                    add_quality(rec, start, prior)
                start = (date.fromisoformat(day) + timedelta(days=1)).isoformat()
        if start <= end:
            add_quality(rec, start, end)
    for day, records in overrides.items():
        for rec in records:
            add_quality(rec, day, day)
    groups = {day: group for day, group in frame.groupby('date')}
    missing_dates = []
    missing_intervals = {}
    for day in trading:
        cutoff = clock if day == last else '15:00:00'
        expected = [label for label in (CLOCKS if period == '5m' else ['15:00']) if label + ':00' <= cutoff]
        if not expected:
            continue
        group = groups.get(day)
        observed = set() if group is None else set(group[group.quality == 'ok'].time if period == '5m' else
                                                   ['15:00'] if (group.quality == 'ok').any() else [])
        if group is None:
            missing_dates.append(day)
        if observed != set(expected):
            missing_intervals[day] = [label for label in expected if label not in observed]

    lower, upper = meta['request_bounds']
    errors = {}
    boundaries = sorted(([(lower, upper)] if lower and upper else []) + [(day, day) for day in overrides] + supplement_bounds)
    next_day = first
    for start, end in boundaries:
        if start <= next_day <= end:
            next_day = (date.fromisoformat(end) + timedelta(days=1)).isoformat()
    if next_day <= last:
        errors['archive_window'] = '查询范围有日期超出基础计划或已发布修订范围'
    if anomalies:
        errors['cross_period_anomalies'] = '该证券在查询范围内存在已知的日线与五分钟线差异，详见证据'
    if missing_responses:
        errors['missing_responses'] = '部分请求未返回该证券；缺响应区间见 evidence'
    if missing_dates:
        errors['missing_dates'] = '有已观察交易日未取得该证券的已完成 K 线'
    if missing_intervals:
        errors['missing_intervals'] = '部分应有的已完成 K 线缺行或原料质量异常'
    unmatched_dates = [
        day for day in trading
        if not active_requests(day)
    ]
    if unmatched_dates:
        errors['requested_coverage'] = '有已观察交易日未登记该证券的请求'

    columns = ['date', 'time', 'open', 'high', 'low', 'close', 'volume', 'amount', 'quality', 'source_version']
    if index:
        columns.append('dataset')
    rows = json.loads(frame[columns].to_json(orient='records', double_precision=15))
    if period == '1d':
        for row in rows:
            row['time'] = '15:00'
    if len(frame):
        if set(frame.volume_unit) != {'hands'} or set(frame.amount_unit) != {'yuan'}:
            raise ValueError('原料量额单位未知或不一致')
        status = 'partial' if errors else 'ok'
        as_of = frame.event_end_at.max().strftime('%Y-%m-%d %H:%M:%S')
        fetched_at = max(datetime.fromisoformat(value).astimezone(TZ) for value in frame.fetched_at).strftime('%Y-%m-%d %H:%M:%S')
    else:
        as_of = fetched_at = None
        # Empty is provable for a registered interval where the cutoff precedes all completed bars.
        before_completion = first == last and first in trading and clock < ('09:35:00' if period == '5m' else '15:00:00')
        if before_completion and active_requests(first) and not errors:
            status = 'empty'
        else:
            status = 'unavailable'
            errors['rows'] = '未取得 K 线；缺行、源响应为空和无登记均不能据此判断停牌或无交易'
            if empty_responses:
                errors['empty_responses'] = '本地清单记录源响应为空'
            if not any(active_requests(day) for day in trading):
                errors['requested_coverage'] = '该查询范围内没有登记该证券的取数请求'
    evidence = {
        'source_revision': meta['source_revision'], 'adjustment': 'none',
        'calendar_basis': 'observed_trading_dates',
        'mode': meta['mode'], 'time_basis': meta['time_basis'],
        'archive_window': {'start_date': lower, 'end_date': upper},
        'trading_dates': trading, 'observed_dates': sorted(groups),
        'missing_dates': missing_dates, 'missing_intervals': missing_intervals,
        'unrequested_trading_dates': unmatched_dates,
        'missing_response_windows': missing_responses, 'empty_response_windows': empty_responses,
    }
    if index:
        used_datasets = set(frame.dataset)
        evidence.update(
            dataset_index_sha256=index['sha256'],
            source_datasets=[item for item in [base, *published_sources.values(), *sources]
                             if item['path'] in used_datasets],
            supplement_requests=[
                {'dataset': path, 'start_date': max(first, rec['start']), 'end_date': min(last, rec['end']),
                 'missing_response': symbol in rec.get('quality', {}).get('missing_response_symbols', []),
                 'empty_response': symbol in rec.get('quality', {}).get('empty_symbols', [])}
                for path, rec in supplements
            ],
            cross_period_anomalies=anomalies,
            revision_precedence='base, whole-day publication, then indexed actual rows in ascending priority',
        )
    if publication is not None:
        evidence['publication_index_sha256'] = publication['sha256']
        evidence['published_day_overrides'] = [
            {'date': item['date'], 'source_revision': item['dataset_revision'],
             'published_at': item['publication']['published_at']}
            for item in meta.get('published_day_overrides', [])
        ]
    if index:
        evidence['base_source_revision'] = meta['source_revision']
        evidence['source_revision'] = f"dataset-index:{index['sha256']}"
    elif first == last and evidence.get('published_day_overrides'):
        evidence['base_source_revision'] = meta['source_revision']
        evidence['source_revision'] = evidence['published_day_overrides'][0]['source_revision']
    if status == 'unavailable' and index:
        errors['dataset_index_sha256'] = index['sha256']
    if status == 'unavailable' and evidence['source_revision']:
        # Unavailable C06 packets have a null data body.
        errors['source_revision'] = evidence['source_revision']
        if not index and (published := evidence.get('published_day_overrides')):
            errors['source_revision'] = '，'.join(f"{item['date']}={item['source_revision']}" for item in published)
    return {
        'layer': 'frozen', 'provider': 'tickflow', 'projection': 'historical_bars',
        'params': dict(query, missing_dates=missing_dates), 'as_of': as_of, 'fetched_at': fetched_at,
        'status': status, 'errors': errors,
        'note': '本地冻结 TickFlow 原料，未复权。时间为上海时间，按 K 线结束时间截取；交易日来自已有观测日历。回顾读取不证明原料版本在该行情时点已经可知。',
        'units': dict(open='元', high='元', low='元', close='元', volume='手', amount='元'),
        'data': None if status == 'unavailable' else {
            'current_state': {'code': code, 'period': period, 'adjustment': 'none', 'rows': rows},
            'evidence': evidence, 'gaps': list(errors.values()),
        },
    }


def manifest_coverage(root, period, updates_root=None, index_path=None, dataset_root=None):
    index = dataset_index(index_path, dataset_root, period, root)
    manifest, plan = indexed_manifest(*index['entries'][0]) if index else read_manifest(root)
    if plan['period'] != period or manifest['period'] != period:
        raise ValueError('原料周期与配置周期不符')
    dates = set()
    missing_responses = empty_responses = request_count = 0
    for request in manifest['requests']:
        if request['kind'] != 'bars':
            continue
        request_count += 1
        for entry in request['files']:
            if entry['path'].endswith('.parquet'):
                dates.update(entry['dates'])
        quality = request.get('quality', {})
        missing_responses += len(quality.get('missing_response_symbols', []))
        empty_responses += len(quality.get('empty_symbols', []))
    observed = sorted(dates)
    publication = publication_index(updates_root, required=True)
    updates = publication_summary(updates_root, publication, period) if publication else None
    blocked_dates = {item['date'] for item in updates['entries']
                     if item['kind'] == 'day' and item['status'] == 'unreadable'} if updates else set()
    supplement_dates = set()
    indexed_coverage = None
    if index:
        datasets = []
        for item, path in index['entries'][1:]:
            dataset, _ = indexed_manifest(item, path)
            recorded = sorted(manifest_dates(dataset))
            supplement_dates.update(recorded)
            datasets.append({
                'path': item['path'], 'priority': item['priority'],
                'manifest_sha256': item['manifest_sha256'],
                'observed_trading_day_count': len(recorded),
                'date_span': {'start_date': recorded[0], 'end_date': recorded[-1]} if recorded else None,
            })
        indexed_coverage = {
            'sha256': index['sha256'], 'datasets': datasets,
            'observed_trading_day_count': len(supplement_dates),
            'cross_period_anomaly_count': len(index['anomalies']),
            'verification': 'manifest_only',
        }
    # If a damaged publication would be needed to establish a complete day,
    # the supplemental row directory alone cannot make that date queryable.
    effective = sorted(((dates | supplement_dates) - blocked_dates) |
                       set(updates['published_dates'] if updates else []))
    return {
        'status': 'manifest_registered',
        'source': manifest['source'], 'period': period, 'adjustment': plan['adjustment'],
        'source_revision': manifest['snapshot'],
        'manifest': {
            'date_span': {'start_date': observed[0], 'end_date': observed[-1]} if observed else None,
            'observed_trading_day_count': len(observed),
            'recent_observed_trading_dates': observed[-5:],
            'verification': 'manifest_only',
        },
        **({'updates': updates, 'effective_observed_trading_day_count': len(effective),
            'effective_recent_observed_trading_dates': effective[-5:], 'effective_observed_date_span':
            {'start_date': effective[0], 'end_date': effective[-1]} if effective else None} if updates or index else {}),
        **({'dataset_index': indexed_coverage} if index else {}),
        'request_plan': {'start_date': plan['start'], 'end_date': plan['end']},
        'response_quality': {
            'bars_requests': request_count,
            'missing_response_entries': missing_responses,
            'empty_response_entries': empty_responses,
            'count_basis': 'request_security_pairs',
        },
        'query': {'tool': 'historical_bars', 'args': {
            'code': '<证券代码>', 'period': period,
            'start_date': effective[-1] if effective else '<交易日>',
            'end_date': effective[-1] if effective else '<交易日>', 'time': '15:00',
        }},
        'note': '日期为全库 parquet 文件登记日期的并集，尚未逐行读取验证；单券覆盖须用 historical_bars 查证。',
    }


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--root', required=True)
    parser.add_argument('--updates-root')
    parser.add_argument('--dataset-index')
    parser.add_argument('--dataset-root')
    action = parser.add_mutually_exclusive_group(required=True)
    action.add_argument('--query')
    action.add_argument('--coverage', choices=['1d', '5m'])
    args = parser.parse_args()
    try:
        result = manifest_coverage(args.root, args.coverage, args.updates_root, args.dataset_index, args.dataset_root) if args.coverage else historical_bars(args.root, json.loads(args.query), args.updates_root, args.dataset_index, args.dataset_root)
        print(json.dumps(result, ensure_ascii=False, allow_nan=False))
    except (ValueError, OSError, KeyError, TypeError, AttributeError) as error:
        parser.exit(1, f'{error}\n')
