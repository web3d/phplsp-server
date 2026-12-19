#!/usr/bin/env python3
"""按用户裁定（D1 授权重冻结、**v1 冻结件不动**）生成 v2 尺。

三条人工规矩（用户"剩下的按你建议来"＝采纳我的建议，原文见 gold-differential-r8.md §6
与 roadmap §20.7 的"留人工三项"）：

  R1 跨模型生成 where（键在 `$policyM->generateQueryParams(...)` 袋里、却在 `$orderM` 上消费）
     ⇒ **不计入闭集**：静态不可证它是否落到 order 的 SQL。这类行留在 excluded[]。
  R2 整行读回再 save（`find()` 回来的行原样 `save()`，status 随整行进 SET）
     ⇒ **计入 write**，但 `form` 标 `inject:<var>@<源行>;rowread` 以便读端识别口径。
  R3 每簇 ≤1 行（AB-PROTOCOL 第 10 条在 enum 轴的镜像）
     ⇒ **只对本轮新增行执行**（与既有行 ±tol 内重叠的新行剔除）；
        既有 87 行**一律不动**，避免二次翻案——不对称性写进尺的 metadata，留给 v3。

另：复核中新确认的 4 条整漏一并并入（源码行号依据见 gold-differential-r8.md 追加段）。
"""
import json
import os
import shutil

SRC = '~/tmp/r8v2/gold-alpha.v2-candidate.json'
V1 = 'testdata/agent/results/2026-12-18-round7-axis/gold-alpha.json'
OUTDIR = 'testdata/agent/golden-v2'
OUT = os.path.join(OUTDIR, 'gold-alpha.v2.json')
TOL = 2

# R1 剔除（跨模型生成 where，静态不可证）
R1_DROP = {
    ('app/insurance/Logic/AgencyBillLogic.php', 55),
    ('app/insurance/Logic/AgencyBillLogic.php', 58),
}
# R2 标注（整行读回 write）
R2_ROWREAD = {
    ('api/Controller/Auser/OrderLogic.php', 2066),
    ('app/insurance/Logic/OrderLogic.php', 2420),
}
# 复核后新确认的 4 条整漏（源码依据：同函数内 array_merge/字面量把 status 灌进 Order 句柄）
NEW_OMISSIONS = [
    ('api/Controller/Auser/Order.php', 2023, 'read',
     'inject:params@2010', 'params = array_merge(params, [… status => …]) @2010'),
    ('app/insurance/Model/Order.php', 2279, 'read',
     'inject:params@2266', '同上形制 @2266'),
    ('app/insurance/Logic/SubsidyHandle.php', 40, 'read',
     'inject:where@34', '同函数 quoted key @34'),
    ('app/insurance/Model/Agency.php', 460, 'read',
     'literal', 'status 字面量在落点行（前轮已登记的先例）'),
]

v1 = json.load(open(V1))
cand = json.load(open(SRC))
v1_keys = [(L['file'], L['line']) for L in v1['locations']]


def near(k, keys, tol=TOL):
    return any(k[0] == f and abs(k[1] - l) <= tol for f, l in keys)


added, dropped_r1, dropped_r3 = [], [], []
seen_v2 = list(v1_keys)
for L in cand['locations']:
    k = (L['file'], L['line'])
    if L.get('provenance') != 'v2-candidate-adjudicated':
        continue  # v1 原有行原样保留（R3 的"不动既有行"）
    if k in R1_DROP:
        dropped_r1.append(k)
        continue
    if near(k, v1_keys):  # R3：与既有行同簇的新行剔除
        dropped_r3.append(k)
        continue
    if k in R2_ROWREAD and not L.get('form', '').endswith(';rowread'):
        L['form'] = (L.get('form') or 'inject') + ';rowread'
    added.append(L)
    seen_v2.append(k)

for f, l, kind, form, why in NEW_OMISSIONS:
    k = (f, l)
    if near(k, seen_v2):
        dropped_r3.append(k)
        continue
    if k in R1_DROP:
        dropped_r1.append(k)
        continue
    added.append({
        'file': f, 'line': l, 'kind': kind, 'scope': 'closed', 'sym': 'order::status',
        'form': form, 'guard': 'unconditional', 'via': 'direct', 'confidence': 'high',
        'provenance': 'v2-candidate-adjudicated', 'evidence': why,
    })
    seen_v2.append(k)

v2 = json.loads(json.dumps(v1))
v2['task'] = v1['task'] + '-v2'
v2['locations'] = v1['locations'] + added
v2['schemaVersion'] = v1.get('schemaVersion', 1)
v2['freeze'] = {
    'status': 'FROZEN-v2',
    'frozenAt': '2026-12-19 00:2x CST',
    'authorizedBy': '用户裁定 D1（授权重冻结）＋ D2（v1 冻结件先不改）',
    'baseOn': 'gold-alpha.json (87 行) + 逐条源码复核的差分',
    'rules': {
        'R1': '跨模型生成 where 不计入闭集（静态不可证）：剔除 %d 条 %s' % (len(dropped_r1), sorted(dropped_r1)),
        'R2': '整行读回 write 计入并标 ;rowread：%s' % sorted(R2_ROWREAD),
        'R3': '每簇 ≤1 行只对新行执行；既有 87 行不动（不对称，留 v3）：剔除 %d 条 %s' % (len(dropped_r3), sorted(dropped_r3)),
    },
    'v1RemainsAuthoritativeFor': '第七轮历史台账（不回填）',
    'adjudication': 'testdata/agent/results/2026-12-18-round7-axis/gold-v2-candidate.md',
}
gs = v2.get('goldStats') or {}
gs['goldRows'] = len(v2['locations'])
read = sum(1 for L in v2['locations'] if L.get('kind') == 'read')
gs['read'] = read
gs['write'] = len(v2['locations']) - read
gs['addedInV2'] = len(added)
v2['goldStats'] = gs

os.makedirs(OUTDIR, exist_ok=True)
json.dump(v2, open(OUT, 'w'), ensure_ascii=False, indent=1)
shutil.copy('~/tmp/r8v2/adjudication.tsv', os.path.join(OUTDIR, 'adjudication.tsv'))

print('v1 行数=%d  候选新增=%d  并入=%d  R1剔除=%d  R3剔除=%d  ⇒ v2 行数=%d'
      % (len(v1['locations']), sum(1 for L in cand['locations']
         if L.get('provenance') == 'v2-candidate-adjudicated'), len(added),
         len(dropped_r1), len(dropped_r3), len(v2['locations'])))
print('read/write =', gs['read'], '/', gs['write'])
print('输出：', OUT)
