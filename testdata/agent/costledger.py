#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
costledger.py —— A/B 答题会话的平台侧成本账本读取工具（无第三方依赖，python3）。

背景：
  agent 自报的工具调用次数已被证不可靠（gate-7 预跑自报 13、平台实际 14），
  且 read_chat_session 与完成通知都不回传 token 数。唯一可信的取数通路是
  答题会话自己的 transcript：~/.qoder-cn/projects/<project-slug>/<sessionId>.jsonl，
  逐行 JSON，其中 assistant 行的 message.usage 带平台侧真实字段。

字段语义（务必阅读 COST-LEDGER.md 的三条禁令）：
  credits                —— 平台实数，可用，逐 usage 行求和
  billable               —— usage 行里的布尔值，本工具统计"计费轮次数"（True 的行数）
  context_usage_ratio    —— 每轮上下文占用比，取 max 即峰值
  input_tokens / output_tokens / cache_* —— 恒为 0（平台脱敏），绝不作为用量输出
  message.content[].type=="tool_use" 的块带 name，用于统计调用构成

**subagent 计入（2026-12-18 第七轮的测量缺陷修正）**：
  答题会话用 Agent 工具派子会话时，子会话 transcript 落在
  `~/.qoder-cn/projects/<slug>/<sessionId>/subagents/agent-*.jsonl`，
  **父 transcript 的 usage 完全不含这部分**（实测裸组 rep1 父 6.48 credits / 23 次调用，
  4 个子会话另计 33.58 credits / 104 次调用 ⇒ 只读父文件会把成本压到 1/6）。
  因此本工具默认输出三档：parent_*（只父会话）、subagent_*（子会话合计）、total_*（相加），
  成本轴一律以 total_* 为准；双臂是否都派子会话属臂对称性证据，需一并登记。

健壮性：
  容忍坏行（跳过并计数，text 输出报 skipped_lines）与缺字段。
  大文件逐行流式解析，只保留聚合数字，不落任何 transcript 内容。

用法：
  python3 costledger.py --session <sessionId|jsonl路径> [--format json|tsv|text] [--parent-only]
  python3 costledger.py --session <...> --tsv-row task,arm,rep,note
  python3 costledger.py --header
  python3 costledger.py --selftest
"""

import argparse
import glob
import json
import os
import sys
from datetime import datetime, timezone

# 账本表头（第七轮起含成本三列；旧版 9 列无 credits，会让成本轴判据无数据可依）
TSV_HEADER = ["task", "arm", "rep", "toolCalls", "credits", "billable", "maxCtxRatio",
              "subagents", "wallMs", "tokens", "source", "pre_registered_at", "note"]

# gate-7 预跑会话：期望值是人工核算确认过的，勿改动以迁就实现
SELFTEST_SESSION = "ee0dd9da-8066-5fc5-a55b-f0d61181ce7a"
SELFTEST_EXPECT = {
    "tool_use_total": 14,
    "credits": 3.8678,               # 与 round(credits, 4) 比较
    "billable": 15,
    "max_context_usage_ratio": 0.32,  # 与 round(ratio, 2) 比较
}
# 有子会话的对照（第七轮裸组 rep1）：钉住"子会话必须被计进 total"这条修好的路
SELFTEST_TREE_SESSION = "543f3a31-1945-50ff-a205-ec56e7021355"
SELFTEST_TREE_EXPECT = {
    "parent_tool_use_total": 23,
    "parent_credits": 6.4799,
    "subagent_count": 4,
    "subagent_tool_use_total": 104,
    "subagent_credits": 33.578,
    "total_credits": 40.0579,
    "total_tool_use_total": 127,
}



def resolve_session(arg):
    """把 sessionId 或路径解析为 (jsonl 绝对路径, project_slug)。找不到返回 None。"""
    if os.path.sep in arg or arg.endswith(".jsonl"):
        p = os.path.abspath(os.path.expanduser(arg))
        if os.path.isfile(p):
            return p, os.path.basename(os.path.dirname(p))
        return None
    home = os.path.expanduser("~")
    pattern = os.path.join(home, ".qoder-cn", "projects", "*", arg + ".jsonl")
    matches = sorted(glob.glob(pattern))
    if not matches:
        return None
    # 同名会话理论上每项目一份；取最大的一份并在 stderr 提示歧义
    if len(matches) > 1:
        sys.stderr.write("警告: 匹配到多个 transcript，取字节数最大者\n")
        for m in matches:
            sys.stderr.write("  %s (%d bytes)\n" % (m, os.path.getsize(m)))
        matches.sort(key=os.path.getsize, reverse=True)
    p = matches[0]
    return p, os.path.basename(os.path.dirname(p))


def parse_ts(v):
    """ISO8601 UTC（可能带 Z 后缀）→ aware datetime；解析失败返回 None。"""
    if not isinstance(v, str) or not v:
        return None
    try:
        if v.endswith("Z"):
            v = v[:-1] + "+00:00"
        dt = datetime.fromisoformat(v)
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=timezone.utc)
        return dt
    except ValueError:
        return None


def analyze(path):
    """逐行流式解析 transcript，只返回聚合数字。"""
    rec = {
        "session_id": None,
        "jsonl_path": path,
        "jsonl_bytes": os.path.getsize(path),
        "tool_use_total": 0,
        "tool_use_by_name": {},
        "assistant_turns": 0,
        "usage_turns": 0,
        "credits": 0.0,
        "billable": 0,
        "max_context_usage_ratio": 0.0,
        "first_ts": None,
        "last_ts": None,
        "duration_ms": None,
        "skipped_lines": 0,
        "total_lines": 0,
    }
    first_dt = None
    last_dt = None
    with open(path, "r", encoding="utf-8", errors="replace") as f:
        for line in f:
            rec["total_lines"] += 1
            line = line.strip()
            if not line:
                continue
            try:
                obj = json.loads(line)
            except (ValueError, UnicodeDecodeError):
                rec["skipped_lines"] += 1  # 坏行：跳过但计数
                continue
            if not isinstance(obj, dict):
                rec["skipped_lines"] += 1
                continue
            if rec["session_id"] is None:
                rec["session_id"] = obj.get("sessionId")

            # 墙钟时间：任何带合法 timestamp 的行都参与
            dt = parse_ts(obj.get("timestamp"))
            if dt is not None:
                if first_dt is None or dt < first_dt:
                    first_dt = dt
                if last_dt is None or dt > last_dt:
                    last_dt = dt

            if obj.get("type") != "assistant":
                continue
            rec["assistant_turns"] += 1
            msg = obj.get("message")
            if not isinstance(msg, dict):
                continue

            # 工具调用构成：message.content[] 中 type=="tool_use" 的块
            content = msg.get("content")
            if isinstance(content, list):
                for block in content:
                    if isinstance(block, dict) and block.get("type") == "tool_use":
                        name = block.get("name") or "?"
                        rec["tool_use_total"] += 1
                        rec["tool_use_by_name"][name] = \
                            rec["tool_use_by_name"].get(name, 0) + 1

            # 平台计费字段：在 message.usage（不是顶层 usage）
            usage = msg.get("usage")
            if isinstance(usage, dict):
                rec["usage_turns"] += 1
                c = usage.get("credits")
                if isinstance(c, (int, float)):
                    rec["credits"] += float(c)
                if usage.get("billable") is True:
                    rec["billable"] += 1
                r = usage.get("context_usage_ratio")
                if isinstance(r, (int, float)) and float(r) > rec["max_context_usage_ratio"]:
                    rec["max_context_usage_ratio"] = float(r)

    if first_dt is not None:
        rec["first_ts"] = first_dt.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"
    if last_dt is not None:
        rec["last_ts"] = last_dt.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"
    if first_dt is not None and last_dt is not None:
        rec["duration_ms"] = int((last_dt - first_dt).total_seconds() * 1000)
    return rec


def analyze_tree(path):
    """父会话 + `<sessionId>/subagents/*.jsonl` 子会话的合并账。

    返回的 rec 里：原有键＝父会话（口径不变，历史账本可比），
    新增 parent_*（同值副本）、subagent_*（子会话合计）、total_*（相加）。
    """
    rec = analyze(path)
    sid = rec["session_id"] or os.path.splitext(os.path.basename(path))[0]
    kids = sorted(glob.glob(os.path.join(os.path.dirname(path), sid, "subagents", "*.jsonl")))
    for k in ("tool_use_total", "credits", "billable"):
        rec["parent_" + k] = rec[k]
    rec["parent_max_context_usage_ratio"] = rec["max_context_usage_ratio"]
    rec["subagent_count"] = len(kids)
    rec["subagent_tool_use_total"] = 0
    rec["subagent_credits"] = 0.0
    rec["subagent_billable"] = 0
    rec["subagent_max_context_usage_ratio"] = 0.0
    rec["subagent_duration_ms"] = 0
    rec["subagent_by_name"] = {}
    firsts, lasts = [], []
    if rec["first_ts"]:
        firsts.append(rec["first_ts"])
    if rec["last_ts"]:
        lasts.append(rec["last_ts"])
    for kp in kids:
        k = analyze(kp)
        rec["subagent_tool_use_total"] += k["tool_use_total"]
        rec["subagent_credits"] += k["credits"]
        rec["subagent_billable"] += k["billable"]
        rec["subagent_max_context_usage_ratio"] = max(rec["subagent_max_context_usage_ratio"],
                                                     k["max_context_usage_ratio"])
        rec["subagent_duration_ms"] += k["duration_ms"] or 0
        for n, c in k["tool_use_by_name"].items():
            rec["subagent_by_name"][n] = rec["subagent_by_name"].get(n, 0) + c
        if k["first_ts"]:
            firsts.append(k["first_ts"])
        if k["last_ts"]:
            lasts.append(k["last_ts"])
    rec["tool_use_total"] = rec["parent_tool_use_total"] + rec["subagent_tool_use_total"]
    rec["credits"] = rec["parent_credits"] + rec["subagent_credits"]
    rec["billable"] = rec["parent_billable"] + rec["subagent_billable"]
    rec["max_context_usage_ratio"] = max(rec["parent_max_context_usage_ratio"],
                                         rec["subagent_max_context_usage_ratio"])
    if firsts and lasts:
        rec["span_ms"] = int((parse_ts(max(lasts)) - parse_ts(min(firsts))).total_seconds() * 1000)
    else:
        rec["span_ms"] = rec["duration_ms"]
    rec["subagent_paths"] = kids
    return rec


def fmt_number(v, nd=4):
    return round(v, nd) if isinstance(v, float) else v


def out_text(rec, slug):
    lines = []
    lines.append("session_id              : %s" % (rec["session_id"] or "?"))
    lines.append("project_slug            : %s" % slug)
    lines.append("jsonl_path              : %s" % rec["jsonl_path"])
    lines.append("jsonl_bytes             : %d" % rec["jsonl_bytes"])
    lines.append("total_lines             : %d" % rec["total_lines"])
    lines.append("skipped_lines           : %d" % rec["skipped_lines"])
    lines.append("assistant_turns         : %d" % rec["assistant_turns"])
    lines.append("usage_turns             : %d" % rec["usage_turns"])
    lines.append("tool_use_total          : %d" % rec["tool_use_total"])
    for name in sorted(rec["tool_use_by_name"], key=lambda k: (-rec["tool_use_by_name"][k], k)):
        lines.append("  tool %-20s: %d" % (name, rec["tool_use_by_name"][name]))
    lines.append("credits                 : %.4f" % rec["credits"])
    lines.append("billable                : %d" % rec["billable"])
    lines.append("max_context_usage_ratio : %.4f" % rec["max_context_usage_ratio"])
    if "parent_credits" in rec:
        lines.append("  parent  tool_use=%d credits=%.4f billable=%d maxCtx=%.4f" %
                     (rec["parent_tool_use_total"], rec["parent_credits"],
                      rec["parent_billable"], rec["parent_max_context_usage_ratio"]))
        lines.append("  sub     sessions=%d tool_use=%d credits=%.4f billable=%d maxCtx=%.4f" %
                     (rec["subagent_count"], rec["subagent_tool_use_total"], rec["subagent_credits"],
                      rec["subagent_billable"], rec["subagent_max_context_usage_ratio"]))
        lines.append("  by_name : %s" % json.dumps(rec["subagent_by_name"], sort_keys=True))
    lines.append("first_ts                : %s" % (rec["first_ts"] or "na"))
    lines.append("last_ts                 : %s" % (rec["last_ts"] or "na"))
    lines.append("duration_ms             : %s" %
                 ("na" if rec["duration_ms"] is None else rec["duration_ms"]))
    if rec.get("span_ms") is not None and rec.get("span_ms") != rec.get("duration_ms"):
        lines.append("span_ms(含子会话)       : %s" % rec["span_ms"])
    return "\n".join(lines)


def out_json(rec, slug):
    d = {
        "session_id": rec["session_id"],
        "project_slug": slug,
        "jsonl_path": rec["jsonl_path"],
        "jsonl_bytes": rec["jsonl_bytes"],
        "total_lines": rec["total_lines"],
        "skipped_lines": rec["skipped_lines"],
        "assistant_turns": rec["assistant_turns"],
        "usage_turns": rec["usage_turns"],
        "tool_use_total": rec["tool_use_total"],
        "tool_use_by_name": rec["tool_use_by_name"],
        "credits": fmt_number(rec["credits"]),
        "billable": rec["billable"],
        "max_context_usage_ratio": fmt_number(rec["max_context_usage_ratio"]),
        "first_ts": rec["first_ts"],
        "last_ts": rec["last_ts"],
        "duration_ms": rec["duration_ms"],
    }
    for k in ("parent_tool_use_total", "parent_credits", "parent_billable",
              "parent_max_context_usage_ratio", "subagent_count", "subagent_tool_use_total",
              "subagent_credits", "subagent_billable", "subagent_max_context_usage_ratio",
              "subagent_duration_ms", "subagent_by_name", "span_ms"):
        if k in rec:
            d[k] = fmt_number(rec[k]) if isinstance(rec[k], float) else rec[k]
    return json.dumps(d, ensure_ascii=False, indent=2)


def out_tsv_row(rec, slug, row_args):
    """按账本表头（TSV_HEADER）输出一行。
    row_args: (task, arm, rep, note)，note 里允许含逗号（split maxsplit=3）。
    tokens 固定 na_platform_redacted：平台把 token 全置 0，禁止任何换算。
    credits / billable / maxCtxRatio / toolCalls 一律取 total_*（含子会话）。
    source 固定 platform_jsonl；pre_registered_at 留空由主控回填。
    """
    task, arm, rep, note = row_args
    fields = [
        task, arm, rep,
        str(rec["tool_use_total"]),
        "%.4f" % rec["credits"],
        str(rec["billable"]),
        "%.4f" % rec["max_context_usage_ratio"],
        str(rec.get("subagent_count", 0)),
        ("na" if rec.get("span_ms") is None else str(rec["span_ms"])),
        "na_platform_redacted",
        "platform_jsonl",
        "",  # pre_registered_at：主控预登记时已填，此处回读行留空
        note,
    ]
    return "\t".join(fields)


def selftest():
    """对 gate-7 预跑会话断言平台侧真实值。任一不符非零退出并打印实际值。"""
    resolved = resolve_session(SELFTEST_SESSION)
    if resolved is None:
        print("selftest FAIL: 找不到会话 %s 的 transcript" % SELFTEST_SESSION)
        return 1
    path, slug = resolved
    rec = analyze(path)
    actual = {
        "tool_use_total": rec["tool_use_total"],
        "credits": round(rec["credits"], 4),
        "billable": rec["billable"],
        "max_context_usage_ratio": round(rec["max_context_usage_ratio"], 2),
    }
    failures = []
    for key, want in SELFTEST_EXPECT.items():
        got = actual[key]
        if got != want:
            failures.append((key, want, got))
    print("selftest session: %s" % path)
    print("actual: %s" % json.dumps(actual, sort_keys=True))
    if failures:
        for key, want, got in failures:
            print("FAIL %s: expected %r, actual %r" % (key, want, got))
        print("提示：先怀疑解析路径（usage 在 message.usage 而非顶层 usage），"
              "不要修改期望值来让测试通过。")
        return 1
    print("selftest PASS: tool_use_total=14 credits=3.8678 billable=15 "
          "max_context_usage_ratio=0.32")

    # 第二档：含子会话的对照，钉住"子会话必须计入 total"这条修好的路
    resolved2 = resolve_session(SELFTEST_TREE_SESSION)
    if resolved2 is None:
        print("selftest FAIL: 找不到对照会话 %s" % SELFTEST_TREE_SESSION)
        return 1
    rec2 = analyze_tree(resolved2[0])
    actual2 = {
        "parent_tool_use_total": rec2["parent_tool_use_total"],
        "parent_credits": round(rec2["parent_credits"], 4),
        "subagent_count": rec2["subagent_count"],
        "subagent_tool_use_total": rec2["subagent_tool_use_total"],
        "subagent_credits": round(rec2["subagent_credits"], 3),
        "total_credits": round(rec2["credits"], 4),
        "total_tool_use_total": rec2["tool_use_total"],
    }
    print("tree actual: %s" % json.dumps(actual2, sort_keys=True))
    bad = 0
    for key, want in SELFTEST_TREE_EXPECT.items():
        got = actual2[key]
        if got != want:
            print("FAIL(tree) %s: expected %r, actual %r" % (key, want, got))
            bad += 1
    if bad:
        print("提示：子会话 transcript 在 <sessionId>/subagents/agent-*.jsonl；"
              "父 transcript 的 usage 不含这部分，只读父文件会把成本压到 1/6。")
        return 1
    print("selftest PASS(tree): total_credits=%.4f = parent %.4f + sub %.4f，tool_use %d = %d + %d"
          % (rec2["credits"], rec2["parent_credits"], rec2["subagent_credits"],
             rec2["tool_use_total"], rec2["parent_tool_use_total"], rec2["subagent_tool_use_total"]))
    return 0


def main(argv=None):
    ap = argparse.ArgumentParser(description="答题会话平台侧成本账本读取工具")
    ap.add_argument("--session", help="sessionId 或完整 jsonl 路径")
    ap.add_argument("--format", choices=["json", "tsv", "text"], default="text")
    ap.add_argument("--tsv-row", metavar="task,arm,rep,note",
                    help="按账本表头（--header）输出一行；note 内允许含逗号")
    ap.add_argument("--header", action="store_true", help="打印账本表头后退出")
    ap.add_argument("--parent-only", action="store_true",
                    help="只算父会话 transcript（旧口径；成本轴禁用）")
    ap.add_argument("--selftest", action="store_true",
                    help="断言 gate-7 预跑会话的平台侧真实值")
    args = ap.parse_args(argv)

    if args.header:
        print("\t".join(TSV_HEADER))
        return 0

    if args.selftest:
        return selftest()

    if not args.session:
        ap.error("--session 必填（除非 --selftest）")
    resolved = resolve_session(args.session)
    if resolved is None:
        sys.stderr.write("错误: 找不到会话 transcript: %s\n"
                         "查找路径: ~/.qoder-cn/projects/*/%s.jsonl 或该文件是否存在\n"
                         % (args.session, args.session))
        return 2
    path, slug = resolved
    rec = analyze(path) if args.parent_only else analyze_tree(path)
    if rec["session_id"] is None:
        rec["session_id"] = os.path.splitext(os.path.basename(path))[0]

    if args.tsv_row is not None:
        parts = args.tsv_row.split(",", 3)
        if len(parts) != 4:
            sys.stderr.write("错误: --tsv-row 需要 4 段 task,arm,rep,note\n")
            return 2
        print(out_tsv_row(rec, slug, tuple(p.strip() for p in parts)))
    elif args.format == "json":
        print(out_json(rec, slug))
    elif args.format == "tsv":
        # 通用键值 tsv（首行表头），便于临时导出
        keys = ["session_id", "project_slug", "tool_use_total", "assistant_turns",
                "usage_turns", "credits", "billable", "max_context_usage_ratio",
                "first_ts", "last_ts", "duration_ms", "jsonl_bytes", "skipped_lines"]
        print("\t".join(keys))
        row = []
        for k in keys:
            v = rec.get(k)
            if isinstance(v, float):
                v = fmt_number(v)
            row.append("na" if v is None else str(v))
        print("\t".join(row))
    else:
        print(out_text(rec, slug))
    if rec["skipped_lines"]:
        sys.stderr.write("警告: 跳过坏行 %d 条\n" % rec["skipped_lines"])
    return 0


if __name__ == "__main__":
    sys.exit(main())
