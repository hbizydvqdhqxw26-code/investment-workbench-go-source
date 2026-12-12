from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from market_snapshot import snapshot_series


class SnapshotSeriesTest(unittest.TestCase):
    def test_fixed_intersection_and_rejected_dates(self):
        class Snapshot:
            def __init__(self, day, values):
                self.facts = {'date': day, 'universe': {'requested_symbols': 3},
                              'source_provenance': {'daily': {'calendar': [
                                  '2026-11-02', '2026-11-03', '2026-11-04', '2026-11-05']}}}
                self.as_of = day+' 15:00:00'
                self.items = {code: {'pct': {'value': value}} for code, value in values.items()}
                self.revision = day

            def _packet(self, view, params, data, units, **extra):
                return {'data': data, **extra}

        base = Snapshot('2026-11-05', {'a': 3, 'b': 7})
        earlier = Snapshot('2026-11-02', {'a': -2, 'c': 4})
        with tempfile.TemporaryDirectory() as tmp:
            missing = Path(tmp)/'missing.json'
            def load(path, *args):
                if path == missing:
                    raise FileNotFoundError(path)
                return earlier
            with patch('market_snapshot.MarketSnapshot', side_effect=load),                  patch('market_snapshot.checked_calendars'),                  patch('market_snapshot.observed_amount', return_value=(5, None, None)):
                packet = snapshot_series(base, {'window': 250, 'excluded': [
                    {'date': '2026-11-04', 'reason': 'different clock'}], 'history': [
                    {'date': '2026-11-02', 'facts': 'earlier'},
                    {'date': '2026-11-02', 'facts': 'duplicate'},
                    {'date': '2026-11-03', 'facts': str(missing)},
                    {'date': '2026-11-06', 'facts': 'future'},
                ]})
        data = packet['data']
        self.assertEqual(packet['status'], 'partial')
        self.assertEqual(data['common_sample']['return_count'], 1)
        self.assertEqual(data['common_sample']['amount_count'], 1)
        self.assertEqual([row['metrics']['median_return_pct'] for row in data['rows']], [-2, 3])
        self.assertEqual([row['metrics']['covered_amount_yuan'] for row in data['rows']], [5, 5])
        self.assertEqual(data['missing_calendar_dates'], ['2026-11-03', '2026-11-04'])
        self.assertEqual(len(data['excluded']), 4)


if __name__ == '__main__':
    unittest.main()
