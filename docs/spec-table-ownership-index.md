# spec：表名 → 宿主模型的归属索引（真索引，不是名字变形）

状态：**已落地（切片 8，2026-12-18）**。落地记录与口径修正见 §9。
范围：`internal/index/{file,workspace}.go` 一处字段 + `internal/lsp` 一个新只读出口 + hover 溯源加一键 + fixture/用例。
上游：`docs/spec-agent-protocol-extensions.md` §3.2 登记项 4（`Hover._phpls.tableName` 因"算不出来"被**删键**，
[spec:159,176](file://~/Go/phpls-go/docs/spec-agent-protocol-extensions.md#L159)）与其 §3.7 第 2 条"另立 spec"；
派工表第 **8** 条 [spec:898](file://~/Go/phpls-go/docs/spec-agent-protocol-extensions.md#L898)。
动机锚：第四轮 T4 题型"同名方法实际落到哪张表/哪个模型"（`testdata/agent/golden/T4.json` 已入库）。

## 0. 一句话结论

仓库里**没有任何表名知识**。今天唯一的"表→类"逻辑是
[`tableToClass`](file://~/Go/phpls-go/internal/semantic/receiver.go#L422)（receiver.go:422-438），
它是把 `M('fixture_order')` 里的字符串**驼峰化成一个类名再去查**（`fixture_order`→`FixtureOrder`），
既不看任何 `$tableName` 字面量，也不产生可查询的映射。索引里连那个字面量**都没被存下来**：
`index.Entry` 没有"属性默认值"字段（[file.go:12-26](file://~/Go/phpls-go/internal/index/file.go#L12)），
`parser.Member` 也没有（[parser/types.go:20-32](file://~/Go/phpls-go/internal/parser/types.go#L20)）。
本片把 `$tableName` 的**声明值**在索引期落到 `ClassInfo` 上，并给它一条查询出口——
使"这张表是谁的"从"读 250 个文件"变成一次 O(类数) 扫描。

## 1. 取证

### 1.1 今天到底存了什么（逐条核过，不是推断）

| 问题 | 结论 | 位置 |
|---|---|---|
| 属性声明的字面值入索引吗 | **不入**。`BuildFile` 走真实成员循环时只赋 `e.Type = m.Type`，默认值从头到尾没读 | [index/file.go:105-116](file://~/Go/phpls-go/internal/index/file.go#L105) |
| AST 里能拿到字面值吗 | **不能直接拿**。`parser.Member` 只有 `Kind/Name/Type/Modifiers/Doc/Return/Params` 与四个字节偏移，无默认值字段 | [parser/types.go:20-32](file://~/Go/phpls-go/internal/parser/types.go#L20) |
| 那字面值在哪儿 | 在**源码**里：`semantic.declDefault(src, m.NameEnd)` 从名字末尾向右找 `= '...'`。这条已有实现，只在 **hover 期**跑，产出的 `r.Default` 只进 markdown，**不入索引** | [semantic/var.go:304-319](file://~/Go/phpls-go/internal/semantic/var.go#L304)、消费点 [:175-179](file://~/Go/phpls-go/internal/semantic/var.go#L175) |
| 所以 `$tableName='order'` 在索引里长什么样 | 一条普通 property 条目：`Kind:"property"`、`Name:"$tableName"`、`Parent:<类名>`、`Type:""`（无类型声明）、`Synthetic:false`。**值不在任何字段里** | [index/file.go:105-113](file://~/Go/phpls-go/internal/index/file.go#L105) |
| 反向映射存在吗 | 不存在。工作区只有 `byClass/byFunc/byConst/byShort/byShortCI` 五个正向 map | [index/workspace.go:10-24](file://~/Go/phpls-go/internal/index/workspace.go#L10) |
| 唯一用到表名的地方 | `conventionClass` 处理 `M('t')`/`D('c:t')`/`loadModel('m')`，靠 `tableToClass(arg)` **猜类名**再 `LookupClass` | [receiver.go:377-400](file://~/Go/phpls-go/internal/semantic/receiver.go#L377)，调用点 :383 / :397 |

`declDefault` 这条是**好消息**：字面值的提取逻辑已存在且已在真实代码上跑通（属性声明 hover 的"默认值 \`'plain'\`"就是它，
用例 `hover-prop-decl-plain`），本片只是把同一次提取从查询期挪到索引期。

### 1.2 名字变形不是归属：一个真实反例

`app/insurance/Model/Base/Agency.php`：

```
:37  class Agency extends Model
:40      protected $tableName = 'agency';      ← 真表名
:41      protected $name = 'BaseAgency';       ← ThinkPHP 的另一个命名属性
```

把 `$name` 当表名喂给现有 `tableToClass` 得到 `BaseAgency`，而该类**真实类名是 `Agency`**
（`grep -rn "^\s*class Agency\b"` 命中 `Base/Agency.php:37`、`Model/Agency.php:15`、`vendor/allianz/.../Agency.php:10` 三处）。
⇒ **驼峰化与"谁拥有这张表"之间没有可逆关系**，这是本片必须建真索引而不是继续猜名字的实证依据。

### 1.3 真实语料的规模与形状（命令与结果都可复现）

```
cd ~/PHP/legacy-cms-repo/legacy-cms
grep -rn --include='*.php' -E "\\\$(tableName|trueTableName)[[:space:]]*=[[:space:]]*['\"]" .   # 196 行
```

| 观测 | 数值 | 对设计的约束 |
|---|---|---|
| 命中行 | 196 | — |
| 形如 `[修饰符] $tableName = '...'` 的**类属性声明** | **193** | 索引期只该收这一类 |
| 其余 3 行，全在 `vendor/` | `OT/DataDictionary.php:257` 是**形参默认值** `generate($tableName='')`；`Think/Model/AdvModel.php:631` 是**局部拼接赋值**；`Think/Model/ViewModel.php:43` 是无修饰符的类内默认 | 朴素正则会 100% 误判第一处 ⇒ 必须走 AST 成员循环 |
| 不同表名取值 | **191** | map 规模是 O(表数)，不是 O(符号数)（对照：legacy-cms `symbolEntries=101195`，[spec §1 取证 1](file://~/Go/phpls-go/docs/spec-agent-protocol-extensions.md#L15)） |
| **真实 1:N 碰撞** | **1 个**：`auth_group_access` ⇒ `app/common/Model/Base/AuthGroupAccess.php:16` + `app/insurance/Model/Base/AuthGroupAccess.php:17` | 单值 map 必错（见 §2.2） |
| `''` 的碰撞 | 2–3 处，全在框架基类（`Think/Model.php:124/129`） | 空串**必须**过滤，否则索引里"最热的表"是空字符串 |
| `$trueTableName` 与 `$tableName` 同时声明 | 3 个文件，其中 **2 个取值不同**：`admin/Model/AdModel.php` `trueTableName='cmf_ad'` / `tableName='ad'`；`AdClickModel.php` 同形 `cmf_ad_click` / `ad` | **两个都得存**，且不能合并成一个键（问的是物理表还是逻辑表，是两个问题） |
| 同时声明 `$tableName` 与 `$name` | 73 个文件，其中 **54 个大小写不敏感地不一致**（`$name` 常写成类名 `AuthGroup`/`BaseAgency`/`base_ocr_log`） | **`$name` 一律不进索引**（§1.2 的实证版本） |

### 1.4 ZenTao 侧：这个能力**基本无用**，必须写在脸上

```
cd ~/PHP/pms-fork
grep -rn --include='*.php' -E "\\\$tableName[[:space:]]*=[[:space:]]*['\"]" .
./www/wechatmp/src/control.php:28://        $tableName = 'zt_hongbao_log';   ← 注释掉的
./www/wechatmp/src/control.php:74:        $tableName = 'zt_hongbao_log';      ← 方法体里的局部变量
```

**整个禅道语料里 `$tableName` 的类属性声明数 = 0。** 仅有的两处一处在注释里、一处是局部变量
（第 74 行往下是 `$this->dao->select('*')->from($tableName)`，DAO 风格）。⇒

1. 本片的能力边界是 **ThinkPHP 形状**（`class X extends Model { protected $tableName = 't'; }`）。
   禅道的表知识住在 `->from('zt_x')` / `$this->config->db->prefix` 里，那是 §4 第 4 条明确不做的另一片。
2. 这个"0 属性声明 + 1 注释 + 1 局部变量"的语料恰好是**两条负控的天然靶**：
   注释行与局部变量都必须**不**产生归属条目（§6 N3/N4）。
3. 更要紧的是它证伪了本 brief 开头那句"两个语料都是 vendor 形状"的隐含假设——
   在表名这件事上两个语料**不是一个形状**，别拿 legacy-cms 的数字给禅道做承诺。

### 1.5 归属必须沿继承链展开（T4 的真实结构）

`testdata/agent/golden/T4.json` 的落点符号写成 `order::makeSn`，其判型依据原文：

> 表绑定：`app/insurance/Model/Base/Order.php:49-52`（`use Think\Model`、`$tableName='order'`）…
> `app/insurance/Model/Order.php:44` 与 `api/Controller/Auser/Order.php:52` 均
> `extends Acme\Insurance\Model\Base\Order`

实测确认：声明 `$tableName='order'` 的**只有 Base 那一个文件**，而调用点写的是 `new Order`（`Model\Order` / `Auser\Order`），
两者都**不重新声明** `$tableName`。⇒ 一张"表→声明类"的表若只回 `Base\Order`，
对 T4 那道题**没用**：agent 要的是"哪些类实例出来的东西落这张表"。
所以查询面必须做家族展开，且**复用既有 `hostFamily`**（[members.go:188-215](file://~/Go/phpls-go/internal/lsp/members.go#L188)），
不新造第二套家族遍历（§2 红线 3 的精神）。

## 2. 设计

### 2.1 存储位置：`ClassInfo` 的两个字段，**不新增反向 map**

先摆两条路。

**方案 A（选定）：值挂在 `ClassInfo` 上，查询时线性扫**

```go
// index/file.go 的 ClassInfo
Table      string // 声明的 $tableName 字面量（逻辑表名，不含前缀）；无则 ""
TrueTable  string // 声明的 $trueTableName 字面量（物理表名）；无则 ""
```

查询 `$/phpls/table{table:"..."}` 时遍历 `s.ws.AllClasses()` 比对两个字段。
代价 = O(类数) 一次字符串比较：legacy-cms `class:7713` 条（[spec §1 取证 1](file://~/Go/phpls-go/docs/spec-agent-protocol-extensions.md#L15)），
与既有实现已接受的同阶扫描同量级——`implementations()` 已经在遍历 `AllClasses()`
（[handlers.go:217](file://~/Go/phpls-go/internal/lsp/handlers.go#L217)），
`hostFamily` 的短名回退同样在遍历（[members.go:199-203](file://~/Go/phpls-go/internal/lsp/members.go#L199)）。

- 利：**零新增常驻结构**。不新建 map、不新建 `[]*ClassInfo` 切片、不动 `Workspace` 字段表
  （[workspace.go:10-24](file://~/Go/phpls-go/internal/index/workspace.go#L10)），
  于是 `docs/spec-resident-memory-slimming.md` 与 `docs/spec-index-persistence-memory.md`
  两条内存治理线**完全不涉及**本片——这是本片最重要的一个决定。
  值随 `ClassInfo` 天然进 snapshot（[persist.go:11-20](file://~/Go/phpls-go/internal/index/persist.go#L11) 序列化 `[]*FileIndex`，
  `FileIndex.Classes` 是其字段），不需要"重启后重建反向索引"这一步。
- 弊：单次查询 O(类数) 而非 O(1)。7713 次字符串比较在 ms 之下；且这是个 **agent 出口**，
  不在 hover/completion 的每键路径上（§4 第 2 条禁止它进热路径）。

**方案 B：`Workspace` 加 `byTable map[string][]*ClassInfo`**

- 利：O(1)。
- 弊：三处必须同时维护（`AddFile` / `RemoveFile` / warm 载入重建），而 warm 路径**根本不跑 `parser.Parse`**
  （[scan.go:85-100](file://~/Go/phpls-go/internal/lsp/scan.go#L85)：命中 manifest 就复用缓存 `FileIndex`，只重建 postings），
  `RemoveFile` 的剪枝已经有过一条独立契约（见 `docs/phpls-refs-summary-contracts` 那类教训与 [refs.go](file://~/Go/phpls-go/internal/index/refs.go)）——
  多一个需要成对维护的结构，就多一类"漏剪一个 map 就长期泄漏/返回死条目"的 bug 面。
  191 个键的查询根本不值得这个风险。⇒ 否。真需要 O(1) 时（表数上千、或要进热路径）再另立 spec 升级到 B。

### 2.2 取值口径（写死，防漂）

在 `BuildFile` 的真实成员循环里，`case "property"` 分支后加一次提取：

- **只认 `Name == "$tableName"` / `"$trueTableName"`**（含前导 `$`，[file.go:14](file://~/Go/phpls-go/internal/index/file.go#L14) 注明"property 含 `$`"）。
  不做前缀/模糊匹配；`$table`、`$tablePrefix`、`$name` 一律不收（§1.3 的 54/73 反例）。
- **空串等于没声明**：存 `""` 而不是 `Table:""` 之外的任何哨兵。框架基类里 `protected $tableName = '';`（§1.3）
  必须落进"无归属"，否则它会成为查询面上最热的键。
- **1:N 是查询面的性质，不是存储面的**：`ClassInfo.Table` 是单值（一个类只有一个 `$tableName`），
  "一个表名对应多个类"由扫描产生（§1.3 的 `auth_group_access`）。
  这条要写清，免得有人去建 `Table []string`。
- **`Synthetic` 成员不参与**（`@property string $tableName` 这类 docblock 注解没有值，
  [file.go:160-163](file://~/Go/phpls-go/internal/index/file.go#L160)）：提取只在真实成员循环里发生，
  `synthFromDoc` 那条路径结构上碰不到。
- 继承下来的 `$tableName` **不物化到子类**（子类 `Table` 保持 ""），由查询期的家族展开给出（§2.4）。
  理由：物化会让 7713 个类各自复制一份字符串，把 O(声明数) 变成 O(类数)，且改了父类要重扫全族——
  **索引存事实，查询算闭包**，与 `Merge` 的做法一致（[workspace.go:257](file://~/Go/phpls-go/internal/index/workspace.go#L257)）。

### 2.3 提取函数放哪个包（一条会踩到的编译约束）

`declDefault` 在 `internal/semantic`（[var.go:304](file://~/Go/phpls-go/internal/semantic/var.go#L304)），
而 `internal/semantic` **import** `internal/index`（`grep internal/ internal/index/`：
index 只 import `doc` 与 `parser`）。⇒ **`index` 不能调用 `declDefault`，会成环。**

三个选择：

1. 在 `internal/index` 里写一份 10 行的私有 `stringPropValue(src, nameEnd)`——**选定**。
   理由：它只服务索引期，与 hover 期那份的输入边界不同（索引期只要字符串字面值、hover 期要展示原文含引号），
   合并反而要兼容两种口径；且本片不想改 `semantic/var.go`（那是 hover 措辞片的战场，见 `docs/spec-hover-nb-wording.md`）。
2. 把 `declDefault` 下沉到 `internal/doc`（两边都 import 它）：更 DRY，但要同时动 `var.go` 的调用点，
   把两个 spec 的写边界搅在一起。登记为后续可选。
3. 让 `semantic` 在索引期回调：方向错，`BuildFile` 在 `parser.Parse` 之后就会被调用且不持有 semantic。

**索引期版本必须比 hover 期更严**：只接受 `'...'` / `"..."` 单段字面值，
右值以 `const`/函数调用/拼接开头的**一律不存**（`AdvModel.php:631` 那种拼接，见 §1.3）。
这条严度是有代价的（少数动态表名拿不到），但它换来的是"索引里每个值都是字面量"这个可断言的不变量。

### 2.4 查询面

**主出口：新自定义请求 `$/phpls/table`**（与 `$/phpls/members` 同级，经 `capabilities.experimental.phpls` 通告，
注册位 [server.go:107-108](file://~/Go/phpls-go/internal/lsp/server.go#L107)）。

入参：`{"table":"order", "withFamily":true, "limit":200}`。
出参（结构自定义，字段命名与 members 出口对齐，行号一律 1 基、路径仓库相对，同 [members.go:32-43](file://~/Go/phpls-go/internal/lsp/members.go#L32)）：

```json
{ "query":"order", "lineBase":1, "total":1, "truncated":false,
  "classes":[{ "host":"Acme\\Insurance\\Model\\Base\\Order",
               "file":"app/insurance/Model/Base/Order.php", "line":52,
               "via":"tableName", "firstParty":true,
               "declaredBy":[{"host":"Acme\\Insurance\\Model\\Order","file":"app/insurance/Model/Order.php","inherited":true}] }]}
```

- `via` ∈ `tableName` / `trueTableName`：让 agent 知道命中的是逻辑表还是物理表（§1.3 的 `cmf_ad` vs `ad`）。
  **两个键都查**：入参 `"cmf_ad"` 命中 `via:"trueTableName"`，`"ad"` 命中 `via:"tableName"`，
  两个答案都合法且不同，所以 `via` 必须回。
- `declaredBy` 是 `withFamily` 展开出来的**继承面**（§1.5）：声明者 + 其后代。
  家族遍历复用 `refSession.family` / `hostFamily`（[typed_refs.go:166](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L166)、
  [members.go:188](file://~/Go/phpls-go/internal/lsp/members.go#L188)），
  并沿用 §3.5 的确定性排序与 `truncated` 可见性（[members.go:123-130](file://~/Go/phpls-go/internal/lsp/members.go#L123)）。
- 1:N 是**正常返回**不是错误：`auth_group_access` 就该回 2 条，按宿主限定名字典序。
- 查无此表：`classes: []`（**不是 `null`**），沿用 §3.1 已钉的空值口径。

**次出口：`Hover._phpls.table`**——补回 §3.2 删掉的那个键。这次它**算得出来**了：
`hoverTraceOf` 已有 `r.Decl.Qualified`（[server.go:381-393](file://~/Go/phpls-go/internal/lsp/server.go#L381)），
再走一次 `ws.LookupClass`（O(1) map 读，[workspace.go:12](file://~/Go/phpls-go/internal/index/workspace.go#L12)）即可拿到 `ClassInfo.Table`。

但这里有一条**必须论证、不能默认**的上游约束。§3.2 实现约束的原话是
"`_phpls` 只在**已算出**该信息的分支挂载，不得为凑字段再做一次**解析**"。
`LookupClass` 不是解析，所以字面上不违反；但它确实是"为凑字段新增的一次工作"，属精神边缘。
本片给它划一条硬线：**只有当 `r.Decl != nil` 且限定名已在手时才挂**，
不为 `M('x')` 这类"接收者是靠猜出来的类"补 table（那条链上根本没有字面量归属可背书）。
键拿不到就省略（不放空串），与 `Receiver` 同法（[types.go:25-26](file://~/Go/phpls-go/internal/lsp/types.go#L25)）。

**`$/phpls/members` 出参加 `table`**：`memberItem` 已经有 `Host`（[members.go:36](file://~/Go/phpls-go/internal/lsp/members.go#L36)），
顺带带上宿主声明的表名。这样 T4 那条链——"同名方法在 4 个类上 → 哪个类落 `order` 表"——
**一次 `members` 调用就答完**，不需要第二次请求。本片把它列为主出口之外的第一优先收益，
理由见 §3。

## 3. 与 agent 目标的闭环（这条能力为什么值这片）

T4 的金标判据原文（`testdata/agent/golden/T4.json`）：

> 落点 = …`->oneBySn(` 的调用语句，且其**接收者实例的表绑定为 order**…
> 表绑定：`grep -rn "\$tableName = 'order'"` 唯一命中 `app/insurance/Model/Base/Order.php:52`

也就是说，**金标本身是靠一次全库 grep 建出来的**，round-2 README 写的是"逐行读赋值 + 桥 definition 交叉判型"
（`testdata/agent/results/2026-12-18-round2/README.md:14`）。这正是"读 250 个文件"的形态。
本片把这个 grep 变成索引里的一条事实，链路是：

```mermaid
graph LR
  Q["同名方法属于哪张表 / 哪个模型"] --> M["$/phpls/members name=oneBySn withRefs"]
  M --> T["每条 memberItem.table"]
  T --> F["表名=order 的那 1–2 个宿主"]
  F --> R["只对这些宿主做 withRefs 的引用面"]
  style T fill:#d5f5e3
```

对照 §1.5：今天的 `members` 出口会回 `RechargeOrder` / `PolicyCombination` / `Order` 等**全部同名宿主**
（round-4 记录的候选面 252 vs 答案面 29），而 `table` 字段把"选哪个宿主"从
"读方法体找 `new X`"降级成"读一比特字面值"。

**同时把一句不好听的话写在这里**：round-4 的结论是 T4/T5 的判别力预检失败——
答案点全在"同函数 30 行内有 `new X`"的形状里，裸 grep 也能定宿主
（`docs/spec-agent-comprehension-roadmap.md` 第 4 轮那段的自我更正）。
所以本片**不承诺**"桥独占 ≥N"，它承诺的是一件事：agent 不再需要为了定宿主去读 250 个文件。
能不能翻成 P1 闸门的分数，取决于第五轮选不选一道"跨函数/跨文件定宿主"的题——
**那是出题问题，不是本片能自证的东西**，按 AB-PROTOCOL 新前置的"开跑前桥漏必须 ≥2"闸门走。

## 4. 明确不做

1. **不改 `conventionClass` / `tableToClass` 的判定**（[receiver.go:377-438](file://~/Go/phpls-go/internal/semantic/receiver.go#L377)）。
   有了真索引之后，`M('ad')` 完全可以不再靠猜名字而是查索引——但那是**判定变更**，
   会让 `hover-modelfactory-*` 5 条旧例的 owner 取值有可能变色，属 `spec-anchor-ast-gate` 那一档的性质，
   不在"新增只读出口"这片里做。登记为第 3 步之后单独申报。
2. **不做表前缀（`cmf_` / `zt_`）的配置化推导**。前缀住在 ThinkPHP 配置文件里（`db_prefix`），
   读它要引入配置解析与项目约定耦合；本片只回**字面声明**的两个名字，`via` 字段把差异交给调用方。
3. **不做列名/字符串字面量索引**（`where(['sn'=>…])` 落 `order.sn` 的归属）。
   上游 §3.7 第 2 条已把它划给另一个 spec，本片不开那个口子。
4. **不做禅道 DAO 形状**（`->from('zt_x')`）。§1.4 已证它在 `$tableName` 面上是 0，
   要覆盖它需要的是"SQL 字面量 → 表"索引，与本片是两套判据。
5. **不物化继承**（§2.2 末条）。
6. **不建 `byTable` 反向 map**（§2.1 方案 B 的三条代价）。
7. **不碰 `testdata/agent/golden/*`**：T4 金标已冻结，本片不改口径。

## 5. 验收（先红后绿）

### 5.1 前置

- 新 fixture `testdata/fixtures/tableown.php`：`ZtTableBase`（`protected $tableName = 'zt_own_base';` + 
  `protected $trueTableName = 'cmf_zt_own_base';`）、`ZtTableChild extends ZtTableBase`（**不重声明**，钉 §2.2 继承口径）、
  `ZtTableDupA` / `ZtTableDupB`（**同一个 `'zt_own_dup'`** 声明两次，钉 1:N）、
  `ZtTableNameTrap`（只有 `protected $name = 'zt_own_nameonly';`，钉 §1.3 第 6 行那条 54/73 的坑）、
  以及一个方法体里的**局部** `$tableName = 'zt_own_local';`（钉 §1.4 禅道形状）。
  表名字符串全部带 `zt_own_` 前缀，确保不与任何既有整词面碰撞。
- `wireMethod` 加 `case "table": return true, "$/phpls/table"`（[wire_regress_test.go:135-166](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L135)），
  `wireParams` 复用 `c.Params` 透传（[wire_regress_test.go:171-176](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L171) 已是这个形状）。
- `runRequest` 加 `case "table"` 走 `s.onTable(...)`，断言面照 `membersSummary` 自成一类（[regress_dispatch_test.go:12-21](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L12)）。
- `IDXVersion` **必须 4 → 5**（[workspace.go:26](file://~/Go/phpls-go/internal/index/workspace.go#L26)）。
  这条不是形式：warm 路径直接复用缓存 `FileIndex` 且不重新 `Parse`（[scan.go:85-95](file://~/Go/phpls-go/internal/lsp/scan.go#L85)），
  旧快照里没有 `Table` 字段 → 解出来是 `""` → 查询面**静默返回空**，
  一次"索引看起来建好了但表归属全空"的错答比崩更难查。
  **这条测不到**：harness 每次现扫不落盘，`cases.json` 断不出版本不匹配。
  登记为不可断言项，靠 §5.3 的一条 unit 兜一半（见下），另一半靠人 review 时核 `IDXVersion` 变更。

### 5.2 用例清单（4 条，内部 + 线同时进）

| 用例 id | 断言 | 为什么能翻红 |
|---|---|---|
| `table-exit-declaring-class` | `$/phpls/table{table:"zt_own_base"}`：`exactCount` 与 `contains` 同时钉住 `ZtTableBase` 的 `via=tableName` **和** `cmf_zt_own_base` 命中同一条目的 `via=trueTableName` | 提取没跑 ⇒ 返回空 ⇒ 红；只存了一个字段 ⇒ 第二个 needle 红 |
| `table-exit-1n-collision` | `table:"zt_own_dup"` 含 `ZtTableDupA` 与 `ZtTableDupB`，`exactCount=2`，按限定名字典序稳定 | 实现若写成 `map[string]string` 单值 ⇒ 只回一条 ⇒ 红（这条正面钉 §1.3 的 `auth_group_access`） |
| `table-name-prop-not-indexed` | `table:"zt_own_nameonly"` 结果 `absent`（`ZtTableNameTrap` 只声明了 `$name`） | 有人"顺手把 `$name` 也收进来" ⇒ 红。这条是 §1.2/§1.3 结论唯一能变成断言的形式 |
| `table-local-var-not-indexed` | `table:"zt_own_local"` `absent`，且 `ZtTableBase` 的 hay 里不含 `zt_own_local` | 提取从"扫源码正则"实现（而非 AST 成员循环）⇒ 局部赋值被误收 ⇒ 红。**注释里再写一条 `$tableName = 'zt_own_commented';` 同钉**（禅道 :28 的形状） |

### 5.3 unit（不进 cases.json）

- `TestTableIndexRoundTrip`：`BuildFile` → `Save` → `Load` 后 `ClassInfo.Table` 仍在。
  它**不能**验 §5.1 的旧快照兼容（那要一份 v4 fixture，等于造第二个坑），
  但它能钉住"字段真的进了序列化"这件事——漏 `json` tag 就会红。这是 §5.1 那条"测不到"里唯一能救回的一比特。
- `TestTableQueryFamilyExpansion`：`withFamily:true` 时 `ZtTableChild` 出现在 `declaredBy` 且 `inherited:true`；
  关闭时不出现（钉 §2.2 "不物化继承"）。
- `TestHoverTableKeyOnlyWithDecl`：`r.Decl == nil` 的结果**不带** `table` 键（钉 §2.4 末段那条硬线）。

### 5.4 基线预测

对 **193 例 / `REGRESSION pass=192 xfail=1` / `WIRE pass=189 asserted=190`** 快照声明
（193 实测于 `testdata/cases.json`；`asserted=190` = 193 − semanticTokens 2 − documentHighlight 1，见
[wire_regress_test.go:135-166](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L135)）。
**另一票正在改同一份 cases.json（切片 6），基线可能已上移；下列数字只对上面这个快照负责。**

- 新增用例：**5 条**（含 §6 N5 采纳的那条；§5.2 表里先列 4 条，第 5 条由负控当场逼出来）⇒ `total=198`
- `REGRESSION: pass=197 fail=0 xfail=1 xpass=0 total=198`
- `WIRE: pass=194 fail=0 xfail=1 xpass=0 asserted=195 totalCases=198`
- **这些数字是"本片单独落在 193 快照上"的预测，不是多片累加。**
  同期 `docs/spec-request-side-filters.md` 预测 +4（⇒197）、`docs/spec-hover-nb-wording.md` 预测 +4（⇒197）；
  三片都落则 `total=206`，届时以实际计数为准，任何一片都不该拿自己那组数去解释别的片的结果。
- 既有例变色必须为 **0**。风险点已逐个排过：新 fixture 的类名/表名字符串与 36 个既有 fixture 不重名；
  三条 `workspaceSymbol` 用例只断 `contains`/`basenames` 无 `exactCount`（已核 `testdata/cases.json`），
  所以新增一个类不会让它们变色。`hover-modelfactory-*` 5 例不受扰——本片不动判定（§4 第 1 条）。
- 内存侧给一个可核对的数：新增常驻 = 193 个短字符串 + 每 `ClassInfo` 两个 string header（32 B）。
  对照 `ClassInfo.Doc` 摘要化省下的 1.30 MB（`docs/spec-resident-memory-slimming.md` §0 实测），
  本片增量在 legacy-cms 上约 **十几 KB**，不构成内存议题。**这条要写进结论**，免得后来人以为它需要过内存闸门。

## 6. 负控（变异 + 预期翻红的靶）

| # | 变异 | 预期翻红 |
|---|---|---|
| N1 | `BuildFile` 里删掉提取调用 | `table-exit-declaring-class`、`table-exit-1n-collision` 红 |
| N2 | 只存 `$tableName`、丢 `$trueTableName` | `table-exit-declaring-class` 的 `via=trueTableName` needle 红 |
| N3 | 提取规则改成"字段名含 `table` 就算" | `table-name-prop-not-indexed` 红（`$name` 不红，但 `$tablePrefix` 类会带出脏条目） |
| N4 | 把 §2.2 的"只认 `$tableName`"放宽到也收 `$name` | `table-name-prop-not-indexed` 红——这是 §1.2 那个真实反例的靶 |
| N5 | 空串不过滤（`''` 也建条目） | **无既有断言能抓**：`cases.json` 里没有一次 `table:""` 查询。要么加 `table-exit-empty-returns-absent` 一条（本片采纳，见下），要么如实登记测不到 |
| N6 | 反向实现：把归属物化到每个子类 | `TestTableQueryFamilyExpansion` 的 `withFamily:false` 分支红；**cases.json 全绿** ⇒ 登记：继承不物化这条只有 unit 能守 |
| N7 | `IDXVersion` 不 bump | 本地全绿（每次现扫）。**等价于测不到**，按 §5.1 处理：只有 unit `TestTableIndexRoundTrip` 能钉住"字段进了序列化"，钉不住"旧快照被拒绝" |
| N8 | `absent` 与 `classes:[]` 混用（返回 `null`） | `table-name-prop-not-indexed` / `-local-var-not-indexed` 两条 `absent` 例红 |

N5 的处理方式是**当场把断言加上**而不是留一句"以后再说"：采纳为第 5 条用例
`table-exit-empty-returns-absent`（`table:""` 必须回空集而不是把 3 个框架基类当成候选）。
⇒ §5.2 的用例数从 4 修正为 **5**，`total=198`、`REGRESSION pass=197`、`WIRE asserted=195 / pass=194`。
N6/N7 则**不**强行找断言：它们在当前 harness 形状下确实测不到，写明白比写一条恒绿例诚实。

## 7. 风险

1. **字面量口径漏掉的形状**：条件赋值、`$tableName = self::PREFIX.'x'`、连表 `ViewModel` 的多表声明
   （`Think/Model/ViewModel.php:43` 就是框架自带形态）。本片按 §2.3 一律不存 ⇒ 索引**宁缺不假**。
   代价是 agent 遇到动态表名时查不到，退回 grep——与今天相同，不是回退。
2. **`$name` 与 `$tableName` 谁优先**没修判定就先别答：`conventionClass` 今天对 `D('x')` 走
   `tableToClass` 猜名（[receiver.go:397](file://~/Go/phpls-go/internal/semantic/receiver.go#L397)），
   而 §1.3 显示 54/73 的类 `$name` ≠ `$tableName`。索引建成后两者会给出**不同答案**，
   谁对要靠 §4 第 1 条那片去判定；本片期间**不要在文档或 probe 输出里暗示"查表比猜名更准"**。
3. **legacy-cms 的 1:N 只有 1 例，样本薄**：`auth_group_access` 是唯一真实碰撞。
   1:N 的设计不是从统计显著性推出来的，是从"两个模块各有一个同名 Base 类"这个**结构性事实**推出来的
   （§1.3 那两条路径分属 `app/Common` 与 `app/Insurance`）。
   别拿"191 个表名里只有 1 个碰撞"当"单值 map 也行"的论据——那 1 个恰好是权限表。
4. **收益依赖 vendor 是否进索引**（与 `docs/spec-request-side-filters.md` §1.5 同源的那条）：
   `Table` 挂在 `ClassInfo` 上，框架基类里的 `''` 声明不进索引，所以 vendor 侧本来就没数据；
   真正没解的是 legacy-cms `vendor2nd/` 那份模型拷贝是否该被索引——那决定"同一个 `'order'` 会不会回 2 条"。
   本片不改 [build.go:25](file://~/Go/phpls-go/internal/index/build.go#L25) 的跳过表，
   若将来放开，`table` 出口的 `firstParty` 标记（沿用 [members.go:110](file://~/Go/phpls-go/internal/lsp/members.go#L110)）就是区分依据。

## 8. 落地顺序（每步独立可停）

1. **最小片**：只做 §2.1 的两个 `ClassInfo` 字段 + §2.3 的索引期提取 + `IDXVersion` bump +
   unit `TestTableIndexRoundTrip`。这一步**不开任何查询出口**，落地即可用 `$/phpls/stats` 旁的
   一次 `byTable` 计数自检（不进结构，只在 unit 里数）。
   验收＝§6 N1 + §5.3 的 round-trip；基线 `total` 不变（只有 unit 增）。
2. `$/phpls/table` 出口（先不带 `withFamily`）+ §5.2 的 5 条用例进两套 harness + `wireMethod` 注册。
   这一步才第一次改变对外面。
3. `withFamily` 家族展开 + `declaredBy` + §5.3 的展开 unit。
4. `memberItem.table`（§2.4 末段）——把 T4 那条链在一次 `members` 调用里闭合。**这是本片真正被 agent 用到的一步**；
   前两步只是让它可查。
5. `Hover._phpls.table` 补回 §3.2 删掉的那键，附 §2.4 末段那条硬线的断言（`TestHoverTableKeyOnlyWithDecl`）。

第 1 步之后就可以停：索引事实已入库，查询面随时可加且不需要重扫。

## 9. 落地记录（2026-12-18，实现期对本文口径的修正与钉死）

代码落点：`internal/index/file.go`（ClassInfo.Table/TrueTable + extractTableDecl/stringPropValue）、
`internal/index/workspace.go`（IDXVersion 4→5）、`internal/lsp/table.go`（`$/phpls/table`）、
`internal/lsp/members.go`（memberItem.table）、`internal/lsp/server.go`+`types.go`（hover `_phpls.table`）、
`testdata/fixtures/tableown.php` + cases.json 5 条 + `internal/index/table_test.go`/`internal/lsp/table_summary_test.go`。
负控：`testdata/agent/results/2026-12-18-table-index/negative-controls-table.py|.txt`。

与本文原稿的差异（逐条，均为口径澄清而非设计变更）：

1. **§5.2 `table-exit-declaring-class` 的"一次请求钉两个 needle"原形状不成立**：一次
   `$/phpls/table` 只能带一个 `table` 入参，`"zt_own_base"` 与 `"cmf_zt_own_base"` 是两次请求。
   落地改为：每个返回条目除 `via` 外**同时带上 `tableName`/`trueTableName` 两个声明值**
   （omitempty），单条 `via=tableName` 结果里即可同时钉住两条提取都跑了；N2 变异（丢 trueTableName）
   由 needle `trueTableName=cmf_zt_own_base` 翻红。这不违反 §1.3"两个键不能并"——并的是展示，不是查询。
2. **§5.2 `table-local-var-not-indexed` 同理拆不清成两个请求**，落地为**一条**用例：
   查真主 `"zt_own_base"`（非空前提 `contains ZtTableBase`）+ `notContains zt_own_local/zt_own_commented`。
   局部赋值与注释行都写在 ZtTableBase 类体里，naiveTableScan 变异（后写覆盖）会把它顶掉，
   两条 needle 同时翻红——局部/注释两个靶都由这一条守。`table:"zt_own_local"` 的直接 absent
   由负控 M8 实测覆盖，未另立第六例（保持 §5.2 的 5 例预算）。
3. **§6 N5 的"空串过滤"在存储面是等价变异**：`ClassInfo.Table` 零值本就是 `""`，
   删掉 `extractTableDecl` 的 `v != ""` 守卫无任何可观测差异（负控 M5 实测双 harness 全绿，
   已如实登记）。该规则**可断言的半边**是 `onTable` 的 `q == ""` 短路，由用例
   `table-exit-empty-returns-absent` + 负控 M4 钉住。守卫两边都保留（存储面那条是防将来
   有人把字段换成哨兵值/`*string` 的护栏）。
4. **§5.1/§6 N7 修正半句**："IDXVersion 不 bump"在 unit 面其实**有**一比特可钉：
   `TestTableIndexRoundTrip` 断 `IDXVersion>=5` 且**伪造 v4 快照必须被 `Load` 拒绝**（版本闸门本体）。
   翻回 4 后 harness 确实全绿（每次现扫不落盘），但 unit 红。cases.json 面仍按原稿登记为测不到。
5. **§2.4 `declaredBy` 的构成钉死**：恒含声明者自身（`inherited:false`，不受 withFamily 开关影响）；
   withFamily=true 追加**后代**（`inherited:true`），= `refSession.family(owner)` 减
   `walkAncestors(owner)`——祖先不继承子类声明的表，T4 要的展开方向是"声明者→后代"。
   未新造家族遍历，复用 `classFamily` 的既有闭包。
6. **§5.4 基线漂移**：本片区落在 **194 例快照**（切片 6 已合入 `refs-selfrec-cycle-terminates`）上，
   不是本文预测的 193。实测：`REGRESSION: pass=198 fail=0 xfail=1 xpass=0 todo=0 total=199`；
   `WIRE: pass=195 fail=0 xfail=1 xpass=0 asserted=196 totalCases=199`。既有例零变色。
7. `hoverTraceOf` 因要查 `ws.LookupClass` 由自由函数改为 `*Server` 方法（§2.4 次出口的实现细节）。
