"""sheetcheck.py 的负控：每张卷复制一份，一次只破坏一个闸，确认对应闸必然变红。

基准卷三份，覆盖两种口径：
  axisD  : locate 轴，题面**无** method 声明（G4 走行正则兜底）
  reserve: locate 轴，题面**有** method 声明（G4 读题头，2026-12-18 主控的假阳就是这么来的）
  alpha  : enum 轴（AB-PROTOCOL 第 16 条，列举/规模型：题面不点位点，走 E1–E9）

locate 轴基准必须 TOTAL=0；enum 轴基准 = 已登记的金标残留（见 BASELINE），
变异只需点亮自己那一闸。

E8/E9 的负控**不碰真语料与真金标**：在 scratch（~/tmp/r8gate9/nc）里造微型合成仓
（合成 .php + 合成 spec/gold + --repo 指过去），一条亮一条暗成对出现。
"""
import json, os, re, shutil, subprocess, sys, copy

GO = '~/Go/phpls-go'
NC = '~/tmp/sheetcheck-nc'
CHECK = os.path.join(GO, 'testdata/agent/sheetcheck.py')
SHEETS = {
    'axisD': (GO + '/testdata/agent/results/2026-12-18-axisD-magic/magicspec.json',
              GO + '/testdata/agent/results/2026-12-18-axisD-magic/gold-magic.json'),
    'reserve': (GO + '/testdata/agent/results/2026-12-18-round6-reserve/reservespec.json',
                GO + '/testdata/agent/results/2026-12-18-round6-reserve/gold-reserve.json'),
    'alpha': (GO + '/testdata/agent/results/2026-12-18-round7-axis/alphaspec.json',
              GO + '/testdata/agent/results/2026-12-18-round7-axis/gold-alpha.json'),
}
# 各卷基线违例数。α 的 40 = E7 两对同文件行距 ≤tol 的相邻簇（Auser/Order.php:801|802、
# Order.php:906|907，第 10 条镜像闸记账）+ E8 26 条（gold-differential-r8.md 登记的 9 条理由矛盾
# + 本闸在未被差分审计的 84 条 excluded 里新查出的 17 条同族矛盾）+ E9 12 条（含差分登记的
# 9 条整漏 + 3 条同形新候选，下界）。金标已冻结发射，闸门只登记不改本体（第 7 条）。
BASELINE = {'axisD': 0, 'reserve': 0, 'alpha': 40}
# 逐闸基线（变异负控的"只点亮自己"比较基准；未列出的闸默认 0）
GATE_BASE = {'alpha': {'E7': 2, 'E8': 26, 'E9': 12}}
GATE_TAGS = {
    'axisD': ('G1', 'G2', 'G3', 'G4', 'G5', 'G6', 'TOTAL'),
    'reserve': ('G1', 'G2', 'G3', 'G4', 'G5', 'G6', 'TOTAL'),
    'alpha': ('E1', 'E2', 'E3', 'E4', 'E5', 'E6', 'E7', 'E8', 'E9', 'TOTAL'),
}
os.makedirs(NC, exist_ok=True)


def run(spec, gold, extra=()):
    p = subprocess.run([sys.executable, CHECK, '--spec', spec, '--gold', gold] + list(extra),
                       capture_output=True, text=True, cwd=GO)
    return p.stdout + p.stderr


def gate_line(out, tag):
    for l in out.splitlines():
        if l.startswith(tag):
            return l
    return '<missing ' + tag + '>'


def cnt(l, tag):
    m = re.match(tag + r'[^:]*: (-?\d+)', l)
    return int(m.group(1)) if m else -1


def mutate(sheet, name, fn, extra=()):
    sp, gd = SHEETS[sheet]
    spec = json.load(open(sp)); gold = json.load(open(gd))
    fn(spec, gold)
    s2 = os.path.join(NC, '%s.%s.spec.json' % (sheet, name))
    g2 = os.path.join(NC, '%s.%s.gold.json' % (sheet, name))
    json.dump(spec, open(s2, 'w'), ensure_ascii=False)
    json.dump(gold, open(g2, 'w'), ensure_ascii=False)
    out = run(s2, g2, extra)
    return {t: gate_line(out, t) for t in GATE_TAGS[sheet]}


def corpus(spec, gold, rel):
    repo = spec.get('repo') or gold.get('repoRoot')
    return open(os.path.join(repo, rel), errors='replace').read().splitlines()


def e3_mutate(s, g):
    """把一条落点推到窗口外、既无 ORM 动词也无目标列的行（同步 line_text，保证只点亮 E3）。"""
    r = g['locations'][0]
    lines = corpus(s, g, r['file'])
    for i, l in enumerate(lines, 1):
        if abs(i - int(r['line'])) <= 5 or i == int(r['line']):
            continue
        if 'status' in l.lower():
            continue
        if re.search(r'->\s*(where|save|data|field|select|find|count|query|execute|join|getfield)\s*\(', l, re.I):
            continue
        if RAW.search(l, re.I):
            continue
        r['line'], r['stmt'], r['line_text'] = i, [i, i], l.strip()
        return
    raise AssertionError('E3 变异找不到普通行')


def e4_mutate(s, g):
    """把一条只含读动词的 read 行翻成 write，并同步 goldStats.read/write（保证只点亮 E4）。"""
    for r in g['locations']:
        if r.get('kind') != 'read':
            continue
        txt = corpus(s, g, r['file'])[int(r['line']) - 1]
        if re.search(r'->\s*(where|field|select|find|count|query|join|getfield)\s*\(', txt, re.I) \
                and not re.search(r'->\s*(save|data|setfield|savefield|add|addall|update|delete|execute)\s*\(', txt, re.I):
            r['kind'] = 'write'
            st = s['goldStats']
            st['read'] = st.get('read', 0) - 1
            st['write'] = st.get('write', 0) + 1
            return
    raise AssertionError('E4 变异找不到纯读行')


RAW = re.compile(r'\b(select|insert\s+into|update|delete\s+from|replace\s+into)\b')

cases = [
    ('baseline-axisD', 'axisD', lambda s, g: None, ()),
    ('baseline-reserve', 'reserve', lambda s, g: None, ()),
    ('baseline-alpha', 'alpha', lambda s, g: None, ()),
    ('G1_missing_file', 'axisD', lambda s, g: s.__setitem__('question', s['question'].replace('module/block/control.php', 'module/block/nope.php', 1)), ()),
    ('G2_line_text_off', 'axisD', lambda s, g: s.__setitem__('question', re.sub(r'(module/block/control.php):(\d+)', lambda m: m.group(1) + ':' + str(int(m.group(2)) + 4), s['question'], count=1)), ()),
    ('G3_landing_not_decl', 'axisD', lambda s, g: g['locations'][0].__setitem__('line', g['locations'][0]['line'] + 1), ()),
    ('G5_dup_landing', 'axisD', lambda s, g: g['locations'].append(dict(g['locations'][0])), ()),
    ('G6_leak_basename', 'axisD', lambda s, g: s.__setitem__('question', s['question'] + '\n提示：落点在 %s\n' % os.path.basename(g['locations'][0]['file'])), ()),
    # reserve 卷的题头把目标方法写成位点行里宿主类自己声明的那个 ⇒ G4 必须亮（送分题）
    ('G4_self_declare', 'reserve', lambda s, g: s.__setitem__('question', s['question'].replace('Q8（method `unicode_decode`，4 个位点）', 'Q8（method `addInsurerLog`，4 个位点）')), ()),
    # ---- enum 轴（α）逐闸变异，AB-PROTOCOL 第 16 条 ----
    ('E1_line_oob', 'alpha', lambda s, g: g['locations'][0].__setitem__('line', 10 ** 6), ()),
    ('E2_line_text_off', 'alpha', lambda s, g: g['locations'][0].__setitem__(
        'line_text', g['locations'][0]['line_text'][:6] + 'ZZQQ' + g['locations'][0]['line_text'][10:]), ()),
    ('E3_not_consumer', 'alpha', e3_mutate, ()),
    ('E4_op_flip', 'alpha', e4_mutate, ()),
    ('E5_outside_firstparty', 'alpha', lambda s, g: None, ('--firstparty', 'Module,Addons')),
    ('E6_count_leak', 'alpha', lambda s, g: s.__setitem__(
        'question', s['question'] + '\n提示：本卷共 %d 处。\n' % len(g['locations'])), ()),
    ('E7_goldstats_off', 'alpha', lambda s, g: s['goldStats'].__setitem__('goldRows', 90), ()),
]

print('%-24s %-8s %s' % ('case', 'sheet', '  '.join('%s=·' % t for t in GATE_TAGS['alpha'])))
fail = 0
for name, sheet, fn, extra in cases:
    tags = GATE_TAGS[sheet]
    r = mutate(sheet, name, fn, extra)
    row = ' '.join('%s=%s' % (t, cnt(r[t], t)) for t in tags)
    print('%-24s %-8s %s' % (name, sheet, row))
    if name.startswith('baseline'):
        got = cnt(r['TOTAL'], 'TOTAL')
        if got != BASELINE[sheet]:
            print('   !! 基准卷 TOTAL=%d，期望 %d → 工具或基准有问题' % (got, BASELINE[sheet]))
            fail += 1
    else:
        tag = name.split('_')[0]
        base = GATE_BASE.get(sheet, {}).get(tag, 0)
        if cnt(r[tag], tag) <= base:
            print('   !! %s 被破坏但闸门没亮（%d ≤ 基线 %d）→ 该闸无牙' % (name, cnt(r[tag], tag), base))
            fail += 1

# ---- E8/E9 合成负控：微型合成仓，一次只喂一个条件，亮暗成对（AB-PROTOCOL 第 15 条"无牙即不合格"） ----
NC2 = '~/tmp/r8gate9/nc'
GIZMO = '''<?php
class Gizmo {
    public function a() {
        $orderModel = new Order;
        $rows = $orderModel->where(['id' => 1])->select();
    }
}
'''
REASON_NO_SOURCE = ('where 条件的数组变量在本函数内没有 status 赋值源：status 是否进入该 SQL 取决于'
                    '入参/helper 返回值，跨函数不可在函数体内静态判定 → 不计入闭集')
W_BRIGHT = '''<?php
class Widget {
    public function contradicted() {
        $where = [
            'status' => 2,
        ];
        $m = new Order;
        $rows2 = $m->where($where)->select();
    }
}
'''
W_DARK_NONE = W_BRIGHT.replace("'status' => 2", "'tenant_id' => 9")
W_DARK_OTHER = '''<?php
class Widget {
    public function contradicted() {
        $where = ['tenant_id' => 9];
        $m = new Order;
        $rows2 = $m->where($where)->select();
    }
    public function other() {
        $w2 = ['status' => 3];
        $rows3 = $m2->where($w2)->select();
    }
}
'''
W_E9 = '''<?php
class Widget {
    public function b() {
        $orderModel2 = new Order;
        $where = ['status' => 7];
        $rows2 = $orderModel2->where($where)->select();
    }
}
'''
W_E9_DARK_KEY = W_E9.replace("'status' => 7", "'tenant_id' => 7")


def lineno(php, token):
    for i, l in enumerate(php.splitlines(), 1):
        if token in l:
            return i
    raise AssertionError('合成 fixture 缺 token: ' + token)


def loc_row(rel, php, token):
    n = lineno(php, token)
    return {'file': rel, 'line': n, 'kind': 'read', 'line_text': php.splitlines()[n - 1].strip()}


def synth(name, widget_php, excl, want_e8, want_e9, extra_locs=None):
    d = os.path.join(NC2, name)
    for sub in ('Application', 'Module', 'Addons'):
        os.makedirs(os.path.join(d, sub), exist_ok=True)
    open(os.path.join(d, 'app/Widget.php'), 'w').write(widget_php)
    open(os.path.join(d, 'app/Gizmo1.php'), 'w').write(GIZMO)
    open(os.path.join(d, 'app/Gizmo2.php'), 'w').write(GIZMO)
    open(os.path.join(d, 'Addons/Gizmo3.php'), 'w').write(GIZMO)
    gl = [loc_row('app/Gizmo1.php', GIZMO, '->select()'),
          loc_row('app/Gizmo2.php', GIZMO, '->select()'),
          loc_row('Addons/Gizmo3.php', GIZMO, '->select()')]
    if excl:
        excl = [dict(e, line=lineno(widget_php, e.pop('_tok'))) for e in excl]
        if extra_locs:  # superseded 控制：把同一条位点并入 locations（v2 尺的做法）
            for f, ln in [(e['file'], e['line']) for e in excl]:
                gl.append({'file': f, 'line': ln, 'kind': 'read', 'scope': 'closed',
                           'sym': 'order::status', 'form': 'literal', 'guard': 'unconditional',
                           'confidence': 'high', 'provenance': 'nc-superseded'})
    spec = {'question': '', 'repo': d}
    gold = {'repoRoot': d, 'locations': gl, 'excluded': excl}
    sp = os.path.join(d, 'spec.json')
    gp = os.path.join(d, 'gold.json')
    json.dump(spec, open(sp, 'w'), ensure_ascii=False)
    json.dump(gold, open(gp, 'w'), ensure_ascii=False)
    out = run(sp, gp, ('--repo', d, '--mode', 'enum'))
    g = {t: cnt(gate_line(out, t), t) for t in GATE_TAGS['alpha']}
    others = {t: v for t, v in g.items() if v and t not in ('E8', 'E9', 'TOTAL')}
    ok = (g['E8'] == want_e8 and g['E9'] == want_e9 and not others
          and g['TOTAL'] == want_e8 + want_e9)
    print('%-24s %-8s E8=%s(需%s) E9=%s(需%s) 其余闸=%s TOTAL=%s %s'
          % (name, 'synth', g['E8'], want_e8, g['E9'], want_e9, others or '全暗', g['TOTAL'],
             'OK' if ok else '!!FAIL'))
    return 0 if ok else 1


synth_cases = [
    # E8 亮：理由称"本函数内没有 status 赋值源"，同函数 3 行外就有 $where = ['status'=>…]
    ('e8-bright', W_BRIGHT, [{'file': 'app/Widget.php', 'kind': 'open-interprocedural',
                              'reason': REASON_NO_SOURCE, '_tok': '$rows2 = $m->where'}], 1, 0),
    # E8 暗①：理由同样的断言，函数内确实无键源 → 必须不亮
    ('e8-dark-nosource', W_DARK_NONE, [{'file': 'app/Widget.php', 'kind': 'open-interprocedural',
                                        'reason': REASON_NO_SOURCE, '_tok': '$rows2 = $m->where'}], 0, 0),
    # E8 暗②：键源在 ±30 行内但属**下一个函数** → 函数边界钳制必须挡住
    ('e8-dark-otherfunc', W_DARK_OTHER, [{'file': 'app/Widget.php', 'kind': 'open-interprocedural',
                                         'reason': REASON_NO_SOURCE, '_tok': '$rows2 = $m->where'}], 0, 0),
    # E9 亮：消费行既不在 locations 也不在 excluded，同函数 $where 含 status 键、接收者可解到 Order
    ('e9-bright', W_E9, [], 0, 1),
    # E9 暗①：同一条位点被列进 excluded（理由不属于"断言无源"族）→ 不该被记成整漏
    ('e9-dark-listed', W_E9, [{'file': 'app/Widget.php', 'kind': 'wrong-table',
                               'reason': '表是 recharge_order，status 属该表自身列 → 不计入', '_tok': '$rows2 = $orderModel2->where'}], 0, 0),
    # E9 暗②：消费行不在两清单，但函数内无键源 → 下界口径下不该亮
    ('e9-dark-nokey', W_E9_DARK_KEY, [], 0, 0),
]
for name, php, excl, w8, w9 in synth_cases:
    fail += synth(name, php, excl, w8, w9)

# E8 superseded 对（golden-v2 的口径基础，roadmap §20.8）：
# 同一条"理由矛盾"位点一旦并入 locations，E8 必须不再计数——
# 否则 v2 尺的闸门 9 永远亮着，10% 阈值失去意义。
fail += synth('e8-superseded-dark', W_BRIGHT,
              [{'file': 'app/Widget.php', 'kind': 'open-interprocedural',
                'reason': REASON_NO_SOURCE, '_tok': '$rows2 = $m->where'}], 0, 0, extra_locs=True)
# 亮面对照：同样数据但不并入 locations 时必须亮（复用 e8-bright 的期望，防"恒不计数"的假修）
fail += synth('e8-superseded-bright-contrast', W_BRIGHT,
              [{'file': 'app/Widget.php', 'kind': 'open-interprocedural',
                'reason': REASON_NO_SOURCE, '_tok': '$rows2 = $m->where'}], 1, 0)
sys.exit(1 if fail else 0)
