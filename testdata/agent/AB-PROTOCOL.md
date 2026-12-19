# P1 A/B 协议（裸跑 vs 带桥）

目的：量「同一个 coding agent，同一道题，只多一个 PHP 语言服务桥」对胖 PHP 理解结果的差值。
任何跨组的数字差异，只有在本协议两组条件一致时才可对外引用。

## 流程

```mermaid
flowchart LR
  Q[题目：prompts/roundN-TX-arm.md 逐字相同] --> A1[bare 组 ×N rep]
  Q --> A2[bridged 组 ×N rep<br/>+ phpls 桥]
  A1 --> F["/tmp/ab/&lt;task&gt;_bare_&lt;rep&gt;.json<br/>+.meta.json"]
  A2 --> G["/tmp/ab/&lt;task&gt;_bridged_&lt;rep&gt;.json<br/>+.meta.json"]
  U[Agent 完成通知 usage 回传<br/>toolUses/subagent_tokens/duration_ms] --> T[/tmp/ab/usage.tsv/]
  F --> AB[phpls-probe ab]
  G --> AB
  T --> AB
  GLD[golden/task.json<br/>kind + scope 两轴过滤] --> AB
  AB --> M[中位数 + min/max + 差分<br/>costComparable 闸门]
  M --> V{差分可算?}
  V -- 否 --> X[非零退出：本轮不出数]
  V -- 是 --> R[引用结论]
```

## 两组条件

| 项 | 裸跑组 bare | 带桥组 bridged |
| --- | --- | --- |
| 题目 | 逐字冻结于 `prompts/round<N>-<task>-<arm>-<rep>.md`；`tasks.json` 只是索引，其 `question` 是摘要措辞、**不保证与提示词逐字一致** | 同左 |
| 语料 | 目标仓库绝对路径 | 同左 |
| 允许工具 | 只读检索：`grep` / `find` / `sed` / Read 等价能力 | 同左 **+ phpls 桥** |
| 禁用 | 任何 phpls 二进制、`~/Go/phpls-go` 仓库内容、金标文件 | 禁用金标文件（`**/golden/**`、`**/testdata/agent/**`） |
| 落笔 | 只写自己的答案 JSON，不改仓库任何文件 | 同左 |

金标必须对两组都不可见：它是答案，一旦混进检索范围，本轮数字全部作废。
桥禁不禁得靠提示词约束（子 agent 与主控共享文件系统权限，做不到硬隔离）；
裸跑组的输出 JSON 若出现 `phpls-probe` / `workspace/symbol` / `textDocument` 字样即判该次作废、重跑，
核查命令：`grep -l 'phpls\|workspace/symbol\|textDocument' /tmp/ab/*_bare_*.json`（首轮实测 0 命中）。

## 桥的用法（只给带桥组）

```
/tmp/phpls-probe query --root <repo绝对路径> --server /tmp/phpls-server --cache {cache} --file <cmds.json>
```

`--cache` 必填且**每个会话一个独立目录**：默认值落 `os.TempDir()`，一是违反"临时件不进 /tmp"的纪律
（tmpfs 配额打满会静默丢写），二是同轮多 rep 共用缓存会让第 2、3 次量到**热扫**而非冷扫，
成本轴的墙钟/tool_use 直接失真。

`cmds.json` 是命令数组，每条形如：

- 开文档（**2026-12-18 第 6 步起不再是位置类查询的前置条件**：闭包文档的调用锚也能进 AST 与类型过滤；
  仍可用于对比，但「没 didOpen 就查不到」这个旧口径已作废）：
  `{"id":"open","method":"textDocument/didOpen","file":"<绝对路径>"}`
- 找引用：`{"id":"r","method":"textDocument/references","file":"<绝对路径>","line":<0基行>,"character":<0基列>}`
- 找定义：把 method 换成 `textDocument/definition`
- 按名找符号：`{"id":"s","method":"workspace/symbol","query":"Order"}`（结果硬截断 200 条，
  真实命中规模问 `$/phpls/stats`，不要拿返回长度当索引规模）

注意 `line` / `character` 是 **0 基**（LSP 口径），金标与我方答案 JSON 是 **1 基**。

### 出口字段读法（带桥组的操作说明，2026-12-18 第五轮起入档）

**本段两组同版本发布**：裸组拿到同一份文档但按 §两组条件 禁用桥，因此这段对它是不可执行的。
由此第五轮的归因是 **「桥 + 说明书」**，不是「桥的裸能力」——引用结论时按此口径写，不得回写成「桥自带收益」。

`textDocument/references` 的每条落点带 `_phpls: {basis, receiver?}`（`internal/lsp/typed_refs.go:44-53`，2026-12-18 起共六值）：

| `basis` | 含义 | 该怎么用 |
| --- | --- | --- |
| `anchor` | 游标自身那条落点，未经任何判定 | 直接采信 |
| `typed` | 接收者类型解出且就是宿主类本身（带 `receiver`） | 类型背书，可当闭合集成员 |
| `family` | 在宿主族内但是另一个类（继承链） | 类型背书，但要自己判是否真目标 |
| `fail-open` | 保留但不判定（视图不可用 / 临时解析失败 / 接收者解不出）＝**服务端试了但判不出来** | **无类型背书**，要读原文 |
| `budget-unjudged` | 进了类型过滤器、是成员位点，但**本次请求的解析额度已用尽**＝**额度内没轮到** | **无类型背书**，同样要读原文；不得当成"族外" |
| `whole-word` | 压根没进类型过滤（非成员位点旁路 / 变量与属性路径） | **这是一张整词面，不是闭合类型集** |

- 只有 `anchor` / `typed` / `family` 可当「类型已过滤」的集合用；`whole-word`、`fail-open`、
  `budget-unjudged` 三者都**不是**"该落点不属于宿主族"的证据，混进去落点数会虚高几十倍
  （legacy-cms 实测同一锚点未过滤 205 hits → 过滤后 9 hits）。
- 预算信号有**两个**，语义不同（`docs/spec-typedref-budget.md` §4）：
  `refs.budgetSkipped=true` ＝ **整次查询放弃**，一条都没判；
  `refs.unjudged=N>0` ＝ 部分收窄，其中 N 条位点因额度未判（`basis=budget-unjudged`）。
  两者都意味着**该轮落点集不完整**，但只有前者意味着"完全没过滤"。
  `$/phpls/members` 侧同名两字段，读法一致。
- `workspace/symbol` 结果硬截断 200 条，真实规模问 `$/phpls/stats`，不要拿返回长度当索引规模。
- `workspace/symbol` 每条形如 `{"name","kind","file"}`：`kind` 是短标签（class/interface/enum/function/
  method/field/property/const/namespace），`file` 是**仓库相对路径**（可直接开）。
  **没有 `line`**：索引只存字节偏移，未打开文件的 `range.line` 是垃圾值，宁缺不错（`docs/spec-probe-symbol-attrs.md §2`）。
  按名查不到 ≠ 索引坏了——先确认该名字在仓库里真是符号（例：legacy-cms 的 `OrderModel` 只是变量名，模型类叫 `Order`）。

非标准只读出口（入参一律放在命令的 `query` 字段里，**那个字段本身是那段 JSON 的字符串**，内层引号要转义）：

- `$/phpls/members`：`{"host":"Acme\\Insurance\\Model\\Order","withRefs":true,"limit":N}`。
  命名空间分隔符在命令 JSON 里必须写**双反斜杠**，单反斜杠会让整条命令解析失败。
  返回的 `line` / `character` 是 **1 基**（响应自带 `lineBase` / `colBase` 声明口径），
  而位置类查询的**入参**是 **0 基**——两边口径相反，答案落盘前必须换算，否则整组偏移。
  `refs.items[*].basis` 与 `references` 同一套判据同源。
- `$/phpls/table`：`{"table":"<表名>","withFamily":true}`。按**表名**反查宿主模型类（索引期事实）。
  `via` 区分命中的是 `$tableName`（逻辑表）还是 `$trueTableName`（物理表）；
  一张表多个宿主（1:N）是正常返回，`classes: []` 表示没有任何类声明归属这张表；
  `withFamily` 打开后 `declaredBy` 追加声明者的全部后代（`inherited: true`）＝「哪些类实例出来的东西落这张表」。

已知缺陷（沿用第二轮 §5，未变）：`references` 曾按符号名聚合不做接收者过滤——现已由 `basis` 显式区分，
但 `whole-word` / `fail-open` 那部分仍等于旧行为；位置类查询仍不排除块注释内的代码。

### 术语撞车提醒（2026-12-18）

请求侧过滤位 `_phpls.scope`（取值 `"first"`＝只看一方代码，排除 `vendor/` 等依赖域）
与本文打分器的 **`--scope closed|open`（金标行的可穷尽性）不是一个东西**，别混用。

请求侧过滤位的**发法**（第五轮起可用，`docs/spec-probe-request-params.md` 已落地）：标准位点方法的命令
多一个顶层 `params` 对象，探针把它浅合并进请求体——

```
{"id":"r","method":"textDocument/references","file":"<绝对路径>","line":<0基行>,"character":<0基列>,
 "params":{"_phpls":{"scope":"first"}}}
```

- 与探针组装的 `textDocument` / `position` 撞键 ⇒ **该命令不发送**并报错（不静默覆盖也不静默丢弃）；
- `params` 用在 `workspace/symbol` / `didOpen` / `$/phpls/*` 上 ⇒ 逐命令报错（那些出口各有自己的通道）；
- 取值拼错（如 `"First"`）服务端**静默按"不过滤"执行**，不报错——自查办法是同锚点各发一条带/不带，
  再看 `$/phpls/stats` 的 `refsScopeFiltered` 是否等于被少掉的条数（实测 legacy-cms
  `vendor/ThinkPHP/Library/Think/Model.php:2190 where`：不带 3,585 hits（含 24 条 vendor）
  → 带 `scope:"first"` 3,561 hits、vendor 0、计数 `refsScopeFiltered=24`）。
- `textDocument/rename` 现在也走得通（`params:{"newName":"…"}`），但 A/B 不使用 rename，登记即可。

## 答案契约

**答案文件顶层就是一个数组**（打分器形态一，直接 `[{file,line}]` 解析）：

`/tmp/ab/<task>_<arm>_<rep>.json`

```json
[{"file":"shop/Controller/X.php","line":397,"why":"where(['sn'=>$v])"}]
```

- `file` 必须是**仓库相对路径**，`line` 必须 **1 基**（与金标同口径，否则整组判全漏）。
- 只收自己核实过原文的行；宁缺毋滥，误报会压精度，两者都要报。
- 过程元数据（自报检索次数、未尽事项）写旁挂文件 `/tmp/ab/<task>_<arm>_<rep>.meta.json`，
  **不得混进答案数组**：打分器对实际结果会递归收落点，塞进无关的 `file` / `line` 字段会虚增总数、压低精度。

## 开销账本

开销数字有两个来源，口径不同，不得混算：

| 口径 | 取值 | 可信度 |
| --- | --- | --- |
| `usage` | 子 agent 完成通知回传的 `tool_uses` / `subagent_tokens` / `duration_ms` | 高（平台记账，非自报） |
| `meta` | 答题方在 `.meta.json` 里自报的 `toolCalls` | 低（只作兜底） |

首轮实测：**Agent 通知确实回传 usage**，所以 token / 轮数 / 墙钟三项都可观测，本 harness 不依赖自报。
每个任务跑完立刻把 18 行（3 任务 × 2 组 × 3 rep）追加进 `/tmp/ab/usage.tsv`：

```
# task	arm	rep	toolCalls	tokens	wallMs
T1	bare	1	24	1346940	379450
```

`ab` 子命令自动读 `<dir>/usage.tsv`；某行缺失时该次运行退回 `meta` 口径，
组内出现两种口径即 `costSource=mixed` → `costComparable=false`，成本差不出数。
**账本漏记不会静默压低中位数**：缺样本的那次不进开销中位数（见 `TestAbMissingUsageSampleNotCountedAsZero`）。

## 打分与汇总

单次打分（调试用）：

```
/tmp/phpls-probe score --gold testdata/agent/golden/<task>.json \
  --actual /tmp/ab/<task>_<arm>_<rep>.json --tol 2 --kinds <白名单> [--scope closed]
```

整组中位数与差分（结论口径）：

```
/tmp/phpls-probe ab --dir /tmp/ab --gold-dir testdata/agent/golden --task T3 \
  --kinds definition,call,chain_anchor,receiver --scope closed --tol 2
```

金标文件按 `<task>.json` 命名，所以 v2 金标要用一个只放软链接的目录喂给 `--gold-dir`：

```
mkdir -p /tmp/ab/gold-v2 && ln -sf $PWD/testdata/agent/golden/T1.v2.json /tmp/ab/gold-v2/T1.json
/tmp/phpls-probe ab --dir /tmp/ab --gold-dir /tmp/ab/gold-v2 --task T1 <同上过滤参数>
```

金标有两条**独立**过滤轴，必须显式声明：
1. `--kinds`：`mechanism` 类是"为什么断链"的证据行，不是落点，计入分母会把召回算成假的低。
2. `--scope closed`：`closed` = 题目唯一决定的落点；`open` = "列出其它同类点"这类无边界枚举。
   把 open 混进分母，量到的是答题方与金标作者想到一起没有，不是理解能力
   （T3 首轮六个运行 recall 全等于 0.4706 且漏的是同一批 open 行，就是这个假象）。
   未标 `scope` 的行按 `closed` 处理，老金标不因新字段静默缩小分母。

kind 白名单：

- T1：`definition,read,write,call`（v1 金标 88 点；v2 见下）
- T2：`definition,call`（金标 7 点中 3 点是 mechanism，剔除后 4 点）
- T3：`definition,call,chain_anchor,receiver`（17 点中 9 点 closed、8 点 open）

每组 ≥3 次，逐项取**中位数**（不是均值），并同时报 min/max——不看区间的差分无法与噪声区分。

## 金标完备性（T1 的教训）

v1 的 88 点是"全文扫 + 人工核实"得来，事后用答题 extras 反查发现**分母本身就漏了**：
42 条被判"误报"的行里 36 条确实读写 `order.sn`，且 34 条只有裸跑组报出。
换 v2 金标（123 closed）重算，T1 recallPP 从 +11.36 缩到 +4.87。

因此本协议要求：

- 金标行必须带 `scope`，`open` 行不进召回分母；
- 金标增补只能来自**逐行读源码的判定**，判定口径写进 `golden/README.md`；
  答题产生的 extras 只作为再扫描的入口线索，不得直接当金标；
- 引用任一任务的差分前，先看该任务金标是否做过完备性复核（T1 已做 v1/v2 双口径，其余未做）。

## 有效性判据（先过闸再引数）

1. 打分器自检必须绿（`cmd/phpls-probe/score_selfcheck_test.go`：注入漏 3 点要报得出、空金标要判失效）。
2. 汇总层自检必须绿（`ab_test.go`：中位数非均值、一组全无效拒出差分、空答案记 0 分而非作废、
   缺开销样本不计 0、kind 与 scope 两轴过滤生效）。
3. 任一组的金标过滤后为空 → 该任务本轮不出数。
4. 任一组三次运行无一有效 → 差分不可算（`ab` 非零退出），不得引用。
5. 两组中位数相同 → 判 `no measurable difference`，不得凭单次印象说"有提升"。
6. 回归基线本轮不复现（闸门本身不变，数字随切片上移：第五轮起跑基线 = **206 例 / `REGRESSION pass=205` / `WIRE pass=202`（asserted 203）**；增长链 166/163 → 193 → 199 → 203 → 206，203 由 request-side filter 片带来、206 由 hover `declared in` 片带来（3 条 hover 例），主控已独立复跑两侧 harness，见 `testdata/agent/results/2026-12-18-request-filters/main-verification.md` 与 `2026-12-18-hover-wording/main-verification.md`）→ 桥本身状态存疑，数字只作参考不作结论。

## 第二轮增量（2026-12-18，结果见 `results/2026-12-18-round2/`）

1. **每组 5 rep（T1）/ 3 rep（T4）**，并补 **双侧置换检验**（20,000 次重排，seed 固定）：
   中位数差 |Δ| 落在置换分布里即判「效应与噪声不可区分」，不得写成"带桥略低"或"带桥略高"。
   首轮 T1 报的是中位差（−1.77pp 量级），本轮同口径 p=0.98 → 这才是可引用的阴性。
2. **逐字提示词入库**：`prompts/round2-<task>-<arm>.md`。两组只允许「额外工具」一段不同，
   题目/口径/契约段必须逐字相同（首轮未存档，无法复核这一点）。
3. **金标必须答案无关**：T1 用 v3（113 closed，入口是 846 行 `sn` 词元全扫而非答题 extras）。
   带答题入口的金标（v2 补收）只能引 recall，不能引 precision；v3 之后两组 precision 都可引。
4. **题目要先过「判别力预检」再跑**：若答案集能被一次 grep 完整枚举且逐行可判定（T4：25 行候选 / 13 行答案），
   裸组成本低于误收返工成本 → 该题对 recall/precision 无判别力，只能用于**成本口径**或**缺陷取证**。
   首轮 T2/T3、本轮 T4 都栽在这条上；跑 6–10 个会话前先手工估一下「候选面 / 答案面」比值。
5. **桥的已知缺陷（本轮由 3–4 个独立带桥会话报告 + 主控复现，引用差分前须知）**：
   - `references` 按**符号名**聚合，不做接收者类型过滤 → 同名异表调用混入（`Order::oneBySn` 带回 `RechargeOrder::oneBySn` 全部调用点）。
   - 位置类查询**不排除块注释内代码**：`RechargeOrderPaymentController.php:173`（在 169 行 `/*public function wxpay(` 注释体内）
     的 `definition` → `RechargeOrder.php:313`、`references` → 15 处、`hover` → 完整方法卡片；而 `workspace/symbol` 查 `wxpay` 无此符号
     → 缺陷在 buffer 定位解析路径，不在工作区符号索引。**候选回归用例**：注释块内调用点的三个位置查询应返回空。
   - `workspace/symbol` 硬截断 200 且被 in-tree vendor 淹没；`character` 写偏时静默返回无关结果（曾回传 ~34 MB 全仓 `function` 落点）。
   这些属**治疗组的真实状态**，不为提升分数而临时修补；据此得出的阴性结论才是"当前桥质量"的结论。

## 第五轮起的判别题闸门（2026-12-18 第四轮 T5 作废后新增）

第四轮六次运行全部 29/29 满分、Δrecall 中位 0.00pp、置换 p=1.000、桥独占 0。
该轮**不是**干净证伪，而是**无效测量**：题目在开跑前就注定出不了差分。以下两条闸门因此前置，
**任一不过 → 换题，不进会话成本**（一个会话 ~2–11 M token，浪费在满分题上不可回收）。

1. **桥漏闸门（硬性数字）**：冻结金标前先跑一次桥，取 `bridgeMissed = 金标 − 桥返回`。
   要求 `|bridgeMissed| ≥ 2` 才允许开跑。
   T5 当时测出 `bridgeMissed = []` 仍然批准开跑，等于把「判据① 桥独占 ≥2」写成结构性不可能满足——
   桥独占命中只能来自「金标有、桥没有」的点，那个集合为空时判据①必落空，与答题方能力无关。
   同理 `|bridgeExtra|` 过大（桥吐出大量非答案点）说明桥精度不足，可另立缺陷取证轮，但**不要**用它出 recall 差分。

2. **判别力预检改口径**：禁止再用「候选面 / 答案面」比值当预测量。
   T5 该比值 252/29 ≈ 8.7（远优于 T4 的 1.9），裸组仍三次顶满——比值只证明**候选 ≠ 答案**，
   不证明**裸组在行级判不动宿主**。
   正确的预测量是：
   `hardPoints = 答案点里需要跨函数 / 跨文件回溯才能定宿主的条数`（同函数内 30 行赋值链、
   或 `grep -rn` 后逐个读 5 行上下文就能定的，一律不算 hard）。
   门槛：`|hardPoints| ≥ 3`，且**最好 ≥ 金标规模的 20%**。T5 该数是 **0**，这就是满分的根因。
   枚举轴（穷尽度）与类型归属轴不重叠的教训见 roadmap §15，题型选择必须打在桥的优势轴上。

3. **组内方差披露**：第四轮 tool_uses 裸组 38→95、带桥组 30→106，n=3 的中位数不稳。
   引用任何比值型判据（token 比、墙钟比、uses 比）时须同时报 min/max，不得只报中位。
   若需要比值结论，rep 数提到 5，或改用均值 ± 极差。

4. **判据文字歧义在预登记时消除**：第四轮「token 比 / tool_uses 比 ≤ 裸组 × 0.7」的斜杠
   有「两者都须」与「任一即可」两种读法，事后不裁决、只登记。第五轮起写判据时逐条标明 `AND` 或 `OR`。

5. **臂对称口径（2026-12-18 拍板）**：`_phpls.basis` 与非标准出口的读法写进本文「桥的用法」，
   **两组发同一版本**。因此第五轮量的是「桥 + 说明书 vs 裸 grep」，结论主语必须是这个复合处理，
   不得表述为「桥的能力」。若后续要单独量桥，需另立一轮把说明书从治疗组里剥出去。

6. **提示词单一来源 = `prompts/`，不是 `tasks.json`（第五轮起新增）**：
   `tasks.json` 的 `question` 是摘要，实测与第四轮真实用词不一致（T4 两处措辞不同），因此它只是索引。
   每轮开跑前：
   - 从**本文当前版本**重新生成「桥的用法」段，不得沿用上轮存档文本——第四轮的带桥提示词里还写着
     「位置类查询前必须先 `didOpen`」，而该口径在同一天被第 6 步（调用锚 AST 闸门）作废，
     等于治疗组被额外要求了一次无必要的操作。这条是第四轮的**处理组 handicaps 之一**，
     引用那一轮时必须写进 caveat。
   - 产出 `arm-prompt-diff.txt`（两组提示词逐行 diff，只允许「额外工具」段与落盘路径不同），
     与答案一起存档；没有这个文件即视为本轮臂对称性未取证。

7. **判别力预检改为经验预跑，废除一切解析式预测（2026-12-18 第五轮 T6 之后新增）**：
   第四轮用「候选面/答案面」比值（8.7）预测判别力，裸组三次顶满；
   第五轮改用「`hardPoints` = 需要跨函数/跨文件回溯的答案点数」（14 ≥ 3），
   结果**六份答案有五份是同一组 14 行**、`bridge_only = 0`、Δrecall 0.00pp、p=1.0000
   （见 `results/2026-12-18-round5/README.md`）。
   两轮的共性错误：**用人类认知负荷当预测器，而被测对象可以无限次 grep + 读上下文**。
   因此第六轮起：
   - 冻结金标前先跑 **1 次裸组**（成本 ~2 M token），要求
     `bare recall ≤ 0.7` **OR** `bare precision ≤ 0.7` 才允许进入 6 会话成本；不过 → 换题或换轴。
   - 该预跑只用于**决定要不要花这轮的钱**，其输出**不得参与金标点位取舍**（金标必须继续答案无关）。
   - 解析式指标（比值、回溯深度、候选面规模）可以照算，但**只能当"为什么这题可能行"的说明**，
     不得再当作放行条件。
   - **预跑不需要新工具**（2026-12-18 实测，第五轮答案回放在 `/tmp/gate7`）：`ab` 只放一份
     `<task>_bare_1.json` 也能出数——`runs=1 valid=1`、`recallMed`/`precisionMed` 正常、
     `costSource=usage` 生效，只有 `delta.computable=false`（"带桥组 0 次运行"，正是我们要的语义）。
     所以放行命令就是：
     `probe ab -dir <预跑目录> -gold-dir testdata/agent/golden -task <T> -kinds … -scope closed -tol 2`
     读 `bare.recallMed` 与 `bare.precisionMed` 套 `≤0.7 OR`。
     注意两件事：预跑的 usage.tsv 要**预先写**（文件名即 `task arm rep` 三键，缺行会退回 `costSource=meta`）；
     预跑答案目录要和正式轮隔离，免得正式 `ab` 把预跑那份算成 bare rep1。
   - 同时禁止把**判别点示例写进两组共用的口径段**：第五轮我在口径里举了
     `M('Order')->query` 实跑 `policy` 的例子，等于把 14 个位点里的 2 个免费送给两组，
     这 2 点既不能记裸组能力也不能记桥功劳。陷阱要留在金标 `excluded` 里，不要出现在题面。

8. **每轮必须存档原始落点，不能只存 `ab_*.json`（2026-12-18 第六轮前新增）**：
   第三轮只留了汇总（里面有分数、**没落点**），于是打分器改 `collapse` 语义
   （`docs/spec-ab-gold-collapse.md`）时 T1/T3/T4 的历史漂移**无从复算**，
   开发期观测到的"T1 每轮少 4 命中"退化成不可复核的口头数字。
   ⇒ 存档面必须含 `<task>_<arm>_<rep>.json` 的**答案落点原件**（`meta` 同目录）+
   `md5sum golden/<T>.json`；做不到的轮次在 README 里显式写"本轮回评不可复算"。

9. **对照二进制一律 `git worktree add --detach … HEAD` 干净检出后构建（2026-12-18 新增纪律）**：
   并发切片共用构建时间窗，实测 `/tmp/phpls-server-budget`（预算棒）与更早 hovernil 棒的二进制
   md5 **逐字相同**（`b5073418…`）⇒ 拿"我的二进制 vs 它的二进制"根本区分不了两片改动，
   before/after 归因会串味。
   ⇒ 需要历史对照时从 HEAD 建 worktree 各 build 一份，用完 `git worktree remove`；
   **不许 stash、不许在工作树里来回改文件**（本机工作树长期有未提交的并行改动）。

10. **金标侧的落点簇约束（第六轮起，配合打分器 `collapse`）**：一个物理落点簇（同文件、行距 ≤tol 的
    传递闭包）在金标里**至多 1 行**——`collapse` 已能兜住重复，但留下重复等于把"靠 padding 抬分"
    的诱惑放回题面；同源家族（`BaseController` 系）不超过整卷 **1/3**，否则一次读通摊薄全卷。
    细则与实测证据见 `docs/spec-ab-gold-collapse.md` §5.6/§6。

11. **棒的交卷必须自带磁盘证据，主控只认目录实况（2026-12-18 第六轮前新增）**：
    同一批三根棒都报告"已归档到 `results/<轮>/`"，而 `ls` 显示目录**为空或不存在**
    （`results/2026-12-18-wave-rod-audit.md`）。⇒ 棒在收尾前必须在报告里贴
    `ls -la <归档目录>` 与每个交付文件的 `md5sum`，并且**报告里出现的每个路径都要能被 `ls` 到**；
    主控侧引用棒的任何结论前，先 `ls`/`find` 核产物存在性，再核数字。
    产物只在临时工作区（`~/tmp/**`）等于**没交卷**：临时区会被下一轮覆盖，
    且 `/tmp` 本机是配额 25,461MB 的 tmpfs，写进去随时可能静默丢。

12. **闸门 8「脚本预跑闸」：出卷方必须先自己写一遍裸组会写的脚本并打分（2026-12-18 第七轮前新增）**：
    两次真实裸组预跑都在 `extends` 链卷上拿满分（sheet12 `1.0/1.0`·19 调用；
    密度加固版 reserve `1.0/1.0`·**13 调用**，`docs/spec-round6-gate7-realpilot.md` §6），
    而合成 A/B 档基线只报出 `0.5`／`0.75`——差距的原因是**合成基线假设裸组只会"grep 一个词挑一个候选"，
    真实裸组会批量 `grep` 出全仓 `namespace`/`use`/`class X extends Y` 自己建一张继承表**。
    ⇒ 从此放行前置：出卷方必须**实际写出并跑完**"裸组最可能写的那条脚本"
    （批量抽符号 → 建关系表 → 逐位点求解），把脚本源码、stdout 和 `probe score` 原始输出随档；
    **该脚本的 recall 与 precision 都 ≤0.7 才允许申请真实会话**。
    脚本写不出来（说明答案无法由确定性文本推导）= 通过；写得出且满分 = 该轴作废，不许再用"再加密度/再加跳数"糊。

13. **闸门 8 只认 agent 风格脚本；成本口径另有判据**（2026-12-18 axisD 判负后补，替代第 12 条里
    "A/B/C 三档"作为放行判据的用法）。出卷方仍可写 A/B/C 档描述陷阱，但**放行只看那条
    "批量抽符号 → 建关系表 → 逐位点求解"的脚本**：脚本 recall 或 precision >0.7 ⇒ 该轴作废，
    直接换轴，**不许用"再加密度/再加跳数/换个约定"重试**。
    依据：`results/2026-12-18-axisD-magic/` 同一张卷 A/B/C 全 0.0、脚本 `1.0/1.0`（46/46 逐行精确）、
    真实裸组两次同链题族也 `1.0/1.0`。
14. **规模/成本轴（α）豁免第 12/13 条的满分判负，改过成本闸**。此类卷的判据不是对错而是代价，
    所以闸门 8 脚本**允许**满分，但必须同时交：
    ① 脚本 stdout 的原始命中行数与字节数（≈ 裸组需搬进上下文的证据量下界）；
    ② 金标行数 ≥80、脚本内部原始命中 ≥800；
    ③ 预注册的记账路径：`~/.qoder-cn/projects/<project>/<sessionId>.jsonl` 每轮 `message.usage` 的
    `credits` / `billable` / `context_usage_ratio`（`input_tokens`/`output_tokens` 恒 0，**不得**拿
    自报 token 冒充平台数）。发射前在 `usage.tsv` 预登记，交卷后按 sessionId 回读补账。
    命中量与成本下界不达标的 α 卷同样作废。

15. **主控侧复核统一走 `testdata/agent/sheetcheck.py`**（2026-12-18 起）。出卷棒的自检脚本**不作为放行依据**；
    主控用该工具复核 G1 文件存在 / G2 行原文逐字 / G3 落点真声明 / G4 宿主类不送分（**按题头声明的目标方法**判定，
    拿位点行的 `->m(` 猜目标会把 `unicode_decode` 那种嵌套调用误判成送分题）/ G5 金标自洽 / G6 路径成分级零泄漏。
    工具自身由 `testdata/agent/sheetcheck-nc.py` 的六条**逐闸变异负控**钉住（每道只破坏一个闸，必须只点亮该闸；
    两份基准卷 axisD 与 reserve 必须保持 0）。**新加或改闸门必须补对应负控，否则视同无牙**。

16. **列举/规模轴（α 型）的闸门口径与 `--mode enum`（2026-12-18 第七轮新增，同受第 15 条约束）**：
    α 卷题面**不点位点**（"列出全部位点"），G2/G3/G4 三条以"题面含 `- path:line — 原文` 且落点是方法声明行"为前提，
    在 α 上结构性失配（实测 `sites parsed from question: 0`、G3 报 87/87 红）。
    ⇒ 此类卷走 `sheetcheck.py --mode enum`，闸门改为**只审金标自身**的七道：

    | 闸 | 判定 | 反例（变异负控必须点亮它） |
    |---|---|---|
    | E1 | 金标 file 在语料且 `1 ≤ line ≤ 行数` | 行号推到 EOF 之外 |
    | E2 | `line_text` 与语料该行一致：**逐字或为该行的前缀**都算过（金标有 240 字符截断件，实测 α 有 13 条被截；按字节切还会让 CJK 行截到 239 字符）。**下游分类脚本注意**：截断会让 `rawsql` 行在自己的 `line_text` 里看不见列名（实测 3 条，字符偏移 273/379/534）⇒ 任何按 `line_text` 判"列名是否在行上"的口径必须先回读语料原文，见 `results/2026-12-18-round7-axis/inject-feasibility.md §4` | 改 `line_text` 中段四个字符 |
    | E3 | 落点行确是 SQL 消费行：本行有 ORM 动词，或本行是原生 SQL 串且含目标列，或语句窗口内有动词且本行含目标列 | 落点推到窗口外的普通行 |
    | E4 | `kind/op` 与语句角色自洽：`write` 行或窗口内必有写动词，`read` 行不得只剩写动词 | 把一条 read 翻成 write |
    | E5 | 闭集边界：金标不落 `vendor/`、`ThinkPHP/`（题面已排除），且必须落在题面声明的一方目录内 | 塞一条 vendor 行 |
    | E6 | 零泄漏：题面不得出现金标 basename、`basename`+行号同现，**也不得出现金标行数/读写数的原值**（列举型卷泄漏 87/71/16 等于送分母） | 题面追加"（共 87 处）" |
    | E7 | 金标自洽 + 对账：同文件行距 ≤tol 的簇**至多 1 行**（第 10 条在 enum 轴的镜像）、单文件占比 ≤1/3、`goldStats` 里 `goldRows/read/write/files/goldClusters/excludedRows/interproceduralExcluded/grepInvisibleLandingLines` 与实数复算相符 | 只改 `goldStats.goldRows` 一个数字 |

    **口径纪律**：E7 的"实数复算"以 `gold['locations']` 与 `excluded[]` 为准，`goldStats` 只是它的影子；
    影子与本体不符时**改影子不改本体**（改本体=换金标，第 7 条禁止）。
    列举轴的成本闸另见第 14 条①②③，不在 sheetcheck 内判。
    **负控级联说明**：E2/E3/E4 对 E1 已判定的坏行直接跳过（一条坏行只点亮一闸），唯一允许的级联是
    E1 的坏行同时让 E7 的 `goldClusters` 影子对账亮（行号变了簇数就变）——实测负控表
    `results/2026-12-18-round7-axis/sheetcheck-nc.txt` 里 `E1_line_oob` 行的 `E7=3（基线 2 + 1）` 即此。
    实测基线：axisD 与 reserve 的 `--mode auto` 走 locate，TOTAL 保持 0；α 的 enum 基线 TOTAL=**2**
    （两对同文件行距 ≤tol 的簇，第 10 条镜像闸的已登记残留，金标冻结后不改本体）。

17. **答题会话必须跑在"无项目记忆注入"的工作区，且每轮要做桥暴露扫描（2026-12-18 第七轮新增）**：
    第七轮实测（`results/2026-12-18-round7-axis/bridge-exposure-scan.md`）：答题会话若建在本项目 slug
    （`-home-zzm-Java-phpls-netbeans`）下，平台的 auto-memory 索引会作为 **attachment 注入父子全部会话**，
    而该索引里写着 `$/phpls/members`、`$/phpls/table`、`_phpls.basis`、历轮结论与"裸组预跑 recall ≤0.7 才放行"这类
    **实验内部信息**（单会话实测 66 KB）。本轮后果核查＝**未成真泄漏**：三条裸臂的 `tool_use` 里
    零次出现 `phpls-probe` / `$/phpls` / `freeze2`（只有写出答案目录 `r7pilot/ans` 的路径命中关键字），
    裸组答案与 meta 零桥字样，金标的 basename/行号也未进 attachment ⇒ 成本差仍归因于"有无桥能力"，
    但**对照组知道桥存在**这一点本身破坏单盲，且注入量对两侧同量摊进成本。
    ⇒ 今后各轮执行要求：① **跑数期间冻结项目记忆写入**（含 `MEMORY.md` 索引行）——实测我编辑的记忆索引
    会**实时注入仍在跑的答题会话**，bridged1 直接从我账本里的 recall 数字反推出"confirms this is the bridged arm"
    （单盲被我的记账动作破坏，证据 `results/2026-12-18-round7-axis/bridge-exposure-scan.md §2`）；
    台账写仓库文件，跑完再同步记忆。② 答题会话优先建在**空记忆工作区**（新目录或无 MEMORY.md 的 slug）；
    若受工具限制必须留在本项目，则发射前把本轮相关记忆索引行临时移出并在 runlog 登记；
    ③ **提示词去掉臂名**：实测三份 bare 只含 ASCII `bare`（文件名）、三份 bridged 含中文"带桥组"×3 与"裸组"×1
    ⇒ 治疗组知道自己被试且知道对手，对照组不知情，方向上对成本轴反我。改为"只读排查 + 输出契约"的中性表述，
    输出文件用无信息位编号，臂映射只留主控侧表；④ 交卷后跑 `testdata/agent/bridge_exposure_scan.py`
    并把 `.txt` 随轮存档（只解析非 attachment 的 `tool_use.input`）：**动作命中才作废该臂，知情只登记偏差**；
    治疗组命中数为 0 的臂标 `SUSPECT`（测的是裸行为），中位数**仍按预登记全样本算**、另并列"仅合规臂"敏感性口径，
    两个数都报、不挑（换样本＝第 7 条禁止）。
    ⑤ **治疗组的桥调用还要核"时序"与"二进制一致性"**（同日 20:5x 复扫后补写）：交卷后重跑扫描时，除命中数外
    必须登记 **首次触桥发生在第几个 assistant 回合**（占比）与 **实际执行的二进制路径是否＝预登记件**。
    第七轮实测 bridged1：4 次命中全在 transcript 尾部——226 个 assistant 回合里第 **201** 回合才回头找桥（89% 处）、
    第 **212** 回合才发出**唯一一次真实查询**（94% 处），
    且它 `cd ~/tmp/r7pilot` 后跑的是 **`./freeze/`（v1 残件：probe `dae3c658…` / server `19d277eb…`）**
    而非提示词里写的 `freeze2/`（v2 六臂实发件：probe `83f0252e…` / server `c9c45e1e…`）
    ⇒ 该臂既"晚启动"又"换了治疗量"，是治疗组内部的**双重偏差**，比"零命中"更隐蔽：命中数看着合规。
    扫描器 `--expect <预登记路径片段>` 时：有命中但无一条含该片段 ⇒ 报 `PATH_MISMATCH`；
    首触占比 > 0.6 ⇒ 报 `LATE`。两类都**不作废**（动作真实发生），但与 `SUSPECT` 同等进"仅合规臂"敏感性口径。
    另注：命中数只算 `tool_use`，其中 `Write` 到答案文件里的桥字样属"自述"而非"调用"，
    读输出时应按 `name` 区分（本轮 bridged1 的 4 次里只有 1 次是真实 `Bash` 查询）。
    ⑥ **治疗组有效性看"剂量"，不看"是否碰过桥"**（同日 20:5x 补）：第七轮三臂**真实桥查询只有 1 / 2 / 3 次**
    （对手 116–475 次总调用），rep2/3 在第 14 / 第 10 回合"确认桥存在"后就退回 grep，rep1 更到 89% 回合才问一次
    ⇒ 该轮成本轴实际测的是"**给了出口但几乎不用**"，既没测出口能力也没测充分使用的收益。
    ⇒ 下轮起：发射前登记 `N`（治疗组每臂最少真实桥查询次数，建议按"候选表宿主数"定，本轮＝27 文件/3 宿主 ⇒ `N≥3`），
    并在 prompt 里写明"每确认一个表宿主先查一次桥再 grep"；交卷后不足 `N` 的臂**不进成本比、只登记**
    （这是**有效性前提**，与⑤的"不作废"不同：⑤管的是数据可信，⑥管的是治疗量是否发生）。
    ⑦′ **冻结件目录必须"一次一批、建完即读、禁止原地重建"**（23:3x 补，代价实测）：
    第七轮跑数期间，另一会话调用 `testdata/agent/impact-posctl.sh` 把正在被取证使用的
    `r8impact/freeze3` **原地重建**（probe md5 `26bf0…`→`c2902da…`），该批取证当场失去可比性。
    脚本已改为：默认写到 `freeze-<src_commit>` 新目录、建后 `chmod 555`、已存在即拒写（退出码 4，
    需 `FORCE_FREEZE=1` 才覆盖）、缓存目录随冻结件同名。
    ⇒ 任何跨会话/跨棒引用的二进制，**引用时必须同时引它的 md5 与 src_commit**，只引路径不作数。
    ⑦ **跑数目录里只允许存在一个版本的冻结件**：第七轮 `r7pilot/` 并存 `freeze/`（v1 残件）与 `freeze2/`，
    bridged1 捡走了旧的那对 ⇒ 发射前把历史冻结件移出目录（本轮已改名为 `_retired_freeze_v1`），
    并用 md5 断言"prompt 里的路径＝在场的那对二进制"。
18. **`$/phpls/impact` 的读法纪律（2026-12-18 建片随出口落地）**：
    契约见 `docs/spec-impact-exit.md` §3，这里只钉**用出口时最容易踩的四条**——
    ① **入参只走 `query` 字段的裸 JSON**（同 `$/phpls/members`/`table`）。写成顶层键
    （`{"id":…,"method":"$/phpls/impact","table":"order"}`）会被探针 `json.Unmarshal` **静默丢弃**、
    回一个 200 式的空答（§8.1 实测）；服务端现在会在响应里补 `warn:"unknown-keys:[…]"`，
    **看到该 warn 就是命令写错了，不许当"没有位点"读**。
    ② **`total` 是截断前命中数**，`returned`/`len(sites)` 才是本次给的条数；
    `budgetSkipped=true` ＝ 候选文件触线性扫上限**整次放弃**，`unjudged>0` ＝ 有文件没解析成，
    两者语义照抄第 6 条（整次放弃 vs 额度内没轮到），不得混用、不得拿 `[]` 当"该表无位点"。
    ③ **`openTotal` 是闭集的边界，不是漏报**：跨过程注入（`$w = $this->helper()` 之后 `->where($w)`）
    按 §9.1 不判定但必须计数。任何"出口召回 X，说明全仓影响面是 X"的表述都必须带上 `openTotal`。
    ④ **A/B 用本出口前必须先过 §7.1 出口级正控双 0.9**（`gold-alpha.json`，`-tol 2 -kinds read,write -scope closed`，
    与第七轮六臂同一把尺）；出口自身不达标就**不许发射第八轮**（省 6 会话成本）。
    正控跑法固化在 `testdata/agent/impact-posctl.sh`（冻结件目录 `freeze3/` 只留一个版本，第 17 条⑦）。

19. **金标有错时的处置程序：登记差分、双口径报数，不改本体（2026-12-18 第八轮前置新增）**：
    第七轮 α 的 `gold-alpha.json` 在出口复算中被逐行源码复核出 **18 条真位点被误挡**
    （6 条 `excluded[].reason` 与源码直接矛盾，12 条整漏），登记为
    `testdata/agent/results/2026-12-18-round7-axis/gold-differential-r8.md`（判例 C 第 ⑦ 例，第 ② 例复发）。
    ⇒ 处置纪律：① **冻结件一字不动**（换金标＝换题，第 7 条；历史分数须保持可比）；
    ② 差分件只放 `results/`，**严禁进 `golden/`**，防与冻结件混淆；
    ③ **两个口径都要报，不许挑**：正式口径仍对冻结金标（本次 0.9412 / 0.8163），
    差分口径供能力判读（本次 0.9515 / 1.000）；
    ④ **禁止用出口输出反推差分**——每条差分必须给"语料里的另一行"作依据（进袋行 / `use` 解析行 / `FROM` 子句），
    且判定流程必须能推翻出口输出（本次就推翻了 4 条，判为出口误报并要求实现拦截）；
    ⑤ 重冻结金标（吸收差分）需**用户裁定**，并在 roadmap 登记"此前所有 `gold-alpha.json` 分数不可比"的范围；
    ⑦ **v2 尺的位置与用法（2026-12-19 00:2x 落地）**：新版本尺冻结在
    `testdata/agent/golden-v2/gold-alpha.v2.json`（**不进 `golden/`**，与 v1 物理隔离），
    生成器 `scripts/build-gold-v2.py`，冻结说明 `golden-v2/FREEZE-NOTE.md`。
    任何轮次引用它**必须同时引 v1 数字**；闸门 9 的 10% 阈值按 **superseded 口径**计算
    （被 locations 吸收的矛盾不再计数），实测 v1＝26 条、v2＝2 条（1.6%）。
    第八轮 recall 前提按 B3：`|Δrecall| ≤0.05 且两臂各自 ≥0.75`，不再是绝对 0.9。
    ⑥ `sheetcheck.py` E 组新增一条待办：`excluded[].reason` 断言"无赋值源"时，
    必须能在同函数 ±30 行内证实不存在 `'col' =>`，否则亮闸（本次 6 条矛盾理由全是套模板写出来的）。
