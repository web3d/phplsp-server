# 细颗粒工单计划（S0→S10 全拆 · 面向弱本地模型的"可机械执行"）

> begin_at: 2026-12-17 00:34 +0800
> 目标：把 `feature-plan-full.md` 的 S0-S10 拆成 opencode（`qwen4-35b-a3b-compact`，128k ctx / 32k out，每步 ~2min）能**无歧义一次做完**的最小工单。
> 前置实证：T-S1-positions 首派拆到"1 文件+写死签名+现成 oracle+禁止探索"仍 4min 0 步 → **瓶颈是延迟×高推理档吃 token，不是颗粒度**。故本文两件事一起定：①票形态契约 ②颗粒度分层 ③哪些根本不该给 opencode。

## 1. 一句话方法论

> "完全清晰可执行" ≠ 把活拆小，而是把每张票降级成 **fill-in-the-blanks**：**主控先写好骨架 + 写死会红的验收测试（oracle）**，opencode 的唯一任务是**让测试变绿**——不设计、不探索、不决定接口语义。

配套三杠杆（缺一不可，光拆票没用）：
1. **降推理档**（`.watch/EFFORT=low`）：机械票不需要 CoT，省时间省 token，逼模型早动手。
2. **内联全部外部事实**：tree-sitter 节点名、sitter Go API、LSP 字段、NetBeans 行为——写进票面，禁读 `pkg/mod`/`vendor`（绕开 `external_directory` 权限墙 + 省上下文）。
3. **一票一新 session + 硬超时**：见 `opencode-watch-protocol.md`；跑完主控**自跑 oracle**，不信交卷。

## 2. 颗粒度分层（Tier）—— 决定"谁做"

```mermaid
graph TD
  Q{这张票的活是?}
  Q -->|抄数据/搬运| C[Tier C 转写<br/>opencode 直接干]
  Q -->|填已给骨架的函数体,≤80行| A[Tier A 填空<br/>oracle 我写死]
  Q -->|按我给死 API 写 1 个纯文件| B[Tier B 单文件<br/>oracle 我写死]
  Q -->|接一行/加个字段/注册 handler| D[Tier D 接线<br/>锚点行我给死]
  Q -->|跨文件语义推理/设计不变量| X[主控自写<br/>opencode 只做周边]
  classDef hard fill:#e5534b33,stroke:#e5534b;
  class X hard;
```

| Tier | 判据 | oracle 形态 | 单票产物上限 | 典型 |
|---|---|---|---|---|
| **C 转写** | 无推理，复制/格式转换 | `go build` + 计数/抽查 | ≤200 行数据 | 内置库表、fixtures 移植、golden 快照 |
| **B 单文件** | 我定 API+语义，模型实现整文件(纯/近纯) | 我写的 `_test.go` 表驱动 | 1 文件 ≤150 行 | positions、docblock 抽取、rpc 帧编解码 |
| **A 填空** | 我给骨架含 types/签名，留 `panic("TODO")` 体 | 同上 | 只改指定函数体 ≤80 行 | parser 节点映射分支、handler 薄分发 |
| **D 接线** | 单点插入，位置写死 | `go build` + 目标测试 | ≤15 行 diff | 注册 method→handler、加 struct 字段 |
| **✗ 主控** | 需同时持有 >1 文件不变量 / 语义设计 | 设计文档+契约 | — | S3 索引 schema、S4 接收者/继承/局部推断 |

**降级规则**：Tier B 若连跑两次仍红或"只探索不写"→ 拆成多个 Tier A；Tier A 仍红→ 主控接手，记为弱模型能力上限证据。

## 3. 每张票的"可执行契约"（票面必含 8 项，缺一不发）

1. **唯一产出**：`只创建/改 <文件>`，显式列"禁止触碰"清单。
2. **写死签名**：package、types、func 签名逐字给出（Tier A 连函数体外壳都给）。
3. **oracle 已存在**：`<x>_test.go` 我已写好（票里只说"让它全绿，严禁改断言"）。
4. **外部事实内联**：用到的 tree-sitter 节点类型、sitter API、LSP 字段、NetBeans 实测语义——全贴进票，禁读第三方源码。
5. **负控向量写死**：边界用例列全（CJK/代理对/CRLF/tab/未闭合…）。
6. **收尾命令**：它自己跑 `go build && go test ./internal/<pkg>/... -v` 贴原始输出。
7. **纪律行**：`不要探索/立刻动手/不 git commit/不放宽断言`。
8. **档位标注**：票头写 `tier: B, effort: low`（dispatch 读 `.watch/EFFORT`）。

骨架模板见 `scripts/ticket-template.md`。

## 4. 全量工单分解（S0→S10）

> 状态：✅=已过 oracle；🔄=进行中；⬜=待发；🔴=主控自写（不给 opencode 主体）。
> 每票默认 1 新 session。依赖见 `feature-plan-full.md §5`。

### S0 — 骨架/协议底座
| 票 | Tier | 产出 | 依赖事实(内联) | oracle | 状态 |
|---|---|---|---|---|---|
| T-S0-server | D | cmd/phpls-server/main.go 桩 | 无 | build+`--selftest` | ✅ |
| T-S0-make | D | Makefile 补 selftest/regress | 无 | `make regress` | ⬜ |
| T-S0-lsptypes | B | internal/lsp/types.go（Position/Range/Location/TextEdit/DidOpen/InitializeResult… 最小子集） | LSP 字段 | marshal/unmarshal golden 表 | ✅ opencode 一次过 |
| T-S0-rpcframe | B→🔴 | internal/jsonrpc/frame.go（Content-Length 帧编解码） | 无 | 往返编解码表 | 🔴 **opencode 卡死**：把代码当文本叙述不写文件；主控接手 66 行 |
| T-S0-rpcdispatch | A | internal/jsonrpc/server.go（method→handler 注册+调用，含 unknown） | 帧层 API(内联) | 假 handler 分发测试 | ⬜ 依赖 frame |
| T-S0-config | B | internal/config/config.go（userdir/root-marker/cold-hot 标志） | 无 | 解析样例→struct 表 | ✅ opencode 一次过 |
| T-S0-log | B | internal/logx（写 stderr/文件，绝不污染 stdout） | 无 | 断言 stdout 无日志 | ✅ opencode 一次过 |

### S1 — 解析层（tree-sitter 已定案）
| 票 | Tier | 产出 | oracle | 状态 |
|---|---|---|---|---|
| T-S1-positions | B→A | internal/positions/mapper.go | mapper_test.go | ✅ opencode low 档 ~100s 过（15 子测：astral/CRLF/roundtrip 全绿） |
| └ a 行表+ASCII/CJK ByteToPos | A | lineStart+ByteToPos 基础 | 子集测试 | ⬜ 备选拆分 |
| └ b PosToByte | A | 逆映射 | 子集测试 | ⬜ |
| └ c astral+CRLF/CR | A | 代理对/三行分隔 | 负控测试 | ⬜ |
| T-S1-doc-extract | B→🔴 | internal/doc/labels.go（@property/@method/@var/@return 抽取） | labels_test.go(11 测) | 🔴 **opencode 卡死**：叙述完"我理解了要写实现"就没动手；主控接手 ~140 行 |
| T-S1-doc-associate | B | internal/doc/associate.go（DocblockFor 紧邻前置匹配） | sitter API 内联 + 夹具 | ⬜ |
| T-S1-parser-types | A | internal/parser/types.go（§5.2 每类节点 Go struct） | build | ⬜ 我给全表 |
| T-S1-parser-build-decl | A | class/interface/trait/enum 映射 | 快照(golden 我给) | ⬜ sitter API 内联 |
| T-S1-parser-build-member | A | method/property/param 映射 | 快照 | ⬜ |
| T-S1-parser-build-expr | A | member_call/nullsafe/chain 节点 | 快照 | ⬜ S4 前置 |
| T-S1-parser-symbols | B | Symbols() 骨架（类/方法/字段/函数/常量） | 表驱动 | ⬜ 用 types |
| T-S1-parse | 🔴→A | parse.go 入口+增量 Edit+tree 缓存 | 快照 | 主控设计,opencode 填壳 |

### S2 — 单文件符号 + docblock 合并
| T-S2-fileindex | B | 单文件符号表(含 §5.4 docblock 绑定) | 夹具金标 | ⬜ |
| T-S2-namespaces | A | 单文件 namespace/leading-`\` 解析(呼应上游 fd98223) | 表驱动 | ⬜ |

### S3 — 跨文件索引 E5（🔴 主控主导，NB 白嫖断供处）
| T-S3-schema | 🔴 | 索引数据结构+落盘格式(NB clz 不可照搬) | 设计+样例 | ⬜ |
| T-S3-build | C→A | 遍历 workspace 调 S1 逐文件出条目 | 计数/抽查 | ⬜ |
| T-S3-query | A | 按类/方法/函数/常量查 + superTypes 反扫 | 表驱动(小语料) | ⬜ |
| T-S3-persist | B | 载入/落盘缓存 + IDX_VERSION | 往返 | ⬜ |
| T-S3-incremental | 🔴→A | didChange→增量更新条目 | 断言 | ⬜ |
| T-S3-coldhot | D | 启动编排 + 计时埋点 | build+冒烟 | ⬜ |

### S4 — 类型/继承/接收者 E1-E3,E9（🔴 最难，主控定契约）
| T-S4-inherit | 🔴 | 跨类层级合并 @property / `parent::` | 行为契约+表驱动 | ⬜ |
| T-S4-receiver(E1) | 🔴 | resolveReceiverHandle 4 形状 | 契约,hover/def 共用 | ⬜ |
| T-S4-return(E2) | 🔴 | @return 推断+$this/self/static+loadModel 约定+裸返回扫 | 契约+负控 | ⬜ |
| T-S4-localvar(E3) | 🔴 | 块窗口局部变量类型 | 契约 | ⬜ |
| T-S4-namesake(E9) | B | `name(`=函数 vs `X::/new X/#[X`=类 | 表驱动(namesake.php 语义) | ⬜ 可派 |

### S5-S8 — 协议 payoff（语义就绪后多为 Tier A/D，适合 opencode）
- S5：`T-S5-hover`(A 薄分发+markdown 格式)、`T-S5-definition`(A)、`T-S5-docsym`(A)、`T-S5-wssym`(A)——都吃 S2-S4 的 `resolve*`。
- S6：`T-S6-completion-member`(A)、`T-S6-completion-bareword`(A)、`T-S6-signature`(A, activeParameter)。
- S7：`T-S7-references`(A 索引扫+作用域裁剪)、`T-S7-rename`(A, >200 拒/跳字符串注释)、`T-S7-dochighlight`(D 复用 refs)。
- S8：`T-S8-impl`(A)、`T-S8-typedef`(A)、`T-S8-semtokens`(B 词法 legend)、`T-S8-diagnose`(A ERROR→publish)、`T-S8-folding`(B 大括号块, 极便宜)。

### S9-S10
- S9 魔法分发 L1/L2/L3 + `tools/*.py` 移植：🔴 主控设计 L1 规则，L2/L3 采集脚本属 Tier C 移植。
- S10 内置库 phpsigfiles(3777 函数+705 类)+fixtures/cases(150) 移植：Tier C 数据搬运为主，**opencode/脚本最擅长**；`T-S10-sigload`、`T-S10-cases-port`(把 cases.json 转 Go 回归表)。

## 5. 派发节奏（建议）

```
第1波(纯函数/数据,先验证降档见效): positions(若红→主控写) → doc-extract → rpcframe → lsptypes → config → log
第2波(解析机械片,内联 sitter API): parser-types → build-decl/member/expr → parser-symbols → doc-associate
第3波(主控主导): parse入口 → S3 schema/query → S4 契约+实现
第4波(payoff,A/D): S5-S8 handler 薄分发 → S7/S8 边角 → S10 数据
```

每票走完必过：**主控自跑 `go build ./... && go test ./internal/<pkg>/...`**（R1），绿才记进度、才推下一票。红→按 §2 降级规则处理。

## 6. 对"更细拆"的诚实回答

- **能**——按 §2/§3 把票降级成 fill-in-the-blanks，机械片（S0 协议壳、S1 纯函数/映射、S10 数据、S5-S8 薄 handler）可让 opencode 高比例一次过。
- **但不该全拆给 opencode**——S3 索引与 S4 语义（E1-E3）需同时持有跨文件不变量，弱模型连"一个不依赖任何外部信息、只需正确推理的小函数"都常出错（positions 代理对/CRLF 即证），这些主体我写、它填周边。颗粒度救不了能力天花板。
- 真正让它"完全清晰可执行"的是**契约+骨架+降档+oracle**四件套，而非单纯把票切碎。

## 7. Wave-1 实测回写（2026-12-17 06:53）

5 票并发派发（12min 硬超时）：

| 结果 | 票 | 现象 |
|---|---|---|
| ✅ opencode 一次过 | lsptypes / config / logx | 单 struct 定义 / 单 Load 函数 / 单 Logger + 3 方法——**≤80 LOC 且函数少** |
| ✅ opencode 一次过 | positions | 单 Mapper 类型 + 3 主方法，124 LOC |
| 🔴 opencode 卡死（0 writes） | rpcframe | 模型把 Go 代码当**正文文本**贴出（"```go\npackage jsonrpc..."），然后 bash `go vet` 失败，循环叙述不动手 |
| 🔴 opencode 卡死（0 writes） | doc-extract | 读完测试后说"我理解了，现在写实现"——然后**停在那里**，从未调 write |

**能力天花板的精确边界（本轮回写 §6）**：
- 单函数 or 单类型 + ≤2 个 method：**能做**（positions 3 方法、logx 3 方法都过）。
- 多函数协作（≥3 个 helper）+ 边界处理（str strip + regex + switch + join）：**不能做**。rpcframe 需要 New/Read/Write + header 解析 + EOF/截断/坏长度分支，共 ~6 个概念；doc-extract 需要 stripFences + Extract + 4 个 parse 子函数 + regex。**弱模型会"想清楚了但没写下来"**。

**新增降级规则（补进 §2）**：
- 若日志出现"assistant text 含 ```go fenced block + tools=X>0 但 writes=0"——**立刻 kill 并主控接手**，别 retry 同票。这是"叙述型死循环"，改票面没用。
- Tier B 上限收紧到 "1 个 struct + ≤3 个 method/函数"；再多就拆 Tier A（骨架我写、留 `panic("TODO")` 体让 opencode 填），或主控直接自写。
- 主控自写不是失败——**这是协议**（§1 铁律 R1/R6：验收以 oracle 为准，不care作者）。

## 8. Wave-2/3 自主推进回写（2026-12-17 08:35）

用户授权"推进完整个 plan，自决选型，跑完再核对"。按 §7 的能力天花板结论，**S1 语义/解析主体全部主控自写**（不再浪费 12min/票试错），只保留已验证能过的纯函数票。落地成果（`make regress` 全绿：build+vet+test+selftest）：

| 切片 | 交付 | 作者 | 验证 |
|---|---|---|---|
| S0 | jsonrpc frame + **dispatch/Serve**(通知/exit) + lsp types + config + logx | 混合 | `_test.go` + E2E |
| S1 | positions（前序）、**parser typed-AST**（class/interface/trait/enum/function + method/property/const/param + extends/implements/traits + namespace/use + define/const 全局）、**增量 Reparse(EditInput)**、**Symbols()**、docblock 紧邻绑定 | **主控** | parser 表驱动 + **语料 golden 快照**(testdata/golden) |
| S2 | index.BuildFile + **@property/@method 合成** + **@var/@return 补类型** | **主控** | file_test |
| S3 | Workspace 跨文件索引 + **继承合并 Merge()** + use 别名/命名空间解析 + **Save/Load(版本戳)** + **BuildDir 冷启动** + RemoveFile 增量 | **主控** | workspace/build_test（含 4 语料往返） |
| S4 | semantic 词法接收者判别（$this-> / `Class::` / `new` / self-static / 全局函数 / 裸类词）+ hover 解析 | **主控（子集）** | hover_test 5 例 + **真语料 21/21 `$this->` 命中** |
| S5 | LSP server over stdio：initialize/didOpen/didChange/didClose/**hover/definition/documentSymbol/workspaceSymbol/foldingRange** + `--selftest` | **主控** | lsp E2E（走 jsonrpc 帧编解码全链路） |

规模：**2833 行实现 + 1346 行测试**。`internal/{parser,index,semantic}` + `cmd/phpls-server` 端到端可跑，object.class.php 冷启动索引后 `$this->` hover 21/21。

### 尚未做（plan 剩余，非本轮授权能穷尽）
- **S4 难片**：E2 链式 `@return` 推断（`M('t')->`/`loadModel` 约定）、E3 块窗口局部变量类型、静态工厂接收者、`@param` 散文类型。当前 `$var->` 仅认声明类型/别名，未做数据流。
- **S6** completion（成员列表 + 裸词前缀 + activeParameter）、signatureHelp。
- **S7** references、rename、documentHighlight。
- **S8** implementation、typeDefinition、**semanticTokens**、**diagnostics**(ERROR 节点已有 HasSyntaxError，未接 publishDiagnostics)。
- **S9** 魔法分发 L1/L2/L3 + `tools/*.py` 移植。
- **S10** 内置库 phpsigfiles(3777 函数/705 类) + **cases.json 150 条回归表移植**（parity DoD 的硬指标）。
- fiddly：didChange 目前 Full 同步；增量 Edit 通道已就绪但未接 Buffer 差分。

### 判据复盘
- 解析/语义这类"多 helper 协作 + 跨文件不变量"确证超弱模型上限，主控直写比派发快一个数量级（本轮 S1-S5 主体约 2k 行手写 + 全绿，若逐票派发按 §7 命中率会大量超时）。
- 下一步 ROI 最高：**S10 数据移植（脚本化，可交 opencode/脚本）** 解锁 §7 DoD 的 150 用例回归 → 有了它才能量化 parity 覆盖率；以及 **S6/S7 薄 handler**（吃现成 resolve*，Tier A）。
- 全程未 commit（守用户"不自动提交"）。

