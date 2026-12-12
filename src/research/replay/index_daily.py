"""指数日线落库：抓上证/深成/深综/创业板/科创50/北证50 的收盘价与成交额（元），写本机 SQLite。

每日取数在股票日更之后跑；每次抓最近 N 天并 upsert，重复跑不产生重复行。
- 优先使用同花顺扶摇（同时覆盖 bj899050 完整历史与 sh000001/sz399106 同口径成交额元）；
- 扶摇无 Key 或失败时回退腾讯 fqkline（补齐沪深指数收盘价）。
运行：
  src/research/.venv/Scripts/python.exe -B -X utf8 replay/index_daily.py \
      --db output/research/index-daily.sqlite --days 550
"""
import argparse
import json
import os
import sqlite3
import sys
import urllib.parse
import urllib.request
from datetime import datetime, timezone, timedelta
from pathlib import Path

INDICES = ["sh000001", "sz399001", "sz399106", "sz399006", "sh000688", "bj899050"]
CST = timezone(timedelta(hours=8))


def load_fuyao_key(db_path: str) -> str:
    env_key = os.environ.get("FUYAO_API_KEY", "").strip()
    if env_key:
        return env_key
    p = Path(db_path).resolve()
    candidates = [
        p.parents[2] / "desktop/data/market-api-keys.json" if len(p.parents) > 2 else None,
        Path("D:/workspace/projects/2026-11_guanlan/output/desktop/data/market-api-keys.json"),
    ]
    for c in candidates:
        if c and c.is_file():
            try:
                raw = json.loads(c.read_text(encoding="utf-8"))
                k = ((raw.get("keys") or {}).get("fuyao") or "").strip()
                if k:
                    return k
            except Exception:
                pass
    return ""


def fetch_fuyao(code: str, days: int, api_key: str) -> list[tuple[str, float, float | None]]:
    low = code.lower().strip()
    thscode = f"{low[2:]}.{low[:2].upper()}"
    now = datetime.now(CST)
    end_dt = now.replace(hour=23, minute=59, second=59, microsecond=999000)
    start_dt = (now - timedelta(days=min(days * 2 + 45, 1800))).replace(hour=0, minute=0, second=0, microsecond=0)
    params = urllib.parse.urlencode({
        "thscode": thscode,
        "interval": "1d",
        "start": str(int(start_dt.timestamp() * 1000)),
        "end": str(int(end_dt.timestamp() * 1000)),
    })
    url = "https://fuyao.aicubes.cn/api/a-share-index/prices/historical?" + params
    req = urllib.request.Request(url, headers={
        "User-Agent": "Mozilla/5.0",
        "X-API-Key": api_key,
    })
    with urllib.request.urlopen(req, timeout=12) as resp:
        packet = json.loads(resp.read().decode("utf-8", "replace"))
    if packet.get("code") != 0:
        raise RuntimeError(f"fuyao code={packet.get('code')} msg={packet.get('message')}")
    items = ((packet.get("data") or {}).get("item")) or []
    out: list[tuple[str, float, float | None]] = []
    for row in items:
        try:
            ms = int(row.get("date_ms") or 0)
            close = float(row.get("close_price") or 0)
            amt_raw = row.get("turnover")
            amt = float(amt_raw) if amt_raw is not None else 0.0
        except (TypeError, ValueError):
            continue
        if ms <= 0 or close <= 0:
            continue
        day = datetime.fromtimestamp(ms / 1000.0, tz=CST).strftime("%Y-%m-%d")
        out.append((day, close, amt if amt > 0 else None))
    if len(out) > days:
        out = out[-days:]
    return out


def fetch_tencent(code: str, days: int) -> list[tuple[str, float, float | None]]:
    query = urllib.parse.urlencode({"param": f"{code},day,,,{days},"})
    url = "https://web.ifzq.gtimg.cn/appstock/app/fqkline/get?" + query
    req = urllib.request.Request(url, headers={
        "User-Agent": "Mozilla/5.0",
        "Referer": "https://gu.qq.com/",
    })
    with urllib.request.urlopen(req, timeout=15) as resp:
        packet = json.loads(resp.read().decode("utf-8", "replace"))
    node = ((packet.get("data") or {}).get(code) or {})
    rows = node.get("day") or []
    out: list[tuple[str, float, float | None]] = []
    for row in rows:
        if not isinstance(row, list) or len(row) < 3:
            continue
        try:
            day, close = str(row[0]), float(row[2])
        except (TypeError, ValueError):
            continue
        if not day or close <= 0:
            continue
        out.append((day, close, None))
    return out


def fetch(code: str, days: int, fuyao_key: str) -> tuple[list[tuple[str, float, float | None]], str]:
    if fuyao_key:
        try:
            rows = fetch_fuyao(code, days, fuyao_key)
            if len(rows) >= min(days, 20):
                return rows, "fuyao_index_day"
        except Exception:
            pass
    rows = fetch_tencent(code, days)
    return rows, "tencent_fqkline_day"


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--db", required=True)
    ap.add_argument("--days", type=int, default=550)
    ap.add_argument("--indices", default=",".join(INDICES))
    args = ap.parse_args()

    fuyao_key = load_fuyao_key(args.db)
    conn = sqlite3.connect(args.db)
    conn.execute("""CREATE TABLE IF NOT EXISTS index_daily(
        symbol TEXT NOT NULL, date TEXT NOT NULL, close REAL NOT NULL,
        amount_yuan REAL, source TEXT, fetched_at TEXT, PRIMARY KEY(symbol, date))""")
    cols = {r[1] for r in conn.execute("PRAGMA table_info(index_daily)").fetchall()}
    if "amount_yuan" not in cols:
        conn.execute("ALTER TABLE index_daily ADD COLUMN amount_yuan REAL")

    fetched_at = datetime.now(CST).strftime("%Y-%m-%d %H:%M:%S")
    total = 0
    for code in [c.strip() for c in args.indices.split(",") if c.strip()]:
        try:
            rows, source = fetch(code, max(1, min(args.days, 640)), fuyao_key)
        except Exception as exc:
            print(json.dumps({"index": code, "status": "failed", "error": str(exc)}, ensure_ascii=False))
            continue
        conn.executemany(
            "INSERT INTO index_daily(symbol,date,close,amount_yuan,source,fetched_at) VALUES(?,?,?,?,?,?) "
            "ON CONFLICT(symbol,date) DO UPDATE SET "
            "close=excluded.close, "
            "amount_yuan=COALESCE(excluded.amount_yuan, index_daily.amount_yuan), "
            "source=excluded.source, fetched_at=excluded.fetched_at",
            [(code, day, close, amt, source, fetched_at) for day, close, amt in rows],
        )
        total += len(rows)
        with_amt = sum(1 for _, _, a in rows if a and a > 0)
        print(json.dumps({
            "index": code, "status": "ok", "source": source,
            "rows": len(rows), "with_amount": with_amt,
            "first": rows[0][0] if rows else None,
            "last": rows[-1][0] if rows else None,
        }, ensure_ascii=False))
    conn.commit()
    conn.close()
    print(json.dumps({"status": "done", "rows": total, "db": args.db}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
