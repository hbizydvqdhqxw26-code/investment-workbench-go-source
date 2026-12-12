"""Maintain the Tongdaxin day-line cache for the five A-share overview indices."""

import argparse
from contextlib import closing
from datetime import date
from io import BytesIO
import json
import math
from pathlib import Path
import re
import sqlite3
from struct import Struct, unpack_from
from urllib.error import HTTPError
from urllib.request import urlopen
from zipfile import ZipFile

INDEX_SYMBOLS = ("sh000001", "sh000688", "sz399001", "sz399006", "bj899050")
DAILY_URL = "https://www.tdx.com.cn/products/data/data/g4day/{day}.zip"
HISTORY_RECORD = Struct("<iiiiifII")
DAILY_CATALOG = re.compile(r"(sh|sz|bj)(\d{6})\.cod")
MAX_DAILY_BYTES = 32 * 1024 * 1024
CREATE_BARS = """
CREATE TABLE IF NOT EXISTS tdx_index_daily (
    symbol TEXT NOT NULL, trade_date TEXT NOT NULL,
    open REAL NOT NULL, high REAL NOT NULL, low REAL NOT NULL, close REAL NOT NULL,
    volume_hands INTEGER NOT NULL, amount_yuan REAL NOT NULL,
    PRIMARY KEY (symbol, trade_date)
) WITHOUT ROWID
"""


def valid_row(opening, high, low, close, volume, amount):
    return (
        all(math.isfinite(value) and value > 0 for value in (opening, high, low, close, amount))
        and low <= min(opening, close)
        and high >= max(opening, close)
        and 0 < volume <= 2**63 - 1
    )


def history_rows(source):
    rows = []
    skipped = 0
    with ZipFile(source) as archive:
        for symbol in INDEX_SYMBOLS:
            member = f"{symbol[:2]}/lday/{symbol}.day"
            matches = [info for info in archive.infolist() if info.filename == member]
            if len(matches) != 1 or not 0 < matches[0].file_size <= 1024 * 1024:
                raise ValueError(f"Missing or oversized index member {member}")
            payload = archive.read(matches[0])
            if len(payload) % HISTORY_RECORD.size:
                raise ValueError(f"Truncated index history {member}")
            first_row = len(rows)
            previous = None
            for ymd, opening, high, low, close, amount, volume, _ in HISTORY_RECORD.iter_unpack(payload):
                day = date.fromisoformat(str(ymd))
                if previous is not None and day <= previous:
                    raise ValueError(f"Non-increasing date in {member} at {day}")
                previous = day
                if not valid_row(opening, high, low, close, volume, amount):
                    # Several original 1990s bars have a close outside their high/low range.
                    if day.year >= 2000:
                        raise ValueError(f"Invalid recent index bar in {member} at {day}")
                    skipped += 1
                    continue
                rows.append((symbol, day.isoformat(), opening / 100, high / 100, low / 100, close / 100, volume, amount))
            if first_row == len(rows):
                raise ValueError(f"No valid index history in {member}")
    return rows, skipped


def daily_rows(source, expected_day=None):
    with ZipFile(source) as archive:
        members = {}
        for member in archive.infolist():
            if member.is_dir():
                continue
            name = member.filename.rsplit("/", 1)[-1].lower()
            if name in members:
                raise ValueError(f"Duplicate daily package member {name}")
            if member.file_size > MAX_DAILY_BYTES:
                raise ValueError(f"Oversized daily package member {name}")
            members[name] = member
        names = [DAILY_CATALOG.fullmatch(name) for name in members]
        catalogs = [match.groups() for match in names if match]
        dates = {ymd for _, ymd in catalogs}
        if len(dates) != 1 or len(catalogs) != 3 or {market for market, _ in catalogs} != {"sh", "sz", "bj"}:
            raise ValueError("Expected one complete Shanghai, Shenzhen and Beijing daily package")
        ymd = dates.pop()
        day = date.fromisoformat("20" + ymd)
        if expected_day is not None and day != expected_day:
            raise ValueError(f"Expected daily data for {expected_day}, received {day}")
        rows = {}
        for market, _ in catalogs:
            catalog = archive.read(members[f"{market}{ymd}.cod"])
            records = archive.read(members[f"{market}{ymd}.md1"])
            count, remainder = divmod(len(catalog), 150)
            if remainder or len(records) != count * 512:
                raise ValueError(f"Truncated index directory for {market} on {day}")
            for offset in range(0, len(catalog), 150):
                code = catalog[offset:offset + 6]
                if market == "sh" and code == b"999999":
                    code = b"000001"
                symbol = market + code.decode("ascii", errors="replace")
                if symbol not in INDEX_SYMBOLS:
                    continue
                sequence, = unpack_from("<H", catalog, offset + 32)
                if sequence >= count:
                    raise ValueError(f"Invalid index record number for {symbol} on {day}")
                at = sequence * 512
                opening, high, low, close = unpack_from("<4d", records, at + 12)
                volume, = unpack_from("<Q", records, at + 56)
                amount, = unpack_from("<d", records, at + 72)
                if not valid_row(opening, high, low, close, volume, amount):
                    raise ValueError(f"Invalid index bar for {symbol} on {day}")
                row = (symbol, day.isoformat(), opening, high, low, close, volume, amount)
                if symbol in rows and rows[symbol] != row:
                    raise ValueError(f"Conflicting index records for {symbol} on {day}")
                rows[symbol] = row
        if set(rows) != set(INDEX_SYMBOLS):
            raise ValueError(f"Missing index records for {day}")
        return list(rows.values())


def store(db_path, rows):
    with closing(sqlite3.connect(db_path, timeout=10)) as db, db:
        db.execute("BEGIN IMMEDIATE")
        db.execute(CREATE_BARS)
        count = db.total_changes
        db.executemany("INSERT INTO tdx_index_daily VALUES (?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", rows)
        return db.total_changes - count


def fetch_day(db_path, day):
    if not db_path.is_file():
        raise ValueError("Build the historical index cache before fetching daily updates")
    with closing(sqlite3.connect(db_path.resolve().as_uri() + "?mode=ro", uri=True)) as db:
        placeholders = ",".join("?" for _ in INDEX_SYMBOLS)
        count, = db.execute(
            f"SELECT count(*) FROM tdx_index_daily WHERE trade_date = ? AND symbol IN ({placeholders})",
            (day.isoformat(), *INDEX_SYMBOLS),
        ).fetchone()
    if count == len(INDEX_SYMBOLS):
        return {"status": "already_cached", "day": day.isoformat(), "inserted": 0}
    try:
        with urlopen(DAILY_URL.format(day=day.strftime("%Y%m%d")), timeout=12) as response:
            payload = response.read(MAX_DAILY_BYTES + 1)
    except HTTPError as error:
        if error.code == 404:
            return {"status": "daily_package_not_available", "day": day.isoformat()}
        raise
    if len(payload) > MAX_DAILY_BYTES or not payload.startswith(b"PK"):
        raise ValueError("Invalid official daily index package")
    count = store(db_path, daily_rows(BytesIO(payload), expected_day=day))
    return {"status": "updated", "day": day.isoformat(), "inserted": count}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--db", type=Path, required=True)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--archive", type=Path, help="Local Tongdaxin hsjday ZIP")
    source.add_argument("--daily", type=Path, help="Local Tongdaxin g4day ZIP")
    source.add_argument("--fetch-day", type=date.fromisoformat, help="Official daily package for a trading date")
    args = parser.parse_args()
    if args.fetch_day is not None:
        result = fetch_day(args.db, args.fetch_day)
    else:
        rows, skipped = history_rows(args.archive) if args.archive else (daily_rows(args.daily), 0)
        result = {
            "status": "imported",
            "inserted": store(args.db, rows),
            "rows": len(rows),
            "invalid_historical_bars": skipped,
            "first_day": min(row[1] for row in rows),
            "last_day": max(row[1] for row in rows),
        }
    print(json.dumps(result))


if __name__ == "__main__":
    main()
