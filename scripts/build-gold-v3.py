#!/usr/bin/env python3
"""v3 尺裁剪（用户裁定 (ii)：跨函数一跳的 13 行移出闭集）。

与 v2 的差别只有三件事，且每一件都带语料自证：

1. **13 行移回 open/excluded**：`status` 键写进 `$orderParams`，`$where` 来自
   另一文件 `Model/Order.php:698` 的 `generateQueryParams($orderParams)`——
   同函数分析不可能证成（`docs/spec-impact-interprocedural-onehop.md` 的分类＝13/13 全是 B）。
   留在闭集与 R1（跨模型生成 where 因"静态不可证"剔除）不自洽。
2. **删掉 1 条幻影行**：`app/insurance/Logic/SubsidyHandle.php:40` ——
   该文件在语料里**不存在**，是我（主控）从报告里照抄裸文件名、没核目录就写进尺的。
   真位点在 `app/finance/Logic/Handle/SubsidyHandle.php:40`，v2 里已另有其行，所以只删不补。
3. **修 `why` 文案**：那 13 行的理由把袋变量写成 `$where`，实际是 `$orderParams`（键侧误纳的痕迹）。

**硬自证**：写盘前逐条校验 `locations[]`/`excluded[]` 的每个 `file` 在语料里存在、
`line` 在文件行数范围内；任何一条不过就直接失败退出，绝不产出"看起来对"的尺。
"""
import json
import os
import sys

REPO = '/example/corpora/legacy-cms'
V2 = 'testdata/agent/golden-v2/gold-alpha.v2.json'
OUTDIR = 'testdata/agent/golden-v3'
OUT = os.path.join(OUTDIR, 'gold-alpha.v3.json')
TOL = 2

MOVE_TO_OPEN = [
    ('app/insurance/Logic/AgencyBillLogic.php', 713, 708, 711),
    ('app/insurance/Logic/AgencyBillLogic.php', 750, 743, 746),
    ('app/insurance/Logic/AgencyBillLogic.php', 812, 807, 810),
    ('app/insurance/Logic/AgencyBillLogic.php', 822, 807, 810),
    ('app/insurance/Logic/AgencyBillLogic.php', 825, 807, 810),
    ('app/insurance/Logic/AgencyBillLogic.php', 1048, 1044, 1047),
    ('app/insurance/Logic/Report/ClaimReportLogic.php', 65, 42, 51),
    ('app/insurance/Logic/Report/ClaimReportLogic.php', 158, 136, 139),
    ('app/insurance/Logic/StatLogic.php', 57, 52, 54),
    ('app/insurance/Logic/StatLogic.php', 68, 52, 54),
    ('api/Controller/Platform/SettleBillController.php', 215, 208, 214),
    ('api/Controller/Platform/SettleBillController.php', 218, 208, 214),
    ('shop/Controller/StatController.php', 300, 286, 295),
]
PHANTOM = ('app/insurance/Logic/SubsidyHandle.php', 40)
move_keys = {(f, l) for f, l, _, _ in MOVE_TO_OPEN}
line_meta = {(f, l): (key_line, hop_line) for f, l, key_line, hop_line in MOVE_TO_OPEN}


def read(p):
    with open(os.path.join(REPO, p), errors='replace') as fh:
        return fh.read().splitlines()


v2 = json.load(open(V2))
# excluded 必须按 (file,line) 归并：v2 尺里有 24 行同时出现在 locations 与 excluded
# （候选卷"保留审计链"的做法留下的自相矛盾），而这次移走 13 行又会造成 excluded 内部重复。
# 规则：同一坐标只留一条；被闭集吸收的旧条目移进 superseded[] 继续留痕，不再充当判卷依据。
excluded, superseded = [], []
seen_exc = {}
for e in v2.get('excluded') or []:
    key = (e.get('file'), e.get('line'))
    if key not in seen_exc:
        seen_exc[key] = e
    else:
        superseded.append(dict(seen_exc[key], supersededBy='duplicate-in-v2'))
locs = []
kept_keys = []
for L in v2['locations']:
    if (L['file'], L['line']) not in {(L2['file'], L2['line']) for L2 in v2['locations'] if L2.get('provenance') == 'v2-candidate-adjudicated'}:
        kept_keys.append((L['file'], L['line']))
for L in v2['locations']:
    k = (L['file'], L['line'])
    if k == PHANTOM:
        continue  # 语料里没有这个文件：我误写进尺的幻影行
    if k in move_keys:
        key_line, hop_line = line_meta[k]
        L = dict(L)
        L['kind'] = 'open-interprocedural'
        L['reason'] = ('跨函数一跳：status 键写在 %d 行的 $orderParams，'
                       '$where 来自 %d 行 $orderM->generateQueryParams($orderParams)'
                       '（callee 在 Model/Order.php:698，链深 1）⇒ 同函数分析不可证，'
                       '按 §9.1 归 openTotal，不入闭集（用户裁定 (ii)）' % (key_line, hop_line))
        L.pop('why', None)
        L.pop('mechanism', None)
        old = seen_exc.pop((L['file'], L['line']), None)
        if old is not None:
            superseded.append(dict(old, supersededBy='v3-rule-scope'))
        seen_exc[(L['file'], L['line'])] = L
        excluded.append(L)
        continue
    if k in line_meta:
        pass
    # R3 在 v3 里对**全部非 v1 行**执行（v2 只对着 v1 的 87 行去重，漏了新行之间的相互重叠，
    # 结果 sheetcheck E7 从 v1 基线的 2 簇涨到 10 簇）：与任一已保留行行距 ≤tol 即剔除。
    if L.get('provenance') == 'v2-candidate-adjudicated':
        if any(k2[0] == L['file'] and abs(k2[1] - L['line']) <= TOL for k2 in kept_keys):
            dropped_r3_dup.append((L['file'], L['line']))
            continue
        kept_keys.append((L['file'], L['line']))
    locs.append(L)

# 顺手修 why 文案里的袋变量误称（留在闭集的行不涉及，这里只处理被移走的已在 excluded 里改过）
dropped_r3_dup = []
kept_keys = [(L['file'], L['line']) for L in v2['locations'][:0]]
v3 = json.loads(json.dumps(v2))
v3['task'] = v2['task'].replace('-v2', '') + '-v3'
v3['locations'] = locs
# 闭集里的行不得同时挂在 excluded（同一坐标既算"是位点"又算"不是位点"是自相矛盾）；
# 旧条目挪进 superseded[] 保留审计链。
loc_keys = {(L['file'], L['line']) for L in locs}
kept_exc = []
for key, ex in seen_exc.items():
    if key in loc_keys:
        superseded.append(dict(ex, supersededBy='absorbed-into-locations'))
    else:
        kept_exc.append(ex)
v3['excluded'] = kept_exc
v3['superseded'] = superseded
fr = v3.get('freeze', {})
v3['freeze'] = {
    'status': 'FROZEN-v3',
    'frozenAt': '2026-12-19 09:0x CST',
    'basedOn': 'gold-alpha.v2.json ＋ 用户裁定 (ii)',
    'changes': [
        '13 行从 locations 移到 excluded（kind=open-interprocedural，逐条写明键行/跳行）',
        'R3 收紧：剔除与已保留行行距 ≤2 的新行 %d 条（v2 漏做，导致 E7 从 2 簇涨到 10 簇）' % len(dropped_r3_dup),
        '删 1 条幻影行 app/insurance/Logic/SubsidyHandle.php:40（语料无此文件，主控照抄裸文件名所致）',
        '被移走行的 reason 重写：袋变量是 $orderParams，不是 $where',
    ],
    'rule': '闭集只收"同函数（含一跳别名/数组构造）可证"的位点；跨函数一跳一律归 openTotal（§9.1）',
    'v1RemainsAuthoritativeFor': '第七轮历史台账',
}
gs = v3.get('goldStats') or {}
gs['goldRows'] = len(locs)
gs['read'] = sum(1 for L in locs if L.get('kind') == 'read')
gs['write'] = len(locs) - gs['read']
gs['excluded'] = len(kept_exc)
gs['superseded'] = len(superseded)


def cluster_count(rows, tol=2):
    """与打分器同法：同文件内行距 ≤tol 的落点并成一簇。"""
    by = {}
    for L in rows:
        by.setdefault(L['file'], []).append(int(L['line']))
    n = 0
    for f, ls in by.items():
        ls.sort()
        n += 1
        for prev, cur in zip(ls, ls[1:]):
            if cur - prev > tol:
                n += 1
    return n


# 影子字段全部按本体重算（AB-PROTOCOL 第 16 条口径纪律：不符时改影子不改本体）。
# v2 只更新了 goldRows/read/write，留下 goldClusters·files 等旧值 ⇒ sheetcheck E7 亮 8 项。
gs['goldClusters'] = cluster_count(locs)
gs['files'] = len({L['file'] for L in locs})
gs['interproceduralExcluded'] = sum(1 for e in kept_exc if str(e.get('kind', '')).startswith('open-interprocedural'))
open('scripts/_gshelp.txt', 'w').write('')
v3['goldStats'] = gs

# ── 写盘前的完整性自证 ──
bad = []
for L in locs + kept_exc:
    f = L.get('file')
    p = os.path.join(REPO, f or '')
    if not f or not os.path.exists(p):
        bad.append((f, L.get('line'), 'no-file'))
        continue
    n = len(read(f))
    if not (1 <= int(L.get('line', 0)) <= n):
        bad.append((f, L.get('line'), 'line-out-of-range %d' % n))
if bad:
    print('尺面完整性校验失败：', bad[:8])
    sys.exit(1)

os.makedirs(OUTDIR, exist_ok=True)
json.dump(v3, open(OUT, 'w'), ensure_ascii=False, indent=1)
print('v3 写入 %s：locations=%d excluded=%d superseded=%d（read %d / write %d）'
      % (OUT, len(locs), len(kept_exc), len(superseded), gs['read'], gs['write']))
print('完整性校验：全部 file 存在、line 在范围内 ✓')
