"""每日全市场广度同步：从本机 TickFlow 日线（基础库 + 已发布日更）计算最近 260 个交易日的
涨/跌/平、九档分布、涨跌中位数（median_pct）与全市场成交额（amount_yuan），增量写入广度归档库。

- 新交易日直接写入；
- TickFlow 行按有效输入签名与公式版本判定是否整日重算；
- 其他来源（如复盘重建 / 腾讯全市场）已存在的交易日保持不动。

运行：
  src/research/.venv/Scripts/python.exe -B -X utf8 replay/breadth_daily.py \
      --project D:/workspace/projects/2026-11_guanlan \
      --archive D:/workspace/projects/2026-11_market-archive/assets/breadth/market.sqlite
"""
import argparse
import hashlib
import json
import sqlite3
import sys
from contextlib import closing
from pathlib import Path

import numpy as np
import pandas as pd

FORMULA_VERSION = "tickflow-breadth-v2"
TICKFLOW_UNIVERSE = "tickflow_A_traded_including_ST_BJ"
MIN_DAILY_ROWS = 1000

BINS = [
    (-1e9, -7, "le_n7"),
    (-7, -5, "n7_n5"),
    (-5, -3, "n5_n3"),
    (-3, 0, "n3_0"),
    (0, 3, "0_3"),
    (3, 5, "3_5"),
    (5, 7, "5_7"),
    (7, 1e9, "ge_7"),
]


def bin_of(p: float) -> str:
    if p == 0:
        return "flat"
    for lo, hi, key in BINS:
        if lo < p <= hi:
            return key
    return "ge_7" if p > 0 else "le_n7"


def load_tickflow_daily(project: Path, updates_root: Path) -> pd.DataFrame:
    import pyarrow.dataset as ds

    parts = []
    daily_root = project / "assets/research/replay/data/daily"
    for yr in sorted(daily_root.glob("year=202[5-9]")):
        if yr.is_dir():
            parts.append(ds.dataset(str(yr), format="parquet"))
    if not parts:
        raise FileNotFoundError(f"未找到 TickFlow 基础日线目录：{daily_root}")
    base_df = ds.dataset(parts).to_table(
        columns=["symbol", "date", "close", "amount", "quality"],
        filter=ds.field("date") >= "2025-01-01",
    ).to_pandas()

    frames = [base_df]
    manifest_path = updates_root / "manifest.json"
    if manifest_path.exists():
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        for day, rec in sorted((manifest.get("days") or {}).items()):
            if rec.get("status") != "published" or day < "2026-11-09":
                continue
            attempt_1d = updates_root / rec["attempt"] / "1d"
            if not attempt_1d.exists():
                continue
            yr_dirs = [p for p in attempt_1d.glob("year=*") if p.is_dir()]
            if not yr_dirs:
                continue
            u = ds.dataset([ds.dataset(str(p), format="parquet") for p in yr_dirs]).to_table(
                columns=["symbol", "date", "close", "amount", "quality"],
            ).to_pandas()
            frames.append(u)

    df = pd.concat(frames, ignore_index=True)
    df = df[(df.quality == "ok") & np.isfinite(df.close) & (df.close > 0)].copy()
    df = df.drop_duplicates(subset=["symbol", "date"], keep="last")
    df = df.sort_values(["symbol", "date"])
    df["prev_close"] = df.groupby("symbol")["close"].shift(1)
    return df[df.prev_close > 0].copy()


def breadth_input_digest(g: pd.DataFrame) -> str:
    inputs = [
        (str(symbol), float(close), float(prev_close), None if pd.isna(amount) else float(amount))
        for symbol, close, prev_close, amount in g.itertuples(index=False, name=None)
    ]
    canonical = json.dumps(inputs, separators=(",", ":"), allow_nan=False)
    return hashlib.sha256(canonical.encode("utf-8")).hexdigest()


def has_current_signature(raw: str, digest: str) -> bool:
    try:
        payload = json.loads(raw)
    except (TypeError, json.JSONDecodeError):
        return False
    return (
        isinstance(payload, dict)
        and payload.get("formula_version") == FORMULA_VERSION
        and payload.get("input_digest") == digest
    )


def build_payload(g: pd.DataFrame, digest: str) -> dict:
    pct = (g.close / g.prev_close - 1.0) * 100.0
    up = int((pct > 0).sum())
    down = int((pct < 0).sum())
    flat = int((pct == 0).sum())
    n = up + down + flat
    bins = {k: 0 for _, _, k in BINS}
    bins["flat"] = flat
    for p in pct[pct != 0]:
        bins[bin_of(float(p))] += 1
    median_pct = round(float(pct.median()), 4)
    amount_valid_count = int(g.amount.count())
    return {
        "up": up,
        "down": down,
        "flat": flat,
        "n": n,
        "validCount": n,
        "uniqueCount": n,
        "median_pct": median_pct,
        "provider": "tickflow_daily_history",
        "formula_version": FORMULA_VERSION,
        "input_digest": digest,
        "caliber": "tickflow_daily_close_previous_close_required",
        "scopeNote": "TickFlow 日线按前收盘计算；缺前收盘的证券计入缺失",
        "amount_yuan": float(g.amount.sum()) if amount_valid_count else None,
        "amount_valid_count": amount_valid_count,
        "amount_missing_count": len(g) - amount_valid_count,
        "bins": bins,
        "conservation": {
            "ok": sum(bins.values()) == n,
            "bin_sum": sum(bins.values()),
            "up_down_flat": n,
            "up_bins": bins["0_3"] + bins["3_5"] + bins["5_7"] + bins["ge_7"],
            "down_bins": bins["n3_0"] + bins["n5_n3"] + bins["n7_n5"] + bins["le_n7"],
        },
        "units": {"amount_yuan": "yuan", "pct": "percent"},
    }


def sync_breadth(df: pd.DataFrame, archive_path: Path, window: int) -> dict:
    dates = sorted(df.date.unique())[-max(1, window):]
    archive_path.parent.mkdir(parents=True, exist_ok=True)
    inserted = recomputed = skipped = 0

    with closing(sqlite3.connect(archive_path)) as conn, conn:
        # Read the existing signatures under the same write transaction as replacement.
        conn.execute("BEGIN IMMEDIATE")
        conn.execute(
            "CREATE TABLE IF NOT EXISTS breadth("
            "snapshot TEXT, date TEXT, universe TEXT, payload TEXT, "
            "PRIMARY KEY(snapshot, date, universe))"
        )
        tickflow_rows: dict[str, list[tuple[str, str]]] = {}
        other_dates = set()
        if dates:
            for snap, day, universe, raw in conn.execute(
                "SELECT snapshot, date, universe, payload FROM breadth WHERE date BETWEEN ? AND ?",
                (dates[0], dates[-1]),
            ):
                if universe == TICKFLOW_UNIVERSE:
                    tickflow_rows.setdefault(day, []).append((snap, raw))
                else:
                    other_dates.add(day)

        for day, group in df[df.date.isin(dates)].groupby("date", sort=True):
            existing = tickflow_rows.get(day, [])
            if not existing and day in other_dates:
                skipped += 1
                continue

            g = group.loc[
                np.isfinite(group.close) & np.isfinite(group.prev_close)
                & (group.close > 0) & (group.prev_close > 0),
                ["symbol", "close", "prev_close", "amount"],
            ].copy()
            amount = pd.to_numeric(g.amount, errors="coerce")
            g["amount"] = amount.where(np.isfinite(amount) & (amount >= 0)) + 0.0
            g = g.sort_values(["symbol", "close", "prev_close", "amount"])
            if len(g) < MIN_DAILY_ROWS:
                continue

            digest = breadth_input_digest(g)
            snapshots = [snap for snap, raw in existing if not has_current_signature(raw, digest)]
            if existing and not snapshots:
                skipped += 1
                continue
            if not existing:
                snapshots = ["tickflow-daily-history-" + day.replace("-", "")]
                inserted += 1
            else:
                recomputed += 1
            payload = build_payload(g, digest)
            raw = json.dumps(payload, ensure_ascii=False, allow_nan=False)
            conn.executemany(
                "INSERT OR REPLACE INTO breadth(snapshot,date,universe,payload) VALUES(?,?,?,?)",
                [(snap, day, TICKFLOW_UNIVERSE, raw) for snap in snapshots],
            )

        total_dates, min_date, max_date = conn.execute(
            "SELECT COUNT(DISTINCT date), MIN(date), MAX(date) FROM breadth"
        ).fetchone()
    return {
        "status": "done",
        "inserted": inserted,
        "recomputed": recomputed,
        "skipped": skipped,
        "total_dates": total_dates,
        "min_date": min_date,
        "max_date": max_date,
        "archive": str(archive_path),
    }


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--project", required=True)
    ap.add_argument("--archive", required=True)
    ap.add_argument("--updates-root", default="")
    ap.add_argument("--window", type=int, default=260)
    args = ap.parse_args()

    project = Path(args.project).resolve()
    archive = Path(args.archive).resolve()
    updates_root = Path(args.updates_root).resolve() if args.updates_root else project / "output/research/daily-updates-production"
    df = load_tickflow_daily(project, updates_root)
    print(json.dumps(sync_breadth(df, archive, args.window), ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
