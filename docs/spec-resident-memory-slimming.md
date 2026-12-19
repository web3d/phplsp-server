# Spec: Resident-Memory Slimming — Docblock Trim + phpsig + Inverted Refs Index

> 状态：设计已定稿，待实现
> 关联：`docs/spec-index-persistence-memory.md`、`docs/spec-scan-src-eviction.md`、`docs/spec-cross-file-lookup-parity.md`
> 目标：在保持回归零变化（内部 162/1、线 159/1）前提下，砍掉多项目常驻内存。

## 0. 取证（2026-12-17，实测，非估算）

测量对象：真实禅道树 `~/PHP/pms-fork`（2064 个 `.php`，15.1 MB 源码，9787 符号，805 类）。

```
src 常驻 bytes          = 15.1 MB
index.Entry.Doc bytes   = 1.30 MB  (≈ 8.8% of src)  ← 纯常驻浪费
index.ClassInfo.Doc     = 0.17 MB
phpsig 载入后 live heap = 11.6 MB  （其中 Doc 原文 8.53 MB）
phpsig funcs=3765 methods=9513 classes=945 consts=4583
inverted 原型：uniqWords=25941  postings=872414
```

phpsig Doc 细分（原始 docblock 文本，仅被清洗成一行摘要消费）：

```
funcs  Doc 3.52 MB | methods Doc 4.41 MB | classes 0.25 MB | consts 0.35 MB  → 合计 8.53 MB
```

## 1. 关键事实（决定方案，纠正一条误判）

1. **phpsig 已是 `sync.Once` 懒加载**，并非"启动即常驻"。真正的成本是：任意一次 hover/completion 命中内建符号后，11.6 MB 表物化并永不释放——其中 8.5 MB 是原始 docblock，而下游 `cleanBuiltinDoc` 只取 `FirstLine(raw)` 再截断到 400 字。→ 所谓"懒加载"此项**已满足**；该砍的是**载入后存原文**这件事。
2. **项目符号 `Entry.Doc` / `ClassInfo.Doc` 的唯一消费者是 `semantic.FirstLine(r.Doc)`**（`server.format` 尾部）。`var.go` 里解析 `@param/@var/@return` 用的是**已打开文档的 AST**（`parser.Member.Doc`），不是索引 `Entry.Doc`；`returnFromDoc/typeFromVarDoc` 只在 `BuildFile` 索引期读原文。→ 索引期把 `Doc` 归一成摘要，行为无损。
3. `FirstLine` 幂等：对"已去标签、已压成单行"的摘要再跑一次 `FirstLine` 结果不变；`cleanBuiltinDoc` 同理幂等。→ 载入/索引期预先归一，运行期重复调用安全。

## 2. 三项切片与优先级

```mermaid
flowchart TD
  A[A: 索引 Doc 摘要化<br/>Entry.Doc/ClassInfo.Doc<br/>存 FirstLine 而非原文<br/>~1.5MB/项目 · 零风险] --> DONE
  B[B: phpsig Doc 摘要化<br/>载入即存 cleanBuiltinDoc<br/>~7MB · 零风险 · 幂等] --> DONE
  C[C: 倒排词索引 references<br/>word→字节区间 postings + lineStarts<br/>替代 src 常驻 · 彻底免读盘] --> DONE
  style A fill:#cfe8cf
  style B fill:#cfe8cf
  style C fill:#ffe0b3
```

### 切片 A —— 索引期 docblock 摘要化（低风险，先做）

- `internal/doc` 新增导出 `Summary(block string) string`（把 `semantic.FirstLine` 的归一逻辑下沉到 `doc` 包，index 已依赖 doc，避免 index→semantic 反向依赖）。`semantic.FirstLine` 改为调用 `doc.Summary`（保持现有签名与测试）。
- `index.BuildFile`：函数/类/成员 Entry 的 `Doc` 字段存 `doc.Summary(d.Doc)` / `doc.Summary(m.Doc)`；`ClassInfo.Doc` 存 `doc.Summary(d.Doc)`。类型抽取（`returnFromDoc/typeFromVarDoc`）仍用原文，仅在写回 Entry 前归一。
- `synthFromDoc` 合成成员存的是 `p.Desc/m.Desc`（本就短），保持不变。
- 缓存格式：`Entry.Doc` 语义变化但字段名不变；`IDXVersion` 保持 1 亦可（旧缓存载入后 Doc 是原文，`FirstLine` 仍幂等可用）——但为干净起见**升 `IDXVersion=2`**，令旧缓存一次性回退冷扫重建。

验收：hover 输出逐字节不变（cases.json 162/1、线 159/1）；`Entry.Doc` 实测从 1.30MB 降到摘要量级。

### 切片 B —— phpsig 载入即摘要化（低风险，收益最大）

- `phpsig.go` 的 `absorb`：`funcs/methods` 的 `BuiltinSig.Doc`、`classes[ck]`、`consts[name]` 一律存 `cleanBuiltinDoc(d.Doc)`（同包，直接调用）而非原文。
- 运行期 `builtinFuncResult` 等仍 `cleanBuiltinDoc(sig.Doc)`——因幂等，二次清洗无害；或改为直接使用已清洗的 `sig.Doc`（择一，倾向前者少改调用点，但直接取更省 CPU：采用**直接取**，即 `Doc` 载入即终态，wrapper 不再重复清洗）。
- 内建符号 summary 上限维持 400 字（`cleanBuiltinDoc` 已含 `truncateRunes`）。
- 附带：`phpsigZipData`（1.5 MB，`go:embed` 只读段）解析完仍在；本次不处理（属二进制段，非堆，且释放需改 embed 语义，风险/收益不划算）——记录为已知边界。

验收：`phpsig` live heap 从 11.6MB 降到 ~3MB 量级；内建 hover 文本逐字节不变（更新 `phpsig_test.go` 中对 `sig.Doc` 含 "callback" 的断言——改为断言 summary 语义）。

### 切片 C —— references 倒排词索引（较重，最后做）

现状：`collectRefs` 对**非变量**引用（类/方法/常量/属性名）遍历 `s.docs` 全文 `FindIdentRuns/FindPropRuns`。默认 keep 模式 src 常驻，不读盘但占内存；evict 模式每查询按候选文件 `os.ReadFile` 读盘。

设计：`FileIndex` 增 `Refs map[string][]int32`（token → 该文件内出现起点字节升序，end=start+len(token)）；建索引期用与 `FindIdentRuns` **完全同口径**的分词器（跳单/双引号串、`//` 与 `#` 行注释、`/* */` 块注释、`#[` 当属性组非注释、`$var` 与裸 ident）产出 postings。

本期已交付（提交③）：

- `internal/index/refs.go`：`addRefs` + `RunsOf` + `PropRuns`（后者复刻 `FindPropRuns` 的 `$name`+裸名、按起点去重升序）。
- `BuildFile` 末尾 `addRefs(fi, src)`；`FileIndex` 增 `Refs` 字段。
- `collectRefs` 两条非变量分支改为查 postings，**彻底移除跨文件 `docBytes` 全文扫**；变量分支维持（限当前打开文档，有 src/AST）。
- 持久化随 `FileIndex` 落盘，`IDXVersion=3`（拒绝无 Refs 的 v2 旧缓存，强制重建）。
- 尺寸账（实测订正，2026-12-17，ZenTao 2049 文件 / 15.7MB src / 875k postings）：postings+keys 原始字节仅 **4.7MB**，但 `map[string][]int32` 的真实堆成本≈**49MB(evict)/71MB(keep)**，约 **10~15× 放大**——163k 个 per-file 词键各是 `string(src)` 子串、锚定整份 src 副本，且 2049 张独立小 map 的桶/条目开销巨大。**原判「3.5MB 比 15MB src 省」是错的**：倒排不是省内存项，而是当前最大内存项。keep 模式端到端 RSS≈**212MB**、evict≈**167MB**（均含 phpsig 常驻 13.5MB）。
- 等价护栏：`internal/semantic/refs_equiv_test.go` 拿现 `FindIdentRuns/FindPropRuns` 做逐 token 差分负控（内置 fixtures 1074 词全等；`PHPLS_ZT_ROOT` 全树 165,897 词 / 875,641 postings 全等）。

C 的后续收敛见「切片 D」——per-file `map[string][]int32` 是内存主因，改为**工作区级全局词表**（下节）。

顺延（未做，需另行确认）：`LineStarts []int32` 驱动的 src-free `locOf`。当前 keep 模式 Mapper 常驻已零读盘；仅非默认 `PHPLS_EVICT_SCAN_SRC` 模式下，命中位置的行/列映射仍经 `ensureDoc` 按需读盘重建 Mapper。`ByteToPos` 的 UTF-16 列宽依赖 src 字节，纯 `LineStarts` 不足以免读盘，需按 posting 存 (line,char) 或另建轻量 Mapper——改动面与收益不匹配，暂缓。

风险与边界（诚实）：C 触到 `collectRefs`；差分负控保证倒排结果与全文扫严格等价。默认回归 162/1、线 159/1 零变化。

### 切片 D —— 倒排 postings 上收为工作区级全局词表（把 references 从"最大内存项"压回次要）

动机：切片 C 的 per-file `map[string][]int32` 实测常驻 ≈49MB(evict)/71MB(keep)，是**当前最大单项**。根因三处，逐一拆解：

```mermaid
graph LR
  A[per-file Refs<br/>2049 张 map] -->|16万桶条目| X[~7MB 桶开销]
  A -->|16万个 []int32<br/>独立小对象| Y[~7.8MB 对象头]
  A -->|key 是 string(src) 子串| Z[锚定 15.7MB src 副本]
  X --> M[合计 ~50MB]
  Y --> M
  Z --> M
```

设计（D 把上面三条各自归零）：

- **全局词表**：`Workspace.terms map[string][]posting`，`posting{File uint32; Start uint32}`（8B）。词表按全局去重后的 term（ZenTao ≈26k，非 16万）分桶 → 桶条目从 16万降到 2.6万，独立小对象从 16万降到 2.6万。
- **key 不锚定 src**：仅对**新词**做一次 `strings.Clone`（全库 ≤26k 个小串）；已有词复用既有 key，postings 追加进已有 `[]posting`。运行时不再持有任何 `string(src)` 子串 → **evict 模式 src 得以真正释放**。
- **不进持久化**：`FileIndex` 去掉 `Refs` 字段，快照 JSON 更小；warm 载入后由 server 逐文件读 src 跑一次**纯字节扫描**（无 tree-sitter cgo）重建全局词表。持久化省的是"重析 AST"，字节扫描重填 postings 是廉价补充。
- **定向增删**：`FileIndex.refTerms []string`（本文件出现过的 distinct term，指向全局 intern key，不锚定 src）供 `RemoveFile` 精确剔除该 fileID 的 postings，避免每次 didChange 全表扫。
- **fileID 双向映射**：`Workspace.idByURI map[string]uint32` + `uriByID []string`，在 `AddFile` 分配。
- **查询 API 上收**：`RunsOf(word) map[uri][][2]int`、`PropRuns(name) map[uri][][2]int`（`$name`+裸名合并、按 (uri,start) 去重）从 `*FileIndex` 移到 `*Workspace`；`collectRefs` 直接查工作区，不再遍历 `s.docs` 逐文件问 `fi`。

尺寸账（预期，落地后实测核对）：postings 875k×8B≈7MB + 2.6万×[]posting 对象头 + 26k intern key + refTerms 16万×16B≈2.6MB 表头 → **≈12-15MB**，替换掉原 ≈49-71MB。目标：evict 端到端 RSS 由 ≈167MB 降到 **<120MB**，配合 GOMEMLIMIT 逼近 100MB；keep 由 ≈212MB 同步下降。

边界与等价：分词口径与 `FindIdentRuns/FindPropRuns` 仍逐 token 差分等价（`refs_equiv_test.go` 改为经 Workspace 查）；`#[` 不误判注释、插值花括号、CRLF 行列不变。IDXVersion 2→…→ **4**（FileIndex 结构变更）。

## 3. 交付拆分

1. 提交①：A（索引 Doc 摘要化 + `doc.Summary` 下沉 + IDXVersion=2）。
2. 提交②：B（phpsig 载入即摘要化 + 测试断言调整）。
3. 提交③：C（倒排 postings + `collectRefs` 改写 + 等价差分负控测试；`LineStarts` src-free `locOf` 顺延）。
4. 提交④：D（postings 上收为工作区级全局词表 + key 不锚定 src + 移出持久化 + `refTerms` 定向增删；`RunsOf/PropRuns` 移到 Workspace；`collectRefs` 改查工作区；等价差分测试改走 Workspace；IDXVersion=4；实测订正尺寸账）。

每步跑 `go build ./... && go test ./...` 全绿 + 回归 162/1、线 159/1 零变化后才提交；scratch 测量文件（`zz_measure_test.go`/`zz_phpsig_test.go`）提交前删除。

## 4. 不做什么

- 不改内建 summary 的可见文本（幂等归一，逐字节对齐现状）。
- 不动 `go:embed` 的 phpsig zip 段。
- 不为压尺寸牺牲 references 正确性：C 必须与全文扫描逐条差分等价才合。
