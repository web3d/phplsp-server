# SPEC — Go PHP LSP：跨文件解析补齐（全局函数回退 + 跨文件裸 return 链）

> begin_at: 2026-12-17 17:32:10 +0800
> 仓库: `~/Go/phpls-go`（module `github.com/web3d/phpls-go`，分支 `master`）
> 触发: 用户 Kate 实测反馈两个 bug ——「项目内的函数没有被索引进去」+「`new` 的对象后面连写的方法也未被识别出来」。
> 承接: `docs/spec-index-persistence-memory.md`（P0 AST 驱逐后，扫描文件多为轻态 `f==nil`）与 `docs/spec-wire-parity-coverage.md`。
> 状态: 待实施（取证已完成，见 §1）。

## 0. 一句话结论

两个现象都不是"索引没建"，而是**跨文件 / 跨命名空间解析缺口**——回归 harness 把全部 fixture 用 `OpenDocument`（full）灌进同一实例，天然覆盖不到「当前文件命名空间 ≠ 定义处」「目标方法在另一文件且无声明返回类型」这两条真实编辑器主路径。

---

## 1. 取证（可复现，非猜测）

用临时工程 + `scanWorkspace`（扫描=轻态）+ `OpenDocument`（当前=全态）跑出的**实测输出**：

### 1.1 Bug #1：全局函数在带命名空间的调用点解析失败

```
core.php (无 namespace):  function lang($k){...}  function pick($a,$b){...}
ns.php  (namespace ZenTao):  $x = lang('a');  $y = pick...
```
实测：
| 探针 | 结果 |
|---|---|
| `ws.FuncNames()` | `[lang pick]` ← **函数确实进了索引** |
| `workspaceSymbol('lang')` | `[lang]` ← 能搜到 |
| 裸前缀补全 `pic` | `[pick Picker]` ← 能补 |
| **`lang()` 定义/悬停（调用点在 `namespace ZenTao;`）** | **`[]` / `<nil>`** ❌ |
| `lang()` 定义（调用点**无** namespace） | `[core.php:2:9]` ✓ |

→ 症状「函数没被索引」的真实根因：**限定名拼错**，不是没索引。

`internal/semantic/hover.go:280 qualifyLookup(fi,name)` 与 `internal/lsp/handlers.go:438 nsQualify(fi,name)` 都**无条件**把**调用文件**的 namespace 前缀拼到函数名上：`lang` → 查 `ZenTao\lang`，而索引 key 是全局 `lang` → miss → 返回空。

**PHP 真实语义**（未加前导 `\` 的非限定函数调用）：先找当前命名空间 `\ZenTao\lang`，**找不到再回退全局 `\lang`**（函数只有这两级；常量同理）。本项目缺的正是这条**全局回退**。

### 1.2 Bug #2：`new X()->go()->` 跨文件断链

```
appns.php (namespace App): class Widget { function go(){ return new Gear(); } function docGo(){/* @return Gear */} } class Gear{ function spin(){} }
main.php (namespace Admin): $w = new Widget();  $w->go()->
```
实测：
| 接收者链 | 结果 |
|---|---|
| `$w->`（Widget 在另一文件） | `[go docGo top]` ✓ |
| `Widget::` | `[go docGo top]` ✓ |
| **`$w->go()->`（go 在另一文件，无声明/@return 类型，体里 `return new Gear`）** | **`[]` / NOT RESOLVED** ❌ |
| `$w->docGo()->`（go 有 `@return Gear`） | `[spin]` ✓ |

→ 断在 `internal/semantic/receiver.go:296 methodReturn`：
```go
if e.Type != "" { ... }          // 声明类型 / @return → 有则能续
if e.URI == fi.URI { bodyReturn(...) }  // ← 裸 return 体推断只在“同文件”做
return nil                       // 跨文件 + 无类型 → 链断
```
`go()` 无声明返回类型、无 `@return`，索引出的 `Entry.Type==""`；且方法体在**另一个文件**，`e.URI != fi.URI` → `bodyReturn` 直接跳过 → 返回 `nil` → `->` 后续补全空。凡"目标方法在别的文件 + 靠 `return new X` 而非显式类型"都会断。`->docGo()->` 带 `@return` 故命中 `e.Type` 而通。

---

## 2. 设计：两处补齐，各自最小侵入

```mermaid
flowchart TD
  A["请求: 解析一个非限定函数名 / 跨文件方法返回"] --> B{Bug#1 函数命名空间回退}
  B -->|"先当前 ns"| C["LookupFunc(ns\\name)"]
  C -->|hit| OK1["✓ 命中"]
  C -->|miss| D["再全局: LookupFunc(name)"]
  D -->|hit| OK2["✓ 命中(新增)"]
  D -->|miss| E["内建库 phpsig"]
  A --> F{Bug#2 跨文件裸 return 续链}
  F -->|"索引期把 body 裸 return new X 记成 Entry.Type"| G["BuildFile: inferReturnType"]
  G --> H["查询期 methodReturn 见 e.Type!=空 → typeToClass 续链"]
```

### 2.1 修复 A —— 全局命名空间回退（函数为主，常量顺带）

集中新增一个解析助手，**替换所有"限定名查不到就直接放弃"的站点**，按 PHP 作用域顺序回退：

```
解析非限定/限定名 name（无前导 \）：
  1. 若含 `\`（限定相对名）：先 ns\name，再 name（PHP 对 qualified 名也回退全局）
  2. 若纯短名：先 ns\name（若 ns 非空），再 name（全局）
前导 `\`（绝对名）：去 `\` 直接查，不回退。
```

落点（全部改走同一助手，避免各处口径漂移）：
| 文件:行 | 现调用 | 改法 |
|---|---|---|
| `semantic/hover.go:246` | `LookupFunc(qualifyLookup(fi,name))` | 回退助手（函数） |
| `semantic/hover.go:265` | `LookupConst(qualifyLookup(fi,name))` | 回退助手（常量，顺带） |
| `semantic/receiver.go:244` | `LookupFunc(qualifyLookup(fi,name))` | 回退助手（函数） |
| `lsp/handlers.go:402` | `LookupFunc(nsQualify(d.fi,name))` | 回退助手（signatureHelp） |
| `lsp/harness_api.go:157` | `LookupFunc(nsQualify(...))` | 回退助手（typeDefinition 变量右值） |

实现取向：给 `index.Workspace` 加只读方法
`LookupFuncScoped(fi *FileIndex, name string) ([]Entry, bool)` 与 `LookupConstScoped(...)`，
内部按上表优先级试多个 key；`qualifyLookup`/`nsQualify` 退化为该助手的调用方或删除。
**语义安全**：当前 ns 优先命中不变（不改变已通用例），只在 miss 后**多一次**全局查——纯增量，不会把原先能解析的解析错。

### 2.2 修复 B —— 索引期捕获裸 `return new X` / `return $this`

把"只有同文件才做的体推断"**前移到 `BuildFile`**（此时 `src` 尚在、`f` 未 `Close`），让**跨文件**方法/函数也带上推断出的 `Entry.Type`：

```mermaid
sequenceDiagram
  participant L as loadFull/loadLight
  participant P as parser.Parse
  participant BF as index.BuildFile
  participant SRC as 方法体字节
  L->>P: Parse(src)
  P->>BF: File{Decls, Members, src}
  BF->>BF: 声明类型/@return 优先
  alt 仍空
    BF->>SRC: 扫该方法体子串
    SRC-->>BF: 唯一 `return new X`→X / `return $this`→self / 多态→空
  end
  BF-->>L: FileIndex(Entry.Type 已含推断)
  Note over L: f.Close() 释放 AST，Type 已固化进索引，跨文件可续链
```

要点：
- **优先级**：声明返回类型 > `@return` docblock > 体推断（`bodyReturn` 语义）。仅在**唯一** `return new X` 或全 `return $this` 时给值，混合返回留空（保守，避免误判）。
- **零新增常驻**：推断只在 `BuildFile` 期用 `f.Src()` 扫，结果存进 `Entry.Type`（本就是 int/string 拷贝），`Close` 后不依赖 AST——契合 P0 内存治理。
- **放置**：`bodyReturn` 现于 `semantic`（`semantic` 依赖 `index`，`index` 不可反向依赖 `semantic` 否则环）。故把纯文本的体扫描助手落在 **`index` 包内新增 `infer.go`**（只吃 `[]byte` + 起止字节），`semantic.methodReturn` 的 `e.URI==fi.URI` 特殊分支保留但不再是唯一通路。
- **self 归一**：`return $this`→存 `self`；查询期 `typeToClass` 已把 `self/static` 解到当前类，跨文件也成立。

### 2.3 范围与非目标

- 只补上述两条真实编辑器主路径；**不**动 completion 的候选生成/排序（已验证短名补全可用）。
- **不**处理 `use function A\b;` 导入函数解析（ZenTao 主用全局函数，此路径罕见）——列为已知边界，§5 记档。
- 常量全局回退**顺带**做（同一助手，语义一致）；不单独扩测到穷尽。
- 不改 NB 措辞/断言口径；不引入 v2 能力。

---

## 3. 回归护栏（红线）

- 内部 `TestRegressionCases` 须仍 **pass=162 fail=0 xfail=1 total=163**。
- 线 `TestRegressionOverWire` 须仍 **pass=159 fail=0 xfail=1**（xfail=1 = unclosed `#[`，勿"修好"）。
- `go build ./... && go vet ./... && go test ./...` 全绿。
- 新增 `TestScannedDocsEvictAST` / `TestEvictScanSrcToggle` / cache 三测不得回归。
- **风险**：修复 B 给部分方法 `Entry.Type` 从空变非空，可能改变某些 hover/补全的**显示**（多出返回类型）。若撞到既有断言，以"是否更接近 NB 真值"为准逐例核对，不许无脑改断言迁就实现。

## 4. 新增测试（钉住两条真实主路径，harness 此前盲区）

放 `internal/lsp/lookup_scope_test.go`（复用 `scanWorkspace`+`OpenDocument` 轻/全混态，模拟真实编辑器）：
1. **全局函数、命名空间调用点**：`core.php`(全局 `lang/pick`) + `ns.php`(`namespace Z;` 调 `lang()`) → definition/hover/signatureHelp 命中 core.php；无 namespace 调用点仍命中（不回归）。
2. **当前 ns 优先**：`a.php` 定义 `namespace Z; function f(){}`，调用点也在 `Z` → 命中 `Z\f`，不误跳全局同名（若另有全局 `f`）。
3. **跨文件裸 return 链**：`app.php`(`Widget::go(){return new Gear}`、`Gear::spin`)，`main.php`(`$w=new Widget(); $w->go()->` 补全含 `spin`)；`$w->go()->spin` 定义可跳 Gear。
4. **负控**：混合多返回的 `function mixed(){ if(..) return new A(); return new B(); }` → `->mixed()->` 不误判（留空、不崩）。
5. 每票收尾跑 `go build && go test` 绿；票间独立、可单跑。

## 5. 交付拆分（分相提交，遵 phpls-go 逐相授权）

- 提交①（修复 A）：`index` 回退助手 + 5 处站点改接 + 新增 §4.1–4.2 测试。Conventional Commits 中文描述。
- 提交②（修复 B）：`index/infer.go` 体推断 + `BuildFile` 接线 + §4.3–4.4 测试。
- 各自跑满回归绿再提；**不自动 push**，待用户给地址/点名推送（本仓已配 `origin`，推送前按红线复看 `git status` 无敏感项，corpus 4 个真实禅道文件须保持 PRIVATE）。

## 6. 已知边界（记档，不在本次修）

- `use function` 导入解析未覆盖。
- 体推断保守：仅唯一 `return new X` / 全 `return $this`；三元、变量中转、多 `return` 混合 → 留空（宁缺毋滥，避免错类型污染 hover）。
- 真·live-NB 逐 token 对拍仍未做（见 rewrite-plan 记忆），本次仍基于 NB 亲写断言口径。
