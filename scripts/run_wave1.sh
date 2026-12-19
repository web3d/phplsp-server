#!/usr/bin/env bash
# Wave-1 一次性派发：5 张纯函数票并行跑，结束后主控自跑 oracle 汇报。
# 铁律 R1：不信 opencode 自述，最后一步必过我的 go test。
set -uo pipefail
REPO="$HOME/Go/phpls-go"
W="$REPO/.watch"
export PATH="$HOME/.local/go/bin:$PATH:$HOME/.opencode/bin"
export CGO_ENABLED=1
cd "$REPO" || exit 1

# 关键：把每票的目标 pkg 显式列在此，oracle 用它验
declare -A PKGS=(
  [T-S0-rpcframe]=internal/jsonrpc
  [T-S1-doc-extract]=internal/doc
  [T-S0-lsptypes]=internal/lsp
  [T-S0-config]=internal/config
  [T-S0-log]=internal/logx
)

echo "low" > "$W/EFFORT"
[ "$(cat "$W/EFFORT_APPLIED" 2>/dev/null || echo)" = "low" ] || rm -f "$W/EFFORT_APPLIED"

# 清理上轮 pid 文件（防 stale）
rm -f "$W"/*.pid

# 派发（并行：每票独立 log/pid）
for tag in T-S0-rpcframe T-S1-doc-extract T-S0-lsptypes T-S0-config T-S0-log; do
  echo "--- dispatch $tag ---"
  bash scripts/dispatch.sh "tickets/$tag.md"
done

echo
echo "=== 等 5 票结束（硬超时 12min） ==="
deadline=$(( $(date +%s) + 720 ))
while true; do
  alive=""
  for tag in "${!PKGS[@]}"; do
    pf="$W/$tag.pid"
    [ -f "$pf" ] || continue
    p=$(cat "$pf" 2>/dev/null)
    if [ -n "$p" ] && kill -0 "$p" 2>/dev/null; then alive="$alive $tag"; fi
  done
  [ -z "$alive" ] && break
  now=$(date +%s)
  if [ "$now" -ge "$deadline" ]; then
    echo "TIMEOUT remaining:$alive — kill -9"
    for tag in $alive; do
      p=$(cat "$W/$tag.pid" 2>/dev/null)
      [ -n "$p" ] && kill -9 "$p" 2>/dev/null
    done
    break
  fi
  sleep 20
  echo "  waiting t=$(( deadline - now ))s remain:${alive# }"
done

echo
echo "=== 主控自跑 oracle（R1，不信交卷） ==="
pass=0; fail=0
for tag in T-S0-rpcframe T-S1-doc-extract T-S0-lsptypes T-S0-config T-S0-log; do
  pkg="${PKGS[$tag]}"
  # 每票日志末尾 step_finish reason
  fin=$(grep -oE '"reason":"[a-z_-]+"' "$W/$tag.log" 2>/dev/null | tail -1 || echo "no-finish")
  writes=$(grep -cE '"tool":"(write|edit|patch|multiedit)"' "$W/$tag.log" 2>/dev/null || echo 0)
  tools=$(grep -c '"type":"tool_use"' "$W/$tag.log" 2>/dev/null || echo 0)
  if go test "./$pkg/..." >/dev/null 2>&1; then
    printf "PASS   %-24s pkg=%s tools=%s writes=%s end=%s\n" "$tag" "$pkg" "$tools" "$writes" "$fin"
    pass=$((pass+1))
  else
    printf "FAIL   %-24s pkg=%s tools=%s writes=%s end=%s\n" "$tag" "$pkg" "$tools" "$writes" "$fin"
    go test "./$pkg/..." 2>&1 | tail -8 | sed 's|^|         |'
    fail=$((fail+1))
  fi
done
echo
echo "=== SUMMARY pass=$pass fail=$fail ==="
go build ./... >/dev/null 2>&1 && echo "BUILD OK" || echo "BUILD BROKEN"
[ -f internal/jsonrpc/frame.go ] && echo "  jsonrpc/frame.go $(wc -l < internal/jsonrpc/frame.go)L" || echo "  jsonrpc/frame.go MISSING"
[ -f internal/doc/labels.go ]     && echo "  doc/labels.go     $(wc -l < internal/doc/labels.go)L"     || echo "  doc/labels.go MISSING"
[ -f internal/lsp/types.go ]      && echo "  lsp/types.go      $(wc -l < internal/lsp/types.go)L"      || echo "  lsp/types.go MISSING"
[ -f internal/config/config.go ]  && echo "  config/config.go  $(wc -l < internal/config/config.go)L"  || echo "  config/config.go MISSING"
[ -f internal/logx/logx.go ]      && echo "  logx/logx.go      $(wc -l < internal/logx/logx.go)L"      || echo "  logx/logx.go MISSING"
