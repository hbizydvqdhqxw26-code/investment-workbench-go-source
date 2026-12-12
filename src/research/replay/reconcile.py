"""Daily/5m self-consistency validation using active immutable Parquet receipts.

Semantics: exact except for one documented upstream rounding case — 5m volume totals may differ
from the daily volume by at most 1 hand unit, with each exception listed in daily-differences.jsonl.
"""
from collections import Counter, defaultdict
from decimal import Decimal
import argparse
import json
import math
from pathlib import Path

from acquire import frames, load, save, CLOCKS

# 上游 5m 与日线是两套聚合：北交所个股反复出现成交量合计差 1 手（收盘价一致）。
# 只对成交量放 ±1 手容差，逐只写进 daily-differences.jsonl 并在 comparison 里计数；
# 价格、48 个时点、逐笔合计的其他规则仍要求完全相等（用户 2026-11-17 授权）。
VOLUME_TOLERANCE = Decimal(1)


def dec(value):
    return None if value is None or not math.isfinite(value) else Decimal(str(value))


def reconcile(minutes_root, daily_root, output):
    output = Path(output)
    output.mkdir(parents=True, exist_ok=True)
    plan = load(Path(minutes_root) / 'plan.json')
    start, end = plan['start'], plan['end']
    daily = {}
    for frame in frames(daily_root, ['symbol', 'date', 'close', 'volume', 'quality']):
        frame = frame[frame.date.between(start, end)]
        for symbol, day, close, volume, quality in frame.itertuples(index=False, name=None):
            if (symbol, day) in daily:
                raise ValueError('Duplicate active daily bar')
            daily[symbol, day] = (dec(close), dec(volume), quality)
    stats, by_date, seen = Counter(), defaultdict(Counter), set()
    mismatch_path = output / 'daily-differences.jsonl'
    with mismatch_path.open('w', encoding='utf-8') as out:
        for frame in frames(minutes_root, ['symbol', 'date', 'time', 'close', 'volume', 'quality']):
            for (symbol, day), group in frame.groupby(['symbol', 'date'], sort=False):
                if (symbol, day) in seen:
                    raise ValueError('Symbol-day split across active minute shards')
                seen.add((symbol, day))
                stats['minute_symbol_days'] += 1
                issues = []
                clocks = set(group.time)
                if len(group) != 48 or clocks != set(CLOCKS):
                    issues.append('incomplete_5m_grid')
                invalid = (group.quality != 'ok').any()
                if invalid:
                    issues.append('invalid_5m_bar')
                endpoint = group[group.time == '15:00']
                last = dec(endpoint.iloc[0].close) if len(endpoint) == 1 else None
                volumes = [dec(v) for v in group.volume]
                total = sum(volumes, Decimal(0)) if all(v is not None for v in volumes) else None
                match = daily.get((symbol, day))
                if match is None:
                    issues.append('daily_bar_missing')
                    day_close, day_volume, day_quality = None, None, None
                else:
                    day_close, day_volume, day_quality = match
                    if day_quality != 'ok':
                        issues.append('invalid_daily_bar')
                if last is None or day_close is None:
                    issues.append('close_unknown')
                elif last != day_close:
                    issues.append('close_mismatch')
                if total is None or day_volume is None:
                    issues.append('volume_unknown')
                elif total != day_volume:
                    # 差 1 手属上游两套聚合的舍入，不算失配；仍写差异清单留证
                    issues.append('volume_rounding' if abs(total - day_volume) <= VOLUME_TOLERANCE else 'volume_mismatch')
                rounding_only = issues == ['volume_rounding']
                if issues:
                    out.write(json.dumps({'symbol': symbol, 'date': day, 'issues': issues, 'bar_count': len(group),
                        'missing_times': sorted(set(CLOCKS)-clocks),
                        'last_5m_close': str(last) if last is not None else None,
                        'daily_close': str(day_close) if day_close is not None else None,
                        'sum_5m_volume': str(total) if total is not None else None,
                        'daily_volume': str(day_volume) if day_volume is not None else None}, ensure_ascii=False) + '\n')
                    stats.update(issues); by_date[day].update(issues)
                    # 只有「仅差 1 手、别无他错」才算放行；同时有别的错仍按失败计
                    if rounding_only:
                        stats['volume_rounding_accepted'] += 1
                        by_date[day]['volume_rounding_accepted'] += 1
                else:
                    stats['fully_equal_symbol_days'] += 1
                    by_date[day]['fully_equal_symbol_days'] += 1
        for (symbol, day), (close, volume, quality) in daily.items():
            if (symbol, day) not in seen:
                stats['five_minute_day_missing'] += 1
                by_date[day]['five_minute_day_missing'] += 1
                out.write(json.dumps({'symbol': symbol, 'date': day, 'issues': ['five_minute_day_missing'],
                                     'daily_volume': str(volume) if volume is not None else None}) + '\n')
    daily_plan=load(Path(daily_root)/'plan.json')
    listing={r['symbol']:r.get('listing_date') for r in daily_plan['universe']['members']}
    dates=sorted({day for _,day in daily}|{day for _,day in seen})
    gaps=Counter()
    with (output/'absent-5m-days.jsonl').open('w',encoding='utf-8') as out:
        for day in dates:
            for member in plan['universe']['members']:
                symbol=member['symbol']
                if (symbol,day) in seen: continue
                listed=listing.get(symbol)
                reason='before_evidenced_listing' if listed and day<listed else 'five_minute_missing_daily_present' if (symbol,day) in daily else 'both_sources_absent_reason_unknown'
                gaps[reason]+=1
                out.write(json.dumps({'symbol':symbol,'date':day,'reason':reason,'listing_date':listed},ensure_ascii=False)+'\n')
    result = {'start': start, 'end': end, 'daily_symbol_days': len(daily), 'summary': dict(stats),
              'absent_5m_day_classification':dict(gaps),'absence_details':'absent-5m-days.jsonl',
              'by_date': dict(sorted(by_date.items())), 'differences': mismatch_path.name,
              # 只放行 1 手舍入差；其余任何差异（含差 2 手以上）仍整日不发布
              'volume_tolerance': {'units': str(VOLUME_TOLERANCE), 'accepted_symbol_days': stats['volume_rounding_accepted'],
                                   'note': '成交量允许 ±1 手舍入差，逐只列在差异清单；价格与 48 时点仍要求完全相等。'},
              'passed': (stats['fully_equal_symbol_days'] + stats['volume_rounding_accepted']) == len(daily) == stats['minute_symbol_days'] and len(daily) > 0,
              'rule': '48 exact clock slots, valid bars, 15:00 close equals daily close, Decimal sum(volume) equals daily volume within ±1 hand (each rounding exception listed)'}
    save(output / 'daily-comparison.json', result)
    print(json.dumps({k: v for k, v in result.items() if k != 'by_date'}, ensure_ascii=False), flush=True)
    return result


if __name__ == '__main__':
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--minutes', required=True); ap.add_argument('--daily', required=True); ap.add_argument('--output', required=True)
    args = ap.parse_args()
    reconcile(args.minutes, args.daily, args.output)
