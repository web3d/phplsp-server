# spec：agent 侧协议扩展出口（成员可发现性 + 判定溯源）

状态：待批准。范围：`internal/lsp` 新增只读出口 + `internal/semantic` 一处链式修复 + `cmd/phpls-probe` 新命令面。
上游：`docs/spec-agent-comprehension-roadmap.md` §15（第三轮转 A）与 §8 的 P3/P4 阶段；
兄弟：`docs/spec-typed-member-refs.md`（本 spec 复用其 §3.3 过滤结果，不重开判定）。

## 0. 一句话结论

第三轮桥独占为 0 的瓶颈是**入口不可达**，不是过滤不准：成员已在索引里（method 62,202 / property 24,705 条），
但 `workspace/symbol` 按 NB parity 只放行类与函数，agent 走不到那条已被证明能打的引用查询。
本 spec 加一条**非标准扩展出口**（自定义 `$/phpls/*` 请求 + 标准响应上的 `_phpls` 附加字段），
把「成员名 → 宿主类 → 类型过滤后的引用」接成一条链，并在响应里带上判定溯源，让 agent 知道哪些结果是 fail-open 留下的。
标准 LSP 面的语义与字段一个字节不改，编辑器（NetBeans / VS Code）看不见扩展就不会被影响。

## 1. 取证（四条独立来源，均可复现）

| # | 事实 | 取证位置 |
|---|---|---|
| 1 | 成员符号**已入索引**，只是出口不放行 | `$/phpls/stats` @ legacy-cms：`symbolEntries=101195`，`byKind={method:62202, property:24705, class:7713, const:5954, function:410, interface:187, trait:24}`；`wsSymbolMatches=14288`＝白名单放行数。条目构造在 [internal/index/file.go:173](file://~/Go/phpls-go/internal/index/file.go#L173)（`Kind:"method", Parent:clsName`） |
| 2 | 出口白名单在 Go 侧是**刻意的 NB parity**，不是漏写 | [internal/lsp/symbols.go:111-112](file://~/Go/phpls-go/internal/lsp/symbols.go#L111) 只收 function/class/interface/trait/enum/const；NB 基线 [PhpLspServer.java:2866-2877](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L2866) `appendSymbolInfo(listClasses,5,60) + appendSymbolInfo(listFunctions,12,60)` |
| 3 | 一旦给定定义位点，类型过滤后的引用**确实把大面压成闭合小集** | legacy-cms 一方代码 `generateQueryParams`：调用 174 处、声明 55 个类（`app/`+`app/`+`Addons/` 全量正则计数）。references：`AgencyLogic.php:640`→4 hits/268ms、`FinanceCommission.php:353`→10/223ms、`Auser/Order.php:656`→6/231ms |
| 4 | 引用面仍有两类残留，性质不同 | `app/insurance/Logic/PolicyLogic.php:2151-2152` 写作 `$policyModel = (new Policy);` + `$where = ($policyModel)->generateQueryParams($params);` —— 变量外的**包裹括号**打断接收者链，**可修**（精确症状见下）；`admin/Controller/InsurerClaimController.php:51` 是 `export($model,$params)` 的**无类型形参** → 按 typed-member-refs §3.3 规则 5 属设计内 fail-open，不在本 spec 修 |

第三轮逐点归因（`testdata/agent/results/2026-12-18-round3/attribution_T1.txt`）：桥独占 **0**、裸独占 2、共漏 4；
桥组三次都没能到达引用面，因为 `workspace/symbol` 查方法名返回空（`makeSn`/`makeCheckSn`/`oneBySn` 实测 0 hits）。

括号缺陷的精确症状（2026-12-18 在 legacy-cms 现测，非推断）：

```
hover      @$policyModel        (PolicyLogic.php:2151) → "$policyModel : Policy 局部变量，类型由赋值推断"   变量侧解得出
definition @generateQueryParams (PolicyLogic.php:2152) → result=null / 967ms                                链式侧整条哑掉
references @AgencyLogic.php:640                        → 4 hits，含 :2152 这条本属 Policy 家族的泄漏
```

同一个类型已知的变量，写成 `$v->m()` 答得出、写成 `($v)->m()` **直接不给答案**。
所以这不只是桥的噪声问题，是标准 LSP 面（definition / completion / hover）在真实老代码形状上的漏答；
NB 基线在该形状上答不答本轮未测，正当性凭 Go 侧这条自洽矛盾立，不靠 parity 主张。

## 2. 扩展的合法性与红线

协议依据（不发明规矩）：

- **`$/` 前缀的方法名是 LSP 基础协议章节（不是 JSON-RPC 2.0 本身）明确保留给协议实现自定义的**，未实现的客户端/服务端可忽略或回 `-32601`。原文见 §3.2.4。本仓库已有先例 `$/phpls/stats`（[internal/lsp/server.go:100](file://~/Go/phpls-go/internal/lsp/server.go#L100)，注释即"只读诊断出口，不进 capabilities"）。
- LSP 3.17 `ServerCapabilities.experimental`（`experimental?: LSPAny`）是官方留给非标准能力的位；本 spec 用它广告扩展出口。
- 响应对象上以 `_` 前缀挂附加属性是生态惯例（`_debug`、`_vscode_*`），但 **3.17 规范里查无「下划线前缀保留给自定义字段」这条原文**：
  整页按 `underscore` / `reserved for custom` / `begin with` / `unknown propert` / `_debug` 逐词搜过，唯一命中的容错条款只覆盖 `ClientCapabilities`（方向还是 server 读 client）。
  所以这条**按「项目内约定，未引官方条款」用**，取证边界与原文抄录见 §3.2.4，别在评审时把它当规范许可念。

四条红线，任何一条踩到即视为破坏 parity：

```mermaid
graph LR
  A["标准面<br/>workspace/symbol · references · hover"] -->|"语义与字段不变"| E["编辑器（NetBeans / VS Code）"]
  B["扩展出口<br/>$/phpls/members · $/phpls/stats"] -->|"仅 agent 客户端调用"| G["phpls-probe / agent"]
  C["附加字段<br/>Location._phpls · Hover._phpls"] -->|"未知字段被忽略"| E
  C -->|"判定溯源"| G
  D["Capabilities.experimental.phpls"] -->|"能力自描述"| G
  style A fill:#e8f6f3
  style B fill:#d6eaf8
  style C fill:#fef9e7
  style D fill:#f4ecf7
```

1. **不复用、不改义标准字段**：`Location.range` 仍是 0 基 LSP 区间，`Hover.contents` 仍是给人看的 markdown。
2. **不改 `workspace/symbol` 的 kind 白名单**：成员发现走新出口，parity 用例 `symbol-workspace` / `symbol-exclude-gitignored` 必须逐字通过。
   本片另加显式守卫用例 `ws-symbol-still-class-only`（`query=mdProbeMember` 仍 `absent`），把这条红线变成可翻转的断言而不只是注释。
3. **判定只有一套**：新出口内部调用既有 `collectRefs` + `typedMemberRefs`（typed-member-refs §4「一份索引三条出口」），不允许出现"agent 版二次判定"。
4. **扩展字段可缺省**：任何 `_phpls` 字段缺失时客户端行为不变；不携带上下文的结果宁可不带字段，也不带空壳。

## 3. 设计

### 3.1 新请求 `$/phpls/members`

```mermaid
sequenceDiagram
  participant AG as agent
  participant PB as phpls-probe
  participant SV as phpls-server
  participant IX as index.Workspace
  participant TR as typedMemberRefs(已存在)
  AG->>PB: query {"method":"$/phpls/members","name":"generateQueryParams"}
  PB->>SV: $/phpls/members {name, scope, withRefs}
  SV->>IX: 遍历 Entries（method/property，含 Parent/Qualified/URI）
  IX-->>SV: 候选声明位点（按 scope 分组：first-party / dependency）
  opt withRefs
    SV->>TR: 逐声明位点做类型过滤引用
    TR-->>SV: 闭合引用集 + 每条的判定依据
  end
  SV-->>PB: {members:[...], truncated, budgetSkipped}
  PB-->>AG: 1 基行号 + 仓库相对路径的 JSON
```

入参（全部可选，缺省＝宽松）：

| 字段 | 取值 | 语义 |
|---|---|---|
| `name` | 字符串 | 成员短名，大小写不敏感子串匹配（与 `workspace/symbol` 同法，不新造匹配语义） |
| `kind` | `method` / `property` / 省略 | 过滤条目种类 |
| `host` | 类名（限定或短名） | 只要该宿主类及其家族上的声明 |
| `scope` | `all`（默认） / `first` | `first`＝只回一方代码声明位点（见 §3.4 依赖域划分） |
| `limit` | 整数，默认 200 | 与 `symbolResultCap` 同口径，截断必须计数（见 §3.5）；`withRefs=true` 时它同时是**计算上限**——先排序截断，再只为真正返回的那几条算引用，不为调用方看不见的条目付费 |
| `withRefs` | bool，默认 false | true 时对每个声明位点附带 §3.3 已实现的类型过滤引用 |

出参（结构自定义，不受标准 schema 约束；**已落地，字段逐字如下**）：

```json
{
  "query": "generateQueryParams", "lineBase": 1, "colBase": 1,
  "total": 55, "truncated": false, "budgetSkipped": false,
  "members": [{
    "name": "generateQueryParams", "kind": "method",
    "host": "Acme\\Insurance\\Logic\\AgencyLogic",
    "file": "app/insurance/Logic/AgencyLogic.php", "line": 640, "character": 20,
    "firstParty": true, "synthetic": false,
    "refs": {"total": 3, "wordFace": 212, "dropped": 209, "budgetSkipped": false,
             "items": [{"file":"admin/Controller/AgencyController.php","line":670,"character":30,"declaration":false}]}
  }]
}
```

`host` 是**宿主限定名**（无命名空间时即类名）：legacy-cms 里 `Order` 这个短名对应多个类，只回短名会让 agent 认错宿主。
`refs.wordFace` 是整词面规模、`refs.dropped` 是被类型判定滤掉的条数——「收窄了多少」必须和「剩多少」一起给，
否则 agent 无法区分"确实只有 3 处引用"与"过滤把 209 处判掉了"。
每条 ref 的 `_phpls.{receiver,basis}` 溯源属 §3.2.1（挂载位 members.go:244-247），随第 4 步落地，不在本片。

**空值口径分两层**（哪些已钉、哪些只是实现约定，见 §5.2 M3/M3b）：
`members` 为空时序列化为 `[]` 而非 `null`——这条**有可翻转的断言**；
`refs.items` 同理写成 `[]`，但 fixture 规模造不出空 refs（锚点自身恒保留），
所以它只是实现约定，客户端该读的信号是 **`refs.budgetSkipped`**：为真 ⇒ 该条引用面不完整，
须回退 `textDocument/references` 或改用 `host` 窄化重查，不能把空数组读成"没有调用点"。

`withRefs:true` 是唯一会把单次延迟从 <10ms 抬起来的开关，因此**默认关闭**，
且每个声明位点的引用扫描同样受 typed-member-refs §3.3 的四道预算常量约束（超预算即该条 `refs.budgetSkipped=true`，
只回声明位点）。修完 §3.8 的 R2 后实测：55 条全带 refs 共 **545 ms**、106 条 **723 ms**（同一命令两轮 523/545、763/723，属运行抖动），
即"默认关 + 按需开"是合理默认，不需要再为它单设成员数上限（§3.8 第 6 条已按预登记阈值判定为**无需 N 上限**）。

### 3.2 标准响应上的 `_phpls` 溯源字段

**结论先行（本轮把原表按代码核过一遍后的口径）：本片只给 `textDocument/references` 的每条 `Location` 挂
`_phpls.basis`（`typed`/`family`/`fail-open`/`whole-word`/`anchor` 五值；
2026-12-18 起增加第六值 `budget-unjudged`，判据见 §3.2.1 表格末行与 `docs/spec-typedref-budget.md` §3.1），`typed`/`family` 附带 `_phpls.receiver`；
`Hover` 挂 `_phpls.declClass` 与 `_phpls.receiverClass`，`tableName` 从本表删除（现在压根算不出来）；
definition / typeDefinition / implementation **不挂**（它们的落点根本没经过类型判定）；响应级溯源仍推给 `$/phpls/stats`。**

原表是设计意图，与实现有 5 处对不上，逐条登记在此，免得后来人照错的表动手：

1. **每条 ref 的 basis 现在带不出过滤函数**。`keepCandidateRef` 只返回 `bool`
   （[internal/lsp/typed_refs.go:213-237](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L213)），
   `typedMemberRefsIn` 返回 `map[string][][2]int`（[:145](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L145)）。
   分支身份（`member` / `recv` / `cd==nil` / `!ok`）只是函数内的局部量，出去就没了。
2. **`keepCandidateRef` 拿不到宿主类**，签名只收 `family map[string]bool`（:213）⇒
   **现在无法区分 `typed` 与 `family`**（两者都是 `family[recv.Qualified]==true`）。
   最小改动：把已在 `typedMemberRefsIn` 入参里的 `host *index.ClassInfo` 一并传入，判据 `recv.Qualified == host.Qualified`——纯比较，零额外解析。
3. **definition / typeDefinition / implementation 不过 typed 过滤**：`implementations`
   （[internal/lsp/handlers.go:192-205](file://~/Go/phpls-go/internal/lsp/handlers.go#L192)）、
   `definitionLocs` / `typeDefinitionLocs`
   （[internal/lsp/harness_api.go:14-35](file://~/Go/phpls-go/internal/lsp/harness_api.go#L14)、
   [:99-118](file://~/Go/phpls-go/internal/lsp/harness_api.go#L99)）与 `collectRefs` 无交集。
   原表"四个出口每一项都带 basis"是错的，本片缩到 references 一个出口。
4. **`Hover._phpls.tableName` 拿不到**：索引里只有正向的 `tableToClass`
   （[internal/semantic/receiver.go:419-438](file://~/Go/phpls-go/internal/semantic/receiver.go#L419)），
   表→类的反向映射不存在；属性默认值也只在 hover 当期从源码读
   （[internal/semantic/var.go:175](file://~/Go/phpls-go/internal/semantic/var.go#L175) `declDefault`），不入索引。
   要它就得改索引（违反 typed-member-refs §4）或再解析一遍（违反本节实现约束）⇒ **删键**，表/列归属另立 spec（§3.7 第 2 条）。
5. **有第 5 个分支，原表没给值**：锚点自身恒保留（[typed_refs.go:161-164](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L161)）不经任何判定，
   既不是 typed 也不是 whole-word ⇒ 补 `anchor` 取值。§7 风险 4 已声明"客户端须容忍新增取值"，加值是被允许的。

修正后的承载位表：

| 承载位 | 字段 | 内容 | 现在拿得到吗 |
|---|---|---|---|
| `Location`（**仅** `textDocument/references`） | `_phpls.basis` | `anchor` / `typed` / `family` / `fail-open` / `whole-word`，逐分支判据见 §3.2.1 | **否**：需按 §3.2.1 末段把分支身份带出 `keepCandidateRef` |
| 同上 | `_phpls.receiver` | 判定所依据的**接收者类限定名**。只在 `typed`/`family` 出现，其余省略该键（不放空串） | 是：`recv` 已在 [typed_refs.go:227](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L227) 手上，零额外解析 |
| 响应级 | 不进标准结构，仍由 `$/phpls/stats` 承担 | **逐响应归因现在做不到**：计数器是进程累计（[internal/lsp/stats.go:70-77](file://~/Go/phpls-go/internal/lsp/stats.go#L70)）。只有"调用前后各取一次 stats 作差"这一条路，且它精确——JSON-RPC 分发是串行循环、无 goroutine（[internal/jsonrpc/server.go:84-121](file://~/Go/phpls-go/internal/jsonrpc/server.go#L84)）。本片不做，登记 |
| `Hover` | `_phpls.declClass` | **声明该成员的宿主类限定名**，取 `r.Decl.Qualified`（[internal/index/file.go:16](file://~/Go/phpls-go/internal/index/file.go#L16) 注明"成员为 Parent 的限定名"） | 是：零解析 |
| `Hover` | `_phpls.receiverClass` | **接收者类限定名**。与 `declClass` 不等即"成员是继承来的"，这是 agent 判调用落点最省事的一比特 | **半**：`Result` 只带短名出来（`Class: cur.Name`，[receiver.go:516](file://~/Go/phpls-go/internal/semantic/receiver.go#L516)），限定名在 `cur.Qualified` 里被丢掉 ⇒ 需加一个字段（§3.2.2） |
| `Hover` | ~~`tableName`~~ | **删**（见上第 4 条） | 否 |

实现约束不变且加重：`_phpls` 只在**已算出**该信息的分支挂载，不得为凑字段再做一次解析
（typed-member-refs §4「查询侧零额外索引写」）。上面两张表里"是/否"那一列就是这条约束的账单：
凡标"是"的，值都在既有局部量里；凡标"否/半"的，本文明确写"现在拿不到"并给最小改动方案，不硬编假口径。

#### 3.2.1 挂载位与 basis 判据（照着动手即可）

**唯一挂载点**是 `references()` 的装配循环
（[internal/lsp/handlers.go:119-129](file://~/Go/phpls-go/internal/lsp/handlers.go#L119)）：

```go
func (s *Server) references(uri string, off int) []Location {
    rs := s.newRefSession()      // 与 §3.8 第 3 条同层：一次请求一条 session
    rs.trace = map[string]map[[2]int]string{}   // nil ⇒ 完全不记录，见下
    defer rs.close()
    var res []Location
    for u, runs := range s.collectRefsIn(rs, uri, off) {
        for _, r := range runs {
            if loc, ok := s.locOf(u, r[0], r[1]); ok {
                if b, has := rs.basisOf(u, r); has {        // 只有真记录到的才挂
                    loc.Phpls = &locTrace{Basis: b, Receiver: rs.receiverOf(u, r)}
                }
                res = append(res, loc)
            }
        }
    }
    return res
}
```

**绝不在 `locOf`（handlers.go:14-27）里挂**：它被 definition / implementation / classLoc / rename 共用
（[handlers.go:198](file://~/Go/phpls-go/internal/lsp/handlers.go#L198)、
[harness_api.go:31](file://~/Go/phpls-go/internal/lsp/harness_api.go#L31)），在那儿挂等于给没做类型判定的出口发 basis。
这条有负控靶（§5.2 V4）。

判定分支 → 取值，逐条给"走到这里 ⇒ basis=X"的判据：

| basis | 充要判据（走到这里就打这个值） | 代码位置 | 现有 fixture 样例 |
|---|---|---|---|
| `anchor` | `u==anchorURI && anchorOff ∈ [r[0],r[1])`——候选落点覆盖锚点自身。**恒保留，不做任何判定** | [typed_refs.go:161-164](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L161) | `refs-member-typed-excludes-sibling` 结果里的 typedref.php:7 声明行；memberdisc.php:8 |
| `typed` | 进了 `keepCandidateRef`；`LeftSep` 报 `member==true`；`cd.pf!=nil`；`ReceiverClass` 返回 `ok && recv!=nil`；`family[recv.Qualified]`；**且 `recv.Qualified == host.Qualified`** | [:223-231](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L223) | typedref.php:23 `$b->oneBySn('m1')`、:26 `$this->base->…('m3')`、:27 `TypedBase::…('s1')`；memberdisc.php:26/32/38/56 |
| `family` | 同上一路，但 `recv.Qualified != host.Qualified`（同族异类：子类调用点、或父类锚点收到后代声明） | :231 | typedref.php:32 `$s->shared('subShared')`（`TypedSub` ⊂ family(`TypedBase`)）；memberdisc.php:50 `($c)->mdProbeMember(5)` |
| `fail-open` | 三条"保留但不判定"分支任一：视图/源码不可用 `cd==nil \|\| cd.fi==nil \|\| len(cd.src)==0`；临时解析失败 `cd.pf==nil`；接收者解不出 `!ok \|\| recv==nil` | [:219-221 / :224-226 / :228-229](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L219) | typedref.php:30 `$u->oneBySn('m4')`（第三类，`typed_unknown_factory()` 无返回类型） |
| `whole-word` | (a) 非成员位点且 `declaredMemberHost` 未命中 ⇒ 直接保留；(b) 变量作用域路径与属性声明 `PropRuns` 路径（压根没进过滤）。**原 (b)"四道预算超限回退 `RunsOf`"已随 docs/spec-typedref-budget.md 删除**，预算用尽改打 `budget-unjudged`（四道里只剩 `maxTypedRefClasses` 会整体放弃该次查询） | :236；[:152-155](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L152) + [handlers.go:85-89](file://~/Go/phpls-go/internal/lsp/handlers.go#L85)；[handlers.go:45-55 / :56-68](file://~/Go/phpls-go/internal/lsp/handlers.go#L45) | `refs-global-identifier-unchanged` 的类名落点；`refs-var-*` 4 例；`refs-prop-decl-loose` |

| `budget-unjudged` | **（2026-12-18 新增，docs/spec-typedref-budget.md §3.1）** 进了类型过滤器、`LeftSep` 报成员位点、该文件手上没有现成 AST 且**本次请求的解析额度已用尽**（`refSession.bd.affordAST` 返回假）⇒ 原样保留、**一次判定都没做**。与 `fail-open` 的分野：fail-open 是"服务端试了但判不出来"，本值是"额度内没轮到"；与 `whole-word` 的分野：后者压根没进过滤器。三者都**不是**"该落点不属于宿主族"的证据 | [typed_refs.go 的 `classifyCandidateRef` 成员分支](file://~/Go/phpls-go/internal/lsp/typed_refs.go) | 由 `TestTypedRefBudgetPartialNarrowing` 在降额度后的临时工作区上钉住（fixture 规模造不出 2,000 候选）。**进不了 `testdata/cases.json` 是结构性的**：两套 harness 都把 fixture 全部 didOpen（`regress_test.go:73-86` 的 `fixtureServer`、`wire_regress_test.go:57`），扫描态与额度面在线上不可表达，**已补（2026-12-18 17:20）**：新增第三条/第四条汇总流 `SCAN:`（`internal/lsp/scan_regress_test.go` + `testdata/scan-cases.json` 7 例 `noOpen`），216 基线逐字未动 ⇒ 见路线图 §17.9 |

**落地校准（实现后回填，与上表的差异逐条列出）**：

- 判定函数改名 `keepCandidateRef` → **`classifyCandidateRef`**，签名改为 `(bool, string, string)`＝(保留, basis, receiver 限定名)；
  表中行号随新增常量块（basis 五值集中在
  [typed_refs.go:32-38](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L32)）整体下移，当前锚点：
  `anchor` [:223-226](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L223)、
  `typed`/`family` 分叉 [:302-305](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L302)、
  三条 `fail-open` [:288](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L288)/[:293](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L293)/[:297](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L297)、
  非成员旁路 [:316](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L316)。
- **`anchor` 不是"游标自身"的同义词**：那条判断在
  [typed_refs.go:223](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L223) 的候选循环内，
  而非成员位点（类名 / 全局函数名 / 属性 / 变量）压根不进这个循环 ⇒ 这些查询里覆盖游标的那条落点由 `markFile`
  标成 `whole-word`，响应里没有 `anchor`。`refs-location-basis-wholeword` 的 `notContains:["basis=anchor"]` 绿即此口径的证据，
  V5a（撤掉 `markFile` 记账）把它钉成了可翻红断言。客户端不要把两者画等号。
- **实现里"未记账"落点在 fixture 规模下不存在**：`markFile` 覆盖了全部非类型出口，故 references 每条落点都带键。
  这直接导致预登记的 V5（把缺键改成兜底值）成为**等价变异**，详见 §5.2 V5a/V5b。


三条口径，写死在此，实现别再漂：

- **三个 fail-open 分支合成一个取值。** 细分成因（读盘缺失 / 解析失败 / 类型未知）对 agent 的行动指引完全相同
  （"这条没有类型背书，别当闭合集用"），而把内部成因变成公开取值集等于把 `candDoc` 的实现细节锁进契约。
  成因差异留在 `$/phpls/stats` 的计数里，不进 `_phpls`。
- **解不出类型 ⇒ 显式给 `fail-open`，不是省略键。** 省略只发生在"这个响应根本没走溯源挂载"
  （非 references 出口 / trace 未开 / 老结果）。理由：缺键会被 agent 读成"服务端没意见"，
  而这里服务端确实有意见（这条是放宽留下的）。§2 红线 4 禁的是空壳，`fail-open` 携带判定信息，不违反它。
- **`receiver` 只在 `typed`/`family` 出现**（那两个分支的 `recv` 已在手上），其余省略该键、不放空串——
  这正是"不得为凑字段多解析一遍"的落地形式。

`whole-word` 的 (a)(b)(c) 三类语义其实不同（成员位点旁路 / 预算放宽 / 作用域精确匹配），**本片先合并**：
拆开会诱导 agent 对 `scope` 之类做过度解读，且 (b) 的逐响应归因现在拿不到（见上表响应级行）。
新增取值是允许的（§7 风险 4），但要等真需求，不预先开集。
**真需求已到账**：`budget-unjudged`（§3.2.1 表末行）拆的就是旧 `whole-word` 里那条 (b)「预算放宽」——
它和 (a)「非成员位点旁路」的语义从来不同，混在一起会让 agent 把"服务端放弃了这条查询"
读成"服务端看过并直收了这条落点"。客户端的保守读法不变：**未知取值＝无背书**，
`budget-unjudged` 同样按无背书用（想收窄就换 `$/phpls/members` 的 `host` 窄化或 `scope` 重查）。

**记录位与必要的签名改动**（这是本片唯一动到判定函数内部的地方，且**不改变任何判定结果**）：

1. `refSession` 加两个字段：`trace map[string]map[[2]int]string`（basis 回执）与
   `recvOf map[string]map[[2]int]string`（限定名回执，仅 typed/family 写）。写入点分两类，缺一类就有落点缺键：
   - **逐点写**：`typedMemberRefsIn` 的 keep 循环（[typed_refs.go:159-175](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L159)）——
     那里天然同时知道 `u`、`r` 与分支结果（`anchor` 在 :163，其余在 :166 的返回值上）。
   - **整批写**：`collectRefsIn` 里三条**没进过滤器**的出口各自 `rs.markFile(u, runs, …)`——
     属性声明 `PropRuns`（handlers.go:45-55）与变量作用域（:56-68）与整词回退（:85-89）都标 `whole-word`，
     关键字/`::class` 早退（:73/:77）返回空集、无需标。
     **不写这一批，`refs-location-basis-wholeword` 就永远缺 basis、`refs-var-*` 四条也带不出字段。**
   **`trace == nil` 时一次 nil 检查即短路**，rename / documentHighlight / members 路径的分配与耗时零变化。
2. `keepCandidateRef` 的调用点（:166）现在传的是 `rs.cache`；改传 `rs`，并在签名里加 `host *index.ClassInfo`（上面第 2 条登记项）。
3. `collectRefs` 拆成 `collectRefsIn(rs, uri, off)`（[handlers.go:30](file://~/Go/phpls-go/internal/lsp/handlers.go#L30) 的原函数体，
   内部 :80 的 `s.typedMemberRefs(...)` 改为 `s.typedMemberRefsIn(rs, ...)`），
   并保留 `collectRefs(uri, off)` 作薄壳：自开一个 session 再委派。
   于是 rename（:148）、documentHighlight（[extras.go:49](file://~/Go/phpls-go/internal/lsp/extras.go#L49)）、
   harness（[harness_api.go:284](file://~/Go/phpls-go/internal/lsp/harness_api.go#L284)）**调用行一行都不用改**，
   每请求 session 数也不变（原来 `typedMemberRefs` 自开一个，现在壳开一个并往下传）。
   顺带白捡一处收益：references 的候选文档缓存与 §3.8 第 3 条同层，一次请求内不再重复读盘解析。
4. 判定不变的**可验证形式**：改完 `REGRESSION` 与 `WIRE` 两条基线必须逐字不动（§4 新增行），
   且 §5.2 的 V1/V2 只翻新例、不翻旧例。若旧例变色，说明动到了取舍而不是记账。

members 侧（§3.1 已承诺的"每条 ref 的溯源"）：挂载位
[members.go:244-247](file://~/Go/phpls-go/internal/lsp/members.go#L244) 的 `memberRefItem` 构造，
`onMembers` 已经开着带 trace 的 session（[:89-90](file://~/Go/phpls-go/internal/lsp/members.go#L89)），复用同一条判据。
**但 `membersSummary` 的行格式（[internal/lsp/members_summary_test.go:47](file://~/Go/phpls-go/internal/lsp/members_summary_test.go#L47)
`  ref <file>:<line>:<col>[ decl]`）本片不改**：追加 ` basis=X` 在子串断言面上不可能让旧 needle 新命中（只往行尾加后缀），
但也没有任何旧 needle 会因此钉住 basis，改了只是把 6 条 members 用例的断言面搅浑。basis 由 unit 直接读 JSON 面钉。

#### 3.2.2 Go 结构改动：共享字段 vs 包装类型

两种写法都摆出来再选。

**方案 A：共享 `Location` 上加可选指针字段**（[internal/lsp/types.go:13-16](file://~/Go/phpls-go/internal/lsp/types.go#L13)）

```go
type Location struct {
    URI   string    `json:"uri"`
    Range Range     `json:"range"`
    Phpls *locTrace `json:"_phpls,omitempty"`   // nil ⇒ 键根本不出现
}

type locTrace struct {
    Basis    string `json:"basis"`
    Receiver string `json:"receiver,omitempty"` // 仅 typed/family 有值
}
```

- 利：两套 harness 认同一个类型（内部 `fillLocs` 收发 `[]Location`，线 `wireLocs` 也只解 `[]Location` 的 uri/line），
  内部断言与线断言不必各写一份取字段的代码；probe 默认分支原样转发 `result` 的 raw JSON
  （[cmd/phpls-probe/main.go:482-507](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L482)）⇒ **probe 零改动**就能把字段送到 agent 眼前。
- 弊：`WorkspaceSymbol` 内嵌的是同一个 `Location`（[types.go:191-196](file://~/Go/phpls-go/internal/lsp/types.go#L191)）
  ⇒ 一旦有人图省事在 `locOf` 里挂字段，NB parity 面 `workspace/symbol` 就会漏 `_phpls`。
  现状它不会漏纯粹因为符号位点是就地字面量构造的（[internal/lsp/symbols.go:113-120](file://~/Go/phpls-go/internal/lsp/symbols.go#L113)），
  这是巧合不是设计——所以必须配守卫，见 §5.1。

**方案 B：references 专用包装类型**

```go
type tracedLocation struct {
    Location                 // 内嵌：uri / range 逐字不变
    Phpls *locTrace `json:"_phpls,omitempty"`
}
```

`references()` 返回 `[]tracedLocation`，其余出口继续用裸 `Location`。

- 利：`WorkspaceSymbol`、definition、implementation 在**类型层面**不可能带出 `_phpls`，parity 面结构隔离，不依赖约定。
- 弊：`references()` 返回类型变了 ⇒ 内部 harness（[regress_dispatch_test.go:33](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L33)）
  与任何直接调 `references()` 的位置要跟改，等于把"两套 harness 同一个类型"这个现成的便利换掉；线 harness 不受影响（按 JSON 解析）。

**选定：方案 A + 可翻转的泄漏守卫。** 理由：`omitempty` 指针字段未赋值时 JSON 里一个字节都不多，
仓库已有同法先例（`Hover.Range *Range json:"range,omitempty"`，[types.go:28-31](file://~/Go/phpls-go/internal/lsp/types.go#L28)；
`Diagnostic.Severity/Source` 同理 :33-38）；结构隔离用一条能翻红的断言拿到，
代价比 fork 一套 references 返回类型、让内部/线两侧断言面分叉要低。
硬约束写两遍：**字段只在 `references()` 内赋值；`locOf` 原样返回裸 `Location`。**

Hover 侧同样是 `omitempty` 指针（[types.go:28-31](file://~/Go/phpls-go/internal/lsp/types.go#L28) 加一个 `Phpls *hoverTrace json:"_phpls,omitempty"`），
挂载位是唯一出口 [internal/lsp/server.go:369](file://~/Go/phpls-go/internal/lsp/server.go#L369)：
`r` 已经在手（`semantic.HoverAt` 刚算完，:361），`declClass` 取 `r.Decl.Qualified`（`Decl` 为 nil 的分支省略该键）。
`receiverClass` 需要一处 semantic 侧最小改动：`Chain` 拿到 `cur *index.ClassInfo` 后（[receiver.go:38-39](file://~/Go/phpls-go/internal/semantic/receiver.go#L38)）
在 `memberResult` 返回体上补一句 `r.RecvQualified = cur.Qualified`，
即 `Result`（[hover.go:32-50](file://~/Go/phpls-go/internal/semantic/hover.go#L32)）加一个字段、一处赋值，零额外解析。
**不改 `Result.Class` 的语义**：它是短名，且直接进 markdown（`format()` 打 `method of \`X\``，[server.go:384-391](file://~/Go/phpls-go/internal/lsp/server.go#L384)），
把它换成限定名会立刻打爆 97 条 hover 用例。

能力通告：`onInitialize` 的 `Experimental` map（[server.go:166-168](file://~/Go/phpls-go/internal/lsp/server.go#L166)）加 `"refsBasis": true` 与 `"hoverTrace": true`。
**只通告"有没有"，不把 basis 取值列表写进 capabilities**——写了就变成枚举承诺，与 §7 风险 4 直接冲突。

#### 3.2.3 哪些标准方法带、哪些绝不带

| 方法 / 结构 | 带 `_phpls`？ | 依据 |
|---|---|---|
| `textDocument/references` | **带**（`basis`，typed/family 附 `receiver`） | 唯一经过 typed 过滤的 Location 出口（handlers.go:119-129 → collectRefs → typedMemberRefs） |
| `textDocument/definition` / `typeDefinition` / `implementation` | **不带** | 不经 `collectRefs`；无判定可溯源，挂上去就是编造。原表写"带"是错的（本节登记项 3） |
| `textDocument/hover` | 带 `_phpls.{declClass,receiverClass}` | server.go:369 单点挂载；`Result` 已在手 |
| `workspace/symbol` | **绝不带** | NB parity 面（§2 红线 2）。`WorkspaceSymbol` 内嵌共享 `Location`（types.go:191-196）⇒ 挂载位绝不能下沉到 `locOf`。`ws-symbol-still-class-only` 只断符号种类，**挡不住字段泄漏**，需 §5.1 的守卫补上 |
| `textDocument/rename`（`WorkspaceEdit.changes`）/ `documentHighlight` | 不带 | 共用 `collectRefs` 但结果类型另建（handlers.go:148 / extras.go:49），且这两处客户端按标准语义消费，加字段是干扰不是信息 |
| `$/phpls/members` 的 `refs.items[*]` | 带 `basis` | 自定义结构，不受标准 schema 约束；与 references 同源同判据（members.go:244-247） |
| probe 输出 | references / hover **自动带上**；`workspace/symbol` 被压掉 | 默认分支转发 raw JSON（main.go:482-507），而 `compactSymbol` 只留 `name`/`file`（[:528-549](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L528)）⇒ 标准面在 probe 侧也保持瘦身 |

#### 3.2.4 兼容依据的取证边界（原文抄录，可复核）

WebFetch 取的是 `https://microsoft.github.io/language-server-protocol/specifications/lsp/3.17/specification/` 全页。
**规范原文只给了三个可引的钩子，第四个（结果对象加自定义键）不在其中。**

1. `$/` 前缀（"$/ Notifications and Requests"，原文逐字）：
   > Notifications and requests whose methods start with '$/' are messages which are protocol implementation dependent and might not be implementable in all clients or servers. … If a server or client receives notifications starting with '$/' it is free to ignore the notification. If a server or client receives a request starting with '$/' it must error the request with error code `MethodNotFound` (e.g. `-32601`).

   ⇒ 自定义请求的合法性有明文；同时也说明**标准客户端不会主动调它们**，未升级的编辑器最多得到 -32601（本仓未注册方法确实回这个码，[jsonrpc/server.go](file://~/Go/phpls-go/internal/jsonrpc/server.go) 分发末尾）。
2. `experimental?: LSPAny` 在 `ServerCapabilities`（也在 `ClientCapabilities`）里是规范字段
   ——本仓的用法与注释见 [types.go:56-58](file://~/Go/phpls-go/internal/lsp/types.go#L56)。
3. 未知属性容忍条款（`ClientCapabilities` 段，原文逐字）：
   > For future compatibility a `ClientCapabilities` object literal can have more properties set than currently defined. Servers receiving a `ClientCapabilities` object literal with unknown properties should ignore these properties.

   ⇒ **它只写客户端能力，方向是 server 读 client**，不能反向引成"客户端会容忍结果对象上的未知键"。
4. **规范里没有**「响应对象上 `_` 前缀属性保留给自定义扩展」的条款。`Location` 的定义就是
   `interface Location { uri: DocumentUri; range: Range; }`、`Hover` 只有 `contents` 与可选 `range`，
   基础协议里宽到任意键的是 `LSPObject = { [key: string]: LSPAny }`（用于 `data`/`initializationOptions` 等位点），
   它不是"结果对象可加键"的许可。⇒ **§2 第 3 条与本文的写法按「项目内约定，未引官方条款」定性。**
   `Hover.Range` 早先正是这样被省略的（types.go:30），本仓此前没有向标准结果对象加过键，本片是第一次。

客户端宽松解析这一头**没取到源码证据**，如实登记：本仓库唯一的真实标准客户端是
`~/Java/phpls-netbeans/extension`（`vscode-languageclient ^9.0.1`，`extension/package.json:30` → 锁到 `vscode-languageserver-protocol 3.17.5`），
但该目录 `node_modules` 未安装、系统里也搜不到该包，读不到它的 DTO 是否有索引签名兜底；
NB 侧的 LSP 客户端在 NetBeans 依赖内，不在本仓。
⇒ "旧客户端不受扰"目前只有两级证据：协议层推理 + 我们自己的线 harness 解析器按未知键忽略（[wire_regress_test.go:368-383](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L368)）。
**落地后须在 VS Code 与 NetBeans 里各开一次引用面板 / hover 补验，把结论回填本节；补不上就先不发能力广告（`refsBasis` 留 false）。**

**落地状态（2026-12-18 本片收尾时如实登记）**：
- **桥侧无需改动即已可见**（实测代码，非推断）：`phpls-probe` 的位点查询分支把响应 `json.RawMessage` 原样透传
  （[cmd/phpls-probe/main.go:505](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L505)），
  `_phpls` 天然进 agent 的 stdout；唯一被 `compactSymbol` 收敛的 `workspace/symbol`
  （[:529](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L529)）本就不带该键（§3.2 承载位表）。
  ⇒ 第 5 步若要拿 basis 出题，不需要新出口。
- 代码侧 `refsBasis:true` / `hoverTrace:true` 已发（[server.go:166-173](file://~/Go/phpls-go/internal/lsp/server.go#L166)），
  但**全仓无任何消费者读这两个键**（probe / bridge / 线 harness 都不 gate），所以它们的语义只到"服务端会发这个键"，
  **不**构成"已验证客户端容忍"的承诺——这句收窄就地写在代码注释里。
- 本机取证尝试过并**取不到**：`extension/node_modules` 未安装，机器上无 VS Code / `~/.vscode*`，
  NetBeans 的 LSP 客户端 jar 不属本仓。⇒ 上面那条"必须补验"仍未满足，**需人工在编辑器里各开一次**（引用面板 + hover，
  看是否报错或列表为空）。补上前，任何对外文档不得引用这两个 flag 作为兼容性结论；
  若人工补验失败，则按原句把 flag 置 false 并把结果回填本段。
本轮抓取的规范页副本在
`~/.qoder-cn/tmp/-home-zzm-Java-phpls-netbeans/tool-outputs/session-d574376a-52f5-456f-9db1-635e8b1352e7/webfetch-1247494d-bde8-48f4-a6e6-1ad143c2e653.md`
（临时目录，约 7 天后清理；`$/` 段在其 :535，`ClientCapabilities` 段在其 :2540）。

### 3.3 请求侧 `_phpls` 过滤位（可选，默认无）

标准 params 对象里允许出现 `_phpls:{scope:"first"}` 之类的客户端附加键；server **能读则读、读不懂即忽略**，
不改变标准 params 的必填语义。第一版只在 references 上支持 `scope`，其余一律走 §3.1 自定义请求，
避免把标准入口变成私有 DSL。

### 3.4 一方 / 依赖域划分

现状只有 [internal/index/build.go:21](file://~/Go/phpls-go/internal/index/build.go#L21) 的目录跳过，没有"域"概念。
本 spec 采用**可判定、零配置**的规则：路径中出现名为 `vendor` / `vendor2nd` / `node_modules` 的目录段 ⇒ 依赖，其余 ⇒ 一方。
理由：两个真实语料（legacy-cms、pms-fork）都是这个形状；`composer.json autoload` 推断留作后续，不在本片赌复杂度。
划分结果只影响排序与 `firstParty` 标记，**不影响引用正确性**（过滤仍是 §3.3 of typed-member-refs 的类家族判定）。

### 3.5 截断与降级必须可见

`stats` 新增计数器（**已落地**）：`membersQueries` / `membersTruncated` / `membersRefSkipped` / `refSessionsOutstanding`
（第二个是 `withRefs` 超预算、只回声明位点的次数；最后一个是请求级缓存的**未释放水位**，正常应为 0，见 §3.8 第 3 条与 §5.2 M8。
typed 侧另有 `typedRefQueries/Skipped/Dropped/keywordRefRejects`）。
被截断时在响应里带 `"truncated": true`，绝不静默——这是 §15 里 vendor 淹没 + 200 硬截断那条抱怨的直接回应。
响应级 `budgetSkipped` 在**任一条**成员 `refs.budgetSkipped` 时置真，逐条标记同时保留。
排序口径：**`first-party 优先 → 宿主限定名字典序（大小写不敏感）→ 文件路径 → 行号`。该出口只承诺确定性，不承诺相关性。**
这条是改过一次的，两边的证据都留在文档里，免得后来人拿同一个 n=1 反向再改一遍：

- 首版按「宿主短名长度升序」排，理由写的"短名越短越像基类/主名"——**没有证据，只是听起来合理**。
- 拿 legacy-cms 的一个已知落点核对：`PolicyLogic.php:2152` 的调用经 §3.6 链修复解析到 `app/insurance/Model/Policy.php:282`
  （宿主 `Acme\Insurance\Model\Policy`）。短名长度序把它排 **6/55**，字典序排 **31/55**。
- 读法要说清：6/55 不代表短名序"选对了"——`Policy` 恰好落在长度 6 的并列组里（同组还有 `Tenant`/`Agency`/`Member`），
  名次是长度撞出来的，不是判定出来的。反过来 31/55 也只是字母表的巧合。**单点样本无法在两序之间定胜负**，
  但足以否掉"按名字猜相关性"这类口径的正当性：既然给不出机制，就不该写进承诺。
- 于是定形：确定性排序 + 显式 `truncated`；要窄化用入参 `host` / `kind` / `scope`，
  要"哪条才是调用点真正落到的宿主"走 §3.2 判定溯源或位点查询，不靠声明列表的顺序猜。
  曾考虑 `withRefs=true` 时按 `refs.total` 降序（语义上确实连着"这条被用得多"），
  但页内排序不改变被截掉的那一页选谁，等于给同一个未验证问题加一层复杂度，未采。

### 3.6 内核附带修复：外层括号打断接收者链（`semantic.chainStart`）

与 typed-member-refs §3.5（数组键 `=>` 断链）**同一函数、同一形状**：链首向左走位时遇到 `)`。

```mermaid
flowchart LR
  H["head 原文 = src[chainStart..sep]"] --> K["stripLeadKw：剥 return/echo/! 等前缀"]
  K --> P{"以 ( 开头?"}
  P -->|"旧：只吃左侧 ("| X["return ($v) → '$v)' 悬空右括号<br/>→ 不是 $var、不是 new、解不出 → nil"]
  P -->|"新：成对剥 ( ) "| Y["return ($v) → '$v'<br/>→ 命中局部变量赋值推断 → Policy"]
  X -.->|"definition 侧"| N1["标准面：不答"]
  X -.->|"references 侧"| N2["typed 过滤解不出接收者 → fail-open → 兄弟类泄漏"]
  Y --> G1["标准面：答出 Policy::generateQueryParams"]
  Y --> G2["引用面：该点归入正确家族，泄漏消失"]
  style X fill:#fadbd8
  style N2 fill:#fadbd8
  style Y fill:#d5f5e3
```

根因不在 `chainStart` 的走位，而在 **`stripLeadKw` 只吃左括号**：`return ($v)` 被削成 `$v)`，
悬空的 `)` 让链首既不像 `$var`（`chainOrigin` 的 `$var` 分支要求不含 `->:(`）也不像 `new X`，于是整条链解不出接收者。
修复口径：`stripLeadKw` 见到前导 `(` 时**成对**剥掉尾部 `)`（一次一层，循环处理 `(($s))`）。
`!` 仍只吃左侧。`(new Class('t'))->m()` 这类既有形状不受损——它们本来靠这条分支工作，成对剥后语义更正。

实测（legacy-cms，重建 server 后）：

| 位点 | 修复前 | 修复后 |
|---|---|---|
| definition `PolicyLogic.php:2152`（`($policyModel)->generateQueryParams`） | `result=null` / 967ms | `app/insurance/Model/Policy.php:282` / 946ms |
| references `AgencyLogic.php:640` | 4 hits（含 `PolicyLogic.php:2152` 泄漏） | **3 hits**（泄漏消失） |
| references `FinanceCommission.php:353` | 10 hits | 9 hits |
| references `Auser/Order.php:656` | 6 hits | 5 hits |
| 残留 | `InsurerClaimController.php:52`（`export($model,$params)` 无类型形参）仍出现在三组结果里 | **按 §3.3 规则 5 保留**，非缺陷 |

NB 基线在 `($v)->m()` 上答不答，**本轮未测**：该修复的正当性由「同一类型已知的变量，`$v->m()` 答得出、`($v)->m()` 答不出」
这个 Go 侧自洽矛盾支撑，不依赖 NB 对照。若要主张"靠齐 NB"，需另跑一次 NB 差分再记。

### 3.7 明确不做

- 不做无类型形参的调用点反向推型（§1 取证 4 的第二类残留）：那是另一个量级的工程，先登记。
- 不做列名/字符串字面量索引（`where(['sn'=>…])` 落 `order.sn` 的归属）：**另立 spec**，它是第四轮新题型真正需要的面。
- 不改 `workspace/symbol`、不改 `documentSymbol`、不给 agent 单开一套判定。
- 不把扩展出口写进 NB parity 用例集：它们没有 NB 对照物，只能用 Go 侧自洽断言。

### 3.8 `host` 解析口径与 `withRefs` 成本预算（§3.1 落地后补，实测驱动）

`$/phpls/members` 首版实现（`internal/lsp/members.go`）跑通后，在 legacy-cms 上量到三组事实：

| 查询 | 实测 | 判读 |
|---|---|---|
| `workspace/symbol "generateQueryParams"` | **0 hits** | §1 缺口确认（NB parity 设计使然） |
| `$/phpls/members {name, scope:first}` | **55 条声明 / 11ms** | 可发现性问题已解决 |
| `$/phpls/members {name, limit:1, withRefs:true}` | **12 682 ms**；同一位点 `textDocument/references` = **242 ms** | 与标准面同码同输入差 50×，不可接受 |
| 上一条连跑两次（同进程） | 12 485 ms（无改善） | 无跨调用复用，非冷启动 |
| `host:"Order"` 三个独立进程 | run1 空 / run2 `Auser`(5 refs) / run3 `Auser`(5)；`host:"\Application\Api\Controller\Auser\Order"` run1 空 / run3 `Module\Insurance\Model\Order`(31) | **同题不同答**：宿主解析不确定 |

两条根因，都不在既有标准面上，是新出口自己引入的：

- **R1 短名宿主回退取的是 map 迭代的第一个同名类**。`hostFamily` 在 `LookupClass(host)` miss 后
  走 `for _, ci := range s.ws.AllClasses()` 匹配 `shortOf`——`byClass` 是 Go map，同名类（legacy-cms 有
  `Application\Api\Controller\Auser\Order`、`Module\Insurance\Model\Order` 等）命中谁取决于随机化迭代顺序。
  并且短名宿主在 PHP 语义上本就该覆盖**全部**同名类，任选其一是双重错误。
- **R2 `typedMemberRefs` 的候选文档缓存是函数级局部的**（`typed_refs.go:110`），每次调用把整词面
  涉及的候选文件重新读盘 + 重新 `parser.Parse`，`defer` 全部释放。members 一次查询要为 55 个声明各付一遍；
  `classFamily` 同理每次全类遍历（O(类数 × 家族大小)），宿主落在被广泛继承的基类家族上时单遍就是十秒级。

口径（实现照此，改代码前先落这段）：

1. **`host` 解析为根类集合**：`LookupClass(strings.TrimPrefix(h, "\\"))` 命中 ⇒ 只用该类；miss ⇒ 取
   **全部** `shortOf(Qualified) == shortOf(h)` 的类；仍为空 ⇒ 空集（指名宿主查无此类时回空，不退回全量）。
   家族 = 各根家族的并集。宿主拼写带命名空间分隔符时**不做短名兜底**，避免跨命名空间误配。
2. **每个成员条目的宿主从条目自身解析**：`LookupClass(e.Qualified)` → miss 则 `ResolveTypeName(fi, e.Parent)`，
   与 `declaredMemberHost`（`typed_refs.go:84-89`）同一口径；禁止再用全局短名循环，否则同名类互相串。
3. **一次 members 查询共享一张 `candDoc` 缓存 + 一张 `classFamily` memo**，查询结束统一 `release()`。
   §4 只读铁律不变：不 `ensureDoc`、不写 `s.docs`、不回填索引——缓存的生命周期严格等于这一次请求。
   落地补一句：session 是请求内的栈上对象，漏 `close()` 在外部**完全不可观测**（首版负控 M8 三套全绿即证），
   所以给 `newRefSession`/`close` 装了成对水位 `refSessionsOutstanding` 并挂进 `$/phpls/stats`——
   不变量要能被翻转，否则它不是契约只是愿望。
4. **逐位点 `refs.dropped`**：取 `s.typedRefDropped` 的前后差填入，不改 `typedMemberRefs` 签名（§3.1 出参示例里已承诺该字段）。
5. **空集合序列化为 `[]`**（`members`、`refs.items` 都是），不是 `null`：agent 侧 `len()` 直接可用，不必防 nil。
6. **withRefs 预算**：共享缓存落地后若单查询 withRefs 仍 > 2 000 ms，则改为只给前 `N` 个成员算引用
   （响应里 `budgetSkipped=true` + `stats.membersRefSkipped` 计数，不静默）。2 000 ms 与 `N` 的取值在本片预登记，
   跑完只允许记结果、不允许回头调阈值——同一份判据不能既当尺子又当橡皮泥。
   **落地补（同片内实测驱动）**：`limit` 改为在排序后、算 refs **之前**截断，于是第 6 条的那个 `N` 不需要新常量——
   调用方手里的 `limit` 就是它。首版把 refs 算完再截断，`limit:1` 与全量同价（579ms），等于让成本旋钮只作用于输出，
   是错的口径；`stats.typedRefQueries` 的读数直接坐实：本轮三条 withRefs 查询 55 + 55 + 106 = **216** 次，
   其中 `limit:1` 那条一样付了 55 次（详见 §5.3）。

**落地结果（R1/R2 修复后，legacy-cms 全量索引，同一二进制连跑）**：

| 查询 | 修复前 | 修复后 | 判读 |
|---|---|---|---|
| `members {name:generateQueryParams, scope:first}` | 11 ms | 9 ms | 无回退 |
| `members {name:generateQueryParams, limit:1, withRefs:true}` | 12 682 ms（重复 12 485 ms） | **239 ms** | R2（缓存作用域）+ `limit` 口径修正（§3.8 落地补）；首版 547ms、截断前移后 239ms |
| `members {name:generateQueryParams, scope:first, withRefs:true}`（55 条全带 refs） | 未测（单条已 12.5s，外推分钟级） | **545 ms** | 55 条总耗时 ≈ 修复前单条的 4% |
| `members {name:pagingQuery, scope:first, withRefs:true}`（106 条全带 refs） | 未测 | **723 ms** | 线性于声明数（55→545、106→723），无平方项 |
| `host:"Order"` 独立进程 ×3 | 空 / `Auser`(5) / `Module\Insurance\Model\Order`(31) | 逐字节一致（2 条宿主，`Acme\Insurance\Model\Order` + `Api\Controller\Auser\Order`） | R1 命中：map 迭代序 first-match |

第 6 条按预登记阈值判定：三条 withRefs 查询修正后实测 **239 / 545 / 723 ms**（修正前同一批为 547 / 523 / 763 ms），
**全部 < 2 000 ms ⇒ 不设成员数 N 上限**，
只保留 typed-member-refs §3.3 的四道位点预算 + `refs.budgetSkipped` 标记。阈值本身未被事后改动。
证据原件（含 stats 水线、锚点误置的两条自白）：`testdata/agent/results/2026-12-18-round4/probe-evidence.txt`。

## 4. 必须守住的既有契约

| 契约 | 守住方式 |
|---|---|
| 基线不回退 | §3.1 全片落地后实测：`REGRESSION: pass=188 fail=0 xfail=1 xpass=0 total=189` / `WIRE: pass=185 fail=0 xfail=1 xpass=0 asserted=186 totalCases=189`。增长链：179 例（内部 `178/0/1`、线 `175/0/1`）→ §3.6 括号修复 +3 例 = 182（`181` / `178`）→ 本片 +7 例（6 条 members 断言 + 1 条 parity 守卫）= 189。每片都只增不破，更早的 166/163 同理保住。xfail 是对齐 NB 的 unclosed `#[`，勿"修好" |
| 一份索引三条出口 | 新出口只读 `index.Workspace` + 复用 `typedMemberRefs`；过滤路径内禁止 `ensureDoc` |
| 关键字/惰性位点闸门 | 成员名查询不涉及位点，但 `withRefs` 内部仍走同一 `collectRefs`，闸门自动生效 |
| fail-open 语义 | `_phpls.basis` 只是将既有 fail-open **说出来**，不改变取舍（判据见 §3.2.1；本片不动判定取舍） |
| **新增溯源字段不扰既有基线**（§3.2 第 4 步的前置约束） | 两个新字段都是 `omitempty` 指针，**未挂载时 JSON 里不出现**，且现有两套 harness 都看不见它：内部 `fillLocs` 用 basename + 源码行文本造 hay（[regress_dispatch_test.go:123-131](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L123)），线 `wireLocs` 只解 `uri` 与 `range.start.line`（[wire_regress_test.go:368-383](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L368)），hover 侧内部只回 markdown（`HoverByteOff`，[server.go:540-551](file://~/Go/phpls-go/internal/lsp/server.go#L540)）。⇒ 189 例断言面逐字不变，基线仍是 `REGRESSION: pass=188 fail=0 xfail=1 xpass=0 total=189` / `WIRE: pass=185 fail=0 xfail=1 xpass=0 asserted=186 totalCases=189`。加第 4 步四条新例（§5.1 末段）后预期 **total=193、xfail 仍 1、WIRE asserted=190**。任何旧例变色即视为污染，回头改挂载位而不是改用例（`grep '" | "' testdata/cases.json` 现为 0 命中，故往行尾追加 `basis=` 不会撞上跨段 needle；163 条既有 needle 与候选后缀做过子串对撞，0 冲突） |
| 线差分 | 所有新用例同时进 `TestRegressionCases` 与 `TestRegressionOverWire`（内部绿≠线上绿，见既有教训） |
| 标准客户端不受扰 | 新出口是 `$/` 前缀方法，标准客户端不会调；能力只经 `capabilities.experimental.phpls`（[internal/lsp/types.go](file://~/Go/phpls-go/internal/lsp/types.go) 的 `Experimental any` + `omitempty`）通告，旧客户端按未知字段忽略。`initialize` 其余字段逐字不变 |
| 请求级缓存不越命 | `refSession` 由 `newRefSession` +1 / `close` −1 计成 `stats.refSessionsOutstanding`，**请求结束水位必须回到 0**（§5.2 M8/M9 已验其翻转能力）。它既是负控表计，也是线上漏 close 的可见信号 |

## 5. 验收（TDD：先红后绿，逐片负控）

### 5.1 新 fixture 与用例

`testdata/fixtures/memberdisc.php`（**已建**，成员名 `mdProbeMember` 与所有既有 fixture 不重名，避免污染整词面）：
`MDBase`（声明该法）、`MDChild extends MDBase`、`MDSibling`（同名独立类）、`MDConsumer` 里五种调用形状
—— `($v)->`（形状 A，`$v = (new MDBase);`）、`(($s))->`、`$b->`（对照组）、`($o)->` 兄弟类、`($c)->` 子类、
以及 `(new MDBase())->`（防止把非包裹括号也剥掉）。

§3.1 又补了 4 个 fixture 把口径钉住：
`memberhost1.php` / `memberhost2.php`（`Acme\HostOne\MDdup` 与 `Acme\HostTwo\MDdup` 各声明 `mdHostProbe`，跨命名空间同名宿主——专杀 §3.8 R1 的 map 随机性）；
`vendor/memberdep.php`（`Acme\VendorStub\MDVendorOrder::mdProbeMember`，依赖域切票已随 §3.4 落地）；
`membersort.php`（`Acme\Sort` 下把**长名宿主写在前面**，专供 §5.2 M11/M12 翻转排序键——只进 unit，不进 cases.json）。
配套 [internal/lsp/regress_test.go](file://~/Go/phpls-go/internal/lsp/regress_test.go) 的 `fixtureFiles(dir)`
把 `testdata/fixtures/vendor/*.php` 一起载入，两套 harness 共用（[internal/lsp/wire_regress_test.go:31](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L31)）。

已落地的用例（`testdata/cases.json` 182 → **189**，7 条内部/线两套同时进）：

| 用例 id | 断言 | 负控 |
|---|---|---|
| `def-paren-wrapped-receiver` | definition on `($v)->mdProbeMember(1)` 落到 `MDBase` 声明行 | §3.6 已跑 |
| `def-double-paren-receiver` | `(($s))->mdProbeMember(2)` 同解 | §3.6 已跑 |
| `refs-paren-wrapped-family` | `MDBase::mdProbeMember` 引用含 1/3/5/6 形状、**不含**兄弟 `($o)->mdProbeMember(4)` | §3.6 已跑 |
| `members-name-lookup-first-party` | `scope=first`：`exactCount=2`，含 `MDBase::mdProbeMember` / `MDSibling::mdProbeMember` / `first=true`，hay 内**无** `first=false`、**无** `MDVendorOrder` | 撤 scope 过滤 ⇒ 红 |
| `members-dependency-flagged` | 默认全回 `exactCount=3`，含 `MDVendorOrder::mdProbeMember` 且该行带 `first=false`（标记而非丢弃，§3.4） | `fp` 恒真 ⇒ 红 |
| `members-with-refs-family-only` | `host=MDBase, withRefs` `exactCount=1`：含 `refs=6` 与 `  ref memberdisc.php:26/50/56`；**不含**兄弟 `:44`、非 family 调用 `:17`、`MDSibling::mdProbeMember` 条目、`  ref memberdep.php` | 词面旁路 ⇒ 红 |
| `members-host-shortname-union` | `host=MDdup` 的 `exactCount=2` 且 hay 同时含 `HostOne` 与 `HostTwo`（§3.8 R1 核心） | 宿主回退退化 ⇒ 红 |
| `members-host-qualified-exact` | 限定名宿主 `exactCount=1`，含 `HostOne\MDdup::mdHostProbe`、**不含** `HostTwo` | 同上 |
| `members-truncated-counted` | `limit=1` 时 `exactCount=1` 且 hay 含 `total=3`、`truncated=true` | 去掉 `Truncated=true` ⇒ 红 |
| `ws-symbol-still-class-only` | **parity 守卫**：`workspace/symbol query=mdProbeMember` 仍 `absent`（新出口没偷改标准面） | — |

另有 5 条 **unit** 断言补 cases.json 覆盖不到的行为，见 [internal/lsp/members_summary_test.go](file://~/Go/phpls-go/internal/lsp/members_summary_test.go)：
`TestMembersExitSemantics`（短名宿主并集稳定 ×20、限定名精确、空结果序列化为 `"members":[]`）、
`TestMembersWithRefsCounters`（`membersQueries +1`、typed 计数确实变动、倒排 `terms/postings` 规模不变）、
`TestMembersRefSessionReleases`（先把 fixture 文档降级为 light，再断 `held>0` 与 `close` 后缓存清空，
并走一遍**生产路径** `onMembers` 断 `refSessionsOutstanding` 归 0）、
`TestMembersLimitBoundsRefWork`（`limit=1, withRefs` 只付 1 次 typed 过滤，全量付得更多）、
`TestMembersHostSortOrder`（§3.5 排序键：长名宿主写在前的 `membersort.php` 里，`Acme\Sort\SB` 必须按宿主限定名字典序占首条；
`kind` 过滤不改序不丢条、`kind:"property"` 回空数组；`mdProbeMember` 的前两条必须是一方、依赖域那条靠后）。
`membersSummary` 是两套 harness 共用的断言面，行格式即 §3.1/§3.5 的可见性承诺，逐字进 hay。

待落地（§8 第 4 步）：`_phpls` 溯源两条断言面 + 一条泄漏守卫，逐条写清断什么、进哪套 harness、为什么。

**harness 侧的改动是这套断言能成立的前提，不是附属品**：今天两套 harness **都看不见 `_phpls`**
（内部 `fillLocs` 只用 basename + 源码行文本，[regress_dispatch_test.go:123-131](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L123)；
线 `wireLocs` 只解 `uri` 与 `range.start.line`，[wire_regress_test.go:368-383](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L368)）。
所以：

- 内部：`fillLocs` 每行尾部追加 ` basis=<X>`（`l.Phpls==nil` 时不追加）。
- 线：`wireLocs` 多解一个 `_phpls.basis` 填进返回的 `Location`，其余不动 ⇒ **线这条路才是唯一真读 JSON 键名的断言面**，
  它必须进，否则"内部绿线上红"（键名写错、omitempty 丢了、指针没赋上）会重演 §5.2 M8 那一幕。
- 断言形式统一为**「同一行里 marker 与 basis 同时出现」**，例如 needle `oneBySn('m1'); basis=typed`。
  这样钉的是"哪条落点凭什么留下"，不钉行号（fixture 行漂了 marker 仍在），也不需要给 cases.json 加新 expect 键
  （loader 与 `checkExpect` 一律不动，只往 `testdata/cases.json` 追加条目）。
- 追加前后缀的安全性已核：`grep '" | "' testdata/cases.json` 为 0 命中（hay 的分段符不会被 needle 跨过），
  且我把全部 163 条 needle 与候选后缀串（`basis=typed` / `basis=fail-open` / `#decl=` / `#recv=` 等 9 个）做了子串对撞，**0 冲突**
  ⇒ 往行尾追加不可能让任何旧 needle 新命中，现有 189 例的通过集不受扰（负控见 §5.2 V3/V4）。

新用例（**3 条 references + 1 条 hover，189 → 193；四条都进两套 harness，预期 `WIRE asserted` 186 → 190**）：

| 用例 id | 请求 / 锚点 | 断什么 | 备注 |
|---|---|---|---|
| `refs-location-has-basis` | references @ `MDBase::mdProbeMember` 声明行（memberdisc.php:8） | contains：`return 'base'; basis=anchor`、`($v)->mdProbeMember(1); basis=typed`、`$b->mdProbeMember(3); basis=typed`、`(new MDBase())->mdProbeMember(6); basis=typed`、`($c)->mdProbeMember(5); basis=family`；**notContains：`basis=fail-open`、`basis=whole-word`** | 该锚点 6 条落点全部解得出类型、也没走预算回退 ⇒ 两条 notContains 是这条例的牙齿：任何"给没判定的落点统一喷兜底值"的写法当场翻红 |
| `refs-location-basis-failopen` | references @ `TypedBase::oneBySn` 声明行（typedref.php:7） | contains：`oneBySn('m1'); basis=typed`、`TypedBase::oneBySn('s1'); basis=typed`、`oneBySn('m4'); basis=fail-open`、`basis=anchor`；notContains：`basis=whole-word` | `m4`（typedref.php:30，`typed_unknown_factory()` 无返回类型）是仓库里唯一的 fail-open 锚，已由 `refs-member-typed-failopen-unknown-receiver` 钉住"保留"，这条钉住"保留的原因被说出来" |
| `refs-location-basis-wholeword` | references @ `class TypedBase`（typedref.php:5） | contains：`extends TypedBase basis=whole-word`、`new TypedBase() basis=whole-word`；notContains：`basis=typed`、`basis=family` | 类名走 [handlers.go:85-89](file://~/Go/phpls-go/internal/lsp/handlers.go#L85) 整词面，压根没进过滤器 ⇒ 必须标 `whole-word`，**它验的是 `collectRefsIn` 里"非 typed 路径整批打标"那半边**，与上两条互补 |
| `hover-trace-decl-vs-receiver` | hover @ `(new MagicChild($id))->getByName('a')`（newchain.php:79） | hay 尾部追加 `#decl=ZtRegress\Chain\MagicBase#recv=ZtRegress\Chain\MagicChild`；沿用既有 `contains:["__call"]` | 见下：这条例同时吃掉两个"短名冒充限定名"的错法，且**它证明 hover 侧确实给得出 markdown 里没有的信息** |

**needle 形状修正（落地时校准，上表写的是示意）**：`lineText` 交的是**整行原文**，后缀是往行尾追加，
所以 needle 必须是「整行原文（含行尾 `;` / `}` 等）+ ` basis=X`」，不能只截半句。逐条差异：

- `refs-location-has-basis`：`return 'base'; basis=anchor` 的整行是 `public function mdProbeMember($x) { return 'base'; }`
  ⇒ needle 用全行。5 条 contains、2 条 notContains 与原表一致。
- `refs-location-basis-failopen`：contains 补到 5 条（加声明行全行与 `$this->base->oneBySn('m3')`），
  `oneBySn('m4')` 的整行是 `return $u->oneBySn('m4');`。notContains 仍只 `basis=whole-word`。
- `refs-location-basis-wholeword`：contains 由 2 条扩到 4 条（`class TypedBase` / `class TypedSub extends TypedBase` /
  `$b = new TypedBase();` / `TypedBase::oneBySn('s1');`，均取全行）；notContains 额外加 `basis=anchor`，
  依据见 §3.2.1「落地校准」第 2 条。
- `hover-trace-decl-vs-receiver`：后缀串与 `contains:["__call"]` 与原表一致，未改。

四条落地后的基线（判据取舍一字未动，只增记账）：
`REGRESSION: pass=192 fail=0 xfail=1 xpass=0 todo=0 total=193` /
`WIRE: pass=189 fail=0 xfail=1 xpass=0 asserted=190 totalCases=193`
（188→192、asserted 186→190，与 §5.1 预测的 193/190 对齐）；两条 unit 全绿。


hover 那条的选材是算过的，不是随手挑的：`newchain.php` 在 `namespace ZtRegress\Chain`（:13）里
有 `MagicChild extends MagicBase`（:60），而 `getByName` 未声明、经 `__call` 兜住
（[receiver.go:527-533](file://~/Go/phpls-go/internal/semantic/receiver.go#L527)）⇒
`Class` 是短名 `MagicChild`，`Decl` 是 `MagicBase::__call`。而 `Entry.Parent` 存的是**宿主短名**、
`Entry.Qualified` 才是限定名（[index/file.go:106](file://~/Go/phpls-go/internal/index/file.go#L106) `Parent: d.Name, Qualified: qual`）。
所以 needle 写成限定名后：`declClass` 若误取 `Decl.Parent` 得 `MagicBase` ⇒ 红；
`receiverClass` 若误取 `Result.Class` 得 `MagicChild` ⇒ 红。
顺带记一笔对实验设计更要紧的事实：该位点现有 markdown 只有
`method getByName — method of \`MagicChild\`` + `__call 魔术分派`（[server.go:384-391](file://~/Go/phpls-go/internal/lsp/server.go#L384)），
**限定名宿主与"成员是继承来的"这两比特在 markdown 里根本不存在** ⇒ `Hover._phpls` 是桥独占信息的具体候选，
第三轮"桥独占 0"的瓶颈有一条可能就在这儿。

内部 harness 的 hover 分支今天只回 markdown（`HoverByteOff`，[server.go:540-551](file://~/Go/phpls-go/internal/lsp/server.go#L540)），
所以要给内部一条等价出口：加 `hoverTraceByteOff(uri, off) (md string, tr *hoverTrace, ok bool)`，
[regress_dispatch_test.go:20-27](file://~/Go/phpls-go/internal/lsp/regress_dispatch_test.go#L20) 的 hover 分支把 `#decl=…#recv=…` 追加到 `sm.text` 尾部（`tr==nil` 时不追加）。
线 harness 读 `result._phpls`，无需新代码路径。
**追加前已核对**：97 条 hover 例的 13 个 notContains needle（`Void` / `class property` / `局部变量` …）
无一是我后缀串的子串，追加不会让它们误判。

两条 **unit**（cases.json 覆盖不到的行为）：

1. `TestNoTraceKeyOnUntouchedExits`：把 `definition` 与 `workspace/symbol` 的响应经
   `rawJSON`（[harness_api.go:331](file://~/Go/phpls-go/internal/lsp/harness_api.go#L331)）序列化，断输出里**不含 `_phpls` 子串**。
   - definition 那半边**有鉴别力**：它确实走 `locOf`（[harness_api.go:31](file://~/Go/phpls-go/internal/lsp/harness_api.go#L31)、
     [handlers.go:198](file://~/Go/phpls-go/internal/lsp/handlers.go#L198)）⇒ V4 能把 `"_phpls":null` 或带值字段逼出来。
   - `workspace/symbol` 那半边**只对"键名 / omitempty 丢失"有鉴别力**（此条随 V4 实测修正，原稿写"完全无鉴别力"是错的）：
     位点值确是就地字面量构造（[symbols.go:113-120](file://~/Go/phpls-go/internal/lsp/symbols.go#L113)），挂载位下沉不会让它带值；
     但 `WorkspaceSymbol` 内嵌 `Location`（方案 A 的共享承载位），**去掉 `omitempty` 就序列化出 `"_phpls":null` 空壳**，V4 实测这里同样翻红。
     所以它钉得住"标准出口不该多出这个键"，钉不住"值泄漏"——这半边不计入"已钉住值泄漏"的账。
     （`ws-symbol-still-class-only` 断的是符号种类，挡不住字段泄漏，两者不能互相顶替。）
   - **锚点必须取调用侧**：首版把 definition 锚在 `mdProbeMember` 的**声明位**上，那里 `definitionLocs` 返回 `null`，
     "不含 `_phpls`"就成了恒真空话 ⇒ V4 首轮全绿。改锚到 `return ($v)->mdProbeMember(1)` 并加前置断言
     （响应里必须出现 `"uri"`，否则 `t.Fatalf` 直接判"泄漏断言会恒真"）后才具备翻转能力。
     与 §5.2 M8 的首版假绿同构：**"不含某键"这类断言必须自带非空前提**，否则它只是永绿装饰。
2. `TestMembersRefBasisMatchesReferences`：同一锚点（`MDBase::mdProbeMember`）分别走 `$/phpls/members{withRefs}`
   与 `textDocument/references`，断两处逐位点 basis 相等。
   **不写这条，members 侧的 basis 就完全无人看守**——§5.1 已决定 `membersSummary` 行格式本片不改（避免搅浑 6 条 members 例），
   于是 `refs.items[*].basis` 不进任何子串 hay，只有这条 unit 读结构体能翻红（V7）。

### 5.2 负控

**§3.6 已跑**：把 `stripLeadKw` 退回「只吃左括号」⇒ 恰好 3 例转红，
两套 harness 同时体现（`REGRESSION: pass=178 fail=3` / `WIRE: pass=175 fail=3 asserted=179`），其余例不受扰 ⇒ 钉的是语义不是口径巧合。
另注：中途试过「完全不剥括号」的更强口径，结果 `hover-newexpr-*` 与 `completion-newexpr-receiver` 共 5 例转红
——说明左括号剥除本身是既有形状依赖的行为，**成对剥**才是最小改动。

**§3.1 已跑（13 个变异，逐个改码 → 跑三套 → 还原）**：脚本与原始输出随片归档在
[testdata/agent/results/2026-12-18-round4/negative-controls.py](file://~/Go/phpls-go/testdata/agent/results/2026-12-18-round4/negative-controls.py)
与 [negative-controls.txt](file://~/Go/phpls-go/testdata/agent/results/2026-12-18-round4/negative-controls.txt)
（脚本就地改写 `internal/lsp/{members,typed_refs}.go` 再还原，`atexit` 兜底；跑完 `md5sum` 对得上）。

| 变异 | 位置 | 内部 harness | 线 harness | unit |
|---|---|---|---|---|
| M1 撤掉 `scope=="first"` 过滤 | `members.go` | `members-name-lookup-first-party` | 同 | — |
| M2 去掉 `res.Truncated = true` | `members.go` | `members-truncated-counted` | 同 | — |
| M3 `res.Members` 改用 nil 切片 | `members.go` | 全绿（**符合预期**：`exactCount` 对 nil 与 `[]` 同判） | 全绿 | `TestMembersExitSemantics` + `TestMembersHostSortOrder` |
| M3b `refs.items` 改用 nil 切片 | `members.go` | 全绿 | 全绿 | 全绿 —— **唯一未钉住的一条，见下** |
| M4 `fp` 恒真（依赖域标记失效） | `members.go` | 2 例：`members-dependency-flagged` + `members-name-lookup-first-party` | 同 2 例 | `TestMembersHostSortOrder` |
| M5 宿主短名回退退化（R1 复原） | `members.go` | `members-host-shortname-union` | 同 | `TestMembersExitSemantics` |
| M6 members 本地绕过 typed 过滤 | `members.go` | `members-with-refs-family-only` | 同 | `TestMembersWithRefsCounters` + `TestMembersLimitBoundsRefWork` |
| M7 家族集合置空（共用过滤路径） | `typed_refs.go` | **7 例**：members 例 + `refs-member-typed-*` 4 例 + `refs-paren-wrapped-family` + `refs-const-decl` | 同 7 例 | `TestMembersRefSessionReleases` |
| M8 `onMembers` 不 `defer rs.close()` | `members.go` | 全绿 | 全绿 | `TestMembersRefSessionReleases`（**补水位前全绿**） |
| M9 `close()` 变空操作 | `typed_refs.go` | 全绿 | 全绿 | `TestMembersRefSessionReleases` |
| M10 取消 `limit` 前截断 | `members.go` | `members-truncated-counted` | 同 | `TestMembersLimitBoundsRefWork`（`limit=1 仍付了 3 次`） |
| M11 撤掉宿主字典序键 | `members.go` | 全绿 | 全绿 | `TestMembersHostSortOrder`（**补 fixture 前全绿**） |
| M12 撤掉 first-party 优先键 | `members.go` | 全绿 | 全绿 | `TestMembersHostSortOrder`（同上，另加一段域序断言） |

M7 一次打断 7 例（含 4 条纯标准面用例）⇒ 新出口确实与标准 references 共用同一条判定，§2 红线三成立。
M3/M8/M11/M12 里"harness 全绿"是**分工不是漏洞**：形状、水位、顺序都不进子串断言面，但各有 unit 可翻转。

**三条首轮假绿，都是靠变异才发现的**（这正是要跑负控而不是只跑绿测的理由）：

1. **M8**：`TestMembersRefSessionReleases` 原先只对**自建** session 断言 close 的效果，`onMembers` 漏掉 close 无任何可观测差异。
   修法是给不变量装表计——`newRefSession` +1 / `close` −1 的 `refSessionsOutstanding`，既进 unit 断言也进 `$/phpls/stats`（线上可见）。
2. **M11/M12**：排序键当初没有任何料能翻转它——fixture 里同名成员的宿主恰好按扫描顺序就是正确顺序。
   补 `membersort.php`（长名宿主**故意写在前面**）+ 一段域序断言后才可测。
3. **M3b（未修复，按口径登记）**：`refs.items` 的 `[]` 而非 `null` 在 fixture 规模上**造不出反例**——
   非超预算路径上 `items` 恒含锚点自身（永不为空），唯一产出空数组的超预算分支要 >2 000 候选或 >400 文件，语料级才够。
   所以那半边只是实现约定，对客户端的承诺改为读 `refs.budgetSkipped`（§3.1 空值口径）；
   `members` 顶层的 `[]` 则由 M3 证明真被钉住了。与其写一条永绿的断言充数，不如标出它测不到。

还原后三套全绿：`REGRESSION: pass=188 fail=0 xfail=1 total=189` / `WIRE: pass=185 fail=0 asserted=186` / 5 条 unit 全绿。

**已删除的断言（同样要入档）**：首版 `TestMembersWithRefsDoesNotMutateIndex` 在 `ensureDoc` 泄漏变异下**不转红**——
fixture 的 URI 是相对的（`file:///testdata/fixtures/...`），`ensureDoc` 直接 no-op；扫描态文件本就在 `s.docs` 里，
"docs 数不变"是恒真命题。按本节口径报"无鉴别力"并把该断言**移除**，测试更名 `TestMembersWithRefsCounters`，
只留能真正翻转的半边（`membersQueries +1`、typed 计数变动、`terms/postings` 规模不变）。
鉴别力边界已写进测试注释，而不是留着一条永绿的断言充数。

**§3.2 溯源字段的负控（预登记 7 条变异，跑法同上：就地改码 → 跑三套 → 还原 → `md5sum` 对齐）。
脚本与原始输出随片归档在
[testdata/agent/results/2026-12-18-round4/negative-controls-v.py](file://~/Go/phpls-go/testdata/agent/results/2026-12-18-round4/negative-controls-v.py)
与 [negative-controls-v.txt](file://~/Go/phpls-go/testdata/agent/results/2026-12-18-round4/negative-controls-v.txt)
（就地改写 `internal/lsp/{typed_refs,handlers,types,server,members}.go`，`atexit` 兜底，跑完 5 个文件 `md5sum -c` 全 OK）。
实测列已回填，与预登记不符的三条（V2 / V3 / V5）**逐条写明差异，不改判据口径。**

| 变异 | 位置 | 内部 harness（预测 → 实测） | 线 harness（预测 → 实测） | unit（预测 → 实测） |
|---|---|---|---|---|
| V1 三条 fail-open 分支记账成 `basis="typed"`（**判定一字不动，只改记账**） | `typed_refs.go:288/293/297` | `refs-location-basis-failopen` → **同，1 例红** | 同 → **同，1 例红** | — → 全绿 |
| V2 `typed`/`family` 分叉写反（`recv.Qualified == host.Qualified` 恒判 false） | `typed_refs.go:302` | `refs-location-has-basis` → **多红一条**：`has-basis` + `basis-failopen`（typed 全退化成 family，后者的 3 条 typed contains 同时失配） | 同 | — → 全绿 |
| V3 JSON tag `_phpls` 写成 `phpls` | `types.go:13-16` | **预期全绿 → 全绿**（结构体不经 JSON） | 3 条新例全红 → **同，3 例红**（"内部绿≠线上绿"的复现装置成立） | 预测 — → **实测 `TestNoTraceKeyOnUntouchedExits` 红**：那半边的反向自检（references 必须带得出键）顺带把线侧键名也钉住了，属**计划外多红** |
| V4 挂载位从 `references()` 下沉到 `locOf`，并去掉 `omitempty` | `handlers.go:14-27` | **预期全绿 → 全绿** | 预期全绿 → 全绿 | `TestNoTraceKeyOnUntouchedExits` → **红（两处 error 都触发）**：definition 出口带值 + workspace/symbol 出 `"_phpls":null` 空壳 |
| V5b 未判定落点统一兜 `whole-word`（缺键 → 喷 `"whole-word"`）＝原预登记的 V5 | `handlers.go:150-157` | 预测 `has-basis` + `basis-failopen` 的 notContains 红 → **实测全绿** | 预测同 → **全绿** | 预测 — → 全绿。**等价变异，见下** |
| V5a 非类型出口不记账（撤掉 `markFile` 的批量打标，真造出"缺键"） | `typed_refs.go:182-189` | 预测 — → **`refs-location-basis-wholeword` 红** | 同 → **同，1 例红** | — → 全绿 |
| V6 hover 的 `declClass` 误取 `r.Decl.Parent`（短名）、`receiverClass` 误取 `r.Class`（短名） | `server.go` `hoverTraceOf` 挂载处 | `hover-trace-decl-vs-receiver` → **同，1 例红** | 同 → **同，1 例红** | — → 全绿 |
| V7 basis 在 references 与 members 两处各算一套（members 侧不读 `rs` 回执） | `members.go:255-258` | **预期全绿 → 全绿**（`membersSummary` 行格式本片不改 ⇒ basis 不进 hay） | **预期全绿 → 全绿** | `TestMembersRefBasisMatchesReferences` → **红** |
| V8（跑后补登记，非预登记）声明侧 family 分支取值改成 `whole-word` | `typed_refs.go:314` | 预判"测不到" → **全绿** | 预判"测不到" → **全绿** | 预判 — → 全绿 ⇒ 见下"无鉴别力登记"，该分支现有 fixture 走不到 |

还原后三套全绿，与落地基线一致：`REGRESSION: pass=192 fail=0 xfail=1 total=193` /
`WIRE: pass=189 fail=0 xfail=1 asserted=190` / 2 条新 unit 全绿。

**V5 拆成 V5a / V5b 的来由（等价变异登记，不是断言强度不足）**：
`markFile` 已给全部非类型出口（属性 `PropRuns`、函数内变量、文件级变量、四道预算回退的整词面）批量打完标，
所以**一次 references 响应里不存在"未记账"的落点** ⇒ 「缺键」与「兜 `whole-word`」在 fixture 规模上产出逐字节相同的 JSON，
预登记的 V5 是**等价变异（equivalent mutant）**，翻不了红不代表记账没被钉住。
真正有鉴别力的那半边是 V5a：撤掉记账 ⇒ 整词例当场红。两条一起入档，避免"V5 全绿"被读成"缺键口径没测"。

**第四轮负控抓到的自身缺陷（V4 首轮全绿）**：V4 第一轮 harness 与 unit 全绿，
**问题在我的断言、不在实现**——definition 锚点当时选在 `mdProbeMember` 的**声明位**，那里 `definitionLocs` 返回 `null`
（一次探针实测 `def=null refs=6`），"响应不含 `_phpls`"于是恒真。改锚到调用侧 `return ($v)->mdProbeMember(1)`
并补"必须含 `"uri"`"前提后，V4 才如预登记翻红。
这轮再次印证本节开头那句：负控的价值不只在验实现，更在验**测量工具**；
凡"断言某键不存在"必须自带"该响应非空"前提（与 M8 / M11 首轮假绿同构）。
V4 / V7 不进子串面、只有 unit 能翻的分工结论不变，实测已核实。

其余判读，跑前写明、跑后未改：

- **无鉴别力登记（已跑成 V8，不止是推断）**：`family` 有两条来源，
  接收者分支（[typed_refs.go:305](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L305)，`subShared` / `($c)->` 两条现成例）与
  **同名成员声明位点分支**（[:307-314](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L307) `declaredMemberHost`）。
  后者的"被保留"要求**子类重复声明同名成员**，而 `TypedSub`（typedref.php:11）与 `MDChild`（memberdisc.php:11）都是空的、
  唯一存在的重复声明（`TypedOther::oneBySn`、`MDSibling::mdProbeMember`）都在族外必然被滤掉
  ⇒ **V8 实测**：把 :314 的 `basisFamily, ci.Qualified` 换成 `basisWholeWord, ""`，
  `REGRESSION pass=192 fail=0` / `WIRE pass=189 fail=0` / 2 条 unit 全绿＝**该分支在现有 6 个 fixture 上根本走不到**。
  要钉它得给 `MDChild` 补一条 `mdProbeMember` 声明（改 fixture 是下一轮的事，本轮不动），
  在此之前该分支按 §5.2 口径记为**测不到**，不允许用一条"family 一定出现"的弱断言冒充钉住。
- 同理不写、只登记：**逐响应 `budgetSkipped` 归因**（响应级 `whole-word` 的 (b) 类）。
  `$/phpls/stats` 计数器是进程累计（[stats.go:70-77](file://~/Go/phpls-go/internal/lsp/stats.go#L70)），
  fixture 规模下也触发不了四道预算（>2 000 候选 / >400 文件），语料级才够——与 M3b 是同一类"造不出反例"。

### 5.3 效果实测（不是断言，是取证）

**§3.6**（legacy-cms，重建 `/tmp/phpls-server` 后）：见 §3.6 表——definition 由 `null` 变 `Policy.php:282`；
`AgencyLogic.php:640` 引用 4→3、`FinanceCommission.php:353` 10→9、`Auser/Order.php:656` 6→5，
三个结果集里被削掉的正是同一条 `PolicyLogic.php:2152` 泄漏；残留 `InsurerClaimController.php:52` 属设计内 fail-open。

**§3.1**（legacy-cms，8382 文件 / 101 195 条目；命令集 `probe-commands.json`，两轮水线全量落在
`testdata/agent/results/2026-12-18-round4/probe-evidence.txt`）：

1. `$/phpls/members {name:generateQueryParams, scope:first}` → **total=55 / ret=55 / 9ms**，而 `workspace/symbol` 同名 **0 hits**（§1 缺口坐实）；
   逐条 `host` 是限定名（`Api\Controller\Auser\Order`、`Acme\Insurance\Model\Order` …），agent 可直接读不用反推命名空间。
2. `withRefs=true` → 整词面 `wf=212` 收窄为 `Auser\Order` 5 / `Claim` 15 / `Order` 31 / `Policy` 20（`dropped` 依次 207/197/181/192），
   即 §15 抱怨的"212 条噪声"变成每条宿主各自的闭合子集；55 条全带 refs **545 ms**，106 条（`pagingQuery`）**723 ms**。
3. **`limit` 口径修正的读数**：同一条 `{limit:1, withRefs:true}` 修正前 579 ms / 贡献 55 次 typed 过滤，
   修正后 **241 ms / 贡献 1 次**；整轮 `typedRefQueries` 由 55+55+106=216 降为 55+1+106=**162**，
   而返回内容与修正前逐字节一致（refs 计数未变）——省掉的是纯粹为丢弃条目做的判定。
4. `refSessionsOutstanding` 跑完 5 次查询（含 `hostFamily` 自建 session、162 次 typed 过滤）后为 **0**，
   `files/symbolEntries` 栅栏逐字不变 ⇒ §3.8 第 3 条的请求级生命周期与 §4 只读铁律在**产线路径**上成立，不只是 unit 断言。
5. 宿主序改成字典序后 `Acme\Insurance\Model\Policy` 从 6/55 变 **31/55**——这条写在 §3.5 作为"两序皆无据"的证据，
   不是回退信号：本轮不拿名次当指标。
6. 采集过程中两次**锚点误置**（`def` 落在 `$where` 列、`references` 落在 `function` 关键字内）被闸门读成"能力缺失"，
   重算 token 列后才是有效答案（`Policy.php:282` / 902ms、refs 3 hits）；教训与正确锚点写在证据文件「锚点口径说明」段。

**§3.2 溯源字段（2026-12-18 落地后，legacy-cms 产线二进制 `/tmp/phpls-server` + `/tmp/phpls-probe`，只读查询）**：

1. **桥侧零改动即透传**：references 的响应经 probe 的 `json.RawMessage` 原样出 stdout，
   落点带 `"_phpls":{"basis":…,"receiver":"Acme\\…"}` 实测可见（definition 同位点也带得出 `SettlementAgencyBill.php:205`）。
2. **声明锚点 `app/insurance/Logic/AgencyLogic.php:640`（`generateQueryParams`）→ 3 hits，三种 basis 同框**：
   `AgencyLogic.php:640 basis=anchor`（声明自身）、
   `AgencyController.php:670 basis=typed receiver=Acme\Insurance\Logic\AgencyLogic`、
   `InsurerClaimController.php:52 basis=fail-open`。同轮 `$/phpls/stats` 差量
   `typedRefQueries=1 / typedRefDropped=209 / refSessionsOutstanding=0`
   ⇒ 词面 212 里过滤掉 209，而**留下的每条都自报凭什么留下**；§5.3 §3.6 那条"4→3 + 残留属设计内 fail-open"的旧叙述，
   现在由字段自己说出来，不再需要读 spec 才知道 52 行是放宽留下的。
3. **调用锚点 `admin/Controller/LegacyDeptController.php:74`（`$model->pagingQuery(...)`）：同一条查询，开没开文档给出两个世界。**

   | 前置 | hits | basis 分布 | `typedRefQueries` | `typedRefDropped` |
   |---|---|---|---|---|
   | 未 `didOpen`（纯扫描态） | **205** | 205×`whole-word` | 0 | 0 |
   | 已 `didOpen` | **9** | typed 4 / fail-open 3 / family 1 / anchor 1 | 1 | 196 |

   根因**不是** ThinkPHP 的 `$model` 解不出类型（我先这么写错了，实测推翻）：`didOpen` 后同位点 `receiver` 稳定给出
   `Acme\Insurance\Model\SettlementAgencyBill`，说明 `ReceiverClass` 解得出来。真正的闸门在
   [typed_refs.go:69-70](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L69)——
   `memberHost` 在**调用侧**要求 `d.f != nil`（AST 在场），扫描态文档没有 AST 就直接 `return nil,false`，
   于是压根不进过滤器（(c) 类 whole-word）。**声明侧不受影响**：`declaredMemberHost` 用 `FileIndex.Entries` 判定，
   所以上面第 2 条的声明锚在纯扫描态就能出 anchor/typed/fail-open。
   - 记账口径是对的：205×`whole-word` 如实在告诉 agent"这是一张词面，不是闭合类型集"，**没有谎报成 typed**。
   - 但这是一条**桥可用性缺口**：agent 若不调 `didOpen`，调用点的 references 永远是整词噪声。
     修法候选是让调用侧借用 `candDocFor` 那套"临时解析、用完即 Close"（§4 只读铁律允许），
     它会**改变取舍结果**（205 → 9），属判定变更而非记账变更 ⇒ 另开一片、自带新例，本轮不动（§4 基线逐字不动优先）。
     已登记为 roadmap 第五轮题型素材与下一片候选。
4. **hover 侧 `_phpls` 同样产线可见**：`LegacyDeptController.php:74` 的 hover 给出
   `{"declClass":"Acme\Insurance\Model\SettlementAgencyBill","receiverClass":"Acme\Insurance\Model\SettlementAgencyBill"}`，
   而 markdown 只有 `method pagingQuery — method of \`SettlementAgencyBill\`` ⇒ 限定名这一比特确实在 markdown 之外（§5.1 的判断在语料上同样成立）。

## 6. 第四轮预登记判据（跑前先钉死，跑后不得改）

**为什么不能重跑 T1**：T1 gold-v3 113 闭合集上，桥组并集已中 107，剩余全部空间只有 6 点；
即便桥组拿到那 6 点，逐 rep 中位召回最多 +5.3pp，恰好压着 +5pp 阈值，n=5 下必然被噪声吃掉。
故第四轮的判别题必须是**候选面 >> 可全读容量**的新题（第二轮 AB-PROTOCOL 增量第 5 条正是这条教训）。

| 项 | 内容 |
|---|---|
| 新题 T5 | legacy-cms 一方代码：`generateQueryParams`（调用 174 处 / 声明 55 类）与 `pagingQuery`（130 / 81）择一，题目＝列出**真正落到某个指定宿主类家族**的全部调用点。金标由「全仓词元扫描 + 逐点人工核实」闭集生成，**先于**跑实验冻结（复用 T1.v3 的七步审计法） |
| 组别 | T5 n=3×2 组（bare / bridged），提示词逐字沿用 round3 派生法，仅换题号与工作目录 `/tmp/ab4` |
| 判据① | 桥独占命中点 ≥ **2** 个（大面题里给足容错，但不降到 1） |
| 判据② | Δrecall 中位 ≥ **+10pp**（大面题的裸组基线预期显著低于 T1 的 0.89） |
| 判据③ | token 比 / tool_uses 比 ≤ 裸组 × **0.7**（桥在此题型应明显省力，0.85 太松） |
| 停止规则 | ①②同时落空 ⇒ agent 轴第二次证伪，**回到 A 并冻结 agent 特性**，不再追加轮次；只落空 ① ⇒ 记「无独占信息但有省成本效应」，交用户判是否转编辑器侧价值 |
| 禁止事项 | 不得在跑完后调阈值、换金标版本或加 rep 凑显著；需要改动即视为新一轮，另立 spec |

## 7. 风险

1. **扩展出口变成私有 DSL**：一旦标准面之外的入口超过 3 个，编辑器和 agent 两套心智会分叉。控制方式＝本 spec 只开 1 个请求 + 1 组附加字段，其余需求（列名索引等）各自单独立 spec 与单独闸门。
2. **`withRefs` 组合查询的延迟**：55 个声明 × 类型过滤最坏是 55 次引用扫面。护栏＝复用 typed-member-refs 的四道预算常量，超预算 `budgetSkipped=true` 并只回声明位点。
   **实测已收敛**：首版确实踩中此风险（单条 12.5s），根因不是"55 次扫面"这个算法事实，而是缓存作用域放错层（§3.8 R2）；
   改成请求级 `refSession` 后 55 条 523ms / 106 条 763ms。残余风险＝词面规模再上一个数量级（>2 000 候选或 >400 文件）时
   退化成整词面并由 `refs.budgetSkipped` + `stats.membersRefSkipped` 显式声明，不静默。
3. **一方/依赖划分过窄**（硬编码目录名）：真实语料若用 `libraries/`、`third_party/` 会被误判为一方。影响仅为排序与标记，不影响正确性；登记为后续可配置项。
4. **溯源字段被误读为契约**：`_phpls.basis` 的取值是判定过程的副产物，不是稳定枚举承诺。文档写明"客户端须容忍新增取值"，
   且**不把取值集写进 `capabilities`**（§3.2.2 末段）。反过来说服编辑器的东西也更少：`basis` 只进 references / hover 的附加键，
   标准语义与标准字段一个不动。取值以后会增（`whole-word` 已注定要拆，§3.2.1 口径第 3 条），代理位客户端读法要按未知即"无背书"处理。
5. **T5 金标自身的完备性**：大面题的人工核实成本高于 T1。若核实不干净，判据②会被污染成假的低召回——沿用「报准确率前先修测量工具」，金标先跑负控（把已知的兄弟类调用混进答案应被判 miss）。

## 8. 落地顺序（每步独立可停）

1. ✅ `internal/semantic/receiver.go` 括号断链修复 + `memberdisc.php` fixture + 双 harness 3 例（含负控）。
2. ✅ `$/phpls/members` 请求（先不带 `withRefs`）+ probe `query` 出口 + `Experimental` 能力广告 + `ws-symbol-still-class-only` parity 守卫。
3. ✅ `withRefs` 组合 + 预算护栏 + stats 计数（`membersQueries/membersTruncated/membersRefSkipped/refSessionsOutstanding`）
   + `fixtureFiles` 载入 `testdata/fixtures/vendor/` + 宿主解析确定化（§3.8 R1/R2 全片，含 8 个变异负控）。
4. ✅ `Location._phpls.basis` / `Hover._phpls` 溯源（2026-12-18 落地）：五值记账 + `refSession` 溯源账本 +
   `classifyCandidateRef`（原 `keepCandidateRef`，改签名带出分支身份）+ references 唯一挂载位 + hover 的
   `declClass`/`receiverClass` + members 侧同源回执。验收 4 例 + 2 unit 全绿，基线
   `REGRESSION 192/0/xfail1/193` 与 `WIRE 189/0/asserted 190`；负控 **V1–V8（V5 拆 a/b）** 已跑完并回填 §5.2，
   脚本与原始输出随片归档。与预登记的差异共 4 处，全部登记在 §5.1 末段与 §5.2 表内，未回改判据：
   V2 多红一条、V3 多翻一条 unit、V5b 是等价变异（改由 V5a 承担鉴别力）、V4 首轮全绿源于**我的断言缺非空前提**（已修）。
   **唯一未闭合项**：§3.2.4 要求的 VS Code / NetBeans 人工补验本机做不了（无 VS Code、`extension/node_modules` 未装），
   flag 语义已就地收窄为"服务端会发这个键"；补验失败即把 `refsBasis`/`hoverTrace` 置 false。
   约束照 §3.2 全部守住：只挂已算出的信息，未为凑字段多解析一遍；`workspace/symbol` 与 definition 不带值。
   **AB-PROTOCOL 更新**（未做，**要人工定夺**）：在 `testdata/agent/AB-PROTOCOL.md` 的「桥的用法」段
   （现 :46-55，references 那条之后）补 `_phpls` 读法——
   只写"取值含义 + `fail-open` 表示该条无类型背书、不得当闭合集用、未知取值按无背书保守处理"，
   不写任何"该选哪条"的导向。把读法写进桥组说明书，等于第五轮的桥组比裸组多一张表，
   §6 判据①的"桥独占"归因要从"桥的能力"改成"桥 + 说明书"。本轮不改 §6 的预登记判据，
   改动只登记在这里，第五轮派生法文件里必须同步留痕。
5. T5 金标生成与冻结 → 第四轮跑数 → 按 §6 判定并回填 roadmap §16。

第 1–4 步已全部落地（第 4 步只剩 §3.2.4 的编辑器人工补验，用户 2026-12-18 判"先不做"）；
剩下的第 5 步是取证，不是协议片。
第 4 步不影响第 5 步能否开跑（T5 靠 `members + withRefs` 已可发现候选面），
但"agent 是否知道某条引用是 typed 还是 fail-open"这一归因自本片起**可用**，
故第五轮的归因口径以 `Location._phpls.basis` 存在为准并在 roadmap §16 之后的轮次记录里声明。

**第 4 步落地当天取证又翻出一条判定缺口（§5.3 第 3 条：调用锚在扫描态压根不进过滤器，205×`whole-word` vs 开文档 9 hits）**，
它属**判定变更**、不在本片范围内做，2026-12-18 13:13 起按下表派工；写边界互不重叠，`testdata/cases.json` 与
`internal/lsp/{typed_refs,handlers}.go` 只有一票能动：

| 切片 | 归属 spec | 内容 | 性质 |
|---|---|---|---|
| 6 | 新片 `docs/spec-anchor-ast-gate.md` | 调用锚借用 `candDocFor` 的"临时解析、用完即 Close"，让扫描态文档的调用点也进类型过滤 | **判定变更**（§4 基线逐字不动的豁免需在此片单独申报），旧例变色要逐条报 |
| 7 | 新片 `docs/spec-request-side-filters.md`（本文 §3.3 落地） | 标准 `references` params 上读 `_phpls:{scope:"first"}`，第一版只做 references + 只做 scope | 出口加宽，不改判定 |
| 8 | 新片 `docs/spec-table-ownership-index.md` | 真·表名→宿主模型 1:N 索引（今天只有 `semantic.tableToClass` 的名字变形，无索引） | 新能力，喂第五轮 T4 类题型 |
| 9 | 新片 `docs/spec-hover-nb-wording.md` | hover 措辞对齐 NB 的 ```` ```php ```` 围栏与 `, declared in <file>` 尾串 | parity 加宽；要论证它与已落地的 `Hover._phpls` 是否互为冗余 |

`whole-word` 取值拆分（§7 风险 4 已预告"注定要拆"）**先取证后定**：另一票正在
`testdata/agent/results/2026-12-18-basis-taxonomy/` 量三类成因（非成员旁路 / 预算与锚点 declined / 变量与属性路径）
在真实语料上的占比，量完再决定拆几档、要不要新计数器。

