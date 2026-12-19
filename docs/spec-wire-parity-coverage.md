# SPEC — Go PHP LSP：线上差分回归 + 覆盖补强（剩余工作量收口）

> begin_at: 2026-12-17 15:46:42 +0800
> 仓库: `~/Go/phpls-go`（module `github.com/web3d/phpls-go`）；上游参照 `~/Java/phpls-netbeans`
> 状态: 待评审 → 评审后即按 §7 里程碑实施 P1+P2（P3 视余量）
> 定位: S0–S10 主体已落地、`REGRESSION pass=159 fail=0 xfail=1 total=160`。本 spec 收口"信任度"工作，不再新增能力。

## 1. 背景与实测现状（非拍脑袋）

2026-12-17 实测取证：

| 事实 | 数值 | 来源 |
|---|---|---|
| Go 回归（**内部 API**）| pass=159 fail=0 xfail=1 total=160 | `go test ./internal/lsp -run TestRegressionCases` |
| 用例类型分布 | hover 94 / definition 30 / completion 8 / references 7 / typeDefinition 4 / implementation 3 / prepareRename 3 / workspaceSymbol 2 / rename 2 / semanticTokens 2 / diagnostics 2 / **documentSymbol 1 / signatureHelp 1 / documentHighlight 1 / foldingRange 0** | `testdata/cases.json` 计数 |
| NB 侧用例集 | 150 条，**同一 schema、同一 26 fixtures** | `~/Java/phpls-netbeans/server/test/cases.json` |
| NB 侧驱动 | `server/test/regress.py` = 通用 **stdio LSP 差分驱动**（拉任意 server、按断言校验 raw JSON）| 已读源码 |
| Go server 线形态 | 读 stdin / 写 stdout、日志走 stderr、忽略多余 argv | `cmd/phpls-server/main.go` |
| 线上端点实测 | 13 端点手工握手通过（修 didOpen 后）| 会话记录 |

**结论**：代码主体完备；缺口全部在**验证与交付信任度**，不在实现。

## 2. 核心洞察：内部 API ≠ 真实 stdio 线

现行 `TestRegressionCases` 直接调 `HoverByteOff/definitionLocs/...` **内部方法**，绕开了 `Serve` 的分帧与已注册 handler。这正是当初 `didOpen` 读错 `params.text` 嵌套层、导致**编辑器侧全线哑火、而 159/160 仍全绿**的根因——内部绿灯掩盖了线上红灯。

```mermaid
graph LR
  subgraph 现状["现状：内部 API 测试（会漏）"]
    T1[regress_test] -->|直接调| IA[内部方法 HoverByteOff]
    IA --> SEM[semantic.HoverAt]
  end
  subgraph 目标["目标：真实 stdio 线"]
    T2[wire_regress] -->|JSON-RPC 帧| SV[server.Serve]
    SV --> HD[已注册 handler]
    HD --> SEM
  end
  classDef bad fill:#f8514933,stroke:#f85149;
  classDef good fill:#3fb95033,stroke:#39d353;
  class 现状 bad;
  class 目标 good;
```

任何"宣称可用/对齐 NB"的断言，必须建立在**右图路径**上。

## 3. 最大杠杆：复用 NB 的 `regress.py` 语义，做 Go 线上差分

NB `regress.py` 的 `resolve_pos`（正则定位→行/列）、`check`（对 raw JSON 的 contains/labels/basenames/lineContains/minCount 断言）逻辑，与 Go `testdata/cases.json` 的 schema **逐字段一致**。把它对齐到 Go 二进制 = 近乎零成本地得到"用 NB 亲手写的 150 条断言、在真实线上校验 Go"的差分器。

```mermaid
sequenceDiagram
  participant H as wire_regress (go test)
  participant S as phpls-server.Serve (stdio)
  participant A as 已注册 handler
  H->>S: initialize{rootUri=fixtures}
  H->>S: didOpen ×26 fixtures（全部，先于请求）
  H->>S: textDocument/hover{id,position}
  S->>A: onHover
  A-->>S: Hover{contents.value}
  S-->>H: 帧(id)
  H->>H: normalize(raw)→resultSummary→复用 checkExpect
  Note over H: 逐 case；null=空结果
```

### 3.1 形状兼容矩阵（决定哪些 request 走线断言）

| request | NB/Go 线返回 | Go 内部断言面 | 线归一化可行性 | 处置 |
|---|---|---|---|---|
| hover | `{contents:{value}}` | text | ✅ 直接取 value | 走线 |
| definition/references/implementation/typeDefinition | `[{uri,range}]` | basenames+lines | ✅ | 走线 |
| rename | `{changes:{uri:[edit]}}` | count+basenames | ✅ | 走线 |
| completion | Go 现为**裸数组** `[item]`，NB 为 `{items,isIncomplete}` | labels | ⚠️ 需 Go 改为 `CompletionList` 对齐 NB；归一化兼容两者 | 走线（P1 内含小改）|
| signatureHelp | `{signatures:[{label}]}` | text | ✅ | 走线 |
| documentSymbol | `[{name,children}]` | text | ✅ 拼 name+children | 走线 |
| workspaceSymbol | `[{name,location.uri}]` | basenames | ✅ | 走线 |
| prepareRename | `{range,placeholder}` | text | ✅ | 走线 |
| foldingRange | `[{startLine,endLine,kind}]` | (新增) count+kind | ✅ | 走线（P2）|
| semanticTokens | `{data:[int 游程]}` | labels(词:类型) | ❌ 线是 delta 编码，非词标签 | **仅内部** + 线做 count>0 守卫 |
| documentHighlight | `[{range,kind}]` | labels(词:r/w) | ❌ 同上需回源取词 | **仅内部** + 线做 count>0 守卫 |
| diagnostics | push 通知 + pull `{kind,items}` | text(count/sev/src) | ◐ items 可回推 | 走线（pull 路径）|

> 原则：**编码型 token 流（semanticTokens/documentHighlight）在内部层做词级 NB-parity，在线层只做"非空/数量"协议守卫**（已由 `TestServerEndToEndHover` 的 `rawResultField` 起头）。避免为还原标签而重复实现 delta 解码。

## 4. 工作项与优先级

### P1（必须）— Go 线上差分回归 harness
落点：新增 `internal/lsp/wire_regress_test.go` + 小改 `handlers.go`(completion→CompletionList)。
- 构造单次 stdio 会话：`io.Pipe`/全量 buffer → `Serve` → 收全部帧 → 按 id 定位。
- 复用现有 `cursorOffset`（字节偏移）→ `positions.Mapper.ByteToPos` 转 LSP 行/列，逼协议层走真实位置映射。
- 复用 `checkExpect`（单一断言源），新增 `wireSummary(request, rawResultJSON)→resultSummary`。
- 覆盖 §3.1 "走线" 列的 request；对 cases.json 中不属于该集的 request 归入 §5 内部路径。
- 目标：`TestRegressionOverWire` 对 NB 亲写断言集在真线上全绿（除既定 xfail）。

### P2（必须）— foldingRange 接线 + 用例
落点：`harness_api.go`(`foldingRangeText`) + `regress_dispatch_test.go`(case) + cases.json(~4 例) + 线归一化。
- 现状 foldingRange **已实现**（`symbols.go:onFoldingRange`）但内部 dispatch 无 case、cases.json 0 例 → 从 0 补到有守卫。
- 断言：class 块 / 方法块各产出 `kind=region` 且 `endLine>startLine`；空/单行类不产出。

### P3（建议，视余量）— 薄覆盖加厚
completion 8→~14、signatureHelp 1→~4、documentSymbol 1→~4、references 7→~9。逐条须对齐 NB 措辞/标签，不得"Go 吐啥就钉啥"。

```mermaid
graph TD
  P1[P1 线上差分 harness] --> P2[P2 foldingRange 接线+用例]
  P2 --> P3[P3 薄覆盖加厚]
  P1 -.堵 didOpen 类线上 bug.-> G1[敢宣称 parity]
  P2 --> G1
  P3 --> G1
  classDef hot fill:#f8514933; class P1 hot;
```

## 5. 非目标（明确不做）

- `formatting`：不自研，走外部 php-cs-fixer 或不做。
- `callHierarchy / inlayHint / codeAction / codeLens`：留 v2。
- `semanticTokens` 逐 token **字节级**对齐 NB：维持概念级（图例+分类规则）。
- `documentHighlight`：NB 无此能力，Go 自洽即可，无 parity 工作。
- 静态工厂接收者等已知边界：不修。

## 6. 验收标准

1. `go build ./... && go vet ./internal/... && go test ./...` 全绿。
2. `TestRegressionCases`（内部）仍 `fail=0`；xfail=1（NB unclosed `#[` 既定边界，勿"修好"）。
3. **新增** `TestRegressionOverWire` 对 NB-150 的走线 request 全绿；至少覆盖 hover/definition/references/implementation/typeDefinition/completion/signatureHelp/documentSymbol/workspaceSymbol/rename/prepareRename。
4. foldingRange：内部 + 线各有用例、`go test` 绿。
5. 每里程碑一笔 Conventional Commit（中文描述）；提交前删净 scratch。

## 7. 里程碑（提交粒度）

- **M1**：P1 harness 落地（含 completion→CompletionList 小改），线上绿 → commit `test(lsp): 真实 stdio 线差分回归`。
- **M2**：P2 foldingRange 接线 + 用例 → commit `feat(lsp): foldingRange 纳入回归`。
- **M3**：P3 视余量加厚 → commit `test(lsp): 补齐 completion/signatureHelp/documentSymbol 覆盖`。

## 8. 风险

- **线/内部双套 harness 漂移**：wireSummary 与 runRequest 若各写各的，二者可能对同一 case 判不同结果。缓解：两者共用 `checkExpect`，wireSummary 只做"raw JSON→resultSummary"的薄映射。
- **NB CompletionList 差异**：改 Go completion 返回形状需同步 `server_test.go` 线上守卫与 IDE 侧兼容（LSP 允许数组或 CompletionList，安全）。
- **CJK 夹具的 UTF-16 列**：wire 位置必须走 `positions.Mapper`，勿手算 byte-as-char，否则中文行 hover 偏列——这本身即 P1 要暴露的类 bug。
- **P1 可能揪出一批线级分歧**（预期内、即其价值）；届时按"事件层 vs 措辞层"归因，不盲目钉绿灯。
