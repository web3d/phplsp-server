# phpls 调度手册：真实任务里的提示词写法与思考链

- 场景：在 ThinkPHP 老仓 `/example/corpora/legacy-cms` 上，用 phpls 桥分析"理赔工单"功能的设计与完成情况
- 二进制：`~/tmp/r8launch/fz-33baf76`（probe md5 `78e3b7b8…` / server `3aef134c…`，src_commit `33baf76`）
- 取证留档：`testdata/agent/results/2026-12-19-round8/dogfood-workorder.md`
- 目的：**不是记功能结论，而是把"怎么问桥、怎么读答案、哪里会想错"固化成可复用流程**

---

## 1. 三个出口的分工（为什么是这个顺序）

| 顺序 | 出口 | 回答的问题 | 为什么必须在前/在后 |
|---|---|---|---|
| 1 | `$/phpls/table` | 这张表的宿主类是谁、家族多大 | 家族规模决定后面 `impact` 的可信度。异常大＝归属通道出错或该表被过度继承（本项目真出过 `declaredBy` 从 1 涨到 329 的事故） |
| 2 | `$/phpls/impact` | 某个**列**在哪些行进入 SQL | 必须知道表名与真实列名才能问；问"这个模块干了什么"是无效提问 |
| 3 | `$/phpls/members` | 宿主类的 API 面（自有 vs 继承） | 用来估复杂度，不用来找实现——它会把框架继承来的链式方法一起给出 |

grep 只做桥答不了的三类：**存在性**（有没有 DDL / 菜单 / 权限节点）、**调用点**（这个函数谁在用）、**意图**（注释、TODO、禅道号）。
一句话：**桥管结构事实，grep 管存在性与意图**。

---

## 2. 本次实际发出的提示词（逐字）

```json
{"id":"tbl","         "method":"$/phpls/table","   "query":"{\"table\":\"work_order\",\"withFamily\":true,\"limit\":20}"}
{"id":"imp_status","  "method":"$/phpls/impact","  "query":"{\"table\":\"work_order\",\"column\":\"status\",\"limit\":120,\"withHost\":true}"}
{"id":"imp_type","    "method":"$/phpls/impact","  "query":"{\"table\":\"work_order\",\"column\":\"type\",\"limit\":60,\"withHost\":true}"}
{"id":"imp_handler"," "method":"$/phpls/impact","  "query":"{\"table\":\"work_order\",\"column\":\"handler_uid\",\"limit\":60,\"withHost\":true}"}
{"id":"methods","     "method":"$/phpls/members"," "query":"{\"host\":\"Acme\\\\Insurance\\\\Model\\\\WorkOrder\",\"kind\":\"method\",\"limit\":40}"}
```

每个参数的决定理由：

1. **`withHost:true` 必开**。默认省掉 `host`/`func`；而"这段状态写入发生在哪个方法里"才是分析对象。
   省几十字节换来一整轮 grep 定位，是亏的。
2. **`limit` 给足，但一定同时读 `total` 与 `truncated`**。默认 `symbolResultCap=200`，
   `total > limit` 说明被截，此时任何"只有 N 处"的结论作废，调大重问。
3. **`host` 用完全限定名，且反斜杠写成 `\\\\`**（JSON 两层转义）。
   单反斜杠会让 `query` 字段解析失败——而这个失败在各出口形态不一致：`impact` 的 host 查不到是**显式报错**，
   `members` 的 host 查不到是**静默空答**。短名（`WorkOrder`）在有多个命名空间同名类时会静默串味。
4. **列名用库里的小写原文**（`handler_uid` 而非 `handlerUid`）。
   `impact` 刻意**不做驼峰/下划线归一**（避免与 ThinkPHP `parse_name` 链混叠）。
   代价是：**必须先读表声明拿真实列名**，否则拿到空结果会误判为"没有相关代码"。
5. **入参只走 `query` 字段的裸 JSON**，不许写成顶层键——探针会静默丢弃未知键，
   回一个 200 式的空答（现在有 `warn:"unknown-keys:[…]"` 兜着，但别指望每次都看见）。

---

## 3. 读结果的五个字段（本节是这份文档的全部意义）

**`total=0` 不等于"没有"。** 每次拿到空值或小数字，按这个表逐字段读：

| 字段 | 它在回答什么 | 不读会犯的错 |
|---|---|---|
| `emptyReason` | 空是哪种空：`no-match`（真没有）/ `empty-param`（参数缺）/ `unknown-keys:[…]`（命令写错）/ `target-not-resolved`（靶解析不出）/ `scan-capped`（扫到上限整次放弃）/ `open-only`（有候选但本片不判） | 把"参数写错""能力边界外"一律读成"这仓里没有" |
| `openTotal` | 被刻意排除的跨过程候选数 | 把闭集当全仓影响面 |
| `scanned` / `candidatesTotal` / `candidatesUnscanned` | 是不是被扫描上限截了 | 大仓上把截断当穷尽 |
| `truncated` / `returned` vs `total` | 结果是否完整给出 | 用截断后的条数算覆盖率 |
| `basis`（`anchor`/`family`/`fail-open`） | 这条位点是字面闭合、继承还原，还是句柄猜的 | 把 `fail-open` 当确定事实写进结论 |

本次的真实收益案例：

```
impact {table:"work_order", column:"type"} → total=0  openTotal=9  emptyReason=open-only
```

只看 `total` 会得出"没人按工单类型过滤"——**错**；正解是"有 9 处按类型过滤，
但列名来路跨函数，本出口不判"。这是 `emptyReason` 上线后第一次在真实任务里挡住误读。

---

## 4. 完整思考链，包括走错的两步

**① 先确认"人"而不是先确认"代码"。**
`git log --author=lzz` 拿到的是保单下载/批量导入，与理赔工单无关。我当时倾向认为"用户记错作者"——错。
`git log --format='%an'` 显示 `刘泽中 7468 / lzz 4126` 并列，查邮箱同为 `someone@example.com` ⇒ 同一人两个身份。
**教训：作者名不是主键，先做身份归并再谈范围。**

**② 用禅道号收敛功能边界，但要反向用。**
搜提交信息含"工单"→ 只 5 个提交，全挂 `task#0000`；再按 `task#0000` 聚合 → 1,415 个提交、跨 15 个月。
说明 **task 号当边界太粗**，得反过来用功能关键字切出那 5 个提交（2026-11-30 → 12-02）。
这一步决定了后续所有分析的样本集。

**③ 先读表声明，不先读控制器。**
`sed Model/Base/WorkOrder.php`（57 行）拿到表名 `work_order`、5 状态、3 类型、7 日志动作。
理由：列名与枚举值是**后续提问的输入**。先读控制器我会用错列名（比如猜 `state`），
桥返回空，而那个空**看起来像"没有状态流转代码"**——这是最坏的一种错误，它长得像结论。

**④ 桥与 grep 双向核对（本次最有价值的一招）。**

- 桥给 `status` 6 个位点 → `grep -c STATUS_` 两个控制器都有命中 ⇒ 验证桥没漏；
- 桥给 `handler_uid write literal @Admin:162` → 读 `assignHandler()` 上下文确认是落库不是日志；
- 反过来 grep 先发现 `Admin:254-267` 有一张自己的转移表 → 追问"`canTransition` 有人用吗" →
  `grep -rn canTransition` 得**全仓仅 Home:226 一处调用**。
  这个结论桥给不了（它答"列进没进 SQL"，不答"函数有没有被调用"），却是状态机风险的核心证据。

**⑤ 对"没有"做二分：是真缺，还是这仓本来没这惯例。**
报"没有建表脚本"之前先数 `find -name "*.sql"` = 66。若全仓本就 0 个 sql，那"缺 work_order.sql"就不是缺陷。
同理 `grep -c area_id` 得到 Home 0 / Admin 0 / Model 13，才敢说"写侧不填、读侧在过滤"。
**单看一个文件里的 0 是没有意义的。**

**⑥ 区分"缺陷"与"已知的未完成"。**
`tenant_id` 我本来要报成 bug，读到 `Model:355-357` 的注释才发现开发者自述"目前全是 0，还没做多租户隔离，
`initDept` 会塞 `tenant_id=1` 把数据全过滤掉，所以只在显式选了非 1 时才加过滤"。
于是正确表述是"隔离未实现且用注释绕过"（排期问题），而不是"隔离有 bug"（事故）。
**读注释很便宜，但要在下结论之前读，不是之后。**

**⑦ 一次纯操作失误。**
`probe ... | python3 - <<'PY'` —— heredoc 与管道抢同一个 stdin，python 把 JSON 当脚本读，直接 `NameError: false`。
改成"先落文件，再用脚本文件解析"。这与之前记过的 `sudo -S` 与 heredoc 争 stdin 是同一族：**管道 + heredoc 一律禁止**。

---

## 5. 复用配方（下次照抄）

```
0. stats：先看索引规模、srcBytes、内存 —— 决定后面要不要担心扫描上限
1. 身份归并：git log 的作者分布 + 邮箱，再谈"某人做了什么"
2. 边界收敛：功能关键字切提交集，再验证禅道号是否过粗
3. 读表声明（Model/Base）：拿到表名 + 全部列名 + 枚举常量
4. table(withFamily)：确认宿主家族规模；异常大就先怀疑桥
5. impact(核心列 × N, withHost=true)：每列一次；逐个读五个字段
6. members(kind=method)：估 API 面，区分自有与继承
7. grep 补三类：调用点 / 存在性 / 意图（注释、TODO）
8. 每个"没有"的结论，先证明"别处有"
9. 结论排序时把"名不副实"单独提一档（字段表里没有 = 最硬的缺失证据）
```

第 0 步是这次**该做而没做**的：legacy-cms 只有 248 个候选、没触顶，侥幸无影响；
在 2 万文件的仓上直接跑，`candidatesUnscanned` 非零就会让"没找到"变成假结论。

---

## 6. 成本与边界

- 本次：桥查询 2 批共 6 条，grep/sed 约 10 次，墙钟约 4 分钟（不含写报告）。
- 桥的**不适用区**（这些必须走 grep/读代码，别去问桥）：
  1. 调用关系（谁用了这个函数）——`references` 能答一部分，但"某个校验函数是否真的被调"要看调用点；
  2. 存在性判断（DDL、菜单注册、权限节点、前端路由）；
  3. 语义/意图（注释、禅道描述、为什么这么设计）；
  4. 跨函数数据流——`impact` 明确只计数（`openTotal`），**别把它的闭集当全仓影响面**。
- 桥的**增值区**：
  1. 注入型列位点（`form=inject:<var>@<行>`）——行内看不见列名，grep 结构上抓不到；
  2. 表归属与继承家族（`$tableName` 在父类、`D()/M()` 归一化）；
  3. 一次调用给出全仓分布，替代 N 次全仓 grep 的人工汇总。

---

## 7. 反模式清单（每一条都对应本项目踩过的真实事故）

| 反模式 | 后果 |
|---|---|
| 只看 `total` 不看 `emptyReason` | 把"参数写错/能力边界外"读成"代码里没有" |
| 用短名当 `host` | 多命名空间同名类静默串味 |
| 单反斜杠写命名空间 | JSON 解析失败或静默空答，形态因出口而异 |
| 拿默认列名（驼峰）去问 | `impact` 不做归一，返回空被误读 |
| 不读 `truncated` / `candidatesUnscanned` | 把截断结果当穷尽结果算覆盖率 |
| 复用固定名字的冻结二进制 | 被别的会话原地重建，整批取证失去可比性（本轮实测发生过） |
| 管道 + heredoc | stdin 被抢，脚本读到数据，报错信息还很像数据格式问题 |
| 报告"缺失"前不验证惯例存在 | 误报，且误报会污染后续结论的可信度 |
