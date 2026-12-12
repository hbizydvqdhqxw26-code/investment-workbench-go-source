"""Overlay whole published day revisions over base history, with explicit precedence."""
from datetime import datetime
import hashlib
import json
from pathlib import Path

from acquire import digest, load, valid_receipt


def publication_index(root, *, required=False):
    if root is None:
        return None
    path = Path(root)/'manifest.json'
    if not required and not path.exists():
        return None
    data = path.read_bytes()
    index = json.loads(data)
    if not isinstance(index, dict) or not isinstance(index.get('days'), dict) or not isinstance(index.get('attempts', {}), dict):
        raise ValueError('Invalid publication index')
    for entries in (index['days'], index.get('attempts', {})):
        for day, entry in entries.items():
            if datetime.fromisoformat(day).date().isoformat() != day or not isinstance(entry, dict) or not entry.get('status'):
                raise ValueError('Invalid publication index entry')
    return {'index': index, 'sha256': hashlib.sha256(data).hexdigest()}


def verify_publication(root, publication, *, hash_receipts=True):
    root = Path(root)
    for entry in publication['files']:
        path = root / entry['path']
        if not path.is_file() or digest(path) != entry['sha256']:
            raise ValueError('Published daily manifest hash mismatch')
        manifest = load(path)
        if manifest['status'] != 'acquired':
            raise ValueError('Published daily evidence changed')
        for receipt in manifest['requests']:
            if hash_receipts:
                valid = valid_receipt(path.parent, receipt)
            else:
                valid = all((path.parent / item['path']).is_file() for item in receipt.get('files', []))
            if not valid:
                raise ValueError('Published daily evidence changed')


def checked_publication(root, day, record, *, hash_receipts=True):
    expected = {f"{record['attempt']}/{period}/manifest.json" for period in ('1d', '5m')}
    if record['date'] != day or {entry['path'] for entry in record['files']} != expected:
        raise ValueError('Published day or period manifest does not match the index')
    verify_publication(root, record, hash_receipts=hash_receipts)


def overlay(frame,meta,root,first,last,clock='15:00',strict=False,publication=None, *, symbols=None):
    if publication is None: return frame,meta,None
    import pandas as pd
    from bars import read_range, cutoff_at, assert_time
    root=Path(root);index=publication['index'];cutoff=cutoff_at(last,clock);parts=[frame];applied=[];factor_root=None
    period=meta['period']
    universe=meta['universe'];calendar=set(meta['calendar']); overrides={}
    for day,pub in sorted(index['days'].items()):
        if not first<=day<=last or pub.get('status')!='published': continue
        if strict and datetime.fromisoformat(pub['published_at'])>cutoff: continue
        checked_publication(root, day, pub)
        path=root/pub['attempt']/period
        updated,up_meta=read_range(path,day,day,clock if day==last else '15:00',strict,symbols=symbols)
        if up_meta['period'] != period or updated.date.ne(day).any():
            raise ValueError('Published bars do not match the selected day and period')
        if symbols is not None:
            overrides[day] = up_meta['matched_requests']
        # Replace every base symbol on the date, including explicit absence in the new revision.
        parts=[p[p.date!=day] for p in parts]+[updated]
        applied.append({'date':day,'publication':pub,'dataset_revision':up_meta['source_revision']})
        calendar.update(up_meta['calendar'])
        if day==last:
            universe=up_meta['universe'];factor_root=root/pub['attempt']/'5m'
    if not applied: return frame,meta,None
    out=pd.concat(parts,ignore_index=True).sort_values(['symbol','date','time'],kind='stable').reset_index(drop=True)
    if out.duplicated(['symbol','date','time']).any(): raise ValueError('Duplicate day revision after publication selection')
    assert_time(out,cutoff,strict)
    return out,{**meta,'universe':universe,'requested_symbols':len(universe['members']),
                'calendar':sorted(calendar),'published_day_overrides':applied,
                **({'published_requests': overrides} if symbols is not None else {}),
                'publication_index_sha256':publication['sha256'],
                'revision_precedence':'published whole day supersedes base for every symbol; no per-symbol fallback'},factor_root


def publication_summary(root, publication, period):
    index = publication['index']
    records = []
    published = set()
    for kind, entries in (('day', index['days']), ('attempt', index.get('attempts', {}))):
        for day, record in sorted(entries.items()):
            status = record['status']
            item = {'date': day, 'status': status, 'kind': kind}
            if kind == 'day' and status == 'published':
                try:
                    checked_publication(root, day, record, hash_receipts=False)
                    published.add(day)
                    item.update(published_at=record['published_at'],
                                manifest=next(f for f in record['files'] if f['path'].endswith(f'/{period}/manifest.json')))
                except (OSError, ValueError, KeyError, TypeError, StopIteration) as error:
                    published.discard(day)
                    item.update(status='unreadable', reason=str(error))
            else:
                item.update(reason=record.get('reason') or record.get('error_type'),
                            omitted_response_count=record.get('omitted_response_count'),
                            volume_mismatch_count=record.get('comparison', {}).get('summary', {}).get('volume_mismatch'),
                            attempt=record.get('attempt'))
            records.append(item)
    return {'index_sha256': publication['sha256'], 'verification': 'manifest_hash_and_file_presence',
            'published_dates': sorted(published),
            'published_count': len(published), 'failed_count': sum(
                item['status'] in {'failed','validation_failed','unreadable'} for item in records),
            'entries': records}
