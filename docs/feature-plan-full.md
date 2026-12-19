# Go PHP LSP — 完整特性规划（Full Feature Plan）

> begin_at: 2026-12-16 23:58:23 +0800
> 仓库: `~/Go/phpls-go` ｜ 基线: `~/Java/phpls-netbeans`（NetBeans 版）
> 本文 = "做到什么算完整"的**唯一权威清单**。真值来源：`server/test/cases.json` 150 条用例 + 26 fixtures + README 能力矩阵 + `PhpLspServer.java` 声明的 ServerCapabilities。
> 配套：选型见 [spec-s0-s1-parser.md](file://~/Go/phpls-go/docs/spec-s0-s1-parser.md)。

## 0. 一句话范围

Go 版的"完整" = **与 NetBeans 版逐能力对齐**（parity，下方 §2 的 12 个已声明能力 + §4 的 9 个底层引擎），并**显式列出标准 LSP 里 NetBeans 版也没做的缺口**（§3），由你逐项决定 Go 版是否补做。Parity 不是终点而是 v1；缺口是 v2 backlog。

---

## 1. 特性总览分类树

```mermaid
graph TD
  ROOT[Go PHP LSP 完整特性]
  ROOT --> P[协议/基础设施]
  ROOT --> A[已声明 LSP 能力 parity]
  ROOT --> E[底层语义引擎]
  ROOT --> G[标准 LSP 缺口 v2]

  P --> P1[JSON-RPC stdio]
  P --> P2[initialize/capabilities 协商]
  P --> P3[文档同步 Full 缓冲镜像]
  P --> P4[多工作区索引隔离 userdir]
  P --> P5[工作区根定位 root-marker]
  P --> P6[冷/热启动索引]

  A --> A1[hover] --> A --> A2[definition]
  A --> A3[completion] --> A4[signatureHelp]
  A --> A5[references] --> A6[rename+prepareRename]
  A --> A7[implementation] --> A8[typeDefinition]
  A --> A9[documentSymbol] --> A10[workspaceSymbol]
  A --> A11[semanticTokens] --> A12[diagnostics]

  E --> E1[接收者形态解析 4 形状]
  E --> E2[调用返回值推断]
  E --> E3[局部变量类型推断]
  E --> E4[内置库 phpsigfiles]
  E --> E5[跨文件索引/持久化/增量]
  E --> E6[docblock 标签解析]
  E --> E7[魔法分发 L1/L2/L3]
  E --> E8[位置映射 UTF-16/CRLF]
  E --> E9[同名按位形判别]

  G --> G1[callHierarchy/typeHierarchy]
  G --> G2[codeAction]
  G --> G3[formatting 三件套]
  G --> G4[foldingRange]
  G --> G5[inlayHint]
  G --> G6[documentHighlight]
  G --> G7[codeLens]
  G --> G8[declaration]
```

---

## 2. 已声明能力清单（parity 必做，逐子特性）

每条标：**行为契约**（NetBeans 版实测语义）· **代表 fixture** · **归属切片**。

### 2.1 textDocument/hover（94 用例，最大面）

| # | 子特性 | 行为契约 | fixture | 切片 |
|---|---|---|---|---|
| H1 | `$this->prop` | 解析 @property（含继承链）→ 类型 + doc 首句 | thisannot.php | S4/S5 |
| H2 | `$this->method()` | 跨文件多级继承 + 同文件声明 | declhover.php | S3/S4 |
| H3 | `CLASS::` 成员 | 方法 + 类常量 | staticfn.php | S4/S5 |
| H4 | 类词 | 含内置类；全局命名空间优先 | iface.php | S4/S10 |
| H5 | 项目全局函数 | 声明行 + docblock 首句（如 `zget`） | main.php | S2/S3 |
| H6 | 同名函数/类按位形判别 | `cookie(`=函数，`Cookie::`/`new Cookie(`/`#[Cookie(`=类 | namesake.php | S4(E9) |
| H7 | ext/model 扩展方法 | 如 `feishuapi` | thinkmodel.php | S3/S4 |
| H8 | 全局常量 | 显示 `define()` 原行 | lfconst.php | S2/S3 |
| H9 | 链式方法 | 含返回值推断、ext/model 链、全局函数调用接收者 `load()->classs()` | newchain.php | S4(E1/E2) |
| H10 | 局部变量 | 含 `catch(Exception $e)` 内置类成员 | hovervars.php | S4(E3) |
| H11 | 属性自身 doc 里的 `$prop` | 按名匹配所属类字段，标 class property | annotated.php | S4(E6) |
| H12 | 魔法分发 | 含 L2 调用点计数、L3 运行时验证 | dynmember.php | S9 |
| H13 | 参数类型（来自 @param 散文） | hover 形参显类型 | declhover.php | S4(E6) |
| H14 | 重赋值/标量/array/调用结果 局部变量 | 各类赋值的局部推断 | hovervars.php | S4(E3) |

### 2.2 textDocument/definition（30 用例）

| # | 子特性 | 行为契约 | fixture | 切片 |
|---|---|---|---|---|
| D1 | 字段声明处优先 | 父类 @property / 属性声明行 → 类型定义 | thisannot.php | S4 |
| D2 | 类定义 / 项目全局函数声明行 | 调用位优先函数 | main.php | S3 |
| D3 | 全局常量定义 | 跳 config/zentaopms.php | lfconst.php | S3 |
| D4 | 类常量 `X::CONST` | 声明行 | staticfn.php | S4 |
| D5 | 方法声明 | 含继承自祖父类、同文件声明 | declhover.php | S3/S4 |
| D6 | `parent::` | 跳父类 | hookthis.php | S4 |
| D7 | 魔法分发 | 跳 `__call` | dynmember.php | S9 |
| D8 | 普通局部变量 | 跳**最近绑定赋值**（`$x=`/`foreach as $x`，同块光标前最后一次） | varscope.php | S4(E3) |
| D9 | 类体属性标记 `@var Type $prop` | 跳属性声明行 | annotated.php | S4(E6) |

### 2.3 textDocument/completion（8 用例，triggerCharacters + resolveProvider）

| # | 子特性 | 契约 | fixture | 切片 |
|---|---|---|---|---|
| C1 | `$this->` 列全部字段 + 继承方法 | | thisannot.php | S4/S6 |
| C2 | `$this->prop->` 声明方法 + L2 魔法成员 | | dynmember.php | S6/S9 |
| C3 | `CLASS::` 方法 + 类常量 + 静态字段 | | staticfn.php | S6 |
| C4 | `(new X)->`/`M('t')->`/`load()->` 接收者成员 | 含链中字段段 | newchain.php | S6(E1) |
| C5 | 裸词前缀兜底 | 类/全局函数/常量，覆盖 `new `/`extends`/`TABLE_` | namesake.php | S6/S10 |

### 2.4 其余能力

| 能力 | 用例 | 契约要点 | fixture | 切片 |
|---|---|---|---|---|
| references（7） | 索引级：类/方法/常量/函数全库使用点，含声明处；普通变量走作用域裁剪（同文件绑定块）；`global $x` 唯一跨体别名 | iface.php / varscope2.php | S3/S7 |
| rename + prepareRename（2） | 全局标识符跨文件；变量/参数受作用域裁剪；字符串/注释不动；索引查无或>200 处拒绝 | varscope2.php | S7 |
| implementation（3） | 类词子类反查（superTypes 全扫） | implmore.php | S4/S8 |
| typeDefinition（2） | `$this->prop` 字段类型类；链式/静态按 `@return`；裸类词即定义 | hookthis.php | S8 |
| documentSymbol（1） | 两级大纲 class→method/field（过滤 @method/@property 合成项）+ 顶层函数 + 全局常量 | declhover.php | S5 |
| workspaceSymbol（2） | 类 + 全局函数按前缀 | main.php | S5 |
| signatureHelp（1, triggerChars） | 链式/`$this->`/`CLASS::`/全局函数 参数签名 + activeParameter | declhover.php | S6 |
| semanticTokens/full | 词法级：关键字/字符串/数字/变量 + 上下文分类标识符；注释留给 TextMate | hovervars.php | S8 |
| diagnostics (publishDiagnostics) | 解析级语法错误；didOpen/didChange 后推送、修复清空；`#[` 未闭合不崩 | attrunclosed.php | S8 |

---

## 3. 标准 LSP 缺口（NetBeans 版未做 → Go 版按需决定）

**这些不在 parity 范围内**，列出来是让你明确"要不要比现状多做"。

| 特性 | 现状(NB) | Go 版建议 | 依赖 | 成本 |
|---|---|---|---|---|
| callHierarchy | 未实现(README 承认) | v2 再做 | S2/S3 符号图 | 中 |
| typeHierarchy | 未实现 | v2（有 implementation 可低成本补） | S3 | 低 |
| declaration | 未声明 | v2（与 definition 共享链） | S3/S4 | 低 |
| documentHighlight | 未声明 | **建议 v1 就补**（复用 references 裁剪，几乎免费，体验提升明显） | S7 | 低 |
| codeAction | 未做 | v2（quick fix 需语义诊断） | S8 | 中 |
| formatting/range/onType | 未做 | **不建议自研**——接外部 `php-cs-fixer`/`Pest`，Go 版只 spawn 进程 | 外部 | 中 |
| foldingRange | 未做 | **建议 v1 补**（tree-sitter 天然给大括号/块节点，极便宜） | S1 | 低 |
| inlayHint | 未做 | v2（参数名/返回类型内联，依赖 S4 推断） | S4 | 中 |
| codeLens | 未做 | v2 | S3 | 中 |

> 我的独立判断：`foldingRange` 和 `documentHighlight` 是"低成本高回报"，Go 版应顺手在 v1 就做（比 NetBeans 现状更好且几乎不额外花钱）；`formatting` 别自研；其余留 v2。等你拍板。

---

## 4. 底层语义引擎（决定成败，S1 之上必须建）

```mermaid
graph LR
  subgraph 解析底座[S1 已定 tree-sitter]
    CST[CST+增量] --> TAST[typed-AST]
  end
  TAST --> E6[E6 docblock 标签]
  TAST --> E8[E8 位置 UTF-16/CRLF]
  E6 --> IDX[E5 跨文件索引]
  TAST --> IDX
  IDX --> E1[E1 接收者4形状]
  E1 --> E2[E2 返回值推断]
  IDX --> E3[E3 局部变量类型推断]
  E2 --> E3
  IDX --> E9[E9 同名按位形判别]
  E1 --> HOV[hover/definition/completion/signature]
  E2 --> HOV
  E3 --> HOV
  E6 --> HOV
  IDX --> E7[E7 魔法分发 L1/L2/L3]
  E7 --> HOV
  E4[E4 内置库 phpsigfiles] --> HOV
```

| 引擎 | 内容 | 关键点（从 README/上游 commit 提炼） | 切片 | 难度 |
|---|---|---|---|---|
| E1 接收者形态 | `->` 左只认 4 形状：`$this->…`、`$localVar->…`、`(new X)->…`、调用表达式(`M('t')`/`D('M:t')`/`load()->`) | hover/definition/typeDef/signature 共用 `resolveReceiverHandle`；completion 因带前缀另有一套同形 | S4 | 高 |
| E2 返回值推断 | 链中方法按 `@return`：`$this/self/static` 保接收类；显式类名解析；`loadModel('x')→xModel` 约定；无 @return 扫裸返回(`return $this`/唯一`return new X`，多类=不确定) | 静态工厂作接收者(`Foo::factory()->`)仍未支持(已知边界) | S4 | 高 |
| E3 局部变量类型推断 | `$var=expr` 窗口=光标所在块；块判不出只认非函数作用域赋值；来源：`$this->`链/`new`/模型工厂/全局函数 `@return`/静态调用/别名跳≤5 | 内置函数 @return 不参与；`array/string/mixed` 标量名不认；非流敏感 | S4 | 高 |
| E4 内置库 | phpsigfiles stub：3777 内置函数 + 705 内置类签名/PHPDoc 首句；13 语言构造单表(die/exit/echo) | 可复用同源数据文件 | S10 | 中 |
| E5 索引 | 跨文件类/函数/常量/成员，持久化缓存(var/cache)，增量，冷启动全量 | NB 版冷启 ~2min、热启 4-13s；Go 版索引格式需自定(NB 的 clz 分位格式不可照搬) | S3 | 最高 |
| E6 docblock | 解析 `@property/@method/@var/@param/@return`；tree-sitter 里是 program 前置 comment，需紧邻匹配 | @property 是禅道核心（object.class.php 65 条） | S2 | 中高 |
| E7 魔法分发 | L1 规则推断 + L2 调用点收割 + L3 运行时探针验证 | 探针注入/harvest 工具(tools/*.py)需移植 | S9 | 高 |
| E8 位置映射 | byte/Point(字节列)→LSP UTF-16；CRLF；tab；代理对 | NB 版专门修过 CRLF 偏移(commit 41f8b9e)；Go 版第一号坑 | S1 | 高(易错) |
| E9 同名判别 | 调用位 `name(`=函数；`X::`/`new X`/`#[X` =类 | 与 E1 耦合 | S4 | 中 |

---

## 5. 能力→切片依赖图（完整 WBS）

```mermaid
graph TD
  S0[S0 骨架] --> S1[S1 tree-sitter 解析层]
  S1 --> S2[S2 单文件符号+docblock E6]
  S2 --> S3[S3 跨文件索引 E5]
  S3 --> S4[S4 继承/类型/接收者 E1-E3,E9]
  S1 --> S5[S5 LSP协议+同步 E8 + hover/def/docSym/wsSym]
  S4 --> S5
  S4 --> S6[S6 completion+signatureHelp]
  S3 --> S6
  S3 --> S7[S7 references+rename+documentHighlight]
  S4 --> S7
  S4 --> S8[S8 implementation+typeDef+semanticTokens+diagnostics+foldingRange]
  S3 --> S9[S9 魔法分发 L1/L2/L3 E7]
  S2 --> S9
  S3 --> S10[S10 内置库 E4 + 回归夹具移植]
  S10 --> S5
  S10 --> S6
```

关键路径：`S0→S1→S2→S3→S4` 是底座，S5 之前无法端到端 hover。`S3`（跨文件索引）是白嫖断供最狠处，Go 无现成等价，必须自研（Bleve 或自建倒排）。

### 切片→特性归属

- **S0** 骨架、Makefile、vendor、CI、空 server 桩
- **S1** E8 位置 / typed-AST / docblock comment 抽取 / 增量解析（见另一 spec）
- **S2** E6 docblock 标签解析 + 单文件符号表（类/方法/字段/函数/常量骨架）
- **S3** E5 跨文件索引 + 持久化 + 增量 + 冷/热启动
- **S4** E1 接收者 / E2 返回值 / E3 局部变量 / E9 同名 / 继承链合并 @property
- **S5** 协议(§1 P1-P3) + hover(全部 H) + definition(全部 D) + documentSymbol + workspaceSymbol
- **S6** completion(全部 C) + signatureHelp
- **S7** references + rename + （新增）documentHighlight
- **S8** implementation + typeDefinition + semanticTokens + diagnostics + （新增）foldingRange
- **S9** 魔法分发 L1/L2/L3 + tools 移植
- **S10** 内置库 phpsigfiles + fixtures/cases 移植

---

## 6. 工作量分布（含新增缺口）

| 切片 | LOC(Go) | 人天 | 谁做 |
|---|---|---|---|
| S0 | 0.3–0.5k | 2–3 | opencode |
| S1 | 3–4k | 8–12 | 我设计+opencode |
| S2 | 4–6k | 10–15 | 我出契约+opencode |
| S3 | 4–6k | 12–18 | **我主导** |
| S4 | 4–6k | 15–20 | **我主导** |
| S5 | 2–3k | 6–8 | opencode |
| S6 | 2–3k | 8–10 | 混合 |
| S7 | 1.5–2.5k | 6–8 | 混合（含 docHighlight +0.5k） |
| S8 | 2–3.5k | 7–9 | opencode（含 foldingRange +0.5k） |
| S9 | 2–3k | 8–12 | **我主导** |
| S10 | 2–3k | 8–10 | opencode（数据搬运为主） |
| **合计 parity** | **~29k–42k** | **~90–125 人天 ≈ 4–6 月** | — |
| v2 缺口(callHierarchy/codeAction/inlayHint/typeHierarchy/codeLens) | +6–10k | +20–35 人天 | 另计 |

---

## 7. 验收标准（全特性 parity DoD）

```mermaid
stateDiagram-v2
  [*] --> 索引就绪: 冷启动全量
  索引就绪 --> 就绪: 热启动加载缓存
  就绪 --> 就绪: didChange 增量重解析
  就绪 --> 降级: 缓冲未保存(NB 版靠镜像不降级)
  降级 --> 就绪: 保存
```

- 移植 `cases.json` 150 条 + 26 fixtures 到 Go 版，**同坐标结果一致**（尤其 94 hover）。
- 位置换算负控：CJK/代理对/CRLF/tab 与 NB 版逐字节对齐。
- 语法鲁棒：未闭合 attribute/blob/半截文件 → 有 ERROR 节点但不崩不超时。
- 已知边界(H6 静态工厂接收者、闭包同名遮蔽、无 callHierarchy)可 xfail 但要显式挂起、可追溯。
- 全程 `go build && go test` 绿，不自动 commit。

---

## 8. 待你拍板的开放项

1. §3 缺口：`documentHighlight` / `foldingRange` 是否纳入 v1（我建议纳入）？其余是否留 v2？
2. `formatting` 接外部 php-cs-fixer spawn，还是彻底不做？
3. v1 目标就是"§2 parity 全绿"，还是要求连 §4 的静态工厂接收者等已知边界也补齐（成本显著上升）？
4. 里程碑切法认不认 §5/§6 的关键路径（S0→S1→S2→S3→S4 先行，S5 后才有端到端 hover）？

认可后我从 S0 起，按 §8 混合调度逐片推。
