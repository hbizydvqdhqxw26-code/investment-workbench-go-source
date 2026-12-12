"""开发读取的公共呈现：来源版本、覆盖分页、现有生成区和 Markdown AST 适配。"""
from __future__ import annotations

import hashlib
import json
import re
import shlex
import subprocess
import sys
from dataclasses import dataclass
from pathlib import Path
from typing import Any


class ReadingError(ValueError):
    pass


def configure_output() -> None:
    """CLI 使用 UTF-8，保留正文原有换行；Windows 不能再将 CRLF 转成 CRCRLF。"""
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8", newline="\n")
        except (AttributeError, ValueError):
            pass


def fingerprint(value: str | bytes) -> str:
    data = value.encode("utf-8") if isinstance(value, str) else value
    return hashlib.sha256(data).hexdigest()


def clip(value: Any, size: int = 160) -> str:
    text = " ".join(str(value).split())
    return text if len(text) <= size else text[:max(0, size - 1)] + "…"


@dataclass
class Page:
    content: Any
    start: int
    end: int
    total: int

    def coverage(self, unit: str = "项") -> str:
        shown = f"{self.start + 1}–{self.end}" if self.end > self.start else "0"
        return f"覆盖 {shown}/{self.total} {unit}；前面 {self.start}，后面 {self.total - self.end} 未展开"


def paginate(content, offset: int = 0, limit: int = 12, *, full: bool = False) -> Page:
    if offset < 0 or offset > len(content):
        raise ReadingError(f"offset 超出范围：{offset}（总量 {len(content)}）")
    if limit <= 0:
        raise ReadingError("每页数量必须大于 0")
    end = len(content) if full else min(len(content), offset + limit)
    return Page(content[offset:end], offset, end, len(content))


def check_revision(actual: str, expected: str | None, offset: int = 0) -> None:
    if expected and expected != actual:
        raise ReadingError("来源已变化：请从第一页重新读取，不能沿用旧版本偏移。")
    if offset and not expected:
        raise ReadingError("续读须携带上一页的 --revision，防止来源变化造成漏读或重复。")


def continuation(page: Page, command: list[str], revision: str) -> str:
    if page.end == page.total:
        return "本次选择范围的后面已无内容。"
    return "继续：" + shlex.join(command + ["--offset", str(page.end), "--revision", revision])


def text_view(text: str, *, source: str, command: list[str], offset: int = 0,
              chars: int = 4000, full: bool = False, revision: str | None = None,
              expected: str | None = None) -> str:
    version = revision or fingerprint(text)
    check_revision(version, expected, offset)
    page = paginate(text, offset, chars, full=full)
    return "\n".join([
        f"来源：{source}", f"版本：{version}", page.coverage("字符"),
        "--- 内容开始 ---", page.content, "--- 内容结束 ---",
        continuation(page, command, version),
    ])


def active_rows(text: str) -> list[list[str]] | None:
    """现有 project_progress 生成区四列表；None 是结构未知，[] 才是真实空。"""
    start, end = "<!-- project-progress:start -->", "<!-- project-progress:end -->"
    if start not in text or end not in text.split(start, 1)[1]:
        return None
    block = text.split(start, 1)[1].split(end, 1)[0]
    pending, accepted = "**未完成/待处理**", "**最近已接收**"
    if pending not in block or accepted not in block.split(pending, 1)[1]:
        return None
    table = block.split(pending, 1)[1].split(accepted, 1)[0]
    if table.strip() == "（无）":
        return []
    rows = []
    for line in table.splitlines():
        if not line.startswith("|"):
            continue
        cells = [cell.strip() for cell in re.split(r"(?<!\\)\|", line.strip().strip("|"))]
        if cells[0].startswith("["):
            if len(cells) != 4:
                return None
            rows.append(cells)
    return sorted(rows, key=lambda cells: cells[2], reverse=True) if rows else None


def _parse_markdown(text: str, *options: str):
    try:
        from dev_env import SRC, resolve, toolchain_env
    except ModuleNotFoundError:
        from tools.dev_env import SRC, resolve, toolchain_env
    adapter = Path(__file__).with_name("dev_markdown.mjs")
    try:
        result = subprocess.run(
            [str(resolve("node")), str(adapter), str(SRC / "frontend-react" / "package.json"), *options],
            input=text.encode("utf-8"), capture_output=True, timeout=30,
            env=toolchain_env(),
        )
    except (OSError, subprocess.SubprocessError) as exc:
        raise ReadingError(f"Markdown 解析不可用：{exc}；核对 WORKFLOW 的 Node/前端依赖环境。") from exc
    if result.returncode:
        raise ReadingError(f"remark 解析失败：{clip(result.stderr.decode('utf-8', 'replace'), 800)}；核对现役前端依赖，不使用标题正则降级。")
    return json.loads(result.stdout)


def markdown_sections(text: str) -> list[dict]:
    """懒加载现役 remark；Node 只返回行界，避免 UTF-16 offset 与 Python 索引混用。"""
    return _parse_markdown(text)


def markdown_documents(texts: list[str]) -> list[dict]:
    """一次解析多份文档的标题与链接，代码块和引用链接遵循 remark AST。"""
    return _parse_markdown(json.dumps(texts, ensure_ascii=False), "--documents")


def document_view(path: Path, *, display: str, section: str | None = None,
                  query: str = "", offset: int = 0, limit: int = 12,
                  chars: int = 4000, full: bool = False, revision: str | None = None) -> str:
    data = path.read_bytes()
    text = data.decode("utf-8")
    version = fingerprint(data)
    check_revision(version, revision, offset)
    sections = markdown_sections(text)
    lines = text.splitlines(keepends=True)
    for index, item in enumerate(sections):
        item["text"] = "".join(lines[item["line"] - 1:item["end_line"]])
        own_end = sections[index + 1]["line"] - 1 if index + 1 < len(sections) else item["end_line"]
        item["search_text"] = "".join(lines[item["line"] - 1:own_end])
    base = ["python", "tools/dev_state.py", "doc", display]
    if section:
        matches = [item for item in sections if item["id"] == section or item["title"] == section]
        if len(matches) != 1:
            detail = ", ".join(f"{x['id']}:{clip(x['title'], 80)}" for x in matches[:12])
            if len(matches) > 12:
                detail += f"；另 {len(matches) - 12} 项见索引"
            raise ReadingError(f"章节未找到或重名：{section}。请用索引中的 L行号身份。{detail}")
        item = matches[0]
        return text_view(item["text"], source=f"{display}:{item['line']}–{item['end_line']}",
                         command=base + ["--section", item["id"], "--chars", str(chars)],
                         offset=offset, chars=chars, full=full, revision=version, expected=revision)
    selected = [item for item in sections if not query or query.casefold() in item["search_text"].casefold()]
    if query:
        selected.sort(key=lambda item: query.casefold() not in item["title"].casefold())
    page = paginate(selected, offset, limit, full=full)
    command = base + ["--limit", str(limit)] + (["--query", query] if query else [])
    out = [f"文档索引：{display}；版本 {version}",
           f"全部章节 {len(sections)}；命中 {len(selected)}；{page.coverage()}",
           "章节正文至下一个同级或更高标题；父章节包含子章节。L行号身份绑定本版本。"]
    for item in page.content:
        out.append(f"{item['id']} {'#' * item['depth']} {clip(item['title'], 140)} "
                   f"（{len(item['text'])} 字符；{item['line']}–{item['end_line']} 行）")
    if page.content:
        out.append("展开：" + shlex.join(base + ["--section", page.content[0]["id"], "--revision", version]))
    out.append(continuation(page, command, version))
    return "\n".join(out)
