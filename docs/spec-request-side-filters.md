# spec：请求侧 `_phpls` 过滤位（标准 references 收窄到一方代码）

状态：待批准。范围：`internal/lsp/handlers.go` 入参结构 + `references()` 装配循环一处过滤 + `testdata/cases.json` 新例。
上游：`docs/spec-agent-protocol-extensions.md` §3.3（本片是它的落地片，逐字对应 roadmap 派工表第 **7** 条
[docs/spec-agent-protocol-extensions.md:897](file://~/Go/phpls-go/docs/spec-agent-protocol-extensions.md#L897)）。
兄弟：`docs/spec-typed-member-refs.md` §3.3（判定唯一来源，本片**不动判定**）。

## 0. 一句话结论

§3.3 承诺"标准 params 里能读 `_phpls:{scope:"first"}`"，今天**一个字都没实现**：`refParams`
（[handlers.go:110-118](file://~/Go/phpls-go/internal/lsp/handlers.go#L110)）没有这个字段，
且全仓没有 `DisallowUnknownFields`（grep 零命中），Go 的 `encoding/json` 默认丢弃未知键
⇒ 今天带这个键的请求**静默按 `all` 执行**，agent 想收窄只能改走 `$/phpls/members`。
本片把这条落差补上：只加**一个入参键 + 一次结果集过滤**，取值域只有一个（`first`）、
出口只有一个（`textDocument/references`）、判定函数一个都不改。

## 1. 取证

### 1.1 入参侧今天长什么样

| 事实 | 位置 |
|---|---|
| `refParams` 只有 `textDocument.uri` / `position` / `context.includeDeclaration` 三个字段 | [handlers.go:110-118](file://~/Go/phpls-go/internal/lsp/handlers.go#L110) |
| `onReferences` 用 `json.Unmarshal(p, &rp)` 解析，**没有** `Decoder.DisallowUnknownFields` | [handlers.go:120-124](file://~/Go/phpls-go/internal/lsp/handlers.go#L120) |
| 全仓零 `DisallowUnknownFields` ⇒ 未知键一律静默忽略 | `grep -rn DisallowUnknownFields internal/` 无命中 |
| 分发是**单线程串行 for 循环**，无 goroutine ⇒ 不存在"并发请求互相污染过滤位"的问题 | [internal/jsonrpc/server.go:84-121](file://~/Go/phpls-go/internal/jsonrpc/server.go#L84) |
| **顺带发现（不在本片修）**：`rp.Context.IncludeDeclaration` 被解析但 `onReferences` 从未读它 | [handlers.go:120-132](file://~/Go/phpls-go/internal/lsp/handlers.go#L120) 里无 `rp.Context` 引用 |

`includeDeclaration` 这条很重要：它证明"标准字段解析了但不用"在这个文件里**已是既成事实**。
本片新增的是**非标准**键，风险面比改标准字段小，但也因此更要把"读不懂即忽略"写成断言而不是注释——
见 §5 的 `refs-scope-unknown-value-ignored`。

### 1.2 `scope` 的语义在仓库里已经有实现，只是不在标准入口

自定义出口早就是这么做的：

- 入参声明：`Scope string \`json:"scope"\] // first＝只回一方代码；空/all＝全回`
  （[members.go:27](file://~/Go/phpls-go/internal/lsp/members.go#L27)）
- 过滤执行：`fp := !isDependencyURI(e.URI)` + `if mp.Scope == "first" && !fp { continue }`
  （[members.go:110-113](file://~/Go/phpls-go/internal/lsp/members.go#L110)）
- 一方谓词：路径段出现 `vendor` / `vendor2nd` / `node_modules` ⇒ 依赖
  （[members.go:298-312](file://~/Go/phpls-go/internal/lsp/members.go#L298)）

⇒ 本片**不新造谓词、不新造取值**，只把同一个 `isDependencyURI` + 同一个 `"first"` 字面量搬到标准入口上。
任何"顺手加个 `scope:"dep"` / `"all"`/`"first_only"` 别名"的冲动都属于把标准入口变成私有 DSL，
§3.3 原话禁止的就是这个。

### 1.3 `collectRefs` 的共享面（决定过滤位绝不能放在哪）

`collectRefs` 是薄壳（[handlers.go:32-36](file://~/Go/phpls-go/internal/lsp/handlers.go#L32)），
真正干活的是 `collectRefsIn`（[:40-106](file://~/Go/phpls-go/internal/lsp/handlers.go#L40)）。它的调用方共 4 处：

| 调用方 | 位置 | 用哪个 | 允许受 scope 影响吗 |
|---|---|---|---|
| `references()` | [handlers.go:139](file://~/Go/phpls-go/internal/lsp/handlers.go#L139) | `collectRefsIn` | **允许**（本片唯一入口） |
| `onRename` | [handlers.go:173](file://~/Go/phpls-go/internal/lsp/handlers.go#L173) | `collectRefs` | **绝不允许** |
| `onDocumentHighlight` | [extras.go:49](file://~/Go/phpls-go/internal/lsp/extras.go#L49) | `collectRefs` | **绝不允许** |
| `documentHighlightLabels`（内部 harness 断言面） | [harness_api.go:284](file://~/Go/phpls-go/internal/lsp/harness_api.go#L284) | `collectRefs` | **绝不允许** |

rename 被过滤是**数据损坏级**的错误：编辑器重命名一个方法却漏掉 vendor 里的调用点，
下次 composer 更新就把改动吞了。所以这条红线必须有能翻红的靶，不是注释（§6 F4）。

### 1.4 结果侧今天的形态（过滤要落在哪一行）

`references()` 的装配循环（[handlers.go:134-154](file://~/Go/phpls-go/internal/lsp/handlers.go#L134)）
逐条 `collectRefsIn` 的 `(u, r)` → `locOf` → 挂 `_phpls.basis`。**这是唯一同时知道
`u`（URI）与"这条要不要进结果"的地方**，且它已经在为溯源做逐条判断
（`if b, has := rs.basisOf(u, r); has`，:147）。过滤加在同一个循环里、`locOf` 之前，
每请求零额外开销。

**不能放在 `collectRefsIn` 里**：那四条出口（属性声明 `PropRuns` :59-65、变量作用域 :67-81、
整词回退 :99-104、typed 过滤 :93-96）全被 rename/highlight 共用，改一处就漏三面。

### 1.5 依赖域在真实语料上有多宽（决定这条值不值得做）

`isDependencyURI` 的谓词是路径分段。注意它与索引期跳过表**不是同一套规则**，这点容易看错：

| 位置 | 名单 | 何时生效 |
|---|---|---|
| [index/build.go:25](file://~/Go/phpls-go/internal/index/build.go#L25) `skip` | `vendor` `node_modules` `.git` `.watch` | **建索引时整目录 SkipDir**，vendor 内容压根不进 `ws.Files` |
| [lsp/members.go:300](file://~/Go/phpls-go/internal/lsp/members.go#L300) `isDependencyURI` | `vendor` `vendor2nd` `node_modules` | 查询期对 URI 判定 |

⇒ 两条规则的名单不同（`vendor2nd` 只在查询侧、`.watch` 只在索引侧），且 **CLI `BuildDir` 路径下 vendor 永远不在索引里**，
`isDependencyURI` 在真实仓库上恒为 false——除非文件是走 `didOpen`/`loadLight`/`ensureDoc` 进来的。
legacy-cms 的 `vendor2nd/` 正是这种形状（框架内嵌拷贝，用户 2026-12-18 的 T1/T4 题面都在排除它）。
本片不修这个分叉（属索引域，另议），但**必须如实登记**：这条过滤位的实际收益取决于
vendor 是否被索引进来，不能拿"`scope=first` 能把引用面从 200 压到 3"这种话写进承诺。

## 2. 设计

### 2.1 入参结构

在 `refParams` 上加一个指针字段，与 `Location.Phpls` 同法（未出现即 nil）：

```go
type refParams struct {
    TextDocument struct { URI string `json:"uri"` } `json:"textDocument"`
    Position     Position `json:"position"`
    Context      struct { IncludeDeclaration bool `json:"includeDeclaration"` } `json:"context"`
    // Phpls 是请求侧的非标准过滤位（spec-agent-protocol-extensions §3.3）。
    // 指针 + 值域只有 "first"：读不懂（nil / 未知取值）＝ 完全按不带处理，一个字节不改既有行为。
    Phpls *reqFilter `json:"_phpls"`
}

type reqFilter struct {
    Scope string `json:"scope,omitempty"`
}
```

判定谓词与 members 出口逐字同一个（[members.go:110](file://~/Go/phpls-go/internal/lsp/members.go#L110)）：

```go
// wantFirst 只有显式 scope=="first" 才为真；其余一律 false（＝不收窄）。
// 大小写敏感、不 trim、不做别名表：这是新契约的取值域，开集要另立 spec。
func (f *reqFilter) wantFirst() bool { return f != nil && f.Scope == "first" }
```

三个刻意的收窄，写清理由免得评审时被"顺手加个"推翻：

1. **`nil` 与 `&reqFilter{}` 同义**（都不收窄）。今天所有已存在的客户端发的就是这个形状（缺键）。
2. **取值区分大小写、不 `TrimSpace`**。members 侧同样没有归一（[members.go:111](file://~/Go/phpls-go/internal/lsp/members.go#L111) 直接 `== "first"`），
   两片必须一致；归一属于"给私有 DSL 加语法"。
3. **未知键不报错**。见 §2.4。

### 2.2 语义是**过滤**，不是重排、不是重判

`scope:"first"` 只从**已算完的结果集**里删条目，不改变任何一条落点的取舍。
判据仍是 typed-member-refs §3.3 的类家族过滤（§2 红线 3「判定只有一套」），
`isDependencyURI` 按 §3.4 原话"**只影响排序与 `firstParty` 标记，不影响引用正确性**"。
这条约束在请求侧同样成立：过滤位是**视图开关**，不是判定输入。

放在 `references()` 循环内的 `locOf` **之前**（少一次 `ensureDoc` 读盘 + 少一次 mapper 换算）：

```go
firstOnly := rp.Phpls.wantFirst()   // onReferences 传进 references()
...
for u, runs := range s.collectRefsIn(rs, uri, off) {
    if firstOnly && isDependencyURI(u) {
        s.refsScopeFiltered += len(runs)   // 计数在丢弃前，见 §2.3
        continue
    }
    ...
}
```

⇒ `references(uri, off)` 的签名要多带一个参数（或改收 `*reqFilter`）。
**`collectRefs` 的签名一个字节不动**——这是 §1.3 那张表里"绝不允许"三行的结构保证，
不靠自觉。内部 harness 的 `references()` 调用点（[regress_dispatch_test.go:36](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L36)）传 nil 即可。
**落地校准（2026-12-18）**：因 §5.1 前置把该调用点整体改走 `onReferences`，这个"nil 传参位"在最终形态里
不存在了——unit 侧（`scan_light/cache/typed_refs/trace/anchor_ast` 各测）按 nil 第三参直调。

### 2.3 与 `_phpls.basis` 的关系：被筛掉的条目**带不出任何东西**

这是本片最需要在文档里说清、而不是留给实现者猜的一点。

- `basis` 挂在 `Location` 上（[types.go:16,21-27](file://~/Go/phpls-go/internal/lsp/types.go#L16)）。
  条目被筛掉 ⇒ 没有 `Location` ⇒ **没有可挂处**。所以"被筛掉的那条是什么 basis"这个问题在响应面上**无解**，
  不是没做，是结构上无处表达。
- 溯源账本 `rs.trace` 仍然会为它写入（记账发生在 `collectRefsIn` 里，早于丢弃），但账本随 session 释放
  （[typed_refs.go:150-164](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L150)），响应里没有出口。
- **`stats` 需要新计数器**：`refsScopeFiltered int \`json:"refsScopeFiltered"\``，
  语义＝"累计因 scope=first 被丢弃的落点条数"。加在
  [stats.go:34-39](file://~/Go/phpls-go/internal/lsp/stats.go#L34) 的 members 计数块旁边，
  与 `TypedRefDropped` / `MembersTruncated` 同一口径（进程累计，非逐响应）。
  归属上它属于"§3.5 截断与降级必须可见"那条纪律：**删了东西就要说得出来**。

### 2.4 未知 `scope` 取值：忽略，不报错（并登记它为什么不够）

两条路都摆出来再选。

**报错**（返回 JSON-RPC `-32602 Invalid params`）：
- 利：拼错的 agent 立刻知道自己没生效，不会把"全量结果"误读成"已收窄"。
- 弊：踩 §3.3 原话的"不改变标准 params 的必填语义"；且一个非标准键能让一次**标准**查询整体失败，
  编辑器侧的引用面板会变成空的错误气泡。§2 红线 1「不复用、不改义标准字段」的精神是
  扩展位出问题只能影响扩展本身。⇒ 否。

**忽略**（选定）：
- 与仓库既有先例逐字一致：`mp.Scope == "first"` 之外的任何值走全量
  （[members.go:111](file://~/Go/phpls-go/internal/lsp/members.go#L111)）。两片行为分叉比"错误不报"更贵。
- 与 §3.3 "server 能读则读、读不懂即忽略"同句。
- 代价如实登记：**忽略使"我拼错了"与"确实没有依赖域命中"在响应上不可区分。**
  本片能给的只有 `stats.refsScopeUnknown int`（累计收到过非 `first` 且非空的 scope 值的次数），
  它是进程级的、要调用前后作差才归因到单次请求——
  这条限制 §3.2 已经登记过（计数器进程累计
  [stats.go:70-77](file://~/Go/phpls-go/internal/lsp/stats.go#L70)；
  串行分发使作差精确 [jsonrpc/server.go:84-121](file://~/Go/phpls-go/internal/jsonrpc/server.go#L84)）。
  **不在本片引入逐响应归因。**

### 2.5 锚点自身被筛掉：一条与 §3.2.1 冲突的口径，按登记偏差处理

`basis=anchor` 的既有承诺是"锚点自身**恒保留，不做任何判定**"
（[spec §3.2.1](file://~/Go/phpls-go/docs/spec-agent-protocol-extensions.md#L182)、
判据代码 [typed_refs.go:33,223-226](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L33)）。
`scope:"first"` 锚在 vendor 符号上时，本片的过滤会把它删掉——**直接违反那句"恒保留"**。

两个选择：

- **A：过滤豁免锚点。** 需要 `references()` 知道"哪条是锚点"，而锚点身份只在
  `typedMemberRefsIn` 的候选循环里可见（[typed_refs.go:223-226](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L223)），
  且只对成员位点成立；非成员位点（类名/函数名）根本没有 anchor 这条，落点被 `markFile` 标成 `whole-word`
  （§3.2.1「落地校准」第 2 条已登记过这个坑）。⇒ 豁免规则在**一半的查询上无处施加**，语义不闭合。
- **B：一视同仁地过滤（选定）。** `scope` 是对"调用方想看见哪一域"的陈述，位于判定与溯源**之下**的一层视图裁剪。
  锚点在被排除域里，答案就是"一方代码里没有它的落点"，诚实且可解释。

选 B 的代价必须写在脸上，所以**新开一节登记，不回改 §3.2.1 原文**：

> **§2.5.1 偏差登记（2026-12-18，本片）**
> `spec-agent-protocol-extensions.md` §3.2.1 表格首行"anchor：恒保留，不做任何判定"在
> **携带 `scope:"first"` 的请求上不成立**。该行的完整口径是"恒保留 **于未做请求侧域过滤的结果集**"。
> `basis` 的取值本身不变，变的只是"是否出现在响应里"。客户端若把"锚点必定在结果里"当不变量，
> 须改为先看请求是否带 `scope`。

由此得出一条**必须进用例**的推论：`scope:"first"` 锚在依赖域符号上时结果可以是**空数组**
（不是 `null`）。`members` 侧已有同型的空值口径（`members:[]` 而非 `null`，§5.2 M3），
本片继承它：`references()` 返回 `nil` slice 时 JSON 是 `null`——
**这是本片要修的一处不一致**：加了过滤位之后，"没有结果"与"结果被筛空"在标准面上本就无法区分，
至少要保证形状稳定为 `[]`。但注意，`Location[]` 的 `nil` vs `[]` 改动会让既有断言面
（`wireLocs` 解析后 `make(...,0,len)`，[wire_regress_test.go:368-383](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L368)）
无感，而**线 harness 之外的真实客户端**没见过这条改动 ⇒ 列为待办但**不进本片**，理由见 §4 第 3 条。

### 2.6 明确钉住的入口清单（本片唯一的"接受 `scope`"位点）

| 方法 | 读 `_phpls.scope` 吗 | 落点 |
|---|---|---|
| `textDocument/references` | **读** | [handlers.go:120](file://~/Go/phpls-go/internal/lsp/handlers.go#L120) `refParams` → `references()` |
| `textDocument/rename` | **绝不读** | `RenameParams`（[types.go:252-258](file://~/Go/phpls-go/internal/lsp/types.go#L252)）不加字段，`collectRefs` 签名不收 `*reqFilter` |
| `textDocument/documentHighlight` | **绝不读** | `docPosParams`（[extras.go:31-36](file://~/Go/phpls-go/internal/lsp/extras.go#L31)）不加字段 |
| `textDocument/definition` / `typeDefinition` / `implementation` | **不读**（也不该：它们不过 `collectRefs`，§3.2 登记项 3） | 各自 params 结构不加字段 |
| `workspace/symbol` | **不读** | NB parity 面（§2 红线 2） |
| `$/phpls/members` | 已有自己的 `scope`（自定义入参，非 `_phpls` 包裹） | [members.go:27](file://~/Go/phpls-go/internal/lsp/members.go#L27) |

"其他标准请求以后要不要也支持 scope"的答案是**按出口单独批准**，不给一张通用表。
理由：§7 风险 1 说的就是这个口子一旦开，标准入口会长成私有 DSL；
每加一个出口都要有它自己的调用方证据，不是"反正结构能复用"。

## 3. 能力通告

`capabilities.experimental.phpls` 已经存在（[server.go:166-173](file://~/Go/phpls-go/internal/lsp/server.go#L166)），
里面有 `refsBasis:true` / `hoverTrace:true`。本片加一个键：

```go
"requestScope": true   // references params 认 _phpls.scope
```

**语义边界照抄 §3.2.4 落地状态那段已经收窄过的口径**：这个键只表示"服务端会读这个键"，
不构成任何客户端兼容性承诺；本机无 VS Code、`extension/node_modules` 未装
（§3.2.4 已取不到证据，本片同样取不到），所以**人工补验没做完之前不得对外引用**。

## 4. 明确不做

1. **不做 `scope` 之外的任何请求侧键**：`kind` / `host` / `limit` / `orderBy` 一律走 §3.1 自定义出口。
   §3.3 原话"第一版只在 references 上支持 `scope`，其余一律走 §3.1"，本片逐字执行。
2. **不做逐响应归因**（"本次筛掉了 K 条"写不进标准响应）：`Location[]` 是无信封的数组，
   LSP 3.17 没给 references 结果留 `data` 位；自定义 `_phpls` 挂到"已经不存在的条目"上在物理上做不到。
   ⇒ 这条**测不到**，登记为不可断言，不给它写一条永远绿的弱断言冒充钉住。
3. **不改 `references()` 空结果的 `null`/`[]` 形状**（§2.5 末段那条不一致留着）：
   它会影响**所有**标准客户端对空引用的读法，风险面远大于本片，且没有 agent 侧的真实需求证据。
   要动它应当与 §3.2.4 的编辑器人工补验同批。
4. **不动 `isDependencyURI` 的名单**，也不修 §1.5 登记的"索引侧/查询侧名单分叉"。
5. **不动判定、不动预算常量**（[typed_refs.go:19-28](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L19)）。
   过滤在判定之后，被筛掉的条数不计入 `TypedRefDropped`（那个数说的是"类型判掉的"，两回事，混了会污染既有归因）。

## 5. 验收（先红后绿）

### 5.1 前置：harness 改动是用例能成立的条件

两套 harness 今天都**无法给标准请求发额外键**：

- 内部：`runRequest` 对 `references` 直接调 `s.references(uri, off)`（[regress_dispatch_test.go:35-38](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L35)），
  绕过 `onReferences` ⇒ 入参结构压根没被执行。
- 线：`wireParams` 的 `references` 分支手工拼三个键（[wire_regress_test.go:186-191](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L186)），
  `c.Params` 只在 `request=="members"` 时被透传（[wire_regress_test.go:171-176](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L171)、
  [regress_test.go:38](file://~/Go/phpls-go/internal/lsp/regress_test.go#L38) 注释即"仅 request=\"members\""）。

所以本片要：

1. `cCase.Params` 的语义从"仅 members"放宽为"members / references / rename 的**整包 params 覆盖**"。
   线侧：`references`/`rename` 分支在 `len(c.Params)>0` 时改为在拼好的 map 上并键，而不是丢弃。
   内部侧：`runRequest` 的 `references` 分支改走 `s.onReferences(params)` 而不是 `s.references(uri, off)`，
   让**入参解析这条真实路径**进入内部断言面（否则内部绿、线上红的老坑重演，见
   [wire_regress_test.go:19-22](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L19) 记的那次事故）。
2. 新 fixture `testdata/fixtures/vendor/memberscopedep.php`：一个**依赖域里的调用点**，
   成员名用全新的 `mdScopeProbe`——沿用 [memberdisc.php:4](file://~/Go/phpls-go/testdata/fixtures/memberdisc.php#L4)
   立下的规矩（"成员名与所有既有 fixture 全不重名，避免污染其它用例的整词面"）。
   配套 `testdata/fixtures/memberscope.php` 放一方声明 + 一方调用点各一。
   **落地校准（2026-12-18）**：vendor 副本改名 `memberscopedep.php`（原稿写 `vendor/memberscope.php`）——
   harness 的 `baseOf` 只取 basename，两个同名文件会让 `forbiddenBasename` 与 `basenames`
   无法区分一方副本与依赖域副本，§5.2 第二行的断言面直接失效。
   vendor 文件被两套 harness 一起载入（`fixtureFiles` 已含 `vendor/*.php`，
   [regress_test.go:43-45](file://~/Go/phpls-go/internal/lsp/regress_test.go#L43)），无需再改载入逻辑。
   新类名不得与既有 36 个 fixture 的类名重名：三条 `workspaceSymbol` 用例只断 `contains`/`basenames`、
   无 `exactCount`（已核对），所以新增类不会让旧例变色。

### 5.2 用例清单（4 条，内部 + 线**同时**进）

| 用例 id | 断言 | 为什么能翻红 |
|---|---|---|
| `refs-scope-all-baseline` | 锚在一方 `mdScopeProbe` 声明行，**不带** `_phpls`：`exactCount=3`，`anyLineContains` 含 vendor 那行的原文 | 它是下一条的对照面。任何"顺手让默认也过滤"的改动先把它打红 |
| `refs-scope-first-drops-dependency` | 同一锚点 + `params:{"_phpls":{"scope":"first"}}`：`exactCount=2` 且 `notContains:["mdScopeProbe(9)"]`（vendor 调用点原文）、`forbiddenBasename:["memberscopedep.php"]` | 未实现过滤 ⇒ `exactCount` 3≠2 直接红；过滤放错层（放进 `collectRefsIn`）⇒ rename 用例连锁红 |
| `refs-scope-unknown-value-ignored` | `params:{"_phpls":{"scope":"First"}}`（大写 F）一次查询：结果与 baseline **逐字相同**（`exactCount=3`、含 vendor 行）。**落地校准（2026-12-18）**：原稿要求 `"First"` 与 `"dep"` 两次查询——一条 cases.json 用例只能发一个请求，harness 无一请求多拍面；`"dep"`（及 `" first"` 不 trim 半边）挪进 §5.3 的 `TestRefScopeFilterSemantics` 作差断言，取值域覆盖不减 | 实现一旦"好心"做大小写归一或加别名，这条红。这是把 §2.1 三条收窄变成可翻转断言的唯一手段 |
| `rename-ignores-params-scope` | rename 带 `params:{"_phpls":{"scope":"first"}}`：`exactCount=3` 且 `basenames` **包含** vendor 文件 | 有人把过滤塞进 `collectRefs`/`collectRefsIn` ⇒ 这条立刻红。它就是 §1.3 那张表的靶 |

`_phpls` 在 `Location` 上的既有断言面不受扰：过滤只**减少**条目，`fillLocs` 的
`basis=` 后缀（[regress_dispatch_test.go:126-137](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L126)）
不会被新造出来，也不会被改义。既有 `refs-location-has-basis` / `-failopen` / `-wholeword`
三例都不带 `params`，逐字走 nil 分支。

### 5.3 unit 断言（不进 cases.json）

- `TestRefScopeFilterSemantics`：直接调 `onReferences` 缺键 / `""` / `"first"` 三种入参，
  断 `refsScopeFiltered` 每次 +1、`refsScopeUnknown` 只在未知取值时 +1。
  选 unit 而非 cases.json 的理由：计数器是进程累计，**没有"调用前"这一帧可断**，
  塞进子串断言面只会得到一条恒绿断言。
  **落地校准（2026-12-18）**：实际档位＝缺键 / `""` / `"first"` / 未知取值 ×（`"First"`、`"dep"`、`" first"`），
  用"前后作差"断 filtered 只在 `first` 档 +1、unknown 只在非空非 first 档 +1（`""` 不是未知取值，§2.4 口径）。
  另钉 vendor 位点 + `scope:"first"` 不报错、响应内无依赖域条目——但**不断整体为空**（§7 风险 3：
  "锚点被筛空"依赖的 fixture 形状不在这里自证）。`""` 档不计 unknown 这条也钉死，防"非空判定"漂成"非 nil 判定"。
- `TestRefFilterNilZeroCost`：`reqFilter==nil` 时 `wantFirst()` 为 false，且 `references()` 走的分支不新增分配。
  **落地校准**："不新增分配"无法在共享热路径上断绝对分配数（session/locs 本就大量分配），
  实际钉的是：nil/空结构体/全部已知别名形状取值全为 false，且缺键请求与 `references(uri, off, nil)` 同形同数。

### 5.4 基线预测

对 **193 例 / `REGRESSION pass=192 xfail=1` / `WIRE pass=189 asserted=190`** 这个快照声明
（`testdata/cases.json` 实测 193 条；线侧 190 = 193 − semanticTokens 2 − documentHighlight 1，
那两种 request 在 `wireMethod` 里返回不支持，[wire_regress_test.go:161-166](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L161)）。
**本片落地期间另一票（切片 6 `spec-anchor-ast-gate`）正在改同一批文件，基线可能已被抬高；下列数字只对上面这个快照负责。**

- 新增用例：**4 条**（全进两套 harness）⇒ `total=197`
- `REGRESSION: pass=196 fail=0 xfail=1 xpass=0 total=197`
- `WIRE: pass=193 fail=0 xfail=1 xpass=0 asserted=194 totalCases=197`
- xfail 仍是对齐 NB 的 unclosed `#[`，**不得"修好"**（§4 既有契约）
- 旧例变色数必须是 **0**。任何一条旧 references 例变色，说明 `Params` 放宽把别的用例的 params 也激活了，
  回头改 harness 而不是改用例（同 §4「新增溯源字段不扰既有基线」那条的处理方式）。

**落地校准（2026-12-18，本片实际基线）**：上文数字对的是 193 例快照；本片开工时切片 6 与 table 出口
已把基线抬到 **199 例 / `REGRESSION pass=198 xfail=1` / `WIRE pass=195 asserted=196`**（开工前实测复现）。
+4 后落在：
- `REGRESSION: pass=202 fail=0 xfail=1 xpass=0 todo=0 total=203`
- `WIRE: pass=199 fail=0 xfail=1 xpass=0 asserted=200 totalCases=203`
- 内部 harness 改走 `onReferences` 后 **旧 references 例零变色**（198→198、195→195 中间态实测），
  证明 ByteToPos→PosToByte 位点回环与线 harness 同形，未把任何旧例的 params 误激活。

## 6. 负控（变异 + 预期翻红的靶）

| # | 变异 | 预期翻红 |
|---|---|---|
| F1 | 删掉 `references()` 里的过滤分支 | `refs-scope-first-drops-dependency` 红；其余三条绿（证明只有它锁"过滤发生了"） |
| F2 | 过滤位上移到 `collectRefsIn` 的 typed 出口（而不是装配循环） | `rename-ignores-params-scope` **仍绿**（rename 不传 filter）⇒ 说明 F2 抓不住；这条登记为**等价面**，靠 F3 抓层位 |
| F3 | 把过滤塞进 `collectRefs` 薄壳（真把 rename 殃及） | `rename-ignores-params-scope` 红（`basenames` 少了 vendor）、`refs-scope-*` 全绿 ⇒ 这正是该靶存在的意义 |
| F4 | `wantFirst()` 改成 `f.Scope != ""`（任何非空值都收窄） | `refs-scope-unknown-value-ignored` 红 |
| F5 | `wantFirst()` 加 `ToLower`/`TrimSpace` | 同上，红 |
| F6 | 把 `refsScopeFiltered` 累加挪到 `continue` 之后 | unit `TestRefScopeFilterSemantics` 红；cases.json 全绿 ⇒ **如实登记**：这条在子串断言面上测不到，只有 unit 能抓 |
| F7 | 豁免锚点（改成 §2.5 的方案 A） | 无既有断言能抓（本片锚点在 vendor 的场景**故意不做成 cases.json 例**，见 §7 风险 3）⇒ 登记为"口径变更靠 spec 文字守，不靠断言"。**落地校准（实测 2026-12-18）**：cases 确实双 harness 全绿（该结论成立）；但 §5.3 校准档新增的 unit 断言"vendor 位点 + scope=first 响应内无依赖域条目"会红——方案 A 会保留 vendor 锚点自身。⇒ F7 **不是**纯等价变异，口径由 spec 文字 + unit 半边共同守 |

F2/F6/F7 三条的结论本身就是内容：**不是每条设计都能找到能翻红的靶，找到了才算钉住，找不到就写明白。**
这条习惯沿 §5.2 V5a/V5b 的处理（`spec-agent-protocol-extensions.md` 里那条等价变异的登记）。

## 7. 风险

1. **口子开在标准入口上**：一旦有人给 `reqFilter` 加第二个字段，§2.6 那张表就得重写。
   控制方式＝本片 `reqFilter` 只有一个字段、取值域只有一个成员，
   且 §4 第 1 条把"其余走 §3.1"写成硬约束。新增字段要另立 spec 并自带调用方证据。
2. **静默忽略让拼错变成隐式行为差异**：`"First"` 与 `"first"` 给出不同结果面，agent 无从分辨。
   `refsScopeUnknown` 只能进程级看见。这条是"报错 vs 忽略"权衡里**明确被接受**的代价（§2.4），
   不是遗漏；真出问题时的正确解法是加**逐响应**信号位，而那需要一个自定义出口——回到 §3.1，不是回到 §3.3。
3. **锚点被筛掉会让部分客户端困惑**（§2.5.1）。本片不给它写断言，
   因为它同时依赖 typed 过滤路径的 anchor 记账位置（只对成员位点成立，§3.2.1 落地校准第 2 条），
   fixture 规模下断出来的很可能是"恰好绿"而不是"钉住了"。**宁可不写，也不写一条自证的断言。**
4. **依赖域名单与索引侧不一致（§1.5）**：真实语料里 vendor 没被索引时，本特性在 legacy-cms 上几乎不改变任何结果。
   收益面要等"vendor 进索引"这件事定了才谈得上。本片只保证机制正确 + 断言用 fixture 侧的 vendor 目录验到。
