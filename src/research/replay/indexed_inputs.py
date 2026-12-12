"""Read indexed supplemental bars using the existing single-symbol range reader."""
import hashlib
import json
from pathlib import Path

from acquire import read_manifest


def relative_path(root, name):
    raw = Path(name)
    path = (root / raw).resolve()
    if raw.is_absolute() or not path.is_relative_to(root):
        raise ValueError('Dataset path must stay within the configured root')
    return path


def dataset_index(index_path, project_root, period, base):
    if index_path is None and project_root is None:
        return None
    if not index_path or not project_root:
        raise ValueError('bars_dataset_index and bars_dataset_root must be configured together')
    index_path = Path(index_path)
    project_root = Path(project_root).resolve()
    data = index_path.read_bytes()
    index = json.loads(data)
    if index['schema_version'] != 1 or index['merge_key'] != ['symbol', 'date', 'time']:
        raise ValueError('Unsupported bars dataset index')
    entries = []
    seen = set()
    for item in index['datasets']:
        if item['period'] not in ('1d', '5m') or type(item['priority']) is not int or item['priority'] < 0 or item['start'] > item['end']:
            raise ValueError('Invalid bars dataset entry')
        path = relative_path(project_root, item['path'])
        if (item['period'], path) in seen:
            raise ValueError('Duplicate bars dataset entry')
        seen.add((item['period'], path))
        if item['period'] == period:
            entries.append((item, path))
    baseline = [(item, path) for item, path in entries if item['priority'] == 0]
    if len(baseline) != 1 or baseline[0][1] != Path(base).resolve():
        raise ValueError(f'Dataset index baseline does not match configured {period} root')
    anomalies = json.loads(index_path.with_name('known-anomalies.json').read_bytes())
    if not isinstance(anomalies, list):
        raise ValueError('Invalid cross-period anomaly list')
    for entry in anomalies:
        if not all(field in entry for field in ('symbol', 'date', 'issues')):
            raise ValueError('Invalid cross-period anomaly record')
    return {
        'sha256': hashlib.sha256(data).hexdigest(),
        'entries': sorted(entries, key=lambda pair: pair[0]['priority']),
        'anomalies': anomalies,
    }


def indexed_manifest(item, path):
    manifest, plan = read_manifest(path, expected_hash=item['manifest_sha256'])
    if plan['period'] != item['period'] or manifest['period'] != item['period']:
        raise ValueError('Indexed manifest period does not match dataset entry')
    if plan['start'] != item['start'] or plan['end'] != item['end']:
        raise ValueError('Indexed manifest plan bounds do not match dataset entry')
    return manifest, plan


def manifest_dates(manifest):
    return {day for rec in manifest['requests'] if rec['kind'] == 'bars'
            for file in rec['files'] if file['path'].endswith('.parquet') for day in file['dates']}


def supplement_rows(frame, index, first, last, clock, code):
    import pandas as pd
    from bars import read_range

    parts = [frame]
    requests = []
    sources = []
    calendar = set()
    bounds = []
    for item, path in index['entries']:
        if item['priority'] == 0 or item['end'] < first or item['start'] > last:
            continue
        manifest = indexed_manifest(item, path)
        recorded = {day for day in manifest_dates(manifest[0]) if first <= day <= last}
        incoming, meta = read_range(path, first, last, clock, symbols=[code], inputs=manifest,
                                    verify_parquet=True)
        calendar.update(recorded)
        requests.extend((item['path'], request) for request in meta['matched_requests'])
        bounds.extend((day, day) for day in recorded)
        if len(incoming):
            parts.append(incoming.assign(dataset=item['path']))
            sources.append(item)
    if len(parts) > 1:
        frame = pd.concat(parts, ignore_index=True).drop_duplicates(
            ['symbol', 'date', 'time'], keep='last').sort_values(['date', 'time']).reset_index(drop=True)
    return frame, requests, sources, calendar, bounds
