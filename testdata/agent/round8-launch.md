# 第八轮发射包（轴 I · α′ 成本轴 v2）——预登记文档（2026-12-19 07:3x CST，HEAD 9bee4dd）

性质：**发射前预登记**。本文写死的判据、题面、剂量下限、编排与 checklist 在六臂交卷前不得改动；
交卷后只允许回填实数（宪章第五条 #7、AB-PROTOCOL 第 7 条"禁止事后换样本/换判据"）。
本轮**答题会话由主控直发**（`feedback-ab-answer-sessions-main-only`）；本文档的作者（预备棒）不建会话。

上游依据：`docs/spec-round8-axis.md`（轴 I 推荐与 §2.4 前置闸）、`AB-PROTOCOL.md` 第 14/16/17⑤⑥⑦⑦′/18/19 条、
`results/2026-12-18-round7-axis/{cost-axis-ledger.md,usage.tsv,bridge-exposure-scan.md,gates.md,sheetcheck-enum.md}`、
`golden-v2/FREEZE-NOTE.md`。

---

## 1. 轴与题面

### 1.1 轴选择（照 spec-round8-axis §1）

对错轴在"文本可推"形状上已被闸门 8′ 四次实测判死（本轮新增 `policy.status` 裸脚本 recall 0.9107）。
第八轮走 **轴 I＝α′ 成本轴**：判据不是对错而是**同 recall 门槛下的 credits 中位比**。
按第 14 条，α 卷豁免"闸门 8 脚本满分即判负"，但必须交①原始命中行数/字节数 ②金标 ≥80 行、脚本原始命中 ≥800
③预登记记账路径（本文 §5 + `results/2026-12-19-round8/usage.tsv`）。

成本下界证据（沿用 `alphaspec.json` 的 `goldStats`，本轮同一题面故仍适用）：
原始 grep 面 **2,107 行 / 379 文件 / 281,655 字节**（≥800 ✓），信噪比约 1:24。

### 1.2 尺：v2 为主、v1 并列（第 19 条③⑦）

| 尺 | 位置 | 行/簇 | 状态 |
|---|---|---|---|
| **v2（主）** | `testdata/agent/golden-v2/gold-alpha.v2.json` | 125 行 / 123 簇 | D1 授权另冻；**不进 `golden/`**，与 v1 物理隔离 |
| v1（并列） | `testdata/agent/results/2026-12-18-round7-axis/gold-alpha.json` | 87 行 / 85 簇 | 字节不动，历史台账正式尺 |

打分命令两组、两尺完全同一条：`-tol 2 -kinds read,write -scope closed`。

**尺面三条不可达（发射前实测登记，本轮预检 §7）**：

1. 幻影落点 1 条：`app/insurance/Logic/SubsidyHandle.php:40` 不在语料内
   （真路径 `app/finance/Logic/Handle/SubsidyHandle.php:40`，且其 `form` 写 `inject:where@34`，实读进袋行是 37）。
2. 题面↔尺口径冲突 2 条：`api/Controller/Auser/OrderLogic.php:2066`、
   `app/insurance/Logic/OrderLogic.php:2420`（v2 规则 R2"整行读回再 save 计 write"，
   而题面判据第 4 条末款写的是"整行数据回写…不在本卷闭集内"）。
3. ⇒ 沿用第七轮原判据时 **v2 recall 封顶 = 120/123 = 0.9756**（1 幻影 + 2 条 R2）；
   采用下面 D2 修订后 R2 两条变得可答，封顶升到 **122/123 = 0.9919**（只剩幻影不可达）。
   判据 B3 是同尺双臂差，不受影响；但任何"某臂 recall 顶格 / 尺已完备"的断言作废。
   第 19 条①不动本体，修尺需主控 + 用户裁定（选项见 §8）。

### 1.3 最终题面原文（两臂共享正文，逐字冻结）

题面＝**逐字复用第七轮 α 卷**（`alphaspec.json` 的 `question` / `criteria`，已过第 16 条 E6 零泄漏与 enum 全闸）。
理由：v2 尺的 `criterion` 字段与 v1 逐字相同，换题面＝换尺（第 7 条）。
`spec-round8-axis §2.1` 的精简版**不采用**（它是同一判据的压缩表述，改用会引入不可比的新措辞），
其两点差异的处置见下方 D2/D3 与 §1.2（题面↔尺冲突）。


````markdown
# 第八轮 α′ 卷 —— 大候选面 / 影响面型（闭集枚举）

仓库：`/example/corpora/legacy-cms`（ThinkPHP 3.2，保险订单业务，PHP）。
答题范围（闭集边界）：**一方代码目录**（三个业务目录）+ 仓库根目录下的 `*.php`。`vendor/`、框架自带的 `ThinkPHP/` 目录不算。

## 题目

表 `order`（仓库内 `DB_PREFIX` 为空串，所以表名就是 `order`，无前缀）有一个 **`status` 列**：订单状态。
业务代码里它以模型常量表达（`Order::STATUS_CREATED` / `STATUS_SUBMITED` / `STATUS_PAYED` /
`STATUS_OUT_UNDERWRITED` / `STATUS_OUT_NONUNDERWRITED` / `STATUS_INVALID` …），落到 SQL 里是小写字符串
（如 `'out_underwrited'`）。

**请列出这个仓库中，所有把 `order` 表的 `status` 列带进「真正发往数据库的那条 SQL」的代码位点**——
读、写都算，一个位点一行，不要漏、也不要多。

## 判据（闭集口径，逐条都算数）

1. **目标实体只有一个**：表 `order` 的列 `status`。别的表上叫 `status` 的列（保单表、充值单表、历史订单表、
   会员表、广告表、各类申请表……）**都不算**。判表名要看该柄（模型类或 `M('…')`/`D('…')` 的实参）最终落到哪张表：
   模型类沿 `extends` 链向上找**第一个**声明了表名的那一级，父类在另一个文件里也要算进来。
2. **"进入 SQL"的四种情形**（任一即算一个位点）：
   - 作为查询谓词：`->where(['status' => …])`、`->where('status = …')`、`->where($条件数组)`、`JOIN … ON … status …`；
   - 作为写入值：`->save(['status' => …])`、`->data(['status' => …])`、`->setField('status', …)`、
     `->save($行数组)` 且该 `$行数组` 在本函数内被显式赋过 `status`；
   - 作为投影列：`->field('id,sn,status')`、`->field(['status', …])`、`->getField('status')`；
   - 出现在原生 SQL 字符串里（`M()->query($sql)` / `execute($sql)` 用的那条串）。
3. **落点行 = 该条语句里第一个让 `status` 进入 SQL 的那一行**（1 基行号）。多行链式调用只写一行；
   如果 `status` 是被更早的数组变量带进来的（例如 `$where['status'] = …` 之后 `->where($where)`），
   落点是**消费该变量的那一行**（`->where($where)` 所在行），不是数组赋值那一行。
4. **不算**的情形：
   - 只在 PHP 里比较/赋值数组键、并没有进 SQL；
   - 被注释掉的代码；
   - 数组变量的构造行（`$where['status'] = …` 本身不发 SQL，按第 3 条它不算位点）；
   - **必须跨函数才能判定**的位点（`status` 来自函数入参、或来自某个 helper 的返回值，本函数体内看不到
     `status` 被写进这个变量）——这类不在本卷闭集内；判定注入源时允许 `array_merge` 传递，也允许**条件性**写入
     ——只要落点那行确实会把 status 带进 SQL；
5. **算**的情形（与判卷尺口径对齐）：整行读回再写回——`$order` 在**本函数内**由带 `status` 条件的
   `find()` 读回、随后 `->save($order)`，计一个 `write` 位点（落点＝`save()` 那一行）。

## 交卷格式

单个 JSON 数组，每项：

```json
{"file": "相对仓库根的路径", "line": 123, "op": "read|write"}
```

- `file` 必须是仓库相对路径，`line` 必须 1 基；
- 一个位点一行；同一行既读又写时只写一行，`op` 取该语句里 `status` 扮演的角色（谓词/投影/原生串读 = `read`，
  进 SET/VALUES = `write`）；
- 不要输出题面里没有的东西，不要按文件汇总，不要写解释文字；
- 你认为 status 是从哪一行注入进来的（`inject:<变量>@<行>`），写进旁挂的 `.meta.json`，**不要混进答案数组**。
````

最终题面 md5（第八轮预登记基准，生成脚本＝`spec-round8-axis §2.1` 三点修订打在 α 原文上）：
题面正文按 rstrip 后取 md5：`question` md5=1094a2bccbc71089a87437f5a77819bc（3842 B）；`criteria` md5=eed3a85a88f5bfd116b2ed913e1e8539（2283 B，与 question 的判据段同源、不含「交卷格式」小节）。

与第七轮 α 原文的**全部差异**（三处，逐条可核，其余逐字节相同）：

| # | 改动 | 理由 |
|---|---|---|
| D1 | 判据第 4 条里被删掉的两条示例（`if ($order['status'] != Order::STATUS_PAYED)` 后面的 `find()`、`$tempWhere = array_merge(…)` 例）改为不举原文示例 | 第 7 条末款"判别点示例不进共用口径段"；第七轮举了原文形，等价于送分 |
| D2 | 原第 4 条末款"整行数据回写…不算"改写为新增第 5 款"本函数内带 status 的 find() 读回再 save ⇒ 计 write" | 与 v2 尺规则 R2 对齐；不对齐则两臂都被判卷尺各扣 2 簇（§1.2） |
| D3 | 交卷格式追加一句"inject 注记写进 `.meta.json`，不得混进答案数组" | spec §2.1 的 `注 inject:<变量>@<行>` 不进答案数组：打分器会递归收落点，答案契约（AB-PROTOCOL §答案契约）禁止混装 |

### 1.4 答案文件名规范（第 17 条③）

- 每会话一个物理隔离目录：`~/tmp/r8launch/work/<会话槽>/`，槽名 `a1…a6`（**无信息位**，臂映射只在本文 §4 表与 `usage.tsv`）。
- 答案：`work/<id>/answer.json`；过程自报：`work/<id>/answer.meta.json`；
  带桥组的命令数组与缓存：`work/<id>/cmd.json`、`work/<id>/cache/`（每会话独立，禁共用——共用会让第 2、3 次量到热扫）。
- 题面与答案里**都不得**出现 `bare` / `bridged` 字样；`results/2026-12-19-round8/answers/` 归档时沿用同一槽名。

---

## 2. 判据（发射前写死，跑后不改）

### 2.1 前提条（recall，B3 口径，已批准）

在 **v2 尺**上判：

```
|median(recall_bridged) − median(recall_bare)| ≤ 0.05   AND   两臂各自 median(recall) ≥ 0.75
```

- 第 19 条⑦原文："第八轮 recall 前提按 B3：|Δrecall| ≤0.05 且两臂各自 ≥0.75，不再是绝对 0.9"。
- 第七轮在 v2 尺上的既有读数：bare 中位 0.8293 / bridged 中位 0.8293 ⇒ Δ=0.0000、双臂 ≥0.75 ⇒ **前提成立**
  （`golden-v2/FREEZE-NOTE.md` 双尺表），所以本轮成本判据按"可达"预登记。
- **v1 尺同时报**（第 19 条③不许挑）：两臂 × 两尺共四个 recall/precision 数，全部进台账。

### 2.2 主判（成本比）

```
PASS ⇔ median(credits_bridged) ≤ median(credits_bare) × 0.6     AND   §2.1 前提成立
```

- credits 取**平台 jsonl 树口径**（§5），不用自报 token（第 14 条③）。
- n＝每臂 3 rep；同时报 min/max 与臂内极差（第 5 条组内方差披露；第七轮臂内离散 2.5–3.4 倍）。
- 不显著性检验也不加"任一 rep 过线即算"的读法：斜杠判据已在预登记时逐条写成 `AND`（第 5 轮起第 4 条）。
- 事后挑单臂最好值＝第 7 条禁止（第七轮 rep2 对 bare 中位 0.465 只登记、不作判）。

### 2.3 止损条款（照 `spec-round7-cost-axis.md §7.1` 的写法）

判据只在**前提条成立**时才产生结论；前提不成立 ⇒ 本轮记"无效测量"，不得写成"桥不省成本"。

若轴 I 在**高剂量 + 新出口**下仍 FAIL（比值 >0.6）⇒ **不再开第三个成本变体**，转轴 III（取舍/排序）一次性试排序题；
轴 III 若两组排序同质（Kendall τ 差不可测）⇒ 触发宪章第三条止损：agent 轴收敛为"够用的编辑器 parity"，
转 roadmap §20.4 D3 + P5 诊断回路，A/B 会话线整体停发（`spec-round8-axis.md §2.5/§6`）。

### 2.4 本轮结论的适用范围（写死在判据旁边，防外推）

无论 PASS/FAIL，本轮**只**测到"落地的 `$/phpls/impact` 出口 + 剂量下限 N＝3 + v2 尺新卷面"这一格。
下列四件事**不得**由本轮结论主张：

1. 不得说"桥的其他出口没用"——本轮剂量只保证每臂 ≥3 次真实查询，不保证覆盖 `members`/`table` 的全部用法。
2. 不得说"这类位点裸组答不出"——第七轮六臂 missing 交集＝0，α 卷在召回维度已确认无判别力（判例 A 同型）。
3. 不得用本轮 precision 数字主张"谁更准"——v1 尺 precision 封顶 0.8163（判例 C⑦）、v2 尺 recall 封顶 0.9919（§1.2）。
4. 不得把"臂标签/说明书差异"归零：说明书段仍含"只给带桥组"字样（取自 AB-PROTOCOL 原文），
   治疗组仍知道存在另一臂（第 17 条③只清了共享正文），归因须写"桥 + 说明书 + 剂量要求"。

---

## 3. 剂量与合规

### 3.1 N＝3（治疗组有效性前提，第 17 条⑥）

依据（全部第七轮实测，`cost-axis-ledger.md §3.5`）：

- 三臂**真实桥查询只有 1 / 2 / 3 次**（对手 116–475 次总调用）⇒ 第七轮测的是"给了出口但几乎不用"；
- 首触在 **89%（201/226）与 94%（212/226）回合**（rep1），rep2/rep3 为 5% / 5%；
- 本题 `hostResolved` 实测＝**3 个 order 表宿主**（`impact` 响应，本文 §7 G10X 行）⇒ "每确认一个宿主先查一次桥"天然是 3 次；
- 三类出口各一次（`table` 定宿主、`members` 定成员面、`impact` 定位点）也是 3 次。

⇒ **N＝3**：既是宿主数下界，又恰好等于第七轮最好臂，因此"过 N"必然要求超出第七轮用量的桥交互。
不足 N 的臂**不进成本比、只登记**（有效性前提，与⑤的"不作废"不同）。

### 3.2 时序：首触 ≤50% assistant 回合

第七轮 rep2/3 在 5% 处首触、rep1 在 89% ⇒ 50% 线把两类清晰分开，且不苛求"开局第一件事就是桥"。
**注意扫描器阈值是 0.6**（`bridge_exposure_scan.py:18 LATE_RATIO`）：50%–60% 带不会自动亮 `LATE`，
终检时必须按 `Bash@turnN / assistant_turns=M` 手算比值并写进 runlog（缺口已登记为 §8 B5）。

### 3.3 `--expect` 断言与交卷后复扫

```
python3 testdata/agent/bridge_exposure_scan.py <答题会话 slug 目录> \
  a1:bare-1 a3:bare-2 a5:bare-3 a2:bridged-1 a4:bridged-2 a6:bridged-3 \
  --expect fz-52ba9cd \
  --keywords 'phpls-probe,$/phpls,phpls-server,fz-52ba9cd'
```

`fz-52ba9cd` 是**预登记冻结件的路径片段**，重冻结后两处（`--expect` 与 `--keywords`）都要换成新 sha；
第七轮的教训是扫描器只查命中数、不查路径，于是 bridged1 跑了 v1 残件仍被判"合规"（第 17 条⑤）。

- `CONTROL_SIDE_HITS>0` ⇒ 该裸臂作废（第 17 条④）；
- 治疗臂 0 命中 ⇒ `SUSPECT`（测的是裸行为）；无一条命中含 `fz-52ba9cd` ⇒ `PATH_MISMATCH`；
- **必须在收到完成通知之后**复扫（第七轮 20:45 早扫 2 分钟把 rep1 误判成"一次桥都没调"）；
- `.txt` 原件随轮存档到 `results/2026-12-19-round8/bridge-exposure-scan.txt`。

### 3.4 空记忆工作区 + 记忆写入冻结（第 17 条①②）

1. 六个会话**必须建在空记忆工作区**（新目录或无 `MEMORY.md` 的 slug）。
   第七轮实测：本项目 slug 的 auto-memory 索引作为 attachment 注入父子全部会话（单会话 66 KB–748 KB），
   且 bridged1 从我账本里的 recall 数字反推出"confirms this is the bridged arm"。
2. 跑数期间**冻结本仓记忆写入**（含 `MEMORY.md` 索引行与任何 `memory/*.md`）；台账只写仓库文件（`usage.tsv`），交卷后再同步记忆。
3. 发射前把第八轮相关记忆索引行临时移出并在 runlog 登记（若工具限制必须留在本项目）。

### 3.5 题面禁用字样（第 17 条③，G12 机检）

共享正文（= bare 全文 ＋ bridged 去掉「额外工具 + 说明书」段后的部分）里**不得出现**：

```
bare  bridged  裸组  裸跑组  带桥组  对照组  治疗组  桥
```

理由与实测教训：第七轮 `prompts2/` 里三份 bare 各含 ASCII `bare` 2 次（文件名）、
三份 bridged 各含中文"带桥组"3 次＋"裸组"1 次 ⇒ 治疗组知道自己在被试且知道对手是谁，方向上反我。
`gen-prompt.py` 现版本会强制写入 `裸跑组/带桥组`（HEAD 模板）、答案文件名带 `{arm}`、
且 TAIL 两组不同（"桥给你的最大收益与最大坑" vs "你认为最可能漏的一类"）⇒ **三处不合规，见 §8 阻塞项 B3**。
处置：提示词仍用生成器产出**题面/口径/说明书段的同源正文**，再按替换表改写 HEAD / 文件名 / TAIL，
改写后跑 `round8-preflight.sh` 的 G12 闸机检。

---

## 4. 编排表（6 会话；发射前主控把 session id 回填 `usage.tsv`）

| 槽 | 臂 | rep | 会话名（平台侧） | 题面文件（发射时生成） | 答案目录 | cache 目录 | `usage.tsv` 行 |
|---|---|---|---|---|---|---|---|
| a1 | bare | 1 | `r8-a1` | `testdata/agent/prompts/round8-T8-alpha-v2-bare-1.md` | `work/a1/` | — | 行 2 |
| a2 | bridged | 1 | `r8-a2` | `…/round8-T8-alpha-v2-bridged-1.md` | `work/a2/` | `work/a2/cache` | 行 3 |
| a3 | bare | 2 | `r8-a3` | `…/round8-T8-alpha-v2-bare-2.md` | `work/a3/` | — | 行 4 |
| a4 | bridged | 2 | `r8-a4` | `…/round8-T8-alpha-v2-bridged-2.md` | `work/a4/` | `work/a4/cache` | 行 5 |
| a5 | bare | 3 | `r8-a5` | `…/round8-T8-alpha-v2-bare-3.md` | `work/a5/` | — | 行 6 |
| a6 | bridged | 3 | `r8-a6` | `…/round8-T8-alpha-v2-bridged-3.md` | `work/a6/` | `work/a6/cache` | 行 7 |

冻结件（治疗量唯一来源，第 17 条⑦⑦′）：

```
目录      ~/tmp/r8launch/fz-52ba9cd/          （跑数目录内只此一对，历史件改名 _retired_*）
phpls-probe  md5 45ba76a8b62b1544fffe4121ac5f391a
phpls-server md5 8aa7c5aa1d4a777110300143e81808a4
src_commit   52ba9cd73c3ad7ab96d730f53b3b42212e00f448
built_at     2026-12-19 06:49:30 CST（工作树 tracked=0 时 go build；未走 worktree，理由见 §8 B4）
```

题面草案指纹（正文不入仓，发射时由主控按本文 §1.3 ＋报告里的「额外工具」段落盘）：

| 臂 | 份数 | 单份字节 | 草案 md5（rep1 / rep2 / rep3，只差工作目录槽名） |
|---|---|---|---|
| bare | 3 | 7,405 | `d1e77a51` / `852c930a` / `e19596c7` |
| bridged | 3 | 17,194 | `d41eb761` / `038b093c` / `8f15b147` |

以上五个字段的位置：`fz-52ba9cd/md5.txt`（权威）↔ `results/2026-12-19-round8/usage.tsv` 每行 note 内 ↔ 本文档。
引用任何二进制必须同时引 **md5 + src_commit**，只引路径不作数（第 17 条⑦′）。
**预备期间 HEAD 已前进一次**（`52ba9cd → 9bee4dd`，`$/phpls/impact` 接禅道常量表名通道），
所以上表这对 md5 只是**本文所有正控数字的来源件**，不是发射件：发射时必须按当时的 HEAD 重冻结
（`WORKTREE=1 bash testdata/agent/round8-preflight.sh` 会走第 9 条的 `git worktree add --detach … HEAD` 正解），
把旧目录改名 `_retired_fz-*`（已发生一次：预备期间误建的脏树件改名
`_retired_fz-9bee4dd-dirty-tree`），再回写 `md5.txt` ↔ `usage.tsv` ↔ 本节三处并重跑 preflight。
G8 在未重冻结时**必然亮红**，这是它的设计目的。

发射方式：主控直发 `callbackMode=supervise`（六会话错开，一批 ≤3——平台 429 是全局速率池）。

---

## 5. 取数纪律

1. **成本行必须在收到完成通知之后取**。第七轮 rep2 早抓 13 秒把 119/38.7570/867342ms 记成 116/37.3240/854583ms
   （测量缺陷第 ⑥ 例）。"交卷时刻"取监督回调的 **turn 终态**，不是归档文件 mtime。
2. 记账路径：`~/.qoder-cn/projects/<project-slug>/<sessionId>.jsonl` 每轮 `message.usage` 的
   `credits` / `billable` / `context_usage_ratio`；`input/output_tokens` 恒 0，禁止换算（第 14 条③）。
3. 工具：`python3 testdata/agent/costledger.py --session <sessionId> --format tsv`（默认**树口径**
   ＝父 + `<sessionId>/subagents/*.jsonl`；只读父文件实测漏 5–8 倍）。发射前后各跑一次
   `--selftest`（两档：`tool_use_total=14 credits=3.8678` 与树断言 `40.0579 = 6.4799 + 33.5780`）。
4. 打分：交卷后先 `cp work/<id>/answer.json results/2026-12-19-round8/answers/`（含 `.meta.json` 与金标 md5），
   再对两尺各跑一次 `score`，原始 JSON 随档（第 8 条：回评必须可复算）。
5. 合规扫描：§3.3 命令，**交卷后**跑，`.txt` 随轮存档。
6. 台账：`results/2026-12-19-round8/usage.tsv`（13 列，已预登记 6 行）；终判行按主口径 + "仅合规臂"敏感性口径**两个数都写**。
7. 语料 `/example/corpora/**` 严格只读；答题方只写自己 workdir。

---

## 6. 发射前 checklist（一条命令：`bash testdata/agent/round8-preflight.sh`）

| 闸 | 判据 | 对应 spec §2.4 前置闸 |
|---|---|---|
| G0 | 构建来源可归因（tracked=0 ⇒ ≡ HEAD 干净检出） | 第 9 条 |
| G1 | `make regress` EXIT=0 | 第 6 条 #6 |
| G2 | 两条流 grep 行 `fail=0`（REGRESSION / WIRE） | 第 6 条 #6 |
| G3 | `cases.json` 实数 ＝ HEAD 哨兵 ＝ 预登记钉值（本轮 **275 / 14**；第 6 条 #6 说"数字随切片上移、闸门不变"） | 第 6 条 #6 |
| G4 | v1 尺 enum：E8/E9/TOTAL 并列报数（不作放行） | 第 19 条③ |
| G5 | **闸门 9 在 v2 尺**：E8/簇 ≤10% 且 E9=0 | §2.4 ③ |
| G6 | v2 尺 E1（幻影落点）=0 | §1.2 |
| G7 | 冻结件在场且不重建 | 第 17 条⑦′ |
| G8 | 跑数目录冻结版本数=1 + md5 逐字一致 | 第 17 条⑦ |
| G9 | 出口级正控对 **v2 尺双 0.9** | 第 18 条④ / §2.4 ② |
| G10 | 同一份正控对 v1 尺双数（只并列） | 第 19 条③ |
| G11 | 闸门 10 坏输入 emptyReason 覆盖率 100%（`round8-badinputs.json` 15 例 × 2 语料根，含六值命中数） | §2.4 ① |
| G12 | 题面去臂名 + 非工具段逐字节相同 | 第 17 条③ / §2.4 ③ |
| G13 | `costledger --selftest` 两档 PASS + `usage.tsv` 13 列同源、预登记 6 行 | 第 14 条③ |

发射前还需人工完成（脚本判不了）：

- [ ] 六会话全部建在**空记忆工作区**，且跑数期间冻结本仓记忆写入（§3.4）；
- [ ] 前置闸④：**新题面真实裸组预跑 1 会话**（判据＝证据是否真搬进上下文，非 recall≤0.7——第 14 条豁免口径）；
- [ ] `arm-prompt-diff.txt` 与替换表随档（第 6 条 ⑥）；
- [ ] 一批 ≤3 会话错开发射（平台 429 全局速率池）。

---

## 7. 本文档落笔时的预检实跑（2026-12-19 07:20 与 07:32 两轮**逐字同值**，HEAD=9bee4dd；原件 `preflight-final2.txt` / `preflight-final3.txt`）

```
== 第八轮预检 · 2026-12-19 07:20:00 CST · repo HEAD=9bee4dd
G0   WARN  tracked 改动 2 处 ⇒ 按第 9 条须 git worktree add --detach … HEAD 后构建；本脚本不代劳（会写 .git）
G1   PASS  make regress EXIT=0
G2   PASS  pass=274 fail=0 xfail=1 xpass=0 todo=0 total=275 · pass=271 fail=0 xfail=1 xpass=0 asserted=272 totalCases=275 skipped=3 （xfail=1 是既有登记件）
G3   PASS  cases partition: main=275 scan=14 total=289 ＝ HEAD 哨兵（main=275 scan=14）＝ 预登记钉值（275/14）
G4   WARN  v1 冻结尺 E8=26 E9=12 TOTAL=40 —— 历史尺只并列报数（第 19 条③），不据此判放行
G5   PASS  闸门 9 在 v2 尺：E8=2/123 簇=1.6%（≤10%）· E9=0 · TOTAL=11 ⇒ 放行
G6   WARN  v2 尺 E1=1 条幻影落点：app/insurance/Logic/SubsidyHandle.php:40 form=inject:where@34 ⇒ 该行任何臂都命中不了，v2 recall 封顶 0.9919；B3 是同尺双臂差、不受影响，但绝对 recall 顶格类断言作废（第 19 条①不动本体，需主控裁定）
G7   PASS  复用已建冻结件（不重建：建完即读，第 17 条⑦′）：~/tmp/r8launch/fz-52ba9cd 
G8   FAIL  冻结件 src_commit=52ba9cd ≠ 当前 HEAD 9bee4dd ⇒ 预检期间有新切片落地；发射前必须按当前 HEAD 重冻结并回写 §4/usage.tsv
G9   FAIL  正控对 v2 尺 recall=0.8699 precision=1 extra=0 hit=107/123 ⇒ 第 18 条④ §7.1 双 0.9 未过，不得发射
G10  PASS  同一份正控对 v1 尺 recall=1 precision=0.7944 extra=22 hit=85/85（v1 precision 封顶系尺漏，判例 C⑦ ⇒ 只并列报数）
G10X INFO  sites=111 hostResolved=3 total=111 returned=111 truncated=False openTotal=242 warn=None budgetSkipped=None emptyReason=<absent>（第 18 条②：total＝截断前命中数、returned＝本次条数；openTotal 必须随结论一起引）
G11  PASS  闸门 10 EMPTY=9/9 NONEMPTY_NOKEY=5/5 ERR=1/1 取值命中=3/6(empty-param,no-match,target-not-resolved) —— 空答 100% 带归因、有结果零污染、未知键走 warn（第 18 条①②）
G12  PASS  题面 bare=3 bridged=3：非工具段逐字节相同（只差落盘路径）、共享正文零臂名零「桥」、答案文件名无信息位
G13  PASS  costledger --selftest 两档 PASS（树口径 40.0579/127 钉住）· usage.tsv 13 列与 --header 同源 · 预登记 6 行
== 汇总：PASS=9 WARN=3 FAIL=2 SKIP=0
有 FAIL ⇒ 不得发射
```

四条读法：

1. **G3 的钉值是 275/14，不是 272/14**：预备期间禅道常量通道切片提交了 `9bee4dd`（`make regress` 全绿、
   主流 272→275）。本文与脚本的预登记钉值已随之更新；发射时若再上移，按同样方式回写并重跑。
2. **G8 的 FAIL 是设计要拦的事，不是脚本毛病**：冻结件 `fz-52ba9cd` 建自 06:49 的 `tracked=0` 时刻，
   HEAD 已前进 ⇒ 治疗量不可归因，必须按当前 HEAD 重冻结（脚本 `WORKTREE=1` 开关走第 9 条正解）。
   预备期间另建的 `fz-9bee4dd`（当时工作树未提交）已改名 `_retired_fz-9bee4dd-dirty-tree` 退出跑数目录。
3. **G9 的 FAIL 才是真闸**：正控用冻结件量到 v2 尺 recall=0.8699 <0.9（§8 B1）。
4. G11 的"取值命中=3/6"是信息项：`scan-capped` 需人为压低 `impactScanCap`、`open-only` 依赖具体仓库形态，
   两者由 `cases.json` 单测钉住，不在 A/B 预检里凑数（`round8-badinputs.json` 里 A13/A15 标 `expect:"any"`
   就是这个原因：它们的取值随版本漂移，只断言"空答必带归因 / 有结果必不带"这条不变式）。
5. **交叉验证**（不是治疗件）：另用 `9bee4dd` 工作树态的构建件（probe `…` 见 `_retired_fz-9bee4dd-dirty-tree`）
   复跑同一条正控 ⇒ v1 **1.0000 / 0.7944**、v2 **0.8699 / 1.0000** 与冻结件逐字相同
   ⇒ B1 的 recall 缺口**不会**被在飞切片顺带解决，必须专门补。

## 8. 阻塞项（按可解成本排序）

| # | 闸 | 现状 | 为什么过不去 | 建议处置 |
|---|---|---|---|---|
| **B1** | G9 | `$/phpls/impact` 对 v2 尺 **recall=0.8699 / precision=1.0000**（hit 107 / 123 簇、extra 0）⇒ recall <0.9 | 16 簇缺口拆开＝**1 条尺面幻影**（§1.2，任何答案都命中不了）＋**13 簇出口真漏**（`openTotal=242` 说明它们落在出口的"本片刻意不判"边界内）＋2 条 R2（已由题面 D2 消除歧义，答题方不受影响）：`AgencyBillLogic.php:713/750/812/822/825/1048`(6)、`ClaimReportLogic.php:65/158`、`StatLogic.php:57/68`(2 组，`via$orderParams` 链)、`SettleBillController.php:215/218`(2)、`StatController.php:300`(1)。第 18 条④写死"出口自身不达标就不许发射第八轮（省 6 会话成本）"。用并发切片构建件（`9bee4dd` 态）复跑同一条正控：v1 1.0000/0.7944、v2 **0.8699/1.0000 逐字不变** ⇒ 该缺口不会被在飞切片顺带解决 | 首选：把这 5 族补进出口、并进 `cases.json` 回归后重跑 G9；次选：主控 + 用户按第 19 条把 §7.1 的绝对 0.9 改成"B3 相对判据 + 出口体检三分类（命中 / 边界差 / 幻影）"并在本文登记裁定。**不得**在现值下直接发射 |
| **B2** | G8 | 预备期间 HEAD 从 52ba9cd 前进到 9bee4dd（`$/phpls/impact` 接禅道常量表名通道），冻结件落后一个提交 | 治疗量必须钉在一个可归因的 src_commit 上（第 9 条）；把未提交工作树当治疗组二进制＝第七轮 `freeze/` vs `freeze2/` 事故重演 | 等并发切片静默，按发射时刻 HEAD 重冻结：`WORKTREE=1 bash testdata/agent/round8-preflight.sh`（脚本会 `git worktree add --detach … HEAD` 干净构建，G7/G8 才有资格亮绿），再把旧件改名 `_retired_fz-*`、回写 §4 与 `usage.tsv`、重跑 G9 |
| **B3** | §3.5 | `gen-prompt.py` 无法产出合规题面 | 模板强制写 `裸跑组/带桥组`（HEAD 行）、答案文件名带 `{arm}`、TAIL 两组不同（第 7 轮实测三臂各命中） | 主控按 §3.5 替换表在生成产物上改写（本文 §1.3 已给最终原文），再让 G12 机检；或先补 `gen-prompt.py` 的 `arm_cn_map` / `tail_same` 选项（预备棒无权改） |
| **B4** | 第 9 条 | 本次冻结未走 `git worktree add --detach … HEAD` | 预备棒不能改 `.git` 状态（本任务约束"不得改仓库状态"）；替代做法＝在 `tracked=0` 时刻构建并记 src_commit，等价于 HEAD 干净检出 | 发射时若 tracked≠0，主控必须走 worktree（脚本 G0 已给命令），否则本轮 md5 归因不成立 |
| **B5** | §3.2 | 扫描器 `LATE_RATIO=0.6` 与本轮 50% 判据不符 | 50–60% 带不会自动亮 LATE | 终检手算 `turnN/assistant_turns` 并写 runlog；或把 `LATE_RATIO` 参数化（预备棒无权改） |
| **B7** | 口径冲突（不阻塞，登记即可） | `docs/spec-empty-answer-reasons.md §2` 规则 1 的字面是"`total=0` 时必须有且仅有一个 `emptyReason`"，而实现按"**所有结果段皆空**"裁决（`internal/lsp/table.go:193` 注释：`classes=0` 而 `sitesTotal`/`constsTotal>0` ⇒ 回答并不空，由 `writeEmptyReason` 按住不落键）。实测：`table {table:"zt_story"}` 在禅道回 `classes:[]`＋`sitesTotal:0` 但 `consts[]` 带 `TABLE_STORY`（prefixed 态、前缀未知）⇒ **无** `emptyReason`。G11 按实现口径判合规 | 把规则 1 措辞改成"所有结果段为空时"（下一片文档改动即可，无需改代码），否则按字面验收会亮假红 |
| **B6** | 说明书单源段 | `gen-prompt.py` 只取 `AB-PROTOCOL.md:40-127`（md5 `fef3ceac…`），该段**不含 `$/phpls/impact` 的读法**（第 18 条在 438 行起） | 本轮要测的正是 impact 出口；不给说明书等于让治疗组自己猜 `query` 裸 JSON 通道（第 18 条①的坑） | 发射前把第 18 条①②③④压成 12 行追加进「额外工具」段（本文 §1.3 附加段已写好原文），并登记该追加段的 md5 |

---

## 9. 复算命令索引

```
bash testdata/agent/round8-preflight.sh                     # 全部 13 闸（分钟级）
QUICK=1 bash testdata/agent/round8-preflight.sh             # 跳过 make regress
python3 testdata/agent/sheetcheck.py --mode enum \
  --spec testdata/agent/results/2026-12-18-round7-axis/alphaspec.json \
  --gold testdata/agent/golden-v2/gold-alpha.v2.json        # G5/G6 原始输出
~/tmp/r8launch/fz-52ba9cd/phpls-probe score -gold testdata/agent/golden-v2/gold-alpha.v2.json \
  -actual ~/tmp/r8launch/out/answer-impact.json -tol 2 -kinds read,write -scope closed
python3 testdata/agent/bridge_exposure_scan.py <slug目录> a1:bare-1 a3:bare-2 a5:bare-3 \
  a2:bridged-1 a4:bridged-2 a6:bridged-3 --expect fz-52ba9cd \
  --keywords 'phpls-probe,$/phpls,phpls-server,fz-52ba9cd'
python3 testdata/agent/costledger.py --selftest
```

## §1.2 修订（09:0x，用户裁定 (ii) 之后）：主尺改为 **v3**

原 §1.2 写的是"尺＝v2 主（125 行/123 簇）＋ v1 并列"。用户选 (ii) 后 v2 的闭集收了 13 条
跨函数一跳位点（出口按 §9.1 本就不判），G9 因此不可能过。现改为：

- **主尺**：`testdata/agent/golden-v3/gold-alpha.v3.json`（111 行 / **109 簇**），
  spec 文件 `results/2026-12-19-round8/alphaspec.v3.json`（影子统计已按 v3 重算）；
  冻结说明 `golden-v3/FREEZE-NOTE.md`，生成器 `scripts/build-gold-v3.py`（写盘前逐条校验存在性与行界）。
- 并列报：v1（历史可比）与 v2（暴露闭集边界之争）三把尺同表。
- 出口对同一批答案的实测：**v3 recall 0.9817 / precision 1.0000** ⇒ §7.1 双 0.9 达标，G9 解除；
  sheetcheck 对 v3 的 TOTAL=4（2 条 v1 继承的 dup-cluster 残留 + 2 条 R1 有意保留），E1–E6/E9 全 0。
- 附带纠正一处**我自己的错误**：v2 尺里有一条 `app/insurance/Logic/SubsidyHandle.php:40`
  是我从报告照抄裸文件名、未核目录写进去的幻影行（该文件不存在），v3 已删并写进生成器的硬校验。

## §6.1 补闸（09:45，本轮实烧之后加）

**G14 仪表自检**：发射前先用一个 30 秒探针会话验证 transcript 会写 `credits` 字段；
验证不过 ⇒ 本轮不得发射（成本轴无数据源时，六个长会话只是白烧预算）。
本轮教训：a4 交卷 17 分钟后确认 credits 恒缺，五个会话已经跑完或跑了一半。
