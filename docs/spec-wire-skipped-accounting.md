# Spec: WIRE harness 跳过账目化（skipped accounting）

日期：2026-12-18 · 切片：wire-skipped-accounting · 前置事实来自 R20 变异测试（删
`testdata/fixtures/tabsites.php` 的 `class ZtSiteQuotedKw` 靶块后 REGRESSION 报红而 WIRE 仅 asserted 掉数）。

## 1. 问题

`internal/lsp/wire_regress_test.go` 的 `TestRegressionOverWire` 在构建请求阶段有三处静默
`continue`，任何一处命中都只让 `asserted` 掉数、`fail` 保持 0。后果：fixture 改名/删块会把线面
用例无声吞掉，`WIRE: … fail=0` 不可信。REGRESSION 侧（`regress_test.go:147`）对同一情形是
`t.Errorf` + `fail++`，两侧语义必须对齐。

## 2. 逐条分类现有 `continue`（行号以改动前文件为准）

| 位置 | 条件 | 分类 | 当前落网用例数 | 取证方式 |
|---|---|---|---|---|
| :41 fixture 读取循环 | `os.ReadFile(fp)` 失败 | **应当报错**（fixture 面缩小会让 workspace 级用例假绿） | 0 | glob 到即普通 php 文件；实现后实跑为 0 即证 |
| :63 用例循环 | `wireMethod` 返回 `!supp`（documentHighlight/semanticTokens） | **合法跳过**（token 流线面只回 delta/range，无法还原词标签；由内部 regress 与 `TestServerEndToEndHover` 的 rawResultField 守卫覆盖，见 wireMethod 头注） | **3**：documentHighlight 1 例 + semanticTokens 2 例 | 遍历 cases.json 按 request 计数，恰等于 216−213 |
| :67 用例循环 | `texts[c.File]` 为空串 | **应当报错**（引用不存在/不可读的 fixture 与锚点找不到同罪） | 0 | 216 例的 file 均在 fixtures 清单内 |
| :71 用例循环 | `cursorOffset` 返回 `!ok`（find/at 锚不到） | **应当报错**（R20 实锤的静默吞点） | 0 | 基线 WIRE asserted=213=216−3，无余额落入本支 |
| :107 断言循环 | `wireSummary` 返回 `!ok` | **应当报错**（请求已递交却无归一化通道＝harness 自身失配；现结构不可达：wireMethod 的 15 键 ⊆ wireSummary 的 switch 键） | 0（不可达） | 代码集合包含关系核对 |
| :25 测试入口 | cases.json 不存在 → `t.Skip` | 合法（整组环境守卫，不进汇总） | — | 不适用 |

## 3. 修改方案（只动 wire_regress_test.go，≤40 行）

1. `:71`、`:67`、`:41`、`:107` 四处改为记 `fail++` + 追加 `failed` 明细（措辞对齐 REGRESSION 的
   "找不到定位"），然后 `continue`。`:71`/`:67` 的用例同时计入新计数 `notLocated`（未进入 pends，
   供汇总行对账）。
2. `:63` 保留跳过但显式计数 `skipped`/`skipNoWire`，并以 `t.Logf` 逐条列出用例号+原因。
3. 汇总行**只在尾部追加**字段，前六项 `pass= fail= xfail= xpass= asserted= totalCases=` 的键名与
   顺序不变（下游 grep 兼容）：
   `WIRE: pass=… fail=… xfail=… xpass=… asserted=… totalCases=… skipped=… skipNoWire=… notLocated=…`
4. 恒等式（汇总行自解释）：`asserted + skipped + notLocated == totalCases`，且 `skipped == skipNoWire`
   （当前唯一合法原因）。REGRESSION 行与 `runRequest`/`checkExpect` 等共享代码不动。

## 4. 判据（DoD）

- 基线：`REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216` 逐字不变；
  `WIRE: … fail=0 asserted=213` 不变，新增 `skipped=3 skipNoWire=3 notLocated=0`。
- 负控 A：删除 tabsites.php 中 `class ZtSiteQuotedKw {` 至其闭合 `}` 整块 ⇒ WIRE `fail≥1` 且测试判红。
- 负控 B：把某 fixture 内某用例定位锚改一个字母 ⇒ WIRE `fail≥1`。
- 两轮负控后逐字还原并 `md5sum -c` 干净；交卷树除本片新增文件外无残留变异。
- 不得改 `testdata/cases.json`；xfail 的 unclosed `#[` 用例保持 xfail。
