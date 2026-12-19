#!/usr/bin/env python3
"""AB-PROTOCOL 第 17 条：答题会话的桥暴露扫描。

只解析 transcript 的 tool_use 动作，不解析 attachment/system-reminder（后者是平台注入，
知情≠泄漏；动作命中才作废该臂）。用法：

  python3 testdata/agent/bridge_exposure_scan.py <parent-slug-dir> <sessionId>[:label] ...

关键字可用 --keywords 覆盖（逗号分隔）；--expect <片段>＝预登记的桥二进制路径片段（第 17 条⑤），
治疗组有命中但无一条含该片段时报 PATH_MISMATCH，首触回合占比 >0.6 时报 LATE。
"""
import glob
import json
import os
import sys

DEFAULT_KW = ["phpls-probe", "$/phpls", "freeze2", "phpls-server"]
LATE_RATIO = 0.6


def scan(session_dir, sid, kw):
    """逐文件数 assistant 回合，给每个 tool_use 命中带上（回合序号, 该文件总回合数）。"""
    hits = []
    att_bytes = 0
    turns = {}
    for f in [os.path.join(session_dir, sid + ".jsonl")] + sorted(
            glob.glob(os.path.join(session_dir, sid, "subagents", "*.jsonl"))):
        if not os.path.exists(f):
            continue
        n = 0
        with open(f, errors="replace") as fh:
            for lineno, line in enumerate(fh, 1):
                try:
                    rec = json.loads(line)
                except ValueError:
                    continue
                if (rec.get("role") or rec.get("type")) == "attachment":
                    att_bytes += len(line)
                if rec.get("type") == "assistant" and not rec.get("isSidechain"):
                    n += 1
                cont = (rec.get("message") or {}).get("content")
                if not isinstance(cont, list):
                    continue
                for blk in cont:
                    if not (isinstance(blk, dict) and blk.get("type") == "tool_use"):
                        continue
                    inp = json.dumps(blk.get("input", {}), ensure_ascii=False)
                    found = [k for k in kw if k in inp]
                    if found:
                        hits.append((os.path.basename(f), lineno, blk.get("name"),
                                     found, inp, n, rec.get("isSidechain") or False))
        turns[os.path.basename(f)] = n
    return hits, att_bytes, turns


def main():
    argv = sys.argv[1:]
    kw = DEFAULT_KW
    if "--keywords" in argv:
        i = argv.index("--keywords")
        kw = argv[i + 1].split(",")
        del argv[i:i + 2]
    expect = None
    if "--expect" in argv:
        i = argv.index("--expect")
        expect = argv[i + 1]
        del argv[i:i + 2]
    if not argv:
        print(__doc__)
        return 2
    session_dir, *sids = argv
    bad = 0
    for spec in sids:
        sid, _, label = spec.partition(":")
        label = label or sid[:8]
        hits, att_bytes, turns = scan(session_dir, sid, kw)
        parent_turns = turns.get(sid + ".jsonl", 0)
        lab = label.lower()
        flags = []
        if lab.startswith("bare") or lab.startswith("ctrl"):
            verdict = "OK(对照未碰桥)" if not hits else "LEAK(对照组碰到桥=该臂作废)"
            bad += len(hits)
        elif lab.startswith("bridge") or lab.startswith("treat"):
            verdict = "OK(治疗组用了桥)" if hits else "SUSPECT(零调用=测的是裸行为)"
            calls = [h for h in hits if not h[6] and h[2] not in ("Write", "Edit", "NotebookEdit")]
            if hits and expect and not any(expect in h[4] for h in hits):
                flags.append(f"PATH_MISMATCH(无一条命中含 '{expect}')")
            if calls and parent_turns and calls[0][5] / parent_turns > LATE_RATIO:
                flags.append(f"LATE(首触第 {calls[0][5]}/{parent_turns} 回合)")
        else:
            verdict = "未标臂，仅报命中"
        print(f"{label}: tool_use_bridge_hits={len(hits)} assistant_turns={parent_turns} "
              f"[{verdict}]{' ' + ' '.join(flags) if flags else ''} memory_attachment_bytes={att_bytes}")
        for h in hits[:8]:
            tag = "sidechain" if h[6] else f"turn{h[5]}"
            print(f"    {h[0]}:{h[1]} {h[2]}@{tag} kw={h[3]} :: {h[4][:140]}")
    print(f"CONTROL_SIDE_HITS={bad}  （>0 即对照组越界，须作废该臂；治疗组命中数不计入此账，它是合规证据）")
    return 0



if __name__ == "__main__":
    sys.exit(main())
