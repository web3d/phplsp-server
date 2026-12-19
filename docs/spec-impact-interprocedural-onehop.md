# 判定备忘：`$/phpls/impact` 的一跳跨函数面（第八轮 G9 的 13 簇缺口归类）

日期：2026-12-19 · 触发：AB-PROTOCOL 第 18 条④ 要求 §7.1 双 ≥0.90，v2 尺实测
recall 0.8699 / precision 1.0000（hit 107/123，extra 0）· **本文只登记判定，不改代码、不动任何冻结件**。

## 0. 结论先行

round8-launch §7 记的 **13 簇"出口真漏"经逐行整函数复核，13/13 全部是 (B) 一跳跨函数，0 条 (A)、0 条 (C)**。
它们不是实现缺陷，而是 **v2 尺与 `spec-impact-exit.md` §9.1 的边界冲突**：§9.1 白纸黑字把
"`$where = <helper>($params)` 之后 `->where($where)` 这一整类"列为 non-goal（只计数不判定），
而 v2 尺按 R1 的"同模型生成、同模型消费"**例外地**把这 13 行留在了闭集里。
实测（抬样本帽取证后还原）：13/13 全部在 `openTotal=242` 内、reason 逐条为 `interprocedural`
——出口**看见了它们、并按契约刻意不判**。

**建议：走 (ii)——v3 把 13 行移回 openTotal（键侧裁定），第八轮不为一个 non-goal 类补实现。**

## 1. 分类表（13 行逐条，语料严格只读、整函数阅读）

全部行共用同一个形状：袋变量（`$orderParams`/字面数组）在本函数内带 `'status'` 字面键，
经 **`generateQueryParams` 一跳调用**变成消费变量（`$where`/`$orderWhere`），再由本函数 `->where($var)` 消费。
五处调用方 `use` 的均是 `Acme\Insurance\Model\Order`，callee 体在 **另一个文件**
`app/insurance/Model/Order.php:698`（链深一律＝1，无一在调用方文件内）。

| file:line | case | 证据行（call←键入袋←消费） | 说明 |
|---|---|---|---|
| app/insurance/Logic/AgencyBillLogic.php:713 | B | 708（`'status'=>` 入 $orderParams）←711（`generateQueryParams`）←713 | exportStandardCsv |
| app/insurance/Logic/AgencyBillLogic.php:750 | B | 743←746←750 | exportInsurantBills |
| app/insurance/Logic/AgencyBillLogic.php:812 | B | 807←810←812 | exportBillsDpSource |
| app/insurance/Logic/AgencyBillLogic.php:822 | B | 807←810←822 | 同上（$where 还实参透传给 hugeBillsExportDpSc:819） |
| app/insurance/Logic/AgencyBillLogic.php:825 | B | 807←810←825 | 同上 |
| app/insurance/Logic/AgencyBillLogic.php:1048 | B | 1044←1047←1048 | exportAdminManualBills |
| app/insurance/Logic/Report/ClaimReportLogic.php:65 | B | 42（`array_merge(…,['status'=>…])`）←51←65 | 消费前无同函数 status 写 |
| app/insurance/Logic/Report/ClaimReportLogic.php:158 | B | 136←139←158 | 156 只追加 salesman_dept，status 仍来自跳 |
| app/insurance/Logic/StatLogic.php:57 | B | 52（形参袋上 `$orderParams['status']=`）←54←57 | makePagingObj，$orderParams 本身是形参 |
| app/insurance/Logic/StatLogic.php:68 | B | 52←54←68 | 同上 |
| api/Controller/Platform/SettleBillController.php:215 | B | 208←214←215 | foreach 体内 |
| api/Controller/Platform/SettleBillController.php:218 | B | 208←214←218 | 同上 |
| shop/Controller/StatController.php:300 | B | 286←295←300 | 299 只追加 insurer_id |

**为何没有 (A)**：`internal/semantic/taint.go` 的 `FindColumnTaint` 明确覆盖并钉了回归锚——
direct 键写、`['status'=>…]` 字面数组、`array_merge` 两序、同函数单跳别名；且**明文拒收**
"跨调用返回值（`$where = $m->build(['status'=>1])`）"。同函数键写进**被消费变量**的形
（如 `$where['status']=…` 后 `->where($where)`）在 v1 尺上 recall=1.0000（85/85，含多条 inject 形）
——即"检测器本该找到却没找到"的 (A) 前提在这 13 行上不成立：键从未写进 `$where`，
写的是 `$orderParams`，中间隔着一次调用。反向锚已断言在回归里：fixture `impactmiss.php:170`
（`$o->where($w)` 来源不明 ⇒ **不得**成位点 + **必须**在 open 样本在场 + `OpenTotal>0`，
`TestImpactMissChainHeadLine` 三条成对钉死，AB-PROTOCOL 第 10 条口径）；
`impactcol.php:85-88` 另留了 `$this->buildWhere()` 同形靶。把 13 行收进闭集＝推翻 §9.1，不是修 bug。

另注：v2 尺 13 行的 `why` 写"$where 在本函数 N 行被赋 status"，N 实为 **$orderParams 的键写行**，
文案把袋变量混称成消费变量——这本身就是键侧按"同函数"误纳的痕迹。

## 2. 若硬走 (i)：一跳跨函数要做到哪一步

1. **事实面在哪**：词法层（`col_sites.go`）已看见 `$var = $h->generateQueryParams($bag)` 赋值行与
   `->where($var)` 消费行；缺的是 callee 事实：类名→文件映射（索引已有）、方法体解析、
   "参数键→返回值键"的存活判定。
2. **最难的一条不是跳，而是跳进去之后的形状**：`Order.php:698` 的 status 存活走的是
   718–723 行的**动态键 foreach 拷贝**（`$fileds` 字面白名单 + `$where[$v]=$pv`），
   725–727 还会把 status 改写成 `['in', …]`。通用一跳必须建模"白名单数组→foreach 动态键拷贝→return"，
   否则连这 13 行自己也修不绿——这一步已贴近 (C)，且不可移植到其他 helper。
3. **成本**：每个开放位点最多多解 1 个 callee；必须以 (file,method) 缓存 + 每查询 callee 数上限
   （建议 ≤32、callee 方法体 ≤800 行，超限放弃并保持 open——本周挂死/4KB 前科的教训）。
   全仓 `->generateQueryParams(` 调用点 **174** 处、同名方法定义 **55** 个（语义互不相同，
   如 `FinanceCommission.php:353` 直接原地改 `$where`）；按名白名单内联 = 用 0.49 精度的
   文件级归因换来的教训重演——实测句柄级才是把 precision 从 0.2157 抬到 0.49→≥0.9 的那道闸，
   一跳把 226 个 interprocedural 候选整体拉进判定面，每一条都要句柄+callee 双证据，
   否则 §7.1 的 precision 半边先崩。
4. **数字**（三档，尺 123 簇、hit 现值 107；其中 1 簇为幻影路径
   `app/insurance/Logic/SubsidyHandle.php:40`，语料无此文件，recall 封顶 122/123=0.9919）：
   - **(i) 实现一跳**（理想：13 簇全收、零新增 extra）：120/123 = **0.9757**，precision 视 extra 而定；
     一个幻影簇仍不可命中。代价＝一个完整能力切片＋回归面重构（`impactmiss.php:170` 负锚须翻案）。
   - **(ii) v3 把 13 行移回 open（键侧裁定）**：分母 123−13=110，hit 107 ⇒ recall **0.9727** ≥0.90、
     precision 1.0000 ⇒ **G9 数值即过，零代码改动**；若 v3 同批再修幻影（−1）则 107/109 = 0.9817；
     两条 R2 rowread（`Auser/OrderLogic.php:2066`、`OrderLogic.php:2420`）已由题面 D2 消歧，留键侧收敛。
   - **(iii) 不动**：107/123 = **0.8699**，G9 持续 FAIL，第八轮依第 18 条④不得发射。

## 3. 给用户的裁定问题

这 13 行坐在**刚冻结的 v2 尺闭集**里，而 §9.1 说出口**不该**判跨函数流。二者只能改一个：

- 改实现（(i)）：为一个 non-goal 类新增能力切片，且要动既有负锚、自担 precision 崩塌风险；
- 改尺（(ii)，**建议**）：v3 按 R1 自身的"静态不可证"理由把这 13 行剔到 `excluded[]`
  （R1 已剔跨模型 2 条，同模型 13 条的不可证性完全同源——不剔才是 R1 不自洽），
  `openTotal` 语义不变、AB-PROTOCOL 第 18 条③ 继续要求报数随结论。

若用户认为"同模型 generateQueryParams  ought to be 判"，那正确动作是给一跳**单独出题**
（独立金标 + 独立判据），而不是把答案塞进本轮尺倒逼实现——后者会让"闭集=本片刻意能判的"
这条契约（§3.4/§9.1）永久失去含义。

## 4. 本文不做的事

不改 `internal/**`；不动 v1/v2 冻结件（第 19 条①）；不新增 fixture（无 (A) 行可钉，
且跨过程负锚已有 `impactmiss.php:170`/`impactcol.php:85` 双钉）。取证用的临时抬帽编辑已还原
（`git status` tracked=0），取证产物留 `~/tmp/r8cls/impact-dbg.json`（242 条 open 全列，
interprocedural 226 / scalar-arg 16）。
