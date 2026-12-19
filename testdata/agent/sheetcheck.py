#!/usr/bin/env python3
"""出卷硬闸通用复核器（主控侧，不采信出卷方脚本）。

用法：
  sheetcheck.py --spec <spec.json> --gold <gold.json> [--answer <gate8.json>] [--probe <phpls-probe>]
                [--tol 2] [--kinds definition] [--scope closed]
                [--mode auto|locate|enum] [--firstparty Application,Module,Addons]
                [--exclude vendor,ThinkPHP] [--column status]

题面位点从 spec['question'] 里形如 `- path/to/file.php:157 — `原文`` 的行解析。
金标行取 gold['locations']，需带 file/line（+ 可选 site_file/site_line/kind/scope/line_text/stmt）。

定位型（--mode locate，默认）六道闸：
  G1 位点文件与落点文件存在
  G2 题面行原文 == 语料该行（逐字，去首尾空白）
  G3 落点行确实是方法声明行（含修饰符前缀；python 正则，不用 grep -E）
  G4 宿主类不送分：位点所属类自己不得声明该同名方法（按类作用域，非文件级）
  G5 金标自洽：每题一簇 ⇒ 落点行互异；金标 site_* 必须出现在题面位点集内
  G6 零泄漏：落点全路径 / basename（按路径成分边界）/ 行号（同行含 basename 才算）不得出现在题面

列举/规模轴（--mode enum，AB-PROTOCOL 第 16 条）九道闸 E1–E9：题面不点位点，只审金标自身
  （落点在语料内 / line_text 前缀一致 / 落点真是 SQL 消费行 / op 自洽 / 闭集边界 / 题面不泄漏行数计数 /
   goldStats 影子与本体对账 + 簇与集中度 /
   E8 excluded[] 的"无赋值源"类理由与语料对账（同函数 ±30 行、消费变量←赋值链上存在 'col' 键 ⇒ 矛盾，
     计入 TOTAL；仅字面命中而链不成立的记 SUSPECTED 不计数）/
   E9 两清单均未提及的候选位点（动词行 + 同函数内引号键链 + 接收者可解析到 --table 类，
     只报 count+sample，是**下界**，计入 TOTAL）。
  （可选）闸门 8：--answer 给定时用 probe score 复算确定性脚本的 recall/precision
"""
import argparse, json, os, re, subprocess, sys, collections

SITE = re.compile(r'^-\s+(\S+?):(\d+)\s+[—-]\s+`(.*)`\s*$')
FUNC = re.compile(r'^\s*(?:(?:public|protected|private|static|abstract|final)\s+)*function\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(')
CLS = re.compile(r'^\s*(?:(?:abstract|final)\s+)?class\s+([A-Za-z_][A-Za-z0-9_]*)')
# enum 轴（SQL 消费位点）用词表：AB-PROTOCOL 第 16 条 E3/E4
ORM_READ = re.compile(r'->\s*(where|wherein|whereor|whereequal|wherebetween|having|join|field|fieldname|select|find|findall|findpage|count|sum|avg|max|min|getfield|query|order|limit|group)\s*\(', re.I)
ORM_WRITE = re.compile(r'->\s*(save|data|setfield|savefield|add|addall|update|delete|execute)\s*\(', re.I)
RAWSQL = re.compile(r'\b(select|insert\s+into|update|delete\s+from|replace\s+into)\b', re.I)
COMMENT = re.compile(r'^\s*(//|#|\*|/\*)')



def php_files(repo):
    out = []
    for root, dirs, fs in os.walk(repo):
        dirs[:] = [d for d in dirs if d not in ('.git',)]
        for fn in fs:
            if fn.endswith('.php'):
                out.append(os.path.relpath(os.path.join(root, fn), repo))
    return out


def clusters_per_file(rows, tol):
    """同文件内行距 ≤tol 的传递闭包簇数（第 10 条在 enum 轴的口径）。"""
    byfile = collections.defaultdict(list)
    for r in rows:
        byfile[r['file']].append(int(r['line']))
    n = 0
    for ls in byfile.values():
        ls.sort()
        n += 1
        for a, b in zip(ls, ls[1:]):
            if b - a > tol:
                n += 1
    return n, byfile


# ---- E8/E9（excluded 理由对账 + 双清单皆无的候选位点）词表，口径见 AB-PROTOCOL 第 16 条增补 ----
# 理由里"断言无赋值源"的措辞族（gold-differential-r8.md §5 指出的模板句族）
EXCL_ASSERT = re.compile(r'没有[^。；;]{0,20}赋值源|无[^。；;]{0,20}赋值源|未在本函数内|没有任何[^。；;]{0,14}写入')
# 只有真正吃数组变量的动词才算消费位点：find($row['id']) 这种下标表达式不算
KVERB = re.compile(r'->\s*(?:where|save|data|update|add|insert)\s*\(\s*(\$\w+)\s*[,)]', re.I)
READQ = re.compile(r'->\s*(?:find|findall|select|count|getfield|sum|avg|max|min)\s*\(', re.I)


def key_re(column):
    # 'col' => / "col" => / `col` 后接 = / in / like（含 $var['col'] = 索引写入形）
    return re.compile(r"['\"`]%s['\"`]\s*\]?\s*(?:=>|=(?![=>])|\bin\b|\blike\b)" % re.escape(column), re.I)


def assign_re(v):
    return re.compile(r"(?<![\w>:])\$%s(?:\[[^\]]*\])?\s*=[^=>]" % re.escape(v))


def stmt_rhs(body, i, cap=40):
    """从行 i 起的赋值/语句文本（跨行直到 ';'，cap 行封顶）。"""
    lines = body
    j = i
    txt = lines[i - 1]
    while ';' not in txt and j < len(lines) and j - i < cap:
        j += 1
        txt += '\n' + lines[j - 1]
    return txt


def func_scope(lines, ln):
    """位点 ln 所属函数：最后一个 ≤ln 的 function 声明行 ~ 下一个 function 声明行-1。"""
    start = 1
    for i, l in enumerate(lines[:ln], 1):
        if FUNC.match(l):
            start = i
    end = len(lines)
    for i in range(start + 1, len(lines) + 1):
        if FUNC.match(lines[i - 1]):
            end = i - 1
            break
    return start, end


def source_chain(lines, v, fstart, upto, key, depth=0):
    """$v 在本函数内、≤upto 行的最近赋值链（深度≤2：array_merge/生成器入参穿透）上是否存在
    引号列键。返回 (赋值行, 证据键行, 形态) 或 (0,0,None)。"""
    for i in range(upto, fstart - 1, -1):
        l = lines[i - 1]
        if COMMENT.match(l) or ('$' + v) not in l:
            continue
        if not assign_re(v).search(l):
            continue
        txt = stmt_rhs(lines, i)
        m = key.search(txt)
        if m:
            kl = i + txt[:m.start()].count('\n')
            return i, kl, ('rowread' if READQ.search(txt) else 'assign')
        if depth < 2:
            for mm in re.finditer(r'(?:->|::)\s*\w+\s*\(([^)]*)\)|array_merge\s*\(([^)]*)\)', txt):
                args = mm.group(1) or mm.group(2) or ''
                for av in re.findall(r'\$(\w+)', args):
                    if av == v:
                        continue
                    r = source_chain(lines, av, fstart, i - 1, key, depth + 1)
                    if r[1]:
                        return r[0], r[1], 'via$' + av
    return 0, 0, None


E9_RCVR = re.compile(r'(?:\(\s*new\s+\w+\s*\)|\$this|\$\w+)')
E9_NEW = re.compile(r'(?:new\s+\\?([A-Za-z_\w\\]*)|D\(\s*[\'"]([A-Za-z_\w/\\]*))')


def e9_table_ok(lines, rel, ln, table):
    """E9 的廉价表归属：消费语句块首行的接收者必须可解析；$this 退化为文件名含表名。
    解析不到 ⇒ 弃候选（下界性质，宁可漏报不误报）。"""
    k = ln
    while k - 1 > 0 and k > ln - 8:
        prev = lines[k - 2].rstrip()
        if lines[k - 1].strip().startswith('->') and not prev.endswith(';'):
            k -= 1
        else:
            break
    first = lines[k - 1]
    eq = re.search(r'=(?!=|>)\s*(.+)', first)
    m = E9_RCVR.search(eq.group(1) if eq else first)
    if not m:
        return False
    rc = m.group(0)
    if rc == '$this':
        # 文件名 stem 必须恰为表名（Order.php ✓，RechargeOrder.php ✗——那是另一张表）
        return bool(table) and os.path.basename(rel)[:-4].lower() == table.lower()
    nm = re.search(r'new\s*\W*([A-Za-z_\w\\]*)', rc)
    if nm:
        return nm.group(1).replace('\\', '/').split('/')[-1].lower() == table.lower()
    for i in range(k - 1, max(0, k - 25), -1):  # 变量接收者：向上找 new X / D('X')
        s = lines[i - 1] if 0 < i <= len(lines) else ''
        if re.search(re.escape(rc) + r'\s*=', s):
            n = E9_NEW.search(s)
            if n:
                cand = (n.group(1) or n.group(2) or '').replace('/', '\\').split('\\')[-1].lower()
                return cand == table.lower()
            return False
    return False


def e8_reason_audit(excl, body, column, locations=None, tol=2):
    """E8：excluded[] 断言"无赋值源"的理由 vs 语料同函数 ±30 行。

    superseded 识别（用户裁定 D1/D2 后补，roadmap §20.8）：v2 尺按审计链**保留 excluded 原文**，
    同时把该行并入 locations ⇒ 这条矛盾已被吸收，不能再当"尺仍有错"计数。
    判据：该 excluded 行与任一 locations 行同文件且行距 ≤tol ⇒ 记 superseded 不计数。
    不做这件事，v2 尺的 E8 会永远亮着（实测 26 条），闸门 9 的 10% 阈值就失去意义。
    """
    key = key_re(column)
    locs = [(L.get('file'), int(L.get('line', 0))) for L in (locations or [])]
    conf, susp, sup = [], [], []
    for x in excl or []:
        if not EXCL_ASSERT.search(x.get('reason') or ''):
            continue
        rel, ln = x.get('file'), int(x.get('line', 0))
        if any(f == rel and abs(l - ln) <= tol for f, l in locs):
            sup.append((rel, ln))
            continue
        b = body.get(rel) or []
        if not (0 < ln <= len(b)):
            continue
        fs, fe = func_scope(b, ln)
        lo, hi = max(fs, ln - 30), min(fe, ln + 30)
        raw = next((i for i in range(lo, hi + 1)
                    if not COMMENT.match(b[i - 1]) and key.search(b[i - 1])), 0)
        if not raw:
            continue
        ev = None
        for v in (m.group(1).lstrip('$') for m in KVERB.finditer(b[ln - 1])):
            al, kl, how = source_chain(b, v, fs, ln, key)
            if kl:
                ev = (v, al, kl, how)
                break
        (conf if ev else susp).append((rel, ln, raw, ev))
    return conf, susp, sup


def e9_absent_audit(gl, excl, body, column, firstparty, exclude, tol, table):
    """E9：语料内"动词行+同函数键源链+表归属可解"却在 locations[]/excluded[] 双清单皆无的候选行。
    只覆盖函数内一跳/两跳链，rawsql/跨文件/参数透传都不看 ⇒ 下界。"""
    key = key_re(column)
    byfile = collections.defaultdict(list)
    for r in gl:
        byfile[r.get('file')].append(int(r.get('line', 0)))
    exset = {(x.get('file'), int(x.get('line', 0))) for x in (excl or [])}
    out = []
    for rel in sorted(body):
        top = rel.split('/')[0]
        if any(rel == e or rel.startswith(e.rstrip('/') + '/') for e in exclude):
            continue
        if '/' in rel and firstparty and top not in firstparty:
            continue
        b = body[rel]
        fs_ = 1
        for ln in range(1, len(b) + 1):
            l = b[ln - 1]
            if FUNC.match(l):
                fs_ = ln
            if COMMENT.match(l):
                continue
            vs = [m.group(1).lstrip('$') for m in KVERB.finditer(l)]
            if not vs:
                continue
            if any(abs(ln - k) <= tol for k in byfile.get(rel, ())) or (rel, ln) in exset:
                continue
            if not e9_table_ok(b, rel, ln, table):
                continue
            for v in vs:
                al, kl, how = source_chain(b, v, fs_, ln, key)
                if kl:
                    out.append((rel, ln, v, kl, how))
                    break
    return out


def enum_check(gl, body, qtext, gold, spec, tol, firstparty, exclude, column, table):
    """AB-PROTOCOL 第 16 条：列举/规模轴只审金标自身的 E1–E9。"""
    e1 = []
    for r in gl:
        rel, ln = r.get('file'), int(r.get('line', 0))
        if rel not in body:
            e1.append(('nofile', rel))
        elif not (1 <= ln <= len(body[rel])):
            e1.append(('oob', rel, ln, len(body[rel])))
    print('E1 file missing / line out of bounds: %d %s' % (len(e1), e1[:3]))

    e2 = []
    for r in gl:
        lt = (r.get('line_text') or '').strip()
        if not lt:
            continue
        b = body.get(r['file'], [])
        ln = int(r['line'])
        if not (0 < ln <= len(b)):
            continue  # 缺文件/越界归 E1 管：一条坏行只点亮一闸，别把下游闸一起染红
        cur = b[ln - 1].strip()
        # 金标 line_text 有 240 字符（按字节切，CJK 会让解码后短于 240）的截断件，
        # 故"逐字 或 是语料该行前缀"都算一致；真正的错行文本两条都不满足。
        ok = cur == lt or cur.startswith(lt)
        if not ok:
            e2.append((r['file'], ln, lt[:36], cur[:36]))
    print('E2 line_text mismatch (prefix-tolerant): %d %s' % (len(e2), e2[:3]))

    e3 = []
    for r in gl:
        b = body.get(r['file'], [])
        ln = int(r['line'])
        if not (0 < ln <= len(b)):
            continue
        txt = b[ln - 1]
        if COMMENT.match(txt):
            e3.append(('comment', r['file'], ln))
            continue
        sw = r.get('stmt') or [ln, ln]
        win = '\n'.join(b[max(sw[0], 1) - 1:min(sw[1], len(b))])
        has_col = column.lower() in txt.lower()
        if ORM_READ.search(txt) or ORM_WRITE.search(txt):
            continue
        if RAWSQL.search(txt) and has_col:
            continue
        if (ORM_READ.search(win) or ORM_WRITE.search(win)) and has_col:
            continue
        e3.append(('noconsumer', r['file'], ln, txt.strip()[:48]))
    print('E3 landing line not a SQL consumer: %d %s' % (len(e3), e3[:3]))

    e4 = []
    for r in gl:
        b = body.get(r['file'], [])
        ln = int(r['line'])
        if not (0 < ln <= len(b)):
            continue
        txt = b[ln - 1]
        sw = r.get('stmt') or [ln, ln]
        win = '\n'.join(b[max(sw[0], 1) - 1:min(sw[1], len(b))])
        kind = r.get('kind') or r.get('op')
        if kind == 'write' and not (ORM_WRITE.search(txt) or ORM_WRITE.search(win)):
            e4.append(('write-no-writeverb', r['file'], ln))
        elif kind == 'read' and ORM_WRITE.search(txt) and not ORM_READ.search(txt):
            e4.append(('read-only-writeverb', r['file'], ln, txt.strip()[:44]))
    print('E4 kind/op inconsistent with statement role: %d %s' % (len(e4), e4[:3]))

    e5 = []
    for r in gl:
        rel = (r.get('file') or '').replace('\\', '/')
        top = rel.split('/')[0] if '/' in rel else ''
        if any(rel == x or rel.startswith(x.rstrip('/') + '/') for x in exclude):
            e5.append(('excluded-dir', rel))
        elif '/' in rel and firstparty and top not in firstparty:
            e5.append(('outside-firstparty', rel))
    print('E5 closed-set violation: %d %s' % (len(e5), e5[:3]))

    e6 = []
    for r in gl:
        bn = os.path.basename(r.get('file', ''))
        for line in qtext.splitlines():
            if bn and re.search(r'(?:^|[\s/(,`])' + re.escape(bn) + r'(?:$|[\s,):`])', line):
                e6.append(('basename', bn, line.strip()[:56]))
            if re.search(r'(?<![\d:])' + str(r['line']) + r'(?!\d)', line) and bn in line:
                e6.append(('line#', str(r['line']), line.strip()[:56]))
    counts = {
        'goldRows': len(gl),
        'read': sum(1 for r in gl if r.get('kind') == 'read'),
        'write': sum(1 for r in gl if r.get('kind') == 'write'),
        'files': len({r['file'] for r in gl}),
    }
    for name, v in counts.items():
        if v > 1 and re.search(r'(?<![\d.])%d(?![\d.])' % v, qtext):
            e6.append(('count-leak:%s=%d' % (name, v), '', ''))
    print('E6 LEAKS (basename / line# / 金标计数): %d %s' % (len(e6), e6[:4]))

    e7 = []
    ncl, byfile = clusters_per_file(gl, tol)
    for f, ls in byfile.items():
        s = sorted(ls)
        for a, b in zip(s, s[1:]):
            if b - a <= tol:
                e7.append(('dup-cluster', f, a, b))
    for f, ls in sorted(byfile.items(), key=lambda kv: -len(kv[1])):
        if len(ls) * 3 > len(gl):
            e7.append(('file-share>1/3', f, len(ls)))
            break
    gs = spec.get('goldStats') or gold.get('goldStats') or {}
    kindc = collections.Counter(r.get('kind') for r in gl)
    excl = gold.get('excluded') or []
    recompute = {
        'goldRows': len(gl),
        'goldClusters': ncl,
        'files': len(byfile),
        'read': kindc.get('read', 0),
        'write': kindc.get('write', 0),
        'excludedRows': len(excl),
        'interproceduralExcluded': sum(1 for x in excl if (x or {}).get('kind') == 'open-interprocedural'),
        'grepInvisibleLandingLines': sum(
            1 for r in gl
            if 0 < int(r['line']) <= len(body.get(r['file'], []))
            and column.lower() not in body[r['file']][int(r['line']) - 1].lower()),
    }
    for k, v in recompute.items():
        if k in gs and gs[k] != v:
            e7.append(('goldStats.%s' % k, gs[k], v))
    print('E7 dup-cluster / share / goldStats 对账: %d %s' % (len(e7), e7[:5]))

    e8c, e8s, e8sup = e8_reason_audit(gold.get('excluded'), body, column, gold.get('locations'))
    print('E8 excluded-reason contradicted by corpus (CONFIRMED, counted): %d' % len(e8c))
    for rel, ln, raw, ev in e8c:
        print('   E8 %s:%d reason-asserts-no-source; $%s source key@%d (%s), raw-hit@%d'
              % (rel, ln, ev[0], ev[2], ev[3], raw))
    print('E8 SUSPECTED (raw hit only, chain not established; NOT counted): %d %s'
          % (len(e8s), [(x[0], x[1]) for x in e8s[:3]]))

    e9 = e9_absent_audit(gl, gold.get('excluded'), body, column, firstparty, exclude, tol, table)
    print('E9 corpus-verifiable rows in NEITHER locations[] nor excluded[]: %d '
          '(LOWER BOUND — only verb-line + in-function quoted-key chain + resolvable %s receiver; NOT exhaustive)'
          % (len(e9), table))
    for rel, ln, v, kl, how in e9[:15]:
        print('   E9 %s:%d consumes $%s, key@%d (%s)' % (rel, ln, v, kl, how))
    if len(e9) > 15:
        print('   E9 ... %d more' % (len(e9) - 15))
    return sum(len(x) for x in (e1, e2, e3, e4, e5, e6, e7)) + len(e8c) + len(e9), e7


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--spec', required=True)
    ap.add_argument('--gold', required=True)
    ap.add_argument('--repo')
    ap.add_argument('--answer')
    ap.add_argument('--probe')
    ap.add_argument('--tol', default='2')
    ap.add_argument('--kinds', default='definition')
    ap.add_argument('--scope', default='closed')
    ap.add_argument('--mode', default='auto', choices=['auto', 'locate', 'enum'])
    ap.add_argument('--firstparty', default='Application,Module,Addons')
    ap.add_argument('--exclude', default='vendor,ThinkPHP')
    ap.add_argument('--column', default='status')
    ap.add_argument('--table', default='order', help='E9 接收者归属核对的表/类名（enum 轴）')
    a = ap.parse_args()
    tol = int(a.tol)

    spec = json.load(open(a.spec))
    gold = json.load(open(a.gold))
    repo = a.repo or spec.get('repo') or gold.get('repoRoot')
    qtext = spec.get('question') or ''
    sites = []
    for line in qtext.splitlines():
        m = SITE.match(line.strip())
        if m:
            sites.append((m.group(1), int(m.group(2)), m.group(3)))
    rels = php_files(repo)
    body = {}
    for rel in rels:
        try:
            body[rel] = open(os.path.join(repo, rel), errors='replace').read().splitlines()
        except Exception:
            body[rel] = []
    # 类作用域索引：file -> [(cls, start_line)]，用于取位点所属类
    cls_at = {}
    for rel, lines in body.items():
        cls_at[rel] = [(CLS.match(l).group(1), i) for i, l in enumerate(lines, 1) if CLS.match(l)]

    print('repo=%s php_files=%d' % (repo, len(rels)))
    print('sites parsed from question: %d' % len(sites))
    gl = gold.get('locations') or []
    print('gold locations: %d  excluded: %d' % (len(gl), len(gold.get('excluded') or [])))

    mode = a.mode
    if mode == 'auto':
        mode = 'enum' if (not sites and gl) else 'locate'
    if mode == 'enum':
        bad_e, _ = enum_check(gl, body, qtext, gold, spec, tol,
                             [x for x in a.firstparty.split(',') if x],
                             [x for x in a.exclude.split(',') if x], a.column, a.table)
        print('MODE: enum（列举/规模轴，AB-PROTOCOL 第 16 条）')
        print('TOTAL VIOLATIONS: %d' % bad_e)
        sys.exit(1 if bad_e else 0)

    g1 = [s for s in sites if s[0] not in body] + \
         [r['file'] for r in gl if r.get('file') and r['file'] not in body]
    print('G1 missing files: %d %s' % (len(g1), g1[:4]))

    g2 = []
    for rel, ln, txt in sites:
        b = body.get(rel, [])
        if ln - 1 >= len(b) or txt.strip() != b[ln - 1].strip():
            g2.append((rel, ln, txt[:40], (b[ln - 1].strip()[:40] if ln - 1 < len(b) else '<EOF>')))
    print('G2 site line text mismatch: %d %s' % (len(g2), g2[:3]))

    g3 = []
    for r in gl:
        b = body.get(r.get('file'), [])
        ln = int(r.get('line', 0))
        fm = FUNC.match(b[ln - 1]) if 0 < ln <= len(b) else None
        if not fm:
            g3.append((r.get('file'), ln, (b[ln - 1][:40] if 0 < ln <= len(b) else '<range>')))
    print('G3 landing line does not declare method: %d %s' % (len(g3), g3[:3]))

    g4 = []
    # 题头声明的目标方法优先（如 "Q8（method `unicode_decode`，4 个位点）"）：
    # 位点行里可能有别的 ->m( 调用，拿行正则第一个匹配当目标会误判（2026-12-18 主控自己踩过）。
    target_by_site = {}
    for blk in re.split(r'\n(?=Q\d+)', qtext):
        mh = re.search(r'（\s*method\s+`([A-Za-z_]\w*)`', blk) or re.search(r'\(\s*method\s+`([A-Za-z_]\w*)`', blk)
        if not mh:
            continue
        for line in blk.splitlines():
            ms = SITE.match(line.strip())
            if ms:
                target_by_site[(ms.group(1), int(ms.group(2)))] = mh.group(1)
    for rel, ln, txt in sites:
        m = re.search(r'->\s*([A-Za-z_]\w*)\s*\(', txt)
        meth = target_by_site.get((rel, ln)) or (m.group(1) if m else None)
        if not meth:
            continue
        meth = meth.lower()
        host = None
        for (c, start) in cls_at.get(rel, []):
            if start <= ln:
                host = c
        own = []
        for i, l in enumerate(body.get(rel, []), 1):
            c = CLS.match(l)
            if c and c.group(1) == host:
                for l2 in body[rel][i:]:
                    if CLS.match(l2):
                        break
                    f2 = FUNC.match(l2)
                    if f2:
                        own.append(f2.group(1).lower())
                break
        if host and meth in own:
            g4.append((rel, ln, host, meth))
    print('G4 host class self-declares same method: %d %s  (题头给出目标方法的位点: %d/%d)'
          % (len(g4), g4[:3], len(target_by_site), len(sites)))

    lands = [(r['file'], r['line']) for r in gl]
    dup = [k for k, c in collections.Counter(lands).items() if c > 1]
    sset = {(s[0], s[1]) for s in sites}
    gsite = [(r.get('site_file'), r.get('site_line')) for r in gl
             if r.get('site_file') and (r['site_file'], int(r['site_line'])) not in sset]
    print('G5 duplicate landing rows: %d %s | gold sites absent from question: %d %s'
          % (len(dup), dup[:3], len(gsite), gsite[:3]))

    leaks = []
    for r in gl:
        bn = os.path.basename(r.get('file', ''))
        for line in qtext.splitlines():
            if r.get('file') and r['file'] in line:
                leaks.append(('fullpath', r['file'], line.strip()[:60]))
            if bn and re.search(r'(?:^|[\s/(,`])' + re.escape(bn) + r'(?:$|[\s,):`])', line):
                leaks.append(('basename', bn, line.strip()[:60]))
            if re.search(r'(?<![\d:])' + str(r['line']) + r'(?!\d)', line) and bn in line:
                leaks.append(('line#', str(r['line']), line.strip()[:60]))
    print('G6 STRICT LEAKS: %d %s' % (len(leaks), leaks[:4]))

    bad = sum(len(x) for x in (g1, g2, g3, g4, dup, gsite, leaks))
    print('TOTAL VIOLATIONS: %d' % bad)

    if a.answer:
        if not a.probe:
            print('--answer 需要 --probe'); sys.exit(2)
        cmd = [a.probe, 'score', '-gold', a.gold, '-actual', a.answer, '-tol', a.tol,
               '-kinds', a.kinds, '-scope', a.scope]
        print('\n$ ' + ' '.join(cmd))
        p = subprocess.run(cmd, capture_output=True, text=True)
        print(p.stdout.strip() or p.stderr.strip())
        try:
            j = json.loads(p.stdout.strip().splitlines()[-1])
            rc, pr = j.get('recall'), j.get('precision')
            verdict = 'AXIS VOID (脚本可复现)' if (rc is not None and pr is not None and max(rc, pr) > 0.7) else 'PASS 可申请真实会话'
            print('GATE8: recall=%s precision=%s ⇒ %s' % (rc, pr, verdict))
        except Exception as e:
            print('GATE8 parse failed: %s' % e)
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
