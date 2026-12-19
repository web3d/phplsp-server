# spec：hover 措辞对齐 NetBeans（```php 围栏与 `, declared in <file>`）

状态：待批准。范围：`internal/lsp/server.go` 的 `format()` + `testdata/cases.json` 新例。**不改任何判定、不改索引、不改协议字段。**
上游：`docs/spec-chain-return-this-hover.md:112-114` 把这两项记为"既有的 P3 措辞加宽项，不在本次修复范围"；
派工表第 **9** 条 [spec-agent-protocol-extensions.md:899](file://~/Go/phpls-go/docs/spec-agent-protocol-extensions.md#L899)。
基线：`~/Java/phpls-netbeans/server/src/{PhpLspServer,PhpWorkspace}.java`（本文每条 NB 断言都就地开文件核过）。

## 0. 一句话结论

基线在**每一条** hover 路径上输出 ```` ```php ```` 围栏（`PhpLspServer.java` 里 `"```php\n"` 起手共 **26 处**），
Go 侧一条都没有（`grep -c '```' internal/lsp/server.go` = **0**）；基线另有 5 处成员 hover 带 `, declared in <file>` 尾串，
Go 侧只有 KindLocal 一个位置带文件名（`，类型定义于 <basename>`，[server.go:461](file://~/Go/phpls-go/internal/lsp/server.go#L461)）。
但**"两处加宽"这个说法低估了改动**：基线的围栏里装的是 `getField() : T` 这类**签名原文**，
Go 现在装的是 `method getField — method of \`X\`: T` 这类**中文陈述句**，
套围栏不是加前缀、是**换内容**；且基线自己有 ≥3 条成员 hover 路径、3 种文件来源、2 个介词，
Go 只有 1 个 `KindMethod`（声明位点与调用位点共用）。所以本片按"可加不可换"切开：
**第 1 片只做纯增量（尾串），第 2 片才动围栏内容**，并给出各自能翻红的靶。

## 1. 取证

### 1.1 基线到底输出什么（逐字节，从代码里抄）

链式成员 hover（`hoverChainMethod`）：

```java
// PhpLspServer.java:999-1012（就地开文件核对）
StringBuilder md = new StringBuilder("```php\n");
md.append(rm.method.getName()).append("()");
if (!rets.isEmpty()) md.append(" : ").append(String.join("|", rets));
md.append("\n```\n");
md.append("method of `").append(rm.owner.getFullyQualifiedName()).append("`");
if (rm.method.isMagic()) md.append(" (@method annotation)");
if (rm.owner.getFileObject() != null)
    md.append(", declared in ").append(displayNameOf(rm.owner.getFileObject()));
```

拼出来的形状（`rm.owner` 见下）：

```
```php
makeSn($uid) : string
```
method of `Acme\Insurance\Model\Order` (@method annotation), declared in legacy-cms/app/insurance/Model/Order.php
```

⇒ 三个此前文档里没写清的事实，直接决定本片怎么切：

1. **围栏里只有 `name() : ret`，`method of` 那句在围栏外**（:1003 `md.append("\n```\n")` 之后才接 :1004）。
   所以"给现有 Go 输出加个围栏"**得不到**基线的形状——Go 的 `method %s` 前缀（[server.go:409](file://~/Go/phpls-go/internal/lsp/server.go#L409)）
   在基线里根本不存在。
2. **`rm.owner = receiver`**（[PhpLspServer.java:1104](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L1104)，
   函数 `resolveChainMethod` 起 :1092；即 `spec-chain-return-this-hover.md:112` 引的 1097-1104 同一段）。
   ⇒ 基线那句 `method of` 用的是**接收者**限定名。
3. **但同一个文件里另一条成员路径用的是声明方**：`methodMarkdown`（:574-576）
   `TypeScope owner = m.getTypeScope() instanceof TypeScope o ? o : fallbackOwner`，
   尾串取 `m.getFileObject()`（:588-590）＝**方法自己的文件**。
   ⇒ 基线内部**不自洽**：链式路径回指接收者（类与文件都是接收者的），
   `$this->` / 静态 / 局部变量路径回指声明方（owner 是声明该成员的 TypeScope，调用方传进来的接收者只是 fallback）。

### 1.2 尾串的 5 个挂载位与三种文件来源

| 位置 | 挂载点 | 文件来源 | 介词 |
|---|---|---|---|
| [PhpLspServer.java:390](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L390) | `class property of` | `f.getFileObject()`（**字段**声明文件） | `, declared in ` |
| [:449](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L449) | `@property of`（docblock 合成） | 同上 | `, declared in ` |
| [:589](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L589) | `method of`（`$this->`/静态路径） | `m.getFileObject()`（**方法**声明文件） | `, declared in ` |
| [:1011](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L1011) | `method of`（链式路径） | `rm.owner.getFileObject()`＝**接收者类**的文件 | `, declared in ` |
| [:1301](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L1301) | `property of`（局部变量链尾） | `f.getFileObject()` | `, declared in ` |
| [:858](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L858) | `class FQN extends …` | `cs.getFileObject()` | **`defined in`**（另一个介词） |
| [:743](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L743) | `全局函数` | `fo` | **`定义于`**（中文，第三种写法） |

⇒ **"declared in 尾串"不是一条规则，是 5 个挂载位 + 3 种文件语义 + 3 种措辞**。
写一片"对齐 declared in"的 spec 而不点名这三件事，落地时必然挑一处随手实现。

**基线不带的地方也要记下来**（它们是"绝不加"的靶）：
:412 类常量声明 hover（`class constant of`，无尾串）、:1376 内置类 stub 方法（`method of`（PHP 内置类，phpsigfiles stub），无尾串）。

### 1.3 `displayNameOf` 防的是什么（决定 Go 侧该印什么）

[PhpLspServer.java:2357-2381](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L2357)：
方法级 javadoc 原文是 *"Display name that never leaks the internal memory-filesystem name
(`buffer7.php in MemoryFileSystem`): an unsaved-buffer mirror is reported as the document it mirrors."*，
返回值是 `FileUtil.getFileDisplayName(fo)`（NetBeans 的**工程限定**显示名，不是 basename、不是绝对路径），
buffer mirror 时改回真实文档的 `getName()`。

Go 侧的对应物有两个，且已经有一个在用：

| 函数 | 形状 | 现在谁在用 |
|---|---|---|
| `baseName(uri)` [server.go:17-24](file://~/Go/phpls-go/internal/lsp/server.go#L17) | 末段（`Order.php`） | KindLocal 的 `，类型定义于 %s`（[:461](file://~/Go/phpls-go/internal/lsp/server.go#L461)） |
| `relPath(uri)` [members.go:285-296](file://~/Go/phpls-go/internal/lsp/members.go#L285) | 相对 `s.root`，回退 basename | 只在 `$/phpls/members` 出口（agent 口径，1 基） |

⇒ 本片选 **`baseName`**。先把 `relPath` 的实际行为核清楚（写 spec 时容易想当然）：

| 输入 | `relPath` 返回 | 位置 |
|---|---|---|
| `file://` 且路径在 `s.root` 下 | 仓库相对路径（带目录段，如 `fixtures/vendor/memberdep.php`） | [members.go:291-293](file://~/Go/phpls-go/internal/lsp/members.go#L291) |
| `file://` 但不在 root 下 / `s.root==""` | **`filepath.Base(p)`＝basename**（不是绝对路径） | [:295](file://~/Go/phpls-go/internal/lsp/members.go#L295) |
| 非 `file://` 方案（`uriToAbsPath` 返回 ""） | **原样回显整个 URI** | [:287-289](file://~/Go/phpls-go/internal/lsp/members.go#L287)、[scan.go:169-171](file://~/Go/phpls-go/internal/lsp/scan.go#L169) |

（我初稿在这里写的是"Rel 失败会回退到绝对路径"，**读码后撤回**：那条分支回退的是 basename。
真正的泄漏分支只有非 `file://` 那一行。）

选 `baseName` 的两条真理由：

1. **非 `file://` URI 原样回显**（:288）——hover 的 URI 来自客户端 `textDocument/didOpen`，
   协议不保证一定是 `file://`（`untitled:`、`vscode-vfs://` 都是合法输入），
   这正是基线 `displayNameOf` 那段 javadoc 要防的同一类事：**把内部/传输层的标识写进给人看的文本**。
2. **相对路径会把目录段带进 prose**，其中 `vendor/` 是 `isDependencyURI`（[members.go:298-312](file://~/Go/phpls-go/internal/lsp/members.go#L298)）
   用来判"依赖域"的**语义标记**；把它印进 hover 措辞，等于让一句人话承载一个本该由字段表达的判定，
   且给未来的 `notContains:["vendor"]` 类断言埋雷（今天没有这种 needle，所以这只能算**前瞻理由**，不能算取证——如实标注）。

与基线的 `getFileDisplayName` 不一致（基线带工程名）**登记为偏差**，见 §2.4-a。

**这条不是纸面担忧**：Go 已经有一条用例锁着同一个坑——
`hover-local-type-owner-display` 的 origin 原文是
*"2026-09-02 hover leaked 'bufferN.php in MemoryFileSystem' as the type owner"*，
其断言是 `contains:["hovervars.php"]` + `notContains:["MemoryFileSystem","buffer"]`。
⇒ **文件名已经在一个 hover 分支上进了 markdown 与断言面**，本片不是"第一次让 markdown 出现文件名"。

### 1.4 Go 侧现状与 `Hover._phpls` 的关系

| 事实 | 位置 |
|---|---|
| `format()` 按 `r.Kind` 分 9 个 case，全是"中文陈述句 + 可选 `— … of \`X\``"，**无围栏** | [server.go:396-510](file://~/Go/phpls-go/internal/lsp/server.go#L396) |
| docblock 摘要一律**追加在最后** | [server.go:505-508](file://~/Go/phpls-go/internal/lsp/server.go#L505) |
| `Hover._phpls{declClass,receiverClass}` 已落地，单点挂载 | [server.go:376](file://~/Go/phpls-go/internal/lsp/server.go#L376)、`hoverTraceOf` [:379-393](file://~/Go/phpls-go/internal/lsp/server.go#L379) |
| **`Result` 里已经躺着声明文件**：`Decl *index.Entry`，而 `Entry.URI` 是声明所在 URI | [hover.go:38](file://~/Go/phpls-go/internal/semantic/hover.go#L38)、[index/file.go:20](file://~/Go/phpls-go/internal/index/file.go#L20) |
| 链式结果的 `Class` 是**接收者短名**、`Decl` 是**声明条目**（两者可以分属不同类/不同文件） | [receiver.go:508-521](file://~/Go/phpls-go/internal/semantic/receiver.go#L508)（`Class: cur.Name, Decl: &view.Methods[i]`） |
| 方法声明位点与方法调用位点**共用同一个 `KindMethod`** | 声明侧 [var.go:187-195](file://~/Go/phpls-go/internal/semantic/var.go#L187)、调用侧 [receiver.go:519-521](file://~/Go/phpls-go/internal/semantic/receiver.go#L519) |

最后一行是**结构约束**：基线有 ≥3 条成员 hover 路径（各挑一种文件来源），Go 只有 1 个 `KindMethod`，
`Result` 里没有"这是声明位点还是引用位点"的判别位（`StartByte/EndByte` 是标识符区间，不区分）。
⇒ **逐字节对齐基线在今天的类型上做不到**，要先给 `Result` 加 `Site` 判别。这是本片必须登记的第一条落差，
也决定了 §2 的切片顺序。

### 1.5 `$this`/`self`/`static` 回指接收者（措辞不得与之矛盾）

基线：

- [PhpWorkspace.java:1880-1882](file://~/Java/phpls-netbeans/server/src/PhpWorkspace.java#L1880)
  `resolveCallReturn`：`tn.equals("$this") || "self" || "static" || "this" || "$self"` ⇒ `return receiver;`
- [PhpWorkspace.java:2387-2393](file://~/Java/phpls-netbeans/server/src/PhpWorkspace.java#L2387)
  `magicReturnType`：`$this` / `self` / `static` / **`parent`** ⇒ `return receiver;`

Go 侧：[receiver.go:458-465](file://~/Go/phpls-go/internal/semantic/receiver.go#L458)
`$this`/`this` → `cur`、`self`/`static` → `cur`、**`parent` → `cur.Extends[0]` 解出的父类**。
（另一处同规则 [receiver.go:357-360](file://~/Go/phpls-go/internal/semantic/receiver.go#L357)。）

⇒ 三条结论：

1. "回指接收者"这条不变量**说的是返回类型解析**，不是措辞；措辞必须**跟随**它，不能在 `method of \`X\`` 里偷偷换成声明宿主。
   Go 的 `types.go:30` 注释已经写死了这一点（"`method of \`X\`` 的 X 是接收者**短名**，声明宿主可能是祖先"）。
2. 基线**自己两条路径不一致**（`parent` 在魔术返回类型里回指接收者、在普通解析里应指向父类）。
   Go 的 `parent → 父类`（receiver.go:463）与基线 :2393 相左。这条差异**今天就在**，与措辞无关，
   本片不处理、不掩盖，登记在此。
3. 一旦措辞里加了 `, declared in <file>`，`parent` 这条分歧会被**放大成可见**：
   `Parent::m()` 的 hover 里"接收者类文件"和"方法声明文件"必然不同。
   ⇒ §2.3 规定尾串**只跟 `r.Decl.URI`**，并给一条能翻红的靶（`hover-decl-vs-receiver-file`）。

## 2. 设计

### 2.1 切成两片，理由是可断言性而不是工作量

```mermaid
graph LR
  S1["第 1 片：纯增量<br/>尾串 `, declared in <basename>`<br/>取 r.Decl.URI"] -->|"旧例 0 变色（已验）"| S2["第 2 片：换内容<br/>KindMethod 签名进围栏<br/>需 Result.Site"]
  S2 -->|"预期翻红 1 条已知 needle"| DONE["parity 加宽完成"]
  style S1 fill:#d5f5e3
  style S2 fill:#fef9e7
```

**第 1 片只做尾串**：它往 markdown **尾部追加**，删不掉任何既有子串，
所以旧例变色数在数学上只能是 0（除非新文本撞上某条 `notContains`，§2.2 逐条验过）。
**第 2 片会删改既有文本**（`method getField` → `getField()`），必然要翻新例，
翻新例需要 §1.4 的 `Result.Site` 先落地——那是改 `internal/semantic`，与本 brief 给的写边界（不碰 `.go`）无关，
但**与 `docs/spec-table-ownership-index.md` §2.4 要读的 `Result` 字段重叠**，两片要排顺序（§7 落地顺序）。

### 2.2 爆炸半径（自己数的，不是抄来的）

`testdata/cases.json` 里 `request=="hover"` 的用例是 **98 条**（不是 97），断言面分布：
`contains` 84 条 / `notContains` 25 条 / `absent` 9 条 / `nonEmpty` 1 条（一条用例可同时有多个面）。

内部 harness 的 hover 检索面 = **markdown 原文 + `#decl=<限定名>#recv=<限定名>`**
（[regress_dispatch_test.go:20-30](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L20)），
线 harness 同形（[wire_regress_test.go](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go) 的 hover 分支同样拼 `#decl=`/`#recv=`）。
⇒ **`_phpls` 的两个字段早就在断言面里了**，`hover-trace-decl-vs-receiver` 就是靠
`contains:["#decl=ZtRegress\\Chain\\MagicBase#recv=ZtRegress\\Chain\\MagicChild"]` 钉的。
这条事实直接改变 §2.5 的冗余论证（见下）。

> **取证时的一次改稿（2026-12-18）**：初稿这里写的是"检索面＝markdown + 文件名 + 行文本 + 标签拼接"，
> **读码后撤回**。`runRequest` 的 hover 分支只做 `sm.text = md`（再追加 `#decl=`/`#recv=`），
> **不填** `sm.basenames`/`sm.lines`/`sm.labels`；`haystack()` 里除 `text` 外全是空串或空切片。
> 所以 hover 的检索面**只有 markdown 与那两个限定名**，没有第三处藏身地。
> （写这条是因为同期 `members` 分支已被并发重构成"直接把 `c.Params` 交给 `onMembers`"，
> dispatch 文件在我两次读取之间行号变了；引用它的行号前请重新核。）

逐条算了两类撞车（不是估的）：

| 检查 | 方法 | 结果 |
|---|---|---|
| 25 条 `notContains` needle 里，有任何一条是 `", declared in " + <36 个 fixture 之一的 basename>` 的子串 | 脚本对撞（fixture 名单来自 `ls testdata/fixtures/**/*.php`） | **0 条** |
| 同上对 `"```php"` | 同上 | **0 条** |
| 98 条里有任何 `contains` needle 依赖 `—`（Go 的破折号连接符）或 `()` 之外的签名形状 | `grep` needle 文本 | 只有 `hover-var-param-scope` 的 `'sumItems()'`，**基线本来也输出 `()`**，不 break |
| 有任何 needle 会因**围栏替换掉 `method %s` 前缀**而失效 | 逐条比 [server.go:409](file://~/Go/phpls-go/internal/lsp/server.go#L409) 与基线 :1004 | **恰好 1 条：`hover-fluent-returnthis-crossfile` 的 `contains:["method getField"]`** |
| `class property` / `class constant of` / `property of` 这几组 | 基线对应串分别是 `class property of`（:386）、`class constant of`（:412）、`property of`（:1300） | **全部仍是子串，不破** |

结论写成一句可核对的话：**只做尾串 ⇒ 98 条 hover 例 0 变色；连围栏一起做 ⇒ 至少 1 条已知变色（`method getField`）**。
这条差别就是 §2.1 切片顺序的全部依据。
另外 `absent` 那 9 条不受扰：`absent` 判的是 `count==0 && text==""`
（[regress_dispatch_test.go:153-158](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L153)），
hover 拿不到结果时 `format()` 压根不被调用（[server.go:369-374](file://~/Go/phpls-go/internal/lsp/server.go#L369)）。

### 2.3 尾串的确切形状

```
<Go 现有 markdown> + ", declared in " + baseName(r.Decl.URI)
```

- 追加位置：**`format()` 最末尾**（docblock 摘要之后）。
  这与基线链式路径不同（基线 :1011 尾串在 docblock 之前——实际上链式路径压根没有 docblock，
  只有 :574 的 `methodMarkdown` 在尾串之后才追 :1082 那种 summary）。
  **Go 选"最后"是因为 `format()` 只有一处收尾点**（:505-508），插到中间会让 9 个 case 各自分叉。登记为偏差 §2.4-b。
- 取值只用 `r.Decl.URI`：**已在手，零新增工作**，且不违反"不得为凑字段再解析一遍"
  （`spec-agent-protocol-extensions.md` §3.2 实现约束）。
  绝不为拿到"接收者类的文件"去 `ws.LookupClass(r.RecvQualified)`——那在基线链式路径上才是对的取值，
  但 Go 那条链路上 `RecvQualified` 是限定名不是 FileObject，多一次查表就多一个"表里没有 ⇒ 印什么"的分支。
  **宁可不逐字节对齐，也不新增一个可能编造的路径。**
- `r.Decl == nil` 或 `Decl.URI == ""` ⇒ **整段尾串不出现**（不是空串、不是 `declared in `）。
  这条有靶（§5.3 N2）。
- 只有 `KindMethod` / `KindProperty` / `KindPropDecl` / `KindConstDecl` / `KindConstant` 加。
  `KindFunction` **不加**：基线在它上面用的是 `全局函数，定义于 <file>`（:743，另一个介词、且 Go 现在完全没有文件信息），
  补它属于"新增一条 Go 缺失的能力"，与"对齐 declared in"不是一件事，另片处理（§4 第 3 条）。
  `KindLocal` / `KindParam` 不加：基线在局部变量上是 `，类型定义于`（:1450）——Go 已有，动它属 §4 第 2 条。

### 2.4 偏差登记（新增，不回改上文）

> **§2.4-a（2026-12-18，本片）** 尾串用 **basename**，基线用 `FileUtil.getFileDisplayName`（工程限定名）。
> 依据：§1.3（Go 无工程模型，`relPath` 在 root 外回退绝对路径 ⇒ 反向风险）。**这是刻意的不一致**，
> 所以任何"逐字节 diff NB hover 文本"的对齐脚本必须在 hover 上豁免 `declared in` 段。
>
> **§2.4-b（2026-12-18，本片）** 尾串位置在 docblock **之后**，基线链式路径无 docblock、
> `methodMarkdown` 亦在尾串后才追 summary。选"最后"换取单一改动点。
>
> **§2.4-c（2026-12-18，本片）** 尾串文件来源固定为**声明条目**（`r.Decl.URI`），
> 而基线链式路径是**接收者文件**（:1011 + :1104）、`$this->` 路径是**方法文件**（:589）。
> 本片只覆盖第三种语义中的第二种（方法文件），另两种需要 §1.4 的 `Result.Site`，属第 2 片。
>
> **取证时的第二处自我修正（2026-12-18）**：初稿在这里断言"`newchain.php` 里 `getByName` 的
> 声明宿主是 `MagicBase`、接收者是 `MagicChild`，所以两个文件不同"。
> **开 fixture 核对后撤回**：`class MagicBase` 在 newchain.php:39、`class MagicChild extends MagicBase` 在 :60
> ——**两个类同文件**，`hover-trace-decl-vs-receiver` 那条例证不出"声明文件 ≠ 接收者文件"。
> §5.2 因此改用 `fluentuse.php` 的链式锚点（`where` 声明在 fluentthis.php:21 的 `Fluent\Query`，
> 接收者是 fluentuse.php:8 的 `Fluent\SalesRow`），那里两个文件**确实不同**。
>
> **§2.4-d（2026-12-18）** §1.1 事实 3：基线两条成员路径对"哪个类"的取法相反（接收者 vs 声明方），
> 所以"对齐 NB 措辞"这个目标本身在 NB 侧没有唯一答案。本片选声明方文件 + 接收者类名（Go 现状），
> 并把这种"混着"如实印在 markdown 上，由 §2.5 论证它为何不构成错误信息。
>
> **§2.4-e（2026-12-18，落地日）取证数字勘正**：§0 的 ```` ```php ```` 围栏统计"26 处"不实。
> 就地重数 `PhpLspServer.java`：字面量 `"```php\n"` **16 个** + `"```php\n$"` **9 个** ＝
> **含开栏的行 25 条**（`grep -c '```php'` = 25）。"26"是哪来的没查，不追改原文（"新增不回改"），
> 以本节为准。Go 侧 `grep -c '```' internal/lsp/server.go` 落地后仍为 **0**（第 2 片才动围栏）。
>
> **§2.4-f（2026-12-18，落地日）行号快照整体漂移**：表名片与并发切片之后，本文引用的 Go 行号需 +7 左右，
> 落地时逐一重推导的结果：`method %s` :409→**:426**；`，类型定义于` :461→**:478**；
> `_phpls` 单点挂载 :376→**:385**；docblock 收尾 :505-508→**:522-525**；
> `receiver.go` 的 `$this/self/static/parent` 回指臂 :458-465→**:470-477**（链上另一处 :357-360→**:267-275/:369-371**）。
> NB 侧同样有漂移：`defined in` 从 §1.2 表里的 1 处变 **2 处**（:651 新增于裸类名解析路径 + classSummary :858→:857），
> 全局函数 `定义于` :743→**:742**，`类型定义于` :1450→**:1449**。
> §1.2 的"5 挂载位 + 3 种文件来源"**重数后仍成立**：`, declared in ` 恰好 5 处
> （:390/:449 字段文件、:589 方法文件、:1011 接收者文件、:1301 字段文件），未因并发切片增减。
> 另记一条 §1.2 "基线不带的地方"需要限定：`:412 类常量**声明** hover` 确实无尾串，
> 但 **链式**类常量路径（:488）带 `类常量，定义于 <file>`——Go 的 `KindConstant` 对应的是后者而非前者。
>
> **§2.4-g（2026-12-18，落地日）§2.3 kind 清单与 §1.2"绝不加"清单的正面冲突**：
> `KindConstDecl`（对应基线 :412 声明路径，§1.2 列为绝不加靶）出现在 §2.3 的加尾串清单里。
> 按"设计节（§2.3）优先于取证节备注"落地——**照 §2.3 做，5 个 Kind 全加**。理由：
> 声明位点上"成员的文件"就是 `r.Decl.URI`，不存在 §2.4-d 那种接收者/声明方歧义，
> 基线 :412 不给尾串只是其内部不一致的又一处（§1.2 已列 3 种措辞并存）；且 §1.2 对 :1376 内置 stub
> 的"绝不加"在 Go 侧由 `Decl==nil` 守卫天然满足（内置结果不带 Decl），无需单独设防。
> 若日后有人按逐字节 diff 判 :412 不对齐，正确动作是加 `Result.Site` 判别声明/引用位点，不是删尾串。
>
> **§2.4-h（2026-12-18，落地日）§5.2 第三条用例的两个前提不成立，已按最小正确改写**：
> 1. **`/tmp/`  needle 今天是恒真的**：两套 harness 都不经 `t.TempDir()`——
>    `fixtureServer`（regress_test.go:74-85）与线 harness（wire_regress_test.go:31,45）都用
>    仓库相对路径 `../../testdata/fixtures` 拼 URI，文本里根本没有 `/tmp/`。
>    初稿"TempDir 在 /tmp 下所以有东西可撞"读码撤回。needle 保留当 tripwire（harness 若迁 TempDir 即复活），
>    **不计入已钉住的断言**。
> 2. **`file://` needle 被 contains 遮蔽**：`checkExpect` 先跑 contains（regress_dispatch_test.go:190），
>    原始 URI 泄漏时 `", declared in <basename>"` 必不成立，红在 contains 一关就返回，
>    notContains 永远轮不到——N9 变异实测如此。泄漏防线实际由 contains 形状 + unit 正控
>    （`TestDeclaredInSuffixOmitsMissingDecl` 断 `file://`/绝对路径不入 markdown，那里才有真撞点）承担。
> 3. 用例因此**补了两条 contains**（`method getField`、`, declared in fluentuse.php`）：
>    纯 notContains 版在第 1 片前后都绿（恒绿哨兵，§5.2 初稿自己都禁过这种做法）。
>    锚点选 `getField`（声明与接收者同文件），与另两条 `where` 锚点（跨文件）互补，
>    三个锚点合计覆盖"同文件尾串 + 跨文件尾串 + 取错文件 + 措辞逐字节 + URI 泄漏"五种形状。

### 2.5 加了 "declared in file" 之后，`_phpls.declClass/receiverClass` 是否冗余？

**答：不冗余，且这个结论必须靠证据而不是靠"一个给人看一个给机器"这种说法。** 三条：

1. **文件 ≠ 类。** `testdata/fixtures/memberdisc.php` 一个文件里有 **4 个类**
   （`MDBase` :6 / `MDChild` :11 / `MDSibling` :15 / `MDConsumer` :20）。
   `, declared in memberdisc.php` 无法回答"哪个类"，而 `declClass` 正是那一比特。
   PHP 允许一文件多类是常态（ThinkPHP/ZenTao 尤甚），不是边角。
2. **基线自己不给 declClass。** 链式路径 :1011 印的是接收者类与接收者文件——
   **声明宿主这个信息在基线输出里压根不存在**。⇒ Go 的 `declClass` 携带的不是基线已有信息的副本，
   而是基线**没有**的一比特（`spec-agent-protocol-extensions.md` §3.2 承载位表原话：
   "与 `declClass` 不等即『成员是继承来的』，这是 agent 判调用落点最省事的一比特"）。
3. **反方向也不覆盖**：`_phpls` 里没有任何文件信息。两者是正交的两比特，不是同一比特的两种渲染。

真正冗余的部分只有一处，且要说出来：**当接收者类与声明类同文件时**（成员不来自继承，
这是绝大多数情况），`receiverClass` 与 `declared in <file>` 说的是同一个类，
`declClass == receiverClass` 时那条 `_phpls` 只是把 basename 换成限定名重复一遍。
⇒ **不做任何删除**（删它要改 `types.go`/`server.go` 的挂载位，且 §3.2 已经把它作为已落地契约钉在
`hover-trace-decl-vs-receiver` 上），但把"重复"登记在这里，免得后来人拿"既然 markdown 有文件了那就砍掉 `_phpls`"再提一次。
**如果第 2 片真要做，正确的立项理由不是冗余，是 `Result.Site`。**

> **§2.5 实测回答（2026-12-18，第 1 片落地日回填）**：问题"尾串加完后 `_phpls.declClass/receiverClass` 是否冗余"——
> **不冗余**，且现在有测量数据背书。今日对 400 个 hover 锚点的四值普查（roadmap §16.4）：
> `null` 34（8.5%）/ 仅 `declClass` 265（66.3%）/ `declClass+receiverClass` 97（24.3%）/ `table` 11（2.8%）。
> 判读：那 24.3%（decl≠recv）正是尾串**给不出**的一比特——markdown 里 `method of \`X\`` 是接收者**短名**、
> 尾串是**basename**，一个文件多类是常态（§2.5 论据 1 的 memberdisc.php 四类样本），两者都推不出"声明宿主是谁"；
> 反过来 66.3% 的"仅 declClass"里尾串与字段说的是同一条边的两种投影（类 vs 文件），
> 唯一真重复的是"decl==recv 且该类就在 Decl.URI"的情形——占比不小但信息正交（限定名 ≠ basename，见论据 1/3）。
> 术语勘正两处，供后来人不再踩：字段名是 **`receiverClass`**（不是 recvClass）；
> `_phpls` 是 hover 对象里 **`contents` 的兄弟键**，不在 `contents.value` 内——
> harness 面是把 `#decl=`/`#recv=` 拼进检索文本（regress_dispatch_test.go hover 分支），别拿线形状去对 unit。

## 3. 能力通告与客户端影响

`contents.value` 的字符串变了 ⇒ 任何按字面解析 hover 的客户端会看见新文本。
这是**标准字段的内容变化**，不是新增字段，因此：

- §2 红线 1"不复用、不改义标准字段"仍然守住（`contents` 本来就是给人看的 markdown），
  但**这是本仓第一次改动标准字段的既有内容**（此前所有扩展都是 `omitempty` 新键，
  见 `spec-agent-protocol-extensions.md` §3.2.2 末段"本片是第一次"那句的镜像事实）。
- 编辑器侧（Kate / VS Code）多一截文本；围栏会额外触发 markdown 语法高亮，这是**收益**（基线就这么显示）。
- 与 §3.2.4 未闭合的人工补验**同批做**：那条本来就欠一次"在 VS Code / NetBeans 里各开一次 hover"的验证，
  本片给它多加一个观察点（围栏是否渲染、尾串是否过长）。**补验没做完，第 1 片可以进 `cases.json`，但不进对外文档。**

## 4. 明确不做

1. **不在本片加围栏**。围栏要换 `KindMethod` 的签名形状（§1.1 事实 1 + §2.2 那条已知翻红），
   依赖 §1.4 的 `Result.Site`；把它和尾串捆在一片里，会让人无法判断"旧例变色是尾串引起的还是签名引起的"。
2. **不改 `KindLocal` 现有的 `，类型定义于 %s`**（[server.go:461](file://~/Go/phpls-go/internal/lsp/server.go#L461)），
   也不把它改成基线的 `，类型定义于 <displayName>`。它是基线 :1450 的对应物，动它=动一条已钉住的旧例断言面
   （`hover-local-type-owner-display` 的 `contains:["hovervars.php"]` 正来自它）。
3. **不给 `KindFunction` 补 `定义于 <file>`**。基线 :743 有、Go 无，这是一条**缺口**而非措辞差异；
   补它需要函数声明 URI 进 `Result`（现在只有 `TypeFile`），属另一个面。登记为后续片。
4. **不动 `_phpls` 的任何字段**（§2.5 已论证不冗余，且删它有回归成本）。
5. **不修 §1.5 那条 `parent` 分歧**（基线 :2393 vs Go receiver.go:463）。那是判定问题，措辞片不碰判定。
6. **不做"给 `$/phpls/*` 出口也加围栏"**——自定义出口是 JSON，塞 markdown 围栏只会污染断言面。

## 5. 验收（先红后绿）

### 5.1 harness 是否需要改

**不需要**。hover 的检索面已经是 markdown 原文（§2.2 表格），尾串是纯追加，
两套 harness 立刻可见。这是第 1 片能"零 harness 改动落地"的原因，也是它比围栏片先走的第二个理由
（对比 `spec-request-side-filters.md` §5.1：那片必须先改 harness 才能断言）。

### 5.2 用例清单（3 条进 `cases.json` + 1 条 unit；两套 harness 同时进）

两条主用例共用同一个锚点，这是**开 fixture 核对后选定的**（见 §2.4 的修正二）：
`testdata/fixtures/fluentuse.php` 的 `->where(...)` —— `where` 声明在
**另一个文件** `fluentthis.php:21`（`Fluent\Query`），接收者是 `fluentuse.php:8` 的 `Fluent\SalesRow`。
⇒ 这一个锚点同时能区分"声明文件 vs 接收者文件"和"有没有尾串"，不需要为新用例再造 fixture。

| 用例 id | 断言 | 为什么能翻红 |
|---|---|---|
| `hover-member-declared-in-file` | file=`fluentuse.php`，at=`where`，`contains:[", declared in fluentthis.php"]` | 尾串没加 ⇒ 红；加上了但取的是当前文档 ⇒ 红（`fluentuse.php` ≠ `fluentthis.php`） |
| `hover-decl-vs-receiver-file` | 同锚点，`contains:["#recv=Fluent\\SalesRow", ", declared in fluentthis.php"]` + `notContains:[", declared in fluentuse.php"]` | 尾串错误地取接收者文件（＝照抄基线 :1011 + :1104）⇒ `notContains` 红。**这条正面钉 §2.4-c：`declared in` 说的是声明，不是接收者** |
| `hover-declared-in-no-uri-leak` | 任一成员 hover：`notContains:["file://", "/tmp/"]` | 实现直接把 `r.Decl.URI` 原文拼进去而不套 `baseName` ⇒ 红。harness 的 URI 由 `file:///`+绝对路径拼成（[wire_regress_test.go:45](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L45)），且 `t.TempDir()` 在 `/tmp` 下，所以**两条 needle 都有东西可撞**（不是恒绿） |

**§2.3 第三条（`Decl==nil` ⇒ 整段不出现）不进 `cases.json`，写成 unit。**
理由是要诚实：现有 98 条 hover 例里**没有任何一条的形状是"成员命中但 `Decl` 为空"**
（内置常量那类走的是别的 Kind 或压根 `nonEmpty`，见 `hover-builtin-constant` 只有 `nonEmpty:true`）。
硬造一条 `notContains:["declared in"]` 的用例会**恒绿**——它既不能证明"空 Decl 被正确省略"，
也不能在有人加了兜底分支时变红，属于拿弱断言冒充钉住。所以：

- unit `TestDeclaredInSuffixOmitsMissingDecl`：手搓 `&semantic.Result{Kind: semantic.KindMethod, Name: "x", Class: "C", Decl: nil}`
  直接喂 `format()`，断输出不含 `declared in`；再给一个 `Decl` 非空但 `URI==""` 的同样断。
  它不需要 fixture、不需要解析，**删掉 `Decl != nil` 守卫就立刻红**——这才是 §2.3 第三条该有的靶。

### 5.3 负控（变异 + 预期翻红）

| # | 变异 | 预期翻红 |
|---|---|---|
| N1 | `format()` 里删掉尾串 | `hover-member-declared-in-file`、`hover-decl-vs-receiver-file` 红 |
| N2 | `Decl==nil` 时用当前文档 URI 兜底 | **只有 unit 红**（`TestDeclaredInSuffixOmitsMissingDecl`）；`cases.json` 全绿——已按上段说明把这条钉在 unit 上 |
| N3 | 尾串改用接收者类的文件（＝基线 :1011 的取法） | `hover-decl-vs-receiver-file` 的 `notContains` 红；**其余全绿** ⇒ 如实登记：这条变异证明 Go 靠"加尾串"无法同时满足基线两条路径，`Result.Site` 是前提 |
| N4 | 尾串位置从末尾挪到 docblock **之前**（＝基线 :1011 的相对位置） | **无断言能抓**：`checkExpect` 全是子串匹配（[regress_dispatch_test.go:159-168](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L159)），不判顺序。**登记为测不到**，不写恒绿断言 |
| N5 | 用 `relPath` 替 `baseName` | **不能靠这个翻红**：`relPath` 在无 root / root 外时回退的是 basename（[members.go:295](file://~/Go/phpls-go/internal/lsp/members.go#L295)），输出与 `baseName` 相同 ⇒ **等价变异**。`hover-declared-in-no-uri-leak` 唯一真能撞的是非 `file://` URI 走 [:288](file://~/Go/phpls-go/internal/lsp/members.go#L288) 原样回显那条分支，而 harness 永远发 `file:///`，所以那半边也只能靠代码审查。初稿把 N5 写成"红"，**此处撤回** |
| N6 | 把 `KindFunction` 也纳入尾串 | 既有 `hover-namesake-*` 系列 needle 是 `全局函数` / docblock 首行，**不变色** ⇒ 登记：这条越界在 `cases.json` 上测不到，只有 §4 第 3 条的文字能守 |
| N7 | 第 2 片把 `method %s` 换成基线的 `%s()` | **已知翻红 `hover-fluent-returnthis-crossfile`**（`contains:["method getField"]`，实测于 `testdata/cases.json`）。这不是缺陷，是 §2.2 预测的那 1 条；落地时**翻新该 needle 而不是回退改动**，并在报数时单列 |
| N8 | 尾串前缀写成 `，定义于 ` 或 `declared in `（缺逗号/空格） | `hover-member-declared-in-file` 红（needle 含完整 `, declared in `）。**这条是"逐字节形状"唯一的钉子**，留着它，别让措辞随手漂移 |

N4/N5/N6 是"这条测不到"的正经登记：找不到能翻红的靶，就写明白靠 spec 文字或代码审查守。

> **§5.3 实测回填（2026-12-18，第 1 片落地日）**：全部变异跑于 `internal/lsp/server.go` 的尾串块，
> 每轮 `REGRESSION+ WIRE+ unit` 三件套，原始输出在 `testdata/agent/results/2026-12-18-hover-wording/mutants/`，
> server.go 逐轮 md5 还原核验（干净态 `22853ac8d393eaaf7957c7cf597ae2ae`）。与预表的差异：
> - **N1 删尾串**：预判 2 红，实测 **3 条全红**（`hover-declared-in-no-uri-leak` 因 §2.4-h 补了 contains 也红）+ unit 红（正控）。
> - **N2 空 Decl 兜底**：预判"只有 unit 红"，**实测精确命中**——cases 205 全绿、unit 红。
> - **N3 尾串取接收者文件**：预判"只有 `hover-decl-vs-receiver-file` 的 notContains 红、其余全绿"，
>   实测 **`hover-member-declared-in-file` 同红**（contains `fluentthis.php` 撞不上接收者文件 `fluentuse.php`）。
>   结论方向不变：加尾串无法同时满足基线 :1011 与 :589 两条路径，`Result.Site` 是第 2 片前提。
> - **N4 挪位置 / N5 relPath / N6 纳入 KindFunction**：实测**均无任何断言翻红**——
>   N5 是**等价变异**（harness root＝fixtures 目录、成员声明文件都在根下，`relPath` 与 `baseName` 同值），
>   N4/N6 是子串断言面**测不到**。三条都不计入"已钉住"，按原样守住 spec 文字。
> - **N8 措辞逐字节**：`"declared in "`（缺前导逗号）与 `"，定义于 "`（中文介词）两个变体实测
>   **3 条 case + unit 全红**，钉子有效。
> - **N9（新增变异，初稿没有）**：尾串直拼 `r.Decl.URI` 不过 `baseName`——3 条 case + unit 全红，
>   但如 §2.4-h 所记，红因是 contains 先失败，notContains 那两条没轮到。
> - **N7 属第 2 片（围栏）**，本片未跑；翻新 `hover-fluent-returnthis-crossfile` needle 的账留给那片。

### 5.4 基线预测

对 **193 例 / `REGRESSION pass=192 xfail=1` / `WIRE pass=189 asserted=190`** 这个快照声明。
**同一时段另有两票在改 `testdata/cases.json`（切片 6 与请求侧过滤片），基线很可能已被抬高；下列数字只对上面这个快照负责。**

- 第 1 片新增用例：**3 条**进两套 harness（`total=196`）+ 1 条 unit（不动 `total`）
- `REGRESSION: pass=195 fail=0 xfail=1 xpass=0 total=196`
- `WIRE: pass=192 fail=0 xfail=1 xpass=0 asserted=193 totalCases=196`
  （`asserted` 比 `total` 少的 3 条是 semanticTokens×2 + documentHighlight×1，`wireMethod` 不跑它们，
  [wire_regress_test.go:135-166](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L135)；hover 两条面都跑）
- **旧例变色必须为 0**（§2.2 的对撞计算给出这个结论；一旦有旧例变色，先怀疑尾串取值取错文件，而不是改 needle）。
- 第 2 片（围栏）单独预测：新增 3–5 条 + **翻新 1 条既有 needle**（`hover-fluent-returnthis-crossfile`）
  ⇒ 若与第 1 片连做，`total≈201`、`REGRESSION pass≈200 xfail=1`、`WIRE asserted≈198 pass≈197`。
  这两组数不能混报，报数时说明到哪一片。
- 三片（请求侧过滤 +4、表名索引 +5、本片 +3）都落在同一快照上时 `total=205`；
  各片数字是"单独落在 193 上"的预测，**不是累加值**。
- xfail 仍是对齐 NB 的 unclosed `#[`（`attr-hover-unclosed-group-suppressed`），**不得"修好"**。

> **§5.4 实测（2026-12-18，第 1 片）**：本片实际落在 **203 例快照**上（RED 前
> `REGRESSION pass=202 fail=0 xfail=1 total=203` / `WIRE pass=199 fail=0 xfail=1 asserted=200 totalCases=203`），
> 不是上文 193。+3 例后：
> - RED：`REGRESSION pass=202 fail=3 total=206`、`WIRE pass=199 fail=3 asserted=203 totalCases=206`，
>   三条新例在两套 harness 各红一次，原文见 `testdata/agent/results/2026-12-18-hover-wording/red-before-raw.txt`。
> - GREEN：`REGRESSION: pass=205 fail=0 xfail=1 xpass=0 todo=0 total=206`、
>   `WIRE: pass=202 fail=0 xfail=1 xpass=0 asserted=203 totalCases=206`。
> - **旧例变色 = 0**（实测），§2.2 的"纯追加不破对撞"结论在 203 例面上同样成立。
> - unit `TestDeclaredInSuffixOmitsMissingDecl` 不进上述任何 total。

## 6. 内存/延迟账

`format()` 是纯字符串拼接，`baseName` 是 `strings` 切片（[server.go:17-24](file://~/Go/phpls-go/internal/lsp/server.go#L17)）。
尾串**不新增读盘、不新增解析、不新增 map 查找**：`r.Decl.URI` 早在 `Result` 里。
所以本片不需要过 `docs/spec-resident-memory-slimming.md` 那条常驻增量账——这与
`docs/spec-table-ownership-index.md` §5.4 的情况同类（那片也是"十几 KB 级"），
但本片是 **0 字节常驻增量**，只加 hover 字符串本身（每次数十字节，随响应释放）。

## 7. 风险

1. **"对齐 NB"在 NB 侧没有唯一目标**（§1.1 事实 3、§2.4-d、§5.3 N3）。
   最大风险不是做错，是**做了一半然后宣称已对齐**。控制方式：本文把 5 个挂载位、3 种文件来源逐行列出，
   任何"hover 措辞已对齐"的对外结论必须引用 §2.4 的偏差清单，不得裸引。
2. **围栏片需要 `Result.Site`**，那会改 `internal/semantic/{hover,receiver,var}.go`——
   与 `docs/spec-table-ownership-index.md` §2.4（读同一个 `Result`）**写边界重叠**。
   两片顺序见各自落地顺序；本文假设 Site 字段由围栏片引入，表名片不引入它。
3. **hover markdown 是标准字段内容**（§3），与之前所有扩展"只加 `omitempty` 键"不同，
   这是第一次会让既有标准响应的字节变多。人工补验（`spec-agent-protocol-extensions.md` §3.2.4 那条未闭合项）
   没做之前，**不要把本片的输出形状写进任何对外文档或 AB-PROTOCOL 读法说明**。
4. **尾串会放大 §1.5 那条 `parent` 分歧的可见度**（同一个 hover 里类名与文件名来自不同的类）。
   这是"暴露既有问题"而非"制造问题"，但要有心理准备：真实语料上第一份人工反馈很可能是"declared in 指错了文件"。
   那时正确动作是走 §5.3 N3 指出的 `Result.Site`，不是把尾串删掉。
