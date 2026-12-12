import json
import sqlite3
import tempfile
import unittest
from contextlib import closing
from pathlib import Path

import pandas as pd

from breadth_daily import FORMULA_VERSION, MIN_DAILY_ROWS, TICKFLOW_UNIVERSE, sync_breadth


DAY = "2026-12-01"


class SyncBreadthTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.archive = Path(temp.name) / "breadth.sqlite"
        self.inputs = pd.DataFrame({
            "date": DAY,
            "symbol": [f"sh{i:06d}" for i in range(MIN_DAILY_ROWS)],
            "close": 11.0,
            "prev_close": 10.0,
            "amount": float("nan"),
        })

    def sync(self):
        return sync_breadth(self.inputs, self.archive, 260)

    def rows(self):
        with closing(sqlite3.connect(self.archive)) as conn:
            return conn.execute("SELECT snapshot, universe, payload FROM breadth ORDER BY snapshot").fetchall()

    def payload(self):
        _, _, raw = self.rows()[0]
        return json.loads(raw)

    def seed(self, universe, raw):
        with closing(sqlite3.connect(self.archive)) as conn, conn:
            conn.execute(
                "CREATE TABLE breadth(snapshot TEXT, date TEXT, universe TEXT, payload TEXT, "
                "PRIMARY KEY(snapshot, date, universe))"
            )
            conn.execute("INSERT INTO breadth VALUES (?, ?, ?, ?)", ("earlier-snapshot", DAY, universe, raw))

    def test_all_amounts_missing(self):
        self.assertEqual(self.sync()["inserted"], 1)
        p = self.payload()
        self.assertIsNone(p["amount_yuan"])
        self.assertEqual(p["amount_valid_count"], 0)
        self.assertEqual(p["amount_missing_count"], MIN_DAILY_ROWS)

    def test_valid_actual_zero_and_partial_amount(self):
        self.inputs["amount"] = self.inputs.amount.astype(object)
        self.inputs.loc[:6, "amount"] = [0.0, float("inf"), -10.0, 23.0, float("-inf"), None, pd.NA]
        self.sync()
        p = self.payload()
        self.assertEqual(p["amount_yuan"], 23.0)
        self.assertEqual(p["amount_valid_count"], 2)
        self.assertEqual(p["amount_missing_count"], MIN_DAILY_ROWS - 2)
        self.inputs.loc[3, "amount"] = 0.0
        self.sync()
        self.assertEqual(self.payload()["amount_yuan"], 0.0)
        self.assertEqual(self.payload()["amount_valid_count"], 2)

    def test_old_tickflow_payload_is_recomputed_in_full(self):
        self.seed(TICKFLOW_UNIVERSE, '{"amount_yuan":0,"up":74,"legacy":true}')
        self.assertEqual(self.sync()["recomputed"], 1)
        self.assertEqual(len(self.rows()), 1)
        self.assertEqual(self.rows()[0][0], "earlier-snapshot")
        p = self.payload()
        self.assertEqual(p["formula_version"], FORMULA_VERSION)
        self.assertRegex(p["input_digest"], r"^[0-9a-f]{64}$")
        self.assertIsNone(p["amount_yuan"])
        self.assertEqual(p["up"], MIN_DAILY_ROWS)
        self.assertEqual(p["median_pct"], 10)
        self.assertNotIn("legacy", p)

    def test_matching_formula_and_inputs_skip_even_when_rows_are_reordered(self):
        self.sync()
        before = self.rows()
        with closing(sqlite3.connect(self.archive)) as conn, conn:
            conn.execute(
                "CREATE TRIGGER forbid_rewrite BEFORE INSERT ON breadth "
                "BEGIN SELECT RAISE(ABORT, 'unexpected rewrite'); END"
            )
        self.inputs = self.inputs.iloc[::-1]
        result = self.sync()
        self.assertEqual(result["skipped"], 1)
        self.assertEqual(result["inserted"] + result["recomputed"], 0)
        self.assertEqual(self.rows(), before)

    def test_close_and_amount_revisions_replace_entire_day(self):
        self.sync()
        first = self.payload()
        self.inputs.loc[0, "close"] = 9.0
        self.assertEqual(self.sync()["recomputed"], 1)
        second = self.payload()
        self.assertNotEqual(second["input_digest"], first["input_digest"])
        self.assertEqual(second["down"], 1)
        self.assertEqual(second["up"], MIN_DAILY_ROWS - 1)
        self.inputs.loc[0, "amount"] = 42.0
        self.assertEqual(self.sync()["recomputed"], 1)
        third = self.payload()
        self.assertNotEqual(third["input_digest"], second["input_digest"])
        self.assertEqual(third["amount_yuan"], 42.0)
        self.assertEqual(third["down"], 1)

    def test_different_formula_version_recomputes_with_same_digest(self):
        self.sync()
        first = self.payload()
        with closing(sqlite3.connect(self.archive)) as conn, conn:
            conn.execute("UPDATE breadth SET payload = ?", (json.dumps({**first, "formula_version": "v1"}),))
        self.assertEqual(self.sync()["recomputed"], 1)
        self.assertEqual(self.payload(), first)

    def test_non_tickflow_row_is_preserved(self):
        raw = '{"source": "tencent", "amount_yuan": 42}'
        self.seed("tencent_A", raw)
        self.assertEqual(self.sync()["skipped"], 1)
        self.assertEqual(self.rows(), [("earlier-snapshot", "tencent_A", raw)])

        with closing(sqlite3.connect(self.archive)) as conn, conn:
            conn.execute("INSERT INTO breadth VALUES (?, ?, ?, ?)", ("tickflow", DAY, TICKFLOW_UNIVERSE, "{}"))
        self.assertEqual(self.sync()["recomputed"], 1)
        self.assertEqual(self.rows()[0], ("earlier-snapshot", "tencent_A", raw))
        self.assertEqual(json.loads(self.rows()[1][2])["formula_version"], FORMULA_VERSION)
