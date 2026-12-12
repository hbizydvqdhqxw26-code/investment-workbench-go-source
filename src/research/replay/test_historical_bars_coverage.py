"""Read-only coverage checks do not need to read published parquet payloads."""
import tempfile
import unittest
from pathlib import Path

from acquire import digest, save
from historical_bars import manifest_coverage
from published_inputs import checked_publication


class HistoricalBarsCoverageTest(unittest.TestCase):
    def test_directory_checks_manifests_and_presence_without_reading_payload(self):
        day = '2026-11-25'
        with tempfile.TemporaryDirectory() as temp:
            fixture = Path(temp)
            base, updates = fixture / 'base', fixture / 'updates'
            save(base / 'plan.json', {'period': '5m', 'start': day, 'end': day, 'adjustment': 'none'})
            save(base / 'manifest.json', {
                'status': 'acquired', 'source': 'tickflow', 'snapshot': 'fixture',
                'period': '5m', 'requests': [],
            })
            manifests = []
            for period in ('1d', '5m'):
                path = updates / day / period / 'manifest.json'
                payload = path.with_name('bars.parquet')
                path.parent.mkdir(parents=True)
                payload.write_bytes(b'published bytes')
                save(path, {'status': 'acquired', 'requests': [
                    {'files': [{'path': payload.name, 'sha256': digest(payload)}]},
                ]})
                manifests.append({'path': path.relative_to(updates).as_posix(), 'sha256': digest(path)})
            record = {'date': day, 'status': 'published', 'attempt': day,
                      'published_at': day + 'T16:00:00+08:00', 'files': manifests}
            save(updates / 'manifest.json', {'days': {day: record}})
            checked_publication(updates, day, record)
            payload.write_bytes(b'corrupted data!')
            coverage = manifest_coverage(base, '5m', updates)
            self.assertEqual(coverage['updates']['verification'], 'manifest_hash_and_file_presence')
            self.assertEqual(coverage['updates']['published_dates'], [day])
            with self.assertRaisesRegex(ValueError, 'evidence changed'):
                checked_publication(updates, day, record)
            payload.unlink()
            coverage = manifest_coverage(base, '5m', updates)
            self.assertEqual(coverage['updates']['entries'][0]['status'], 'unreadable')
            self.assertFalse(coverage['updates']['published_dates'])
