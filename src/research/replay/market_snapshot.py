"""Read and compare frozen historical market facts and their member evidence."""
from __future__ import annotations

import argparse
from collections import Counter
from datetime import date, time
from functools import lru_cache
import json
from pathlib import Path
from statistics import median
import sys

from acquire import ROOT, tf_symbol
from reconstruct import distribution, numeric, observed_amount

# Direct replay scripts start with replay/ on the Python module search path.
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))
from tools.dev_reading import ReadingError, check_revision, fingerprint, paginate


TIMEZONE = 'Asia/Shanghai'
PERCENT = '百分数（3.5 表示 3.5%）'
GROUPS = ('all', 'up', 'down', 'flat', 'unknown')
DEFINITION_VERSION = 1
CANDIDATE_VERSION = 1
CANDIDATE_ID = 'up_share_rises_ge7_count_falls'
MAX_PAGE_SIZE = 200
MAX_SECURITIES = 10
SUMMARY_UNITS = {
    'advance_decline_flat_counts': '只',
    'return_bin_counts': '只',
    'up_pct_including_flat': PERCENT,
    'up_pct_excluding_flat': PERCENT,
    'median_return_pct': PERCENT,
    'covered_amount_yuan': '元',
    'requested_symbols': '只',
    'covered_symbols': '只',
    'missing_symbols': '只',
    'formula_denominator': '只',
}
MEMBER_UNITS = {'return_pct': PERCENT, 'amount_yuan': '元', 'price': '元', 'reference': '元'}
MOVEMENT_GROUPS = ('entered', 'exited', 'common', 'pct_both', 'pct_earlier_only',
                   'pct_later_only', 'pct_neither', 'amount_both', 'amount_earlier_only',
                   'amount_later_only', 'amount_neither', 'ge7_entered', 'ge7_exited', 'ge7_stayed')
RETURN_GROUPS = GROUPS[1:]
COMPARE_UNITS = {
    **SUMMARY_UNITS, **MEMBER_UNITS, 'identity_count': '只', 'transition_count': '只',
    'up_pct_including_flat_denominator': '只', 'up_pct_excluding_flat_denominator': '只',
    'return_pct_delta': '百分点', 'up_pct_including_flat_delta': '百分点',
    'up_pct_excluding_flat_delta': '百分点', 'median_return_pct_delta': '百分点',
    'advance_decline_flat_counts_delta': '只', 'return_bin_counts_delta': '只',
    'covered_amount_yuan_delta': '元', 'amount_yuan_delta': '元',
    'covered_amount_change_pct': PERCENT,
    'ge7_count': '只',
}


def canonical_as_of(day, clock):
    """Accept the source's YYYY-MM-DD and HH:MM, with optional seconds in queries."""
    parsed_day = date.fromisoformat(day)
    parsed_time = time.fromisoformat(clock)
    if day != parsed_day.isoformat() or parsed_time.tzinfo is not None or clock not in (
        parsed_time.isoformat(timespec='minutes'), parsed_time.isoformat(timespec='seconds')
    ):
        raise ReadingError('Use YYYY-MM-DD and HH:MM or HH:MM:SS in Asia/Shanghai.')
    return f'{parsed_day.isoformat()} {parsed_time.isoformat(timespec="seconds")}'


def coverage(requested, covered):
    return {
        'requested_symbols': requested,
        'covered_symbols': covered,
        'missing_symbols': requested - covered,
    }


def invalid_constant(token):
    raise ReadingError(f'Invalid non-finite JSON constant in frozen facts: {token}')


def finite_json_float(token):
    number = float(token)
    if not numeric(number):
        raise ReadingError(f'Invalid non-finite JSON number in frozen facts: {token}')
    return number


def metric(value, formula, counts, formula_denominator, reason, member_groups):
    return {
        'value': value,
        'formula': formula,
        'coverage': counts,
        'formula_denominator': formula_denominator,
        'status': 'unknown' if value is None else 'sample_only',
        'reason': reason,
        'member_groups': member_groups,
    }


def amount_evidence(item, source):
    """Describe the field selected by the reconstruction amount rule."""
    if source == 'daily':
        return item['daily']['value'].get('source_version'), '有效日线的金额缺失或无效'
    if source == 'path':
        return None, '分钟路径截至时点的金额缺失或无效'
    reasons = [item[field]['reason'] for field in ('daily', 'path') if item[field]['reason']]
    return None, '；'.join(dict.fromkeys(reasons)) or '缺少有效日线和分钟路径'


def group_of(item):
    pct = item['pct']['value']
    if not numeric(pct):
        return 'unknown'
    if pct > 0:
        return 'up'
    return 'down' if pct < 0 else 'flat'


def as_percent(ratio):
    return ratio * 100 if ratio is not None else None


def return_indicators(dist, returns):
    """Shared percentage conversion, directional denominator and median."""
    directional = dist['up'] + dist['down'] if dist else 0
    return directional, as_percent(dist['up'] / directional if directional else None), (
        median(returns) if returns else None)


def page_codes(codes, view, revision, group, limit, cursor):
    if not 1 <= limit <= MAX_PAGE_SIZE:
        raise ReadingError(f'Members limit must be 1..{MAX_PAGE_SIZE}; continue with next_cursor.')
    offset = 0
    if cursor is not None:
        try:
            cursor_view, cursor_revision, cursor_group, cursor_limit, raw_offset = cursor.split(':')
            offset = int(raw_offset)
            if (cursor_view != view or cursor_group != group
                    or cursor_limit != str(limit) or offset <= 0):
                raise ValueError
        except ValueError:
            raise ReadingError(f'Cursor does not match this {view} query.') from None
        check_revision(revision, cursor_revision, offset)
    page = paginate(sorted(codes), offset, limit)
    has_more = page.end < page.total
    return page.content, {
        'status': 'ok' if page.total else 'empty',
        'total_rows': page.total,
        'returned_rows': len(page.content),
        'truncated': page.total > len(page.content),
        'has_more': has_more,
        'next_cursor': f'{view}:{revision}:{group}:{limit}:{page.end}' if has_more else None,
    }


def packet(view, params, *, data=None, units=None, as_of=None, provider=None, status='ok',
           errors=None, note=None, **paging):
    return {
        'layer': 'frozen',
        'provider': provider,
        'projection': f'market_snapshot.{view}',
        'params': params,
        'as_of': as_of,
        'fetched_at': None,
        'status': status,
        'errors': errors or {},
        'note': note,
        'units': units or {},
        'data': data,
        **paging,
    }


class MarketSnapshot:
    def __init__(self, path, day, clock):
        path = Path(path).resolve()
        self.as_of = canonical_as_of(day, clock)
        raw = path.read_bytes()
        self.revision = fingerprint(raw)
        self.facts = json.loads(raw, parse_constant=invalid_constant, parse_float=finite_json_float)
        if not isinstance(self.facts, dict) or self.facts.get('schema_version') != 1:
            raise ReadingError('Unsupported frozen facts schema. Expected schema_version 1.')
        frozen_as_of = canonical_as_of(self.facts['date'], self.facts['time'])
        if frozen_as_of != self.as_of:
            raise ReadingError(f'No frozen snapshot at {self.as_of} {TIMEZONE}. '
                               f'The specified file covers {frozen_as_of}.')
        self.items = self.facts['items']
        if not isinstance(self.items, dict):
            raise ReadingError('Invalid frozen facts: items must be an object keyed by security code.')
        self.source_file = (path.relative_to(ROOT) if path.is_relative_to(ROOT) else path).as_posix()

    def source(self):
        provenance = self.facts['source_provenance']
        if self.facts['source'] == 'tickflow':
            # The calendars can span a year. The exact data and quality evidence stay in the frozen file.
            provenance = {kind: dict(metadata) for kind, metadata in provenance.items()}
            for kind, metadata in provenance.items():
                for key in ('calendar', 'invalid_factor_events'):
                    if key in metadata:
                        metadata[key] = {'count': len(metadata[key]),
                                         'pointer': f'/source_provenance/{kind}/{key}'}
        return {
            'timezone': TIMEZONE,
            'mode': self.facts['mode'],
            'adjustment': self.facts['adjustment'],
            'facts_schema_version': self.facts['schema_version'],
            'indicator_definition_version': DEFINITION_VERSION,
            'source_file': self.source_file,
            'source_sha256': self.revision,
            'source_provenance': provenance,
            'universe': self.facts['universe'],
            'full_market': self.facts['full_market'],
        }

    def _packet(self, view, params, data, units, **kwargs):
        note = {'retrospective': '事后还原，原料版本可能晚于观察时点。',
                'known_at': '还原时按既有规则检查输入版本可知时间。'}.get(self.facts['mode'])
        return packet(view, params, data={'snapshot': self.source(), **data}, units=units,
                      as_of=self.as_of, provider=self.facts['source'], note=note, **kwargs)

    def summary(self):
        facts = {row['id']: row for row in self.facts['facts']}
        dist = self.facts['sample_distribution']
        requested = self.facts['universe']['requested_symbols']
        pct_covered = facts[1]['covered_symbols']
        pct_coverage = coverage(requested, pct_covered)
        amount_coverage = coverage(requested, facts[4]['covered_symbols'])
        amount_reasons = Counter()
        pct_reasons = Counter()
        returns = []
        for item in self.items.values():
            pct = item['pct']['value']
            if numeric(pct):
                returns.append(pct)
            else:
                pct_reasons[item['pct']['reason'] or '涨幅缺失或无效'] += 1
            amount, source, _ = observed_amount(item)
            if not numeric(amount):
                amount_reasons[amount_evidence(item, source)[1]] += 1
        directional, excluding_flat, median_return = return_indicators(dist, returns)
        original_ratio = facts[3]['value']
        return self._packet('summary', {}, {
            'metrics': {
                'advance_decline_flat_counts': metric(facts[1]['value'], facts[1]['formula'],
                    pct_coverage, None, facts[1]['reason'], list(GROUPS)),
                'return_bin_counts': metric(facts[2]['value'], facts[2]['formula'],
                    pct_coverage, None, facts[2]['reason'], ['all', 'unknown']),
                'up_pct_including_flat': metric(as_percent(original_ratio),
                    '100 × U / (U+D+F)', pct_coverage, pct_covered,
                    facts[3]['reason'] if pct_covered else '没有有效涨幅，分母为零', list(GROUPS)),
                'up_pct_excluding_flat': metric(excluding_flat,
                    '100 × U / (U+D)', pct_coverage, directional,
                    facts[3]['reason'] if directional else '没有上涨或下跌证券，分母为零',
                    list(GROUPS)),
                'median_return_pct': metric(median_return,
                    '有效涨幅的中位数，偶数样本取中间两值平均', pct_coverage, None,
                    facts[1]['reason'] if returns else '没有有效涨幅', ['all', 'unknown']),
                'covered_amount_yuan': metric(facts[4]['value'], facts[4]['formula'], amount_coverage,
                    None, facts[4]['reason'] if facts[4]['value'] is not None else '没有有效金额', ['all']),
            },
            'missing_reasons': {'return_pct': dict(pct_reasons), 'amount_yuan': dict(amount_reasons)},
        }, SUMMARY_UNITS)

    def _member(self, code):
        item = self.items.get(code)
        if item is None:
            return {'code': code, 'status': 'unavailable', 'reason': '证券不在本次冻结样本中',
                    'return_pct': None, 'pct_basis': None, 'group': None, 'price': None,
                    'reference': None, 'amount_yuan': None, 'evidence': None}
        prefix = f'/items/{code}'
        pct = item['pct']['value']
        amount, source, field = observed_amount(item)
        source_version, amount_reason = amount_evidence(item, source)
        return {
            'code': code,
            'status': 'ok',
            'reason': None,
            'group': group_of(item),
            'return_pct': {
                'value': pct if numeric(pct) else None,
                'reason': None if numeric(pct) else item['pct']['reason'] or '涨幅缺失或无效',
            },
            'pct_basis': item['pct_basis'],
            'price': item['price'],
            'reference': item['reference'],
            'amount_yuan': {'value': amount if numeric(amount) else None,
                            'reason': None if numeric(amount) else amount_reason},
            'evidence': {'item_pointer': prefix, 'return_pct_pointer': f'{prefix}/pct',
                         'reference_pointer': f'{prefix}/reference',
                         'amount_pointer': f'{prefix}/{source}/value/{field}' if source else None,
                         'amount_source_version': source_version},
        }

    def members(self, group='all', limit=25, cursor=None):
        if group not in GROUPS:
            raise ReadingError(f'Unknown member group: {group}')
        codes = (code for code, item in self.items.items() if group == 'all' or group_of(item) == group)
        selected, paging = page_codes(codes, 'members-v1', self.revision, group, limit, cursor)
        return self._packet('members', {'group': group, 'limit': limit},
            {'rows': [self._member(code) for code in selected]}, MEMBER_UNITS, **paging)

    def securities(self, codes):
        if not 1 <= len(codes) <= MAX_SECURITIES:
            raise ReadingError(f'Request 1..{MAX_SECURITIES} prefixed securities per batch.')
        for code in codes:
            tf_symbol(code)  # Validate the archived identity form without inferring an exchange.
        rows = [self._member(code) for code in codes]
        errors = {row['code']: row['reason'] for row in rows if row['status'] == 'unavailable'}
        return self._packet('securities', {'codes': codes}, {'rows': rows}, MEMBER_UNITS,
                            status='partial' if errors else 'ok', errors=errors)


def checked_calendars(earlier, later, comparison_mode='adjacent'):
    if comparison_mode not in ('adjacent', 'snapshot_pair'):
        raise ReadingError(f'Unknown comparison mode: {comparison_mode}')
    days = [earlier.facts['date'], later.facts['date']]
    if days[0] >= days[1]:
        raise ReadingError('Comparison requires strictly increasing dates.')
    for key in ('source', 'mode', 'adjustment'):
        if earlier.facts[key] != later.facts[key]:
            raise ReadingError(f'Comparison requires the same {key}.')
    if earlier.facts['source'] != 'tickflow':
        raise ReadingError('Comparison currently supports TickFlow frozen facts only.')
    if earlier.as_of[11:] != later.as_of[11:]:
        raise ReadingError('Comparison requires the same market clock.')
    for kind, key in (('daily', 'source_revision'), ('minutes', 'source_revision'), ('factors', 'revision')):
        revisions = [snap.facts['source_provenance'][kind].get(key) for snap in (earlier, later)]
        if not revisions[0] or revisions[0] != revisions[1]:
            raise ReadingError(f'Comparison requires the same {kind} revision.')
    fact_formulas = [{row['id']: row['formula'] for row in snap.facts['facts'] if row['id'] in (1, 2, 3, 4)}
                     for snap in (earlier, later)]
    if len(fact_formulas[0]) != 4 or fact_formulas[0] != fact_formulas[1]:
        raise ReadingError('Comparison requires the same first four frozen fact formulas.')
    bases = [{row['pct_basis'] for row in snap.items.values()} for snap in (earlier, later)]
    if any(len(basis) > 1 for basis in bases) or (all(bases) and bases[0] != bases[1]):
        raise ReadingError('Comparison requires the same single return definition.')
    for snap in (earlier, later):
        calendar = snap.facts['source_provenance']['daily']['calendar']
        if comparison_mode == 'adjacent' and sorted({day for day in calendar if days[0] <= day <= days[1]}) != days:
            raise ReadingError('Dates must be adjacent in both frozen source observation calendars.')
        if not set(days).issubset(calendar):
            raise ReadingError('Both dates must be present in both frozen source observation calendars.')
    return {'basis': 'frozen TickFlow source observation calendar', 'official': False,
            'pointer': '/source_provenance/daily/calendar', 'comparison_mode': comparison_mode,
            ('adjacent_dates' if comparison_mode == 'adjacent' else 'snapshot_dates'): days}


def common_indicators(items, pct_codes, amount_codes):
    returns = [items[code]['pct']['value'] for code in pct_codes]
    dist = distribution(returns)
    directional, excluding_flat, median_return = return_indicators(dist, returns)
    return {
        'advance_decline_flat_counts': {key: dist[key] for key in RETURN_GROUPS[:3]} if dist else None,
        'return_bin_counts': dist['bins'] if dist else None,
        'up_pct_including_flat': as_percent(dist['up_fraction'] if dist else None),
        'up_pct_excluding_flat': excluding_flat,
        'median_return_pct': median_return,
        'covered_amount_yuan': sum(observed_amount(items[code])[0] for code in amount_codes) if amount_codes else None,
        'up_pct_including_flat_denominator': len(pct_codes),
        'up_pct_excluding_flat_denominator': directional,
    }


def change(before, after):
    if before is None or after is None:
        return None
    if isinstance(before, dict):
        return {key: after[key] - value for key, value in before.items()}
    return after - before


def coverage_groups(earlier_valid, later_valid):
    if earlier_valid:
        return 'both' if later_valid else 'earlier_only'
    return 'later_only' if later_valid else 'neither'


@lru_cache(maxsize=2048)
def in_ge7_bin(pct):
    return bool(distribution((pct,))['bins']['ge7'])


def candidate_observation(before, after):
    denominator = before['up_pct_including_flat_denominator']
    conditions = {}
    share_before = before['up_pct_including_flat']
    share_after = after['up_pct_including_flat']
    bins_before, bins_after = before['return_bin_counts'], after['return_bin_counts']
    ge7_before = bins_before['ge7'] if bins_before is not None else None
    ge7_after = bins_after['ge7'] if bins_after is not None else None
    counts_before, counts_after = before['advance_decline_flat_counts'], after['advance_decline_flat_counts']
    for name, field, evidence_path, left, right, strict_change in (
        ('up_share_rises', 'up_pct_including_flat', 'up_pct_including_flat',
         share_before, share_after,
         counts_after['up'] > counts_before['up'] if counts_before and counts_after else None),
        ('ge7_count_falls', 'ge7_count',
         'return_bin_counts/ge7' if bins_before is not None and bins_after is not None else 'return_bin_counts',
         ge7_before, ge7_after,
         ge7_after < ge7_before if ge7_before is not None and ge7_after is not None else None),
    ):
        value = strict_change if denominator > 0 else None
        conditions[name] = {
            'value': value,
            'comparison': 'later > earlier' if name == 'up_share_rises' else 'later < earlier',
            'reason': ('共同有效涨幅样本无可比较值' if value is None else
                       '满足严格变化' if value else '相等或未达到要求的变化方向'),
            'field': field, 'earlier': left, 'later': right, 'formula_denominator': denominator,
            'evidence': {side: f'/data/common_sample/{side}/{evidence_path}'
                         for side in ('earlier', 'later')},
        }
    values = [condition['value'] for condition in conditions.values()]
    value = False if False in values else True if all(v is True for v in values) else None
    return {
        'candidate_id': CANDIDATE_ID, 'candidate_version': CANDIDATE_VERSION,
        'value': value, 'conditions': conditions,
        'note': '候选描述同一共同样本中上涨占比与既有 ≥7% 日涨幅分档的变化。'
                '分档变化不代表价格方向、涨停或收益。',
    }


class SnapshotComparison:
    def __init__(self, earlier, later, *, comparison_mode='adjacent'):
        self.calendar = checked_calendars(earlier, later, comparison_mode)
        self.comparison_mode = comparison_mode
        self.earlier = earlier
        self.later = later
        pair_revision = f'{earlier.revision}:{later.revision}'
        self.revision = fingerprint(pair_revision if comparison_mode == 'adjacent' else
                                    f'{comparison_mode}:{pair_revision}')
        a, b = earlier.items, later.items
        self.groups = {name: [] for name in MOVEMENT_GROUPS}
        self.groups['entered'] = sorted(b.keys() - a.keys())
        self.groups['exited'] = sorted(a.keys() - b.keys())
        self.groups['common'] = sorted(a.keys() & b.keys())
        self.transitions = {(left, right): [] for left in RETURN_GROUPS for right in RETURN_GROUPS}
        for code in self.groups['common']:
            left, right = group_of(a[code]), group_of(b[code])
            self.transitions[left, right].append(code)
            pct = coverage_groups(left != 'unknown', right != 'unknown')
            amount = coverage_groups(numeric(observed_amount(a[code])[0]), numeric(observed_amount(b[code])[0]))
            self.groups[f'pct_{pct}'].append(code)
            self.groups[f'amount_{amount}'].append(code)
            if pct == 'both':
                earlier_high = in_ge7_bin(a[code]['pct']['value'])
                later_high = in_ge7_bin(b[code]['pct']['value'])
                if earlier_high or later_high:
                    movement = 'stayed' if earlier_high and later_high else 'entered' if later_high else 'exited'
                    self.groups[f'ge7_{movement}'].append(code)

    def _packet(self, view, params, data, **paging):
        return packet(view, {'earlier_as_of': self.earlier.as_of, 'later_as_of': self.later.as_of,
                             'comparison_mode': self.comparison_mode, **params},
                      data={'earlier_snapshot': {'as_of': self.earlier.as_of, **self.earlier.source()},
                            'later_snapshot': {'as_of': self.later.as_of, **self.later.source()},
                            'calendar': self.calendar, **data},
                      units=COMPARE_UNITS, provider=self.earlier.facts['source'], as_of=self.later.as_of,
                      note='差值为后值减前值。日涨幅差是日涨幅变化，持有期收益未计算。', **paging)

    def common_sample(self):
        pct_codes, amount_codes = self.groups['pct_both'], self.groups['amount_both']
        before, after = (common_indicators(snap.items, pct_codes, amount_codes)
                         for snap in (self.earlier, self.later))
        return {
            'return_coverage': coverage(len(self.groups['common']), len(pct_codes)),
            'amount_coverage': coverage(len(self.groups['common']), len(amount_codes)),
            'earlier': before, 'later': after,
        }

    def identity_counts(self):
        return {group: len(codes) for group, codes in self.groups.items()}

    def summary(self):
        common = self.common_sample()
        before, after = common['earlier'], common['later']
        deltas = {f'{name}_delta': change(before[name], after[name]) for name in SUMMARY_UNITS if name in before}
        amount_before = before['covered_amount_yuan']
        amount_delta = deltas['covered_amount_yuan_delta']
        deltas['covered_amount_change_pct'] = as_percent(amount_delta / amount_before) if amount_before else None
        return self._packet('compare', {}, {
            'individual_samples': {
                key: {name: data[name] for name in ('metrics', 'missing_reasons')}
                for key, data in (('earlier', self.earlier.summary()['data']),
                                  ('later', self.later.summary()['data']))
            },
            'common_sample': {**common, 'deltas': deltas},
            'identity_count': self.identity_counts(),
            'transition_count': {left: {right: len(self.transitions[left, right]) for right in RETURN_GROUPS}
                                 for left in RETURN_GROUPS},
            'candidate_observation': candidate_observation(before, after),
        })

    def members(self, group='common', *, transition=None, limit=25, cursor=None):
        if transition is not None:
            pair = tuple(transition)
            if pair not in self.transitions:
                raise ReadingError('Unknown return transition.')
            codes = self.transitions[pair]
            selection = f'{pair[0]}-to-{pair[1]}'
            params = {'transition': list(pair)}
        else:
            if group not in self.groups:
                raise ReadingError(f'Unknown comparison member group: {group}')
            codes, selection, params = self.groups[group], group, {'group': group}
        selected, paging = page_codes(codes, 'compare-members-v1', self.revision, selection, limit, cursor)
        rows = []
        for code in selected:
            a, b = self.earlier._member(code), self.later._member(code)
            # A missing identity has no field object, while a present unknown has a reason.
            row = {'code': code, 'earlier': a, 'later': b}
            for field in ('return_pct', 'amount_yuan'):
                before = a[field]['value'] if a[field] else None
                after = b[field]['value'] if b[field] else None
                row[f'{field}_delta'] = change(before, after)
            rows.append(row)
        return self._packet('compare_members', {**params, 'limit': limit}, {'rows': rows}, **paging)


def snapshot_series(baseline, registry):
    day = baseline.facts['date']
    selected = [baseline]
    excluded = list(registry['excluded'])
    seen = {day}
    for entry in registry['history']:
        prior = entry['date']
        try:
            if prior >= day or prior in seen:
                raise ReadingError('Historical snapshot dates must be unique and strictly earlier.')
            seen.add(prior)
            candidate = MarketSnapshot(Path(entry['facts']), prior, baseline.as_of[11:])
            checked_calendars(candidate, baseline, 'snapshot_pair')
            selected.append(candidate)
        except (OSError, ValueError, KeyError, TypeError, IndexError, AttributeError) as error:
            excluded.append({'date': prior, 'reason': str(error)})
    selected.sort(key=lambda snap: snap.facts['date'])
    valid_pct = [{code for code, item in snap.items.items() if numeric(item['pct']['value'])} for snap in selected]
    valid_amount = [{code for code, item in snap.items.items() if numeric(observed_amount(item)[0])} for snap in selected]
    pct_codes = sorted(set.intersection(*valid_pct))
    amount_codes = sorted(set.intersection(*valid_amount))
    rows = []
    for snap, pct, amount in zip(selected, valid_pct, valid_amount):
        metrics = common_indicators(snap.items, pct_codes, amount_codes)
        rows.append({'date': snap.facts['date'], 'as_of': snap.as_of, 'source_sha256': snap.revision,
                     'coverage': {'return': coverage(snap.facts['universe']['requested_symbols'], len(pct_codes)),
                                  'amount': coverage(snap.facts['universe']['requested_symbols'], len(amount_codes)),
                                  'available_return': len(pct), 'available_amount': len(amount)},
                     'metrics': {name: metrics[name] for name in SERIES_UNITS}})
    present = {row['date'] for row in rows}
    calendar = set(baseline.facts['source_provenance']['daily']['calendar'])
    first = min([row['date'] for row in rows] + [entry['date'] for entry in excluded])
    missing_dates = sorted({date for date in calendar if first <= date <= day} - present)
    errors = {}
    if excluded:
        errors['excluded_snapshots'] = '部分登记快照读取或同口径校验失败，详见 excluded。'
    if missing_dates:
        errors['missing_calendar_dates'] = '选定范围内部分来源观测日没有可比快照。'
    if not pct_codes or not amount_codes:
        errors['common_sample'] = '部分指标没有跨日共同有效证券。'
    return baseline._packet('series', {'date': day, 'time': baseline.as_of[11:], 'window': registry['window']}, {
        'rows': rows, 'excluded': excluded,
        'baseline_date': day,
        'calendar_basis': 'frozen TickFlow source observation calendar',
        'missing_calendar_date_count': len(missing_dates),
        'missing_calendar_dates': missing_dates,
        'common_sample': {
            'return_count': len(pct_codes), 'amount_count': len(amount_codes),
            'return_sample_sha256': fingerprint(json.dumps(pct_codes)),
            'amount_sample_sha256': fingerprint(json.dumps(amount_codes)),
        },
        'window': registry['window'],
        'history_basis': '登记且同一上海行情时点的可比快照，日期可不连续。',
    }, {**SERIES_UNITS, 'return_count': '家', 'amount_count': '家', 'available_return': '家', 'available_amount': '家',
        'missing_calendar_date_count': '天', 'window': '天'},
       status='partial' if errors else 'ok', errors=errors)


SERIES_UNITS = {
    'up_pct_including_flat': '百分数（3.5 表示 3.5%）',
    'median_return_pct': '百分数（3.5 表示 3.5%）',
    'covered_amount_yuan': '元',
}


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__,
        epilog='For members, reuse the same date, time, facts file, group and limit with --cursor NEXT_CURSOR.')
    parser.add_argument('date', help='Exact frozen snapshot date in YYYY-MM-DD')
    parser.add_argument('--time', required=True, help='Exact Asia/Shanghai time, HH:MM or HH:MM:SS')
    parser.add_argument('--facts', type=Path, required=True, help='Path to one frozen facts.json')
    views = parser.add_subparsers(dest='view', required=True)
    views.add_parser('series', help='Read comparable frozen snapshots from a registry passed on stdin')
    views.add_parser('summary', help='Six verified sample indicators, coverage and missing reasons')
    members = views.add_parser('members', help='Page through all members or a return group')
    members.add_argument('--group', choices=GROUPS, default='all')
    members.add_argument('--limit', type=int, default=25,
                         help=f'Rows per page, 1..{MAX_PAGE_SIZE} (default 25)')
    members.add_argument('--cursor', help='Pass the preceding members packet next_cursor verbatim')
    securities = views.add_parser('securities', help='Read specific prefixed identities, in request order')
    securities.add_argument('codes', nargs='+', metavar='CODE',
                            help=f'1..{MAX_SECURITIES} codes, each with an sh/sz/bj prefix')
    for name, help_text in (('compare', 'Compare two frozen snapshots'),
                            ('compare-members', 'Page a comparison group or return transition')):
        compare = views.add_parser(name, help=help_text)
        compare.add_argument('--to-date', required=True, help='Later snapshot date in YYYY-MM-DD')
        compare.add_argument('--to-facts', type=Path, required=True, help='Later frozen facts.json path')
        compare.add_argument('--comparison-mode', choices=('adjacent', 'snapshot_pair'), default='adjacent',
                             help='Require adjacent dates (default) or compare the two endpoint states')
    selection = compare.add_mutually_exclusive_group()
    selection.add_argument('--group', choices=MOVEMENT_GROUPS, default='common',
                           help='Sample entries/exits, common coverage or >=7%% bin movement')
    selection.add_argument('--transition', choices=RETURN_GROUPS, nargs=2, metavar=('EARLIER', 'LATER'),
                           help='Return states for common identities: up, down, flat, unknown')
    compare.add_argument('--limit', type=int, default=25, help=f'Rows per page, 1..{MAX_PAGE_SIZE}')
    compare.add_argument('--cursor', help='Repeat both snapshots, comparison mode, filter and limit with next_cursor')
    args = parser.parse_args(argv)
    try:
        snapshot = MarketSnapshot(args.facts, args.date, args.time)
        if args.view == 'series':
            result = snapshot_series(snapshot, json.load(sys.stdin))
        elif args.view == 'members':
            result = snapshot.members(args.group, args.limit, args.cursor)
        elif args.view == 'securities':
            result = snapshot.securities(args.codes)
        elif args.view in ('compare', 'compare-members'):
            other = MarketSnapshot(args.to_facts, args.to_date, args.time)
            comparison = SnapshotComparison(snapshot, other, comparison_mode=args.comparison_mode)
            result = (comparison.summary() if args.view == 'compare' else
                      comparison.members(args.group, transition=args.transition, limit=args.limit, cursor=args.cursor))
        else:
            result = snapshot.summary()
        output = json.dumps(result, ensure_ascii=False, allow_nan=False)
        code = 0
    except (OSError, ValueError, KeyError, TypeError, IndexError, AttributeError) as error:
        message = str(error) if isinstance(error, (ReadingError, OSError)) else f'Invalid request or frozen facts: {error}'
        params = {'date': args.date, 'time': args.time}
        if args.view in ('compare', 'compare-members'):
            params.update(to_date=args.to_date, comparison_mode=args.comparison_mode)
        result = packet(args.view, params, status='unavailable', errors={'request': message}, note=message)
        output = json.dumps(result, ensure_ascii=False, allow_nan=False)
        code = 2
    print(output)
    return code


if __name__ == '__main__':
    sys.exit(main())
