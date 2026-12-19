#!/usr/bin/env bash
# 30-min 心跳：监控 Go phpls 各 opencode 票进度，异常发 ALERT。
# 每票独立 .watch/<tag>.pid / .watch/<tag>.log；主控链跑完后自动收尾。
# 铁律：不信自述，只看 go build/test 与 opencode 实际写入。
REPO="$HOME/Go/phpls-go"
W="$REPO/.watch"
export PATH="$HOME/.local/go/bin:$PATH:$HOME/.opencode/bin"
export CGO_ENABLED=1
first=1
while true; do
  if [ "$first" != "1" ]; then sleep 900; fi   # 15min 一轮，兼顾响应与 Monitor 30min 窗
  first=0
  ts=$(date '+%F %T')
  level="OK"; msg=""; inflight=""

  if [ -f "$W/DISABLED" ]; then
    echo "DISABLED $ts :: $(cat "$W/DISABLED")"; continue
  fi

  # 枚举在飞票：pid 存在则 alive，若日志有 tools 但 0 writes 且卡了很久 → stall
  alive_tags=""; dead_tags=""
  for pf in "$W"/*.pid; do
    [ -e "$pf" ] || continue
    tag="$(basename "$pf" .pid)"
    p="$(cat "$pf" 2>/dev/null || echo)"
    lg="$W/$tag.log"
    if [ -n "$p" ] && kill -0 "$p" 2>/dev/null; then
      alive_tags="$alive_tags $tag"
      # 日志年龄（>10min 且无写→stall；<10min 视作在跑）
      now=$(date +%s); mt=$(stat -c %Y "$lg" 2>/dev/null || echo "$now")
      age=$(( now - mt ))
      w=$(grep -cE '"tool":"(write|edit|patch|multiedit)"' "$lg" 2>/dev/null || echo 0)
      if [ "$age" -gt 600 ] && [ "$w" = "0" ]; then
        level="ALERT"; msg="${msg}STALL:${tag}(age=${age}s,no-write) "
      fi
    else
      dead_tags="$dead_tags $tag"
    fi
  done

  # 客观 oracle：全仓 build + 每个有 _test.go 的 internal 包 test。
  # 有票在跑时红=在途；全空闲仍红=需介入。
  busy=0; [ -n "$alive_tags" ] && busy=1
  if ! (cd "$REPO" && go build ./... >/dev/null 2>&1); then
    if [ "$busy" = 1 ]; then inflight="${inflight}BUILD_BROKEN(在途) "; else level="ALERT"; msg="${msg}BUILD_BROKEN "; fi
  fi
  for pkg in $(find "$REPO/internal" -name '*_test.go' -printf '%h\n' 2>/dev/null | sort -u); do
    rel="./${pkg#$REPO/}"
    if ! (cd "$REPO" && go test "$rel/..." >/dev/null 2>&1); then
      if [ "$busy" = 1 ]; then inflight="${inflight}TEST_FAIL:${rel}(在途) "
      else level="ALERT"; msg="${msg}TEST_FAIL:${rel} "; fi
    fi
  done

  # 完成票：日志末尾 step_finish=success + oracle 绿→标记 DONE（不重跑）
  done_summary=""
  for tag in $dead_tags; do
    # 从 tag 里提取 pkg（约定：T-<slice>-<slug>，票内 `pkg:` 行可选，缺省则不判）
    lg="$W/$tag.log"; [ -f "$lg" ] || continue
    fin=$(grep -cE '"reason":"stop"|"reason":"end_turn"' "$lg" 2>/dev/null || echo 0)
    trunc=$(grep -c '"reason":"length"' "$lg" 2>/dev/null || echo 0)
    [ "$trunc" -gt 0 ] && { level="ALERT"; msg="${msg}TRUNCATED:${tag} "; }
    done_summary="$done_summary $tag(end=$fin,trunc=$trunc)"
  done

  echo "$level $ts alive=[${alive_tags# }] dead=[${dead_tags# }] ${inflight:+${inflight}> }${done_summary:+done:${done_summary}} ${msg}"
done
