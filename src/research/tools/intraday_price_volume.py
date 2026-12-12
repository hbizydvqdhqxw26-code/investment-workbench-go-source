"""Pure, descriptive evidence for one retained intraday interval.

Prices are unadjusted yuan. ``volume_lot`` and ``amount_yuan`` explicitly mean
increments for the interval ending at ``at``; raw cumulative fields are never
converted here. The caller must normalize their semantics, not just rename them.
Optional ``quantity_basis`` (or volume_basis/amount_basis) can declare cumulative
or unknown input, which is then unusable. ``interval_start_at`` may establish the
increment's exact beginning; a span across missing samples is not a minute bar.

This module neither attributes volume to sampled prices nor infers current
holdings, order flow, trade eligibility or the merit of rising/falling volume.
"""
from __future__ import annotations

from datetime import datetime, time, timedelta, timezone
import math


METHOD_VERSION = 'intraday-price-volume-0.1'
MARKET_TZ = timezone(timedelta(hours=8))
OHLC = ('open', 'high', 'low', 'close')
UNITS = {'price': 'yuan_unadjusted', 'volume': 'lot_100_shares', 'amount': 'yuan',
         'price_change_pct': 'percent', 'rate': 'per_valid_minute'}


def _stamp(value, field, *, exact_minute=True):
    if not isinstance(value, str):
        raise ValueError(f'{field} must be a timezone-aware ISO timestamp')
    try:
        stamp = datetime.fromisoformat(value.replace('Z', '+00:00'))
    except ValueError as exc:
        raise ValueError(f'Invalid {field}') from exc
    if stamp.tzinfo is None or stamp.utcoffset() is None:
        raise ValueError(f'{field} must include a timezone')
    stamp = stamp.astimezone(MARKET_TZ)
    if exact_minute and (stamp.second or stamp.microsecond):
        raise ValueError(f'{field} must fall on an exact minute')
    return stamp


def _session(stamp):
    if time(9, 30) <= stamp.time() <= time(11, 30):
        return 'morning'
    if time(13) <= stamp.time() <= time(15):
        return 'afternoon'
    raise ValueError('Intervals must stay inside a regular trading session')


def _number(value, positive=False):
    if value is None or isinstance(value, bool):
        return None
    try:
        number = float(value)
    except (ValueError, TypeError, OverflowError):
        return None
    if not math.isfinite(number) or number < 0 or (positive and number == 0):
        return None
    return number


def _finite(value):
    return value if value is not None and math.isfinite(value) else None


def _difference(current, previous):
    return _finite(current - previous) if current is not None and previous is not None else None


def _percent(current, previous):
    return _finite((current / previous - 1) * 100) if current is not None and previous else None


def _sum(values):
    if not values:
        return None
    try:
        return _finite(math.fsum(values))
    except OverflowError:
        return None


def describe_interval(points, start_at, end_at, *, interval_minutes=1):
    """Describe [start,end] prices and (start,end] incremental transactions.

    Exact endpoints are never replaced by the first/last available sample.
    Missing internal prices still permit an endpoint difference, but not a claim
    about the unobserved path. Extrema use complete, consistent OHLC bars only
    when every transaction interval has one; otherwise they are sampled extrema.
    The bar at start is excluded from OHLC/transaction aggregation.

    Rates divide known increments by their valid minutes. Partial rates remain
    visible evidence, but compare_attempts will not compare them as whole windows.
    Gaps are explicit; this function never bridges lunch, dates or partial bars.
    Future and pre-window values are ignored before numerical validation.
    """
    if isinstance(interval_minutes, bool) or not isinstance(interval_minutes, int) or interval_minutes <= 0:
        raise ValueError('interval_minutes must be a positive integer')
    start, end = _stamp(start_at, 'start_at'), _stamp(end_at, 'end_at')
    if start >= end or start.date() != end.date() or _session(start) != _session(end):
        raise ValueError('start/end must define one positive, same-session interval')
    duration = (end - start).total_seconds() / 60
    if duration % interval_minutes:
        raise ValueError('Window must contain a whole number of intervals')
    step = timedelta(minutes=interval_minutes)
    expected = [start + n * step for n in range(int(duration / interval_minutes) + 1)]
    expected_set = set(expected)
    rows, issues = {}, []

    def issue(at, field, kind):
        issues.append({'at': at.isoformat(), 'field': field, 'kind': kind})

    for raw in points:
        if not isinstance(raw, dict):
            raise ValueError('Every point must be a dictionary')
        at = _stamp(raw.get('at'), 'point.at', exact_minute=False)
        if not start <= at <= end:
            continue
        if at not in expected_set:
            raise ValueError('Point is not aligned to the requested interval grid')
        if at in rows:
            raise ValueError('Duplicate point.at inside interval')
        price = _number(raw.get('price'), positive=True)
        if price is None:
            issue(at, 'price', 'missing_or_invalid')
        bar = None
        supplied = [raw.get(key) is not None for key in OHLC]
        if any(supplied):
            values = {key: _number(raw.get(key), positive=True) for key in OHLC}
            if not all(supplied):
                issue(at, 'ohlc', 'partial_ohlc_not_used')
            elif any(value is None for value in values.values()):
                issue(at, 'ohlc', 'invalid_ohlc')
                price = None
            elif not (values['low'] <= values['open'] <= values['high'] and
                      values['low'] <= values['close'] <= values['high']):
                issue(at, 'ohlc', 'invalid_ohlc_range')
                price = None
            elif price is not None and not math.isclose(price, values['close'], rel_tol=1e-10, abs_tol=1e-10):
                issue(at, 'price', 'price_ohlc_mismatch')
                price = None
            elif price is not None:
                bar = values
        row = {'price': price, 'ohlc': bar}
        if at > start:
            interval_ok = True
            if raw.get('interval_start_at') is not None:
                interval_ok = _stamp(raw['interval_start_at'], 'interval_start_at') == at - step
            if raw.get('interval_minutes') is not None:
                interval_ok = interval_ok and raw['interval_minutes'] == interval_minutes
            if not interval_ok:
                issue(at, 'quantities', 'increment_span_mismatch')
                if row['ohlc'] is not None:
                    issue(at, 'ohlc', 'bar_span_mismatch')
                    row['ohlc'] = None
            for field, short in [('volume_lot', 'volume'), ('amount_yuan', 'amount')]:
                basis = raw.get(short + '_basis', raw.get('quantity_basis', 'incremental'))
                value = _number(raw.get(field))
                if basis != 'incremental':
                    issue(at, field, 'not_incremental')
                    value = None
                elif value is None:
                    issue(at, field, 'missing_or_invalid')
                if any(key in raw for key in ('cumulative_' + field, short + '_cumulative_' + field.split('_')[-1])):
                    issue(at, field, 'cumulative_field_not_used')
                row[field] = value if interval_ok else None
        rows[at] = row

    prices = [rows[at]['price'] for at in expected if at in rows and rows[at]['price'] is not None]
    start_price = rows.get(start, {}).get('price')
    end_price = rows.get(end, {}).get('price')
    endpoint_complete = start_price is not None and end_price is not None
    price_complete = len(prices) == len(expected)
    all_bars = all(rows.get(at, {}).get('ohlc') is not None for at in expected[1:])
    sampled_high, sampled_low = (max(prices), min(prices)) if prices else (None, None)
    if all_bars:
        highs = [rows[at]['ohlc']['high'] for at in expected[1:]]
        lows = [rows[at]['ohlc']['low'] for at in expected[1:]]
        high, low = max(highs + ([start_price] if start_price is not None else [])), min(lows + ([start_price] if start_price is not None else []))
        basis = 'interval_ohlc'
    else:
        high, low, basis = sampled_high, sampled_low, 'sampled_prices'
    metrics = {'start_price': start_price, 'end_price': end_price,
               'change_yuan': _difference(end_price, start_price),
               'change_pct': _percent(end_price, start_price),
               'high': high, 'low': low, 'sampled_high': sampled_high, 'sampled_low': sampled_low,
               'damage_from_start_yuan': _difference(low, start_price),
               'damage_from_start_pct': _percent(low, start_price),
               'recovery_from_low_yuan': _difference(end_price, low),
               'recovery_from_low_pct': _percent(end_price, low)}
    coverage = {'expected_intervals': len(expected) - 1, 'expected_price_points': len(expected),
                'observed_intervals': sum(at in rows for at in expected[1:]),
                'valid_price_points': len(prices), 'endpoints_complete': endpoint_complete,
                'price_complete': price_complete,
                'extrema_complete': (all_bars and start_price is not None) if all_bars else price_complete,
                'missing_at': [at.isoformat() for at in expected if at not in rows],
                'invalid_price_at': [at.isoformat() for at in expected if at in rows and rows[at]['price'] is None]}
    for field, short in [('volume_lot', 'volume'), ('amount_yuan', 'amount')]:
        values = [rows[at][field] for at in expected[1:] if at in rows and rows[at][field] is not None]
        observed = _sum(values)
        complete = len(values) == len(expected) - 1 and observed is not None
        valid_minutes = len(values) * interval_minutes
        metrics[field] = observed if complete else None
        metrics['observed_' + field] = observed
        metrics[field + '_per_minute'] = _finite(observed / valid_minutes) if observed is not None and valid_minutes else None
        coverage[short] = {'valid_intervals': len(values), 'valid_minutes': valid_minutes,
                           'complete': complete, 'rate_comparable': complete,
                           'missing_at': [at.isoformat() for at in expected[1:] if rows.get(at, {}).get(field) is None]}
        if values and observed is None:
            issue(end, field, 'numeric_overflow')
    limitations = ['描述性量价证据，不预设量的好坏；不生成参与或退出条件。',
                   '成交量额是所声明区间增量；采样价不能定位整分钟成交，也不表示当前持仓成本。']
    if basis == 'sampled_prices':
        limitations.append('高低仅为所见采样价，不能代表分钟内真实极值。')
    if not price_complete:
        limitations.append('价格覆盖不完整；若端点齐全，价差只证明端点变化，不证明中间连续路径。')
    if not coverage['volume']['complete'] or not coverage['amount']['complete']:
        limitations.append('量额缺项分别保留；不完整窗口无完整总量，已知成交均速不能代表整个窗口。')
    return {'method_version': METHOD_VERSION,
            'window': {'start_at': start.isoformat(), 'end_at': end.isoformat(),
                       'price_interval': '[start_at,end_at]', 'turnover_interval': '(start_at,end_at]',
                       'interval_minutes': interval_minutes, 'duration_minutes': int(duration),
                       'session': _session(start)},
            'metrics': metrics, 'coverage': coverage, 'extrema_basis': basis,
            'issues': issues, 'limitations': limitations, 'units': dict(UNITS)}


def _interval(value):
    if isinstance(value, dict):
        return value['start_at'], value['end_at']
    if isinstance(value, (list, tuple)) and len(value) == 2:
        return value
    raise ValueError('Intervals must be {start_at,end_at} or a two-item sequence')


def compare_attempts(points, previous_interval, current_interval, *, interval_minutes=1):
    """Compare explicit windows; never imply low damage or high volume is good.

    Both windows may have different lengths. Rates use their valid minutes, but
    rate comparisons require complete coverage on each side. Price endpoint
    differences remain usable across internal gaps, with the coverage retained.
    Extrema differences with incomplete coverage are observed differences only.
    """
    old_start, old_end = _interval(previous_interval)
    new_start, new_end = _interval(current_interval)
    if _stamp(old_end, 'previous_interval.end_at') > _stamp(new_start, 'current_interval.start_at'):
        raise ValueError('Previous and current attempts must be ordered and non-overlapping')
    points = list(points)
    previous = describe_interval(points, old_start, old_end, interval_minutes=interval_minutes)
    current = describe_interval(points, new_start, new_end, interval_minutes=interval_minutes)
    old, new = previous['metrics'], current['metrics']
    comparable = {'price_endpoints': previous['coverage']['endpoints_complete'] and current['coverage']['endpoints_complete'],
                  'low': previous['coverage']['extrema_complete'] and current['coverage']['extrema_complete'] and
                         previous['extrema_basis'] == current['extrema_basis']}
    differences = {'low_change_yuan': _difference(new['low'], old['low']),
                   'low_change_pct': _percent(new['low'], old['low']),
                   'price_change_delta_yuan': _difference(new['change_yuan'], old['change_yuan']),
                   'price_change_delta_pp': _difference(new['change_pct'], old['change_pct'])}
    issues = []
    if not comparable['low']:
        issues.append('低点覆盖或极值口径不同；低点数差仅比较所见证据。')
    if not comparable['price_endpoints']:
        issues.append('至少一个窗口缺少精确价格端点，不能比较整窗价格推进。')
    for field, short in [('volume_lot', 'volume'), ('amount_yuan', 'amount')]:
        valid = previous['coverage'][short]['complete'] and current['coverage'][short]['complete']
        comparable[short + '_rate'] = valid
        a, b = old[field + '_per_minute'], new[field + '_per_minute']
        differences[short + '_rate_delta'] = _difference(b, a) if valid else None
        differences[short + '_rate_ratio'] = _finite(b / a) if valid and a else None
        if not valid:
            issues.append(short + '覆盖不完整，均速差及比值不作可比结果。')
        elif a == 0:
            issues.append(short + '前窗均速为零，比值未定义；保留绝对速率差。')
    return {'method_version': METHOD_VERSION, 'previous': previous, 'current': current,
            'differences': differences, 'comparability': comparable, 'issues': issues}
