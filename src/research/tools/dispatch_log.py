#!/usr/bin/env python3
"""派工登记 `dispatch.jsonl`：谁把什么活派给谁、接没接、关没关（R-WB-077 架构第 4 步 A）。

借 dsh Effects 的语义，不借它的壳：`route/claim/deliver/accept/...` 这些动作的事实由
`project_progress` 写进卡；**「派出去这件事本身」记在这里**，一行一条，永不删行。

字段固定：`{"id","at","kind","job","target","goal","state","note","closed_at","closed_by",
"name","message_id","delivered_at","delivery","failures","failure_reason"}`

- `kind`：`dispatch`（派工）/ `handback`（退回）/ `reminder`（催办）；
- `state`：`offered`（已登记、未投递）/ `queued`（已进入投递意图）/ `delivered`（已发出）/
  `taken`（接了）/ `done`（闭环）/ `dropped`（撤销）；`pending` 是旧行的「已登记」，
  与 `offered` 同义，保留兼容。
- 投递事实写回同一行（R-WB-272 §八）：`message_id` / `delivered_at` / `delivery` /
  `failures` / `failure_reason`。`notify-queue.jsonl` 只留不是派工的通知。

**能改的只有 `state`/`closed_at`/`closed_by` 与投递事实字段**；`at`/`kind`/`job`/`target`/`goal`
写了就不许改（多版本语义由卡的 `stage.jsonl` 承担，不在这里叠历史）。改状态是原地更新整份文件，
坏行原样保留、绝不删除。

并发（WB-DISPATCH-LOG-LOCK-GO）：调用方是 `project_progress`，而 route/claim/start/deliver/accept/cancel
会从多个会话并发执行，所以 `add`/`transition` 的「读整份 → 改 → 整份替换」全程持一把跨进程锁：
同目录 `<日志>.lock` 上打 Windows 原生字节锁（`msvcrt.locking`），拿不到就按 50×20ms 重试，
超时抛 `LockTimeout`（OSError 子类，`project_progress` 的旁路按「只报警不回滚」处理，文件一个字节不动）。
每次拿到锁都把 `pid=… at=…` 心跳写进锁文件；上一把心跳超过 10 分钟（进程崩溃留下的残留）
就顺手回收并在 stderr 说明。锁文件不删——删了会让等待者拿着旧文件的句柄和新写者各锁一把。

    python tools/dispatch_log.py add --kind dispatch --job JOB --target local_xxx --goal "…"
    python tools/dispatch_log.py take --job JOB --by local_xxx
    python tools/dispatch_log.py done --job JOB --by router
    python tools/dispatch_log.py drop --id 20261108T210000-ab12cd --by router
    python tools/dispatch_log.py list --pending [--job JOB] [--json]

调用方主要是 `tools/project_progress.py`（route/claim/start/deliver/handback/cancel/accept）。
退出码：0 正常；1 没有可操作的行；2 参数或读写错误。
"""

from __future__ import annotations

import argparse
import json
import os
import secrets
import sys
import time
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
from pathlib import Path

try:
    import msvcrt
except ImportError:  # 非 Windows：退回 flock
    msvcrt = None
try:
    import fcntl
except ImportError:
    fcntl = None

ROOT = Path(__file__).resolve().parents[1]
TZ = timezone(timedelta(hours=8))
LOG_RELATIVE = "reports/maintenance/dispatch.jsonl"
KINDS = ("dispatch", "handback", "reminder")
STATES = ("offered", "pending", "queued", "delivered", "taken", "done", "dropped")
# 还没被接手、仍算「在途」的状态：offered/pending/queued/delivered 都要参与过期与重复判定。
OPEN_STATES = ("offered", "pending", "queued", "delivered")
FIELDS = ("id", "at", "kind", "job", "target", "goal", "state", "note", "closed_at", "closed_by",
          "name", "message_id", "delivered_at", "delivery", "failures", "failure_reason")
# 写了不许改的字段（状态机只管 state/closed_* 与投递事实）。
FROZEN = ("at", "kind", "job", "target", "goal", "name")
# 跨进程锁（自定）：50 次 × 20 ms = 1 s 的等待窗口，比一次整份重写宽裕得多；
# 残留判定 10 分钟——写一条是毫秒级，超过这个数只可能是崩溃留下的。
LOCK_RETRIES = 50
LOCK_RETRY_SECONDS = 0.02
LOCK_STALE_MINUTES = 10


class LockTimeout(OSError):
    """没拿到 dispatch 锁：本轮一个字都没写，文件保持原样。"""


def _use_utf8_stdout() -> None:
    try:
        sys.stdout.reconfigure(encoding="utf-8", errors="strict")
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")
    except (AttributeError, ValueError, OSError):
        pass


def log_path(root: str | Path | None = None) -> Path:
    return Path(root or ROOT) / LOG_RELATIVE


def now_iso() -> str:
    return datetime.now(TZ).isoformat(timespec="seconds")


def _now() -> datetime:
    """锁心跳用的当前时间。测试替换它就能验残留回收，不用真等 10 分钟。"""
    return datetime.now(TZ)


def lock_path(path: str | Path | None = None) -> Path:
    """锁文件与日志同目录同名 + `.lock`。文件常驻不删（删了会各锁一把）。"""
    queue = Path(path or log_path())
    return queue.with_name(queue.name + ".lock")


def _parse_stamp(text: str) -> tuple[str, datetime | None]:
    """心跳原文 `pid=… at=…` → （原文, 时间）。"""
    text = text.strip()
    for part in text.split():
        if part.startswith("at="):
            try:
                return text, datetime.fromisoformat(part[3:])
            except ValueError:
                return text, None
    return text, None


def _lock_stamp(lock: Path) -> tuple[str, datetime | None]:
    """读锁文件里的心跳。第 0 字节是锁本身（别的句柄读不到），心跳从第 1 字节起。"""
    try:
        with lock.open("rb") as handle:
            handle.seek(1)
            raw = handle.read(512)
    except OSError:
        return "", None
    return _parse_stamp(raw.decode("ascii", "replace"))


@contextmanager
def _locked(queue: Path, *, retries: int | None = None, retry_seconds: float | None = None,
            stale_minutes: int | None = None, now=None):
    """跨进程互斥：读-改-写全程持锁。拿不到锁抛 LockTimeout，调用方文件保持原样。"""
    retries = LOCK_RETRIES if retries is None else retries
    retry_seconds = LOCK_RETRY_SECONDS if retry_seconds is None else retry_seconds
    stale_minutes = LOCK_STALE_MINUTES if stale_minutes is None else stale_minutes
    clock = now or _now
    lock = lock_path(queue)
    lock.parent.mkdir(parents=True, exist_ok=True)
    handle = os.open(lock, os.O_CREAT | os.O_RDWR, 0o600)
    try:
        deadline = time.monotonic() + retries * retry_seconds
        while True:
            os.lseek(handle, 0, os.SEEK_SET)
            try:
                if os.fstat(handle).st_size == 0:
                    os.write(handle, b"0")  # Windows 不能在空文件上打字节锁
            except OSError:
                pass                        # 别人正在建/锁这个文件：交给下面的取锁判断
            os.lseek(handle, 0, os.SEEK_SET)
            try:
                if msvcrt is not None:
                    msvcrt.locking(handle, msvcrt.LK_NBLCK, 1)
                elif fcntl is not None:
                    fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
                break
            except OSError as error:
                if time.monotonic() >= deadline:
                    holder, _stamp = _lock_stamp(lock)
                    detail = f"；锁上是 {holder}" if holder else ""
                    raise LockTimeout(
                        f"dispatch 锁 {lock.name} 等不到（{retries}×{int(retry_seconds * 1000)}ms）"
                        f"{detail}；本次没有写入") from error
                time.sleep(retry_seconds)

        moment = clock()
        previous_text, previous_at = _lock_stamp(lock)
        if previous_at is not None:
            age = moment - previous_at
            if age > timedelta(minutes=stale_minutes):
                minutes = int(age.total_seconds() // 60)
                print(f"dispatch 锁残留：上一把（{previous_text}）是 {minutes} 分钟前留下的，"
                      f"超过 {stale_minutes} 分钟，已回收", file=sys.stderr)
        try:                                # 写自己的心跳，顺带把残留内容覆盖掉
            os.lseek(handle, 1, os.SEEK_SET)
            os.ftruncate(handle, 1)         # 第 0 字节的锁占位留着
            os.write(handle, f"pid={os.getpid()} at={moment.isoformat(timespec='seconds')}".encode("ascii"))
        except OSError:
            pass
        yield
    finally:
        try:
            if msvcrt is not None:
                try:
                    os.lseek(handle, 0, os.SEEK_SET)
                    msvcrt.locking(handle, msvcrt.LK_UNLCK, 1)
                except OSError:
                    pass
            elif fcntl is not None:
                try:
                    fcntl.flock(handle, fcntl.LOCK_UN)
                except OSError:
                    pass
        finally:
            try:
                os.close(handle)
            except OSError:
                pass
            # 锁文件不删：删掉会让等待者（拿着旧文件句柄）和新写者各锁一把。


def new_id(stamp: str) -> str:
    compact = str(stamp)[:19].replace("-", "").replace(":", "")
    return f"{compact}-{secrets.token_hex(3)}"


def _valid(record) -> bool:
    return (isinstance(record, dict)
            and str(record.get("id") or "").strip() != ""
            and record.get("kind") in KINDS
            and record.get("state") in STATES)


def read_lines(path: str | Path | None = None) -> tuple[list[dict], list[str]]:
    """返回（合法记录, 坏行原文）。坏行**原样保留**，改写文件时照抄回去。"""
    queue = Path(path or log_path())
    if not queue.is_file():
        return [], []
    records, bad = [], []
    for line in queue.read_text(encoding="utf-8", errors="replace").splitlines():
        if not line.strip():
            continue
        try:
            record = json.loads(line)
        except ValueError:
            bad.append(line)
            continue
        if not _valid(record):
            bad.append(line)
            continue
        records.append(record)
    return records, bad


def _write(records: list[dict], bad: list[str], path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    lines = [json.dumps(record, ensure_ascii=False) for record in records] + bad
    temp = path.with_suffix(path.suffix + ".tmp")
    with temp.open("w", encoding="utf-8", newline="\n") as handle:
        for line in lines:
            handle.write(line + "\n")
        handle.flush()
        os.fsync(handle.fileno())
    os.replace(temp, path)


def add(*, kind: str, job: str, target: str = "", goal: str = "", note: str = "",
        state: str = "offered", at: str | None = None, name: str = "",
        path: str | Path | None = None) -> dict:
    if kind not in KINDS:
        raise ValueError(f"kind 必须是 {'/'.join(KINDS)}，收到 {kind!r}")
    if state not in STATES:
        raise ValueError(f"state 必须是 {'/'.join(STATES)}，收到 {state!r}")
    job = str(job or "").strip()
    if not job:
        raise ValueError("必须给 job")
    queue = Path(path or log_path())
    stamp = at or now_iso()
    record = {"id": new_id(stamp), "at": stamp, "kind": kind, "job": job,
              "target": str(target or ""), "goal": str(goal or ""), "state": state,
              "note": str(note or ""), "closed_at": "", "closed_by": "",
              "name": str(name or ""), "message_id": "", "delivered_at": "",
              "delivery": "", "failures": 0, "failure_reason": ""}
    with _locked(queue):                    # 读整份 → 追加 → 整份替换，全程互斥
        records, bad = read_lines(queue)
        records.append(record)
        _write(records, bad, queue)
    return record


def _match(record: dict, *, job=None, target=None, id=None) -> bool:
    if id is not None and record.get("id") != id:
        return False
    if job is not None and record.get("job") != job:
        return False
    if target is not None and record.get("target") != target:
        return False
    return True


def transition(*, state: str, by: str, job=None, target=None, id=None,
               from_states=("pending",), at: str | None = None,
               path: str | Path | None = None, note: str | None = None) -> list[dict]:
    """把匹配的行从 from_states 迁到 state；返回被改的行（可能多条）。"""
    if state not in STATES:
        raise ValueError(f"state 必须是 {'/'.join(STATES)}，收到 {state!r}")
    if not str(by or "").strip():
        raise ValueError("必须给 --by（谁做的）；不替调用者编签署人")
    if job is None and target is None and id is None:
        raise ValueError("至少给 --job / --target / --id 之一，避免误伤整个文件")
    queue = Path(path or log_path())
    stamp = at or now_iso()
    changed = []
    with _locked(queue):                    # 读整份 → 改 → 整份替换，全程互斥
        records, bad = read_lines(queue)
        for record in records:
            if record.get("state") not in from_states:
                continue
            if not _match(record, job=job, target=target, id=id):
                continue
            record["state"] = state
            record["closed_at"] = stamp if state in ("done", "dropped") else ""
            record["closed_by"] = by if state in ("done", "dropped") else ""
            if note:
                record["note"] = note
            changed.append(record)
        if changed:
            _write(records, bad, queue)
    return changed


def take(*, by: str, job=None, target=None, id=None, at: str | None = None,
         path: str | Path | None = None) -> list[dict]:
    return transition(state="taken", by=by, job=job, target=target, id=id,
                      from_states=OPEN_STATES, at=at, path=path)


def close(*, state: str, by: str, job=None, target=None, id=None, at: str | None = None,
          path: str | Path | None = None) -> list[dict]:
    return transition(state=state, by=by, job=job, target=target, id=id,
                      from_states=OPEN_STATES + ("taken",), at=at, path=path)


def patch(*, id: str, fields: dict, path: str | Path | None = None) -> dict | None:
    """按 id 原地补投递事实（message_id / delivered_at / delivery / failures）。

    `state` 的合法迁移仍走 `transition`；这里只补「这一行自己的投递结果」，
    与 notify-queue 里同一条通知的状态无关（R-WB-272 §八：两本账合一）。
    """
    allowed = set(FIELDS) - set(FROZEN) - {"state", "closed_at", "closed_by"}
    extra = set(fields) - allowed
    if extra:
        raise ValueError("patch 不认这些字段：" + "、".join(sorted(extra)))
    queue = Path(path or log_path())
    with _locked(queue):
        records, bad = read_lines(queue)
        for record in records:
            if record.get("id") != id:
                continue
            record.update(fields)
            _write(records, bad, queue)
            return record
    return None


def mark_delivered(*, id: str, message_id: str = "", delivery: str = "",
                   at: str | None = None, path: str | Path | None = None) -> dict | None:
    """把一条派工登记从 offered/queued/pending 推到 delivered，并写回发送结果。"""
    record = transition(state="delivered", by="notify-deliver", id=id,
                        from_states=OPEN_STATES, at=at, path=path)
    if not record:
        return None
    return patch(id=id, fields={"message_id": str(message_id or ""),
                                "delivered_at": at or now_iso(),
                                "delivery": str(delivery or "")}, path=path)


def mark_failed(*, id: str, reason: str = "", at: str | None = None,
                path: str | Path | None = None) -> dict | None:
    """记一次发送失败；state 保持原样（offered/queued），由投递层按次数决定何时弃。"""
    queue = Path(path or log_path())
    with _locked(queue):
        records, bad = read_lines(queue)
        for record in records:
            if record.get("id") != id:
                continue
            record["failures"] = int(record.get("failures") or 0) + 1
            record["failure_reason"] = str(reason or "")
            _write(records, bad, queue)
            return record
    return None


def pending(job=None, target=None, path: str | Path | None = None) -> list[dict]:
    records, _bad = read_lines(path)
    out = [r for r in records if r.get("state") in OPEN_STATES + ("taken",)
           and _match(r, job=job, target=target)]
    out.sort(key=lambda r: str(r.get("at") or ""))
    return out


NOTICE_TTL_MINUTES = 20


def notice_ttl_minutes() -> int:
    """派工登记超过多少分钟还没被接手，就当作「通知没送到」（R-WB-276）。环境变量可覆盖。"""
    raw = os.environ.get("WB_DISPATCH_NOTICE_TTL", "").strip()
    try:
        value = int(raw)
    except ValueError:
        return NOTICE_TTL_MINUTES
    return value if value > 0 else NOTICE_TTL_MINUTES


def notice_expired(record: dict, now: datetime, minutes: int | None = None) -> bool:
    """这条 pending 派工还算不算「已经通知过对方」。

    `route` 落账就写一条 `pending / 派工`，它只证明**登记过派工**，不证明对方收到：
    执行会话停着的时候没有任何东西去叫它。超过 TTL 还没被接手（仍是 pending，不是 taken），
    就当这次通知没送到，允许调度与投递再发一次；`taken` 表示有人接了，永不判过期。
    """
    if str(record.get("state") or "") not in OPEN_STATES:
        return False
    try:
        stamp = datetime.fromisoformat(str(record.get("at") or ""))
    except ValueError:
        return True                     # 时刻读不出：按过期处理，别让它永久堵住队列
    limit = notice_ttl_minutes() if minutes is None else minutes
    return now - stamp > timedelta(minutes=limit)


def describe(record: dict) -> str:
    closed = f" | 关 {record['closed_at']} by {record['closed_by']}" if record.get("closed_at") else ""
    return (f"{record['id']} | {record['at']} | {record['kind']:<8} | {record['job']} | "
            f"target={record.get('target') or '（未指定）'} | {record['state']}{closed}"
            + (f" | {record['note']}" if record.get("note") else ""))


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="派工登记 dispatch.jsonl 的增/认领/关闭/查询（不删行；只有 state 能改）。",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog=("字段：id/at/kind/job/target/goal/state/note/closed_at/closed_by。\n"
                "kinds：dispatch｜handback｜reminder；states：pending｜taken｜done｜dropped。\n"
                "退出码：0 正常；1 没有可操作的行；2 参数或读写错误。"))
    parser.add_argument("--log", help=f"日志文件（默认 {LOG_RELATIVE}）")
    sub = parser.add_subparsers(dest="command", required=True)

    add_p = sub.add_parser("add", help="写一行")
    add_p.add_argument("--kind", required=True, choices=KINDS)
    add_p.add_argument("--job", required=True)
    add_p.add_argument("--target", default="")
    add_p.add_argument("--goal", default="")
    add_p.add_argument("--note", default="")
    add_p.add_argument("--name", default="", help="卡短名（R-WB-272 ⑤；同一张卡贯穿目录/分支/标题）")
    add_p.add_argument("--state", default="pending", choices=STATES)
    add_p.add_argument("--at")
    add_p.add_argument("--json", action="store_true")

    take_p = sub.add_parser("take", help="认领（pending → taken）")
    for name in ("--job", "--target", "--id"):
        take_p.add_argument(name)
    take_p.add_argument("--by", required=True)
    take_p.add_argument("--json", action="store_true")

    for name, help_text in (("done", "关闭（→ done）"), ("drop", "撤销（→ dropped）")):
        close_p = sub.add_parser(name, help=help_text)
        for flag in ("--job", "--target", "--id"):
            close_p.add_argument(flag)
        close_p.add_argument("--by", required=True)
        close_p.add_argument("--json", action="store_true")

    list_p = sub.add_parser("list", help="列出未关闭的（pending + taken）")
    list_p.add_argument("--pending", action="store_true", help="只看未关闭的（默认行为）")
    list_p.add_argument("--job")
    list_p.add_argument("--target")
    list_p.add_argument("--json", action="store_true")
    return parser


def main(argv: list[str] | None = None) -> int:
    _use_utf8_stdout()
    args = build_parser().parse_args(argv)
    path = args.log
    try:
        if args.command == "add":
            record = add(kind=args.kind, job=args.job, target=args.target, goal=args.goal,
                         note=args.note, state=args.state, at=args.at, path=path,
                         name=args.name)
            print(json.dumps(record, ensure_ascii=False, indent=2) if args.json else describe(record))
            return 0
        if args.command == "list":
            records = pending(job=args.job, target=args.target, path=path)
            if args.json:
                print(json.dumps({"pending": records}, ensure_ascii=False, indent=2))
            elif records:
                for record in records:
                    print(describe(record))
            else:
                print("没有未关闭的派工记录")
            return 0
        kwargs = {"job": args.job, "target": args.target, "id": args.id, "by": args.by, "path": path}
        changed = take(**kwargs) if args.command == "take" else \
            close(state="done" if args.command == "done" else "dropped", **kwargs)
    except ValueError as error:
        print(f"错误：{error}", file=sys.stderr)
        return 2
    except LockTimeout as error:
        print(f"锁超时：{error}（日志未改动）", file=sys.stderr)
        return 2
    except OSError as error:
        print(f"读写错误：{error}", file=sys.stderr)
        return 2
    if not changed:
        print("没有匹配的行（可能已经接过/关过了）", file=sys.stderr)
        return 1
    if args.json:
        print(json.dumps({"changed": changed}, ensure_ascii=False, indent=2))
    else:
        for record in changed:
            print(describe(record))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
