"""Evaluate the candidate observation over every pair in a frozen window plan."""
from __future__ import annotations

import argparse
from collections import Counter
import json
from pathlib import Path
import sys

from market_snapshot import (CANDIDATE_ID, CANDIDATE_VERSION, COMPARE_UNITS, TIMEZONE,
                             MarketSnapshot, ReadingError, SnapshotComparison,
                             candidate_observation, canonical_as_of, fingerprint, packet)


PURPOSES = ('development_example', 'new_date_check')
OUTCOMES = {True: 'matched', False: 'unmatched', None: 'unknown'}
INPUT_ERRORS = (OSError, ValueError, TypeError, KeyError, AttributeError, IndexError)


def load_plan(path):
    raw = path.read_bytes()
    plan = json.loads(raw)
    if plan['schema_version'] != 1 or plan['candidate_version'] != CANDIDATE_VERSION:
        raise ReadingError('Unsupported window plan schema or candidate version.')
    days = plan['days']
    dates = [day['date'] for day in days]
    clock = plan['time']
    for day in days:
        canonical_as_of(day['date'], clock)
        if day['facts'] is not None and not isinstance(day['facts'], str):
            raise ReadingError('Window plan facts must be a path or null.')
    if len(dates) < 2 or dates != sorted(set(dates)):
        raise ReadingError('Window plan requires at least two strictly increasing dates.')
    expected_pairs = list(zip(dates, dates[1:]))
    pairs = plan['pairs']
    if [(pair['earlier'], pair['later']) for pair in pairs] != expected_pairs:
        raise ReadingError('Window plan pairs must match every consecutive planned date pair in order.')
    if any(pair['purpose'] not in PURPOSES for pair in pairs):
        raise ReadingError(f'Window plan purpose must be one of {PURPOSES}.')
    return plan, fingerprint(raw)


def day_input(root, day, clock):
    entry = {'date': day['date'], 'facts': day['facts'], 'source_sha256': None}
    if day['facts'] is None:
        return {**entry, 'status': 'missing', 'reason': '窗口计划未提供事实原件'}, None
    path = root / day['facts']
    try:
        snapshot = MarketSnapshot(path, day['date'], clock)
        return {**entry, 'status': 'available', 'source_sha256': snapshot.revision,
                'snapshot': snapshot.source()}, snapshot
    except FileNotFoundError:
        return {**entry, 'status': 'missing', 'reason': '指定事实原件不存在'}, None
    except INPUT_ERRORS as error:
        try:
            entry['source_sha256'] = fingerprint(path.read_bytes())
        except OSError:
            pass
        return {**entry, 'status': 'rejected', 'reason': str(error)}, None


def pair_result(pair, left, right, earlier, later, index):
    row = {**pair, 'candidate_observation': None}
    invalid = {side: entry['reason'] for side, entry in (('earlier', left), ('later', right))
               if entry['status'] != 'available'}
    if invalid:
        status = 'rejected' if 'rejected' in (left['status'], right['status']) else 'missing'
        return {**row, 'status': status, 'input_errors': invalid}
    try:
        comparison = SnapshotComparison(earlier, later)
        common = comparison.common_sample()
        candidate = candidate_observation(common['earlier'], common['later'])
    except INPUT_ERRORS as error:
        return {**row, 'status': 'rejected', 'input_errors': {'comparison': str(error)}}
    for condition in candidate['conditions'].values():
        for side, pointer in condition['evidence'].items():
            condition['evidence'][side] = pointer.replace('/data/', f'/data/pairs/{index}/', 1)
    return {**row, 'status': 'evaluated', 'outcome': OUTCOMES[candidate['value']],
            'calendar': comparison.calendar, 'common_sample': common,
            'identity_count': comparison.identity_counts(),
            'candidate_observation': candidate}


def run(path):
    path = Path(path).resolve()
    plan, revision = load_plan(path)
    left, earlier = day_input(path.parent, plan['days'][0], plan['time'])
    inputs, pairs = [left], []
    for i, (pair, day) in enumerate(zip(plan['pairs'], plan['days'][1:])):
        right, later = day_input(path.parent, day, plan['time'])
        inputs.append(right)
        pairs.append(pair_result(pair, left, right, earlier, later, i))
        left, earlier = right, later
    statuses = Counter(row['status'] for row in pairs)
    outcomes = Counter(row['outcome'] for row in pairs if row['status'] == 'evaluated')
    counts = {'planned': len(pairs), **{k: statuses[k] for k in ('evaluated', 'missing', 'rejected')},
              **{k: outcomes[k] for k in OUTCOMES.values()}}
    issues = {f'{row["earlier"]}/{row["later"]}': row['status'] for row in pairs
              if row['status'] != 'evaluated'}
    return packet('observe_batch', {'manifest': str(path)}, status='partial' if issues else 'ok',
                  provider='tickflow' if statuses['evaluated'] else None, errors=issues,
                  note='固定窗口描述性检查。开发样例与新增日期检查分别标记。',
                  units={**COMPARE_UNITS, 'counts': '次'}, data={
                      'manifest_sha256': revision, 'candidate_id': CANDIDATE_ID,
                      'candidate_version': CANDIDATE_VERSION, 'timezone': TIMEZONE,
                      'time': plan['time'], 'inputs': inputs, 'counts': counts, 'pairs': pairs})


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--manifest', type=Path, required=True, help='Frozen window plan JSON')
    args = parser.parse_args(argv)
    try:
        result = run(args.manifest)
        output = json.dumps(result, ensure_ascii=False, allow_nan=False)
        code = 0
    except INPUT_ERRORS as error:
        result = packet('observe_batch', {'manifest': str(args.manifest)}, status='unavailable',
                        errors={'request': str(error)}, note=str(error))
        output = json.dumps(result, ensure_ascii=False, allow_nan=False)
        code = 2
    print(output)
    return code


if __name__ == '__main__':
    sys.exit(main())
