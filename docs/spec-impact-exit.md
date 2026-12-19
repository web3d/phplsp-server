# spec：`$/phpls/impact`（列级影响面出口）+ 把框架约定编进成员解析

> 日期：2026-12-18（20:3x CST）｜ 棒次：round-7 成本轴的两个降本点设计
> **纯设计文档：本片零代码改动。** 不动 `internal/**`、`cmd/**`、`testdata/**`、`Makefile`、
> `docs/spec-agent-comprehension-roadmap.md`、`testdata/agent/AB-PROTOCOL.md`、`server/test/cases.json`。
> 上游：`docs/spec-round7-cost-axis.md`（判据与成本账本口径）、
> `docs/spec-table-usage-sites.md`（表级位点面，本片在其上加"列"维度）、
> `docs/spec-r1-model-prop-injection.md`（魔术属性注入的接收符侧，本片在其上加"合并优先级"维度）、
> `docs/spec-agent-protocol-extensions.md` §2（`$/phpls/*` 的合法性与四条红线）。
> 语料（严格只读）：`/example/corpora/legacy-cms`、`/example/corpora/pms-fork`。
> 临时产物目录：`~/tmp/r7impact/`。

## 0. 一句话与红线

第七轮唯一活着的轴是**成本轴**：同一 recall 门槛下比 credits 中位数
（`docs/spec-round7-cost-axis.md` §3）。本轮实测给出两处"答案可推、但推的代价高"的题面：
legacy-cms 的**表列影响面**（`gold-alpha.json` 的 `goldStats`）与禅道的 **ext/model 合并覆盖**
（`main-verification.md` §2-C1）。本片为这两处各设计一个桥侧降本点：

- **A：`$/phpls/impact`** —— 输入"表.列"（或模型类.属性），输出该列进入**真正发往 DB 的那条 SQL** 的
  全部位点，四态分列（谓词 / 写入值 / 投影列 / 原生 SQL 串），每条带 `form` / `stmt` / `confidence`。
- **B：框架约定进解析** —— 把"运行期到底哪一条声明生效"这件事从 agent 的上下文里搬到索引/查询期：
  B1 禅道 `ext/model` 合并覆盖（含"哪些子目录不参与合并"），B2 魔术属性注入与表归属链。

红线（四条沿用 `spec-agent-protocol-extensions.md` §2 的精神）：标准面语义与字段一字节不改；
新出口只读、不 ensureDoc、不回填索引；空集回 `[]` 不回 `null`；**约定推出来的东西必须带溯源字段，
不许伪装成"类型已背书"**（对齐 `AB-PROTOCOL.md:63-76` 的 basis 读法与 `spec-r1-model-prop-injection.md` §3.3
"不新增 basis 对外取值"的既有承诺）。

---

## 1. 问题定界（每条数字标取证据）

### 1.1 为什么是这两处

`docs/spec-round7-cost-axis.md:85-88`（同 `main-verification.md:86-88`）：

> "文本可推但**推的代价高**"的题面正是成本轴有动态范围的地方——裸组要答对合并轴必须先读
> `router.class.php:1422` + `getModuleExtPath` + `helper::ls` 才知道 `class/` 子目录不参与合并；
> 桥可以把这条约定预计算掉。⇒ α 卷应优先取这类"约定在框架深处"的位点族。

也就是说：本片不是"再加一条查询出口"，而是**把两处已实测的固定阅读税搬到进程外**。

### 1.2 靶面 A —— legacy-cms `order.status`（磁盘既有金标 + 本次复算）

金标：`testdata/agent/results/2026-12-18-round7-axis/gold-alpha.json`（`task=T7-alpha-order-status`，
`repo=/example/corpora/legacy-cms`，`method` 字段声明"未使用 phpls 桥的任何输出"）。
规模账在 `testdata/agent/results/2026-12-18-round7-axis/alphaspec.json` 的 `goldStats`：

| 量 | 值 | 来源 |
|---|---|---|
| 金标行 | **87**（read 71 / write 16） | `alphaspec.json` `goldStats.goldRows` |
| 打分簇（tol=2） | 85 | 同上 `goldClusters`；并簇对：`app/insurance/Model/Order.php:906/907`、`api/Controller/Auser/Order.php:801/802`（见 `alphaspec.json` `scoringNote`） |
| 跨文件 | **27** | `goldStats.files` |
| **落点行本身不含 `status` 字面量** | **49 / 87** | `goldStats.grepInvisibleLandingLines` |
| 朴素 grep 面（token `status`） | **2,107 行 / 379 文件 / 281,655 字节** | `goldStats.rawGrepHitsForToken` / `grepSurfaceFiles` / `grepSurfaceBytes` |
| excluded | **102 条**，其中本次按 `kind` 实测 `open-interprocedural` = **88** 条、无 `kind` 键的人工否证/别表/注释行 = 14 条 | `goldStats.excludedRows`；**同一桶三处记数不一致（87 / 88 / 85），见 §4.4 第 7 条** |
| 条件守卫行 | 4 | `goldStats.conditionalGuardRows` |
| 判据的"进入 SQL"四态 | 谓词 / SET·INSERT 值 / 投影列 / 原生 SQL 串 | `alphaspec.json` `question` 判据第 2 条（`gold-alpha.json` `criterion` 同文） |

**本次复算**（脚本 `python3` 读 `gold-alpha.json`，只读；口径 = `locations[].form` 首段 / `line_text` 是否含 `status`）：

```
form 分布（87 行）  literal 29 · inject:where 22 · inject:order 12 · rawsql 6 · proj 6
                   inject:tempWhere 4 · inject:orderWhere 4 · inject:orderParams 2
                   inject:params 1 · inject:buyWhere 1
grep 不可见行 49 的构成  inject:where 22 · inject:order 12 · inject:tempWhere 4 · inject:orderWhere 4
                         rawsql 3 · inject:orderParams 2 · inject:params 1 · inject:buyWhere 1
多行语句位点 49 条，最大 stmt 跨度 14 行（金标扫描上限 15 行，见 gold-alpha.json `completenessAudit`）
```

⇒ **A 的输出契约必须能承载"注入变量名 + 注入行"**：39/49 的 grep 不可见行是 `inject:<var>@<line>` 形态，
剩下的 3 条 `rawsql` 是"SQL 串在更早行、执行动词在别处"。这两类都不是"grep 列名"能见的。

### 1.3 靶面 B —— 禅道 ext/model 合并覆盖（本次实测，只读）

语料 `/example/corpora/pms-fork`。**本次普查**（`python3` 直读目录树，未写入）：

| 量 | 值 |
|---|---|
| 存在 `module/<mod>/ext/model/` 的模块 | **12**（action admin client common dept im message misc project tree user webhook） |
| 深度 1 的 `module/<mod>/ext/model/*.php` | **11** 件 |
| 这 11 件里**含 `class` 声明**的 | **0**（⇒ 它们是"无类声明的合并片段"，与 `spec-r1-model-prop-injection.md` §0.3 一致） |
| `ext/model/` 下的子目录种类 | 只有 **`hook/`（3 个模块：action common message）** 与 **`class/`（3 个模块：admin im message）** |
| `ext/model/hook/*.php` | 4 件 |
| `ext/model/class/*.class.php` | 3 件 |
| `extensionLevel` | **1**，`config/config.php:102`（本次实测：根目录**无** `config.php`，路径是 `config/config.php`；见 §4.4 更正） |

**loader 规则（逐条带行号，本次核过源码）**：见 §4.1。

### 1.4 取证据范围声明

- **磁盘既有产物**（照抄，不重新解释）：`alphaspec.json` / `gold-alpha.json` / `gold-magic.json` /
  `mini-gold.json` / `main-verification.md` / `slice-report.md` / `gates.md` / `spec-round7-cost-axis.md`。
- **本次实测**（2026-12-18 本棒，全部只读）：§1.2 的 form 复算、§1.3 的 ext/model 普查、
  §2 的三次 probe 调用（含 §2.1 的静默空返回取证）、§6 的字节/次数账、§4.1 引用的框架源码行号。
- 二进制：`~/tmp/r7scale/phpls-probe` md5 `74cda1da3de79c6609ffe637d62f4f40`、
  `~/tmp/r7scale/phpls-server` md5 `6cb284af0cfc8a6406ef6e5fb5d079f4` ——
  与 `alphaspec.json` `binaries` 登记的 round-7 注册件逐字节同名同 md5，故 §2 的现状取证对得上本轮基线。
- 语料零写入、零 git 操作已核对（本棒只在 `~/tmp/r7impact/` 落临时件）。
- **Go 源码行号的时效声明**：本棒取证时段（20:1x–20:2x CST）该仓工作树正被另一棒并发改动
  （`git status` 有 25 个已跟踪文件处于修改态，含 `internal/lsp/server.go`、`cmd/phpls-probe/main.go`）。
  本文里的 Go 侧行号一律**以符号名为准、行号次之**，均取自该时刻的工作树；
  建片时若行号漂移，按符号名重定位，不许把漂移当成契约变化。PHP 语料的行号不受此影响（只读、未改动）。

---

## 2. 现有出口为什么不覆盖（实测，不是推断）

命令口径一律按 `AB-PROTOCOL.md:40-119`（`$/phpls/*` 的入参放 `query` 字段的裸 JSON）。

### 2.1 表级 ≠ 列级：`$/phpls/table` 给不出"这一列进了 SQL"

本次实测（legacy-cms，1 次调用）：

```
{"id":"tbl","method":"$/phpls/table","query":"{\"table\":\"order\",\"withFamily\":true,\"limit\":200}"}
→ classes 1（Acme\Insurance\Model\Base\Order，via=tableName，declaredBy 合计 3）
→ sitesTotal 15  sitesTruncated false  结果 JSON 4,232 字节
   kind: sql 6 · factory 5 · declaration 3 · table 1
   basis: anchor 7 · fail-open 6 · family 2
```

而 A 的金标是 **87 条列级位点 / 27 文件**（§1.2）。差的 72 条不是噪声，是**判据不同**：
`sites` 答的是"这行把一个语句绑到了 `order`"，A 答的是"这一行把 `status` 带进了那条 SQL"。
既有 spec 已把这层缺口写明并**故意不做**：

- `docs/spec-table-usage-sites.md` §4：句柄类名 ≠ 落表（`M('Order')->query($sqlStr)` 实落 `policy`），
  `via=normalize` 只声称绑定、不声称落表；
- 同文 §7 明确不做第 2 条：**"SQL 串里的列名同名不误收（只在关键字后取 token）"**、常量/变量数据流不产位点；
- 同文 §7 第 3 条：不做同函数 `$sqlStr` 末次赋值的数据流追踪 —— 而这正是金标 3 条
  "rawsql 且落点行不含 token"（如 `admin/Controller/ReportController.php:240`，`stmt=[238,240]`）需要的能力。

⇒ **`sites` 是 A 的必要输入面，不是 A 的答案。** A 要在其上补"列 → 谓词/写入/投影/原生串"的四态归因。

### 2.2 声明面 ≠ 生效面：`$/phpls/members` 答不出"哪条声明运行期活着"

本次实测（zentao，1 次调用）：

```
{"method":"$/phpls/members","query":"{\"host\":\"imModel\",\"name\":\"getServer\",\"limit\":20}"}
→ total 2：imModel @ module/im/model.php:575 ; xuanxuanIm @ module/im/ext/model/class/xuanxuan.class.php:73
```

按 §4.1 的 loader 规则，`$this->im->getServer()` 运行期生效的源码声明是
**`module/im/ext/model/xuanxuan.php:12`**（`mini-gold.json` 第一簇的金标行），而它**不在返回里**——
因为该文件是无 class 声明的合并片段，索引无从把片段里的方法挂到 `imModel` 上。
返回里的两条既没有 `basis`/`live` 之类的区分字段，也没有"谁被谁覆盖"的信息。
同一次调用里 `workspace/symbol query=getServer` 只回 1 条 `{file:"xuanxuan.php", name:"getServer"}`
（文件名歧义，且漏了 `imModel::getServer`）——两个出口各偏一侧。

⇒ **`$/phpls/members` 与 `references` 的结构是"按名/按宿主列声明"，不是"按运行期合并序判定生效声明"**。
B1 补的正是这层判定，且必须显式带溯源（§4.2）。

### 2.3 R1 只补接收符类型，不补方法归属优先级

`docs/spec-r1-model-prop-injection.md` §3.3：R1 的产出是"把 `$this-><prop>` 的接收符类型补成候选模型类"，
候选链 `ext<prop>Model → <prop>Model`（§3.2 判据 6），且 §0.3 已实测本 fork 真命中链只有最后一级。
所以 R1 之后 `$this->im->getServer()` 的接收符是 `imModel`（正确），
但**方法落在哪一行仍由 §2.2 的声明面决定 ⇒ 错答 `module/im/model.php:575`**。
R1 §9 已把"约定推出来的接收符会以 `basis=typed` 出现"登记为诚实性缺口而不动；
B1 不得再往 `basis` 枚举里塞新值（§4.2 用**新增平级字段**表达）。

### 2.4 小结

| 缺口 | 现有最近出口 | 为什么不算覆盖（实测/条文） |
|---|---|---|
| 列 → SQL 位点（四态 + 注入行） | `$/phpls/table` `sites` | 表级 15 条 vs 列级 87 条；`spec-table-usage-sites.md` §7.2/§7.3 明确不建模列名与 SQL 串追踪 |
| 注入变量的消费行判定 | `textDocument/references` | 位点按符号聚合，不含"数组键 → 动词行"的函数内传递（gold `form=inject:*` 39 条） |
| 合并后哪条声明生效 | `$/phpls/members` | 实测漏 `module/im/ext/model/xuanxuan.php:12`（§2.2） |
| 子目录是否参与合并 | 无 | `class/` 参与 `loadExtension` 但不参与合并；`hook/` 参与合并但只改方法体（§4.1） |
| 魔术属性 → 模型类 | R1（`internal/semantic/receiver.go:729-749`） | 已覆盖接收符；未覆盖成员归属与 ext 优先级（§2.3） |

---

## 3. A ——`$/phpls/impact` 出口契约

命名从 `$/phpls/impact`（`impact` = 列的影响面）。与 `docs/spec-agent-comprehension-roadmap.md`
和现有代码无同名冲突（本次 `grep -rn "impact" internal/ cmd/` = 0 命中）。

### 3.1 入参（全部放 `query` 字段的裸 JSON，见 §8.1 的坑）

```json
{"table":"order","column":"status","limit":200,"withHost":true,"guard":"all"}
```

| 键 | 必填 | 语义 | 口径依据 |
|---|---|---|---|
| `table` | 二选一 | 逻辑表名（`$tableName`）或物理表名（`$trueTableName`） | 与 `$/phpls/table` 同判据：`internal/lsp/table.go:105-111` 的 `via=tableName/trueTableName` 两分支；legacy-cms `DB_PREFIX` 为空串（§5.4） |
| `column` | 是 | 列名原文，大小写不敏感比较；**不做驼峰/下划线归一**（避免与 `parse_name` 链混叠，见 `spec-table-usage-sites.md` §3.2） | gold `sym` 字段形态 `order::status`（`gold-alpha.json` 每条 `locations[].sym`） |
| `host` | 二选一 | 模型类（限定名或短名），由服务端经表归属链还原成 `table`。命名空间分隔符必须**双反斜杠**（`AB-PROTOCOL.md:86-87`） | `spec-agent-protocol-extensions.md` §3.1 members 的 `host` 同法 |
| `withHost` | 否 | 打开后每条位点补 `host`（所在类限定名）与 `func`（所在函数名）；关闭时省键 | `internal/index/table_sites.go:18` 已存 `Host`；`func` 需新增 |
| `guard` | 否 | `all`（默认）/ `unconditional`（只回无条件进入的位点） | 见 §5.2 —— 金标 `guard` 实测有三值 |
| `limit` | 否 | 默认 `symbolResultCap=200`；**两阶段计费**（先全量计总数再截断，被截条目不付昂贵动作） | `internal/lsp/table.go:96-99`；`spec-table-usage-sites.md` §2 末条 |

`table` 与 `host` 同时给 ⇒ 报错不猜（`via` 二义性会污染读端）；两个都不给 ⇒ 回空对象（`query:""`）
短路，语义同 `internal/lsp/table.go:91-95` 的空串短路。

### 3.2 出参与字段字典

```json
{"query":{"table":"order","column":"status"},"lineBase":1,"colBase":1,
 "total":87,"returned":87,"truncated":false,
 "hostResolved":[{"host":"Acme\\Insurance\\Model\\Base\\Order","via":"tableName","file":"app/insurance/Model/Base/Order.php","line":52,"inherited":false}],
 "counts":{"predicate":59,"write":16,"projection":6,"rawsql":6,"unknown":0},
 "budgetSkipped":false,"unjudged":0,
 "sites":[ … ]}
```

`sites[]` 每条（字段名**刻意与 `gold-alpha.json` `locations[]` 对齐**，映射见 §3.5）：

> `counts` 那五个数是**本棒按 §3.3 归一表从 87 行真金标算出的应有分布**：
> `predicate 59` = `literal` 的 25 条 read + 六种 `inject:<var>@` 谓词形态 34 条；
> `write 16` = `literal` 的 4 条 + `inject:order` 12 条；`projection 6`；`rawsql 6`；合计 87。
> 与 `alphaspec.json` `goldStats.read=71 / write=16` 交叉核对一致
> （read 71 = predicate 59 + projection 6 + rawsql 6）。`unknown` 是出口侧新增桶，金标里恒 0。

| 字段 | 类型 | 语义 | 金标对应 |
|---|---|---|---|
| `file` | str | **仓库相对路径** | 同名 |
| `line` | int | **1 基**落点行 = 该语句里第一个让该列进入 SQL 的行（多行链式只出一行） | 同名；`AB-PROTOCOL.md:88-89`（`$/phpls/*` 响应 1 基、位置类入参 0 基） |
| `entry` | str | 进入方式四态枚举：`predicate` \| `write` \| `projection` \| `rawsql`；判据 = `alphaspec.json` `question` 判据第 2 条的四条 | 由 `form` 归一（§3.3） |
| `form` | str | 承载形态原文，取值集合与金标**逐字一致**：`literal` / `proj` / `rawsql` / `inject:<var>@<注入行>` | `locations[].form` |
| `var` | str | `inject` 形态的变量名（不含 `$`） | 从 `form` 抽出 |
| `injectLine` | int | 注入行（`$where['status'] = …` 那行），1 基；**只作溯源，不作落点** | 从 `form` 抽出 |
| `verb` | str | 消费该变量的动词（`where`/`save`/`select`/`field`/`query`…） | `completenessAudit` 的动词集 |
| `stmt` | `[int,int]` | 语句起止行（1 基）。拼接上限 **15 行**且遇 `function` 声明强制断句（金标同法，`gold-alpha.json` `completenessAudit`；实测最大跨度 14） | `locations[].stmt` |
| `guard` | str | `unconditional` \| `conditional` \| `literal`（列名就在落点行上时） | `locations[].guard`；实测分布 42/4/41 |
| `via` | str | 注入源到落点的传递来路：`direct` / `array_merge`（金标实测 2 条走后者） | `locations[].via`（omitempty） |
| `kind` | str | `read` \| `write` | `locations[].kind`（71/16） |
| `confidence` | str | `high`（表与列都在本函数内闭合）\| `medium`（表靠 extends 链/约定还原）\| `low`（仅句柄线索） | `locations[].confidence`（金标全 high） |
| `basis` | str | **复用既有六值**（`internal/lsp/typed_refs.go:44-53`，照抄 `AB-PROTOCOL.md:63` 的引用；本次核对 const 块到 :54）：`anchor`=列与表都字面闭合、`family`=沿 extends 链还原表归属、`fail-open`=句柄/约定推定 | 无对应（金标按人工判据） |
| `host` / `func` | str | `withHost:true` 时给出 | `table_sites.go:18` 的 `Host` |
| `firstParty` | bool | 是否一方代码（排除 `vendor/`、`ThinkPHP/`） | 判据边界：`alphaspec.json` `question` 的答题范围 |

`truncated` / `total` / `returned` 三件套的读法与 `members`/`table` 一致：**返回长度不是索引规模**
（`AB-PROTOCOL.md:53-54, 82`）。`budgetSkipped=true` 与 `unjudged>0` 的两个信号语义照抄
`AB-PROTOCOL.md:77-81`（整次放弃 vs 额度内没轮到），不得混用。

### 3.3 四态归一表（`form` → `entry`）

| 金标 `form` | 条数 | `entry` | 判定形状（金标 `mechanism` 原文口径） |
|---|---|---|---|
| `literal` | 29 | `predicate`(25) / `write`(4) | 键名字面量就在语句里（`kind` 与 `entry` 不是一回事：`literal` 既可能是谓词也可能是 SET） |
| `inject:where` / `inject:tempWhere` / `inject:orderWhere` / `inject:buyWhere` / `inject:params` / `inject:orderParams` | 34 | `predicate` | "status 由更早行的变量注入，落点=消费该变量的动词行" |
| `inject:order` | 12 | `write` | 整行数组 `$order` 在本函数内被显式赋过 `status`，`save($order)` 落 SET |
| `proj` | 6 | `projection` | `field(...)` / `getField(...)` 的字段串里出现列名 |
| `rawsql` | 6 | `rawsql` | 原生 SQL 串（`query`/`execute` 用的那条串），其中 **3 条落点行不含 `status`**（串在更早行） |

⇒ **出口不许把 `inject:*` 折成 `literal`**：折了就丢掉 49/87 的 grep 不可见信息，等于把 A 退回 §2.1。
`counts` 段允许出现 `unknown`（金标里没有）：它是"进了语句但方向判不定"的桶，**必须计入分母**、
不得静默并进四态，否则读端会把不完整集当闭合集（对应 `spec-table-usage-sites.md` §3.4 的 fail-open 纪律）。

### 3.4 真实样例响应（4 条，逐字取自 `gold-alpha.json` `locations[]` 的 file/line/form/stmt/kind/guard/via）

```json
{"file":"admin/Controller/OrderController.php","line":516,
 "entry":"predicate","form":"inject:where@499","var":"where","injectLine":499,"verb":"where",
 "stmt":[512,516],"guard":"unconditional","via":"direct","kind":"read","confidence":"high","basis":"family"}

{"file":"api/Controller/Auser/Order.php","line":1441,
 "entry":"write","form":"inject:order@1428","var":"order","injectLine":1428,"verb":"save",
 "stmt":[1440,1441],"guard":"unconditional","via":"direct","kind":"write","confidence":"high","basis":"family"}

{"file":"api/Controller/Auser/OrderLogic.php","line":769,
 "entry":"predicate","form":"inject:tempWhere@764","var":"tempWhere","injectLine":764,"verb":"where",
 "stmt":[769,769],"guard":"unconditional","via":"array_merge","kind":"read","confidence":"high","basis":"family"}

{"file":"api/Controller/Auser/OrderLogic.php","line":2653,
 "entry":"projection","form":"proj","var":"","injectLine":0,"verb":"field",
 "stmt":[2651,2653],"guard":"literal","via":"direct","kind":"read","confidence":"high","basis":"anchor"}
```

（第 4 条与第 3 条示范"投影列的列名在落点行可见" vs "注入行与落点行分离"两种读法；
第 1 条即任务书点名的 `inject:where@499`。）

### 3.5 金标字段 ↔ 出口字段映射（**出口不许改名，改名即断复算**）

| gold 字段 | 出口 | 备注 |
|---|---|---|
| `sym`（`order::status`） | `query.table`+`query.column` | 出口不单独回 `sym`，避免与 `members` 的 `sym` 语义撞车 |
| `file` `line` `kind` `form` `stmt` `guard` `via` `confidence` `scope` | 同名（`scope` 折进 `firstParty`） | gold 全部 `scope=closed`、`confidence=high` |
| `mechanism` / `why` | **不输出** | 是判卷注释，不是可判定事实；agent 需要解释时用 `form`+`injectLine`+`stmt` 自拼 |
| `line_text` | **不输出** | 私有仓原文，且 281 KB 级别的字节账就是本片的成本靶（§6）；只给坐标 |
| `provenance`（`v7-adjudicated`） | 出口侧改用 `basis` + `confidence` | 金标的 provenance 是人工判卷痕迹，线上一律不可得 |
| `excluded[].reason` / `kind=open-interprocedural` | `openTotal` + `openSamples`（计数面，见 §3.6） | 跨过程位点**必须显式计数**，不许静默丢弃 |

### 3.6 开放集要显式表达（成本轴的诚实面）

响应补两个键：

```json
{"openTotal":88,"openSamples":[{"file":"app/insurance/Logic/Report/OrderReportLogic.php","line":599,"reason":"interprocedural"}]}
```

依据：本次按 `kind` 实测 `gold-alpha.json` `excluded[]` 里 `kind=open-interprocedural` 共 **88 条**
（其余 14 条无 `kind` 键，是人工否证/别表/注释行）；而 `alphaspec.json` `goldStats.interproceduralExcluded` 记 **87**、
`gold-alpha.json` `openQuestions[0]` 记 **85**、`slice-report.md` 表格记 **88** —— 同一桶四处不一致，见 §4.4 第 7 条。
`openQuestions[0]` 的实质判断照抄：若纳入，"金标规模会再涨约三成"。
`$/phpls/impact` **不判**这些位点（non-goal，§9.1），但必须报数——否则读端会把返回的闭集当成"全仓影响面"交出去，
`slice-report.md` 的"没证明金标完备"一条会以更坏的形式复现。

---

## 4. B —— 把框架约定编进类型/成员解析

### 4.1 B1：禅道 ext/model 合并覆盖（loader 规则的复述 + 本次核对结果）

运行期"哪个模型类活着"的链条（**行号本次逐条核对源码**，`/example/corpora/pms-fork` 只读）：

| # | 事实 | 位置 |
|---|---|---|
| 1 | 魔术属性入口：`baseControl::__get` / `baseModel::__get` | `framework/base/control.class.php:127`、`framework/base/model.class.php:150` |
| 2 | 二者都转 `$this->app->modelByGuess($name, $this->appName)` | `control.class.php:133`、`model.class.php:156` |
| 3 | `modelByGuess`：先 `file_exists(getModulePath(app,name).'model.php')`，否则试 `Service`/`Entity` 后缀 | `framework/base/router.class.php:1343`（判 1352；后缀表 1359） |
| 4 | 模块目录名 **小写化** | `router.class.php:1503`（`getModulePath` 内 `strtolower($moduleName)`） |
| 5 | `$modelName = $moduleName.ucfirst($ext)` ⇒ 默认 `model` 时即 `<mod>Model` | `router.class.php:1405` |
| 6 | 类名择优：**`class_exists('ext'.$appModelName) ? ext… : $appModelName`** | `router.class.php:1420-1422` |
| 7 | 上一步落空后还有第二级回退：`'ext'.$modelName` → `$modelName`，再没有就 triggerError | `router.class.php:1424-1431`（**主控摘要未提这三级**，见 §4.4） |
| 8 | 扩展路径只给 `module/<mod>/ext/<ext>/`；`extensionLevel==1` 直接 return，站点层不启用 | `router.class.php:1521-1539`（`paths['common']` 1531；level==1 早退 1532-1533；site 路径 1537） |
| 9 | 枚举扩展件用的是**非递归 glob** | `framework/base/helper.class.php:578-586`，实际式子在 :584（`glob($dir.DS.'*'.$pattern)`） |
| 10 | `setModelFile` 只 ls 两处：`$modelExtPath`（深度 1 的 `*.php`）**与** `$modelExtPath.'hook/'` | `router.class.php:1638-1652`（hook 1644、ext 1645） |
| 11 | 无 ext 且无 hook ⇒ 直接返回主文件；否则生成 `tmp/model/<mod>.php` | `router.class.php:1654-1662`、:1673-1677 |
| 12 | 合并产物是 `class tmpExt<mod>Model extends <mod>Model { …片段拼接… }` | `router.class.php:1743-1776`（类名 1746-1747、拼接 1755-1760） |
| 13 | hook 文件**按文件名取方法名**，把 hook 代码插在既有方法体的第一个 `{` 之后；方法不存在则**整件跳过** | `mergeModelHookFiles`（起 `router.class.php:1784`）：`explode('.', $fileName)`、`if(!method_exists($tmpModelClass,$method)) continue;`、`$openBrace+1` 插入 |
| 14 | `ext/model/class/*.class.php` 不参与合并，但**参与另一条运行期路径**：`model::loadExtension` 按 `class/<ext>.class.php` 载入，类名 `<ext>.ucfirst(<mod>)` | `framework/base/model.class.php:108-134`（路径 :117-118、类名 :121、存在性门 :127）；该文件 :100-101 的 docblock 直接写明了"ext/model/*.php 会被合并"这条约定 |
| 15 | `extensionLevel=1` | `config/config.php:102`（**不是根目录 `config.php`**） |

**结论（与主控摘要同向但更精确）**：对 `$this-><prop>-><meth>()`，
生效源码声明 = 深度 1 的 `module/<strtolower(prop)>/ext/model/*.php` 里最后出现的那条
（同文件内后声明覆盖前者；跨多个 ext 件时按 :1639 的 `foreach` 顺序拼接，**而该顺序来自 `helper::ls`
的 `glob` 返回序，PHP 的 `glob` 序在常见平台上是字典序但语言层未承诺** ⇒ 出口遇到同方法多 ext 件必须回
`confidence=medium` + 列出全部候选，不许选一条冒充闭合）；
`ext/model/class/**` **不参与合并**（B1 的核心可降本点）；
`ext/model/hook/**` **参与**，但它只改方法体、不产生新声明行。

**本次实测的既有产物证据**（`main-verification.md` §2-C1 的三簇）：
`module/im/ext/model/xuanxuan.php:12/22/27` 是 `getServer`/`chatAddAction`/`userAddAction` 的生效声明；
`module/im/ext/model/class/xuanxuan.class.php:73/117/122` 是 `class xuanxuanIm extends imModel`（本次核对
`xuanxuan.class.php:2` 的类名确为 `xuanxuanIm`），**不参与合并**、由 `xuanxuan.php:12` 体内的
`$this->loadExtension('xuanxuan')->getServer(...)` 二跳到达（本次核对 `xuanxuan.php:12-15`）。
`user` 侧同构：`module/user/ext/model/feishu.php` 的 7 簇（`main-verification.md` §2-C2 普查）。

### 4.2 B1 的出口面（契约）

**不新增 `$/phpls/*` 方法名**，而是给 `$/phpls/members` 加一个**平级新段 `live`**（`members.go` 的
`memberItem` 一字不动，理由同 `spec-table-usage-sites.md` §2 选"sites 平级段"的那段论证：
往既有数组里塞语义会破坏"members=声明面"的既有承诺）：

```json
{"name":"getServer","host":"imModel","live":{
  "class":"extimModel","declaredIn":"module/im/ext/model/xuanxuan.php","line":12,
  "basis":"convention","rule":"zentao-ext-model-merge","extensionLevel":1,
  "mergedFrom":["module/im/ext/model/xuanxuan.php"],
  "excluded":[{"file":"module/im/ext/model/class/xuanxuan.class.php","line":73,"reason":"not-merged:ext/model/class"},
              {"file":"module/im/model.php","line":575,"reason":"overridden-by-ext"}],
  "nextHop":{"file":"module/im/ext/model/class/xuanxuan.class.php","line":73,
             "via":"loadExtension('xuanxuan')"},
  "runtimeArtifact":"tmp/model/im.php","runtimeArtifactPresent":false}}
```

字段约束：

- `basis` 恒为 `convention`（**新值只出现在 `live.basis`，不进 `references`/`members.items` 的 basis 枚举**，
  守 §0 红线与 R1 §9.2 的既有承诺）。
- `excluded[]` 是这条出口的**教学面**：把"哪些候选被规则判掉、为什么"一起回，
  否则 agent 只是省了 grep、并没省判断。取值枚举：`not-merged:ext/model/class`、
  `overridden-by-ext`、`hook-only-body`、`order-unstable`（同方法多 ext 件）。
- `runtimeArtifactPresent`：`tmp/model/<mod>.php` 在树里是否存在。本次实测 `tmp/model/` 只有
  `action admin common dept message misc tree` 7 件（`main-verification.md` §3 结构性弱点 2 同一结论），
  **`im`/`user` 缺失** ⇒ 金标不能取运行期合并件（`mini-gold.json` `criterion` 因此把金标钉在源码 ext 声明行）。
  该键是 B1 的"别踩这个坑"提示位。
- `nextHop` 只在被排除件确实由 `loadExtension` 可达时给（`model.class.php:117-121` 的名字还原是确定的，
  所以这一跳可静态判定），且 `via` 里写明扩展名原文。

入参侧新增一个开关：`{"host":"imModel","name":"getServer","withLive":true}`（默认 false ⇒ 与旧响应逐字兼容）。

### 4.3 B2：魔术属性注入与表归属链

**(a) 禅道侧（`axisD` 的 12 簇规则）** —— `testdata/agent/results/2026-12-18-axisD-magic/gate8.py`
（本次核对：文件 **131 行**，与 `docs/spec-round7-cost-axis.md:11` 的"131 行"一致；`REPO` 常量 =
`/example/corpora/pms-fork`）编码的规则是：

```
位点行里取 this-><prop>-><method>(  →  类名候选 <prop 小写>Model  →  在该类文件里找 method 声明行
  → 找不到则沿 extends 上跳 → 全落空则回退"全仓同名声明取最短路径"
```

与本次源码核对一致的部分：`strtolower` 来自 `router.class.php:1503`；`<prop>Model` 来自 :1405 + :1422/1427；
`file_exists(module/<name>/model.php)` 门来自 :1352。
**两处必须补的正向事实**（不是错误，是脚本没编码的分支）：

1. `modelByGuess` 在本 fork 还有 `Service`/`Entity` 后缀分支（`router.class.php:1359-1373`）；
   `spec-r1-model-prop-injection.md` §2 实测"本 fork 0 实例，不做" ⇒ 出口若命中该形状要回
   `confidence=low` 而不是回空。
2. 让位条件：**动态赋值后 `property_exists` 转真 ⇒ `__get` 不再触发**
   （`spec-r1-model-prop-injection.md` §0.4、§2 首条，实例 `module/im/model.php:32`）。
   R1 已把这条编进 §3.2 判据 4；B1/B2 复用同一判据，不得出现第二套"要不要注入"的判断。

⇒ **B2(a) 不重做 R1**：R1 已给出"prop → 候选模型类"的接收符（`internal/semantic/receiver.go:729-749`）。
本片只在其上加"**成员归属的合并优先级**"，即 §4.2 的 `live` 段。
`gold-magic.json` 的 12 簇（`locations` 长度 12，`excluded` 5）验收面不变：
`hops=0` 的簇要求 `live.declaredIn == module/<prop>/model.php`（例：`module/score/model.php:50` ←
`module/block/control.php:157` 的 `$this->score->create(…)`）；
`hops>0` 或存在 ext 件的簇要求走 `live` 段的新分支。

**(b) legacy-cms 侧（表归属链）** —— 金标判据是"沿 `extends` 链向上找**第一个**声明表名的那一级，
父类在另一个文件也要算进来"（`alphaspec.json` `question` 判据第 1 条）。
既有能力已覆盖大半：`$/phpls/table` 的 `classes`+`withFamily`（`internal/lsp/table.go:102-120`）
本次实测给出 `Acme\Insurance\Model\Base\Order` @ `app/insurance/Model/Base/Order.php:52`
（本次核对该行确为 `protected $tableName = 'order';`）与 3 个 `declaredBy`。
**B2(b) 的增量只有一处**：A 出口在还原 `host` 时必须复用同一条链并把结果标 `basis=family`，
而不是重新实现"文件里出现过 `Order::` 就算"（那正是 `gate8-script/s1_grepscript.py`（本次核对 67 行）
的失败方式：recall 0.4118 / precision 0.2893，`alphaspec.json` `gate8.S1`）。
`D('X/Y')` 的名字还原链已有实现注释可引：`internal/index/workspace.go:202`。

### 4.4 术语与结论校正（与派工摘要不一致之处，直说）

1. **`ext/model/hook/` 参与合并，"只有深度 1 参与"不成立。**
   `main-verification.md:46` 与 `spec-round7-cost-axis.md:112` 的表述是
   "只有深度 1 的 `module/<prop>/ext/model/*.php` 会被合并"。源码里 `setModelFile` 除了 `helper::ls($modelExtPath,'.php')`（:1645）
   还显式枚举 `helper::ls($modelExtPath.'hook/','.php')`（:1644），并把 hook 合进产物（:1674）。
   本仓该目录**真实存在且有 4 件**（§1.3）。⇒ 设计必须区分两种深度 2 子目录：
   `class/` 不参与合并（结论不变）、`hook/` 参与但以"方法体前插"的形式参与（**不产生新声明行**）。
   对"金标=声明行"的判分面结论不变，但出口若按"深度 1"一刀切，会对
   `module/common/ext/model/hook/loadConfigFromDB.xuanxuan.php` 这类位点给出错误的"不参与"答复。
2. **被排除的 `class/` 件不是死代码。** 它是 `loadExtension` 的落点（`model.class.php:117-121`），
   且 `ext/model/xuanxuan.php:12` 的方法体就是一行委托。所以 B1 要回的是"两跳"，不是"一条 + 一条排除"
   （§4.2 的 `nextHop`）。
3. **类名择优是三级不是一级。** `router.class.php:1422` 之后还有 :1424-1431 的
   `ext$modelName → $modelName` 回退；且 :1420 的 `$appModelName` 含 `appName` 前缀。
   `spec-r1-model-prop-injection.md` §0.3/§2 已把 app 级候选判为"本 fork 零实例、不做"，
   本片沿用它，但**文档里不能只写一级**，否则后续棒会以为规则被简化掉了。
4. **`config.php:102` 的仓库相对路径是 `config/config.php:102`**（根目录无 `config.php`）。
   `main-verification.md:17` 那行只写了 `config.php:102`，值（=1）正确、路径不完整。
5. **任务书把 `gate8.py` 的规则标为"legacy-cms 魔术属性注入"**：该脚本 `REPO` 常量指向
   `pms-fork`（`gate8.py:11`），规则（`module/<strtolower(prop)>/model.php` + `class <Prop>Model`）
   是**禅道**的；legacy-cms 侧对应的是 ThinkPHP 的 `$tableName` extends 链 + `M()`/`D()` 还原。
   本片按 §4.3 拆成 (a)/(b) 两节处理。
6. **小账目不闭合（低危，但要在建片前定口径）**：`slice-report.md` 表格里写
   "2,107 行含 token 的命中里只有 **35** 行是金标"，而按 `gold-alpha.json` 反推含 token 的落点行是
   87−49 = **38**。差 3 可能是"落点行"与"tol=2 并簇后的簇"口径混用（87→85 簇）。不影响契约，影响引用。
7. **跨过程桶的记数四处不一致**（比第 6 条更该修，因为 A 的 `openTotal` 直接用它当验收靶）：
   本次按 `excluded[].kind == "open-interprocedural"` 实测 = **88**（另 14 条无 `kind` 键）；
   而 `alphaspec.json` `goldStats.interproceduralExcluded` = **87**、
   `gold-alpha.json` `openQuestions[0]` = **85**、`slice-report.md` 表格 = **88**（与实测同）。
   `87` 与"金标 87 行"同数字，极易被抄错，**建议建片前统一到 88 并回改 `goldStats`（那是持锁棒的活，本片不动）**，
   否则 §7.1 的 `openTotal` 断言会在一个自身不自洽的数上打转。

---

## 5. 语义歧义清单（出口必须显式表达，不许静默）

| # | 歧义形状 | 证据（真实位点，来自金标/源码） | 出口的表达方式 |
|---|---|---|---|
| 5.1 | **跨过程变量注入**：`$where` 由入参或 helper 返回值带 `status`，本函数体内无赋值源 | `gold-alpha.json` `excluded[]`：`app/insurance/Logic/Report/OrderReportLogic.php:599`（`->where($orderWhere)`，源在 517 行 `generateQueryParams` 返回值）；同类实测 88 条（§4.4 第 7 条） | **不判**，但计入 `openTotal` 并在 `openSamples` 给样例（§3.6）；`confidence` 不许用 `low` 顶替——`low` 仍是"判过"，`open` 是"没判" |
| 5.2 | **条件守卫**：注入行本身在 `if` 里 | 金标 `guard=conditional` 仅 4 条（`Auser/Order.php:801/802` ← :684；`Model/Order.php:906/907` ← :726）。本次核对：:683 与 :725 都是 `if (isset($where['status']) && in_array(...))`。而 `OrderController.php:499`（`if ($status && $status != 'null') $where['status'] = $status;`）同形却把落点 :516 标成 `guard=unconditional` | **`guard` 定义必须换成结构判定**：注入行的最近**语句**是否处于 `if/elseif/三元/&&·||` 的受控作用域内；落点语句自身的受控性另开一键 `stmtGuarded`。金标现值不可照抄（它把"带花括号的 if"和"单行 if"分到了两类） |
| 5.3 | **`M('x')` 动态表名 / 句柄名 ≠ 落表** | `spec-table-usage-sites.md` §4：`AgencyBillLogic.php:658/678` 绑 `order` 但语句落 `policy`；本次实测 `$/phpls/table order` 的 15 条 sites 里 `basis=fail-open` 6 条 | 沿用 `basis`：`fail-open` 是线索面，聚合闭合集只取 `anchor|family`（`AB-PROTOCOL.md:74-76`）。A 的 `counts` 里 `unknown` 与 `fail-open` 分列 |
| 5.4 | **`DB_PREFIX`** | 本次实测：legacy-cms 一方代码**无** `DB_PREFIX` 赋值，只有 6 处读 `C('DB_PREFIX')`（`app/common/Model/AuthGroup.php:562`、`admin/Controller/ThinkController.php:89` 等）；生效值是框架默认 `'DB_PREFIX' => ''`（`vendor/ThinkPHP/Conf/convention.php:63`）⇒ 金标"表名就是 `order`，无前缀"（`alphaspec.json` `question` 首段） | 出口回 `prefix:{value:"",source:"vendor/ThinkPHP/Conf/convention.php:63"}`；解析到非空或有多个候选定义时 `prefix.source="unresolved"` 且该位点降 `confidence=medium`。**手工拼接前缀的 6 处**在 SQL 串面单独标 `via=concat-prefix` |
| 5.5 | **整行回写**（`save($order)` 但本函数无显式 `status` 赋值） | `gold-alpha.json` `excluded[]`：`app/insurance/Logic/HistoryOrderBackLogic.php:58`（`M('order')->add($order)`，`$order` 来自 49-51 行的 `history_order` 整行读） | 判据第 4 条已排除；出口回 `openSamples` 且 `reason="row-replay"`，与 5.1 分桶 |
| 5.6 | **同名列 decoy**（别的表也叫 `status`） | `excluded[]` 点名：`app/insurance/Model/RechargeOrder.php:325/335`（表 `recharge_order`，本次核对 `app/insurance/Model/Base/RechargeOrder.php:29` 声明该表名）、`app/user/Model/UcenterMember.php:845`（`UcenterMember.php:103` `$tableName='ucenter_member'`）、`admin/Controller/CmfAdController.php:224`（`M('cmf_ad')`）、`app/insurance/Model/Policy.php:555`（`$this` 在 Policy） | `hostResolved[]` 必须回"这张表被谁声明归属"，让读端能自查还原链；decoy 位点**不得**因为列名相同就进 `sites` |
| 5.7 | **注释/HTML 里的 SQL** | `excluded[]`：`api/Controller/Platform/ReportController.php:448`（整行被 `//` 注释掉的原生 SQL）；`AB-PROTOCOL.md:96-97` 记的已知缺陷"位置类查询仍不排除块注释内的代码"；`spec-table-usage-sites.md` §7.4 记的 `//` 在 SQL 串内不是 MySQL 注释的**已知口径差** | 索引侧走既有词法状态机（`internal/index/table_sites.go:41-46` 的 `scanTableSites` 注释/字符串状态）；口径差原样登记，不在本片修 |
| 5.8 | **多行链式调用** | 实测 49 条位点 `stmt[0]!=stmt[1]`，最大跨度 14 行（`app/insurance/Logic/RiskManagementLogic.php:175`，`stmt=[170,184]`，`form=proj`） | `line` 取"第一个让该列进入 SQL 的行"，`stmt` 给全跨度；`slice-report.md` "我没能证明什么"第 3 条已指出这类"一语句多承载行"约 5–8 条会同时给两组加噪 —— 所以**出口另回 `altLines[]`**（同语句内其它承载行），打分侧仍按 `tol=2` 单行判 |
| 5.9 | **`array_merge` 传递** | 金标 `via` 字段仅 2 条非空，即此形态（`api/Controller/Auser/Order.php:769` ← :764；`app/insurance/Model/Order.php:864` ← :860） | `via="array_merge"`，且要求"被并入的变量在本函数内另有该列写入"才成立（金标判据第 4 条括注同口径） |

---

## 6. 成本模型（口径 = `testdata/agent/costledger.py`）

### 6.1 三条禁令先亮出来

`testdata/agent/COST-LEDGER.md` §三条禁令：① 平台 `input_tokens/output_tokens/cache_*` **恒 0（脱敏），禁用**；
② 不得拿 agent 自报数冒充平台数（gate-7 预跑自报 13、平台实际 14）；
③ **credits 不得折算成 token**，账本 `subagent_tokens` 固定写 `na_platform_redacted`。
⇒ 本节只用 `credits` / `tool_use_total` / `max(context_usage_ratio)` / `duration_ms`
（`costledger.py` 的 `SELFTEST_EXPECT`：会话 `ee0dd9da-…` = `tool_use_total 14` / `credits 3.8678` /
`billable 15` / `max_context_usage_ratio 0.32`，工具 `--selftest` 断言这四个值）。
字节的意义只在**"必须穿过上下文的证据量"**，不作为 token 折算。

### 6.2 裸组答对一道 A 类题的代价（α 卷实测口径）

| 路线 | 证据量 | 工具调用 | 来源 |
|---|---|---|---|
| **R1 灌 grep 面**（朴素：把 token 命中读进上下文再逐行判表） | **2,107 行 / 379 文件 / 281,655 字节**（≈78k token 量级，出处原文口径，非本棒折算） | 需分批回读；`slice-report.md` 称其"两条路都贵" | `alphaspec.json` `goldStats`；`slice-report.md` 表格"朴素符号面"行 |
| **R2 写分析脚本**（类作用域 + extends 传播 + 函数内注入源） | 脚本 S1 = **67 行**、S2 = **178 行**（本次 `wc -l` 实测 `gate8-script/`）；S2 自述"≈40 次工具调用的等价工作量" | S1 recall **0.4118**/precision **0.2893**（过闸门 8）；S2 recall **0.9059**/precision **1.0000**（穿透，但 slice-report 自判"与本卷金标同源，不能当饱和证据"） | `alphaspec.json` `gate8`；`slice-report.md` §闸门 8 实测 |
| **旁证：真实裸组不把原文读进上下文** | gate-7 预跑会话工具构成 = Bash 11 / Read 1 / Write 2，14 次调用、3.8678 credits、峰值 ctx 0.32 | 14 | `spec-round7-cost-axis.md:102-104`；`COST-LEDGER.md` |
| **旁证：真实裸组会主动去读 loader** | axisD 预跑 **13 次调用**（属性注入约定，1 段规则） | 13 | `spec-round7-cost-axis.md:92`；`main-verification.md:92-93` 指出合并约定"要多读 3 段源码" |

### 6.3 桥省掉哪一段

**A（`$/phpls/impact`）**：把 R1 的 281,655 字节证据面换成"一次调用 + 87 行紧凑位点"。
可引用的量级锚点：本次实测 `$/phpls/table {order,withFamily,limit:200}` 的 15 条 sites 响应 =
**4,232 字节**（≈282 字节/条）。按同密度估 87 条 ≈ **25 KB 级**（**这是外推，不是实测**，
建片后要用真响应替换），相对 281,655 字节是**同一数量级的 1/11 左右**——
所以 A 的真实卖点不是字节比，而是**省掉 R2 那 178 行脚本 + 表归属还原 + 49 条不可见注入行的判定**，
把 precision 风险（S1 多 86 条）与 recall 风险（S1 漏 50 条）同时从 agent 侧搬走。

**B（约定进解析）**：裸组答对"哪些 ext 件参与合并"需要两段固定税，本棒实测其规模：

| 段 | 内容 | 实测规模 |
|---|---|---|
| 找到规则 | `grep` `function __get`（4 行/285 B）+ `modelByGuess`（3/314 B）+ `getModuleExtPath`（13/1,638 B）+ `helper::ls`（8/1,105 B） | **28 行 / 3,342 字节**，且分属 4 次调用 |
| 读懂规则 | `router.class.php` 1405-1435 / 1521-1539 / 1618-1677、`helper.class.php` 578-586、`model.class.php` 108-134 | **146 行 / 6,447 字节** |
| 逐候选判定 | `function getServer` 全仓候选 | **9 行 / 805 字节**（本次实测），规则选出 1 条 |
| 合计 | — | **≈183 行 / 10,594 字节 / ≥5 次工具调用**，且**每个新模块簇都要重付一次读规则的钱**（10 簇 × 2 文件的规模见 `main-verification.md` §2-C2、§3 弱点 1） |

桥侧对应代价：`$/phpls/members {…,"withLive":true}` = **1 次调用**，本次实测同类调用
`ms=1`、响应 <1 KB。⇒ **B 省的是"读 loader + 排除子目录"这一段确定性阅读，且对簇数近似恒定**
（10 簇共享同一次规则阅读，桥侧同样共享；真正的线性项是位点行本身，两组都要付）。

### 6.4 记账纪律（发射前后）

按 `COST-LEDGER.md` §记账流程：发会话前向账本预登记 `source=pending` 占位行，
交卷后用 `costledger.py --session <id> --tsv-row task,arm,rep,note` 回填、`source=platform_jsonl`。
**本片不产数**：A/B 的成本对比属第七轮 α 正式轮（`spec-round7-cost-axis.md` §5 编排），
判据胜负阈值是 bridged 中位 credits ≤ bare 的 0.6 且 recall 不低于 bare −0.05（同文 §3）。

### 6.5 第七轮实测回填（2026-12-18 20:5x CST 终值，主控直办；六臂齐，本节为准）

**① 记账口径本身先被修了一处**：`costledger.py` 旧版只读父 transcript，而答题会话普遍派子代理
（第六臂里五臂有子会话，4/1/8 与 6/0/10），子会话在 `<sessionId>/subagents/*.jsonl` 里**完全不被父文件计入**
⇒ bare rep1 被记成 6.48 credits / 23 调用（真值 **40.0579 / 127**）。已切**树口径**并加 `--selftest` 第二档断言。
本节及 §6.4 的回填一律用树口径。

**② 六臂实数（20:5x 全部交卷；rep2 成本由"交卷前 13 秒快照"更正为终值 119 / 38.7570）**：

| 臂 | recall | precision | credits | toolCalls | 子会话 |
|---|---|---|---|---|---|
| bare 1 / 2 / 3 | 0.7294 / 0.9294 / **0.9647** | 0.7126 / 0.7117 / 0.7664 | 40.0579 / 83.3240 / 85.1784（中位 **83.3240**） | 127 / 325 / 436 | 4 / 1 / 8 |
| bridged 1 / 2 / 3 | **0.9059** / **0.9059** / 0.8471 | 0.7196 / 0.6875 / 0.7500 | 75.7888 / 38.7570 / 98.3088（中位 **75.7888**） | 296 / 119 / 475 | 6 / 0 / 10 |

**③ 对 §6.2 / §6.3 三条论断的实测校正**：

1. **裸组不走 R1 的 281 KB 全量**：三臂父调用只有 20 / 164 / 73，靠的是"grep 命中 + 定向读 + 派子代理分片"。
   真实税形不是"把 token 面灌进上下文"，而是**为还原表归属链重复派生与复核**（rep3 派 8 个子会话）。
   ⇒ §6.3 里"A 省掉 R1 字节面"这条卖点**证据不足**，A 的真实卖点只剩 §6.3 末句那句——
   **省掉 R2 的 178 行脚本 + 表归属还原 + 注入行判定**。
2. **带桥组自己承认桥对逐行位点无贡献**：bridged rep3 meta 原话——
   `$/phpls/members` 返回"未按类型过滤的整词面"（`$_validate` 163 命中），
   "桥只登记表名引用与类成员，**不枚举 `->where/->save/->field` 数组与原生 SQL 串里的字面列位点**
   ⇒ 只用桥约等于 0 个列位点，grep 才是主力"。
   这是"桥现状缺 A 这个出口"的**第二条独立旁证**（第一条是 §10-2 的金标同源问题），
   且直接支持 Q1 选**新出口**而非往 `members` 上补丁：缺的是**列位点枚举语义**，不是过滤参数。
   **量化补充（20:5x 复算修正，`results/2026-12-18-round7-axis/cost-axis-ledger.md §3`）**：**此前这里写的两个数是错的，已改**——
   ① "22 条 / 54%" 用金标 `line_text` 判可见性，而该字段截到 240 字符，把 3 条 `rawsql` 误判成不可见；
   按语料原文复核是 **19 条 / 41 ＝ 46%**（`inject-feasibility.md §4` 当晚已抓到，没回填进本节）。
   ② "**六臂全漏**"是**把并集当交集写错**：实算六臂 missing **交集＝0**，最难的两行也只被 3/6 臂漏，
   分布是"1 臂漏 33 行 / 2 臂漏 5 行 / 3 臂漏 6 行"。
   ⇒ 修正后的价值主张要收窄一档，但方向不变：**inject 类落点在行内 100% 不可见**（19/19），
   裸 grep 结构上看不见它们，是靠"同方法内回溯变量进袋"复原的——
   答题方确实复原出了大部分，但代价是**通读整文件＋派子代理**，这正是成本所在。
   所以 A 卖点是"**把这类位点的复原从通读降为一次查询**"（成本与精度），
   而**不是**"答出别人答不出的题"（本轮数据不支持后者）。§6.3 那句"省掉 R2 脚本"按此理解保留。
3. **桥真正省掉的是 B 段**：bridged rep3 说 `$/phpls/table {order,withFamily:true}` + extends 链
   把三个 order 表宿主（含**继承订单模型的控制器** `Api\Controller\Auser\Order`）一次钉死，
   从而敢整段采信 `Auser/*` 镜像的 28 个位点，"仅靠 grep 无法安全确立"。
   **与 β 复验、T1 普查同向 ⇒ B（表归属/宿主识别）是本桥目前唯一有答题方自证收益的能力。**
4. **成本轴已判负（20:5x 六臂终值，非"大概率"）**：bridged 中位 credits **75.7888** 对 bare **83.3240** ⇒ 比 **0.9096** ＞ 0.6 胜判线；剔除 rep1（首触在 89% 回合、且跑的是已作废的 v1 二进制 `./freeze/`）后的仅合规两臂中位 68.5329 ⇒ 比 0.8224，**两个读法都 FAIL**。前提条达标（bare recall 中位 0.9294、bridged 0.9059）。
   **新增一条更硬的口径：本轮是"低剂量带桥"**——三臂真实桥查询只有 **1 / 2 / 3 次**（对手是 116–475 次总调用，`bridge_exposure_scan.py --expect freeze2`），桥只在开局被"确认存在"，取证主体仍是 grep/sed。

   ⇒ **止损口径的适用范围（两条限定，缺一不可）**：本轮测的是**桥现状 + 低剂量使用**（`table` + `members` + `symbol`，
   无 `impact` 出口，每臂仅 1–3 次真实查询）⇒ 判负既否证不了"现状桥对逐行列位点有用"，
   更否证不了 A 出口本身；
   §7.1 的 `impact` vs `gold-alpha.json` 是**出口级正控**，与 A/B 人桥轴相互独立，不随本轮结论作废。

**④ 注入型位点的机械可达性已取证（改写了本出口的卖点排序）**
详见 `testdata/agent/results/2026-12-18-round7-axis/inject-feasibility.md`。三个数：
金标 87 行里 **`inject:*` 形态 46 条（53%）**（列名不在落点行上，由同方法更早行塞进 `$where/$orderParams` 变量）；
**120 行朴素"同方法变量追踪"脚本对这类位点召回 46/46 = 1.000**；但同一脚本全闭集发射 219 条，
对金标只有 recall 0.5176 / **precision 0.2157**，仅按宿主文件过滤也只抬到 0.490。
⇒ 三条设计结论进本 spec：
 (a) **注入判定不必建模成难题**——§4 的 taint 段用同方法体变量追踪即可达 1.000，无需跨函数数据流；
 (b) **`binding` 段才是 precision 的主瓶颈**：`status` 是跨表常见列名（article/menu/channel 都有），
     不做**句柄级**表归属（`new Order` / `$this`@宿主 / `M('order')` / extends 链）就必然过报 4 倍以上
     ⇒ §7.1 的双 0.9 门槛里，precision 那一半完全押在绑定质量上，验收要单列绑定误并率；
 (c) **两个过滤器缺一不可**（taint-only 0.216、binding-only 拿不到 inject 行号）
     ⇒ 本出口的产品价值＝**交集**，正好解释为什么裸 grep（缺绑定）与现状桥（缺 taint）两组都答不出这类位点。


---

## 7. 验收方案

### 7.1 正控（复算既有金标，不许新建金标）

1. **A vs `gold-alpha.json`**：`$/phpls/impact {table:"order",column:"status"}` 的 `sites[]`
   以 `(file,line)` 打 `tol=2`，要求 recall ≥ 0.90 且 precision ≥ 0.90（门槛取自
   `spec-round7-cost-axis.md` §3 的 `recall ≥ 0.9`；S2 已证明 0.9059 可达，桥没有理由更低）。
   打分命令面复用 `alphaspec.json` `scoring` 那一行（`-kinds read,write -scope closed`），
   注意其 `scoringNote` 警告：沿用 `-kinds definition` 会让分母为 0。
   **金标按铁律不得由桥输出派生**（`AB-PROTOCOL.md` §两组条件；`alphaspec.json` `method` 已声明未用桥）。
2. **A 的四态分列验收**：`counts` 与 §3.3 的 form 归一表逐态比对（29/34+12/6/6）；
   任一态被并错即判失败，不许"总数对得上就行"。
3. **B1 vs 既有证据卷**：`mini-gold.json` 4 簇的源码声明行逐条命中
   （`module/im/ext/model/xuanxuan.php:12/22/27` 等），且 `live.excluded[]` 必须点名
   `module/im/ext/model/class/xuanxuan.class.php:73`；
   同时复跑 `main-verification.md` §2-C1 的"4/4 且不读金标"这条独立路径。
4. **B2(a) vs `gold-magic.json`**：12 簇（`hops=0` 的簇 `live.declaredIn` = `module/<prop>/model.php` 的
   声明行；例 `module/block/control.php:157` → `module/score/model.php:50`），
   与 `gate8.py` 的 46/46 逐行精确同判据（`spec-round7-cost-axis.md:11`）。
5. **回归**：既有 216 例基线**零变色**（`spec-r1-model-prop-injection.md` §1 第 5 条的两行逐字基线，
   以及 `spec-table-usage-sites.md` §8 的落地实测行）；新出口要同时进 `internal/lsp` 两套 harness
   （`wire_regress_test.go:228 起` 的 `wireMethod` 映射要加 `impact` / `membersLive` 两条 case 名，
   否则线上不测）。

### 7.2 负控（新出口**不该**收的东西）

| 负控 | 造法（语料纪律见 §7.4） | 期望 | 现成靶点（真实行） |
|---|---|---|---|
| N1 **子目录 ext 件不参与合并** | 在**独立 fixture**（不是禅道仓）复刻 `module/x/ext/model/class/` 形态：同名方法在 `model.php`、`ext/model/a.php`、`ext/model/class/b.class.php` 三处各一条 | `live.declaredIn` = `ext/model/a.php` 那条；`class/b.class.php` 只出现在 `excluded[]`（reason `not-merged:ext/model/class`）与 `nextHop` | 真仓对照件：`module/im/ext/model/class/xuanxuan.class.php:73` |
| N2 **hook 件不产生声明行** | fixture 加 `ext/model/hook/<meth>.<x>.php`（方法体前插形片段） | 该件**不得**成为 `live.declaredIn`；`excluded[]` reason `hook-only-body`；若 `method_exists` 门不满足（真件 `module/common/ext/model/hook/isOpenMethod.xuanxuan.php` 对应的方法若在合并类里不存在）→ 整件按"惰性"处理并回 `reason=hook-inert` | 真仓 4 件（§1.3） |
| N3 **别的表同名 `status` 列** | 直接用现成 decoy，不新造：见右列 4 处 | 全部**不得**出现在 `sites[]`；若出现即 precision 断言翻红 | `app/insurance/Model/RechargeOrder.php:325`、`app/user/Model/UcenterMember.php:845`、`admin/Controller/CmfAdController.php:224`、`app/insurance/Model/Policy.php:555`（均 `gold-alpha.json` `excluded[]` 点名） |
| N4 **PHP 侧比较不进 SQL** | 现成靶：`if ($order['status'] != Order::STATUS_PAYED)` 后只按 id 查 | 不进 `sites[]` | `excluded[]` 的 `kind=open-interprocedural` 之外那批（如 `app/insurance/Model/Policy.php:549`） |
| N5 **注释里的 SQL** | 现成靶 | 不进 `sites[]`；`//` 在串内的口径差按 §5.7 登记不修 | `api/Controller/Platform/ReportController.php:448` |
| N6 **跨过程注入不收** | 现成靶 | 不进 `sites[]`，但计入 `openTotal`；抽 5 条对 `excluded[]` 复核 `reason` 归类 | `app/insurance/Logic/Report/OrderReportLogic.php:556/599` |
| N7 **空参不猜** | `{"impact":{"column":"status"}}`（无 table/host）、`{"table":"","column":""}` | 回空对象 `query.table=""`、`total=0`、`sites:[]`；**不得**退化成"全仓所有 status" | 语义对齐 `internal/lsp/table.go:91-95` 的空串短路 |
| N8 **R1 让位面不被 B 抢答** | fixture：宿主类内存在 `$this-><prop> = new …` 文本赋值 | `withLive` 不产出 `live` 段（沿用 R1 §3.2 判据 4/5）；`excluded[]` 不得出现 | 真仓实例 `module/im/model.php:32`（R1 §0.4 点名） |
| N9 **命名空间转义负控** | 命令里 `host` 用单反斜杠 | 探针/服务端解析失败并回错误行，**不静默空**（`AB-PROTOCOL.md:86-87`；本棒实测的静默面见 §8.1，是另一条坑） | — |

### 7.3 出卷前的闸门（本片不跑，登记给建片棒）

- **闸门 7（真实裸组预跑 1 会话）**：`alphaspec.json` `pilotRequired` 已写"闸门 8 过闸不等于 agent 会失败"；
  预跑判据按 `spec-round7-cost-axis.md` §6 更正后的口径 = **预跑会话的 `Read` 次数与 `max(ctx_ratio)` 实测值**，
  不是脚本字节数。
- **闸门 8' 成本下界**（同文 §2 流程图）：脚本 stdout 命中 ≥800 行、gold ≥80 行、账本路径预注册三项齐。
  A 卷已满足（87 / 2,107）。
- 双臂各 ≥3 rep、主控直发、离群不剔（同文 §3）。

### 7.4 语料纪律（硬约束）

两份 PHP 仓**只读**：不写文件、不建分支、不 commit、不 push、不放 fixture。
负控新造的形状一律落 `testdata/fixtures/` 命名纪律下的新文件
（沿 `spec-table-usage-sites.md` §5.1：类名/方法名/表串加专属前缀，与既有 37 个 fixture 零碰撞），
真仓只做"现成靶点的期望输出"断言。

---

## 8. 实现注意（建片必读；本片不改代码，只登记）

### 8.1 已实测的静默坑：`$/phpls/*` 的入参**只走 `query` 裸 JSON**

本棒实测（`~/tmp/r7impact/cmds_zt.json`，一次调用）：命令把入参写成**顶层键**时——

```json
{"id":"tbl-trap","method":"$/phpls/table","table":"order"}
→ {"query":"","total":0,"truncated":false,"classes":[],"sitesTotal":0,"sites":[]}   // HTTP 200 式的"成功空答"
```

写成 `query` 字段裸 JSON 才出数（`{"query":"{\"table\":\"order\",\"limit\":3}"}` → `total:1`）。
机理在探针侧，不在服务端：`cmd/phpls-probe/main.go:567-580` 的 `query` 结构体只认
`id/method/file/line/character/query/params` 七个键，`main.go:696-708` 的 `$/phpls/*` 分支
把 `q.Query` 空串（或 `"{}"`）直接当"无过滤"发 `{}` —— **未知顶层键被 `json.Unmarshal` 静默丢弃**。
⇒ 新出口 `$/phpls/impact` **继承同一坑**，必须：

1. 文档与 `AB-PROTOCOL.md` 的出口读法段一起写明入参通道（本协议文件现由另一棒持有，本片不动，
   登记为交接项）；
2. 服务端加**未知键告警**：`impactParams` 解完后用 `map[string]json.RawMessage` 二次解，
   差集非空则在响应里回 `warn:"unknown-keys:[…]"`，把静默空答变成可见错误
   （这是本片唯一建议新增的"防坑"字段，因为它直接把 §8.1 的实测事故变成自检）；
3. 探针的 `params` 通道**不许**给 `$/phpls/*` 开（`main.go:698-702` 已有 `paramsRejected` 拒绝逻辑，
   新出口必须走同一分支，否则造出"同一参数两处写"的第二条通道）。

### 8.2 加一个 `$/phpls/*` 出口的清单（照抄现有三出口的落点）

| 步 | 位置 | 现有对应 |
|---|---|---|
| 1 | `internal/lsp/` 新增 `impact.go`：入参结构体 + 响应结构体 + `onImpact` | `table.go:19-84`、`members.go:23-30` |
| 2 | `server.go` 注册方法 | `internal/lsp/server.go:119-121` |
| 3 | `Experimental.phpls` 通告新键（只通告"有没有"，不把枚举值写进 capabilities） | `internal/lsp/server.go:179-191`（含 `refsBasis` 那段注释的理由） |
| 4 | 探针白名单加 `$/phpls/impact`，否则 `default` 分支把它当位点方法（拼 `file://` + position 发出去） | `cmd/phpls-probe/main.go:696` |
| 5 | `$/phpls/stats` 加计数（否则"看起来建好了但全空"无从自查） | `internal/lsp/stats.go:16-51` 的分段口径 |
| 6 | 两套 harness + `wireMethod` 映射 | `internal/lsp/wire_regress_test.go:228 起`；`internal/lsp/harness_api.go` |
| 7 | 若需要索引期新事实（列位点/合并片段归属）：`IDXVersion 6 → 7`，并在 unit 面钉"旧快照被 `Load` 拒" | `internal/index/workspace.go:26`；`internal/index/table_sites_test.go:175` 同法 |
| 8 | `server/test/cases.json` 注册用例 | **本片禁改**（另一棒正在改；见 §7.1 的基线零变色要求，注册时机交给持锁棒） |

### 8.3 口径三件套（写死在文档里，避免整组偏移）

- `$/phpls/*` **响应**行/列一律 **1 基**（`internal/lsp/members.go` 的 `lineBase/colBase`、
  `table.go:89` 的 `LineBase:1`），**位置类入参 0 基**（`AB-PROTOCOL.md:56, 88-89`）——
  新出口若同时吃位点入参（本片设计里不吃），必须显式换算。
- 命名空间分隔符在命令 JSON 里写**双反斜杠**（`AB-PROTOCOL.md:86-87`；实测响应里也是 `Acme\\Insurance\\Model\\Base\\Order`）。
- 空集 `[]`、空串短路、`truncated` 三件套的语义与 `members`/`table` 一字不差
  （`spec-table-usage-sites.md` §2 的空值口径）。
- 排序确定性：`file` 升序 → `line` 升序 → `entry` 字典序 → `form` 字典序
  （照抄 `spec-table-usage-sites.md` §2 末段的"§3.5 同法"，新增字段不许引入不定序）。

---

## 9. Non-goals（明确不做）

1. **不承诺解决跨过程数据流**：`$where = <helper>($params)` 之后 `->where($where)` 这一整类
   （金标 `excluded[]` 里 `kind=open-interprocedural` 实测 88 条）只计数不判定（§3.6/§5.1）。
   连带不做：整行回写的来源追踪（§5.5）、`generateQueryParams` 一类的返回值建模、
   以及"纳入后分母涨约三成"的口径变更（`gold-alpha.json` `openQuestions[0]`）。
2. **本片不是代码改动**：无 `internal/**`、无 `cmd/**`、无 `testdata/**`、无 `Makefile` 改动；
   §8 是登记给建片棒的清单，不是本片的产出。
3. **不动既有契约**：`references`/`members` 的 `basis` 六值枚举不扩（§0 红线、R1 §3.3）；
   `$/phpls/table` 的 `classes` 语义一字不动（`spec-table-usage-sites.md` §2 的理由同样适用）；
   标准 LSP 面零改动（`spec-agent-protocol-extensions.md` §2 四条红线）。
4. **不做 IDE 化**：A/B 出口只服务 agent 的闭集定位，不追求编辑器交互（roadmap §5 KPI 换轴）。
5. **不做取舍型/排序型能力**（影响面优先级、回归风险打分）：
   `spec-round7-cost-axis.md` §4 弱点 4 已写明"本轮证明的是降本不是更懂"，排序题属下一片。
6. **不做多表列族合并**（把 `history_order`/`recharge_order`/`policy` 的 `status` 当"同列族"）：
   `gold-alpha.json` `openQuestions[1]` 说这会让题面退化成 grep 题；出口按表严格隔离。
7. **不承诺 hook 件的方法体级展开**：B1 只回答"哪条声明生效 / 哪些被排除"，
   不重排或合成 `tmp/model/*.php` 的产物内容（`runtimeArtifactPresent` 只做存在性提示）。

---

## 10. 我没能证明什么

1. **没跑真实裸组验证"带 A/B 出口到底省多少 credits"**。§6.3 的桥侧代价用的是**既有出口的同类调用**
   外推（`$/phpls/table` 实测 4,232 字节 / 15 条），`$/phpls/impact` 的真响应未存在、未测。
   成本结论必须等第七轮 α 正式轮（双臂各 3 rep）落盘 `platform_jsonl` 才算数。
2. **没证明 A 能过 precision 这一侧**。S2 的 1.0000 precision 被 `slice-report.md` §闸门 8
   自判为"与本卷金标同源、部分同义反复"；我的 §7.1 门槛照抄了 0.90，但**这个数没有独立 oracle**。
3. **没证明 §4.1 的 ext 顺序问题在实践中出现**。本仓 12 个 ext/model 模块里，同方法名出现在
   **多个**深度 1 ext 件的簇我未逐簇穷尽（只核了 im/user）；`excluded[]` 的 `order-unstable` 分支
   目前是防御性设计，不是实测需求。
4. **没证明 `class/` 件在两仓之外也不参与合并**。`extensionLevel==2` + 实存 `ext/_<site>/` 的仓库会让
   站点层路径生效（`router.class.php:1537`、`model.class.php:117` 的 site 优先分支），本仓不可达；
   与 `main-verification.md` §5 末条同结论。
5. **没核 `helper::ls` 的 glob 序保证**。§4.1 的"多 ext 件须降 medium"是基于
   PHP 文档层未承诺排序，不是本平台实测；若后续证明 `glob` 在本平台恒字典序，该分支可收紧，
   但**换机不可移植**这一点仍要留在文档里。
6. **没复算 §4.4 第 6 条的 35 vs 38 差**（只标出两处口径不一致，未判定谁错）。
7. **没做第三语料的规模普查**：A 的出口形状是按 legacy-cms 一仓的 87 行金标设计的，
   换 ThinkPHP 变体（`I('post.x')` 键名注入、`->alias()`、`join` 数组形）会不会崩契约，未知；
   `spec-table-usage-sites.md` §7.1/§7.5 登记的这些不建模项在 A 上同样是漏。
8. **没测新出口与请求侧过滤的相互作用**：`_phpls.scope:"first"` 目前只对标准位点方法可用
   （`AB-PROTOCOL.md:104-118`），`$/phpls/*` 走的是各自 `query` 裸 JSON 的 `scope` 键
   （`membersParams.Scope`，`internal/lsp/members.go:25`）——A 用哪一条要先拍板（§11-Q3）。

---

## 11. 待主控拍板的开放问题

| # | 问题 | 备选 | 我的倾向与理由 |
|---|---|---|---|
| Q1 | A 是**新出口 `$/phpls/impact`** 还是 **`$/phpls/table` 的第 4 段 `columns[]`**？ | 新出口 / 平级段 | 新出口：`table` 的响应已是 4 KB 级（本次实测），再挂 87 条列位点会让"表归属"这一既有判据被淹没，且 `spec-table-usage-sites.md` §2 已确立"平级段只加事实、不改语义"的先例上限 |
| Q2 | §5.2 的 `guard` 换成结构判定后，**金标 87 行要不要重算 `guard`**（现有 42/4/41 三分与源码不一致）？ | 重算 / 沿用并在 spec 里注明 | 重算一次（只读脚本），否则 §7.1 的"form 分列比对"会拿一个自相矛盾的字段当靶 |
| Q3 | `impact` 的一方代码过滤走 `firstParty` 布尔还是 `scope:"first"` 字符串？ | 复用 `membersParams.Scope` 口径 / 新键 | 复用 `scope`，并把 `AB-PROTOCOL.md` §术语撞车提醒（第 99-102 行）扩写一句"`impact` 的 scope 同 members 通道" —— 本协议文件现由另一棒持有，需协调 |
| Q4 | B1 的 `live` 段默认开还是默认关？ | `withLive:true` 显式开 / 默认开 | 默认关：§2.2 的既有调用方（含 NB 侧）拿到的响应必须逐字不变，否则违反 `spec-agent-protocol-extensions.md` §2 红线 |
| Q5 | 索引期是否要为"无 class 声明的合并片段"新建常驻结构（会触发 `IDXVersion 7` 与快照失效）？ | 查询期线性扫 / 索引期物化 | 先查询期线性扫（对齐 `spec-table-ownership-index.md` §2.1 方案 A"刻意不建反向 map"的精神），规模数据出来再谈物化；本禅道仓 ext/model 只有 11 件，线性扫代价可忽略 |

**第七轮实测对 Q1/Q4 的补强（2026-12-18 20:4x）**：带桥组 rep3 在会话内直接撞上了 Q4 的隐患——
`$/phpls/members` 给它的是"未按类型过滤的整词面"（`$_validate` 163 命中），对字符串字面列名 `status` 零帮助，
它因此退回 grep。⇒ **不建议靠给 `members` 再加一个 `column` 过滤参数来解决**：缺的是
"某表的某列在哪些行被消费"这个**新语义**（含 ORM 数组形与原生 SQL 串），不是既有成员面的过滤参数。
这同时支持 Q1 选**新出口 `$/phpls/impact`**。原始自述见
`testdata/agent/results/2026-12-18-round7-axis/answers/T7-alpha-order-status_bridged_3.meta.json`（只引一句，语料纪律见 §7.4）。

### 11.1 拍板记录（2026-12-18 21:1x CST，主控按 §11 表中"我的倾向"全条采纳后开工）

用户指令是「继续下一步，干起来，要快」，未逐条回答 Q1–Q5 ⇒ **以下五条是我按已写明倾向代拍的**，
每条都附"若你要改，代价是什么"，方便一句话推翻其中任意一条而不必回退全部实现：

| # | 决定 | 代拍理由（已在 §11 写明，这里只补执行口径） | 若要改判，代价 |
|---|---|---|---|
| Q1 | **新出口 `$/phpls/impact`**，不挂 `table` 的第 4 段 | `table` 响应已 4 KB 级，再挂 87 条列位点会淹掉"表归属"既有判据；`spec-table-usage-sites.md` §2 的"平级段只加事实"先例到顶 | 改成 `table.columns[]` ≈ 重写响应结构与两套 harness 用例，索引/扫描层不动 |
| Q2 | 金标 `guard` **重算一次**（只读脚本，产出差分表，不改金标本体） | §5.2 把 guard 换成结构判定后，现有 42/4/41 与源码不一致；不重算就拿自相矛盾的字段当 §7.1 靶 | 沿用不改 ⇒ §7.1 第 2 条"四态分列比对"只在 `form` 维度做，`guard` 维度标"不可信" |
| Q3 | 一方代码过滤走 **`scope:"first"`**（复用 `membersParams.Scope` 通道），响应里仍回 `firstParty` 布尔字段 | 一条参数两条通道必然漂移；`AB-PROTOCOL` 第 99–102 行的术语撞车提醒扩写一句即可 | 改新键 `firstParty:true` ⇒ 与 members 口径分叉，协议文件要加一节 |
| Q4 | **B 段 `live` 默认关**，要 `withLive:true` 显式开 | §2.2 既有调用方（含 NB 侧）响应必须逐字不变，否则违反 `spec-agent-protocol-extensions.md` §2 红线；第七轮带桥 rep3 的实测自述也证明"默认给整词面"是负收益 | 默认开 ⇒ 需要重跑全部既有 `$/phpls/*` 断言并改 NB parity 基线 |
| Q5 | 列位点**查询期线性扫**，本片**不 bump `IDXVersion`** | 对齐 `spec-table-ownership-index.md` §2.1 方案 A"刻意不建反向 map"的精神；`internal/index/col_sites.go` 的 `ScanColumnSites` 是**纯函数**（不进 `FileIndex`、不落盘）⇒ 没有快照失效面 | 若后续要索引期物化：`FileIndex.ColSites` + `IDXVersion 6→7` + 旧快照被 `Load` 拒的 unit 断言，三层一起加 |

**开工波次（写边界＝包边界，接线文件主控独占）**：
`internal/index/col_sites.go`（扫描层）｜`internal/semantic/taint.go`（同方法进袋回溯）｜
绑定规则取证（`~/tmp/r8binding/`，只读）｜主控写 `internal/lsp/impact.go` + `server.go` 注册 +
`stats.go` 计数 + 探针白名单 + 两套 harness + `testdata/cases.json` 用例。

## 12. 建片落地记录（2026-12-18 21:3x CST，主控直办）

### 12.1 已实现的面

`$/phpls/impact` 已进代码：`internal/lsp/impact.go`（出口与判定）+
`internal/index/col_sites.go`（列位点词法扫描，**纯函数、不进 FileIndex、`IDXVersion` 不 bump**＝Q5）
+ `internal/semantic/taint.go`（同方法进袋回溯 + `StmtSpan`）；
注册走 `server.go` 的 `$/phpls/impact` + `Experimental.phpls.impact`，
计数进 `$/phpls/stats`（`impactQueries/Truncated/BudgetSkip/FilesScanned`），
探针白名单加 `$/phpls/impact`（同 `$/phpls/*` 分支，`params` 通道仍拒）。
两套 harness 都进：内部 `runRequest` 的 `impact` 分发 + 线上 `wireSummary` 的 `impact` 归一化，
`testdata/cases.json` 新增 **20 例**（四态归一、`via=array_merge`、`guard` 结构判定、
宿主类内操作别表句柄拒收、注释行、N7 空参两条、未知键告警、scope 双条、host 入参、扫描态同指纹）
⇒ 基线哨兵 `222/12 → 241/13`。
顺手补了 harness 的一处**假绿面**：`resultRaw` 此前把 JSON-RPC **error 帧读成空结果**，
于是"期望报错"的用例在线上必红、而"期望空集"的用例在线上**假绿**；
现由 `resultOrErrorRaw` 把 error 编成 `"<request> error: …"` 与内部流同形（三条流共用）。

### 12.2 建片过程里挖出的一个既有产品 bug（`classFamily` 集合算错）

**症状**（实测，非推断）：`host:"ZtIcOrderModel"` 还原不出表名——`hostFamily` 返回 `{ZtIcOrderModel}`，
而 `$tableName` 声明在父类上。根因：`classFamily` 先 `f := {root.Qualified}` 再调
`walkAncestors(root, f, 0)`，而 `walkAncestors` 的入口守卫是"已在集内即返回"⇒ **第一步就退出，祖先整条链静默丢失**。

**第一次修复是错的，且错得更隐蔽**：把种子去掉后祖先回来了，但后代判定用的是
"命中 fam 里任意一个就算后代"⇒ 公共基类的**所有表亲**都被判成后代。
legacy-cms 实测：`Acme\Insurance\Model\Base\Order` 的 `declaredBy` 从 1 涨到 **329**，
`$/phpls/impact` 首跑因此吐 253 条位点、precision 0.1496。

**最终口径**：家族＝`祖先(root) ∪ {root} ∪ {ci | root ∈ 祖先(ci)}`，后代判定只认 root 自身。
两个方向的错都不崩溃、只静默扩缩集合——这正是宪章判例 C 那一类，
**它是由出口级正控的数字打脸才发现的，不是由任何单测发现的**（既有 222 例里没有一条能区分
"表亲算不算后代"，登记为 §12.4 的补测欠账）。

### 12.3 正控轨迹（同一把尺：`-tol 2 -kinds read,write -scope closed`，分母 85 簇）

| 版本 | sites | recall | precision | 说明 |
|---|---|---|---|---|
| v1（fam 表亲爆炸） | 253 | 0.4118 | 0.1496 | `hostResolved=329` |
| v2（家族修正） | 58 | 0.3765 | 0.6154 | 收紧后召回塌了——文件闸太窄 |
| v3（文件闸加词面候选） | 162 | **0.8941** | 0.5241 | 词闸口径取自取证报告：文本含宿主短名/表串＋列名 ⇒ 170/1106 文件 |
| v4（句柄只认字面量 + 语句级归并） | 100 | 0.8588 | **0.7604** | 去掉"`$order` 变量名即归属"的假锚；同语句只出一行 |
| v5（加"独立重赋值撤证"barrier） | 91 | 0.8000 | 0.7640 | **已撤销**：只减 2 条 extras，却杀掉 7 条 gold 行 |

**尚未过 §7.1 的双 0.9**，缺口已按证据分好类（不是笼统"待调参"）：

- **extras 23 条里 18 条是 `where` 系的 `inject:*` 误报**（`inject:where@` 9、`orderWhere` 5、
  `updateData` 2、`params` 2）。**这条不能靠"独立重赋值即撤证"（取证报告 R3）解决**：
  我把 R3 实现进 `taint.go` 后跑了 A/B（`~/tmp/r8impact/out/ans-{bar,nobar}.json`），
  结果是 **recall 0.8588→0.8000、precision 0.7604→0.7640**——减 2 条 extras、杀 7 条 gold 行，
  被杀的恰是第七轮六臂全漏的硬行（`Model/Order.php:906/907`、`Auser/Order.php:769/801/802`、
  `Auser/Order.php:769/801`：进袋行与消费行相隔 100+ 行，中间那些 `$var = …` 是**同袋改写**而非**整袋替换**）。
  R3 要成立必须先分清这两种，代码里已留注释登记，**规则已撤销**，`taint.go` 回到 A 交卷版。
- **missing 12 条＝6 literal + 3 proj + 3 rawsql**，全是"列名就在行上"的形态，
  与 taint 无关：金标的落点是**该语句里第一个让列进 SQL 的行**，其中
  `$data = ['status' => …]` 这类**数组构造行本身**会被金标记为落点（`SalesmanController.php:332/351`），
  而本出口把落点钉在动词行⇒ 需要按 §3.2 的"第一个让该列进入 SQL 的行"重排落点选择，
  外加扫描层对 `query()` 串在更早行的 3 条 rawsql 的补捕（v4 把 8 条压到 6 条，说明语句归并误伤了 rawsql）。
- **一条被实测否证的优化不要做**：照 `$/phpls/table` 的先例只保留 `basis=anchor|family`
  会把 fail-open 滤掉——实测 fail-open 这一档 **precision 0.809 优于 anchor 的 0.736**，
  且承担 77 条命中里的 38 条；滤它等于拿 recall 换负收益。impact 的闭集口径与 table 不同，已写死在这里。

### 12.4 登记欠账

1. `classFamily` 的"表亲不算后代"目前**只有出口级正控能钉住**，需要补一条 unit/wire 断言
   （形状：`Base → Mid → Leaf` 加一个 `Base → Sibling`，查 `Mid` 的家族必须含 `Leaf` 不含 `Sibling`）。
2. 落点选择规则（数组构造行 vs 动词行）要在 §3.2 里写死成可复算的一句话，否则金标与本出口会长期差 6 条。
3. 语句归并对 `rawsql` 的误伤要用金标 6 条 rawsql 行做判别题回测。

### 12.5 当前状态与下一步（21:3x）

守门全绿：`REGRESSION pass=240 fail=0 xfail=1 total=241` / `SCAN 13/13` / `SCAN WIRE 13` /
`WIRE asserted=238 fail=0` / `selftest ok`（新增 20 例全部进流）。
正控 **v4 = recall 0.8588 / precision 0.7604**，**未过 §7.1 的双 0.9**，第八轮按 §7.1-④ 不得发射。
剩余缺口按证据分派：
- 精度侧 23 条 extras：11 条被金标 `excluded[]` 点名（来源不明类）、其余集中在
  `where` 系 `inject:*`——需要的是"同袋改写 vs 整袋替换"的判别，不是撤证粗化；
- 召回侧 12 条 missing（6 literal + 3 proj + 3 rawsql）：落点行选择规则（金标取**数组构造行**，
  本出口取动词行）与 `query()` 串在更早行的 3 条 rawsql 补捕。
两者都要**先补金标侧的判别证据**（读那 12 行的语句窗），再改代码；
在这之前不再动 `taint.go` 的判定宽度。

### 12.6 第二轮收口（2026-12-18 22:2x，规则 A/B + 两条剪枝）

| 版本 | sites | recall | precision | 动作 |
|---|---|---|---|---|
| v4（已推） | 100 | 0.8588 | 0.7604 | — |
| v5 barrier（撤销） | 91 | 0.8000 | 0.7640 | "独立重赋值即撤证"：减 2 extras 杀 7 条 gold（含第七轮六臂全漏的硬行）⇒ 撤 |
| v6 ＝ v4+规则 A | 106 | 0.9294 | 0.7745 | 多行数组落点：`->where([` 换行、键在后续行时，落点取**该语句括号内**首个可见列名的行 |
| v7 ＝ v6+规则 B | 106 | 0.9412 | 0.7843 | rawsql 跨行回溯（距离集 {1,1,2,3,18,24} ⇒ 窗口 30），并要求窗口内出现表标识 |
| v8 ＝ v7+下标读剪枝 | 104 | 0.9412 | 0.8000 | `$order['status'] != X` 是 PHP 侧分支，不算列位点；`$w['col']=` 的进袋写必须保留 |
| **v9 ＝ v8+FROM 表名**（当前） | **102** | **0.9412** | **0.8163** | rawsql 的表以 `FROM/JOIN/UPDATE/INTO` 后的标识符为准（`from policy` 的 status 不算 order） |

**v9 已把取证报告里判给我的 4 条误报全部拦掉**（2 条下标读、2 条 FROM 表名），
剩余 extras 经逐行源码裁定属**金标问题**：详见
`testdata/agent/results/2026-12-18-round7-axis/gold-differential-r8.md`（18 条：6 条 `excluded` 理由与源码矛盾 + 12 条整漏）。

**§7.1 双 0.9 的判定因此改变性质**：冻结口径 0.9412 / **0.8163**，实现侧封顶即此数——
再压 precision 只能靠"故意看不见真位点"（把判卷错误当成目标函数）。差分口径 0.9515 / 1.000。
⇒ 放行需要用户二选一：**(i) 授权按差分重冻结金标 v2**（代价：此前 `gold-alpha.json` 的历史分数不可比，
须在 roadmap 登记范围）；**(ii) 第八轮判据改用差分口径 + 同时报冻结口径**（不改金标，AB-PROTOCOL 第 19 条已写死程序）。

**建片过程累计修掉的既有产品缺陷（都不是单测发现的，是数字打脸发现的）**：
1. `classFamily` 祖先静默丢失（先 seed root 再走 `walkAncestors`，被入口守卫第一步弹回）；
2. 修 ①后引入的**表亲误纳**（后代判定"命中家族任意成员即可"）——`Base\Order` 的 `declaredBy` 1→329；
3. 子类覆盖 `$tableName` 后仍被当父表宿主；
4. 线测把 JSON-RPC **error 帧当空结果** ⇒ "期望空集"的用例假绿；
5. `colFirstInStatement` 的语句窗与 `from \`order\`` 反引号截断（`e > 0` 应为 `e >= 0`，实测吞掉一条真位点）。

同批建成并**独立复验**的另一半：**B1 段 `withLive`**（禅道 `ext/model` 合并的"哪条声明活着"）——
mini-gold 4 簇 **4/4 逐字命中** `declaredIn`，`excluded[]` 正确点名 `not-merged:ext/model/class`
与 `overridden-by-ext`，`nextHop via=loadExtension('xuanxuan')`；`withLive` 缺省与旧响应逐字节相同（Q4 红线）；
cases +7 例，基线 249/14。
