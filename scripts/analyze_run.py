#!/usr/bin/env python3
# 解析 run.log 最新 RUN 块的工具事实（只读，不改文件）。
# 判据来自 xyl-WWW/.oc-watch/analyze.py，收窄到心跳需要的三信号：tools 数、写入数、输出截断。
# 用法: analyze_run.py [run.log] [alive(0|1)]
import json, sys, re

LOG = sys.argv[1] if len(sys.argv) > 1 else "~/Go/phpls-go/.watch/run.log"
ALIVE = len(sys.argv) > 2 and sys.argv[2] == "1"

runs = []
cur = None
try:
    fh = open(LOG, encoding="utf-8", errors="replace")
except FileNotFoundError:
    print("LAST_TOOLS=-1 LAST_WRITE=-1 LAST_TRUNC=-1 RUNS=0")
    sys.exit(0)

with fh:
    for ln in fh:
        if ln.startswith("===== RUN"):
            m = re.match(r"===== RUN #(\d+) (\S+) ticket=(\S+)", ln.strip())
            cur = {"n": int(m.group(1)) if m else -1, "tools": 0, "write": 0, "trunc": 0}
            runs.append(cur)
            continue
        if cur is None or not ln.startswith("{"):
            continue
        try:
            o = json.loads(ln)
        except Exception:
            continue
        t = o.get("type")
        p = o.get("part") or {}
        # 兼容下划线/连字符两种事件名风格（step_start/step-start 实测混杂出现）
        if t in ("tool_use", "tool-use") or p.get("tool"):
            if t in ("tool_use", "tool-use") or str(p.get("type", "")).startswith("tool"):
                cur["tools"] += 1
                if p.get("tool") in ("write", "edit", "patch", "multiedit"):
                    cur["write"] += 1
        elif t in ("step_finish", "step-finish"):
            if p.get("reason") == "length":
                cur["trunc"] += 1

if not runs:
    print("LAST_TOOLS=-1 LAST_WRITE=-1 LAST_TRUNC=-1 RUNS=0")
    sys.exit(0)

last = runs[-1]
n_runs = len(runs)
total_write = sum(r["write"] for r in runs)
print(f"RUNS={n_runs} LAST_TOOLS={last['tools']} LAST_WRITE={last['write']} "
      f"LAST_TRUNC={1 if last['trunc'] else 0} TOTAL_WRITE={total_write}"
      + (" LIVE=1" if ALIVE else " LIVE=0"))
if last["write"] == 0 and not ALIVE and last["tools"] > 0:
    print("DIAG: 最近一轮只探索未写入（over-exploration）——收紧票面/直接主控接手，勿原样重发")
elif last["trunc"]:
    print("DIAG: 最近一轮输出被截断(reason=length)——把顺序纪律重发在票首或缩小单票产物")
