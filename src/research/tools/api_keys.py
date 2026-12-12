#!/usr/bin/env python3
"""本地 API 密钥库：在一处录入，其他脚本按名字取用（R-WB：密钥小工具）。

设计取向是「少而可信」：

- **存储在本机用户目录、不在仓库里**。Windows 默认
  `%LOCALAPPDATA%\\investment-system\\api_keys.json`；其他平台
  `~/.config/investment-system/api_keys.json`。测试或 CI 可用环境变量
  `INVEST_API_KEYS_FILE` 指到临时文件。
- **不宣称做不到的安全**。本机能用 Windows DPAPI（`crypt32.CryptProtectData`，
  仅当前 Windows 用户可解）时，值字段是 DPAPI 密文，文件里标 `"enc": "dpapi"`；
  用不了（非 Windows、或 `INVEST_API_KEYS_ENC=none` 显式关闭）时退化为明文，
  并把文件权限收紧到仅当前用户（Windows `icacls`／POSIX `chmod 600`）。
  两种方式都不是「保险箱」：能读这个文件的同用户进程都可能拿到密钥。
- **并发安全**：读-改-写全程持跨进程锁（与 `tools/dispatch_log.py` 同一实现），
  写入是「同目录临时文件 + `os.replace` 原子替换」。
- **不留痕**：密钥不进日志、不进 `reports/`、不进异常文本；`get` 出错时
  只说「没有」，不回显已有值。

约定（别的会话照这个用）：

    # 标准输出只有密钥本身加一个换行，没有前缀、没有说明；失败非 0 且 stderr 说明。
    tickflow_key="$(.venv/Scripts/python.exe -X utf8 tools/api_keys.py get tickflow)"

录入（用户本人在终端里做，密钥不用贴进聊天窗口）：

    .venv/Scripts/python.exe -X utf8 tools/api_keys.py set tickflow --note "TickFlow 数据服务"

子命令：
    set <名字> [--note 说明]   交互式输入（getpass 不回显）或管道读入
    get <名字> [--masked]      默认只输出密钥；--masked 只显示尾部 4 位
    list                       名字 + 掩码 + note + 更新时间；另列环境变量来源项
    remove <名字> [--yes]      删除一项，默认要确认
    where                      打印存储文件路径与当前加密方式

取不到文件项时再查环境变量 `INVEST_<名字大写>_KEY`（非字母数字转下划线，
如 `tick-flow` → `INVEST_TICK_FLOW_KEY`）；仍没有才退出码 1。
文件项优先于环境变量（便于临时覆盖：想用环境变量就 `remove` 掉同名文件项）。

退出码：0 正常；1 找不到／用户取消；2 参数、读写或锁错误（本次未写入）。
"""

from __future__ import annotations

import argparse
import base64
import ctypes
import getpass
import json
import os
import re
import subprocess
import sys
import tempfile
from datetime import datetime, timedelta, timezone
from pathlib import Path

# 跨进程锁直接复用 dispatch_log 的实现（同语义只算一次）：读-改-写全程持锁，
# 拿不到抛 LockTimeout，本次一个字节都不写。
sys.path.insert(0, str(Path(__file__).resolve().parent))
from dispatch_log import LockTimeout, _locked  # noqa: E402

TZ = timezone(timedelta(hours=8))
APP_DIR = "investment-system"
STORE_NAME = "api_keys.json"
ENV_PREFIX = "INVEST_"
ENV_SUFFIX = "_KEY"
NAME_PATTERN = re.compile(r"^[a-z0-9][a-z0-9_.-]*$")
STORE_VERSION = 1
CRYPTPROTECT_UI_FORBIDDEN = 0x1

EXIT_OK = 0
EXIT_MISSING = 1
EXIT_ERROR = 2


class StoreError(Exception):
    """存储读写失败：消息里只出现文件名与原因，绝不带密钥值。"""


def _use_utf8_stdout() -> None:
    try:
        sys.stdout.reconfigure(encoding="utf-8", errors="strict")
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")
    except (AttributeError, ValueError, OSError):
        pass


# ---------------------------------------------------------------- 存储位置

def store_path() -> Path:
    """仓库之外的固定位置；`INVEST_API_KEYS_FILE` 可整体改道（测试/CI）。"""
    override = os.environ.get("INVEST_API_KEYS_FILE")
    if override:
        return Path(override).expanduser()
    if os.name == "nt":
        base = os.environ.get("LOCALAPPDATA") or os.environ.get("APPDATA")
        if base:
            return Path(base) / APP_DIR / STORE_NAME
        return Path.home() / ".config" / APP_DIR / STORE_NAME
    base = os.environ.get("XDG_CONFIG_HOME")
    if base:
        return Path(base) / APP_DIR / STORE_NAME
    return Path.home() / ".config" / APP_DIR / STORE_NAME


def lock_file_for(path: Path) -> Path:
    return path.with_name(path.name + ".lock")


# ---------------------------------------------------------------- DPAPI

class _Blob(ctypes.Structure):
    _fields_ = [("cbData", ctypes.c_uint32), ("pbData", ctypes.POINTER(ctypes.c_char))]


def _blob(data: bytes) -> tuple[_Blob, ctypes.Array]:
    buffer = ctypes.create_string_buffer(data, max(len(data), 1))
    return _Blob(len(data), ctypes.cast(buffer, ctypes.POINTER(ctypes.c_char))), buffer


def _free(pointer) -> None:
    try:
        ctypes.windll.kernel32.LocalFree(ctypes.cast(pointer, ctypes.c_void_p))
    except Exception:  # 释放失败不影响正确性，只是泄漏一小块
        pass


def _dpapi_protect(text: str) -> bytes:
    crypt32 = ctypes.windll.crypt32
    crypt32.CryptProtectData.argtypes = [
        ctypes.POINTER(_Blob), ctypes.c_wchar_p, ctypes.POINTER(_Blob),
        ctypes.c_void_p, ctypes.c_void_p, ctypes.c_uint32, ctypes.POINTER(_Blob),
    ]
    crypt32.CryptProtectData.restype = ctypes.c_int
    source, _keep = _blob(text.encode("utf-8"))
    out = _Blob()
    ok = crypt32.CryptProtectData(
        ctypes.byref(source), "investment-system api key", None, None, None,
        CRYPTPROTECT_UI_FORBIDDEN, ctypes.byref(out),
    )
    if not ok:
        raise OSError("CryptProtectData 失败")
    try:
        return ctypes.string_at(out.pbData, out.cbData)
    finally:
        _free(out.pbData)


def _dpapi_unprotect(blob: bytes) -> str:
    crypt32 = ctypes.windll.crypt32
    crypt32.CryptUnprotectData.argtypes = [
        ctypes.POINTER(_Blob), ctypes.c_void_p, ctypes.POINTER(_Blob),
        ctypes.c_void_p, ctypes.c_void_p, ctypes.c_uint32, ctypes.POINTER(_Blob),
    ]
    crypt32.CryptUnprotectData.restype = ctypes.c_int
    source, _keep = _blob(blob)
    out = _Blob()
    ok = crypt32.CryptUnprotectData(
        ctypes.byref(source), None, None, None, None,
        CRYPTPROTECT_UI_FORBIDDEN, ctypes.byref(out),
    )
    if not ok:
        raise OSError("CryptUnprotectData 失败")
    try:
        return ctypes.string_at(out.pbData, out.cbData).decode("utf-8")
    finally:
        _free(out.pbData)


_DPAPI_READY: bool | None = None


def dpapi_available() -> bool:
    """真做一次加密-解密往返再下结论，别信「库能加载就等于能用」。"""
    global _DPAPI_READY
    if _DPAPI_READY is not None:
        return _DPAPI_READY
    ready = False
    if os.name == "nt":
        try:
            probe = _dpapi_protect("probe")
            ready = _dpapi_unprotect(probe) == "probe"
        except Exception:
            ready = False
    _DPAPI_READY = ready
    return ready


def encryption_mode() -> str:
    """当前写入用哪种方式：`dpapi` 或 `plain`。"""
    forced = (os.environ.get("INVEST_API_KEYS_ENC") or "auto").strip().lower()
    if forced in {"none", "plain", "off"}:
        return "plain"
    return "dpapi" if dpapi_available() else "plain"


def encryption_label(mode: str) -> str:
    if mode == "dpapi":
        return "DPAPI（Windows 当前用户可解；不宣称更高强度）"
    return "明文（仅把文件权限收紧到当前用户；能读该文件的本机进程都能看到密钥）"


# ---------------------------------------------------------------- 编解码

def _encode_value(mode: str, value: str) -> str:
    if mode == "dpapi":
        return base64.b64encode(_dpapi_protect(value)).decode("ascii")
    return value


def _decode_value(mode: str, stored: str, name: str) -> str:
    if mode == "dpapi":
        try:
            return _dpapi_unprotect(base64.b64decode(stored.encode("ascii")))
        except Exception as error:
            raise StoreError(
                f"条目 {name} 是 DPAPI 密文，但本机当前用户解不开（{type(error).__name__}）；"
                f"请用同一 Windows 用户重新 set 一次") from None
    return stored


# ---------------------------------------------------------------- 读写

def _normalize_name(raw: str) -> str:
    name = (raw or "").strip().lower()
    if not name:
        raise StoreError("名字不能为空")
    if not NAME_PATTERN.match(name):
        raise StoreError(f"名字 {raw!r} 不合法：只允许小写字母、数字和 _ . -，且以字母或数字开头")
    return name


def env_var_for(name: str) -> str:
    return ENV_PREFIX + re.sub(r"[^A-Za-z0-9]", "_", name).upper() + ENV_SUFFIX


def env_names() -> list[tuple[str, str]]:
    """环境里形如 `INVEST_<NAME>_KEY` 的项 → [(名字, 变量名)]，值不读出来。"""
    found = []
    seen = set()
    for variable in os.environ:
        upper = variable.upper()
        if not upper.startswith(ENV_PREFIX) or not upper.endswith(ENV_SUFFIX):
            continue
        middle = upper[len(ENV_PREFIX):-len(ENV_SUFFIX)] if upper.endswith(ENV_SUFFIX) else ""
        if not middle:
            continue
        name = middle.lower()
        if name in seen:
            continue
        seen.add(name)
        found.append((name, variable))
    return sorted(found)


def read_store() -> dict:
    """→ {"enc": "dpapi"|"plain"|None, "keys": {name: {value, note, updated_at}}}。

    内存里是明文值；写回时按当前模式重新编码。文件不存在 → 空库。
    """
    path = store_path()
    if not path.is_file():
        return {"enc": None, "keys": {}}
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeDecodeError) as error:
        raise StoreError(f"读不了存储文件 {path}（{type(error).__name__}）") from None
    except ValueError:
        raise StoreError(f"存储文件不是合法 JSON：{path}（未做任何改动）") from None
    if not isinstance(data, dict) or not isinstance(data.get("keys"), dict):
        raise StoreError(f"存储文件结构不对（缺 keys 对象）：{path}")
    mode = data.get("enc") or "plain"
    if mode not in {"dpapi", "plain"}:
        raise StoreError(f"存储文件声明了未知的 enc={mode!r}：{path}")
    keys = {}
    for name, record in data["keys"].items():
        if not isinstance(record, dict) or not isinstance(record.get("secret"), str):
            raise StoreError(f"存储文件里 {name} 这条结构不对：{path}")
        keys[name] = {
            "value": _decode_value(mode, record["secret"], name),
            "note": str(record.get("note") or ""),
            "updated_at": str(record.get("updated_at") or ""),
        }
    return {"enc": mode, "keys": keys}


def _restrict_permissions(path: Path) -> None:
    """明文存储时把文件收紧到仅当前用户（失败只提示，不阻断保存）。"""
    if os.name == "nt":
        user = os.environ.get("USERNAME")
        if not user:
            return
        try:
            subprocess.run(
                ["icacls", str(path), "/inheritance:r", "/grant:r", f"{user}:F"],
                capture_output=True, check=False, timeout=30,
            )
        except (OSError, subprocess.SubprocessError):
            pass
        return
    try:
        os.chmod(path, 0o600)
    except OSError:
        pass


def write_store(keys: dict) -> None:
    """按当前模式编码整库，临时文件 + 原子替换。调用方须已持锁。"""
    path = store_path()
    path.parent.mkdir(parents=True, exist_ok=True)
    mode = encryption_mode()
    payload = {
        "version": STORE_VERSION,
        "enc": mode,
        "keys": {
            name: {
                "secret": _encode_value(mode, entry["value"]),
                "note": entry.get("note") or "",
                "updated_at": entry.get("updated_at") or "",
            }
            for name, entry in keys.items()
        },
    }
    text = json.dumps(payload, ensure_ascii=False, indent=2, sort_keys=True) + "\n"
    handle_fd, temp_name = tempfile.mkstemp(prefix=path.name + ".", suffix=".tmp", dir=str(path.parent))
    try:
        with os.fdopen(handle_fd, "w", encoding="utf-8", newline="\n") as handle:
            handle.write(text)
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(temp_name, path)
    except BaseException:
        try:
            os.unlink(temp_name)
        except OSError:
            pass
        raise
    if mode == "plain":
        _restrict_permissions(path)


# ---------------------------------------------------------------- 工具函数

def mask(value: str) -> str:
    if len(value) <= 8:
        return "*" * len(value)
    return "****" + value[-4:]


def now_iso() -> str:
    return datetime.now(TZ).isoformat(timespec="seconds")


def _read_secret_from_stdin() -> str:
    if sys.stdin is not None and sys.stdin.isatty():
        try:
            value = getpass.getpass("密钥（输入不回显，回车结束）: ")
        except (EOFError, KeyboardInterrupt):
            raise StoreError("已取消，没有写入") from None
        return value.rstrip("\r\n")
    raw = sys.stdin.read() if sys.stdin is not None else ""
    # 管道常见的是 `echo key`，只去掉行尾换行，不动里面的空白。
    return raw.rstrip("\r\n")


# ---------------------------------------------------------------- 子命令

def _normalize_secret(value: str) -> str:
    """粘贴常把行尾的 CR/LF、或整行说明一起带进来（2026-11-09 实测：终端里粘贴后存进了
    `…6c\\r\\n`，取出来直接当请求头会被 httpx 拒为非法头值）。首尾空白一律去掉；
    去掉后中间还有空白的，说明不止粘了密钥——报错让人重粘，不猜哪一段才是密钥。"""
    v = value.strip()
    # 整串被引号包起来（终端/文档里常见）也只留中间
    for q in ('"', "'", "`"):
        if len(v) >= 2 and v[0] == q and v[-1] == q:
            v = v[1:-1].strip()
            break
    if not v:
        raise StoreError("没有读到密钥内容，没有写入")
    if any(ch.isspace() for ch in v):
        raise StoreError("密钥里还有空白，像是把说明文字也粘进来了；只粘贴密钥本身重试")
    if any(ch in v for ch in ('"', "'", "`")):
        raise StoreError("密钥里还有引号，像是把说明文字也粘进来了；只粘贴密钥本身重试")
    return v


def cmd_set(args) -> int:
    name = _normalize_name(args.name)
    secret = _normalize_secret(_read_secret_from_stdin())
    if not secret:
        print("没有读到密钥内容，没有写入", file=sys.stderr)
        return EXIT_ERROR
    try:
        with _locked(store_path()):
            store = read_store()
            previous = store["keys"].get(name) or {}
            note = args.note if args.note is not None else previous.get("note", "")
            store["keys"][name] = {"value": secret, "note": note, "updated_at": now_iso()}
            write_store(store["keys"])
    except LockTimeout:
        raise StoreError(f"密钥库被别的进程占着（锁 {lock_file_for(store_path()).name}），这次没有写入")
    print(f"已保存 {name}（{encryption_mode()}，{len(secret)} 字符），校验尾号 {mask(secret)[-4:]}")
    return EXIT_OK


def cmd_get(args) -> int:
    name = _normalize_name(args.name)
    store = read_store()
    entry = store["keys"].get(name)
    source = "file"
    if entry is not None:
        value = entry["value"]
    else:
        variable = env_var_for(name)
        value = os.environ.get(variable) or ""
        source = "env"
        if not value:
            print(
                f"没有密钥 {name}：存储文件 {store_path()} 里没有，环境变量 {variable} 也没设。\n"
                f"录入：.venv/Scripts/python.exe -X utf8 tools/api_keys.py set {name}",
                file=sys.stderr,
            )
            return EXIT_MISSING
    if args.masked:
        print(mask(value) + ("（来自环境变量）" if source == "env" else ""))
    else:
        # 标准输出契约：只有密钥本身 + 一个换行。
        sys.stdout.write(value + "\n")
    return EXIT_OK


def cmd_list(args) -> int:
    store = read_store()
    path = store_path()
    mode = store["enc"] or encryption_mode()
    print(f"存储文件：{path}（{'存在' if path.is_file() else '尚未创建'}；enc={mode}）")
    entries = store["keys"]
    if entries:
        width = max(4, max(len(name) for name in entries))
        print(f"{'名字'.ljust(width, ' ')}  尾号        更新时间            说明")
        for name in sorted(entries):
            entry = entries[name]
            tail = mask(entry["value"])
            extra = ""
            variable = env_var_for(name)
            if os.environ.get(variable):
                extra = "  ← 环境变量也有，get 取文件"
            print(f"{name.ljust(width)}  {tail.ljust(12)}  {entry['updated_at'] or '-':<19}  {entry['note'] or '-'}{extra}")
    else:
        print("（存储文件里还没有密钥）")
    # 环境变量按「名字→变量名」精确对账，避免 tick-flow / tick_flow 被当成两项。
    file_variables = {env_var_for(name).upper() for name in entries}
    from_env = [(name, variable) for (name, variable) in env_names()
                if variable.upper() not in file_variables]
    if from_env:
        print("来自环境变量（未写入文件）：")
        for name, variable in from_env:
            print(f"  {name}  {mask(os.environ.get(variable) or '')}  {variable}")
    return EXIT_OK


def cmd_remove(args) -> int:
    name = _normalize_name(args.name)
    store = read_store()
    if name not in store["keys"]:
        print(f"存储文件里没有 {name}，没有可删的", file=sys.stderr)
        return EXIT_MISSING
    if not args.yes:
        if sys.stdin is None or not sys.stdin.isatty():
            print("删除需要确认：在终端里执行，或加 --yes", file=sys.stderr)
            return EXIT_ERROR
        answer = input(f"删除 {name}？[y/N] ").strip().lower()
        if answer not in {"y", "yes"}:
            print("已取消，没有改动", file=sys.stderr)
            return EXIT_MISSING
    try:
        with _locked(store_path()):
            store = read_store()
            if name not in store["keys"]:
                print(f"{name} 已被别的进程删掉了", file=sys.stderr)
                return EXIT_MISSING
            del store["keys"][name]
            write_store(store["keys"])
    except LockTimeout:
        raise StoreError(f"密钥库被别的进程占着，这次没有改动（锁 {lock_file_for(store_path()).name}）")
    print(f"已删除 {name}")
    return EXIT_OK


def cmd_where(args) -> int:
    path = store_path()
    mode = encryption_mode()
    exists = path.is_file()
    count = ""
    if exists:
        try:
            count = f"，{len(read_store()['keys'])} 项"
        except StoreError as error:
            count = f"，读取异常：{error}"
    print(f"存储文件：{path}")
    print(f"文件状态：{'存在' if exists else '尚未创建'}{count}")
    print(f"写入方式：{mode}，{encryption_label(mode)}")
    print(f"锁文件：{lock_file_for(path)}（常驻不删）")
    return EXIT_OK


# ---------------------------------------------------------------- 入口

def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="api_keys.py",
        description="本地 API 密钥库：一处录入，别的脚本按名字取（密钥不进仓库、不进日志）。",
    )
    sub = parser.add_subparsers(dest="command", required=True)

    setter = sub.add_parser("set", help="录入或更新一项（交互输入不回显，也接受管道）")
    setter.add_argument("name", help="小写名字，如 tickflow、deepseek")
    setter.add_argument("--note", default=None, help="一句用途说明（不传则保留原有说明）")
    setter.set_defaults(func=cmd_set)

    getter = sub.add_parser("get", help="取一项；默认只输出密钥本身")
    getter.add_argument("name")
    getter.add_argument("--masked", action="store_true", help="只显示尾部 4 位")
    getter.set_defaults(func=cmd_get)

    lister = sub.add_parser("list", help="列出名字 + 掩码 + 说明 + 更新时间")
    lister.set_defaults(func=cmd_list)

    remover = sub.add_parser("remove", help="删除一项")
    remover.add_argument("name")
    remover.add_argument("--yes", action="store_true", help="跳过确认")
    remover.set_defaults(func=cmd_remove)

    where = sub.add_parser("where", help="打印存储文件路径与当前加密方式")
    where.set_defaults(func=cmd_where)
    return parser


def main(argv: list[str] | None = None) -> int:
    _use_utf8_stdout()
    args = build_parser().parse_args(argv)
    try:
        return args.func(args)
    except StoreError as error:
        print(f"api_keys: {error}", file=sys.stderr)
        return EXIT_ERROR
    except (OSError, ValueError) as error:
        print(f"api_keys: {type(error).__name__}: {error}", file=sys.stderr)
        return EXIT_ERROR


if __name__ == "__main__":
    raise SystemExit(main())
