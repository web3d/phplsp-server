#!/usr/bin/env bash
# 按票派发 opencode（非交互、脱离主控会话、可无人值守续跑）。
# 剥离自 xyl-WWW/.oc-watch/start.sh 的监控内核，适配 Go 版"一票=一个新 session"的颗粒度约定。
#
# 用法: dispatch.sh <ticket.md> [--model m]
#   例: dispatch.sh tickets/T-S1-positions.md
# 状态落盘在 .watch/，不靠记忆：run.log(带 RUN# 标记)、opencode.pid、resume_count。
set -uo pipefail

REPO="$(cd "$(dirname "$0")/.." && pwd)"
W="$REPO/.watch"
Q="$REPO/tickets"
MODEL="${MODEL:-i5pc/qwen4-35b-a3b-compact}"
export PATH="$HOME/.local/go/bin:$PATH:$HOME/.opencode/bin"
export CGO_ENABLED=1

TICKET="${1:-}"
[ -n "$TICKET" ] || { echo "ABORT: 用法 dispatch.sh <ticket.md>"; exit 3; }
# 归一为绝对路径（历史坑：相对路径在 cd 后失配 → 空提示启动）
case "$TICKET" in /*) ;; *) TICKET="$REPO/$TICKET";; esac
[ -s "$TICKET" ] || { echo "ABORT: 票面不存在或为空: $TICKET"; exit 3; }
# 票面正文非空白
[ -n "$(tr -d '[:space:]' < "$TICKET")" ] || { echo "ABORT: 票面为空白: $TICKET"; exit 3; }

# 停用闸门：存在 .watch/DISABLED 时拒绝启动（人工删该文件即恢复）
if [ -f "$W/DISABLED" ]; then
  echo "WATCH_DISABLED: $(cat "$W/DISABLED")"; exit 1
fi

mkdir -p "$W"
TAG="$(basename "$TICKET" .md)"
LOG="$W/$TAG.log"  # 每票独立日志，便于并行时独立判活/取证
PIDF="$W/$TAG.pid"     # 每票独立 pid，允许多票并行
CNTF="$W/resume_count"

# 推理档位（实证：只有 models.<id>.options.chat_template_kwargs.reasoning_effort 能透传到 Strata；
# 顶层 reasoning_effort 被 opencode 吞、--variant 不落 body）。机械票调 low/off 让它尽快动手，
# 否则高推理档每步 ~2min 且吃光 32k 输出预算（本轮 positions 卡死即此因）。
CFG="$HOME/.config/opencode/opencode.json"
want_eff="$(cat "$W/EFFORT" 2>/dev/null || echo high)"
applied="$(cat "$W/EFFORT_APPLIED" 2>/dev/null || echo high)"
if [ "$want_eff" != "$applied" ]; then
  [ -s "$CFG" ] || { echo "ABORT: 找不到 opencode 配置 $CFG"; exit 4; }
  if ! eff_out=$(python3 - "$CFG" "$want_eff" "$W" <<'PY' 2>&1
import json, sys
path, eff, w = sys.argv[1], sys.argv[2], sys.argv[3]
assert eff in ("high", "low", "off"), "EFFORT 只能是 high|low|off，实际: " + eff
d = json.load(open(path))
m = d["provider"]["i5pc"]["models"]["qwen4-35b-a3b-compact"]
opts = m.get("options") or {}
if eff == "high":
    opts.pop("chat_template_kwargs", None)
else:
    opts["chat_template_kwargs"] = {"reasoning_effort": eff}
m["options"] = opts
json.dump(d, open(path, "w"), indent=2, ensure_ascii=False)
back = json.load(open(path))["provider"]["i5pc"]["models"]["qwen4-35b-a3b-compact"].get("options", {})
got = (back.get("chat_template_kwargs") or {}).get("reasoning_effort", "high")
assert got == eff, "读回不一致: 期望 %s 实际 %s" % (eff, got)
print("EFFORT=%s 读回=%s" % (eff, got))
PY
  ); then
    echo "ABORT: 改写 effort 档位失败: $eff_out"; exit 4
  fi
  echo "$want_eff" > "$W/EFFORT_APPLIED"
  echo "EFFORT_SWITCH $eff_out"
fi

# 已在跑就不重复启动（按 pid 文件判活）
if [ -f "$PIDF" ]; then
  oldpid="$(cat "$PIDF" 2>/dev/null)"
  if [ -n "${oldpid:-}" ] && kill -0 "$oldpid" 2>/dev/null; then
    echo "ALREADY_RUNNING pid=$oldpid — 先等它结束或 kill 再派"; exit 0
  fi
fi

n=$(( $(cat "$CNTF" 2>/dev/null || echo 0) + 1 ))
echo "$n" > "$CNTF"
printf '\n===== RUN #%s %s ticket=%s =====\n' "$n" "$(date -Iseconds)" "$TAG" >> "$LOG"

cd "$REPO" || exit 1
# 一票=一个新 session（不 --continue/-s），防上下文累积撑爆 128k；见 docs/execution-granularity.md
nohup opencode run --auto -m "$MODEL" --format json --dir "$REPO" --title "$TAG" \
  "$(cat "$TICKET")" >> "$LOG" 2>&1 < /dev/null &
pid=$!
disown
echo "$pid" > "$PIDF"
echo "LAUNCHED pid=$pid run=#$n ticket=$TAG model=$MODEL log=$LOG"
