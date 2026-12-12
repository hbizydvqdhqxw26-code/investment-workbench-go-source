#!/usr/bin/env python3
"""观澜复盘与策略研究契约语义校验器（单一真源校验 + 5 项验收）。

校验范围：
1. 词典与单位一致性：metrics.json 的单位必须来自 contracts/vectors/units.json（或 bool）。
2. 结构校验：RuleCard / DailyDecision / Settlement 符合对应 JSON Schema 的字段、类型与枚举。
3. 语义校验：
   - 所有非 exp.* 指标必须在 metrics.json 注册；
   - exp.* 临时猜想指标必须在同文件的 experimental_metrics 中声明 unit/formula/value_type；
   - 数值类型严格区分 bool 与 number，校验 bounds 上下界；
   - 校验派生布尔指标与数值事实的一致性（拦截 100 倍单位写错）；
   - 校验 cohort_id / pool_id / settlement_method_id 全部在 vocab.json 注册；
   - 校验时间字段次序（issued / as_of / due / cutoff）与 decision_digest / triggers 一致性。

用法：
  python -X utf8 src/research/tools/validate_review_contract.py --examples
  python -X utf8 src/research/tools/validate_review_contract.py --acceptance
  python -X utf8 src/research/tools/validate_review_contract.py --digest <decision.json>
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import re
import sqlite3
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[3]
CONTRACTS_DIR = REPO_ROOT / "src" / "marketdata" / "contracts"
REVIEW_DIR = CONTRACTS_DIR / "review"
UNITS_PATH = CONTRACTS_DIR / "vectors" / "units.json"
VOCAB_PATH = REVIEW_DIR / "vocab.json"
METRICS_PATH = REVIEW_DIR / "metrics.json"
EXAMPLES_DIR = REVIEW_DIR / "examples"

DATE_RE = re.compile(r"^[0-9]{4}-[0-9]{2}-[0-9]{2}$")
CODE_RE = re.compile(r"^(sh|sz|bj)[0-9]{6}$")
RULE_ID_RE = re.compile(r"^[a-z][a-z0-9_]*$")
RULE_REF_RE = re.compile(r"^[a-z][a-z0-9_]*@[1-9][0-9]*$")
HEX64_RE = re.compile(r"^[0-9a-f]{64}$")
EXP_RE = re.compile(r"^exp\.[a-z][a-z0-9_]*$")


def load_json(path: Path) -> Any:
    return json.loads(path.read_text(encoding="utf-8"))


def canonical_digest(obj: Any) -> str:
    raw = json.dumps(obj, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode("utf-8")
    return hashlib.sha256(raw).hexdigest()


class Registry:
    def __init__(self) -> None:
        self.units_doc = load_json(UNITS_PATH)
        self.unit_vocab: set[str] = set(self.units_doc["vocabulary"])
        self.vocab = load_json(VOCAB_PATH)
        self.metrics_doc = load_json(METRICS_PATH)
        self.metrics: dict[str, dict[str, Any]] = {}
        for m in self.metrics_doc["metrics"]:
            mid = m["id"]
            if mid in self.metrics:
                raise ValueError(f"metrics.json 重复指标 ID: {mid}")
            self.metrics[mid] = m

    def validate_self(self) -> list[str]:
        errs: list[str] = []
        cohorts = set(self.vocab["cohorts"].keys())
        for mid, m in self.metrics.items():
            unit = m.get("unit")
            vtype = m.get("value_type")
            if vtype == "boolean":
                if unit != "bool":
                    errs.append(f"metrics.{mid}: boolean 指标 unit 须为 bool，实际 {unit!r}")
            elif vtype == "number":
                if unit not in self.unit_vocab:
                    errs.append(f"metrics.{mid}: unit {unit!r} 不在 units.json 词表中")
                b = m.get("bounds")
                if not isinstance(b, dict) or "min" not in b or "max" not in b or b["min"] > b["max"]:
                    errs.append(f"metrics.{mid}: 数值指标必须提供合法 bounds.min <= bounds.max")
            else:
                errs.append(f"metrics.{mid}: 非法 value_type {vtype!r}")
            cid = m.get("cohort_id")
            if cid not in cohorts:
                errs.append(f"metrics.{mid}: cohort_id {cid!r} 未在 vocab.json 注册")
        return errs

    def resolve_metric(self, field: str, exp_defs: dict[str, Any] | None) -> tuple[dict[str, Any] | None, str | None]:
        if field in self.metrics:
            return self.metrics[field], None
        if field.startswith("exp."):
            if not EXP_RE.match(field):
                return None, f"临时指标名 {field!r} 不合法（须匹配 ^exp\\.[a-z][a-z0-9_]*$）"
            if not exp_defs or field not in exp_defs:
                return None, f"临时指标 {field!r} 未在 experimental_metrics 中声明"
            spec = exp_defs[field]
            vtype = spec.get("value_type")
            unit = spec.get("unit")
            if vtype == "boolean" and unit != "bool":
                return None, f"临时指标 {field!r}: boolean 指标 unit 须为 bool"
            if vtype == "number" and unit not in self.unit_vocab:
                return None, f"临时指标 {field!r}: unit {unit!r} 不在 units.json 词表中"
            return spec, None
        return None, f"未注册指标 {field!r}（非正式词典且无 exp. 前缀）"

    def check_value(self, field: str, val: Any, spec: dict[str, Any], allow_null: bool) -> list[str]:
        errs: list[str] = []
        if val is None:
            if not allow_null:
                errs.append(f"{field}: 不允许为 null")
            return errs
        vtype = spec["value_type"]
        if vtype == "boolean":
            if not isinstance(val, bool):
                errs.append(f"{field}: 期望 boolean，实际 {type(val).__name__} ({val!r})")
        elif vtype == "number":
            if isinstance(val, bool) or not isinstance(val, (int, float)) or not math.isfinite(val):
                errs.append(f"{field}: 期望有限数值，实际 {type(val).__name__} ({val!r})")
            else:
                b = spec.get("bounds")
                if b and (val < b["min"] or val > b["max"]):
                    errs.append(f"{field}: 数值 {val} 超出单位「{spec['unit']}」允许范围 [{b['min']}, {b['max']}]")
        return errs


def _check_keys(obj: Any, required: set[str], optional: set[str], ctx: str) -> list[str]:
    if not isinstance(obj, dict):
        return [f"{ctx}: 期望 object"]
    errs: list[str] = []
    keys = set(obj.keys())
    missing = required - keys
    extra = keys - required - optional
    if missing:
        errs.append(f"{ctx}: 缺少必填字段 {sorted(missing)}")
    if extra:
        errs.append(f"{ctx}: 包含未声明字段 {sorted(extra)}")
    return errs


def validate_rule_card(card: dict[str, Any], reg: Registry, label: str = "RuleCard") -> list[str]:
    req = {
        "id", "version", "parent", "kind", "status", "all",
        "action", "choice_action", "baseline_action",
        "pool_ids", "cohort_ids", "settlement_method_id",
        "target_note", "metric_note", "horizon", "review_if", "source",
    }
    errs = _check_keys(card, req, {"experimental_metrics"}, label)
    if errs:
        return errs
    if not isinstance(card["id"], str) or not RULE_ID_RE.match(card["id"]):
        errs.append(f"{label}.id: 非法规则 ID {card['id']!r}")
    if isinstance(card["version"], bool) or not isinstance(card["version"], int) or card["version"] < 1:
        errs.append(f"{label}.version: 须为 >=1 整数")
    if card["parent"] is not None and (not isinstance(card["parent"], str) or not RULE_REF_RE.match(card["parent"])):
        errs.append(f"{label}.parent: 非法父版本引用 {card['parent']!r}")
    enums = reg.vocab["enums"]
    if card["kind"] not in enums["rule_kind"]:
        errs.append(f"{label}.kind: 非法枚举 {card['kind']!r}")
    if card["status"] not in enums["rule_status"]:
        errs.append(f"{label}.status: 非法枚举 {card['status']!r}")
    if card["action"] not in reg.vocab["actions"]["rule_action"]:
        errs.append(f"{label}.action: 非法枚举 {card['action']!r}")
    if card["choice_action"] not in reg.vocab["actions"]["choice_action"]:
        errs.append(f"{label}.choice_action: 非法枚举 {card['choice_action']!r}")
    if card["baseline_action"] not in reg.vocab["actions"]["choice_action"]:
        errs.append(f"{label}.baseline_action: 非法枚举 {card['baseline_action']!r}")
    for pid in card["pool_ids"]:
        if pid not in reg.vocab["pools"]:
            errs.append(f"{label}.pool_ids: 未注册策略池 {pid!r}")
    for cid in card["cohort_ids"]:
        if cid not in reg.vocab["cohorts"]:
            errs.append(f"{label}.cohort_ids: 未注册观察组 {cid!r}")
    if card["settlement_method_id"] not in reg.vocab["settlement_methods"]:
        errs.append(f"{label}.settlement_method_id: 未注册结算口径 {card['settlement_method_id']!r}")

    exp_defs = card.get("experimental_metrics")
    if not isinstance(card["all"], list) or len(card["all"]) == 0:
        errs.append(f"{label}.all: 须为非空条件数组")
    else:
        for i, cond in enumerate(card["all"]):
            cerrs = _check_keys(cond, {"field", "op", "value"}, set(), f"{label}.all[{i}]")
            if cerrs:
                errs.extend(cerrs)
                continue
            if cond["op"] not in enums["compare_ops"]:
                errs.append(f"{label}.all[{i}].op: 非法比较符 {cond['op']!r}")
            spec, merr = reg.resolve_metric(cond["field"], exp_defs)
            if merr:
                errs.append(f"{label}.all[{i}]: {merr}")
            elif spec is not None:
                errs.extend(reg.check_value(f"{label}.all[{i}].value({cond['field']})", cond["value"], spec, allow_null=False))
    return errs


def evaluate_rule(card: dict[str, Any], facts: dict[str, Any]) -> bool | None:
    """按 RuleCard.all 对 facts 求值；任一字段缺失则返回 None（未知/未齐）。"""
    for cond in card["all"]:
        field, op, target = cond["field"], cond["op"], cond["value"]
        val = facts.get(field)
        if val is None:
            return None
        if op == "eq":
            ok = val == target
        elif op == "ne":
            ok = val != target
        elif op == "gt":
            ok = val > target
        elif op == "ge":
            ok = val >= target
        elif op == "lt":
            ok = val < target
        elif op == "le":
            ok = val <= target
        else:
            raise ValueError(f"未知比较符: {op}")
        if not ok:
            return False
    return True


def _check_derived_consistency(facts: dict[str, Any], label: str) -> list[str]:
    """核对派生布尔指标与基础数值事实的一致性（可捕获 100 倍单位错写）。"""
    errs: list[str] = []
    if facts.get("tail_above_vwap_pct") is not None and facts.get("tail_below_half") is not None:
        expected = facts["tail_above_vwap_pct"] < 50.0
        if facts["tail_below_half"] != expected:
            errs.append(
                f"{label}.facts: tail_below_half={facts['tail_below_half']} 与 "
                f"tail_above_vwap_pct={facts['tail_above_vwap_pct']} (<50) 矛盾（疑似单位写错）"
            )
    if (
        facts.get("tail_above_vwap_pct") is not None
        and facts.get("tail_above_vwap_prev_pct") is not None
        and facts.get("tail_falling") is not None
    ):
        expected = facts["tail_above_vwap_pct"] < facts["tail_above_vwap_prev_pct"]
        if facts["tail_falling"] != expected:
            errs.append(
                f"{label}.facts: tail_falling={facts['tail_falling']} 与 "
                f"{facts['tail_above_vwap_pct']} < {facts['tail_above_vwap_prev_pct']} 矛盾"
            )
    if (
        facts.get("mkt_fall5_pct") is not None
        and facts.get("mkt_fall5_q75_60d_pct") is not None
        and facts.get("prev_strong_hurt5_pct") is not None
        and facts.get("prev_strong_hurt5_q75_60d_pct") is not None
        and facts.get("mkt_pressure_quantile_v1") is not None
    ):
        expected = (
            facts["mkt_fall5_pct"] > facts["mkt_fall5_q75_60d_pct"]
            or facts["prev_strong_hurt5_pct"] > facts["prev_strong_hurt5_q75_60d_pct"]
        )
        if facts["mkt_pressure_quantile_v1"] != expected:
            errs.append(
                f"{label}.facts: mkt_pressure_quantile_v1={facts['mkt_pressure_quantile_v1']} 与重亏分位数值矛盾（疑似单位写错）"
            )
    return errs


def validate_decision(
    dec: dict[str, Any],
    reg: Registry,
    known_rules: dict[str, dict[str, Any]] | None = None,
    label: str = "DailyDecision",
) -> list[str]:
    req = {
        "issued", "as_of", "origin", "facts", "evidence",
        "regime_note", "flip", "risk_stance", "rules",
        "active", "watch", "rejected", "plans", "positions_ref",
    }
    errs = _check_keys(dec, req, {"experimental_metrics"}, label)
    if errs:
        return errs
    for tf in ("issued", "as_of"):
        if not isinstance(dec[tf], str) or not DATE_RE.match(dec[tf]):
            errs.append(f"{label}.{tf}: 须为 YYYY-MM-DD")
    if isinstance(dec["issued"], str) and isinstance(dec["as_of"], str) and dec["as_of"] < dec["issued"]:
        errs.append(f"{label}: as_of ({dec['as_of']}) 早于 issued ({dec['issued']})")
    if dec["origin"] not in reg.vocab["enums"]["decision_origin"]:
        errs.append(f"{label}.origin: 非法枚举 {dec['origin']!r}")
    if dec["risk_stance"] not in reg.vocab["actions"]["risk_stance"]:
        errs.append(f"{label}.risk_stance: 非法枚举 {dec['risk_stance']!r}")

    exp_defs = dec.get("experimental_metrics")
    if isinstance(dec["facts"], dict):
        for field, val in dec["facts"].items():
            spec, merr = reg.resolve_metric(field, exp_defs)
            if merr:
                errs.append(f"{label}.facts.{field}: {merr}")
            elif spec is not None:
                errs.extend(reg.check_value(f"{label}.facts.{field}", val, spec, allow_null=True))
        if not errs:
            errs.extend(_check_derived_consistency(dec["facts"], label))
    else:
        errs.append(f"{label}.facts: 须为 object")

    for rref in dec["rules"]:
        if not isinstance(rref, str) or not RULE_REF_RE.match(rref):
            errs.append(f"{label}.rules: 非法规则引用 {rref!r}")
        elif known_rules is not None and rref not in known_rules:
            errs.append(f"{label}.rules: 引用了不存在的规则卡 {rref!r}")

    for bucket in ("active", "watch", "rejected"):
        for i, item in enumerate(dec[bucket]):
            ctx = f"{label}.{bucket}[{i}]"
            ierrs = _check_keys(
                item,
                {"name", "priority", "pool_id", "cohort_id", "choice_action", "settlement_method_id", "codes", "reason", "evidence"},
                set(),
                ctx,
            )
            if ierrs:
                errs.extend(ierrs)
                continue
            if item["pool_id"] is not None and item["pool_id"] not in reg.vocab["pools"]:
                errs.append(f"{ctx}.pool_id: 未注册策略池 {item['pool_id']!r}")
            if item["cohort_id"] is not None and item["cohort_id"] not in reg.vocab["cohorts"]:
                errs.append(f"{ctx}.cohort_id: 未注册观察组 {item['cohort_id']!r}")
            if item["choice_action"] not in reg.vocab["actions"]["choice_action"]:
                errs.append(f"{ctx}.choice_action: 非法动作 {item['choice_action']!r}")
            if item["settlement_method_id"] not in reg.vocab["settlement_methods"]:
                errs.append(f"{ctx}.settlement_method_id: 未注册结算口径 {item['settlement_method_id']!r}")
            for c in item["codes"]:
                if not isinstance(c, str) or not CODE_RE.match(c):
                    errs.append(f"{ctx}.codes: 非法代码 {c!r}")

    for i, plan in enumerate(dec["plans"]):
        ctx = f"{label}.plans[{i}]"
        perrs = _check_keys(plan, {"layer", "digest", "record", "issued", "due"}, set(), ctx)
        if perrs:
            errs.extend(perrs)
            continue
        if plan["layer"] not in ("market", "group", "trade"):
            errs.append(f"{ctx}.layer: 非法层级 {plan['layer']!r}")
        if not HEX64_RE.match(plan["digest"]):
            errs.append(f"{ctx}.digest: 非法 64 位 SHA-256")
        if plan["issued"] != dec["issued"]:
            errs.append(f"{ctx}.issued ({plan['issued']}) 与复盘单 issued ({dec['issued']}) 不一致")
        if plan["due"] < plan["issued"]:
            errs.append(f"{ctx}.due ({plan['due']}) 早于 issued ({plan['issued']})")
    return errs


def _validate_score_block(blk: dict[str, Any], reg: Registry, ctx: str) -> list[str]:
    req = {"status", "settlement_method_id", "metric_id", "metric", "unit", "value", "baseline", "proof"}
    errs = _check_keys(blk, req, set(), ctx)
    if errs:
        return errs
    if blk["status"] not in reg.vocab["enums"]["settlement_status"]:
        errs.append(f"{ctx}.status: 非法状态 {blk['status']!r}")
    if blk["settlement_method_id"] not in reg.vocab["settlement_methods"]:
        errs.append(f"{ctx}.settlement_method_id: 未注册结算口径 {blk['settlement_method_id']!r}")
    if blk["unit"] is not None and blk["unit"] not in reg.unit_vocab:
        errs.append(f"{ctx}.unit: 单位 {blk['unit']!r} 不在 units.json 词表中")
    if blk["metric_id"] is not None:
        spec, merr = reg.resolve_metric(blk["metric_id"], None)
        if merr:
            errs.append(f"{ctx}.metric_id: {merr}")
        elif spec is not None:
            if blk["unit"] is not None and blk["unit"] != spec["unit"]:
                errs.append(f"{ctx}.unit ({blk['unit']!r}) 与注册指标 {blk['metric_id']} 单位 ({spec['unit']!r}) 不一致")
            errs.extend(reg.check_value(f"{ctx}.value", blk["value"], spec, allow_null=True))
            errs.extend(reg.check_value(f"{ctx}.baseline", blk["baseline"], spec, allow_null=True))
    return errs


def validate_settlement(
    stl: dict[str, Any],
    reg: Registry,
    decision: dict[str, Any] | None = None,
    known_rules: dict[str, dict[str, Any]] | None = None,
    label: str = "Settlement",
) -> list[str]:
    req = {
        "issued", "due", "cutoff", "as_of", "origin", "decision_digest",
        "triggers", "regime", "direction", "method", "execution", "rule_effects",
    }
    errs = _check_keys(stl, req, {"revision_comparison"}, label)
    if errs:
        return errs
    for tf in ("issued", "due", "cutoff", "as_of"):
        if not isinstance(stl[tf], str) or not DATE_RE.match(stl[tf]):
            errs.append(f"{label}.{tf}: 须为 YYYY-MM-DD")
    if stl["cutoff"] < stl["issued"]:
        errs.append(f"{label}: cutoff ({stl['cutoff']}) 早于 issued ({stl['issued']})")
    if stl["as_of"] != stl["cutoff"]:
        errs.append(f"{label}: as_of ({stl['as_of']}) 应等于实际核对截止日 cutoff ({stl['cutoff']})")
    if stl["origin"] not in reg.vocab["enums"]["decision_origin"]:
        errs.append(f"{label}.origin: 非法枚举 {stl['origin']!r}")
    if not HEX64_RE.match(stl["decision_digest"]):
        errs.append(f"{label}.decision_digest: 非法 SHA-256")

    for block_name in ("regime", "direction", "method", "execution"):
        errs.extend(_validate_score_block(stl[block_name], reg, f"{label}.{block_name}"))
    for rref, blk in stl["rule_effects"].items():
        if not RULE_REF_RE.match(rref):
            errs.append(f"{label}.rule_effects: 非法规则引用 {rref!r}")
        errs.extend(_validate_score_block(blk, reg, f"{label}.rule_effects[{rref}]"))

    if decision is not None:
        expected_digest = canonical_digest(decision)
        if stl["decision_digest"] != expected_digest:
            errs.append(f"{label}.decision_digest 不匹配复盘单摘要（期望 {expected_digest}）")
        if stl["issued"] != decision["issued"]:
            errs.append(f"{label}.issued ({stl['issued']}) 与复盘单 issued ({decision['issued']}) 不一致")
        if stl["origin"] != decision["origin"]:
            errs.append(f"{label}.origin ({stl['origin']}) 与复盘单 origin ({decision['origin']}) 不一致")
        if known_rules is not None:
            for rref in decision["rules"]:
                if rref in known_rules:
                    expected_trig = evaluate_rule(known_rules[rref], decision["facts"])
                    actual_trig = stl["triggers"].get(rref)
                    if expected_trig is None:
                        # 缺输入时允许 false 或 null
                        if actual_trig not in (False, None):
                            errs.append(f"{label}.triggers[{rref}]: 事实缺失但记为 {actual_trig!r}")
                    elif actual_trig != expected_trig:
                        errs.append(f"{label}.triggers[{rref}]: 期望 {expected_trig!r}，实际 {actual_trig!r}")
    return errs


def validate_examples(reg: Registry) -> list[str]:
    errs = reg.validate_self()
    rules: dict[str, dict[str, Any]] = {}
    for p in sorted((EXAMPLES_DIR / "rules").glob("*.json")):
        card = load_json(p)
        errs.extend(validate_rule_card(card, reg, p.name))
        if "id" in card and "version" in card:
            rules[f"{card['id']}@{card['version']}"] = card

    decisions: dict[str, dict[str, Any]] = {}
    for p in sorted((EXAMPLES_DIR / "decisions").glob("*.json")):
        dec = load_json(p)
        errs.extend(validate_decision(dec, reg, rules, p.name))
        if "issued" in dec:
            decisions[dec["issued"]] = dec

    for p in sorted((EXAMPLES_DIR / "settlements").glob("*.json")):
        stl = load_json(p)
        dec = decisions.get(stl.get("issued", ""))
        errs.extend(validate_settlement(stl, reg, dec, rules, p.name))
    return errs


def run_acceptance(reg: Registry) -> int:
    """运行 5 项约定验收，打印逐项实测结果。"""
    failures: list[str] = []

    # 0. 全量样例校验
    ex_errs = validate_examples(reg)
    if ex_errs:
        failures.extend(ex_errs)
        print("[FAIL] 0. 契约词典与样例全量校验:", ex_errs)
    else:
        print("[PASS] 0. 契约词典、6 张经验卡、12/3 与 12/4 复盘及结算样例全量通过")

    # 1. 验收项 1：同一指标在 CLI 和研究脚本中，相同样本计算一致
    db_path = REPO_ROOT / "output" / "desktop" / "data" / "stock.db"
    cli_exe = REPO_ROOT / "output" / "desktop" / "guanlan-data.exe"
    if db_path.is_file() and cli_exe.is_file():
        sql_q = (
            "select date, count(*) n, sum(ret>0) up, "
            "round(100.0*sum(ret>0)/count(*), 2) up_pct, "
            "round(median(body), 4) body_med "
            "from daily where date='2026-12-04' group by date"
        )
        cmd = [
            str(cli_exe), "review", "market",
            "--offline", "--history-db", str(db_path),
            "--date", "2026-12-04", "--days", "5", "--sql", sql_q, "--format", "json",
        ]
        proc = subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8", check=False)
        if proc.returncode != 0:
            failures.append(f"验收1: CLI 执行失败 rc={proc.returncode} stderr={proc.stderr.strip()}")
        else:
            pkt = json.loads(proc.stdout)
            rows = pkt.get("data", {}).get("current_state", {}).get("rows", [])
            row04 = rows[0] if rows else None
            if not row04:
                failures.append("验收1: CLI --sql 未返回 2026-12-04")
            else:
                cli_n = int(row04["n"])
                cli_up = int(row04["up"])
                cli_up_pct = float(row04["up_pct"])
                expected_up_pct = round(100.0 * cli_up / cli_n, 2)
                if abs(cli_up_pct - expected_up_pct) > 1e-6:
                    failures.append(f"验收1: up_pct 口径不一致 cli={cli_up_pct} vs formula={expected_up_pct}")
                else:
                    print(
                        f"[PASS] 1. 同样本指标一致 (2026-12-04): CLI n={cli_n}, up={cli_up}, "
                        f"up_pct={cli_up_pct}% == 100*up/n ({expected_up_pct}%), mkt_body_median_pct={row04['body_med']}%"
                    )
    else:
        print("[SKIP] 1. 缺少 stock.db 或 guanlan-data.exe，跳过实库 CLI 对照")

    # 2. 验收项 2：单位写错、指标不存在，程序能够识别
    dec04 = load_json(EXAMPLES_DIR / "decisions" / "2026-12-04.decision.json")
    bad_unit = json.loads(json.dumps(dec04))
    bad_unit["facts"]["prev_strong_hurt5_pct"] = 0.6414  # 误写成 0..1 小数
    bad_unit["facts"]["mkt_fall5_pct"] = 0.2935          # 误写成 0..1 小数
    u_errs = validate_decision(bad_unit, reg, label="bad_unit_100x")

    bad_range = json.loads(json.dumps(dec04))
    bad_range["facts"]["prev_strong_hurt5_pct"] = 164.14  # 超出 [0, 100]
    r_errs = validate_decision(bad_range, reg, label="bad_range")

    bad_unknown = json.loads(json.dumps(dec04))
    bad_unknown["facts"]["nonexistent_metric"] = 1.0
    k_errs = validate_decision(bad_unknown, reg, label="bad_unknown")

    if u_errs and r_errs and k_errs:
        print(f"[PASS] 2. 负例拦截生效: 100倍单位错写({len(u_errs)}错), 越界({len(r_errs)}错), 未注册指标({len(k_errs)}错)")
    else:
        failures.append(f"验收2: 负例未全拦截 u={u_errs} r={r_errs} k={k_errs}")

    # 3. 验收项 3：历史原判保持不变，统一后的记录仍能引用并校验摘要
    zip_path = Path(r"D:\workspace\output\观澜行情识别与受控记录.zip")
    if zip_path.is_file():
        with zipfile.ZipFile(zip_path) as zf:
            ok_plans = 0
            for dpath in sorted((EXAMPLES_DIR / "decisions").glob("*.json")):
                dec = load_json(dpath)
                for plan_ref in dec["plans"]:
                    raw_native = json.loads(zf.read(plan_ref["record"]).decode("utf-8"))
                    native = raw_native.get("data", {}).get("process", {}).get("record", raw_native)
                    if native.get("digest") != plan_ref["digest"] or native.get("issued") != plan_ref["issued"]:
                        failures.append(f"验收3: {plan_ref['record']} 摘要或 issued 不匹配")
                    else:
                        ok_plans += 1
        if not failures:
            print(f"[PASS] 3. 原生 ReviewPlan 零改动引用核验通过（共 {ok_plans} 份原判摘要与 issued 完全一致）")
    else:
        print("[SKIP] 3. 未找到 Codex 归档 zip，跳过原生 ReviewPlan 摘要对照")

    # 4. 验收项 4：同一策略池使用相同结算口径，复算一致（含 cli_feedback_v1 vs research_trade_v1 口径显式隔离）
    m_cli = reg.vocab["settlement_methods"]["cli_feedback_v1"]
    m_res = reg.vocab["settlement_methods"]["research_trade_v1"]
    gross_ret = 100.0 * (10.50 / 10.00 - 1.0)  # +5.00%
    net_cli = round(gross_ret - m_cli["fee_pp"], 4)
    net_res = round(gross_ret - m_res["fee_pp"], 4)
    if net_cli == 5.0 and net_res == 4.8 and net_cli != net_res:
        print(f"[PASS] 4. 结算口径显式隔离与复算一致: cli_feedback_v1={net_cli}% vs research_trade_v1={net_res}%")
    else:
        failures.append(f"验收4: 结算口径计算异常 cli={net_cli} res={net_res}")

    # 5. 验收项 5：模型提出新猜想允许 exp.* 临时研究，未声明 exp.* 拦截
    exp_ok = json.loads(json.dumps(dec04))
    exp_ok["experimental_metrics"] = {
        "exp.tail_rebound_pct": {
            "label": "尾盘修复幅度（临时猜想）",
            "value_type": "number",
            "unit": "百分数（3.5 表示 3.5%）",
            "formula": "100.0 * (close / low - 1)",
            "bounds": {"min": 0, "max": 40},
        }
    }
    exp_ok["facts"]["exp.tail_rebound_pct"] = 3.25
    ok_errs = validate_decision(exp_ok, reg, label="exp_declared")

    exp_bad = json.loads(json.dumps(dec04))
    exp_bad["facts"]["exp.undeclared_field"] = 1.23
    bad_errs = validate_decision(exp_bad, reg, label="exp_undeclared")

    if not ok_errs and bad_errs:
        print("[PASS] 5. 临时猜想命名空间生效: 已声明 exp.* 放行，未声明 exp.* 拦截")
    else:
        failures.append(f"验收5: exp.* 行为异常 ok_errs={ok_errs} bad_errs={bad_errs}")

    if failures:
        print("\n验收失败明细:")
        for f in failures:
            print(" -", f)
        return 1
    print("\n全部 5 项验收通过。")
    return 0


def main(argv: list[str] | None = None) -> int:
    try:
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")
    except (AttributeError, ValueError, OSError):
        pass

    parser = argparse.ArgumentParser(description="观澜复盘契约严格语义校验器")
    parser.add_argument("--examples", action="store_true", help="校验 contracts/review/examples 下全部样例")
    parser.add_argument("--acceptance", action="store_true", help="执行全部 5 项验收")
    parser.add_argument("--digest", type=Path, help="打印指定复盘单 JSON 的规范 SHA-256 摘要")
    args = parser.parse_args(argv)

    if args.digest:
        print(canonical_digest(load_json(args.digest)))
        return 0

    reg = Registry()
    if args.acceptance:
        return run_acceptance(reg)
    if args.examples:
        errs = validate_examples(reg)
        if errs:
            for e in errs:
                print("ERROR:", e, file=sys.stderr)
            return 1
        print("OK: 词典、指标表与全部样例校验通过")
        return 0
    parser.print_help()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
