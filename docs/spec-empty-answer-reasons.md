# 空答必须可归因（`$/phpls/*` 的 reason 面）

- 状态：现行规格（2026-12-18 21:5x 立项，主控直办）
- 触发证据：`testdata/agent/results/2026-12-18-crossrepo/README.md §3`——7 例坏输入里 **6 例静默空答**
- 关联：`testdata/agent/AB-PROTOCOL.md` 第 18 条（出口读法纪律）、`docs/spec-impact-exit.md` §8.1（同一坑的探针侧）

## 0. 一句话

`total=0` 现在同时表示**四件不同的事**：参数写错了、靶解析不出来、扫到上限没扫完、确实没有位点。
agent 读不出区别，就会把"我没查对"读成"这仓里没有"——**这是比精度更先决的可用性缺陷**。

## 1. 范围

只改非标准出口 `$/phpls/table`、`$/phpls/members`、`$/phpls/impact`。
**标准 LSP 面（hover/definition/references/…）一字不动**——那是 NetBeans parity 基线，
加键即改语义（`docs/spec-agent-protocol-extensions.md` §2 四条红线）。

## 2. 契约

三个出口的响应对象统一新增一个可选键：

```json
{"emptyReason":"no-match"}
```

取值封闭集（**只有这五个**，新增即改规格）：

| 取值 | 何时 | 现在有没有别的信号 |
|---|---|---|
| `no-match` | 入参合法、靶已解析、扫完未触顶，**确实没有位点** | 无——这是唯一"真结论" |
| `empty-param` | 关键入参缺失（`table`/`host` 都空，或 `column` 空，或 `name`/`host` 都空） | 无（静默） |
| `unknown-keys:[a,b]` | 收到的 JSON 里有白名单外的键（探针会静默丢弃它们） | 仅 `impact` 有 `warn` |
| `target-not-resolved` | 靶给了但解析不出（host 查不到类；表名还原不出宿主家族） | 无（静默） |
| `scan-capped` | 候选文件触 `impactScanCap` 或结果触 `limit` 之前的**整次放弃** | 部分（`budgetSkipped`/`truncated`） |

规则：

1. **`total>0` 时不许出现 `no-match`**（那是自相矛盾）；`total=0` 时**必须**有且仅有一个 `emptyReason`。
2. `emptyReason` 与既有 `warn` **不合并**：`warn` 是"这次调用有异常形状"（可非空且有结果），
   `emptyReason` 专管"为什么是空"。两者同时存在是合法的。
3. 客户端旧行为不受影响：键是**新增可选键**，缺省即旧响应；`total=0` 的字节面只在有 reason 时变长。
   （Q4 同一红线：既有调用方拿到的东西必须逐字兼容，所以这里只加不改。）
4. **不许把 `no-match` 当"没有引用"写进结论**：`AB-PROTOCOL` 第 18 条②的读法纪律扩一句——
   读端引用零结果时必须连 `emptyReason` 一起引。

## 3. 验收（先红后绿）

| # | 用例 | 期望 |
|---|---|---|
| A1 | `table {table:""}` | `total=0` 且 `emptyReason=empty-param` |
| A2 | `table {table:"zz_no_such_table"}` | `total=0` 且 `emptyReason=target-not-resolved` |
| A3 | `table {table:"zt_own_base"}` 有结果 | 响应**不含** `emptyReason` 键 |
| A4 | `impact {column:"x"}`（无 table/host） | `emptyReason=empty-param` |
| A5 | `impact {table:"zt_ic_order",column:"zz_nocol"}` | `emptyReason=no-match`（靶解析成功、确实无位点） |
| A6 | `impact {host:"ZtIcNoSuch",…}` | 报错（既有行为不变）**且不回空对象** |
| A7 | `impact {table:"zt_ic_order","column":"ic_stat","colunm":"x"}` | `warn=unknown-keys:[colunm]` 且 `emptyReason` 缺省（有结果） |
| A8 | 触顶：`impact` 在小 `limit` 下 | `truncated=true`、`total>limit`，**无** `no-match` |

**负控（不可省）**：
- **N1 恒有 reason 的假修**：若实现把 `emptyReason` 无条件写成 `no-match`，A1/A2/A4 三条当场翻红。
- **N2 有结果也写 reason**：若实现忽略 `total>0` 分支，A3/A7 翻红。
- **N3 拿 `warn` 代替 `emptyReason`**：A5 翻红（A5 必须有 `emptyReason=no-match` 而非只有 warn）。
- 三条都要**实际变异跑过**并把输出贴进 `results/`，不接受"看着会红"。

## 4. Non-goals

1. 不改标准 LSP 面（§1）。
2. 不引入"部分结果"的新表达：`truncated`/`budgetSkipped`/`unjudged` 已存在，
   `scan-capped` 只在**整次为空**时出现，不与它们叠加成第二套账。
3. 不做错误码体系（HTTP 式 code/message）——本出口是只读查询面，不是 RPC 服务面。
4. 不在本片解决禅道表归属还原（那是 P6 框架规则层，见跨仓实测 §5）。

## 5. 落点

- 公共件：`internal/lsp/phpls_reason.go`（取值常量 + `emptyReason` 写入的唯一入口，防三处漂移）
- 接线：`internal/lsp/table.go`、`internal/lsp/impact.go`（`members.go` 由并发改动方完成后再接，
  登记为交接项，不留半成品）
- 用例：`testdata/cases.json` 各条 + `internal/lsp/phpls_reason_test.go` 的变异负控
