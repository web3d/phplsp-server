# probe `workspace/symbol` 出口字段修正（2026-12-18 20:2x CST）

## 1. 现象与根因

带桥组按 AB-PROTOCOL「桥的用法」用 `workspace/symbol` 按名找符号。探针侧 `compactSymbol()`
（`cmd/phpls-probe/main.go:789-810`）把服务端结果压成 **只有 `{name, file}`，且 `file` 取了 `filepath.Base()`**：

```go
out = append(out, map[string]string{"name": e.Name, "file": filepath.Base(strings.TrimPrefix(uri, "file://"))})
```

实测（冻结件 `phpls-probe` 对 `/example/corpora/legacy-cms`，索引规模 8,382 文件 / 101,195 符号条目）：

```
workspace/symbol query=Order → 200 条，全部形如 {"file":"BaseApi.php","name":"API_NOT_FEE_MAKE_ORDER"}
```

三处信息损失，都是**度量层面**的问题（不是索引错判）：

1. **`kind` 被丢掉**：服务端明明算了 LSP kind（`internal/lsp/symbols.go:110` `kindSymbol(e.Kind)`，
   常量见 `internal/lsp/types.go:205-212`），探针没读 ⇒ 带桥组分不清拿到的是类、常量还是函数，
   只能再 grep 一遍确认。legacy-cms 里 `query=Order` 前 200 条绝大多数是常量，这个区分正是关键。
2. **`file` 塌成 basename**：`Order.php` 在该仓有 3 个（`app/insurance/Model/Order.php`、
   `app/insurance/Model/Base/Order.php`、`api/Controller/Auser/Order.php`），
   basename 相同 ⇒ 结果不可直接开文件，还得二次检索。
3. 排序是**纯名字典序 + 硬截断 200**（`symbols.go:124-127`），本轮**不改**（改了会同时动 NB parity 口径，
   且实测精确名 `Order` 仍在结果内，不构成阻塞）。

**不是缺陷的一条，先记下来免得复现误判**：`query=OrderModel` 返回**空数组**是**正确行为**——
legacy-cms 根本没有 `class OrderModel`（`grep -rE 'class\s+OrderModel\b'` = 0 命中），
`OrderModel` 在该仓只是**变量名**（`app/insurance/Logic/Report/OrderReportLogic.php:353` `$OrderModel = new Order;`），
模型类实际叫 `Order`（`app/insurance/Model/Order.php:44`）。我一开始把它当成查找缺陷，取证后撤回。

## 2. 改动（最小差异）

`compactSymbol` 输出 `{name, kind, file}`：

- `kind`：把服务端 LSP 整数还原成短标签（`class`/`interface`/`trait`/`enum`/`function`/`method`/
  `property`/`const`/`namespace`），未知回退数字字符串。标签而非裸数字，是为了让 agent 不必再查表。
- `file`：**仓库相对路径**（`filepath.Rel(root, path)`），root 取 `--root` 的绝对值。
  相对路径比绝对路径**更短**（省上下文），又比 basename **无歧义**。落在 root 之外时保留原绝对路径，
  不硬造 `../`。`root` 为空（单测直接构造 `probe`）时同样保留原路径。

**明确不做**：不发 `line`。原因：`internal/index/file.go:12-26` 的 `Entry` 只存字节偏移不存行号，
未打开的文档走 `mapperOr()` 的 nil 内容兜底 mapper（`symbols.go:139-144`，注释自陈"字节≈列近似"），
此时 `range.start.line` 是**垃圾值**（恒 0 之类）。宁可不给，不给错的。

## 3. 欠账登记（不在本片修）

`$/phpls/members` 与 `workspace/symbol` 对**未打开文件**给不出可信行号；要修得先让索引落行号
（`Entry` 加 `StartLine`，扫描期由 tokenizer 计行）或让服务端按需读盘映射字节。
影响：带桥组拿到"在哪个文件"后仍需自己定位行 ⇒ 成本轴的收益被这条吃掉一块。登记进
roadmap 欠账，第七轮结论里要按"桥给到文件级、行级仍靠 agent"这个真实口径陈述。

## 4. 验收

- `go build ./cmd/phpls-probe` 通过；`go vet` 干净。
- 单测（`cmd/phpls-probe/symbol_attrs_test.go`）钉三件事：
  ① 相对路径化（root 内文件 → 相对；root 外 → 原样绝对）；
  ② kind 标签映射覆盖 class/const/method；
  ③ **负控**：输入缺 `location.uri` 时回退顶层 `uri`，缺 range 不崩、不产出 `line` 字段。
- 实桥冒烟（legacy-cms）：`query=Order` 结果里能同时看到 `{"name":"Order","kind":"class","file":"app/insurance/Model/Order.php"}`
  这类可直达条目。
- 重新冻结 A/B 对照二进制并记 md5（带桥臂必须跑修正后的出口，否则测的是残件）。
