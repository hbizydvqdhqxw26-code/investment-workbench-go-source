import json
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path

import pandas as pd
import pyarrow as pa
import pyarrow.parquet as pq

from acquire import digest
from historical_bars import historical_bars, manifest_coverage


class HistoricalBarsTest(unittest.TestCase):
    day = '2026-11-04'
    code = 'sh600519'

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        plan = {'period': '5m', 'start': self.day, 'end': '2026-11-05',
                'universe': {'members': [self.code], 'calendar': [self.day, '2026-11-05']}}
        (self.root/'plan.json').write_text(json.dumps(plan), encoding='utf-8')
        row = dict(symbol=self.code, date=self.day, time='09:35', open=1470., high=1480.6,
                   low=1458., close=1474., volume=6735., amount=991534725.,
                   quality='ok', source_version='fixture', fetched_at='2026-11-09T12:00:00+08:00',
                   volume_unit='hands', amount_unit='yuan')
        frame = pd.DataFrame([row, dict(row, time='09:45')])
        pq.write_table(pa.Table.from_pandas(frame, preserve_index=False), self.root/'bars.parquet')
        self.manifest = {'status': 'acquired', 'snapshot': 'fixture', 'requests': [
            dict(kind='bars', start=self.day, end=self.day, symbols=['600519.SH'],
                 coverage={'trading_dates': [self.day]}, files=[dict(path='bars.parquet', dates=[self.day])]),
            dict(kind='bars', start='2026-11-05', end='2026-11-05', symbols=['600519.SH'],
                 quality={'missing_response_symbols': ['600519.SH']}, files=[]),
        ]}
        (self.root/'manifest.json').write_text(json.dumps(self.manifest), encoding='utf-8')

    def query(self, end=None, clock='09:41:00', code=None):
        return historical_bars(self.root, dict(code=code or self.code, period='5m',
                                              start_date=self.day, end_date=end or self.day, time=clock))

    def test_cutoff_and_missing_interval(self):
        packet = self.query()
        self.assertEqual(packet['status'], 'partial')
        self.assertEqual(packet['data']['evidence']['mode'], 'retrospective')
        self.assertIn('completed bars only', packet['data']['evidence']['time_basis'])
        self.assertEqual(packet['as_of'], self.day+' 09:35:00')
        self.assertEqual(packet['data']['evidence']['missing_intervals'], {self.day: ['09:40']})
        self.assertEqual([r['time'] for r in packet['data']['current_state']['rows']], ['09:35'])

    def test_missing_response_without_false_complete_coverage(self):
        packet = self.query(end='2026-11-05')
        self.assertEqual(packet['status'], 'partial')
        evidence = packet['data']['evidence']
        self.assertEqual(evidence['missing_dates'], ['2026-11-05'])
        self.assertEqual(evidence['missing_response_windows'], [
            dict(start_date='2026-11-05', end_date='2026-11-05')])

    def test_unregistered_security_unavailable_and_before_session_empty(self):
        packet = self.query(code='sh600001')
        self.assertEqual(packet['status'], 'unavailable')
        self.assertIsNone(packet['data'])
        self.assertIn('requested_coverage', packet['errors'])
        empty = self.query(clock='09:34:59')
        self.assertEqual(empty['status'], 'empty')
        self.assertEqual(empty['data']['current_state']['rows'], [])

    def test_manifest_coverage_keeps_planned_and_recorded_dates_separate(self):
        self.manifest.update(period='5m', source='tickflow')
        (self.root/'manifest.json').write_text(json.dumps(self.manifest), encoding='utf-8')
        path = self.root/'plan.json'
        plan = json.loads(path.read_text(encoding='utf-8'))
        plan['adjustment'] = 'none'
        path.write_text(json.dumps(plan), encoding='utf-8')
        (self.root/'bars.parquet').unlink()
        directory = manifest_coverage(self.root, '5m')
        self.assertEqual(directory['status'], 'manifest_registered')
        self.assertEqual(directory['manifest']['date_span']['end_date'], self.day)
        self.assertEqual(directory['manifest']['observed_trading_day_count'], 1)
        self.assertEqual(directory['request_plan']['end_date'], '2026-11-05')
        self.assertEqual(directory['response_quality']['missing_response_entries'], 1)
        self.assertEqual(directory['query']['args']['end_date'], self.day)
        with self.assertRaises(ValueError):
            manifest_coverage(self.root, '1d')
        (self.root/'manifest.json').write_text('{', encoding='utf-8')
        with self.assertRaises(ValueError):
            manifest_coverage(self.root, '5m')

    def test_publication_replaces_whole_day_and_request_evidence(self):
        updates = self.root/'updates'
        updates.mkdir()
        with self.assertRaises(FileNotFoundError):
            historical_bars(self.root, dict(code=self.code, period='5m', start_date=self.day,
                            end_date=self.day, time='09:41:00'), updates)
        (updates/'manifest.json').write_text('[]', encoding='utf-8')
        with self.assertRaises(ValueError):
            historical_bars(self.root, dict(code=self.code, period='5m', start_date=self.day,
                            end_date=self.day, time='09:41:00'), updates)

        newer = '2026-11-06'
        dates = [self.day, newer]
        for day in dates:
            site = updates/day/'5m'
            site.mkdir(parents=True)
            plan = dict(period='5m', start=day, end=day,
                        universe=dict(calendar=[day], members=[self.code]))
            (site/'plan.json').write_text(json.dumps(plan), encoding='utf-8')
            requests = []
            if day == newer:
                original = pq.read_table(self.root/'bars.parquet').to_pandas().iloc[:1]
                published_rows = pd.concat([original.assign(date=day, close=1234., time='09:35'),
                                            original.assign(date=day, close=1235., time='09:50'),
                                            original.assign(date=day, symbol='sh600001')])
                pq.write_table(pa.Table.from_pandas(published_rows), site/'bars.parquet')
                requests = [dict(kind='bars', start=day, end=day, symbols=['600519.SH', '600001.SH'],
                                 files=[dict(path='bars.parquet', dates=[day])])]
            (site/'manifest.json').write_text(json.dumps(dict(status='acquired', snapshot=day,
                                                               requests=requests)), encoding='utf-8')
        index = dict(days={day: dict(status='published', attempt=day, published_at='2026-11-09T12:00:00+08:00')
                           for day in dates})
        index['days']['2026-11-09'] = dict(status='validation_failed', reason='volume mismatch',
                                           omitted_response_count=12)
        (updates/'manifest.json').write_text(json.dumps(index), encoding='utf-8')
        plan = json.loads((self.root/'plan.json').read_text(encoding='utf-8'))
        (self.root/'plan.json').write_text(json.dumps(dict(plan, adjustment='none')), encoding='utf-8')
        (self.root/'manifest.json').write_text(json.dumps(dict(self.manifest, period='5m', source='tickflow')), encoding='utf-8')
        def read(day):
            return historical_bars(self.root, dict(code=self.code, period='5m', start_date=day,
                                   end_date=day, time='09:40:00'), updates)

        with patch('published_inputs.checked_publication') as verify:
            absent = read(self.day)
            self.assertEqual(absent['status'], 'unavailable')
            self.assertIn('requested_coverage', absent['errors'])
            self.assertIn(self.day, absent['errors']['source_revision'])
            replacement = read(newer)
            self.assertEqual(replacement['status'], 'partial')  # 09:40 genuinely missing
            self.assertNotIn('archive_window', replacement['errors'])
            self.assertNotIn('missing_responses', replacement['errors'])
            self.assertEqual([r['close'] for r in replacement['data']['current_state']['rows']], [1234.])
            self.assertEqual(replacement['as_of'], newer+' 09:35:00')
            for day in dates:
                index['days'][day]['files'] = [dict(path=f'{day}/5m/manifest.json')]
            (updates/'manifest.json').write_text(json.dumps(index), encoding='utf-8')
            directory = manifest_coverage(self.root, '5m', updates)
            self.assertEqual(directory['query']['args']['end_date'], newer)
            self.assertEqual(directory['updates']['failed_count'], 1)
            self.assertTrue(all(call.args[1] != '2026-11-09' for call in verify.call_args_list))

    def test_indexed_actual_rows_supersede_and_hashes_are_checked(self):
        tail = '2026-11-06'
        entries = []
        original = pq.read_table(self.root/'bars.parquet').to_pandas().iloc[:1]
        for name, priority, first, last, rows in (
            ('base', 0, self.day, '2026-11-05', original),
            ('tail', 10, self.day, tail, pd.concat([
                original.assign(close=2000),
                original.assign(date=tail, close=3000),
                original.assign(date=tail, time='09:45'),
            ])),
        ):
            site = self.root/name
            site.mkdir()
            file = site/'bars.parquet'
            pq.write_table(pa.Table.from_pandas(rows), file)
            plan = dict(period='5m', start=first, end=last, adjustment='none',
                        universe=dict(members=[self.code], calendar=[]))
            (site/'plan.json').write_text(json.dumps(plan), encoding='utf8')
            manifest = dict(status='acquired', source='tickflow', period='5m', snapshot=name,
                            requests=[dict(kind='bars', start=first, end=last, symbols=['600519.SH'],
                                           files=[dict(path=file.name, dates=sorted(set(rows.date)),
                                                       sha256=digest(file))])])
            (site/'manifest.json').write_text(json.dumps(manifest), encoding='utf8')
            entries.append(dict(path=name, priority=priority, period='5m', start=first, end=last,
                                manifest_sha256=digest(site/'manifest.json')))
        index = self.root/'dataset-index.json'
        index.write_text(json.dumps(dict(schema_version=1, merge_key=['symbol','date','time'],
                                         datasets=entries)), encoding='utf8')
        (self.root/'known-anomalies.json').write_text(json.dumps([
            dict(symbol=self.code, date=tail, issues=['volume_mismatch'])]), encoding='utf8')
        def read(start, end):
            return historical_bars(self.root/'base', dict(code=self.code, period='5m', start_date=start,
                end_date=end, time='09:39:00'), None, index, self.root)
        replaced = read(self.day,self.day)
        self.assertEqual([row['close'] for row in replaced['data']['current_state']['rows']], [2000])
        latest = read(tail,tail)
        self.assertEqual(latest['status'], 'partial')
        self.assertEqual(latest['as_of'], tail+' 09:35:00')
        evidence = latest['data']['evidence']
        self.assertEqual(evidence['base_source_revision'], 'base')
        self.assertEqual(evidence['source_revision'], 'dataset-index:'+digest(index))
        self.assertNotIn('archive_window', latest['errors'])
        row, = latest['data']['current_state']['rows']
        self.assertEqual((row['close'], row['dataset']), (3000, 'tail'))
        self.assertIn('cross_period_anomalies', latest['errors'])
        coverage = manifest_coverage(self.root/'base', '5m', None, index, self.root)
        self.assertEqual(coverage['query']['args']['end_date'], tail)
        with self.assertRaisesRegex(ValueError,'baseline'):
            manifest_coverage(self.root/'tail', '5m', None, index, self.root)
        file.write_bytes(b'invalid')
        with self.assertRaisesRegex(ValueError,'Changed Parquet shard'):
            read(tail,tail)
        (site/'manifest.json').write_text('{}',encoding='utf8')
        with self.assertRaisesRegex(ValueError,'Changed dataset manifest'):
            read(tail,tail)


if __name__ == '__main__':
    unittest.main()
