# spec：落表位点索引（factory / ->table / 原生 SQL 表位），补 `$/phpls/table` 的写法盲区

状态：**本片（2026-12-18）**。上游：`docs/spec-table-ownership-index.md`（切片 8，只建模
`$tableName`/`$trueTableName` 声明与继承链）；动因：第五轮 T6 金标实测（`testdata/agent/golden/T6.json`，
只读对照，**不得反推其点位取舍**）——表 `order` 的 14 个静态位点桥只给出 3 个
（1 直接声明 + 2 继承后代），工厂/`->table`/SQL 表位三类写法 11 个位点（9 个类）全部漏。
本片的可交付：索引期新增"落表位点"事实 + `$/phpls/table` 出口新增 `sites` 段（不改既有字段语义）。

## 0. 一句话与红线

ThinkPHP 3.2 里"落到一张表"有四条静态可判定的通道，切片 8 只盖住了第一条的声明半边：

| 通道 | 例子（legacy-cms 实测计数） | 本片 |
|---|---|---|
| (a) `$tableName/$trueTableName` 字面量声明 | 193 处 | 已有；在 `sites` 里**合成**展示，kind=`declaration` |
| (b) 工厂调用 `M('x')` / `D('x/y')` | `M('…')` 字面量形 309 行；`D('…')` 字面量形 6 行 | kind=`factory`，新增 |
| (c) `->table('x')` 显式表名 | `app/common/Common/function.php` 7 处 + 动态形若干 | kind=`table`，新增 |
| (d) 原生 SQL 字符串的表位 | ReportController 等；`order` 金标 6 处 | kind=`sql`，新增 |

红线（沿袭切片 8 §2/§5 的教训）：
1. **索引存事实，查询算闭包**——索引期只存"字面量 + 位置 + 语法通道"，前缀/驼峰还原、
   `D()` 的宿主类回溯、继承展开全在查询期做。
2. **扫描必须走状态机**，不许再用"源码正则一把梭"（切片 8 §5.2 的 naiveTableScan 教训）：
   注释行、`?>` 后的内联 HTML、docblock 里的英文散文都不是落表位点。
3. **句柄类名 ≠ 落表**必须显式落到 `basis` 标签上（§4），宁标 `fail-open` 也不静默混入闭合集。

## 1. 索引期文法边界（逐条写死）

扫描器 `index/table_sites.go`：对 `parser.File.Src()` 做一次 O(len) 单遍状态机扫描，
输入是**原始字节**（不经 parser AST——AST 里没有字符串字面量节点，见切片 8 §1.1 同类取证）。

### 1.1 词法状态（先于任何匹配）

- **行注释** `//` 与 `#`：到行尾，内容不参与任何 kind。`?>` 结束 PHP 模式后整段视为
  raw text（不匹配，也不让 HTML 里的裸引号污染字符串状态），直到 `<?php` / `<?=` 重新进入。
- **块注释** `/* … */`（含 docblock）：同上，不参与。
- **单引号串 `'…'`**：`\` 与 `''` 都不换行（PHP 仅 `\\` 与 `\'` 转义）；遇到未闭合引号且跨行 ⇒ 按 PHP 语义
  字符串本身可跨行，继续；EOF 未闭合 ⇒ 放弃该串（不产生位点）。
- **双引号串 `"…"`**：内容当 SQL 文本参与 kind=sql 匹配；插值 `$var`/`{$a['b']}` 不解析——
  表名匹配只认**反引号包裹或紧跟关键字的裸 `[A-Za-z_][A-Za-z0-9_]*` 段**，插值段不可能被当表名
  （`"$tbl"` 里没有字面量标识符）。kind=factory/table 的参数**只认单引号串**：
  双引号串可能有插值，静态不等于表名 ⇒ 不产位点（宁缺不假）。
- **heredoc `<<<ID` / `<<<"ID"`、nowdoc `<<<'ID'`**：进入后按行吞到**结束标识行**
  （trim 后等于 ID，允许 PHP 7.3 缩进标签；结束符后可跟 `;`/`)`/`,`）。内容参与 kind=sql 匹配
  （T6 金标第 13 位点就是迁移脚本 heredoc 里的 `alter table \`order\``）。
  nowdoc 同样参与（无反斜号歧义）。
- **反引号不是 PHP 定界符**：`` ` `` 在字符串内只是 SQL 引号，状态机不为其换态。

### 1.2 kind=factory（`M('x')` / `D('x')`）

- 触发文法：code 态中，`M` 或 `D` 作为**裸全局函数名**出现：前一字符不是 `\w$\`（即不在
  `->M(`、`::M(`、`\foo\M(`、`$M(` 里；`\M(` 允许——全限定调用语义相同），
  匹配 `\b(M|D)\s*\(\s*'([^']*)'`，**只取第一参数**且其后紧跟 `'` + `,`/`)`（单参数形）。
  legacy-cms 实测无 `M('x','pfx')` 二参前缀形（0/309）；出现即**不产位点**并登记为漏（§7）。
- 存储：`Name` = 括号内**原样字面量**（含大小写、含 `Insurance/Order` 的斜杠形、
  含 `Addons://Attachment/Attachment` 的前缀协议形）；`Func` 字段记 `M`/`D`。
  驼峰还原、`/`、`.`、`Addons://` 截取都归查询期（§3.3）。
- `M('')`、`M()`：不产位点（空名无落表语义）。

### 1.3 kind=table（`->table('x')`）

- 触发文法：code 态 `->\s*table\s*\(\s*'([^']*)'` 且闭引号后只允许空白再接 `,`/`)`（单参数字面量形）。
  `->table($prefix . ' a')`（AuthGroup.php:565 形）与 `->table([$a,$b])` 不产位点。
- `Name` 原样存，含 legacy-cms 实测的**空格别名形** `->table('r_product_pcategory r')`（ProductLogic.php:137）
  与 `` ->table('`x` m') ``：查询期取**第一个空白/反引号前的段**作为表名，别名丢弃。

### 1.4 kind=sql（原生 SQL 字面量表位）

对 §1.1 里**任何字符串字面量内容**（sstring/dstring/heredoc/nowdoc）做表位匹配：

- 关键字集（大小写不敏感，前后必须是非 `\w` 边界）：
  `from` / `join`（含 `left|right|inner|outer|cross` 前缀形，按 `join` 词命中即可）/ `into` /
  `update` / `alter table` / `delete from`（`from` 一条已覆盖）。
- 表名 token：关键字后跳空白接
  (i) 反引号段 `` `([^`]+)` ``，或 (ii) 裸 `[A-Za-z_][A-Za-z0-9_]*`。
- **裸形的附加闸门**（防英文散文误收，如 `@method … derived from Base`）：(ii) 只有当**同串内**
  另有 SQL 语句关键字 `\b(select|insert|update|delete|replace)\b`（大小写不敏感）时才收；
  反引号形 (i) 无此要求（反引号是 MySQL 标识符引号，散文里不出现）。
- `AS` 别名 / 别名裸词不重复捕获：一次关键字只吃紧随其后的**一个** token；
  `from \`order\` o ON …`、`join \`x\` as \`y\`` 都只产 `order`/`x` 一个位点。
- **同串同表去重**：一个字符串字面量内同一表名（小写归一后）被多个关键字命中（
  `delete from \`order\` … from \`order\``）⇒ 每 (行, 表名) 只留第一条。跨字面量不去重
  （两个串是两个事实）。
- SQL 内部注释：串内按行截断 `--`（后随空白或行尾）与 `#` 之后的内容再匹配（MySQL 语义）；
  `//` **不**是 MySQL 注释，不截断（T6 金标把 heredoc 里的 `// alter table` 行按注释排除，
  桥与之存在**口径差**，登记在 §7，不改桥的语义去追金标）。
- 变量/拼接来源的表名（`' from `' . $tbl . ' where'`）：**关键字与表名必须落在同一字面量内**，
  跨拼接片段不缝合 ⇒ 该类位点不入库（分级见 §3.4"运行期"）。legacy-cms 3 处 `->table($prefix.self::X)`
  与全部 `M($var)` 属此类，**预期就是漏**，登记（§7）。

### 1.5 每个位点存什么

`FileIndex.TableSites []TableSite`（随 `FileIndex` 进 snapshot，无新常驻 map——沿袭切片 8 §2.1 方案 A 精神）：

```go
type TableSite struct {
    Line int    // **1 基**，索引期由扫描器随行计数直接落定
    Kind string // "factory" | "table" | "sql"
    Func string // factory 时 "M"/"D"；其余 ""
    Name string // 字面量原文（未归一，见 §1.2–§1.4）
    Host string // 所在类的限定名；顶层代码（函数/类外）为 ""
}
```

- **行号口径写死**：对外出口 `$/phpls/*` 一贯 **1 基**（`members.go`/`table.go` 的 `lineBase:1`，
  `textDocument/*` 入参 0 基是另一套）。存储面直接存 1 基行号而非字节偏移：
  位点不需要 column 精度，存行号可让 warm 载入后**不重开源码文件**也能出全量 `sites`
  （字节偏移要 `bytePos→docBytes` 回读）。
- `Host` 用 `parser.Decls` 的类体字节区间做包含判定（一次线性扫，同遍完成）。
- **`IDXVersion` 5 → 6**：旧快照没有 `TableSites`，反序列化得 nil ⇒ `sites` 静默为空，
  正是切片 8 §5.1 记过的"看起来建好了但全空"错答形状。unit 面把"伪造 v5 快照被 `Load` 拒"钉住
  （`internal/index/table_test.go` 同法扩展），cases.json 面照旧**测不到**（每次现扫），如实登记。

## 2. 出口契约（`$/phpls/table` 响应扩展）

**形状选定：新增平级 `sites` 段，不给 `classes[]` 加位点数组。** 理由：位点宿主类（控制器/Logic）
与表归属宿主类（模型）通常是**两个类**，塞进 `classes[]` 会破坏"classes=归属宿主"的既有语义，
且金标 14 位点里 9 个不属于任何 classes 条目。`classes`/`total`/`truncated`/`query`/`lineBase`
的既有含义与序列化**一字不动**（旧调用方零感知）。

```json
{ "query":"order", "lineBase":1, "total":1, "truncated":false, "classes":[…原样…],
  "sitesTotal":8, "sitesTruncated":false,
  "sites":[{ "file":"shop/Controller/WorkOrderController.php", "line":397,
             "kind":"factory", "func":"M", "name":"order", "host":"Home\\Controller\\WorkOrderController",
             "basis":"fail-open", "firstParty":true, "via":"normalize" }]}
```

- 空集口径沿 §3.1：**`sites: []` 而非 null**；`table:""` 短路连 sites 一起回空（既有短路顺位覆盖）。
- `via`（omitempty）说明 resolved 的来路：`literal`（sql：字面量即表名）、
  `normalize`（factory M / 无宿主类的 D：parse_name+strtolower+空前缀）、
  `model`（factory D：命中宿主模型类的 `$tableName` 链，`family`）、`explicit`（kind=table）。
- declaration 合成位点**也进 `sites`**（kind=`declaration`，file/line=声明行，basis=`anchor`，
  via=`literal`），`withFamily:true` 时追加继承后代位点（kind=`declaration`、line=后代**class 声明行**、
  basis=`family`）——否则金标 14 里那 2 个继承位点在位点面仍不可见。classes[] 仍是归属主答，
  sites 是位点面，二者允许重叠。
- 排序确定性（§3.5 同法）：`file` 升序 → `line` 升序 → `kind` 字典序 → `name`（小写）字典序。
- **limit 两阶段（沿用 §3.1 第 3 条"计算上限不只输出上限"）**：
  阶段一只对候选做 O(1) 级判定（字面量比较/归一/`D` 的短名查表），凑齐过滤后全集并计 `sitesTotal`；
  排序截断到 `limit`（与 classes 共用 `symbolResultCap=200` 默认）；
  阶段二只对**留下的**条目做昂贵动作——继承后代位点的 class 行号定位、`relPath`/host 反查。
  被截掉的条目不为任何后续计算付费。

## 3. 落表名还原规则（查询期）

### 3.1 前缀取值域

TP3.2 语义：落表 = `strtolower(tablePrefix + (tableName ?: parse_name(name)))`
（`vendor/ThinkPHP/Library/Think/Model.php:1843-1855`）。本项目实测 **tablePrefix=""**：
`DB_PREFIX` 全仓唯一赋值在 `vendor/ThinkPHP/Conf/convention.php:63` 空串默认，
`app/Common/Conf/{dev,prod,test}.php` 未覆盖（`Conf/dev.php:48` 的 `prefix=>'queue'`
是 RESQUE 队列键，无关）。⇒ 桥**不读配置、不做前缀推导**（切片 8 §4.2 同口径），
还原规则退化为 `strtolower(parse_name(basename))`；配置点在 spec 里写死是为了：
将来若有仓库覆盖 DB_PREFIX，本片行为是"按空前缀算，结果**可能偏掉**"，agent 需知道这条。

### 3.2 parse_name（对齐 functions.php:468-477 的驼峰→下划线）

`parse_name(s)`：在每个"前一个字符是字母/数字"的大写字母前插 `_`，整体 strtolower。
⇒ `M('Order')→order`、`M('ZtSiteEpsilon')→zt_site_epsilon`、`M('order')→order`。
比较一律大小写不敏感的等值（表位在 SQL 里可写 `` `Order` ``，入库原文，等值时 ToLower）。

### 3.3 `D('X/Y')` 名字还原

- 名段取法：剥 `Addons://<Addon>/` 协议形（正则前缀 `^Addons://[^/]+/`）、
  再以最后一段 `/` 或 `.` 为模型名（`D('Common/Tree')→Tree`，`D('Blog.User')→User`）。
- 查询期候选类：工作区内 ShortName 大小写不敏感等于 `名段` 或 `名段+"Model"` 的类。
  **恰好 1 个**且沿祖先链（`walkAncestors` 既有闭包）有人声明 `Table/TrueTable==q`
  ⇒ 该位点 resolved=`family`/via=`model`；否则回退 §3.1 归一形 ⇒ basis=`fail-open`、via=`normalize`。
  0 个或多个候选**不猜**（多候选 + 归一相等时仍给 normalize 位点，但不给 model 标签）。

### 3.4 静态可判定分级（响应面上唯一可见的是 basis）

| 级别 | 判据 | basis | 可否当闭合集 |
|---|---|---|---|
| 字面闭合 | declaration 直接声明、sql 表位 | `anchor` | 可 |
| 跨类闭合 | declaration 继承后代、D 命中唯一模型类声明链 | `family` | 可（族内） |
| 约定推定 | M 归一、D 无类背书、`->table()`（句柄绑定≠操作落表，`->query($sql)` 可整句绕过表位） | `fail-open` | **不可**，读法同 references 的 fail-open |
| 运行期 | 变量/拼接/常量右值（`M($t)`、`self::TBL`、`$pre.'order'`） | 不入库 | — |

`typed` / `whole-word` **不引入**：那两值语义是"接收者判型"，位点没有接收者，硬套会污染
读端已有的 basis 契约（`spec-request-side-filters.md` §1）。新 kind 名 `table` 而非任务书草稿里的
`alias`（`->table()` 设置的是表名不是别名，`alias` 留给真正的 `->alias()`，本片不做）。

## 4. 句柄类名 ≠ 落表（显式表达，不许静默）

`M('Order')->query($sqlStr)`（AgencyBillLogic.php:658/678）句柄绑 `order`，实际语句落 `` `policy` ``。
本片处理：该位点**进 sites**，kind=factory、basis=fail-open——`via=normalize` 只声称
"这行把一个句柄绑到了 order"，不声称"该行的读写落在 order"。响应的 `sites` 段文档写明：
**聚合闭合集只许取 basis∈{anchor,family} 的位点；fail-open 是线索面**。
不做同函数 `$sqlStr` 末次赋值的数据流追踪（金标用到了它，那是判卷侧的 30 行人工逻辑，
索引面跟做就是第二套 hover 判型，越界且测不净）。`$/phpls/stats` 不新增计数（sites 是查询期拼的，无常驻结构可数）。

## 5. 测试契约

### 5.1 fixture

新 fixture `testdata/fixtures/tabsites.php`，命名纪律：类 `ZtSite*`、方法 `ztSite*`、
表串 `zt_site_*`、命名空间 `Acme\TabSites`——与 37 个既有 fixture 零碰撞（自动全量载入，重名即变色）。
靶块与用例一一对应（每删一块必有用例翻红）：

- `ZtSiteSql`：`'select id from `zt_site_alpha` where status=1 order by id desc'`（同行 ORDER BY 陷阱 + 反引号形）；
  `"select name from zt_site_beta b where b.id>0"`（裸形 + 别名 b + 双引号）；
  `"delete from `zt_site_beta` where id=1"`（delete from 双关键字去重）。
- `ZtSiteFactory`：`M('zt_site_gamma')`；`M('ZtSiteEpsilon')`（驼峰还原靶）。
- `ZtSiteDyn`（顶层函数）：`->table('zt_site_zeta')`；`->table($prefix . ' w')`（运行期靶）；
  `'select * from `' . $w . ' where'`（跨拼接不缝合靶）。
- `ZtSiteHeredoc`：heredoc 里 `alter table  `zt_site_eta` add …`，同 heredoc 两行 `-- … from `zt_site_dropped``
  与 `# … from `zt_site_hash``（SQL 行注释截断靶）。
- `ZtSiteConstTrap`：`const SITE='zt_site_const'` + `M(self::SITE)`（常量不追靶）。
- `ZtSiteComment`：`// $x = M('zt_site_commented');` 与 `/* … from `zt_site_blocked` … */`（PHP 注释排除靶）。
- `ZtSiteDModel`：`D('ZtSiteOrder')` + 存在 `class ZtSiteOrderModel { protected $tableName='zt_site_delta'; }`
  （D→模型类声明链靶）；`D('Nope/Missing')` → 归一 `missing` 太泛，用 `D('Nope/ZtSiteGhost')`（无类背书 fail-open 靶）。
- `ZtSiteInheritA/B`：同表 `zt_site_dup` 两个声明类 + 一个后代（sites 合成 1:N 与继承面靶）。
- 注释行陷阱声明 `// $q = 'select x from `zt_site_jsstr`'`（HTML/注释区靶，写在 `?>` 后内联 HTML 一段里）。

### 5.2 cases.json（10 条，RED 先红；两套 harness 同进）

| id | 查询 | 断言 | 鉴别力来源 |
|---|---|---|---|
| `table-sites-sql-backtick` | zt_site_alpha | contains `sitesTotal=1`、`site sql`、`basis=anchor`、`host=…ZtSiteSql`；line 钉死 1 基具体值 | 扫描器没跑/行基错/别名误收（`sitesTotal`）即红 |
| `table-sites-sql-plain-and-dedup` | zt_site_beta | contains `sitesTotal=2`（beta 的裸 from + delete from 各一行） | delete-from/from 不去重 ⇒ 3 ⇒ 红 |
| `table-sites-factory-normalize` | zt_site_epsilon | contains `site factory func=M`、`name=ZtSiteEpsilon`、`resolved=zt_site_epsilon`、`basis=fail-open`、`via=normalize` | 不做 parse_name ⇒ absent ⇒ 红 |
| `table-sites-explicit-table` | zt_site_zeta | contains `site table`、`basis=fail-open`、`via=explicit` | ->table 未建模 ⇒ 红 |
| `table-sites-heredoc-sql` | zt_site_eta | contains `site sql`，且 `notContains zt_site_dropped/zt_site_hash`（非空前提同条自带） | heredoc 未进字符串态 ⇒ absent ⇒ 红；SQL 注释未截断 ⇒ notContains 红 |
| `table-sites-d-model-backing` | zt_site_delta | contains `site factory func=D`、`basis=family`、`via=model` | D 还原链没接 ⇒ 红 |
| `table-sites-runtime-absent` | zt_site_split（fixture 里只存在于跨拼接片段） | absent | 缝合拼接变体（M-join）⇒ 非空 ⇒ 红 |
| `table-sites-comment-absent` | zt_site_commented | absent | 注释参与扫描 ⇒ 非空 ⇒ 红；`table-name-prop-not-indexed` 同款形状 |
| `table-sites-join-first-seg` | zt_site_join | contains `sitesTotal=1`、`site table`、`tabsites.php:124`、`resolved=zt_site_join`、`basis=fail-open`、`via=explicit` | `->join()` 首参表位未建模 / 首段未剥离（别名·条件段留在 name 里）⇒ 红 |
| `table-sites-quoted-reserved` | group | contains `sitesTotal=1`、`site sql`、`tabsites.php:133`、`name=group resolved=group`、`basis=anchor`、`via=literal` | 反引号形被保留字闸误挡 ⇒ absent ⇒ 红（legacy-cms `from \`order\`` 6 位点同规则） |

（`zt_site_const`/`zt_site_blocked`/`zt_site_jsstr` 三个 absent 面并入 unit 断言，cases 守 10 条预算。
落地比原计划的 8 条多两条：§1.3 的 `->join()` 首参表位与 §1.4 的反引号保留字豁免在真实仓
（legacy-cms `order` 的 6 个 SQL 金标位点全是 `` from `order` `` 形）里是承重形状，值得各占一条例。）
`tableSummary` 必须先扩 sites 行渲染（两套 harness 共用），格式写死：
`site <kind> <file>:<line> name=<name> resolved=<table> basis=<b> via=<via> host=<h> first=<bool> func=<f?>`，
`declaredBy` 行下仍缩进；空 classes 但有 sites 时 text 不得为空（否则 absent 假绿）。

### 5.3 unit（不进 cases.json）

- `TestTableSiteScanShapes`（internal/index）：对上述 fixture + 3 段内联 snippet（未闭合引号、
  `?>` HTML、nowdoc）断**全量位点列表**（数量+逐条 kind/name/line/host）——这是文法边界的主防线。
- `TestTableSitesEmptyIsSlice`：无位点结果 `sites` 序列化为 `[]` 不是 `null`。
- `TestTableSitesLimitTwoPhase`：limit=1 时 `sitesTotal>1`、`sitesTruncated`、只回 1 条。
- `TestTableSitesWithFamilyDeclSites`：withFamily=false 时 sites 无 `inherited` 声明位点、true 时有
  且 line=后代 class 声明行（钉继承不物化 + 位点面合成方向）。
- `TestTableSitesSnapshotVersionGate`：伪造 v5 快照被 Load 拒 + round-trip 后 TableSites 仍在（IDXVersion≥6）。

## 6. 负控计划（每轮 mutate→run→还原→`md5sum -c`）

| # | 变异 | 预期翻红 |
|---|---|---|
| M1 | 状态机整体旁路（`naiveSitesOff=true`） | 10 条新例里 8 条 contains 例全红（两条 absent 例对欠收天然免疫）+ unit |
| M2 | 注释行参与扫描（跳过 `//`/`#`/块注释处理） | `table-sites-comment-absent` 红 |
| M3 | 缝合跨拼接表位（关键字在串尾+` . `+裸词开头也收） | `table-sites-runtime-absent` 红 |
| M4 | `ORDER BY`/`order` 当表位关键字 | `table-sites-sql-backtick` 的 `sitesTotal=1` 红 |
| M5 | 别名裸词二次捕获（`from x b` 把 b 也收） | sql-backtick 与 d-model 的 `sitesTotal` 红 |
| M6 | factory 也标 `basis=anchor`（抹掉句柄警告） | factory-normalize / explicit-table 两条 `basis=fail-open` needle 红 |
| M7 | delete-from 与 from 不去重 | `sql-plain-and-dedup` 红 |
| M8 | parse_name 不接（M 只认原文相等） | factory-normalize 红 |
| M9 | `->table(` 未建模分支回退（kind 丢） | explicit-table 红 |
| M10 | heredoc 不进字符串态 | heredoc-sql 红 |
| M11 | sites 截断在计数前（total=截断后数） | limit unit 红；**cases 面登记测不到**（fixture 到不了 200 条） |
| M12 | `IDXVersion` 不 bump | 两套 harness 全绿（每次现扫）；unit v5 拒绝红 ⇒ cases 面如实登记测不到 |

预判"测不到"的登记项（不强行造恒绿断言）：M11 的 cases 面、M12、以及
"firstParty 对 `vendor2nd/` 生效"（fixture 无 vendor2nd 目录形状，unit 也造不出真实路径依赖）。

## 7. 明确不做 / 已知漏（登记）

1. `M('t','pfx')` 二参前缀形、`->alias()`、`join(...)` 数组形、`tablePrefix` 属性赋值链：不建模。
2. 常量/变量数据流（`M(self::TBL)`、`I('post.x')` 输入键、`->order('id')` 排序、`$order` 变量、
   `order_id` 列名）：不产位点；SQL 串里的列名同名不误收（只在关键字后取 token）。
3. 跨字面量拼接缝合（§1.4）；同函数 `$sqlStr` 追踪（§4）；方法粒度（site 只有 host 类没有方法名）。
4. `//` 在 SQL 串/ heredoc 内不是 MySQL 注释 ⇒ 不截断，与 T6 金标的排除口径存在**已知口径差**
   （金标把它当注释行排除；legacy-cms order 查询不受影响，policy 类查询会多报）。
5. HTML/JS 串里的 `from x`：反引号形天然免疫；裸形受"同串含 select/insert/…"闸门约束，
   残余误收面登记为已知风险（禅道 JS 混排文件若复现再收紧）。
6. `testdata/agent/golden/*` 冻结不动；T6 只作事后对照。

## 8. 基线预测与落地顺序

对当前树快照 `206 例 / REGRESSION pass=205 fail=0 xfail=1 total=206 / WIRE pass=202 fail=0 xfail=1 asserted=203 totalCases=206`（2026-12-18 实测）：

- 新增用例 **8** 条 ⇒ `total=214`；`REGRESSION: pass=213 fail=0 xfail=1 xpass=0 total=214`；
  `WIRE: pass=210 fail=0 xfail=1 xpass=0 asserted=211 totalCases=214`（asserted 缺口仍为 semanticTokens×2 + documentHighlight×1）。
- 既有 206 条**零变色**是硬验收（xfail 的 unclosed `#[` 不许顺手修）。
- **落地实测（2026-12-18，与 §5.2 的 10 条一致；上面 8 条/214 是计划值，保留作预测轨迹）**：
  新增 **10** 条 ⇒ `total=216`；`REGRESSION: pass=215 fail=0 xfail=1 xpass=0 total=216`；
  `WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216`（asserted 缺口仍是 semanticTokens×2 + documentHighlight×1）；
  `go test -v ./internal/lsp` 另有 53 条 unit PASS、0 FAIL。逐条数字与负控见
  `testdata/agent/results/2026-12-18-table-sites/{main-verification,slice-report}.md`。

落地顺序：① spec（本文件）→ ② fixture + cases + tableSummary 扩渲染 ⇒ **RED 存档** →
③ `index/table_sites.go` 扫描器 + `FileIndex.TableSites` + IDXVersion 6 ⇒ unit 绿 →
④ `lsp/table.go` sites 段 + 还原规则 → ⑤ 双 harness GREEN 存档 → ⑥ 负控矩阵 →
⑦ legacy-cms 真实仓只读验证（probe `$/phpls/table{"table":"order","withFamily":true}` vs 金标 14 位点）→
⑧ `testdata/agent/results/2026-12-18-table-sites/slice-report.md`。
