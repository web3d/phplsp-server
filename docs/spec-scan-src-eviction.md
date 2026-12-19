# SPEC — Go PHP LSP：扫描源码按需读取（可选低内存模式，默认关闭）

> begin_at: 2026-12-17 17:09:12 +0800
> 仓库: `~/Go/phpls-go`；承接 `docs/spec-index-persistence-memory.md` 的 P2 预留项。
> 触发: P0/P1 落地后 Kate 实测内存降到 ~600–700MB；用户要求继续砍，且**把"去掉每扫描文件 src 常驻"做成设置项，默认不开启**。
> 状态: 待评审 → 评审后实施。

## 1. 为什么是"砍 src"而不是"/tmp 缓冲"

用户初想："缓冲丢 /tmp 虚拟目录就不算进程内存？"。取证：本机 `/tmp` 是 **tmpfs**（RAM 盘，无 backing store）。

| 口径 | 丢 tmpfs 的效果 | 结论 |
|---|---|---|
| 进程 RSS（top RES / Kate 列） | 变小（tmpfs 页不属进程 mm） | 只是数字好看 |
| cgroup `MemoryCurrent`（若设了 `MemoryMax`） | **不变**，shmem 记账到写入方 cgroup | 限额照样打爆 |
| 整机 `free` 可用 | **不变**，tmpfs 占 Shmem、无 backing 不可回收（除非有 swap） | 没造出内存 |

所以正确动作不是"换个地方钉住"，而是**让这块字节根本不在常驻里**：扫描文件用完即弃，需要时再按路径从磁盘读。

## 2. 关键取证：`Mapper` 自己攥着 `src`

`internal/positions/mapper.go`：
```go
type Mapper struct {
	src       []byte   // ← 直接持有源切片（与 docState.src 同一 backing）
	lineStart []int
}
```
`ByteToPos` 需要 `m.src[lineStart[b]:b]` 数 UTF-16 列（中文/astral 列宽≠字节宽）。
**推论**：只丢 `d.src` 但留 `d.mapper` → 源缓冲被 mapper 拽住，**一字节都省不了**。低内存模式必须 `src` 和 `mapper` 都不常驻，用时现读现建。

## 3. 设置项

- 环境变量 `PHPLS_EVICT_SCAN_SRC`，沿用现有 `PHPLS_*` 约定解析（缺省/空/`0`/`false`/`FALSE` → **关闭**；其它非空值 → 开启）。
- **默认关闭** → 行为与现状逐字节一致（回归零变化的红线靠这个默认值兜住）。
- 仅作用于**扫描产物**（`loadLight` / scan 的 warm 挂载）；**编辑器已打开文档恒保留 src+mapper**（数量少、且 hover/completion 需要）。
- 命名 `EVICT`（驱逐）而非 `NO_SRC`：语义是"主动丢弃非常驻"，读盘是按需回填、用完即弃，不回填常驻。

```mermaid
flowchart TD
  A[onInitialize] --> B{PHPLS_EVICT_SCAN_SRC?}
  B -- 缺省/0/false --> K[evictScanSrc=false 默认]
  B -- 其它非空 --> E[evictScanSrc=true]
  K --> L1["loadLight 留 src+mapper"]
  E --> L2["loadLight 仅留 fi，src/mapper=nil"]
  L1 --> Q1["references/rename：内存直读"]
  L2 --> Q2["references/rename：docBytes/docMapper 按需读盘，用完即弃"]
  classDef keep fill:#3fb95033; classDef ev fill:#d2992233;
  class K,L1,Q1 keep; class E,L2,Q2 ev;
```

## 4. 受影响面审计（只有这些跨文件点会碰到可能未常驻的 src/mapper）

| 位置 | 现状 | evict 模式下改法 |
|---|---|---|
| `handlers.go:44` collectRefs 属性跨文件 `dd.src` | 直接读 | `s.docBytes(u, dd)` |
| `handlers.go:64` collectRefs 标识符跨文件 `dd.src` | 直接读 | `s.docBytes(u, dd)` |
| `handlers.go:129` onRename 各文件 `dd.mapper` | 直接读 | `s.docMapper(u, dd)` |
| `handlers.go:21` locOf 目标（未打开扫描文件）`d.mapper` | 直接读 | `s.docMapper(uri, d)` |
| `handlers.go:213` classDeclRange 回退 `d.src` 临时解析 | `len(d.src)==0→false` | `s.docBytes(ci.URI, d)` 兜底 |
| `symbols.go:141` mapperOr（workspace/symbol 结果定位） | 返回 `d.mapper` | `s.docMapper(uri, d)` |

**不受影响**（全是请求/已打开文档，恒 full）：onHover/onCompletion/onSignatureHelp/onImplementation/onDocumentSymbol/prepareRename/documentHighlight/semanticTokens/buildDiagnostics/harness_api 的 `d.src`/`d.mapper`。

```mermaid
graph LR
  subgraph 请求文档["光标所在 = 已打开 = full（恒有 src+mapper）"]
    H[hover] --- C[completion] --- S[signatureHelp] --- D[documentSymbol]
  end
  subgraph 跨文件目标["扫描文件 = light"]
    R["references/rename 全文扫"] --> DB["docBytes(uri,d)"]
    LO["locOf 位置换算"] --> DM["docMapper(uri,d)"]
  end
  DB --> |evict| DISK[(磁盘 os.ReadFile)]
  DM --> |evict| DISK
  DB --> |keep| MEM[内存 d.src]
  classDef safe fill:#3fb95033; classDef hot fill:#d2992233;
  class 请求文档,H,C,S,D safe; class DB,DM,DISK,LO,R hot;
```

## 5. 两个新助手（放 scan.go，复用 uriToAbsPath/os/positions）

```
docBytes(uri, d)   : len(d.src)>0 → d.src；否则 uriToAbsPath + os.ReadFile（不回填 d.src）
docMapper(uri, d)  : d.mapper!=nil → d.mapper；否则 positions.NewMapper(docBytes(...))（临时）
```
默认（keep）模式两助手都命中第一分支，等价现状、无额外读盘；evict 模式才按需读盘。

```mermaid
sequenceDiagram
  participant U as 用户 Find References（evict 模式）
  participant S as Server
  participant FS as 磁盘
  U->>S: references(当前打开文档, off)
  S->>S: collectRefs 遍历 s.docs（请求文档有 src）
  loop 每个扫描文件 dd
    S->>S: docBytes(uri,dd) 发现 dd.src==nil
    S->>FS: os.ReadFile(uriToAbsPath)
    FS-->>S: src（仅本查询用，不回填常驻）
  end
  S->>S: locOf 命中文件 → docMapper（未常驻则 NewMapper）
  S-->>U: locations
  Note over S,FS: 峰值≈单文件，常驻不含任何扫描 src
```

## 6. 优先级与验收

| 阶段 | 内容 | 价值 | 验收 |
|---|---|---|---|
| **本次** | 开关 + docBytes/docMapper + 6 处改造 + scan/loadLight 分支 | 打开后常驻再降一块（扫描 src 不再驻留） | 见下 |

红线与用例：
- 默认关 → `TestRegressionCases`(162/1xfail) + `TestRegressionOverWire`(159/1xfail) + `TestScannedDocsEvictAST` **零变化**；`TestScannedDocsEvictAST` 现断言 `len(d.src)>0`（keep 态），保持。
- 新增 `TestEvictScanSrcToggle`：设 `PHPLS_EVICT_SCAN_SRC=1` 扫描 → 断言扫描 docState `src==nil && mapper==nil`；再跑跨文件 definition/references/rename **仍正确命中未打开扫描文件**（证明按需读盘链路通）。
- `go build && go vet && go test ./...` 全绿。

## 7. 风险 / 取舍（诚实口径）

- **references/rename/workspaceSymbol 延迟↑**：evict 模式下每次查询按候选文件读盘。references 本就是"全文扫工作区"，O(总字节) 不变，但多了磁盘 IO；workspaceSymbol 每个结果一次 docMapper（≤200 次读盘）。仅在用户显式开低内存模式时承担。
- **磁盘与编辑器不一致**：读盘拿到的是磁盘内容，非编辑器未保存缓冲。仅影响"已关闭/从未打开"的文件（编辑器开着的走 full 内存态），可接受。
- **文件被删**：docBytes 读失败返回 nil → 该文件不计入引用（合理，等同已移除）。
- **不回填**：按需读的 src 用完即弃、**不写回 d.src**，否则又变常驻、开关失去意义。

## 8. 非目标（本次不做）
- FileIndex 的 `Doc`（docblock 原文）瘦身/懒存——另计，收益次之且伤 hover，留后续。
- 倒排词索引替代全文扫（避免读盘）——更大的 P2，本次不碰。
- phpsig 内置库懒加载/进程间共享。
- mmap 磁盘索引 blob 替代常驻结构。
