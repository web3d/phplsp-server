#!/usr/bin/env bash
# 第八轮（轴 I · α′ 成本轴 v2）发射前预检。
#
# 依据：docs/spec-round8-axis.md §2.4 前置闸 + testdata/agent/AB-PROTOCOL.md
#       第 16 条（enum 闸门 E1–E9）、第 17 条①③⑤⑥⑦⑦′、第 18 条①②④、第 19 条③⑦。
# 纪律：本脚本**只读仓库与语料**；全部写操作落在 ~/tmp/r8launch/ 内。
#       绝不重建 ~/tmp/r8impact/freeze3*（第 17 条⑦′），也不动 golden*/prompts*/Go 代码。
# 输出：每闸一行 PASS/WARN/FAIL/SKIP + 实数；结尾汇总，任一 FAIL 则退出码非 0。
#
# 用法：
#   bash testdata/agent/round8-preflight.sh            # 全跑（含 make regress，分钟级）
#   QUICK=1 bash testdata/agent/round8-preflight.sh    # 跳过 make regress（复用上次日志）
set -uo pipefail
export LC_ALL=C
export PATH=$HOME/.local/go/bin:$PATH
export TMPDIR=~/tmp/gotmp GOTMPDIR=~/tmp/gotmp

REPO=~/Go/phpls-go
CORPUS=/example/corpora/legacy-cms          # 严格只读
WORK=~/tmp/r8launch                  # 唯一可写处
GOLD_V1=$REPO/testdata/agent/results/2026-12-18-round7-axis/gold-alpha.json
GOLD_V2=$REPO/testdata/agent/golden-v2/gold-alpha.v2.json
GOLD_V3=$REPO/testdata/agent/golden-v3/gold-alpha.v3.json
SPEC_V3=$REPO/testdata/agent/results/2026-12-19-round8/alphaspec.v3.json
SPEC=$REPO/testdata/agent/results/2026-12-18-round7-axis/alphaspec.json
BADIN=$REPO/testdata/agent/round8-badinputs.json
USAGE=$REPO/testdata/agent/results/2026-12-19-round8/usage.tsv
PROMPTS=$WORK/prompts                        # 主控把题面放这里即自动纳入 G12
mkdir -p "$WORK/out" "$WORK/logs"

MAIN_PIN=275   # 预登记钉值：HEAD 9bee4dd 的 internal/lsp/scan_regress_test.go 主流（!noOpen）例数
SCAN_PIN=14    # 同文件 SCAN 流域（noOpen）例数
pass=0; warn=0; fail=0; skip=0
gate() { # gate <ID> <PASS|WARN|FAIL|SKIP|INFO> <一行实数>
  printf '%-4s %-5s %s\n' "$1" "$2" "$3"
  case "$2" in
    PASS) pass=$((pass+1));;
    WARN) warn=$((warn+1));;
    FAIL) fail=$((fail+1));;
    INFO) : ;;
    *) skip=$((skip+1));;
  esac
}

SRC=$(git -C "$REPO" rev-parse HEAD)
SHORT=$(git -C "$REPO" rev-parse --short HEAD)
TRACKED=$(git -C "$REPO" status --porcelain -uno | wc -l)
UNTRACK=$(git -C "$REPO" status --porcelain | wc -l)
FREEZE="$WORK/fz-$SHORT"
P="$FREEZE/phpls-probe"; S="$FREEZE/phpls-server"

echo "== 第八轮预检 · $(date '+%F %T %Z') · repo HEAD=$SHORT"

# ---- G0 冻结来源可归因（第 9 条）----------------------------------------------
if [ "$TRACKED" -eq 0 ]; then
  gate G0 PASS "已跟踪文件零改动（tracked=0，untracked=$UNTRACK 全是本轮文档不进构建）⇒ 从工作树构建 ≡ HEAD $SHORT 干净检出"
else
  gate G0 WARN "tracked 改动 $TRACKED 处 ⇒ 按第 9 条须 git worktree add --detach … HEAD 后构建；本脚本不代劳（会写 .git）"
fi

# ---- G1 make regress 整体复现 -------------------------------------------------
if [ "${QUICK:-0}" = "1" ] && [ -s "$WORK/logs/regress.log" ]; then
  gate G1 SKIP "QUICK=1：跳过 make regress，沿用 $WORK/logs/regress.log"
else
  ( cd "$REPO" && make regress ) >"$WORK/logs/regress.log" 2>&1
  REXIT=$?
  if [ "$REXIT" -eq 0 ]; then
    gate G1 PASS "make regress EXIT=0"
  else
    BADTESTS=$(grep -hE '^--- FAIL' "$WORK/logs/regress.log" | sed 's/^--- FAIL: / /;s/ .*//' | tr '\n' ' ')
    STAGE=$(grep -oE 'make: \*\*\* \[Makefile:[0-9]+: [a-z]+\]' "$WORK/logs/regress.log" | tail -1)
    gate G1 FAIL "make regress EXIT=$REXIT（卡在 $STAGE）红灯测试:${BADTESTS:- 见 $WORK/logs/regress.log}"
  fi
fi

# ---- G2 两条流 grep 行（第 6 条：数字必须复现）--------------------------------
( cd "$REPO" && go test -count=1 -v ./internal/lsp 2>&1 ) >"$WORK/logs/lsp-v.log" || true
RLINE=$(grep -E 'REGRESSION: pass=' "$WORK/logs/lsp-v.log" | grep -v SCAN | tail -1 | sed 's/.*REGRESSION: //')
WLINE=$(grep -E 'wire_regress_test.go:[0-9]+: WIRE: pass=' "$WORK/logs/lsp-v.log" | tail -1 | sed 's/.*WIRE: //')
RF=$(sed -n 's/^pass=[0-9]* fail=\([0-9]*\).*/\1/p' <<<"$RLINE")
WF=$(sed -n 's/^pass=[0-9]* fail=\([0-9]*\).*/\1/p' <<<"$WLINE")
if [ "${RF:-x}" = "0" ] && [ "${WF:-x}" = "0" ]; then
  gate G2 PASS "$RLINE · ${WLINE%%skipNoWire*}（xfail=1 是既有登记件）"
else
  gate G2 FAIL "REGRESSION=${RLINE:-无} WIRE=${WLINE:-无} —— 基线不复现 ⇒ 第 6 条 #6 数字只作参考"
fi

# ---- G3 钉值对账：HEAD 哨兵 vs 工作树实数（第 6 条 #6 + 第 9 条）---------------
PIN_MAIN=$(git -C "$REPO" show HEAD:internal/lsp/scan_regress_test.go | sed -n 's/.*if mainN != \([0-9]*\).*/\1/p' | head -1)
PIN_SCAN=$(git -C "$REPO" show HEAD:internal/lsp/scan_regress_test.go | sed -n 's/.*if scanN != \([0-9]*\).*/\1/p' | head -1)
PLINE=$(grep -o 'cases partition: main=[0-9]* scan=[0-9]* total=[0-9]*' "$WORK/logs/lsp-v.log" | tail -1)
[ -z "$PLINE" ] && PLINE=$( cd "$REPO" && go test -count=1 -v -run TestCasesFilePartition ./internal/lsp 2>&1 \
                   | grep -o 'cases partition: main=[0-9]* scan=[0-9]* total=[0-9]*' | tail -1 )
M=$(sed -n 's/.*main=\([0-9]*\).*/\1/p' <<<"$PLINE"); SC=$(sed -n 's/.*scan=\([0-9]*\).*/\1/p' <<<"$PLINE")
if [ "${M:-x}" = "$PIN_MAIN" ] && [ "${SC:-x}" = "$PIN_SCAN" ] && [ "$M" = "$MAIN_PIN" ] && [ "$SC" = "$SCAN_PIN" ]; then
  gate G3 PASS "$PLINE ＝ HEAD 哨兵（main=$PIN_MAIN scan=$PIN_SCAN）＝ 预登记钉值（$MAIN_PIN/$SCAN_PIN）"
elif [ "${M:-x}" = "$PIN_MAIN" ] && [ "${SC:-x}" = "$PIN_SCAN" ]; then
  gate G3 WARN "$PLINE ＝ HEAD 哨兵，但 ≠ 预登记钉值 $MAIN_PIN/$SCAN_PIN ⇒ 基线随切片上移（第 6 条 #6），须回写 round8-launch.md §6 与本脚本 MAIN_PIN/SCAN_PIN 后重跑"
else
  gate G3 FAIL "$PLINE ≠ HEAD 哨兵 $PIN_MAIN/$PIN_SCAN（工作树有未提交的 cases.json/哨兵改动）⇒ 治疗量不可归因，按 §8 B2 等切片提交后重冻结"
fi

# ---- G4/G5/G6 sheetcheck --mode enum 双尺（第 16 条 + 第 19 条⑦）-------------
run_enum() { local sp="${3:-$SPEC}"
  python3 "$REPO/testdata/agent/sheetcheck.py" --mode enum --spec "$sp" --gold "$1" \
             >"$WORK/logs/enum-$2.txt" 2>&1 || true; }
grab() { sed -n "s/^$2.*: \([0-9]*\).*/\1/p" "$1" | head -1; }

run_enum "$GOLD_V1" v1; LV1="$WORK/logs/enum-v1.txt"
run_enum "$GOLD_V3" v3 "$SPEC_V3"; LV3="$WORK/logs/enum-v3.txt"
gate G4 WARN "v1 冻结尺 E8=$(grab "$LV1" 'E8 excluded-reason contradicted') E9=$(grab "$LV1" 'E9 corpus-verifiable') TOTAL=$(grab "$LV1" 'TOTAL VIOLATIONS') —— 历史尺只并列报数（第 19 条③），不据此判放行"

run_enum "$GOLD_V2" v2; LV2="$WORK/logs/enum-v2.txt"
E8V2=$(grab "$LV2" 'E8 excluded-reason contradicted'); E9V2=$(grab "$LV2" 'E9 corpus-verifiable')
E1V2=$(grab "$LV2" 'E1 file missing'); TOTV2=$(grab "$LV2" 'TOTAL VIOLATIONS')
CL2=$(python3 -c "
import json,collections
g=json.load(open('$GOLD_V2'));by=collections.defaultdict(list)
for r in g['locations']: by[r['file']].append(int(r['line']))
n=0
for ls in by.values():
    ls.sort()
    for a,b in zip(ls,ls[1:]):
        if b-a>2: n+=1
    n+=1
print(n)")
RATE=$(python3 -c "print('%.1f%%' % (100*$E8V2/$CL2))")
E8V3=$(grab "$LV3" 'E8 excluded-reason contradicted'); E9V3=$(grab "$LV3" 'E9 corpus-verifiable')
TOTV3=$(grab "$LV3" 'TOTAL VIOLATIONS'); E1V3=$(grab "$LV3" 'E1 file missing')
CL3=$(python3 -c "
import json,collections
g=json.load(open('$GOLD_V3'));by=collections.defaultdict(list)
for r in g['locations']: by[r['file']].append(int(r['line']))
n=0
for ls in by.values():
    ls.sort()
    for a,b in zip(ls,ls[1:]):
        if b-a>2: n+=1
    n+=1
print(n)")
RATE3=$(python3 -c "print('%.1f%%' % (100*$E8V3/$CL3))")
if [ "${E9V3:-1}" = "0" ] && [ "$((E1V3))" = "0" ] && [ "$(python3 -c "print(1 if $E8V3/$CL3<=0.10 else 0)")" = "1" ]; then
  gate G5b PASS "闸门 9 在 v3 主尺：E8=$E8V3/$CL3=$RATE3（≤10%）· E9=$E9V3 · E1=$E1V3 · TOTAL=$TOTV3 ⇒ 放行"
else
  gate G5b FAIL "闸门 9 在 v3 主尺不过：E8=$E8V3/$CL3=$RATE3 E9=$E9V3 E1=$E1V3 TOTAL=$TOTV3"
fi
if [ "${E9V2:-1}" = "0" ] && [ "$(python3 -c "print(1 if $E8V2/$CL2<=0.10 else 0)")" = "1" ]; then
  gate G5 PASS "闸门 9 在 v2 尺：E8=$E8V2/$CL2 簇=$RATE（≤10%）· E9=$E9V2 · TOTAL=$TOTV2 ⇒ 放行"
else
  gate G5 FAIL "闸门 9 在 v2 尺不过：E8=$E8V2/$CL2=$RATE E9=$E9V2 TOTAL=$TOTV2"
fi
if [ "${E1V2:-0}" = "0" ]; then
  gate G6 PASS "v2 尺 E1（落点文件在语料内）=0"
else
  PHANTOM=$(python3 -c "
import json,os
g=json.load(open('$GOLD_V2'));repo=g['repoRoot']
bad=[r for r in g['locations'] if not os.path.exists(os.path.join(repo,r['file']))]
print('; '.join('%s:%s form=%s'%(r['file'],r['line'],r.get('form')) for r in bad))")
  CAP=$(python3 -c "print('%.4f' % (($CL2-1)/$CL2))")
  gate G6 WARN "v2 尺 E1=$E1V2 条幻影落点：$PHANTOM ⇒ 该行任何臂都命中不了，v2 recall 封顶 $CAP；B3 是同尺双臂差、不受影响，但绝对 recall 顶格类断言作废（第 19 条①不动本体，需主控裁定）"
fi

# ---- G7/G8 冻结件（第 17 条⑦⑦′：一次一批、建完即读、目录只留一个版本）------
ACTIVE=$(find "$WORK" -maxdepth 1 -type d -name 'fz-*' ! -name '_retired_*' 2>/dev/null | sort)
NACT=$(grep -c . <<<"$ACTIVE")
if [ "$NACT" -eq 0 ]; then
  if [ "$TRACKED" -ne 0 ] && [ "${WORKTREE:-0}" != "1" ]; then
    gate G7 FAIL "跑数目录无冻结件，而工作树 tracked=$TRACKED ⇒ 拒绝从脏工作树构建治疗件（第 9 条）。"
    gate G8 FAIL "无冻结件 ⇒ 等切片提交后重跑，或用 WORKTREE=1 bash $0 让脚本 git worktree add --detach … HEAD 构建"
  else
    mkdir -p "$FREEZE"
    if [ "${WORKTREE:-0}" = "1" ]; then
      WT="$WORK/wt-$SHORT"
      git -C "$REPO" worktree add --detach "$WT" HEAD >/dev/null 2>&1 \
        && ( cd "$WT" && go build -o "$FREEZE/phpls-probe" ./cmd/phpls-probe \
             && go build -o "$FREEZE/phpls-server" ./cmd/phpls-server ) 2>"$WORK/logs/build.log"
      BEXIT=$?
      git -C "$REPO" worktree remove --force "$WT" >/dev/null 2>&1
      [ $BEXIT -ne 0 ] && { gate G7 FAIL "worktree 构建失败，见 $WORK/logs/build.log"; gate G8 FAIL "无冻结件"; }
    else
      ( cd "$REPO" && go build -o "$FREEZE/phpls-probe" ./cmd/phpls-probe \
                 && go build -o "$FREEZE/phpls-server" ./cmd/phpls-server ) 2>"$WORK/logs/build.log"
      [ $? -ne 0 ] && { gate G7 FAIL "构建失败，见 $WORK/logs/build.log"; gate G8 FAIL "无冻结件"; }
    fi
    if [ -x "$FREEZE/phpls-probe" ]; then
      { md5sum "$FREEZE/phpls-probe" "$FREEZE/phpls-server"
        echo "src_commit=$SRC"; echo "built_at=$(date '+%F %T %Z')"; } >"$FREEZE/md5.txt"
      chmod 555 "$FREEZE"/phpls-* "$FREEZE"
      gate G7 PASS "新建 $FREEZE（src_commit=$SHORT，构建面＝$( [ "${WORKTREE:-0}" = 1 ] && echo 'HEAD 干净检出' || echo 'tracked=0 的工作树' )）"
      ACTIVE="$FREEZE"; NACT=1
    fi
  fi
else
  gate G7 PASS "复用已建冻结件（不重建：建完即读，第 17 条⑦′）：$(echo "$ACTIVE" | tr '\n' ' ')"
fi
P="${ACTIVE%%$'\n'*}"; P="$P/phpls-probe"; S="${ACTIVE%%$'\n'*}/phpls-server"

if [ "$NACT" -ne 1 ]; then
  gate G8 FAIL "活跃冻结目录数=$NACT（须＝1）：$(echo "$ACTIVE" | tr '\n' ' ') —— 把旧的改名 _retired_* 后重跑（第七轮 freeze/ 与 freeze2/ 并存事故）"
elif ! grep -q "src_commit=$SRC" "${ACTIVE}/md5.txt" 2>/dev/null; then
  gate G8 FAIL "冻结件 src_commit=$(grep -o 'src_commit=.\{7\}' "${ACTIVE}/md5.txt" 2>/dev/null | cut -c12-) ≠ 当前 HEAD $SHORT ⇒ 预检期间有新切片落地；发射前必须按当前 HEAD 重冻结并回写 §4/usage.tsv"
elif [ "$(md5sum "$P" "$S" 2>/dev/null)" = "$(grep -E '^[0-9a-f]{32}' "${ACTIVE}/md5.txt")" ]; then
  gate G8 PASS "唯一版本 + md5 逐字一致 + src_commit＝HEAD $SHORT · $(tr '\n' ' ' <"${ACTIVE}/md5.txt")"
else
  gate G8 FAIL "md5 与 ${ACTIVE}/md5.txt 不符 ⇒ 冻结件被改动过，作废重建（第 17 条⑦′）"
fi

# ---- G9/G10 出口级正控 v1/v2 双数（第 18 条④ + 第 19 条③）--------------------
if [ ! -x "$P" ] || [ ! -x "$S" ]; then
  gate G9 SKIP "无可用冻结件（G7/G8 已判），正控与坏输入闸顺延"
  gate G10 SKIP "同上"
  gate G11 SKIP "同上"
else
cat >"$WORK/out/req-impact.json" <<'JSON'
[{"id":"impact-order-status","method":"$/phpls/impact","query":"{\"table\":\"order\",\"column\":\"status\",\"limit\":2000,\"withHost\":true}"}]
JSON
"$P" query --root "$CORPUS" --server "$S" --cache "$WORK/cache-posctl-$SHORT" \
   --file "$WORK/out/req-impact.json" >"$WORK/out/impact-raw.json" 2>"$WORK/out/impact-err.txt"
META=$(python3 - "$WORK/out/impact-raw.json" "$WORK/out/answer-impact.json" <<'PY'
import json, sys
raw = json.load(open(sys.argv[1]))
def dig(o):
    if isinstance(o, dict):
        if 'sites' in o: return o
        for v in o.values():
            r = dig(v)
            if r: return r
    elif isinstance(o, list):
        for v in o:
            r = dig(v)
            if r: return r
    return None
res = dig(raw) or {}
sites = res.get('sites', [])
json.dump([{"file": s['file'], "line": s['line'], "op": s.get('kind', 'read')} for s in sites],
          open(sys.argv[2], 'w'), ensure_ascii=False, indent=0)
print('sites=%d hostResolved=%d total=%s returned=%s truncated=%s openTotal=%s warn=%s budgetSkipped=%s emptyReason=%s' % (
    len(sites), len(res.get('hostResolved', [])), res.get('total'), res.get('returned'),
    res.get('truncated'), res.get('openTotal'), res.get('warn'), res.get('budgetSkipped'),
    res.get('emptyReason', '<absent>')))
PY
)
score_posctl() { # score_posctl <tag> <gold> → "recall precision extra goldClusters hit"
  "$P" score -gold "$2" -actual "$WORK/out/answer-impact.json" -tol 2 -kinds read,write -scope closed \
     >"$WORK/out/score-posctl-$1.json" 2>/dev/null || true
  python3 -c "
import json
d=json.load(open('$WORK/out/score-posctl-$1.json'))
print(d['recall'],d['precision'],len(d.get('extra') or []),d['goldClusters'],d['hit'])" 2>/dev/null
}
set -- $(score_posctl v3 "$GOLD_V3")
RC=${1:-}; PR=${2:-}; EXN=${3:-}
if [ -z "$RC" ]; then
  gate G9 FAIL "正控对 v3 主尺无输出，见 $WORK/out/"
elif [ "$(python3 -c "print(1 if $RC>=0.9 and $PR>=0.9 else 0)")" = "1" ]; then
  gate G9 PASS "正控 \$/phpls/impact 对 v3 主尺 recall=$RC precision=$PR（双 ≥0.9 ✓）extra=$EXN hit=$5/$4（第 19 条⑦：v3 主判、v1/v2 并列）"
else
  gate G9 FAIL "正控对 v3 主尺 recall=$RC precision=$PR extra=$EXN hit=$5/$4 ⇒ 第 18 条④ §7.1 双 0.9 未过，不得发射"
fi
set -- $(score_posctl v2 "$GOLD_V2")
gate G9B INFO "并列尺 v2（含 13 条跨函数一跳闭集行）recall=${1:-?} precision=${2:-?} extra=${3:-?} hit=${5:-?}/${4:-?}；尺的边界之争见 golden-v3/FREEZE-NOTE.md"
set -- $(score_posctl v1 "$GOLD_V1")
gate G10 PASS "同一份正控对 v1 尺 recall=${1:-?} precision=${2:-?} extra=${3:-?} hit=${5:-?}/${4:-?}（v1 precision 封顶系尺漏，判例 C⑦ ⇒ 只并列报数）"
gate G10X INFO "$META（第 18 条②：total＝截断前命中数、returned＝本次条数；openTotal 必须随结论一起引）"

# ---- G11 闸门 10 坏输入 emptyReason 覆盖率 -----------------------------------
# 样本：testdata/agent/round8-badinputs.json（15 例 × 2 语料根）。空答判定＝**所有结果段皆空**
# （total/classes/sites/consts/members 全零），与 internal/lsp/table.go:193 的裁决口径一致；
# spec §2 规则 1 的字面"total=0 必有键"在前缀态靶（`table{table:"zt_story"}`：classes=0 但 consts 有行）
# 上与此冲突，已登记为 launch 文档 §8 B7。
python3 - "$BADIN" "$WORK/out" <<'BADGEN'
import json, os, sys
d = json.load(open(sys.argv[1])); out = sys.argv[2]
by = {}
for c in d["cases"]:
    by.setdefault(c.get("root", "legacy-cms"), []).append(c)
for root, cs in by.items():
    json.dump([{"id": c["id"], "method": c["method"], "query": c["query"]} for c in cs],
              open(os.path.join(out, "req-bad-%s.json" % root), "w"), ensure_ascii=False, indent=1)
print("bad_input_cases=%d roots=%s" % (len(d["cases"]), ",".join(sorted(by))))
BADGEN
: > "$WORK/out/bad-raw.jsonl"
for ROOT in legacy-cms zentao; do
  [ -f "$WORK/out/req-bad-$ROOT.json" ] || continue
  RDIR=$( [ "$ROOT" = legacy-cms ] && echo "$CORPUS" || echo /example/corpora/pms-fork )
  "$P" query --root "$RDIR" --server "$S" --cache "$WORK/cache-bad-$SHORT-$ROOT" \
     --file "$WORK/out/req-bad-$ROOT.json" >>"$WORK/out/bad-raw.jsonl" 2>>"$WORK/out/bad-err.txt" || true
done
BADOUT=$(python3 - "$BADIN" "$WORK/out/bad-raw.jsonl" <<'BADEVAL'
import json, sys
cases = json.load(open(sys.argv[1]))["cases"]
spec = {c["id"]: c for c in cases}
SECTIONS = ("classes", "sites", "members", "consts")  # openSamples 是开集边界（第 18 条③），不算"有结果"
n_err_exp = sum(1 for c in cases if c["expect"] == "error")
empty_total = empty_ok = nonempty = nonempty_clean = err_seen = 0
seen = set()
miss = []
for line in open(sys.argv[2]):
    line = line.strip()
    if not line.startswith("{"):
        continue
    r = json.loads(line); cid = r["id"]; c = spec[cid]; res = r.get("result") or {}
    if r.get("error"):
        err_seen += 1
        if c["expect"] != "error": miss.append("%s 意外报错" % cid)
        continue
    if c["expect"] == "error":
        miss.append("%s 期望报错却回了对象" % cid); continue
    if c["expect"] == "any":
        pass  # 只跑不变式：空答必带归因 / 有结果必不带
    is_empty = res.get("total", 0) == 0 and not any(res.get(k) for k in SECTIONS)
    has = "emptyReason" in res
    if has:
        v = res["emptyReason"]
        seen.add(v.split(":")[0] if v.startswith("unknown-keys") else v)
    if is_empty:
        empty_total += 1
        if not has:
            miss.append("%s 空答无 emptyReason（静默面）" % cid)
        elif c.get("reason") and res["emptyReason"] != c["reason"]:
            miss.append("%s emptyReason=%s（期望 %s）" % (cid, res["emptyReason"], c["reason"]))
        else:
            empty_ok += 1
    else:
        nonempty += 1
        if has: miss.append("%s 有结果却带 emptyReason=%s（N2）" % (cid, res["emptyReason"]))
        else: nonempty_clean += 1
    w = c.get("warnContains")
    if w and w not in (res.get("warn") or ""): miss.append("%s warn=%s（期望含 %s）" % (cid, res.get("warn"), w))
    if c.get("truncated") and not res.get("truncated"): miss.append("%s 期望 truncated=true" % cid)
    if c.get("truncated") and res.get("emptyReason") == "no-match": miss.append("%s 触顶却回 no-match（A8）" % cid)
print("EMPTY=%d/%d NONEMPTY_NOKEY=%d/%d ERR=%d/%d 取值命中=%d/6(%s)" %
      (empty_ok, empty_total, nonempty_clean, nonempty, err_seen, n_err_exp,
       len(seen), ",".join(sorted(seen))))
print("MISS:" + ("; ".join(miss) if miss else "none"))
BADEVAL
)
COV=$(head -1 <<<"$BADOUT")
if grep -q '^MISS:none$' <<<"$BADOUT"; then
  gate G11 PASS "闸门 10 $COV —— 空答 100% 带归因、有结果零污染、未知键走 warn（第 18 条①②）"
else
  gate G11 FAIL "闸门 10 $COV · $(grep '^MISS:' <<<"$BADOUT")"
fi

fi

# ---- G12 题面已落盘时的臂对称与去臂名（第 17 条③）----------------------------
# 判据只作用于「共享正文」：bare 全文 vs bridged 去掉「额外工具 + 桥说明书」段后的部分。
# 治疗段自带「只给带桥组」字样（取自 AB-PROTOCOL 原文），那是唯一允许的差异，不计泄漏。
if [ -d "$PROMPTS" ] && compgen -G "$PROMPTS/*bare-*.md" >/dev/null && compgen -G "$PROMPTS/*bridged-*.md" >/dev/null; then
  G11OUT=$(python3 - "$PROMPTS" <<'PY'
import glob, os, re, sys
prompts = sys.argv[1]
ARM = re.compile(r'bare|bridged|裸组|裸跑组|带桥组|对照组|治疗组|桥')
SESSIONDIR = re.compile(r'r8launch/work/[A-Za-z0-9_-]+')
NORM = lambda t: SESSIONDIR.sub('r8launch/work/<ID>', t)
bad = []
def tool_split(t):
    c = t.find('额外工具（只读')
    tail = t.find('产出要求：')
    if c < 0 or tail < 0: return None
    return t[:c] + t[tail:], t[c:tail]
for i in (1, 2, 3):
    b = glob.glob(os.path.join(prompts, '*bare-%d.md' % i))
    g = glob.glob(os.path.join(prompts, '*bridged-%d.md' % i))
    if not b or not g:
        bad.append('rep%d 缺配对' % i); continue
    bt = open(b[0]).read(); gt = open(g[0]).read()
    parts = tool_split(gt)
    if not parts:
        bad.append('rep%d bridged 缺「额外工具」/「产出要求」段' % i); continue
    common, _ = parts
    for name, txt in (('bare 全文', bt), ('bridged 非工具段', common)):
        hits = sorted(set(ARM.findall(txt)))
        if hits:
            bad.append('%s 泄漏臂名/桥字样 %s' % (name, hits))
    if NORM(common) != NORM(bt):
        bad.append('rep%d 非工具段除落盘路径外不一致' % i)
nb = len(glob.glob(os.path.join(prompts, '*bare-*.md'))); ng = len(glob.glob(os.path.join(prompts, '*bridged-*.md')))
if bad:
    print('FAIL|题面 bare=%d bridged=%d：%s' % (nb, ng, ' ; '.join(bad))); sys.exit(1)
print('PASS|题面 bare=%d bridged=%d：非工具段逐字节相同（只差落盘路径）、共享正文零臂名零「桥」、答案文件名无信息位' % (nb, ng))
PY
)
  if [ $? -eq 0 ]; then gate G12 PASS "${G11OUT#PASS|}"; else gate G12 FAIL "${G11OUT#FAIL|}"; fi
else
  gate G12 SKIP "$PROMPTS/ 下还没有 round8 题面（主控落盘后本闸自动生效；第 17 条③ 去臂名 + 臂对称）"
fi

# ---- G13 账本工具与预登记行 --------------------------------------------------
CS=$(python3 "$REPO/testdata/agent/costledger.py" --selftest 2>&1 | grep -c '^selftest PASS')
HDR=$(head -1 "$USAGE" 2>/dev/null | sed 's/^#[[:space:]]*//')
EXP_HDR=$(python3 "$REPO/testdata/agent/costledger.py" --header)
ROWS=$(grep -vc '^#' "$USAGE" 2>/dev/null)
if [ "$CS" = "2" ] && [ "$HDR" = "$EXP_HDR" ] && [ "$ROWS" = "6" ]; then
  gate G13 PASS "costledger --selftest 两档 PASS（树口径 40.0579/127 钉住）· usage.tsv 13 列与 --header 同源 · 预登记 $ROWS 行"
else
  gate G13 FAIL "selftest PASS=$CS（期望 2）· 表头同源=$([ "$HDR" = "$EXP_HDR" ] && echo yes || echo no) · 数据行=$ROWS（期望 6）"
fi

echo
echo "== 汇总：PASS=$pass WARN=$warn FAIL=$fail SKIP=$skip"
if [ "$fail" -gt 0 ]; then echo "有 FAIL ⇒ 不得发射"; exit 1; fi
if [ "$skip" -gt 0 ]; then echo "有 SKIP ⇒ 补齐后再发（G12 题面 / G1 regress 缓存）"; exit 0; fi
echo "闸门全绿（WARN 的处置须写进发射记录）⇒ 可发射"
exit 0
