# SPEC S0+S1 — Go PHP LSP：仓库骨架与 tree-sitter 解析层

> begin_at: 2026-12-16 23:50:55 +0800
> 仓库: `~/Go/phpls-go`（module `github.com/web3d/phpls-go`）
> 状态: 待评审。本 spec 只覆盖 S0（骨架）+ S1（解析层）；S2+ 另起。
> 上游参照: `~/Java/phpls-netbeans`（NetBeans headless 版，自研 7.2k 行胶水 + 白嫖整套 NB PHP 引擎）

## 1. 背景与选型结论（已实测，非拍脑袋）

同一语料（4 个真实禅道文件：含 `__call`、65 个 `@property` 的 `object.class.php`、29KB `imModel`）+ 6 个 PHP8 构造，对三个候选解析栈实测：

| 候选 | 结论 | 关键证据 |
|---|---|---|
| z7zmey/php-parser v0.7.2 | ❌ 出局 | `?->`/`match`/named-args/enum/promoted-ctor **5/6 解析失败**；2020 停更。PHP7 解析器 |
| ANTLR grammars-v4/php | ❌ 不选 | nullsafe `?->` **无独立 token**（且 `?>` 与 `PHPEndSingleLineComment` 词法冲突）；grammars-v4 不测/不发 Go target；需 Java jar 现生成、把 JVM 塞回构建链 |
| **tree-sitter-php (smacker v0.0.0-2024-08)** | ✅ **定案** | 6/6 PHP8 全过；真实语料 `hasError=false`；nullsafe 是独立节点 `nullsafe_member_call_expression`；增量 + 强错误恢复；纯 cgo 无 Java；`@property` 从 `comment` 节点可取 |

**共同前提**：tree-sitter 只给 **CST（语法树）+ 字节偏移，无任何语义层**。类型解析、继承、跨文件索引（S2/S3/S4）一律自建。NetBeans 白嫖在语义层彻底断供——这是 Go 版工作量的主体来源，不因解析栈选型而改变。

## 2. 目标与非目标

S0 目标：可编译/可跑/可测的空壳 LSP server + 目录约定 + vendor + CI + 回归夹具机制。
S1 目标：一个**稳定的解析底座**——把 tree-sitter CST 封装成 typed-AST、做好位置映射、把 docblock 关联到声明节点、支持增量重解析。

非目标（明确不做）：任何 LSP 语义功能（hover/definition/…）、跨文件索引、类型推断。S1 只保证"给一个 PHP 文件，产出结构化、位置正确的 AST + 符号骨架"。

## 3. 分层架构

```mermaid
graph TD
  C[LSP Client: Kate / Qoder 扩展] -->|JSON-RPC stdio| L[LSP 层 glsp<br/>S5]
  L --> SEM[语义层<br/>S2 符号索引 / S3 跨文件 / S4 类型继承]
  SEM --> AST[typed-AST 层<br/>S1 本 spec]
  AST --> TS[tree-sitter-php<br/>CST + 增量]
  AST --> DOC[docblock 关联<br/>@property/@method/@var/@return]
  AST --> POS[位置映射 byte/Point → LSP UTF-16]
  TS --> SRC[文档缓冲 Buffer<br/>Full/增量同步]
  S3 -.持久化索引.-> IDX[(var/cache 索引)]
  classDef s1 fill:#1f6feb55,stroke:#1f6feb;
  class AST,DOC,POS,SRC s1;
```

蓝底为 S1 交付范围。S5/S2/S3/S4 仅画位，不在本 spec。

## 4. S0 — 仓库骨架

### 4.1 目录布局

```
phpls-go/
  go.mod  go.sum
  vendor/                # go mod vendor 提交（让 opencode 能读第三方源码，见 §8 权限坑）
  cmd/phpls-server/      # main.go：stdio 起 server（S5 前只做 initialize/shutdown 桩 + 日志）
  internal/parser/       # S1：tree-sitter 封装、typed-AST、位置映射、docblock
  internal/positions/    # S1：UTF-16 位置/范围换算（独立可测，重点回归）
  internal/doc/          # S1：缓冲与增量同步（docblock 前置匹配也在这）
  internal/lsp/          # S5 占位
  spike/                 # 本次选型探针，保留作证据，非生产代码
  testdata/corpus/       # 真实禅道语料（脱敏）+ fixtures
  docs/                  # 本 spec 等
  Makefile               # build / test / regress / gen
  .github/workflows/ci.yml  或  regress.sh
```

### 4.2 构建/测试命令（Makefile 目标）

- `make deps`: `go mod tidy && go mod vendor`（GOPROXY=`https://goproxy.cn,direct`，CGO_ENABLED=1）
- `make build`: `go build ./...`
- `make test`: `go test ./internal/...`
- `make regress`: `go test` + 语料快照比对（见 §7）
- 环境前置：`PATH=$HOME/.local/go/bin:$PATH`（go1.26.5），gcc（tree-sitter cgo 需，本机 GCC 16.2.1 已具备）

### 4.3 vendor 决策

**必须 `go mod vendor`**。原因：S1 spike 期间 opencode 默认权限拒绝读 `~/go/pkg/mod`（`external_directory ... auto-rejecting`），导致它无法核对第三方 API。vendor 后库源码进仓库 `vendor/`，opencode 的编辑循环可读，机械片才能真正白嫖本地模型。

## 5. S1 — tree-sitter 解析层

### 5.1 解析入口与生命周期

```mermaid
sequenceDiagram
  participant D as 文档事件
  participant B as Buffer(internal/doc)
  participant P as Parser 封装
  participant T as tree-sitter
  D->>B: didOpen(full text)
  B->>P: Parse(text)
  P->>T: parse(nil, bytes)
  T-->>P: *Tree(root CST)
  P-->>P: BuildTyped(root) → typed-AST + 符号骨架
  D->>B: didChange(range/incremental)
  B->>P: Edit(oldTree, ranges, newText)
  P->>T: parse(oldTree, bytes) 增量
  Note over T: 仅重解析受影响子树
```

约束：tree-sitter 输入是字节数组；`Parser.SetLanguage(php.GetLanguage())` 复用；每文档持一棵 `*Tree` 供增量 `Edit`。

### 5.2 typed-AST 映射表（真实 node type，已 dump 取证）

CST 是"具体语法树"（含 `#[`、`;`、`{` 等匿名 token）。S1 在其上建薄封装，只暴露语义相关节点：

| Go 类型 | tree-sitter node type | 直接子节点（关键） |
|---|---|---|
| `File` | `program` | 声明列表 + 前置 `comment` |
| `ClassDecl` | `class_declaration` | `attribute_list` · `class` · `name` · `base_clause`(extends) · `declaration_list` |
| `InterfaceDecl` | `interface_declaration` | `name` · `declaration_list` |
| `TraitDecl` | `trait_declaration` | `name` |
| `MethodDecl` | `method_declaration` | `name` · `formal_parameters` · 返回 `named_type` · `compound_statement` |
| `FunctionDecl` | `function_definition` | `name` · `formal_parameters` |
| `PropertyDecl` | `property_declaration` | `visibility_modifier` · `optional_type`(`?`+`primitive_type`) · `property_element`(`variable_name`) · `property_initializer` |
| `Param` | `simple_parameter` / `variadic_parameter` | 类型 · `variable_name`(`$`+`name`) |
| `Attr` | `attribute_list`→`attribute_group`→`attribute`→`name` | PHP8 属性组 |
| `NullsafeCall` | `nullsafe_member_call_expression` | `member_access_expression` · `?->` · `name` · `arguments` |
| `MethodCall` | `member_call_expression` | 链式接收者候选（S4 用） |
| `Docblock` | `comment` | 文本含 `@property/@method/@var/@return` |
| `Name` | `name` | 标识符（含 `$` 前的裸名） |

> 注：`declaration_list`/`compound_statement` 等容器节点在封装里"压平"为子声明切片，不暴露匿名 token。S1 只做 CST→typed 的**结构映射**，不做作用域/类型解析（那是 S2/S4）。

### 5.3 位置映射（本层第一号坑，重点回归）

tree-sitter `Point` = **{Row(0-based), Column(字节列)}**，另有 `StartByte/EndByte`。LSP `Position` = **{line(0-based), character(UTF-16 code unit 偏移)}**。禅道注释大量中文（`定义组件基类…`），**字节列 ≠ UTF-16 列**，直接用 Point.Column 会把光标位置整体右偏。

```mermaid
flowchart TD
  A[给定 byteOffset] --> B[定位所在行 lineIdx]
  B --> C[取该行起点到 byteOffset 的字节切片 prefix]
  C --> D{prefix 含非 ASCII?}
  D -->|否| E[utf16Col = len prefix bytes]
  D -->|是| F[对 prefix 做 rune 解码<br/>累加 UTF-16 code unit]
  F --> G[utf16Col = Σ u16len each rune]
  E --> H[LSP Position{lineIdx, utf16Col}]
  G --> H
```

强制实现：
- 维护每文件 `[]lineStartByte`，O(log n) 定行。
- UTF-16 计数用 `utf16.Encode([]rune(s))` 长度；处理代理对（emoji/生僻字 = 2 code unit）。
- 双向：`byte→LSP Position` 和 `LSP Position→byte` 都要有（S5 收请求时反查）。
- **负控回归**：CJK 行、代理对行、`\r\n`（NetBeans 版专门修过 CRLF 偏移，见上游 commit `41f8b9e`）、tab 制表列（LSP 按字符不按视觉列）四类必须各有断言。

### 5.4 docblock 关联

`comment` 节点是 `program` 层的**兄弟前置节点**，不挂在声明上（实测：类注释在 `class_declaration` 之前）。S1 提供 `DocblockFor(decl)`：取"同缩进、紧邻于该声明之前、且不与上一声明跨语句"的最后一个 `comment`。

```mermaid
sequenceDiagram
  participant P as BuildTyped
  participant L as 线性 node 流
  P->>L: 遍历 program 子节点
  L-->>P: comment(C1) class_declaration(A) method(M)...
  Note over P: pendingDoc = C1
  P->>P: 遇 class_declaration → 绑定 C1，清 pendingDoc
  P->>P: 遇 method → 若其前有 comment 则绑定，否则继承属性 doc? (不，仅紧邻)
```

@ 标签解析：绑定后用正则抽 `@property Type $name`、`@method Ret name(args)`、`@var`、`@return`（S1 只提供抽取原语，跨文件解析属 S2/S4）。

### 5.5 S1 对外接口（草案）

```go
// internal/parser
type Tree struct { /* 持 *sitter.Tree + typed 根 */ }
func Parse(lang *sitter.Language, src []byte) (*Tree, error)
func (t *Tree) Reparse(src []byte, edits []Edit) (*Tree, error) // 增量
func (t *Tree) File() *File                                    // typed 根
func (f *File) Symbols() []Symbol                              // 类/方法/字段/函数骨架(不含跨文件)

// internal/positions
type Mapper struct{ /* lineStartByte, per-doc */ }
func NewMapper(src []byte) *Mapper
func (m *Mapper) ByteToPos(b int) lsp.Position
func (m *Mapper) PosToByte(p lsp.Position) int
func (m *Mapper) Range(startByte, endByte int) lsp.Range

// internal/doc
func DocblockFor(program *sitter.Node, decl *sitter.Node, src []byte) (doc string, ok bool)
```

## 6. 目录/包依赖

```mermaid
graph LR
  cmd/phpls-server --> internal/lsp
  internal/lsp --> internal/parser
  internal/parser --> internal/positions
  internal/parser --> internal/doc
  internal/parser --> vendor[tree-sitter-php]
  positions --> stdlib[unicode/utf16]
```

包边界即写边界：S1 的三包（parser/positions/doc）互不依赖外部语义，可并行交给 opencode（positions 和 doc 是纯函数，最易自动化）。

## 7. 测试计划

- 单元：`positions` 四类负控（§5.3）；`doc` 紧邻匹配（含嵌套类内方法）；`parser` typed 映射（对 §5.2 每类节点一条断言，取 dump 输出做金标）。
- 快照（golden）：`testdata/corpus/*.php` → `Symbols()` 序列化成 JSON，diff 基线。语料改动即暴露回归。
- 鲁棒性：半截 PHP（未闭合 class）、超长 base64 blob（对应上游 `bigblob.php`/正则炸栈问题）、`#[Attr]` 未闭合（对应上游 `attrunclosed.php`）——tree-sitter 应产出带 ERROR 节点但**不 panic、不超时**。
- 复用现有夹具语义：把 `~/Java/phpls-netbeans/server/test/fixtures` 里解析相关的几个（annotated/attrline/attrunclosed/crlf/bigblob）拷进 `testdata/fixtures` 做等价性对照。

## 8. opencode 调度与省 token

```mermaid
graph TD
  SPEC[我写 spec + ticket] -->|机械片| OC[opencode run<br/>本地 Qwen4-35B-A3B 0成本]
  OC --> BUILD[go build && go test]
  BUILD -->|绿| GATE[我读 diff 验收]
  BUILD -->|红| OC
  SPEC -->|硬片 S3/S4/S9| DESIGN[我出接口+NetBeans行为契约] --> OC
  GATE --> NOCOMMIT[不自动 commit，等用户]
```

- 机械片（S0 骨架、positions/doc 纯函数、fixtures 搬运、LSP handler 壳）→ 直派 opencode。
- 硬片需读第三方库 API → **依赖 vendor**（§4.3）否则 opencode 撞 `external_directory` 权限墙。
- 每片一 session（`opencode run --dir ~/Go/phpls-go --title S<n> --format json`），验收门 = `go build && go test` + §7 快照。
- 我读 diff 耗本会话 token，故 ticket 越精确、返工越少越省。

## 9. 风险与开放问题

1. **cgo/发布**：tree-sitter 靠 cgo。纯 Go 单二进制发布需目标平台 C 工具链或 `CGO_ENABLED` 交叉编译策略——待 S0 定打包方案（对照上游 Java 版"离散 jar + classpath"偏好，Go 侧对应"静态二进制 + embed 语料"）。
2. **grammar 完整度上限**：tree-sitter-php 覆盖现代 PHP，但个别边缘语法（heredoc/nowdoc 内含插值、HTML 嵌入段）仍需 fixture 压。S1 阶段扩语料。
3. **无语义层**：再次强调 S1 不产出类型/作用域，评审者别误判"S1 完成=能 hover"。
4. module path：暂定 `github.com/web3d/phpls-go`，若实际仓库命名不同请告知。

## 10. 验收标准（DoD）

- [ ] `make build && make test` 全绿，含 §7 四类位置负控 + 快照比对。
- [ ] §5.2 每类节点有 typed 封装与断言；nullsafe/attribute/enum/match 样例解析无 ERROR。
- [ ] CJK + CRLF + 代理对文件上 hover 光标换算与 `~/Java/phpls-netbeans` 实测一致（拿同一坐标两边对齐）。
- [ ] docblock `@property`/`@method` 能从紧邻 comment 抽出原语。
- [ ] `go mod vendor` 落地，opencode 能在该仓跑通至少一个纯函数包（positions）无人工干预。
- [ ] 未 commit（遵循用户"不自动提交"）。

## 11. 下一步

1. 评审本 spec → 通过后我起 **S0**（可整片交 opencode：目录+Makefile+vendor+空 server 桩+CI）。
2. **S1** 分三票并行：`positions`（纯函数，先做，独立可测）→ `parser` typed 映射 → `doc` 关联。前两票机械度高，`parser` 映射表我已给全。
3. S1 绿了再进 S2（单文件符号索引）。
