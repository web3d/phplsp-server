# Spec: 补齐切片 A/B/D 的缺账测试

## 1. 背景：本轮改动与既有覆盖的差账

近几轮落了 4 组行为改动，逐条盘点"有没有被测试钉住"：

| 改动 | 提交 | 已被钉住 | 缺口 |
|---|---|---|---|
| `@return $this` 链式 hover | `80e7e92` | `TestHoverFluentReturnThis` + 4 条 cases.json（含跨文件 fixture）+ 负控复验 | 无 |
| 倒排等价（postings ↔ 全文扫） | `a751a57`/`74e07d7` | `TestRefsInvertedEquivalence`（全树逐 token 比对） | 无 |
| 切片 A：索引期 `Entry.Doc` 摘要化 | `aee07e0` | 仅间接（hover 断言里偶然带过） | **`doc.Summary` 零单测**；`BuildFile` 不断言 Doc 已归一 |
| 切片 B：phpsig 载入即摘要 | `f741c78` | 仅 `TestBuiltinDB` 数数（FuncNames/ClassNames 规模） | **`cleanBuiltinDoc` 零单测**（剥标签/实体/截断/idempotent 全裸） |
| 切片 D：全局词表 postings 维护 | `74e07d7` | 只有等价测试读 `RunsOf/PropRuns` 的**查询侧** | **写侧无断言**：purge、重索引幂等、`RemoveFile` 剪枝、注释/字符串跳过 |
| 切片 D + P1 交叉：warm 重启后 postings 重建 | `74e07d7`/`d78a0d2` | `TestIndexPersistenceRoundTrip` 只验 definition | **references/rename 跨 warm 无断言**（postings 不落盘，靠 scan 重建） |

```mermaid
flowchart LR
    subgraph 查询侧已锁
      E["TestRefsInvertedEquivalence<br/>postings == 全文扫"]
    end
    subgraph 写侧缺账
      A["IndexRefs 写 postings"] --> B["purgeRefs 剪旧"]
      A --> C["重索引幂等（不翻倍）"]
      D["RemoveFile"] --> B
      B --> R["RunsOf / PropRuns"]
      R --> Q["references / rename"]
    end
    subgraph warm 路径缺账
      L["loadCache 载 FileIndex"] --> S["scan: IndexRefs 重建 postings"]
      S --> Q
    end
    E -.只覆盖 R 的取值.-> R
    style B stroke-dasharray: 5 5,color:#c0392b
    style C stroke-dasharray: 5 5,color:#c0392b
    style S stroke-dasharray: 5 5,color:#c0392b
```

虚线框＝本次要补的断言点。

## 2. 补什么

### 2.1 `internal/doc/summary_test.go`（新）
`Summary` 的契约，来自切片 A 的实际用途（索引期归一，hover 直接取）：
- 多行块注释 → 单行拼接，剥 `/**`、`*`、`*/` 围栏；
- `@param/@return/@var/@method` 等 tag 行丢弃，`@description` 取正文（ThinkPHP 风格）；
- CRLF/CR 归一；
- **幂等**：`Summary(Summary(x)) == Summary(x)`。这条最关键——持久化索引里存的已是摘要，
  再走一次归一不能变样，否则 warm 载入与冷扫口径会漂。

### 2.2 `internal/index/file_test.go` 增补
`BuildFile` 后每条 `Entry.Doc` 必须：非空 → 单行（无 `\n`）、不含 `@param`/`@return`/`@var` 残留、
不含 `/**` 围栏。把切片 A 的"省常驻"从"实测过"升级为"回归锁"：谁再改回存原文，测试直接红。

### 2.3 `internal/semantic/builtindoc_test.go`（新）
`cleanBuiltinDoc` 契约：剥 HTML 标签、解实体（`&lt;`→`<` 等）、未知实体转空格、多空格收敛、
按 rune 截断到 400 且不切半个词、空串短路。同为切片 B 的常驻前提。

### 2.4 `internal/index/refs_test.go`（新，替换临时探针）
`IndexRefs`/`purgeRefs` 写侧四条断言 + 扫描口径一条：
1. 跨文件词桶按 uri 分列；
2. 同文件重复 `IndexRefs` 不翻倍（scan 的 warm 分支依赖它）；
3. `RemoveFile(uri)` 后该 uri postings 消失，桶空则词表整桶回收；
4. `PropRuns` 对 `$name` 声明与 `->name` 访问并集去重排序；
5. **跳过 `//`、`#`（非 `#[`）、`/* */`、引号串内的词**——`IndexRefs` 的字节扫描与
   `semantic.tokenSpans` 是两份实现，等价测试只能证明"当前语料里一致"，
   真正的危险区（注释/字符串）要在单测里点名。

### 2.5 `internal/lsp/cache_test.go` 增补
warm 重启后（新 Server + 同一缓存目录），对**未打开**的扫描文件做 references 与 rename，
断言仍命中——锁住"postings 不落盘、靠 scan 重建"这条链路。

## 3. 不做

- 不做覆盖率指标化；只补这 5 个有具体失效场景的断言点。
- 不改被测实现的行为：若测试暴露实现有问题，停下来单独定案，不在补测试的提交里顺手改行为
  （本次实际发现两处，见 §6；仅更正了一处与实现相反的函数注释，零行为改动）。
- 不给 `truncateRunes` 之类私有函数写白盒测试，走 `cleanBuiltinDoc` 公开入口。

## 4. 验收

- `go test ./...` 全绿；
- 回归基线不变：internal `pass=166 fail=0 xfail=1 total=167`、wire `pass=163 fail=0 xfail=1 asserted=164`；
- 倒排等价测试继续全命中；
- 每条新测试都要能对相应实现"改坏即红"（逐项临时破坏验证，不接受永真断言）。

## 5. 执行结果

新增 5 处测试（12 个用例函数），全绿；基线三项与补测前逐字一致（166/167、163/164、等价 `files=32 words=1109 postings=3271`）。
`gofmt -l` 归零，`go vet ./...` 无输出。

负控逐条（临时改坏实现 → 期望转红 → 还原）：

| 破坏点 | 对应测试 | 结果 |
|---|---|---|
| `Summary` 首行直接 `return block` | `TestSummaryCollapsesToOneLine` / `TestBuildFileDocIsSummary` | 双双 FAIL ✅ |
| `Summary` 不剥同行 `*/` | 同上 | 首轮 FAIL、次轮剥掉即非幂等 → FAIL ✅（首版用例不鉴别，补 `"甲 */"`、`"/** 甲 @var int */"` 后才红） |
| 标签行改为真按注释丢弃 | `TestSummaryKeepsAnnotationTail` | FAIL ✅ |
| `IndexRefs` 里 `purgeRefs` 摘掉 | `TestIndexRefsReindexIdempotent` / `TestRemoveFilePurgesPostings` | FAIL ✅ |
| `RemoveFile` 不剪词表 | 见 §6 发现二 | 首版 FAIL ✅ |
| 注释扫描三处（`//`/`#`、`/* */`、`#[` 例外）分别关掉 | `TestIndexRefsSkipsCommentsAndStrings` | 各自 FAIL ✅ |
| 字符串跳过关掉 | 同上（`GhostStr`） | FAIL ✅ |
| `PropRuns` 去掉 `add("$"+name)` | `TestPropRunsMergesDeclAndAccess` | FAIL ✅ |
| warm 分支 `IndexRefs` 摘掉 | `TestWarmRestartKeepsRefs` | FAIL（references 变空）✅ |
| `cleanBuiltinDoc` 不剥标签 / 不截断 | `TestCleanBuiltinDoc`+`TestBuiltinsDocStoredClean` / `TestCleanBuiltinDocTruncate` | FAIL ✅ |

## 6. 补测过程中的两个发现（报而不顺手改）

**发现一：`doc.Summary` 的函数注释与实现相反，实现才是契约。**
注释写"丢弃 @tag 行（@description 例外）"，实际所有 `@tag` 行都进摘要——因为 `@description`
那条分支的守卫 `rest := TrimPrefix(t, "@description")` 对**任意**标签行都返回非空原串，
`rest != ""` 恒真 → 追加分支体 → `continue`。回归用例 `hover-param-doc-type` 断言 hover 里
**出现** `@param`，真实仓库 `Model::getField` 的 NB 式提示也带 param/return 尾巴，说明
"保留标签"才是与 NB 对齐的那一侧。故按 §3 不改实现，只在 `summary.go` 与本测试注释里把事实写清。
若要按注释收紧，得先复核 NB 显示口径并同步改 `hover-param-doc-type`。

**发现二：`RemoveFile` 的 postings 剪枝此前是"查不出来"的。**
`RunsOf` 有两层防护——`purgeRefs` 删桶 + `uriByID[id]=""` 屏蔽死文件。只断言查询结果时，
摘掉 `purgeRefs` 测试仍绿（第一版就是这样，被我当负控跑挂了才发现）。真实风险是内存账：
残留词桶与克隆键不回收，正是切片 D 要消灭的东西。故补 `len(w.terms)` 断言直接钉住它。
`fileID` 单调递增不复用，所以暂无"新文件顶用旧 ID 串数据"的跨文件污染；一旦将来改成复用 ID，
`purgeRefs` 就是唯一的正确性防线。

