#!/usr/bin/env bash
# spec-impact-exit.md §7.1 正控：复算既有金标 gold-alpha.json（87 行 / 85 簇），不新建金标。
# 冻结件按 AB-PROTOCOL 第 17 条⑦：目录里只留这一个版本（freeze3），并落 md5 供扫描器核验。
set -euo pipefail

export PATH=$HOME/.local/go/bin:$PATH
export TMPDIR=~/tmp/gotmp GOTMPDIR=~/tmp/gotmp

REPO=~/Go/phpls-go
CORPUS=/example/corpora/legacy-cms   # 严格只读
WORK=~/tmp/r8impact
GOLD=$REPO/testdata/agent/results/2026-12-18-round7-axis/gold-alpha.json
OUT=$WORK/out
# 冻结件纪律（AB-PROTOCOL 第 17 条⑦）：**本脚本默认不许覆盖已存在的冻结目录**。
# 事故留档：23:19 一个并行测量批次正用到 freeze3 时，本脚本被另一个会话原地重建过它
# （md5 26bf0→c2902da），当场让那批取证失去可比性。正解是"每批次一个新版本号目录 + 只读"，
# 而不是复用一个能被悄悄换掉的固定名字。
FREEZE="${FREEZE:-$WORK/freeze-$(git -C "$REPO" rev-parse --short HEAD)}"
if [ -e "$FREEZE/md5.txt" ] && [ "${FORCE_FREEZE:-0}" != "1" ]; then
  echo "冻结目录已存在，拒绝覆盖：$FREEZE（确要重建请 FORCE_FREEZE=1）" >&2
  exit 4
fi
mkdir -p "$FREEZE" "$OUT"

cd "$REPO"
go build -o "$FREEZE/phpls-probe" ./cmd/phpls-probe
go build -o "$FREEZE/phpls-server" ./cmd/phpls-server
{ md5sum "$FREEZE"/phpls-probe "$FREEZE"/phpls-server; echo "src_commit=$(git rev-parse HEAD)"; echo "built_at=$(date '+%F %T %Z')"; } | tee "$FREEZE/md5.txt"
chmod 555 "$FREEZE"/phpls-probe "$FREEZE"/phpls-server "$FREEZE"

P="$FREEZE/phpls-probe"
S="$FREEZE/phpls-server"

# 1) impact 出口出数（入参只走 query 字段裸 JSON，§8.1 的坑）
cat > "$OUT/req-impact.json" <<'JSON'
[{"id":"impact-order-status","method":"$/phpls/impact","query":"{\"table\":\"order\",\"column\":\"status\",\"limit\":2000,\"withHost\":true}"}]
JSON
"$P" query --root "$CORPUS" --server "$S" --cache "${CACHE:-$WORK/cache-$(basename "$FREEZE")}" --file "$OUT/req-impact.json" \
  > "$OUT/impact-raw.json"
echo "raw_bytes=$(wc -c < "$OUT/impact-raw.json")"

# 2) sites[] -> 打分器答案格式（file/line/op）
python3 - "$OUT/impact-raw.json" "$OUT/answer-impact.json" <<'PY'
import json,sys
raw=json.load(open(sys.argv[1]))

def dig(o):
    if isinstance(o, dict):
        if 'sites' in o:
            return o
        for v in o.values():
            r = dig(v)
            if r:
                return r
    elif isinstance(o, list):
        for v in o:
            r = dig(v)
            if r:
                return r
    return None

res = dig(raw) or {}
sites = res.get('sites', [])
out = [{"file": s['file'], "line": s['line'], "op": s.get('kind', 'read')} for s in sites]
json.dump(out, open(sys.argv[2], 'w'), ensure_ascii=False, indent=0)
print('sites=%d hostResolved=%d total=%s truncated=%s openTotal=%s counts=%s warn=%s budgetSkipped=%s' % (
    len(out), len(res.get('hostResolved', [])), res.get('total'), res.get('truncated'),
    res.get('openTotal'), res.get('counts'), res.get('warn'), res.get('budgetSkipped')))
PY

# 3) 打分（tol=2 / kinds read,write / scope closed —— 与第七轮六臂完全同一把尺）
"$P" score -gold "$GOLD" -actual "$OUT/answer-impact.json" -tol 2 -kinds read,write -scope closed
