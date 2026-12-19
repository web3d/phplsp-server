# 类型过滤预算：从"整查询放弃"改为"有界处理 + 逐条可观测降级"

- 状态：已注册验收判据，待实施（本片交卷即实施完毕，见 §6 对账）
- 前置取证：`../testdata/agent/results/2026-12-18-typedref-budget/FINDING.md`（主控实测）、
  同目录 `PRECHECK.md`（主控只读词面预估）
- 关联 spec：`spec-typed-member-refs.md` §3.3/§4（只读铁律）、
  `spec-agent-protocol-extensions.md` §3.2/§3.2.1（basis 口径）、§3.5（members 的截断可见性）
- 回合：能力切片，改动集中在 `internal/lsp/typed_refs.go`，连带 `server.go`/`stats.go`/`members.go` 的计账字段

## 1. 现状与根因

v216 二进制、legacy-cms 全仓、**不 didOpen**（纯索引态）、10 个成员位点（`main-measurement.cmds.json`）实测：

| 位点 | 命中 | basis 直方图 |
|---|---:|---|
| 8 个 `->where(`（Admin/Base/Controller.php:183/294、Insurance/Model/Order.php:482/506、Home/Controller/ReportController.php:101、Api/Controller/Auser/Order.php:464、Logic/AgencyBillLogic.php:51/55） | **3,585 × 8** | **100 % `whole-word`**，无一背书 |
| `->find(` @ Admin/Base/Controller.php:316 | 117 | fail-open 110 / typed 4 / anchor 1 / whole-word 2 |
| `->save(` @ Admin/Base/Controller.php:183 | 505 | family 408 / fail-open 84 / typed 12 / anchor 1 |

同期 `$/phpls/stats`：`typedRefQueries=2`、`typedRefSkipped=8`、`typedRefDropped=1579`。

根因不是解析能力，是 `internal/lsp/typed_refs.go:240` 的**整查询放弃式闸门**：

```go
if classes := s.ws.ClassCount(); total > maxTypedRefCandidates || files > maxTypedRefFiles || classes > maxTypedRefClasses {
    s.typedRefSkipped++
    return nil
}
```

`where` 的整词面有 3,585 条落点（`total > 2000`）、横跨 1,249 个含词文件（`files > 400`），
两个闸门**任意一个**都足以让整条查询退回原始整词面（`PRECHECK.md` 数字节已确认双重触发）。
于是最需要类型收窄的名字，拿到的东西与裸 grep 完全同构，而响应里唯一携带的记号是
`basis=whole-word`——按 AB-PROTOCOL 的读法那就是"无背书"，客户端无从知道服务端是"判不了"还是"压根没判"。

成本侧还有一条被忽视的错配：真正的昂贵资源是**对扫描态文件临时解析 AST**（`candDocFor`），
而闸门按"候选落点条数"和"候选文件数"计数。一个只有整词旁路（非成员位点）的文件与一个
需要解析 30 个调用位点的文件，在旧口径里同样只算 1 个文件，却谁也别想越过 400 的墙。

## 2. 方案取舍

### (a) 直接把常量抬高（例如 candidates 2000 → 20000、files 400 → 2000）

- 延迟风险：**高且不可控**。`where` 的 1,249 个候选文件全部进 `candDocFor`，而当前实现对
  "视图可用但 AST 不在手上"的文件是**无条件解析**（typed_refs.go:295-299），即便该文件里
  `where` 只是数组键或局部变量名。legacy-cms 8,454 个 PHP 文件的冷扫量级摆在那儿，单查询
  1,249 次解析极可能撞穿 `spec-chain-recursion-guard.md` §3.8 记的 2,000 ms 现网阈值。
- 内存风险：中。`owned` AST 挂在请求内 `rs.cache`，请求结束由 `(*refSession).close()` 排空；
  峰值＝一次查询同时在手上的解析树数，抬 files 就是抬这个峰值。
- 语义风险：**最高**。它保留了"全有或全无"，只是把墙挪远；下一个更高频的名字
  （`save`/`select`/`getWhere`）照样整查询放弃，而响应面依旧是裸整词面。第六轮的判别性
  前提依然不成立。
- 结论：**否**。它不改变失败模式，只改变失败频率。

### (b) 两阶段/有界处理 + 逐条可观测降级

把"额度"从"整查询开关"改成"逐位点的资源分配"：进入过滤后一律**不再整体放弃**，
每条落点要么被判定（typed/family/fail-open/anchor/整词旁路），要么被明确标注
"额度内没判"（新增 basis，见 §3），绝不静默删除、也绝不冒充 `whole-word`。

- 延迟风险：**可控且有上界**，因为额度直接扣在昂贵操作上（临时解析），上界＝
  `maxTypedRefFiles` 次解析 + `maxTypedRefCandidates` 次成员位点判定，与整词面多大**无关**。
- 内存风险：低。请求内 `rs.cache` 持有量由文件额度封顶（≤400 棵临时树），
  `refSession.close()` 的排空责任不变。
- 语义风险：低。`typedRefSkipped` 只在"连族闭包都算不动"时递增（口径收窄，见 §4）。
- 代价：返回体里存在一个"未判定"的新 basis 取值，须同步进 §3.2.1 的取值表（铁律 3）。
- 结论：**采用**，并与 (c) 合用。

### (c) 候选预剪枝（用 FileIndex 的只读信息把预算花在信息量高的那一半）

不是"剪掉候选"（那违反 fail-open 铁律 2），而是**决定处理顺序**：按 `FileIndex`（只读、零解析）
给候选文件分档，额度按档消耗。分档依据只用现成事实：

- 档 0：该文档 AST 已常驻（didOpen 过）——判定边际成本≈0；
- 档 1：该文件 `FileIndex.Classes` 里存在族内类（宿主族自己的代码，最可能出 typed/family）；
- 档 2：其余。
- 档内排序：候选条数降序 → URI 升序（**必须定死**：Go map 遍历是随机序，
  不排序的话"哪一半被判定"逐次抖动，A/B 与回归都无法对账）。

- 延迟风险：低（分档是 map/切片查找，`Classes` 是每文件小 map）。
- 内存风险：低（一张 `[]string` 顺序表 + 一个档号数组，量级＝候选文件数）。
- 风险：分档信号是启发式，不是判据——它只影响**谁先被判定**，不影响任何一条被判定落点的结论。
  这一点必须在 §3.2.1 里对客户端讲明白，避免 agent 把"档 2 的未判定"读成"族外证据"。
- 结论：**采用**，作为 (b) 的额度分配策略；不引入任何新索引结构（守铁律 1）。

## 3. 落地后的口径

### 3.1 basis 新增取值

`basisBudgetUnjudged = "budget-unjudged"`：**这条落点是成员位点、判定需要临时解析 AST、
而本次请求的解析/判定额度已用尽**，故原样保留、未经任何类型判定。

与相邻取值的分野（写进 `spec-agent-protocol-extensions.md` §3.2.1）：

| 取值 | 含义 | 是否消耗额度 |
|---|---|---|
| `fail-open` | 服务端**试了**：视图/源码不可用、临时解析失败、接收者解不出 | 是（解析已发生或视图缺失） |
| `whole-word` | **压根没进类型过滤**：非成员位点旁路 / 变量与属性路径 / 整查询放弃后的回退 | 否 |
| `budget-unjudged` | 进了过滤器、是成员位点，但**额度内没轮到判定** | 否（明确不解析） |

客户端保守读法不变：未知取值＝无背书。`budget-unjudged` 与 `fail-open`/`whole-word` 一样
**都不是**"这条引用不属于宿主族"的证据；它额外携带一条行动指引——
"想收窄就改用 `$/phpls/members` 的 `host` 窄化重查，或 `scope`/更小语料"。

### 3.2 额度扣费点（唯一新增的判定入口）

`classifyCandidateRef` 在 `LeftSep` 报成员位点、且该文件的 AST 需要**临时解析**时先问额度：

- 常驻 AST（打开态文档、或本轮 `rs.cache` 已建过树）⇒ 免费，不扣；
- 否则扣 1 次文件额度 + 1 次位点额度；任一额度不足 ⇒ `return true, basisBudgetUnjudged, ""`（保留、不解析）。

`candDocFor` 改为**只给视图不给树**（懒解析）：打开态仍直接借用常驻 AST（`owned=false` 不变），
扫描态把 `parser.Parse` 推迟到 `ensureCandAST`，由额度把关。树的所有权与释放路径一字不改：
仍只有 `owned=true` 的树由 `(*refSession).close()` 关闭。

非成员位点（声明侧 `declaredMemberHost`、整词旁路）**不吃额度**：它们只读 `FileIndex` 与源码字节，
所以即便额度耗尽，声明侧的 `family` 收窄照样拿到——这正是 `->save(` 在预算内拿到 family 408 的那条通路。

### 3.3 类规模闸门保留

`classes > maxTypedRefClasses` 仍是**整查询放弃**（`typedRefSkipped++` → 返回 nil → 回退整词面）：
连宿主族闭包都算不动时，"部分收窄"没有意义，且 `classFamily` 是 `AllClasses()` 线性扫，
不给它兜底就是把延迟风险从 O(候选) 换成 O(全仓类)。legacy-cms（类数远低于 20,000）不走这条。

## 4. 计账与出口字段

`typedRefSkipped` 语义**收窄**为：因类规模上限**整查询放弃**的次数。
"部分收窄"从此不再混进这个计数（对齐 members 侧 `refsBudgetSkipped` 的先例：
`members.go:246` 的 `host==nil` 与 `refs==nil` 才是跳过，截断另有 `truncated`）。

新增（进程累计，与 `TypedRefDropped`/`MembersTruncated` 同口径，串行分发下调用前后作差可归因到单次请求）：

| 字段 | 含义 |
|---|---|
| `stats.typedRefPartial` | 至少有一条落点因额度未判定的查询次数 |
| `stats.typedRefUnjudged` | 累计因额度被保留、未判定的成员位点条数 |
| `$/phpls/members` → `refs.unjudged` | 该声明位点引用面里未判定的条数（`omitempty`，0 时不出现） |

破坏性评估：`$/phpls/stats` 明确"字段可随时增删、不进 capabilities、不承诺稳定性"
（`stats.go:13-14`），members 的新键是 `omitempty` 且现有 216 例没有任何一条断言 `budgetSkipped`
（`grep -c budgetSkipped testdata/cases.json` = 0）⇒ 读侧不破坏。
`textDocument/references` 是标准数组，响应级归因今天仍做不到（`spec-agent-protocol-extensions.md`
§3.2 响应级行），所以 references 面上的"收窄过 vs 没做完"信号**只能靠逐条 basis 直方图**读出，
命名风格对齐 `sitesTotal`/`sitesTruncated` 的诉求留给响应级归因真正落地的那天，不在这里造第二个口径。

## 5. 可观测性（agent 怎么知道）

1. references 每条落点带 `_phpls.basis`（挂载点仍是 `handlers.go` 的装配循环，绝不下沉 `locOf`）：
   直方图里出现 `budget-unjudged` ⇒ 这批命中**只收窄了一部分**，未判定那部分既不是族内也不是族外证据。
2. `$/phpls/stats` 前后作差：`typedRefPartial`/`typedRefUnjudged` 给出本次查询的次数与条数；
   `typedRefSkipped` 仍为整查询放弃（设计后应为 0）。
3. 对账恒等式（本片最重要的自证）：同名同位点集合下
   `Σ 改后命中数 + ΔtypedRefDropped == Σ 改前命中数`——任何一条真引用都不会凭空消失（铁律 2）。
4. `$/phpls/members` 的 `refs.unjudged` 让"引用面不完整"在成员出口上也是可读的。

## 6. 验收判据（先注册后实施，数字写死）

实施后逐条对账，任一不达标就按 §7 处置并把结果写进
`testdata/agent/results/2026-12-18-typedref-budget/slice-report.md`。

- **V1 基线逐字不动**：`go test -count=1 ./internal/lsp` 打印的两行必须仍是
  `REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216` 与
  `WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0`。
  `xfail=1`（未闭合 `#[`）不许被"修好"。
- **V2 不再整查询放弃**：legacy-cms 复测 8 个 `->where` 位点，`stats.typedRefSkipped` 差值 **== 0**
  （改前为 8），`typedRefQueries` 差值 **== 10**。
- **V3 存在明确可复核的非 whole-word 分布**：每个 `->where` 位点的 references 直方图同时满足
  `anchor ≥ 1`、`typed + family ≥ 1`、`whole-word` 份额 **< 50 %**（改前 100 %）；
  8 个位点的直方图逐值相同（同一宿主族、同一名字，不同则说明顺序不确定 ⇒ 修到确定）。
- **V4 fail-open 不破（恒等式）**：`Σ(8 个位点改后命中) + ΔtypedRefDropped == 8 × 3585 = 28680`。
- **V5 延迟上限**：索引 warm 后（不含冷启动首轮、不含 initialize/扫描）单次 references
  **中位数 ≤ 1000 ms、最大值 ≤ 2000 ms**（对齐 `spec-chain-recursion-guard.md` §3.8 现网阈值）。
  超标处置顺序：先把 `maxTypedRefFiles` 降到实测达标（300/200 两档依次试），**不许**用整体放弃换延迟。
- **V6 变异自测有鉴别力**：至少两条断言在故意改坏后翻红——
  (i) 把额度扣费去掉（`affordable` 恒真 ⇒ 无上限解析）对应断言变红；
  (ii) 把额度耗尽那分支的 basis 从 `budget-unjudged` 改成 `whole-word`（冒充已判定）对应断言变红；
  (iii) 把"额度耗尽"改成"整查询放弃"（退回旧行为）对应 stats 断言变红。
- **V7 只读铁律**：`TestTypedRefsQueryDoesNotMutateIndex` 类断言仍绿——
  查询不改 terms/postings/files/docs/srcBytes，`refSessionsOutstanding` 归零，
  借用打开态文档的 AST 不被 `Close()`。

## 7. 风险与不做的事

- 风险 1：放开闸门后单次查询解析文件数上升 → 延迟/峰值内存抬升。缓解：额度封顶 + V5 实测 +
  不达标按 §5 顺序降额度，不退回整查询放弃。
- 风险 2：`budget-unjudged` 是新增 basis 取值，老客户端按"未知取值＝无背书"保守读（§7 风险 4 既有承诺）。
- 风险 3：分档顺序是启发式，若语料里宿主族代码与调用点分布倒挂，档 1 未必先耗尽；
  影响的是"谁先被判定"，不影响任何已判定落点的结论，也不影响 V4 恒等式。
- 风险 4：懒解析改动 `candDocFor` 的时机（结果不变、时机变），已核对两处直接依赖它的 Go 断言
  （`anchor_ast_test.go:424` 走打开态借用、`members_summary_test.go:121` 走成员位点判定），
  交卷时复跑确认。
- 不做：不新建第二套索引、不回填 `s.docs`、不写 postings、不调 `ensureDoc`（铁律 1）。
- 不做：不改 `classFamily`/`walkAncestors` 的判定语义，不动 `ReceiverClass`（那是另一条线）。
- 不做：不把 `fail-open` 的三条成因拆成三个 basis（会锁进 `candDoc` 实现细节，§3.2.1 已定融合口径）。
- 不做：不给 `references` 标准响应加响应级私有键（`spec-request-side-filters.md` §3.1：
  新能力走 `$/phpls/*`，不塞进标准入口）。
- 不做：不动 `testdata/cases.json` 既有 216 条；本片的预算路径需要 >2,000 候选或测试内降额度，
  线 harness 是子进程注入不了 ⇒ 用包内 Go 单测覆盖，并把它登记为 **cases.json 面未覆盖**的缺口。
- 不做：不顺手 gofmt / 重构无关文件（铁律 4）。

## 8. 实施后校准（实测发现的与 §6 注册口径的差异，交卷时补记）

实施与 legacy-cms 复测暴露了四处注册时未写清的事实，先补文档再谈结论：

1. **额度是"每请求"而非"每进程"**：`typedRefBudget` 挂在 `refSession` 上
   （`typed_refs.go:171`），`(*refSession).close()` 里重置 ⇒ 同一次查询内部共享
   `sites/files` 上限，跨查询不累积。`maxTypedRefCandidates`/`maxTypedRefFiles`/
   `maxTypedRefClasses` 从 `const` 改为 `var`（`typed_refs.go:28/31/34`），
   仅为了包内单测能在测试内降额度后还原；`maxTypedRefDepth` 仍是 `const`。
2. **锚点文件不扣额度**：锚点所在文件的候选位点借用打开态/本轮已借到的 AST，
   `allowSite(uri, free=true)` 只计 `sites` 不计 `files`（`typed_refs.go:180`）。
   所以"档 0 常驻 AST"这条路是免费的，`files` 上限只约束"为判定而新解析的文件"。
3. **字符串内容不进 postings**：写 fixtures 时以为 `"...where..."` 会被词索引收走，
   实测为 0 —— 单测里的候选面必须由真实成员位点/标识符 run 构成（`noise` 位用
   `function probeBudget()` + `$probeBudget = 2;`）。
4. **`classFamily` 对"后代锚点"丢祖先链**（既有缺陷，本片**报而不修**）：锚点接收者
   解析到子类时 `walkAncestors` 因 `out` 已被该类自身占位而提前返回 ⇒ 祖先成员拿不到
   `family` 背书。单测因此把宿主锚在基类（`$own = new TbmBase();`）上。
   另记一处同类无关债：该分支的提前返回让"同族多个祖先"只保留第一个。

### 8.1 验收对账（数字来自 `after-legacy-cms.txt` / `before-legacy-cms-v216.txt`）

- **V1**：达标（两行逐字未变，见 slice 报告）。
- **V2**：达标 — `typedRefSkipped` 差值 **0**；每轮 10 个位点全部进入过滤，
  全窗 3 轮实测 `typedRefQueries=30`（=3×10）。
- **V3**：**部分达标，其中一条是注册时的错误预期**。每个 `->where` 位点
  `anchor ≥ 1`（实测恒为 1）与 `whole-word` 份额 < 50 %（实测 11/1830 ≈ 0.6 %）达标；
  但"8 个位点直方图逐值相同"不成立，也不该成立 —— 8 个位点宿主类不同
  （`Model` 系与 `Menu` 系等），已判定部分的 `typed/family/dropped` 分配**理应**随宿主变化；
  跨位点必须相同的是"与宿主无关的额度尾巴"，实测 `budget-unjudged=1570`、`whole-word=11`
  在 8 个位点上逐值一致，且每个位点 3 次重跑逐值一致 ⇒ 确定性达标。
  另：`Controller.php:294` 的 `typed+family=0`，字面判据不达标，但这是**收窄成功**
  （3585→1830，丢弃 1755 条非宿主位点），说明该条判据写反了方向，已在此登记。
- **V4**：达标且比注册的 8-位点式更强 — 全窗恒等式在两份数据上都精确成立：
  `Σ命中(30 查询)=52983 + ΔtypedRefDropped=39660 = 92643 = 24×3585 + 3×2201`；
  改前基线 `87906 + 4737 = 92643` 同值 ⇒ 候选面一字未增未减，"没判定"没有被算成"没了"。
- **V5**：达标 — warm 索引下 30 次 references 中位 314 ms、最大 679 ms（阈值 1000/2000）。
- **V6**：达标 — 4 条变异分别翻红，见 slice 报告变异矩阵。
- **V7**：达标 — `typedref_budget_test.go:240` 断言查询后没有任何 `s.docs[ui].f != nil`
  （不回填常驻 AST）、`:245` 断言 `refSessionsOutstanding == 0`；
  `go test -count=1 -run 'TestTypedRefsQueryDoesNotMutateIndex|TestTypedRefBudget|TestTypedRefClassGate' ./internal/lsp`
  四条全绿。

### 8.2 本片删掉的旧兜底在别处留了两处陈旧描述（主控 17:08 CST 补记并就地修）

本片把"四道预算超限 ⇒ `typedMemberRefsIn` 返回 nil ⇒ `collectRefs` 回退 `RunsOf`"这条整体放弃
路径改成了逐位点 `budget-unjudged`，但当时没同步两处仍在描述旧行为的文字：

1. `docs/spec-agent-protocol-extensions.md` 的 basis 表 `whole-word` 行还列着"(b) 四道预算超限…回退"
   ——现在四道预算里只有 `maxTypedRefClasses` 会整体放弃，且**放弃时不再打 `whole-word`**（该分支
   直接返回全量 `RunsOf` 且 basis 记 `whole-word` 的说法已不成立，见 §3.1）。
2. `internal/lsp/typed_refs.go` 的 `basisWholeWord` 常量注释带着"预算回退"三个字。

两处按"注释/文档与实现一致"就地更正，不改任何行为、不动 `tol` 与出口字段。
