# spec：调用侧锚点的 AST 闸门（闭合文档的 typed refs）

- 日期：2026-12-18
- 上游：`docs/spec-typed-member-refs.md` §3.3（接收者类型过滤）、`docs/spec-agent-protocol-extensions.md` §3.2.1（basis 判据）与 §5.3 第 3 条（本片症状的原始取证）。
- 状态登记处：roadmap §934 与 protocol-extensions §5.3 都写了"另开一片、自带新例、本轮不动"。本文就是那一片。
- 改动面：`internal/lsp/typed_refs.go`（`memberHost` 的闸门 + 锚点视图 `anchorDocFor`）、`internal/lsp/handlers.go`（调用点传参，仅 1 行）、新增 `internal/lsp/anchor_ast_test.go`（6 例）、本文。**不动索引、不动 `internal/semantic`、不动 `internal/parser`、不动 `internal/lsp/members.go`、不动 `testdata/cases.json` 与任何 fixture**（§5.1 说明为何加例也无效）。
- 性质：**判定变更**（同一查询的取舍结果会变），不是记账变更。因此 §4 基线"逐字不动"的要求在此片放宽为"**旧例不得变色**；若变色，逐条上报并停下重判，禁止改用例让它变绿"。

---

## 1. 症状（两条实测，同一查询、同一语料）

语料 `~/PHP/legacy-cms-repo/legacy-cms`（8382 文件 / 101195 索引条目 / 71120 词桶 / 1704919 postings，**全程只读**）。
锚点 `admin/Controller/LegacyDeptController.php`，0 基 `line=73 char=33`，词 `pagingQuery`，位于调用侧 `$model->pagingQuery(...)` 的成员名上。
命令文件 `/tmp/q_closed.json`、`/tmp/q_open.json`，计数脚本 `/tmp/count_basis.py`，原始输出 `/tmp/base_closed.out`、`/tmp/base_open.out`。

| 前置 | hits | basis 分布 | `typedRefQueries` | `typedRefDropped` | 延迟 |
|---|---|---|---|---|---|
| 未 `didOpen`（纯扫描态） | **205** | 205 × `whole-word` | **0** | 0 | 0 ms |
| 已 `didOpen` | **9** | typed 4 / fail-open 3 / family 1 / anchor 1 | 1 | 196 | 294 ms |

修复前在本机逐字复现（`/tmp/phpls-base-probe` = 改前 HEAD 构建）：

```
## refs-paging-closed count= 205 {'whole-word': 205} ms= 0
## stats-b {'typedRefQueries': 0, 'typedRefDropped': 0, 'refSessionsOutstanding': 0, 'docs': 8382, 'openDocs': 0, 'terms': 71120, 'postings': 1704919, 'srcBytes': 43107482}
## refs-paging-open count= 9 {'fail-open': 3, 'typed': 4, 'anchor': 1, 'family': 1} ms= 294
```

两个关键读法：

1. `typedRefQueries=0` ⇒ 过滤器**一次都没跑**，不是"跑了但没判掉"。所以这不是精度问题，是**通路没进去**。
2. 205 × `whole-word` 的记账是**诚实的**（§3.2.1 口径 (c)：压根没进类型过滤），没有把词面谎报成 typed。
   但 agent 不调 `didOpen` 就永远只能拿到这张词面 ⇒ **桥可用性缺口**，与 §3.1 那条"成员不可发现"同一量级。

**声明锚不受影响**（对照证据）：`app/insurance/Logic/AgencyLogic.php:639:20`（`function pagingQuery` 的声明名）在纯扫描态就返回带 anchor/typed/fail-open 的结果集（protocol-extensions §5.3 第 2 条：词面 212 → 留下 3，`typedRefQueries=1 / typedRefDropped=209`）。

## 2. 根因（代码级，含行号）

闸门在**改前** [internal/lsp/typed_refs.go:68-71](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L68)（落地后同函数在 [:73-90](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L73)，下文行号均为落地后）：

```go
if _, _, ok := semantic.LeftSep(d.src, nameStart); ok {   // 左侧是 -> / ?-> / ::
    if d.f == nil {
        return nil, false                                  // ← 闸门：没有 AST 就一口咬定"不是成员位点"
    }
    ...
}
return s.declaredMemberHost(d.fi, off, word)               // ← 闭合文档根本走不到这里的兜底
```

链路后果（[internal/lsp/handlers.go:93-105](file://~/Go/phpls-go/internal/lsp/handlers.go#L93)）：`memberHost` 返回 `ok=false` ⇒ 不进 `typedMemberRefsIn` ⇒ 落到 `for u, runs := range s.ws.RunsOf(word)` 的整词面旁路 ⇒ 每个落点被 `rs.markFile(..., basisWholeWord)` 打标。205 就是这么来的。

三条判据把根因钉死在这一个 `if` 上，排除其它嫌疑：

- **不是"接收者解不出类型"**：`didOpen` 后同位点的 `receiver` 稳定给出 `Acme\Insurance\Model\SettlementAgencyBill`，`ReceiverClass` 解得出来（`/tmp/base_open.out` 里四条 `basis=typed` 全带该限定名）。
- **不是位点闸门误杀**：惰性闸门与关键字闸门都没计数（`keywordRefRejects=0`），且同位点 hover 在扫描态正常出卡片。
- **不是预算回退**：`typedRefSkipped=0`，且真跑起来时 `typedRefDropped` 从 0 变成 196。

同一文件内的**不对称**：候选侧早就给闭合文档临时解析了 ——
[candDocFor](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L285) 对 `d.f == nil` 的文档 `parser.Parse(cd.src)` 并置 `cd.owned = true`（:297），由 [(*candDoc).release()](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L277) 关掉。
只有锚点侧拒绝这么做。所以本片不是发明新机制，而是**让锚点侧复用候选侧那一条已验证过的通路**。


## 3. 设计

### 3.1 锚点视图借用 `candDocFor`

`memberHost` 增加 `(rs *refSession, uri string)` 两个参数（它有且只有一个调用点 [handlers.go:93](file://~/Go/phpls-go/internal/lsp/handlers.go#L93)），闸门改为（落地形态 [:73-90](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L73)）：

```go
if _, _, ok := semantic.LeftSep(d.src, nameStart); ok {
    f := d.f
    if f == nil {
        cd := s.anchorDocFor(rs, uri) // 扫描态：临时解析，视图挂 rs.cache，由 rs.close() 释放
        if cd == nil || cd.pf == nil {
            return nil, false // 与改前同形的失败出口：拿不到树就不判定，不猜、也不退到声明侧
        }
        f = cd.pf
    }
    cls, ok := semantic.ReceiverClass(d.fi, s.ws, f, d.src, off)
    ...
}
return s.declaredMemberHost(d.fi, off, word)
```

`anchorDocFor` 就是"命中 `rs.cache` 就用，否则 `candDocFor(uri)` 并存进去"，不含第二套解析逻辑。

三条刻意保持不变的地方：

1. **打开态一个字节不变**：`d.f != nil` 时短路，不进新分支。这保证 193 例基线（全部跑在打开态 fixture 上）结构上不可能变色。
2. **失败出口不改成 `declaredMemberHost` 兜底**：临时解析失败仍 `return nil, false`。把 `nil,false` 换成声明侧兜底是**第二次判定变更**，本片不做（§6 负控 N6 实测**等价变异**，已登记）。
3. **`src` 仍用 `d.src`，不用 `cd.src`**：`off` / `nameStart` 是 `collectRefsIn` 按 `d.src` 算出来的（[handlers.go:45](file://~/Go/phpls-go/internal/lsp/handlers.go#L45)），坐标系必须一致。二者在 keep 模式下是**同一个切片**（`docBytes` 优先返回 `d.src`，[scan.go:200](file://~/Go/phpls-go/internal/lsp/scan.go#L200)），不会分叉；evict 模式走不到这里（§7 第 1 条）。

### 3.2 生命周期与释放

- 视图是普通 `*candDoc`，`owned=true`，挂在**请求级** `rs.cache[anchorURI]` 上（`anchorDocFor` [:96-106](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L96)）。
- 释放点只有一个：[(*refSession).close()](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L150) 里既有的 `for _, cd := range rs.cache { cd.release() }` 排空循环（[:156-158](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L156)）。**不新增释放代码**，因此不存在"新加一条忘 close 的路径"。
- `references` 的 `defer rs.close()`（[handlers.go:137](file://~/Go/phpls-go/internal/lsp/handlers.go#L137)）与 `collectRefs` 薄壳的 `defer rs.close()`（[:34](file://~/Go/phpls-go/internal/lsp/handlers.go#L34)）覆盖全部出口，含 `memberHost` 内部的早退。
- 复用红利：锚点文件同时是候选文件，`classifyCandidateRef` 从 `rs.cache` 取到同一条视图，**一次请求内锚点文件最多被临时解析一棵树**（原候选侧那棵也省了）。这条"最多一次"没有表计可断言（§7 第 3 条）。

### 3.3 为什么这不违反只读铁律

§4 铁律禁的是三件事，逐条对照：

| 禁令 | 本片 | 证据 |
|---|---|---|
| 不得 `s.ensureDoc(uri)` | 未调用。走的是 `candDocFor`，它只读 `s.docs[uri]`，未命中即返回 nil | 负控 N2（改成 `ensureDoc` 后 `stats.docs` 会动）+ 单测断言 docs 规模不变 |
| 不得写 `s.docs[uri]` / 回填 AST | `d.f`、`d.src`、`d.mapper`、`d.open` 四个字段一个都不写；AST 只活在 `rs.cache` 里 | `TestAnchorClosedNoASTBackfill`：查询后逐文档断言 `d.f == nil` |
| 不得追加 postings / 改索引 | 不碰 `ws.IndexRefs` / `ws.AddFile` / `RemoveFile` | 同测试断言 `terms` / `postings` / `srcBytes` / `openDocs` 前后逐字相等 |

一句话：**临时解析的树从生到死都不越出一次请求的栈与 `rs.cache`**，与候选侧完全同构。

## 4. 必须守住的既有契约

| 契约 | 守住方式 |
|---|---|
| 打开态判定逐字不变 | 新分支在 `d.f == nil` 之后才可达；193 例基线全在打开态 |
| 一份索引三条出口 | 仍只有 `collectRefsIn` 一条判定路径；rename / documentHighlight 自动同步受益（它们走 `collectRefs` 薄壳，闭合文档同样从整词面进入过滤）。**这条是行为变更，不只是 references**：闭合文档的 rename 预览范围会收窄到族内。刻意不做二次分叉，因为 §4 上游明确要求"不得给 agent 单开一套判定" |
| 判定变更须可观测 | `typedRefQueries` / `typedRefDropped` 自然增长即信号；不新增字段 |
| `refSessionsOutstanding` 请求后归 0 | 视图挂在既有 `rs.cache`，`close()` 排空；语料跑完复查水位=0（§8.3），N7 证明该水位真能翻红 |
| 不改任何既有用例来让它变绿 | §5.2 变色表若出现即逐条上报，不动 `cases.json` 旧条目 |

## 5. 验收

### 5.1 新用例

两套 harness **结构上无法**表达闭合锚点：`fixtureServer` 对每个 fixture 调 `OpenDocument`（[regress_test.go:62](file://~/Go/phpls-go/internal/lsp/regress_test.go#L62)），线 harness 对每个 fixture 发 `textDocument/didOpen`（[wire_regress_test.go:38-49](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L38)）。
`fixtureFiles` 只收 `*.php` 与 `vendor/*.php`，闭合态文件既进不了 `texts`（`c.File` 查不到 ⇒ 用例记为 `todo`，连定位都算不出来），也没人给它建 `fi`。
⇒ **本片不新增 `testdata/cases.json` 用例**（加了也只是重复打开态断言，属"恒真断言冒充闭合态覆盖"，项目明令禁止）。闭合态全部由新文件 `internal/lsp/anchor_ast_test.go` 钉住，其中第一条走真 JSON-RPC 线：

| 用例 | 断言 | 钉的是哪半边 |
|---|---|---|
| `TestAnchorClosedCallSiteOverWire` | 临时目录里放一份调用点 fixture，`initialize`+`initialized`（扫描，**不发 didOpen**）后发 `textDocument/references`：结果**必须**含 `basis=anchor`、`basis=typed`、`basis=family`，且 `notContains basis=whole-word`；同位点再补一次 `didOpen` 走打开态，两次分布逐字相同 | 主症状（闭合文档进了过滤器）+ 打开/闭合判定一致性 |
| `TestAnchorClosedNoASTBackfill` | 查询前后 `$/phpls/stats` 的 `docs`/`openDocs`/`terms`/`postings`/`srcBytes` 逐字相等；查询后每个扫描文档 `d.f == nil && !d.open`；`refSessionsOutstanding == 0` | §3.3 只读铁律三条 + 释放 |
| `TestAnchorClosedSessionReleases` | 自开 `rs` 调 `memberHost`（闭合文档）⇒ `rs.cache[anchorURI].owned && pf != nil`；`rs.close()` 后 `pf == nil` 且 cache 清空 | §3.2 生命周期（早退路径也要过一遍：锚点词解不出接收者时同样已入缓存并被释放） |
| `TestAnchorClosedDeclarationUnchanged` | 同一闭合文档的**声明**锚（`function mdProbeMember`）修复前后都是 anchor/typed/family/fail-open 且不含 whole-word；整词命中数被削到族内 | 钉住"声明侧本来就好使，本片没把它改坏" |
| `TestAnchorClosedSiblingDropped` | 闭合文档里兄弟类 `$o->mdProbeMember(...)` 的落点**必须缺席**（改前它作为 whole-word 在场） | 证明闸门打开的是**取舍**，不只是记账 |
| `TestAnchorBorrowedASTNotClosed` | 对打开态的 `attrunclosed.php` 直接调 `candDocFor` ⇒ `owned` 必须为 false、`release()` 必须是 no-op、语法诊断条数不变；随后再跑一次 `references`，诊断仍不变 | 钉"只关自己临时解析的那棵树"（§6 N5 唯一的表计） |

`TestAnchorClosedCallSiteOverWire` 的 fixture 用测试内联 PHP 写到 `t.TempDir()`，索引缓存经 `PHPLS_USERDIR=t.TempDir()` 隔离（沿用 [cache_test.go:12](file://~/Go/phpls-go/internal/lsp/cache_test.go#L12) 的 `writeScanServer` 口径），**不往 `testdata/` 落任何文件**。

### 5.2 基线

`go test ./internal/lsp -run 'TestRegressionCases|TestRegressionOverWire' -count=1 -v`
改前实测基线（`/tmp/baseline_harness.txt`）：

```
REGRESSION: pass=192 fail=0 xfail=1 xpass=0 todo=0 total=193
WIRE: pass=189 fail=0 xfail=1 xpass=0 asserted=190 totalCases=193
```

本片 `total` 必须仍是 193（§5.1 不加 `cases.json` 用例）。任何旧 case id 变色都要按 id 上报并停下重判。

## 6. 负控（必须能让 §5.1 翻红，否则那条断言不算数）

每条给出**被改坏的源行（落地后行号）**与实测翻红结果。跑手 `/tmp/negctl_run.py`（还原副本 `/tmp/pristine`，全程不碰 git），
每条原始输出 `/tmp/negctl/*.txt`（红色用例名）与 `/tmp/negctl2/*.txt`（含断言消息），汇总 `/tmp/negctl2/summary.txt`。

| # | 变异（改哪里） | 实测翻红 |
|---|---|---|
| N1 | [:75-82](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L75) 恢复 `if d.f == nil { return nil, false }`（回退本修复） | `CallSiteOverWire`、`SiblingDropped`、`NoASTBackfill`、`SessionReleases` **四条红**；同期 193 例 harness 仍是 `192/189 全绿` ⇒ 硬证明基线看不见闭合锚点 |
| N2 | [:81](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L81) 后加 `d.f = cd.pf; cd.owned = false`（回填 AST 进文档态） | `NoASTBackfill`（`d.f != nil`）、`SessionReleases` |
| N3 | [:156-158](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L156) 删掉 `close()` 的 `cd.release()` 排空循环 | `SessionReleases`（close 后 `pf != nil`） |
| N4 | [:297](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L297) `cd.pf, cd.owned = pf, true` → `owned=false` | `SessionReleases`（临时树永不归还） |
| N5 | [:291-293](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L291) 把打开态借用也标 `owned=true` | **首跑无鉴别力**：`TestAnchor` 全绿 + harness 仍 `192/189`。原因见下方"表计为何瞎"。补 `TestAnchorBorrowedASTNotClosed` 后翻红 |
| N6 | [:79](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L79) 失败出口 `return nil, false` → `return s.declaredMemberHost(d.fi, off, word)` | **无鉴别力（等价变异）**，见下 |
| N7 | [handlers.go:93](file://~/Go/phpls-go/internal/lsp/handlers.go#L93) 传 `s.newRefSession()` 而非请求的 `rs`（视图永不排空） | `CallSiteOverWire`、`NoASTBackfill` **两条红**（比预期强：`refSessionsOutstanding` 水位就是这条的表计） |
| N7b | [:77](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L77) 改走自开自闭的一次性 session（`tmpp := s.newRefSession(); anchorDocFor(tmpp,...); tmpp.close()`） | `CallSiteOverWire`、`SiblingDropped`、`NoASTBackfill`、`SessionReleases` 四条红（视图在请求结束前就被释放 ⇒ 判定失效退回整词面） |

**N5 的表计为何瞎**：`(*parser.File).Close()` 只置 `tree=nil; src=nil`（[parse.go:36-47](file://~/Go/phpls-go/internal/parser/parse.go#L36)），
而 `FileIndex` 的 `Decls`/`Members` 是建索引时拷出来的 Go 侧副本，`FileIndex` 也另有 `src`。所以关掉一棵**借来的**常驻树之后：
`ReceiverClass`、`declaredMemberHost`、`LeftSep` 全部照跑，references 结果一字不变；只有 `SyntaxErrors()`/`HasSyntaxError()`
（[parse.go:50-55/82-89](file://~/Go/phpls-go/internal/parser/parse.go#L50) 的 `tree == nil` 早退）会变空。
fixture 里唯一带语法错误的 `attrunclosed.php` 每个标识符只出现一次，而 [typed_refs.go:250-254](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L250)
把锚点自身那条 run 标 `anchor` 后 `continue`，候选侧永远不会对它调 `candDocFor` ⇒ 绕查询构造不出见证。
故 `TestAnchorBorrowedASTNotClosed` 用**白盒**探针（直接 `candDocFor`+`release`，断言 `!owned` 且诊断条数不变）。

**N6 是等价变异（不是漏测）**：`declaredMemberHost` 只在 `fi.Entries` 里找**游标正落在 method/const 名区间内**的宿主
（[:110-130](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L110)）。走到 :79 时游标必在 `$x->word(` 的成员名上，
而调用点不属于任何声明的 name range ⇒ 兜底恒返回 `nil,false`，与 `return nil,false` 逐字同果（`/tmp/negctl/N6_declared_fallback.txt` 全绿实证）。
所以这条改动**加不出能翻红的断言**：任何为它写的用例都只能写成恒真。按项目规矩登记为未覆盖，不用恒真断言顶替。
真实风险来自另一半：临时解析失败（`pf==nil`）时兜底会改判成声明侧宿主 —— 那是第二次判定变更，本片刻意不做。

## 7. 已知不做 / 不可测（登记，不糊）

1. **evict 模式下闭合文档的 references 恒空**：`PHPLS_EVICT_SCAN_SRC` 为真时扫描文档 `d.src == nil`，`collectRefsIn` 在 [handlers.go:45](file://~/Go/phpls-go/internal/lsp/handlers.go#L45) 的 `semantic.TokenAt(d.src, off)` 就返回 `nil`（`TokenAt` 对空 src 直接 `ok=false`）。这层缺口比本片闸门更靠前，**本片不修、也不写断言把它钉成契约**（钉了就是把已知缺陷固化）。要修得先决定"位点查询是否允许为闭合文档临时读盘"，属另片。
2. **不新增 stats 字段**：本片的效果由既有的 `typedRefQueries` / `typedRefDropped` 直接可见（0→非 0 就是证据），不加"闭合锚点命中数"这类只能被本 spec 自己消费的计数。
3. **锚点至多解析一棵树**（§3.2）没有表计：`internal/parser` 没有解析计数器，加一个属越界。此条为设计性质而非可断言事实，如实登记。
4. **`family` 与"声明侧同名成员"两支在现有 fixture 上仍不可分**：沿用 [typed_refs.go:334-340](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L334) 的既有登记，本片不重复声明。
5. **性能**：legacy-cms 上闭合锚点 `pagingQuery` 实测 **248 ms**（改前 0 ms 整词面，打开态基线 294 ms）。这是**用延迟换可用性**的有意取舍，不是回归；预算闸门 `maxTypedRef*` 与 `typedRefSkipped` 计数原样生效（`pagingQuery` 词面 205 远小于 2000，不触发；14 锚点压测后 `typedRefSkipped` 仍为 0）。
6. **接收者解不出的调用锚仍是整词面**（本片之外，实测登记）：`admin/Controller/AgencyController.php:722:67`（0 基）的 `$exc->getMessage()`，`catch` 变量解不出类 ⇒ `ReceiverClass` 返回 `ok=false` ⇒ `memberHost` 仍 `nil,false` ⇒ 整词面 2630 条，**改前改后、打开闭合四组完全一致**（`/tmp/after_stress.out` 的 `closed-10-getMessage`）。这不是本片造成的退化，也不是本片能修的：修它要动接收者推断（`internal/semantic`），越界。14 锚点压测里它是**唯一非空却没进过滤器**的锚（`typedRefQueries` 未因它增长），其余 11 个非空锚全部进过滤器、`basis=whole-word` 归零（§8.3）。
7. **注释里的成员名不构成锚**：压测的 `closed-01-error`（`// $model->error(...)`）与 `closed-08-rollback` 改前改后都是 0 命中 —— 位点落在注释里，`TokenAt`/`LeftSep` 判不出成员位点。属既有正确行为，本片不碰。
8. **`TestAnchorClosedSessionReleases` 的两条子例只钉生命周期，不钉取舍**：它断言 `owned`/`pf`/水位，不断言 basis。取舍由 `CallSiteOverWire`/`SiblingDropped` 负责。分工写明白，免得后续误把它当判定用例加强。

## 8. 落地实测

### 8.1 编译与单测

`export PATH=$HOME/.local/go/bin:$PATH`

- `go build ./... && go vet ./...`：通过；`gofmt -l internal cmd`：空输出。
- `go test ./... -count=1`：全 `ok`（无 FAIL）。原始输出 `/tmp/after_fulltest.txt`。
- 新增 6 条 anchor 用例（`/tmp/anchor_tests_after.txt`）：`TestAnchorClosedCallSiteOverWire`、`TestAnchorClosedSiblingDropped`、`TestAnchorClosedNoASTBackfill`、`TestAnchorClosedSessionReleases`（2 子例）、`TestAnchorBorrowedASTNotClosed`、`TestAnchorClosedDeclarationUnchanged` 全绿。

### 8.2 193 例基线：零变色

| | 改前（`/tmp/baseline_harness.txt`） | 改后（`/tmp/after_harness.txt`） |
|---|---|---|
| `REGRESSION` | pass=192 fail=0 xfail=1 xpass=0 todo=0 **total=193** | pass=192 fail=0 xfail=1 xpass=0 todo=0 **total=193** |
| `WIRE` | pass=189 fail=0 xfail=1 xpass=0 asserted=190 totalCases=193 | pass=189 fail=0 xfail=1 xpass=0 asserted=190 totalCases=193 |

逐字相同 ⇒ **没有任何旧例变色**（连 xfail/xpass/todo 集合都没动）。§5.1 的结构性论证由此闭环：两套 harness 恒打开 fixture，闭合锚点根本进不了它们的表达能力，这也是 N1 回退本修复后 harness 仍 192/189 的原因。
`testdata/cases.json` 本片**未修改**（193 例）。

### 8.3 legacy-cms 主症状与 14 锚点压测（全程只读）

主锚点 `admin/Controller/LegacyDeptController.php:73:33` / `pagingQuery`：

| 前置 | hits | basis 分布 | `typedRefQueries` | `typedRefDropped` | ms |
|---|---|---|---|---|---|
| 改前 · 闭合 | 205 | 205 × whole-word | 0 | 0 | 0 |
| **改后 · 闭合** | **9** | typed 4 / fail-open 3 / family 1 / anchor 1 | 1 | 196 | 248 |
| 改前 · didOpen | 9 | typed 4 / fail-open 3 / family 1 / anchor 1 | 1 | 196 | 294 |

闭合后的 9 条落点（uri+range）与改前打开态那 9 条**逐字节同集**，`receiver` 均为 `Acme\Insurance\Model\SettlementAgencyBill`。证据 `/tmp/base_closed.out`、`/tmp/base_open.out`、`/tmp/after_closed.out`。

14 个真实调用锚（`/tmp/base_stress_closed.out` vs `/tmp/after_stress.out`，另 `*_open` 两份为打开态对照）：

- 整词面命中总数 **3635 → 2718**；剔掉 §7 第 6 条那张不可解的 `getMessage`（2630，改前改后一字不动）后 **1005 → 88**。
- 逐锚（改前闭合 → 改后闭合 / 改后打开，均为 hits 数）：
  `02-success` 616→30/30、`03-preview` 7→3/3、`04-ajaxReturn` 231→23/23、`05-submit` 17→2/2、`07-authCheck` 31→5/5、`09-initDept` 83→5/5 —— 六个数字上收窄；
  `06-submitOne` 2→2、`11-invoiceApplyDetail` 6→6、`12-canGetUrl` 5→5、`13-canRedFlush` 2→2、`14-invoiceRemarkByInvoice` 5→5 —— **落点数不变但 basis 全部从 whole-word 换成 anchor/typed/family**，即过滤判定确实跑了、词面旁路确实关了；
  `01-error`/`08-rollback` 恒 0（注释位点，§7 第 7 条）；`10-getMessage` 2630→2630（§7 第 6 条）。
- `typedRefQueries 0 → 11`（另 3 个锚为注释位点/整词面 0 命中，无需过滤），`typedRefDropped 0 → 917`，`typedRefSkipped` 恒 0。
- 每个锚 **改后闭合态结果集 == 改前打开态结果集**（14/14），且 **改前打开态 == 改后打开态**（14/14）⇒ 打开态判定零漂移。
- 只读铁律在语料规模成立：查询前后 `docs=8382 / openDocs=0 / terms=71120 / postings=1704919 / srcBytes=43107482` 逐字相等，`refSessionsOutstanding=0`；
  `heapAllocKB` 543669 → 367128（14 次查询后**下降**，`numGC` 25→26）⇒ 临时树确实被归还，没有累积棘轮。

