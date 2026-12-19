#!/usr/bin/env bash
# 预授权 Kate 的 "Do you want the LSP server to be started?" 弹框：把 Go phpls 的
# 两条命令行写进 katerc 的 [lspclient] AllowedServerCommandLines。
#
# Kate 退出时会把内存里那份 allow map 整体回写，所以运行中的 Kate 会盖掉这里写的
# 内容 —— 必须在 Kate 完全退出后跑（本脚本会拒绝）。
#
# 用法: preauthorize-kate.sh [--dry-run]
set -uo pipefail

RC="${KATE_RC:-$HOME/.config/katerc}"
LINES=(
    "~/Go/phpls-go/scripts/kate.sh"
    "~/Go/phpls-go/scripts/kate.sh --debug"
)
DRY=0
[ "${1:-}" = "--dry-run" ] && DRY=1

if [ "$DRY" = 0 ] && pgrep -x kate >/dev/null 2>&1; then
    echo "拒绝：Kate 正在运行（PID: $(pgrep -x kate | tr '\n' ' ')）。" >&2
    echo "  它退出时会用内存里那份列表覆盖磁盘，先完全退出 Kate 再跑本脚本。" >&2
    exit 1
fi
[ -f "$RC" ] || { echo "拒绝：找不到 $RC" >&2; exit 1; }

python3 - "$RC" "$DRY" ${LINES[@]+"${LINES[@]}"} <<'PY'
import os, shutil, sys, time

rc, dry = sys.argv[1], sys.argv[2] == "1"
wanted = sys.argv[3:]
GROUP, KEY = "lspclient", "AllowedServerCommandLines"
lines = open(rc, encoding="utf-8").read().split("\n")

section, idx = None, -1
for i, raw in enumerate(lines):
    s = raw.strip()
    if s.startswith("[") and s.endswith("]"):
        section = s[1:-1]
        continue
    if section == GROUP and s.split("=", 1)[0].strip() == KEY and "=" in s:
        idx = i
        value = s.split("=", 1)[1]
        break
else:
    value = None

items = [] if not value else [x.strip() for x in value.split(",") if x.strip()]
for x in items:
    if '"' in x or "\\" in x:
        sys.exit("%s 里有带引号的条目，KConfig 转义规则不可猜，改用 GUI 授权" % rc)
blocked = ""
section = None
for raw in lines:
    s = raw.strip()
    if s.startswith("[") and s.endswith("]"):
        section = s[1:-1]
    elif section == GROUP and s.startswith("BlockedServerCommandLines="):
        blocked = s.split("=", 1)[1]
for w in wanted:
    if w in [x.strip() for x in blocked.split(",") if x.strip()]:
        print("注意：下面这条在 Blocked 列表里，block 恒优先，写 allow 无效：\n  %s" % w)

missing = [w for w in wanted if w not in items]
if not missing:
    print("已经是预授权状态（%s）" % rc)
    sys.exit(0)
print("%s %s" % (rc, "将新增" if dry else "新增"))
for m in missing:
    print("  %s" % m)
if dry:
    sys.exit(0)

backup = "%s.bak.%s" % (rc, time.strftime("%Y%m%d-%H%M%S"))
shutil.copy2(rc, backup)
print("  备份: %s" % backup)

new_value = ",".join(items + missing)
if idx >= 0:
    lines[idx] = "%s=%s" % (KEY, new_value)
else:
    g = next((i for i, l in enumerate(lines) if l.strip() == "[%s]" % GROUP), -1)
    if g >= 0:
        lines.insert(g + 1, "%s=%s" % (KEY, new_value))
    else:
        lines += ["", "[%s]" % GROUP, "%s=%s" % (KEY, new_value), ""]

tmp = rc + ".tmp"
open(tmp, "w", encoding="utf-8").write("\n".join(lines))
saved = lines
lines = open(tmp, encoding="utf-8").read().split("\n")
section, got = None, None
for raw in lines:
    s = raw.strip()
    if s.startswith("[") and s.endswith("]"):
        section = s[1:-1]
    elif section == GROUP and s.split("=", 1)[0].strip() == KEY and "=" in s:
        got = s.split("=", 1)[1]
check = [x.strip() for x in (got or "").split(",") if x.strip()]
lost = [w for w in wanted + items if w not in check]
if lost:
    os.unlink(tmp)
    sys.exit("回读校验失败，缺: %s（%s 未改动）" % (", ".join(lost)[:200], rc))
os.replace(tmp, rc)
print("已写入 %d 条，原有 %d 条原样保留 —— 启动 Kate 即不再弹框" % (len(missing), len(items)))
PY
