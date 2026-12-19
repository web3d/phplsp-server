# spec：probe 命令级可选 `params`（标准请求浅合并 + 撞键原样报错）

状态：待批准。范围：`cmd/phpls-probe/main.go` 的 `query` 结构体与 `default` 分支装配，
外加 `cmd/phpls-probe/params_test.go` 新测试。**不动 `internal/**`、不动 fixtures、不动 cases.json。**
上游：`docs/spec-agent-comprehension-roadmap.md` §16.8（缺口测量与修法均在那儿裁定过，本片只落地）；
兄弟：`docs/spec-request-side-filters.md`（服务端 `_phpls:{scope:"first"}` 过滤位本片，本片是它的客户端可达片）。

## 0. 一句话结论

服务端已认 `_phpls:{scope:"first"}`，线 harness 已能发它（`mergeParams`，
[regress_test.go:48-62](file://~/Go/phpls-go/internal/lsp/regress_test.go#L48)），
但 **agent 真正用的 probe 发不出任何额外键**：命令结构体没有承载位，`default` 分支把请求体写死成
`{"textDocument":{uri},"position":{line,character}}`。本片给 `query` 加一个可选 `params` 对象，
在标准位点方法上浅合并进组装好的请求；**与探针组装字段撞键时不发送请求、逐命令报错并点名两侧**；
`textDocument/rename` 由此拿到可用的 `newName` 通道。不带 `params` 的既有命令必须产出与今天**逐字节相同**的请求帧——这是证明项，不是假设项（§3 T1）。

## 1. 取证（实测缺口，行号以 2026-12-18 工作树 `md5 e0b7e55e…` 的 main.go 为准）

| 事实 | 位置 |
|---|---|
| `query` 结构体只有 `id/method/file/line/character/query` 六个字段——没有承载额外参数的字段，也没有 `newName` | [main.go:566-573](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L566) |
| `default` 分支组请求写死两键：`map[string]any{"textDocument":…,"position":pos}`，`pos` 亦写死 `line/character` | [main.go:665-666](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L665) |
| 非标准出口 `$/phpls/members|stats|table` 的参数**本来就走 `query` 字段的裸 JSON**，整包透传 | [main.go:631-646](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L631) |
| `workspace/symbol` 分支同样只发 `{"query": q.Query}` 单键 | [main.go:623-630](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L623) |
| 数据面纪律原文："读侧记账走 stderr：数据面（stdout 的 JSON 行）一个字节都不能被它污染" | [main.go:676-679](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L676) |
| 服务端过滤位已就位：`refParams.Phpls *reqFilter`，`wantFirst()` 只认字面量 `"first"` | [handlers.go:122,132-135](file://~/Go/phpls-go/internal/lsp/handlers.go#L122) |

### 1.1 RED 现场（改前二进制，真实 server、真实 stdio，2026-12-18）

工作区 `/tmp/probeparams-ws`：一方 `app/ProbeScopeHost.php`（声明 `mdProbeParam` + 一方调用）+
依赖域 `vendor/acme/ProbeScopeDep.php`（一个调用点，经 didOpen 入桥）。两条 references 命令只差
`params:{"_phpls":{"scope":"first"}}`：

```
{"id":"refs-all",  … "result":[vendor 调用点, anchor, 一方调用点]}   ← 3 hits
{"id":"refs-first",… "result":[anchor, 一方调用点, vendor 调用点]}   ← 同样 3 hits，vendor 仍在
```

`refs-first` 与 `refs-all` 命中集**完全相同**——`params` 键被 `json.Unmarshal` 静默丢弃
（Go 默认行为），服务端按 `all` 执行。这一条就是 §16.8 说的"A/B 的臂以为发了过滤，实际没发"。

## 2. 设计

### 2.1 承载位：`Params map[string]json.RawMessage`

`query` 加一个字段 `Params`（json tag `params`）。选 `map[string]json.RawMessage` 而非 `map[string]any`：

- 值按**原始字节**并入，不经 `float64` 往返——`{"version":10}` 不会被重编成 `10`，
  `{"n":1e2}` 不会被改写成 `100`。A/B 要的是"命令里写了什么就发什么"。
- 顶层仍是 Go map，`json.Marshal` 按字典序排键：同一个命令文件重复跑，帧字节确定。

### 2.2 合并语义：浅合并，只碰顶层键

新增 `func (q query) positionParams() (map[string]any, error)`，只在 `default` 分支的
请求路径上替代今天那句写死的组装（[main.go:665-666](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L665)）：

1. 先按今天的形状组装 `textDocument{uri}` + `position{line,character}`——键名、嵌套形状、
   取值来源**一个都不动**；
2. `len(q.Params)==0`（缺键或 `{}`）⇒ 直接返回，等价于今天的代码路径；
3. 否则扫 `q.Params` 的顶层键：凡与 `textDocument`/`position` 同名 ⇒ **收集全部撞键、排序后报错**，
   请求**不发送**；
4. 无碰撞 ⇒ 逐个 `body[k] = v` 浅并入（值原样），发送。

**为什么浅合并而不是深合并**：深合并要定义 `textDocument` 子键的并集规则，那是把 probe 变成
第二套参数装配器；§16.8 裁定的就是"命令的 `params` 提供**额外顶层键**"。想整体替换
`position` 的人应当直接改 `line/character` 字段，而不是和组装层打架。

### 2.3 撞键行为：不发送、逐命令报错、点名两侧

错误进该命令的 stdout 行 `res["error"]`（与既有"query 字段不是合法 JSON"同一层级），批量继续：

- **不静默覆盖**：覆盖会让拼错 `position` 的命令发出一个与臂定义不同的请求，正是 §16.8 要堵的洞；
  线 harness 的 `mergeParams` 是覆盖语义（[regress_test.go:59-61](file://~/Go/phpls-go/internal/lsp/regress_test.go#L59)），
  那是仓内作者审过的用例文件，可以承受；**probe 的命令来自 agent**，承受不起，两片刻意分叉。
- **不静默丢弃**：丢弃同样得到"臂以为发了、实际没发"。
- **不整批 abort**：一批 200 条里一条拼错不该烧掉其余 199 条的预算；错误行本身在数据面上，
  打分器（`score`/`ab`）见到 error 行自然判该命令无效。
- 错误文案必须**同时点名 params 侧与探针组装侧**（§3 T4 断言两个侧名都在消息里），
  且一次性列出全部撞键（排序保证可复现），不是碰到第一个就返回。

### 2.4 非标准出口不动：`$/phpls/*` 已有裸 JSON 通道

`$/phpls/members|stats|table` 的参数**本来就整包来自 `query` 字段**
（[main.go:632-639](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L632)），不存在发不出的键。
若再给它们开第二条 `params` 通道，就会出现"同一参数两处写、谁优先"的新问题——这正是本片要消灭的形状。
因此本片规定：`workspace/symbol`、`textDocument/didOpen`、`$/phpls/*` 上出现**非空 `params`**
⇒ 逐命令报错 "`params` 仅适用于标准位点方法…该方法的参数由 <query 字段 / file 内容> 整包决定"，
请求/通知不发送。**报错而非忽略**，理由同 §2.3：静默忽略又是一次"臂以为发了"。

### 2.5 数据面不变量

- stdout 仍是每命令一行 JSON，行内仍只有既有键（`id/method/ms/result/error/ok`）；
- drain 记账仍走 stderr（[main.go:676-679](file://~/Go/phpls-go/cmd/phpls-probe/main.go#L676) 那条注释是硬约束）；
- 命令循环体从 `queryMain` 提为 `runQueries(p *probe, qs []query, w io.Writer)`，
  纯粹为了能在测试里用假对端抓**帧字节**——行为零变化（§3 T1 用旧/新二进制对撞同一假对端来证明）。

### 2.6 rename 的 `newName`

不新增 `query.NewName` 专属字段：§16.8 的后果 2 是"`newName` 没有通道"，而 §2.2 的浅合并
**本身就是通道**（`params:{"newName":"x"}` 成为请求顶层键，与 LSP `RenameParams` 形状一致）。
再开专属字段等于同一值两处写、还要为两处不一致定优先级——与 §2.4 拒绝双通道是同一条理由。
服务端 `onRename` 从不读 `_phpls.scope`（[spec-request-side-filters.md §2.6]
(file://~/Go/phpls-go/docs/spec-request-side-filters.md)的入口清单），
故本片端到端顺带钉一条客户端侧观测：rename 带不带 scope 键，落点集都不减。

## 3. 验收（先红后绿）

新增 `cmd/phpls-probe/params_test.go`（全部 fixture 生成在 `t.TempDir()`，遵循
[drain_test.go:307](file://~/Go/phpls-go/cmd/phpls-probe/drain_test.go#L307) 的模式；
**不在 `testdata/` 下新增任何文件**）：

| # | 测试 | 断言 | 改前为何红 |
|---|---|---|---|
| T1 | `TestQueryParamsWireBytesIdentical` | 旧/新两个 probe 二进制把同一批**不带 params** 的命令发到同一假对端，请求帧字节流逐字节相等 | 直接编译不了（引用新函数）也算红；故另附 §1.1 的行为红：改前 `refs-first`＝`refs-all`＝3 hits |
| T2 | `TestPositionParamsMerge` | `params:{"_phpls":{…},"context":{…}}` 并入后帧体含且仅含 4 个顶层键；值与原命令**逐字节同形**（RawMessage 不重编） | 同 T1（字段不存在） |
| T3 | `TestProbeParamsScopeFilterEndToEnd` | 真 server：同锚点两条 references，仅第二条带 `params._phpls.scope=first`；`len(all)=3`、`len(first)=2`、first 结果里无 vendor URI；同批 rename（`params.newName`）返回 3 个编辑位点（跨 2 文件、含 vendor），rename 再额外带 `scope:"first"` 仍 3 位点 | 改前两条都 3 hits、计数断言红；`params` 无承载位 |
| T4 | `TestPositionParamsCollisionFailsLoudly` | `params:{"position":…}` ⇒ 输出行 `error` 同时点名 `params` 侧与 `position`（探针组装侧）；假对端**收不到**该命令的任何帧；同批下一条命令照常返回 | 改前静默发出（覆盖都不发生，是丢弃）且无错误行 |
| T5 | `TestParamsRejectedOnNonPositionMethods` | `workspace/symbol`、`didOpen`、`$/phpls/members` 带非空 `params` ⇒ 逐命令 error、零帧发送；`params:{}`（空对象）三处均**放行**且与不带时逐字节同 | 改前无此校验，命令照常发出 |

RED-before 证据：§1.1 是**二进制级**行为红（改前树编译产物 + 真实 server + 真实 stdio 原始输出）；
T1–T5 在改前树是编译失败（`unknown field Params` / `undefined: runQueries`），同样以原始输出留档。

**基线口径（诚实登记）**：工单引用的 `REGRESSION pass=202 total=203 / WIRE pass=199 asserted=200`
是 12-18 快照；开工实测（改前、同一工作树连跑两次）先见 `fail=3`、再见
`REGRESSION pass=205 fail=0 xfail=1 total=206 / WIRE pass=202 fail=0 xfail=1 asserted=203 totalCases=206`
——`internal/lsp` 与 `cases.json` 正被并行工单改动，数字以**本片开工时快照（205/202/206）**为准对撞收尾。
`go test ./cmd/phpls-probe/ -count=1` 开工时全绿（`ok … 0.639s`）。

## 4. 负控（每条变异 → 预期翻红的靶）

| # | 变异 | 预期翻红 | 备注 |
|---|---|---|---|
| N1 | 撞键改为静默覆盖（删碰撞检查，直接 `body[k]=v`） | T4（无 error 行、帧被发出） | T1 仍绿：不带 params 的路径不受影响 |
| N2 | 撞键改为静默丢弃（跳过冲突键继续合并） | T4 | 与 N1 分列，是因为"丢弃"恰是 §16.8 原始缺陷的形状，必须有独立靶 |
| N3 | 错误文案删掉探针侧字段名（只说 `params["position"]`） | T4 的"点名两侧"断言 | 断言锁的是文本承重，不只是有 error |
| N4 | `len(q.Params)==0` 时多塞一个顶层键（如 `"context":{}`） | T1（帧字节对撞红） | 这条是"既有命令逐字节不变"的靶 |
| N5 | 非位点方法也执行合并（members 把 params 并进 query 字段解析出的对象） | T5 | 钉 §2.4 的"单通道" |
| N6 | 合并时把 `json.RawMessage` 先解成 `any` 再重编 | T2（值形状断言） | 若断言面弱到测不出（`{"scope":"first"}` 重编后同字节），**登记为等价变异**，见落地记录 |

## 5. 本片明确不修

1. **`_phpls` 内容层的拼错仍是服务端静默忽略**：探针只守顶层撞键；
   `{"_phpls":{"scope":"First"}}` 会原样发出并按 `all` 执行
   （[spec-request-side-filters.md §2.4] 的"忽略不报错"是那片裁定的服务端语义，本片不推翻）。
2. **`context.includeDeclaration` 服务端解析但不生效**（roadmap §16.7 第 3 条）：本片让它**发得出去**，
   不代表它**有用**。
3. **`workspace/symbol` 依旧只能带 `query` 单键**（§2.4 报错挡下），要给它开额外键需另立片。
4. **不动 `isDependencyURI` 名单、不改 vendor 是否入索引**（兄弟片 §1.5 登记的索引侧/查询侧分叉照旧）。
5. **不改 references 空结果的 `null`/`[]` 形状**（兄弟片 §4 第 3 条遗留）。
6. **rename 不进 A/B 使用面**（§16.8 原话"本项目的 A/B 不使用 rename，登记即可"）：本片只保证它走得通线、
   不被过滤殃及，不为它写金标。
7. **命令级 `id` 唯一性、`file` 存在性校验**：现状如何就如何，本片不顺手加。

## 6. 落地记录（2026-12-19）

- 实现：`cmd/phpls-probe/main.go`——`query.Params`（`map[string]json.RawMessage`，:566）、
  `positionParams()`（:588）、`paramsRejected()`（:618）、命令循环提出为 `runQueries()`（:666），
  `workspace/symbol`/`$/phpls/*`/`didOpen` 三处非空 `params` 挡下。与 §2 设计零偏差。
- 测试：`cmd/phpls-probe/params_test.go`——T1 拆成单元层 `TestPositionParamsByteIdentical` 与
  二进制层 `TestProbeOldNewWireBytesIdentical`（基线快照 `/tmp/probeparams-probe-before` 缺失时跳过）；
  T2 `TestPositionParamsMerge`；T3 `TestProbeParamsScopeFilterEndToEnd`；
  T4 `TestPositionParamsCollisionFailsLoudly`；T5 `TestParamsRejectedOnNonPositionMethods`。
- 负控：N1–N6 全部施加并翻红，另加 **N7（合并退化为无操作＝改前形态）也在 T2/T3 翻红**，
  即 §3 的 RED 在测试级可复现；**无等价变异**（§4 给 N6 预留的退路未启用，`count:1e2` 重编成
  `100` 被断言实抓）。逐条实测见
  `testdata/agent/results/2026-12-18-probe-params/negative-controls.md`。
- 证据与原始输出：`testdata/agent/results/2026-12-18-probe-params/`
  （red/green CLI 输出、命令文件、变异日志、md5 还原证明）。
- 收尾基线：`go test ./cmd/phpls-probe/` 24 测全绿；`REGRESSION pass=205 fail=0 xfail=1 total=206`、
  `WIRE pass=202 fail=0 xfail=1 asserted=203`——与开工快照逐字相同（本片未触碰该包）。
  工单正文的 202/199/203 为 12-18 快照，期间并行工单把总例数推到 206；开工瞬间曾观测到
  `fail=3` 的数秒中间态（他票在途），非本片所致，已在 README 登记。

## 7. 登记不修（收尾汇总）

1. §5 全部 7 条继续有效（服务端内容层静默忽略、includeDeclaration 语义、workspace/symbol 通道、
   isDependencyURI 名单、null/[] 形状、rename 不进 A/B、命令 id/file 校验）。
2. **假对端测试不落 testdata/**：跨二进制对撞依赖 `/tmp/probeparams-probe-before` 快照，缺失时该条
   跳过（单元层 T1 恒跑）。快照是易失的 `/tmp` 文件，这是"证明逐字节不变"的一次性脚手架，
   长期靶由 `TestPositionParamsByteIdentical` 的硬编码期望串承担。
3. **`params` 对非位点方法的拒绝按方法逐个硬编码**（三个出口三句话）：若将来新增 `$/phpls/*` 出口，
   要记得同步进 `runQueries` 的拒绝名单——没有机制自动覆盖，靠本条登记提醒后继者。
