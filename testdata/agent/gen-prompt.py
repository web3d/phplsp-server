#!/usr/bin/env python3
"""生成 A/B 答题提示词，保证「桥的用法」段永远取自 AB-PROTOCOL 当前版本。

第四轮的教训（roadmap §16.9）：带桥提示词是手抄的，抄进了当天已被作废的
「位置类查询前必须先 didOpen」。本脚本不再手抄——它把 AB-PROTOCOL 里
`## 桥的用法` 到 `## 答案契约` 之间整段原样取出，并在文件头打印该段的
来源行号与 md5，跑批前一眼可核。

用法：
  python3 testdata/agent/gen-prompt.py --spec <task-spec.json> --outdir /tmp/ab5
task-spec.json 见 SPEC_KEYS。产出：
  <outdir>/<round>-<task>-bare-<rep>.md / -bridged-<rep>.md（每 rep 一份，只差文件名）
  <outdir>/<round>-<task>-arm-prompt-diff.txt（两组逐行 diff，臂对称性的强制取证）
"""
import argparse
import difflib
import hashlib
import json
import os
import re
import sys

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
PROTOCOL = os.path.join(REPO, 'testdata/agent/AB-PROTOCOL.md')

SPEC_KEYS = {
    'round': '轮次标（进文件名）',
    'task': '任务号',
    'reps': '每臂次数',
    'repo': '仓库绝对路径（答题方可访问）',
    'stack': '一句话语料背景，如 "ThinkPHP 3.2 老项目，PHP，业务是保险订单"',
    'question': '题面原文（两组逐字相同）',
    'criteria': '判定口径段原文（两组逐字相同）',
    'workdir': '答题落盘临时目录，如 /tmp/ab5',
    'bridge_bin': '带桥组的 probe 绝对路径',
    'server_bin': '带桥组的 server 绝对路径',
    # 可选键：
    #   answer_shape —— 覆盖缺省交卷形状（逐位点卷子要带 site 键时用，见 spec-round6-wiring §2.3）
}

HEAD = '你在仓库 {repo}（{stack}）里做一次**只读**影响面排查。' \
       '这是两轮对照实验中的{arm_cn}，你的产出会被逐行打分，请严格按契约输出。'
QUESTION = '题目：{question}'
CRITERIA = '判定口径（严格执行）：{criteria}'
BARE_LIMITS = ('手段限制：只允许只读检索与阅读（grep / rg / find / sed -n / 读文件）。'
               '禁止修改仓库里的任何文件，禁止执行仓库内的脚本。'
               '禁止访问 ~/Go/phpls-go 目录、任何 phpls 二进制或语言服务'
               '——本组没有这些工具，不要尝试去找。')
BRIDGE_LIMITS = ('手段限制：只允许只读检索与阅读（grep / rg / find / sed -n / 读文件），'
                 '另外给你**一个 PHP 语言服务桥**（见下）。禁止修改仓库里的任何文件，'
                 '禁止执行仓库内的脚本。禁止访问 ~/Go/phpls-go 目录（那里有答案，看了本轮作废）。')
BRIDGE_CMD = ('额外工具（只读，别指望它全能，用不用由你决定）：\n'
              '先 `mkdir -p {workdir}`，把命令数组写进 {workdir}/cmd_{tag}.json，然后执行：\n'
              '{probe} query --root {repo} --server {server} --cache {workdir}/cache_{tag} '
              '--file {workdir}/cmd_{tag}.json')
ANSWER_RULES = ('产出要求：\n'
                '1. 答案写 {workdir}/{task}_{arm}_{rep}.json：顶层就是一个 JSON 数组，'
                '每项形如 {shape}'
                '2. 过程自报写 {workdir}/{task}_{arm}_{rep}.meta.json：'
                '{{"toolCalls":<你调用工具的总次数>,"notes":"{note}"}}\n')
# 缺省交卷形状（第三/四/五轮形态）。task-spec 可用 answer_shape 覆盖，
# 用于逐位点作答的卷子（如 T7-sheet12 要带 site 键）。
DEFAULT_SHAPE = ('{"file":"<仓库相对路径>","line":<1基行>,"why":"<一句判定依据>"}。'
                 'file 必须是仓库相对路径、line 必须 1 基、同一行只写一次。\n')
TAIL = {'bare': '最后一句回答只说：落点条数 + 你认为最可能漏的一类。不要把清单正文贴回来。',
        'bridged': '最后一句回答只说：落点条数 + 桥给你的最大收益与最大坑各一条。不要把清单正文贴回来。'}
NOTE = {'bare': '你自己认为可能漏了哪一类',
        'bridged': '桥哪些查询对你有用、哪些无用或误导'}


def bridge_section():
    text = open(PROTOCOL, encoding='utf-8').read()
    lines = text.splitlines()
    try:
        start = next(i for i, l in enumerate(lines) if l.startswith('## 桥的用法'))
        end = next(i for i in range(start + 1, len(lines)) if lines[i].startswith('## 答案契约'))
    except StopIteration:
        sys.exit('AB-PROTOCOL 里找不到「桥的用法」/「答案契约」标题，协议文件结构变了，先修脚本')
    block = '\n'.join(lines[start:end]).rstrip()
    # 段内那条 probe 绝对路径是文档里的占位形式，提示词要换成实测二进制
    block = block.replace('/tmp/phpls-probe query --root <repo绝对路径> --server /tmp/phpls-server',
                          '{probe} query --root {repo} --server {server}')
    digest = hashlib.md5(block.encode()).hexdigest()
    return block, digest, start + 1, end


def render(spec, arm, rep, block):
    fmt = dict(repo=spec['repo'], stack=spec['stack'], question=spec['question'],
               criteria=spec['criteria'], workdir=spec['workdir'],
               probe=spec['bridge_bin'], server=spec['server_bin'],
               task=spec['task'], arm=arm, rep=rep, tag='%s_%s_%d' % (spec['task'], arm, rep),
               note=NOTE[arm], shape=spec.get('answer_shape') or DEFAULT_SHAPE)
    out = [HEAD.format(arm_cn='裸跑组' if arm == 'bare' else '带桥组', **fmt), '',
           QUESTION.format(**fmt), '', CRITERIA.format(**fmt), '',
           BARE_LIMITS if arm == 'bare' else BRIDGE_LIMITS]
    if arm == 'bridged':
        # block 里有大量 JSON 字面量，不能用 str.format —— 只做显式占位替换
        filled = (block.replace('{probe}', fmt['probe'])
                       .replace('{repo}', fmt['repo'])
                       .replace('{server}', fmt['server'])
                       .replace('{cache}', fmt['workdir'] + '/cache_' + fmt['tag']))
        out += ['', BRIDGE_CMD.format(**fmt), '', filled]
    out += ['', ANSWER_RULES.format(**fmt), TAIL[arm]]
    return '\n'.join(out) + '\n'


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--spec')
    ap.add_argument('--outdir')
    ap.add_argument('--check-only', action='store_true',
                    help='只打印「桥的用法」段的来源行号与 md5，用于跨轮核对说明书是否漂移')
    args = ap.parse_args()

    block, digest, lo, hi = bridge_section()
    if args.check_only:
        print('AB-PROTOCOL.md:%d-%d  bridge-usage md5=%s  lines=%d  bytes=%d'
              % (lo, hi, digest, block.count('\n') + 1, len(block.encode())))
        return
    if not args.spec or not args.outdir:
        sys.exit('--spec 与 --outdir 必填（除非 --check-only）')

    spec = json.load(open(args.spec, encoding='utf-8'))
    missing = [k for k in SPEC_KEYS if k not in spec]
    if missing:
        sys.exit('task-spec 缺字段: %s' % missing)

    os.makedirs(args.outdir, exist_ok=True)
    for arm in ('bare', 'bridged'):
        for rep in range(1, spec['reps'] + 1):
            name = '%s-%s-%s-%d.md' % (spec['round'], spec['task'], arm, rep)
            path = os.path.join(args.outdir, name)
            open(path, 'w', encoding='utf-8').write(render(spec, arm, rep, block))
            print('wrote', path)

    b = render(spec, 'bare', 1, block)
    g = render(spec, 'bridged', 1, block)
    diff = ''.join(difflib.unified_diff(b.splitlines(True), g.splitlines(True),
                                        fromfile='bare', tofile='bridged'))
    dpath = os.path.join(args.outdir, '%s-%s-arm-prompt-diff.txt' % (spec['round'], spec['task']))
    open(dpath, 'w', encoding='utf-8').write(diff)
    added = sum(1 for l in diff.splitlines() if l.startswith('+') and not l.startswith('+++'))
    removed = sum(1 for l in diff.splitlines() if l.startswith('-') and not l.startswith('---'))
    print('wrote %s  (+%d/-%d)' % (dpath, added, removed))
    print('bridge-usage 取自 AB-PROTOCOL.md:%d-%d md5=%s' % (lo, hi, digest))
    # 题目/口径/契约段的对称性由 render() 结构保证（两组共用同一批模板串），这里只复核题面确实同源
    for marker in ('题目：', '判定口径（严格执行）：'):
        assert marker in b and marker in g, marker
    q_b = re.search(r'^题目：(.*)$', b, re.M).group(1)
    q_g = re.search(r'^题目：(.*)$', g, re.M).group(1)
    if q_b != q_g:
        sys.exit('两组题面不一致，本轮作废')
    print('arm-symmetry: 题目/口径段同源 ✓')


if __name__ == '__main__':
    main()
