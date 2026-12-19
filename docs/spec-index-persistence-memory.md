# SPEC — Go PHP LSP：内存治理（AST 驻留回收）+ 索引落盘（增量持久化）

> begin_at: 2026-12-17 16:57:47 +0800
> 仓库: `~/Go/phpls-go`；上游参照 `~/Java/phpls-netbeans`
> 触发: Kate 实测——多数特性正常，但**多项目同开时内存过高甚至崩**；用户诉求"索引内容落盘"。
> 状态: 待评审 → 评审后实施 P0（内存，最大头）+ P1（落盘，用户明确诉求）；P2 为后续可选。

## 1. 真实根因（取证，非直觉）

用户判断是"索引太大"。**取证结论：索引本身不是主因；每个被扫描文件的 tree-sitter AST 常驻才是。** 证据链：

| # | 事实 | 位置 | 内存后果 |
|---|---|---|---|
| 1 | `scanWorkspace` 对工作区内**每个** `.php`（≤`scanCap=30000`、≤1MiB）调 `s.load()` | `internal/lsp/scan.go:66` | 全量入库 |
| 2 | `s.load()` 把 `docState{src, *parser.File, fi, mapper}` **永久存进 `s.docs`** | `internal/lsp/server.go:268` | 见 3 |
| 3 | `parser.File` 内含 `src []byte`（**第二份源码**）+ `tree interface{}`（`*sitter.Tree`，**cgo 堆**） | `internal/parser/types.go:61` | AST 通常 2–5× 源码 |
| 4 | `sitter.Tree` 靠 `runtime.SetFinalizer` 释放；**只有对象不可达时 GC 才 free** | `bindings.go:260` | 常驻 → 永不回收 |
| 5 | `didChange` 全量重载时**替换旧 docState 但不 `Close` 旧树** → 每次编辑再泄一棵 | `internal/lsp/server.go:175-186` | 编辑越多越涨 |
| 6 | `index.Save/Load` 已实现但**无任何调用方**；`config.Config.UserDir/ColdStart` 也未接线 | `internal/index/persist.go`、`internal/config` | 冷启动每次全量重扫重析 |

> 关键：#4 说明"只要不再持有 `*parser.File`，GC 就会回收那棵 C 树"。所以**核心动作不是"压缩索引"，而是"扫描时用完 AST 立刻丢/关，不长期驻留"**。落盘（P1）解决的是另一件事——避免重启后重复全量解析（CPU + 峰值）。

## 2. 目标内存模型

```mermaid
graph TB
  subgraph 现状["现状：s.docs 全量常驻"]
    A[scan 命中文件] --> B["docState{src, *File{src,tree}, fi, mapper}"]
    B -.30000×cgo树.-> M1[内存爆炸 / 多项目崩]
  end
  subgraph 目标["目标：仅编辑中的文档持 AST"]
    C[scan 命中文件] --> D["light docState{src, fi} · tree 用完 Close"]
    O[didOpen 编辑器打开] --> F["full docState{src, *File, fi, mapper}"]
    D --> G[符号索引 ws]
    F --> G
    G --> H[(磁盘缓存 index.json + manifest)]
    classDef bad fill:#f8514933; classDef good fill:#3fb95033;
    class 现状,M1 bad; class 目标,H good;
  end
```

驻留优先级：**打开文档(少量) > 扫描文件 src+FileIndex(可裁剪) >> 扫描文件 AST(应≈0)**。

## 3. 设计

### D1 — 扫描走"轻索引"，不驻留 AST（P0 核心）
- 新增 `loadScan(uri, src)`：`Parse → BuildFile → ws.AddFile(fi) → f.Close()`，`s.docs[uri]` 存 **light docState{src, fi, f=nil, mapper=nil}**。
- 编辑打开仍走 `loadFull`（didOpen/didChange）。
- `docState` 加 `open bool` 区分；`ensureFull(uri)` 供少数需要 AST 的路径把 light 升级为 full（重解析、Close 旧树）。

### D2 — AST 惰性升级点（审计 `s.docs[*].f` 解引用）
只有这些路径会在**可能未打开**的文件上用 AST，需 `ensureFull` 兜底：
- `classDeclRange` 的 `d.f.Decls` 回退（主路径 `d.fi.Entries` 无需 AST）。
- `locOf` 只需 `mapper`：改为 `mapperFor(uri)`（light 时用 `positions.NewMapper(src)` 现算，不常驻）。
- hover/completion/signature 均针对**光标所在(已打开)**文档，f 必在，无需改。

```mermaid
sequenceDiagram
  participant U as 用户 find-references
  participant S as Server
  U->>S: references(当前文档,off)
  S->>S: collectRefs 遍历 s.docs（仅需 dd.src，light 也够）
  S-->>U: locations（含未打开的扫描文件）
  Note over S: 全程不依赖扫描文件的 AST
```

### D3 — 真正的释放：`parser.File.Close()`
- `File.Close()` 断言 `tree.(*sitter.Tree)` 并调其（embedded `BaseTree`）**Close**，并 `f.tree=nil; f.src=nil`。
- `loadFull` 替换旧 docState 时先 `old.f.Close()` → 修 #5 编辑泄漏。
- `loadScan` 建完 FileIndex 即 `f.Close()` → 扫描树用完立还。

### D4 — 索引落盘 + 增量（P1，用户明确诉求）
```mermaid
stateDiagram-v2
  [*] --> 启动
  启动 --> 读缓存: index.json 存在且 version 匹配
  启动 --> 冷扫: 无缓存/version 不符
  读缓存 --> 比对manifest: uri→{size,mtime}
  比对manifest --> 增量重析: 仅变更文件 Parse+BuildFile
  比对manifest --> 就绪: 无变更
  冷扫 --> 全量解析: 每个文件
  增量重析 --> 就绪
  全量解析 --> 就绪
  就绪 --> 保存缓存: scan 后 / didChange 后(节流) / shutdown
  保存缓存 --> 就绪
```
- 缓存键：workspace 根绝对路径的 hash。落盘目录：`$PHPLS_USERDIR` 或 `os.UserCacheDir()/phpls-go/<hash>`（**不放项目内**，免污染 git/多机不一致）。
- 内容：`persist.Save/Load`（已有，版本门控、原子替换）+ 伴生 `manifest.json`（uri→{size,mtime,可选 hash}）。
- 失效：mtime+size 不等才重析；`IDXVersion` 变则整仓冷重建。
- 触发：`initialized` 后按需读盘扫描走增量；`shutdown` + 周期/计数节流 `Save`。
- 降级：缓存读写失败一律回退冷扫（fail-safe，不阻断）。

## 4. 优先级与验收

| 阶段 | 内容 | 价值 | 验收 |
|---|---|---|---|
| **P0** | D1–D3：扫描不驻留 AST + File.Close + 升级懒建 mapper | **消除多项目 OOM 主因** | 扫描后 `s.docs[light].f==nil`；单测断言轻态契约；**references/definition 跨扫描文件仍正确**；`go test` 全绿 |
| **P1** | D4：index Save/Load + manifest 增量 + shutdown 落盘 | 重启免全量重析；warm 启动 | 往返 `Save→Load` 后 definition 命中；二次 scan 跳过未变更文件（读盘计数=0）；坏缓存回退冷扫 |
| **P2** | 可选：去 src 驻留（词→occurrence 倒排 or references 时按需读盘） | 再降常驻（超大仓） | 本次不做，仅规格预留 |

红线：现有 `TestRegressionCases`(内部 162) 与 `TestRegressionOverWire`(线 159+1xfail) **零回归**；xfail=1（unclosed `#[`）勿"修好"。

## 5. 风险 / 正确性

- **references/rename 语义**：现依赖 `dd.src` 全文扫描；P0 保留 light.src → 行为不变。若将来 P2 去 src，需改按需读盘，属独立切片。
- **tree-sitter 非线程安全**：LSP 帧串行处理（`Serve` 单循环），Close/重解析均在循环内 → 无并发。
- **mtime 粒度 / 时钟回拨**：manifest 用 size+mtime，可疑时以可选内容 hash 兜底；宁多析不漏析。
- **缓存目录跨设备**：不同机 UserDir 不同属预期；路径写进 index 的是 file URI，迁仓需冷重建（version/路径变自然失效）。
- **Close 后误用**：升级/复用前判 `f==nil`；确保 BuildFile 已把 Decls 拷进 FileIndex（已核实 Entries/Classes 仅存拷贝的 int/string，不引用 tree）。

## 6. 非目标（本次不做）
- 倒排词索引 / mmap 索引 / 常驻索引分片（P2）。
- 打开文档的 AST LRU 驱逐（编辑器打开数有限，暂不需要）。
- 增量 `Reparse` 复用旧树做 didChange（现走 Full 同步，够用）。
