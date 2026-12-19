# spec：第六轮接线（T7-sheet12 注册 + 提示词冻结 + 闸门 7 预跑）

- begin_at: 2026-12-18 17:30 CST
- 输入：`testdata/agent/results/2026-12-18-round6-sheet/`（棒 `a71f530a385e03764` 交卷，未接线，
  它自己在 `sheet-draft.md` §6 点名要主控做四件事）
- 影响文件：`testdata/agent/golden/T7-sheet12.json`（新增，切片复制）、
  `testdata/agent/tasks.json`（注册一条）、`testdata/agent/gen-prompt.py`（加 `answer_fields` 可选键）、
  `testdata/agent/prompts/round6-T7-sheet12-*`（冻结产物）
- **不动**：Go 业务码、打分器、AB-PROTOCOL 协议条款、216/SCAN 基线

## 1. 为什么这张卷子值得接（先记独立复验，不复用棒的结论）

我自己重算的口径（脚本 `~/tmp/rsheet/verify_sheet.py`、`pure_filter.py`，
塌缩规则是自己从 `score.go` 语义重写的，没读它的 `verify.py`）：

| 断言 | 它的报告 | 我的独立结果 | 判定 |
|---|---|---|---|
| T7 金标 74 行塌成 22 簇 | 22 | **22**，尺寸多重集 `13/9/8/8/8/6/4/2/2/2/1×12` | ✅ |
| 12 题一题一簇、无两题同簇 | 12 | 12 条答案 → 12 簇，命中的金标簇 id **12 个互不相同**，unmatched=0 | ✅ |
| BaseController 家族 ≤1/3 | 4/12 | **4/12=0.333**（狭义两文件与广义含 `Admin/Base/Controller.php` 同为 4） | ✅ |
| 单落点文件 ≤1/3（自缚） | max 3/12 | `Sync/Adapter/BaseAdapter.php` 3 行、`Finance/.../BaseAdapter.php` 3 行 | ✅ |
| 切片金标是 T7 的纯过滤 | 46 vs 46 | 切片 46 行逐条在 `T7.json` 里键与内容全等；反向按 12 个落点键扫全金标**零漏行** | ✅ |
| 摊平作答必掉分 | 0.8333 | 用当前树重建的 probe 实跑：`goldRows=46 goldClusters=12 hit=10 recall=0.8333 precision=1` | ✅ |
| 键答满分 | 1.0 | `hit=12 recall=1.0 precision=1.0 returnedClusters=12` | ✅ |
| 题面零泄漏 | 通过 | 提示词可见区（§1~§2，行 1–116）内落点路径 / `basename:line` / 落点行号 **0 命中** | ✅ |
| 可分性取证（抽查三条） | — | `Api\Controller\RechargeOrderPaymentController` 确为 `namespace Api\Controller` + `use Think\Controller`、`$this->error` 在 27 行；一方 `function queryPolicy` 声明 **1** 处（故 C06 判易题排除成立）；一方 `abstract class BaseAdapter` **4** 个文件 | ✅ |

两处它对我的纠正，我已回改原出处：
1. `docs/spec-ab-gold-collapse.md` §6「22 簇里 8 簇同源」→ 实测狭义 **7 簇/56 行**、广义 **12 簇/61 行**；
   原文那个 8 是我拿 top 簇尺寸口算的，作废。
2. 同文件 §1「`$this->error()` 这类位点在全仓有 1,118 个」→ 1,118 是 precheck 严格候选里
   **≥2 跳桶中方法名为 error 的位点数**，不是全仓数。全仓实测：一方 PHP **1,417**、含 vendor 1,441、全形态 1,454。

## 2. 四处接线，逐条注册验收（跑完不许回改预期）

### 2.1 金标切片入档

`cp results/2026-12-18-round6-sheet/gold-T7-sheet12.json golden/T7-sheet12.json`，
验收：两文件 md5 相同；`probe score -gold golden/T7-sheet12.json -actual …/actual-sheet12.json
-kinds definition -scope closed -tol 2` ⇒ `goldClusters=12 recall=1.0 precision=1.0 valid=true`。

### 2.2 注册任务

`tasks.json` 追加 `id: "T7-sheet12"`，`repo: legacy-cms`，`gold: golden/T7-sheet12.json`，
`question` = 口径段原文，`anchor` = `api/Base/BaseController.php:100`，
`notes` 里必须写清：金标纯原文取证（不来自桥输出）、派生自 T7.json 的纯过滤、12 题/46 行/12 簇、
家族比 4/12、打分口径 `-kinds definition -scope closed -tol 2`、以及「本轮测的是**桥+说明书**」。

### 2.3 提示词冻结（含一处工具改动）

冲突点：`gen-prompt.py` 的 `ANSWER_RULES` 把交卷格式写死成 `{file,line,why}`（第三/四/五轮形态），
而 T7-sheet12 的题面要求**逐位点** `{site,file,line}`。两种格式同时出现在一份提示词里 ⇒
答题方无所适从、两组可能交出形状不同的答案。

改法（最小）：给 task-spec 增加可选键 `answer_fields`，缺省时行为与第五轮**逐字相同**；
本轮传 `"site,file,line,why"`。不新增 CLI、不改文件名规则、不动「桥的用法」取段逻辑。
验收：
- 用旧 spec 重跑 `--check-only` 与改前逐字一致（说明书段 md5 不变）；
- 生成 6 份提示词 + 1 份 `arm-prompt-diff.txt`，diff 只允许落在**臂标词、手段限制段、桥段、
  最后一句**四类位置上，题面/口径段/答案路径模板逐字相同；
- 冻结产物落 `testdata/agent/prompts/round6-T7-sheet12-{bare,bridged}-{1,2,3}.md`。

### 2.4 环境与二进制位置换到磁盘（本轮新增纪律）

第五轮提示词里的桥在 `/tmp/phpls-probe-v206`、答题工作目录 `/tmp/ab5`。今天踩过的坑：
`/tmp` 是 tmpfs 且**按用户配额** 25,461MB，本项目的 `phpls-probe-cache-*` 一次跑批能堆 234 个目录/15.3GB
把配额打满，之后所有 shell 包装器写不进 cwd 文件、heredoc 静默丢写（我 17:25 才恢复）。
故本轮：
- 桥二进制与工作目录一律放磁盘：`~/tmp/ab6/{phpls-probe-r6,phpls-server-r6,work}`；
- probe 的索引缓存目录显式指到 `~/tmp/ab6/cache-<臂><rep>`，**不再往 /tmp 堆缓存**；
- 交卷前把两份二进制的 md5 写进 usage.tsv（第六轮的对照二进制仍按 AB-PROTOCOL 第 9 条走
  `git worktree` 干净构建，不用 stash）。

### 2.5 闸门 7：先跑 1 次裸组预跑，再决定要不要投 6 个会话

判据（注册后不许改）：单个裸组会话的 `probe ab` 结果里
**`bare.recallMed ≤ 0.7` 或 `bare.precisionMed ≤ 0.7`** ⇒ 该轴有判别空间，放行第六轮 6 会话；
两条都 >0.7 ⇒ 裸组靠 grep/读文件就能吃下这张卷 ⇒ **这条轴饱和**，不投 6 会话，改按棒的
`discriminability.md` §6 换备选簇（C01 `lists` 15 个同名声明、C04 `ok` ×5 带同签名孪生）或换题轴。

配套纪律（都是前几轮欠的账，这次一起做）：
- 预跑答案目录与正式轮隔离：`~/tmp/ab6/pilot/`，正式轮用 `~/tmp/ab6/round6/`；
- `usage.tsv` 在**发会话之前**写好表头与预登记行（AB-PROTOCOL 第 8 条：只认完成通知里的平台 usage）；
- 答题会话**必须主控直发**，不派 subagent；
- 预跑输出**不得回改金标**（答案无关金标纪律）；
- 两臂都禁读 `testdata/agent/**`，裸组答案交卷后跑
  `grep -l 'phpls\|workspace/symbol\|textDocument' <答案文件>` 负控（协议既有条款）。

## 3. 不做的事

- 不扩卷：本轮就 12 题；备选簇留在 `discriminability.md` 里等闸门 7 判负再用。
- 不改打分器（塌缩缺陷已在 `spec-ab-gold-collapse.md` 修完并复验）。
- 不重跑第三/四/五轮任何会话。
- 不在本轮动 `typeDefinition` 的 SCAN 用例缺口、`prop_ambiguous` 函数作用域等已登记欠账。
- 不 commit、不 push。

## 4. 执行记录（2026-12-18 17:34 CST 回填）

### 4.1 接线四步产出

| 步骤 | 产出 | 验收 |
|---|---|---|
| 2.1 金标入档 | `testdata/agent/golden/T7-sheet12.json` | md5 `01e4f03b4555a72cc1c8d8fd9ea479c5`，与棒的产物逐字相同；`probe score` 用本轮磁盘二进制复跑 ⇒ `goldRows=46 goldClusters=12 hit=12 recall=1.0 precision=1.0 valid=true` |
| 2.2 注册任务 | `testdata/agent/tasks.json` 第 7 条 `T7-sheet12` | `ids = [T1..T6, T7-sheet12]`；字段齐（`anchor/gold/id/notes/question/repo`）；`question` 5,506 字符、`notes` 524 字符 |
| 2.3 提示词冻结 | `testdata/agent/prompts/round6-T7-sheet12-{bare,bridged}-{1,2,3}.md` + `-arm-prompt-diff.txt` | bare 三份均 7,805 B、bridged 三份均 14,329 B（同臂内只差文件名里的 rep 号）；rep 间 diff 仅命中答案路径行；`bridge-usage` 取自 `AB-PROTOCOL.md:40-119`，md5 `c1bb318d146b654d27219bc982b3bd6c`（与第五轮同段，说明书未漂移）；diff `+89/-5` |
| 2.4 二进制落盘 | `~/tmp/ab6/{phpls-probe-r6,phpls-server-r6,work,cache-*}` | probe md5 `74cda1da3de79c6609ffe637d62f4f40`、server md5 `6cb284af0cfc8a6406ef6e5fb5d079f4`，`phpls-server selftest ok`；本轮不再往 `/tmp` 写桥产物 |

### 4.2 冻结自检里抓到的一个我自己的错（已修，登记不复盖）

首版 `spec-round6.json` 的 `answer_shape` 我写成了以「每项形如」开头，而 `gen-prompt.py:58`
的 `ANSWER_RULES` 模板本身就带「每项形如 {shape}」⇒ 渲染出**「每项形如 每项形如 {...}」**，
6 份提示词全中。修法：改 task-spec 数据（去掉重复前缀），不改编排器；重新生成后
`sed -n '78p'` 复核渲染正确。教训与第五轮手抄提示词同源——**新增的可选键要拿产物肉眼过一遍**，
生成器单源只保证「桥的用法」段不漂移，不保证 spec 字段与模板不拼接重复。

### 4.3 臂对称性与题面泄漏复核（重生成后的最终版）

- **落点零泄漏**：两组 6 份提示词里，金标 12 个落点的相对路径、`basename:line`、落点行号
  均为 **0 命中**（脚本口径：`(file in prompt) or (basename:line in prompt)` + 提示词内所有
  `:<数字>` 与落点行号求交）。位点路径出现在题面是设计如此（题面给位点、金标是落点）。
- **arm diff 落点**（`round6-T7-sheet12-arm-prompt-diff.txt` 仅两个 hunk）：
  `@@ -1,4 +1,4 @@` = 首行臂标词（裸跑组/带桥组）；`@@ -72,10 +72,94 @@` = 手段限制段 + 桥段 +
  最后一句。其中**答案路径行的差异只有臂标 token**（`..._bare_1.json` vs `..._bridged_1.json`），
  以及 `meta.notes` 的自报提示语按臂不同（裸组问"可能漏哪类"、带桥组问"桥哪些有用"）——
  两者都是第三/四/五轮既有形态，不属题面/口径段。
- 裸组提示词里 `phpls` 只命中 1 行，即「禁止访问 `~/Go/phpls-go`」那条限制本身。

### 4.4 闸门 7 预跑

- 隔离目录：`~/tmp/ab6/pilot/`（正式轮留 `~/tmp/ab6/round6/`）。
  预跑 spec 与正式 spec 只差 `round=round6pilot / reps=1 / workdir=…/pilot`，
  题面与口径段与正式轮**逐字相同**（同源生成器，md5 段一致）。
- `usage.tsv` 在发会话**之前**写好表头 + 预登记行（`source=pending`，
  `pre_registered_at=2026-12-18 17:33:40 CST`），交卷后只回填平台 usage 观测值。
- 会话：主控直发 1 个裸组会话（agent `a70fe92535c8c5551`），提示词取自
  `~/tmp/ab6/pilot/round6pilot-T7-sheet12-bare-1.md` 逐字未改。
- 判据（注册后不改）：`bare.recallMed ≤ 0.7` **或** `bare.precisionMed ≤ 0.7` ⇒ 放行第六轮 6 会话；
  两条都 >0.7 ⇒ 该轴饱和，按 `discriminability.md` §6 换备选簇（C01 `lists` 15 个同名声明 /
  C04 `ok` ×5 带同签名孪生）或换题轴。

实测结果（17:36 CST，用磁盘二进制 `phpls-probe-r6` 打分，我本人跑）：

```
{"valid":true,"goldTotal":12,"returnedTotal":12,"hit":12,"missing":[],"extra":[],
 "recall":1,"precision":1,"loosePathMatches":0,
 "goldRows":46,"returnedRows":46,"goldClusters":12,"returnedClusters":12,"collapsed":true}
```

- **判定：`recall=1.0`、`precision=1.0` 两条都 >0.7 ⇒ 这条轴饱和，第六轮 6 会话不投。**
  裸组只用 grep/读文件，**19 次工具调用 / 103 秒 / 906,117 token** 就把 12 题 46 位点全答对，
  `extra=0` 说明它没靠堆候选博命中。⇒ 拿这张卷开跑，买到的还是"两组同分"，
  与第四/五轮撞同一堵墙。
- 负控通过：`grep -l 'phpls\|workspace/symbol\|textDocument\|golden\|T7-sheet12.json'`
  对答案与 meta **零命中**（rc=1）；`loosePathMatches=0` ⇒ 交的是仓库相对路径，没走宽松后缀兜底。
- 记账口径差：平台 `tool_uses=19` 与自报 `meta.toolCalls=9` 不一致。按 AB-PROTOCOL 第 8 条
  **只认平台 usage**，账本已回填 `source=platform_usage`；自报值仅参考。
- 这次预跑**不是白跑**：它买到一条硬负结——**"命名空间感知的继承链"对能读文件的 agent 不构成难点**。
  裸组甚至在 meta 里自报了不确定项（`class_alias`、修饰符行 vs 签名行 ±1），仍然满分。
  ⇒ 桥要证明价值，题面必须落在 grep **给不出判别信息**的形态：同名声明密集 + 壳类陷阱、
  魔术注入/动态派发、或大到工具预算受限就能读不完的语料。
- 换轴动作已并行开工：`docs/spec-round6-reserve.md`（C01 `lists` 15 个同名声明、C04 `ok` 同签名孪生），
  棒 `a6021ef86b67837cb`。预备卷**同样先过闸门 7**（1 次裸组预跑）才允许投 6 会话。
- 基线未动：闸门 7 只读不改码；我本人重跑 `make regress` rc=0，四行逐字为
  `REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216` /
  `SCAN REGRESSION: pass=7 fail=0 todo=0 total=7` /
  `SCAN WIRE: pass=7 fail=0 asserted=7 totalCases=7 skipped=0 notLocated=0` /
  `WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0`
  ＋ `phpls-server selftest ok`（日志 `~/tmp/r1e/main_regress.log`）。

## 5. 遗留

- **闸门 7 判负 ⇒ `testdata/agent/prompts/round6-T7-sheet12-*` 这批冻结提示词不进正式轮**，
  留作"该轴饱和"的取证归档（不删，报告要引用）；`golden/T7-sheet12.json` 与
  `tasks.json` 那条注册保留（它是 §1 独立复验的载体，也是"裸组 19 调用满分"这块证据的题面）。
- 预备卷若过闸门 7，需重新走：金标入档 → 注册任务 → 冻结提示词 → **1 次裸组预跑** → 才谈 6 会话，
  并按 AB-PROTOCOL 第 9 条用 `git worktree` 出对照二进制。
- 若预备卷仍判饱和，下一手不是再换簇硬撑，而是**换题轴**：把考点从"能不能找到落点"
  挪到"跨文件语义在 grep 下不可分辨"（魔术注入 `->model`、动态方法名、同名声明 ≥10 且壳类混淆）。

