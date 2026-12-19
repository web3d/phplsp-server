# spec: 扫描态文档 `$this->` 位点 SIGSEGV 修复（enclosingClassInfo 的 f==nil 收口）

- 日期：2026-12-18
- 前置取证：`testdata/agent/results/2026-12-18-round6-precheck/PANIC-FINDING.md`
- 写边界：仅 `internal/semantic/**`；不动 `internal/lsp`、`testdata/cases.json`。

## 1. 根因复核（逐行对照代码后的结论）

取证的核心结论成立，且本次读码补正两处：

1. **扫描态 `d.f == nil` 属实**：`internal/lsp/server.go:330` 的 `loadLight` 对非 didOpen
   文件做 Parse→BuildFile→AddFile 后立即 `Close()` 释放 tree-sitter C 树并置 `d.f = nil`（server.go:361），
   只留 `FileIndex + src`。
2. **唯一裸解引用点属实**：`internal/semantic/hover.go:318` `for _, d := range f.Decls`
   在 `f == nil` 时 SIGSEGV。全链其余 `f` 解引用本次逐一核查，均已有 nil 护栏：
   `var.go` 的 `enclosingFunc`/`enclosingType`/`IsPropDecl`、`scoperefs.go:13` 的 `funcScopes`、
   `(*parser.File).EnclosingFunc`（nil 接收者安全）、`phpsig.go:195`、`funcBodyReturn`；
   `paramAnnotation`（var.go:272，无护栏）仅在 `enclosingFunc` 返回 `fok=true`（蕴含 f≠nil）时可达。
   ⇒ `enclosingClassInfo` 是整条 hover 链唯一缺护栏的收口点。
3. **补正 A（影响面低估）**：受影响的 wire 入口不止三个，是 **五个**——
   `enclosingClassInfo` 有 7 处调用点（hover.go:218/234、receiver.go:268/272/276/370/372），
   除取证实测的 hover / definition / typeDefinition 外，
   **completion**（handlers.go:353 `ReceiverClass` → `chainOrigin("$this")`）与
   **signatureHelp**（handlers.go:492/494 `Resolve`/`Chain` 直调，`self::`/`parent::` 同样入
   `enclosingClassInfo`）在扫描态 `$this->` 位点同样会炸。`implementation`（handlers.go:232）
   不经该函数，与实测"不炸"一致。
4. **补正 B（行号勘误）**：findings 的调用链写 `server.go:377/582/607 semantic.HoverAt`，
   实际 wire 入口是 onHover（server.go:381）、definitionLocs（harness_api.go:23）、
   typeDefinitionLocs（harness_api.go:104）；server.go:586/611 是内部 harness 助手
   `HoverValue`/`hoverTraceByteOff`。方向正确、行号有漂移。

调用链（修复前）：

```
onHover / onDefinition / onTypeDefinition / onCompletion / onSignatureHelp
  -> semantic.HoverAt(nil, fi, w, src, off)  或  semantic.Resolve/Chain/ReceiverClass(f=nil)
  -> Resolve case h.RecvThis / chainOrigin seg==="$this"|"self"|"parent" / staticFactoryReturn
  -> enclosingClassInfo(f=nil, ...)
  -> hover.go:318  for _, d := range f.Decls   ← SIGSEGV，进程整体死亡
```

## 2. 方案取舍

**(a) 纯护栏（退化到注解）**：`f == nil` 时跳过 AST 环节，只走文件级 `@var TYPE $this`
注解（`thisHostType`）+ `fi` 查表。
- 成本≈0；答案质量：扫描态真实类（带 `class X {}` 声明、无注解）的 `$this->`/`self::`/
  `parent::` 位点全部从"崩"变成"有解不答"。真语料本类未声明的 7,186 个 `$this->` 位点
  几乎全落此坑 ⇒ 制造第 6 步要求"如实登记"的新能力缺口。

**(b) 收口处临时解析（选定）**：`enclosingClassInfo` 首行，`f == nil` 时 `parser.Parse(src)`
借一棵临时树；树只存活于本次调用，`defer pf.Close()` 立即归还 tree-sitter C 树；
绝不回填上层 `docState.f`。解析失败拿不到树 ⇒ 不猜，落到 (a) 的 `thisHostType` 兜底后返回。
- 与 references 侧先例同构（`docs/spec-anchor-ast-gate.md` §2、`typed_refs.go:73-90` 的
  `anchorDocFor`/`candDocFor`："借临时解析，拿不到树就不判定"），且完全落在本片的
  `internal/semantic/**` 写边界内，无需动 LSP 边界。
- 答案质量：扫描态 == 打开态（同一 src、同一 parser 产出的树）。
- 延迟：每请求多一次单文件 tree-sitter parse（ms 级；hover/definition 由光标移动驱动，可接受）。
- 内存/释放：Go 侧无手工释放问题；cgo 树由 defer Close 即时归还，不缓存、不挂会话
  （references 侧挂 rs.cache 是因为一次请求要复用多棵候选树，此处单树短生命周期无此必要）。

**选 (b)**，理由：(a) 用崩溃换"静默答不出"，把 P0 变成 P1 能力缺口且与既有先例不一致；
(b) 改动仅一个函数 ~10 行，答案零退化，成本与释放风险均可由 defer Close 钉死。

## 3. 口径（护栏后的返回契约）

- 三个（实为五个）入口在扫描态文档上**任何位点不得 panic、不得回错误**；
- **能给就给**：临时解析成功 ⇒ 与打开态逐字同结果（含跨文件继承的 `w.Merge` 链）；
- 解析失败且无 `@var TYPE $this` 注解 ⇒ 返回 nil，协议层落为合法空响应（null/无内容），
  与"classless 片段答不出"同形；
- **红线**：禁止用 `recover` 把 SIGSEGV 藏成"静默空结果"。护栏必须是前置判定；
  要崩就崩在测试里，不许崩在用户光标下。

## 4. 验收判据（先注册，后实施）

- **T1 零 panic**：`HoverAt` / `Resolve` / `Chain` / `ReceiverClass` 以 `f=nil` 调用，
  光标置于 `$this->` 成员词的词首/词中/词尾/闭括号各位 ⇒ 全部返回且不外抛
  （测试内不加任何 recover，panic 即红）。
- **T2 扫描态答案质量**：panic-repro 两文件（`App\Job extends App\Base`，`$this->error`）在
  `f=nil` 下得 `KindMethod` 且 `Decl.URI` 指 Base.php（跨文件继承不退化）；
  `self::`（Resolve 侧）与 `parent::`（Chain 侧）各钉一条；classless `@var TYPE $this`
  兜底通路保留一条用例。
- **T3 对照不变**：同一输入 `f≠nil`（打开态）与 `f=nil`（扫描态）的 `*Result` 逐字段相等；
  `f≠nil` 路径代码在改前后逐字等价（仅新增 `f==nil` 分支）；`internal/semantic` 既有用例
  与 lsp 基线两行（§4-T4 之 T4 行）原文不变。
- **T4 全仓**：`go build ./...`；`go vet ./...` 空输出；`gofmt -l internal cmd` 空输出；
  `go test ./...` 全绿；`go test -count=1 -v ./internal/lsp` 必须逐字打印
  （注意是 t.Log 前缀行，禁用 `^` 行锚）：
  `REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216`
  `WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0`
  （`xfail=1` 是对齐 NetBeans 的未闭合 `#[` 用例，不得"修好"。）
- **T5 负控**：撤护栏两种改法各自验证判别力——(i) 删 `f==nil` 分支恢复裸 `f.Decls`
  ⇒ T1/T2 用例 panic 变红；(ii) 把临时解析改成恒不进入的死分支 ⇒ T2 断言变红（退化为
  "有树不解析"的答不出）。还原后 `md5sum hover.go` 与改前一致、用例回绿。
  撤护栏仍绿的断言如实登记为"测不到"。
- **T6 真语料复核**：重建 `/tmp/phpls-{server,probe}-hovernil`（保留 `-v216` 对照）；
  `~/tmp/panicrepro` 三入口不再 EOF 且给实答；`probe_this_inherit.py` 24 位点
  before/after 对照表，桥仍答不出的位点登记为能力缺口、不粉饰。

## 5. 不做的事（登记）

- 不统一 `HoverAt(f, fi, w, src, off)` 与 `Resolve(fi, w, f, src, h, off)` 的形参顺序
  （本类漏护栏的温床，findings 已登记，另片处理，不夹带）；
- 不新增 `testdata/cases.json` 扫描态位点（写权在并行棒，由主控事后补）；
- 不动 `internal/lsp` 的 `loadLight`/docState AST 生命周期，不给临时树加缓存；
- 不顺手给 completion/signatureHelp 写专项测试扩展（收口护栏天然覆盖，T1 里只按
  semantic 层函数钉入口）。
