# Spec：第八轮轴设计（三候选轴 + 闸门 7/8'/9/10 实跑取证，2026-12-19）

> 性质：出卷与发射前置设计文档；本片零代码改动。工作目录 `~/tmp/r8axis/`（全部原始件在此，
> 引用数字均可用文末命令复算）。语料 `/example/corpora/legacy-cms`、`/example/corpora/pms-fork` 全程只读。
> 上游：宪章判例 A/C、AB-PROTOCOL 第 12/13/14/16/17⑤⑥⑦/18/19 条、`spec-round7-cost-axis.md §7`、
> `results/2026-12-18-round7-axis/inject-feasibility.md`、roadmap §19.6/§20。

## 0. 一句话

对错轴在**任何"文本可推"形状**上已被闸门 8' 三次实测判死（本轮新增第 4 例：`policy.status` 裸脚本
recall 0.9107）；第八轮唯一有动态范围预证据的是**新卷（差分口径）+ 高剂量 + impact 出口的 α′ 成本轴**（轴 I，推荐）。
轴 II（禅道 withLive）闸门 8' 通过但出卷体量不达标；轴 III（取舍/排序）是止损前的最后测面。

### 事故登记（判例 C 精神，先自曝）

执行 `testdata/agent/impact-posctl.sh` 复算正控时**覆盖了 `r8impact/freeze3` 的二进制**
（该脚本按设计 `go build`）。行为口径复核未变：正控复跑得 `recall=0.9412 / precision=0.8163`
与 roadmap §19.6 逐字一致；实际 md5 见 `~/tmp/r8axis/freeze3-md5-actual.txt`
（probe `c2902da1…` / server `0fe99722…`，构建自 23:2x 的并发工作树）。
⇒ **发射前必须按第 9 条重冻结**：`git worktree add --detach … HEAD` 干净检出构建、落 md5、跑数目录只留这一对（第 17 条⑦）。

## 1. 三轴对比

| | 轴 I（推荐）α′ 成本轴 v2 | 轴 II withLive 生效声明轴 | 轴 III 取舍/排序轴 |
|---|---|---|---|
| 语料/题族 | legacy-cms `order.status`（新卷重裁） | pms-fork `ext/model` 合并 | legacy-cms `order.status` 影响面 |
| 第七轮证伪后为何仍有动态范围 | 第七轮 FAIL 只测到"桥现状＋低剂量（真实查询 1/2/3 次）"；本轮出口已带 impact、剂量改硬闸（≥N=3 + 首触≤50% 回合）、判卷集换差分新卷 | β 复验证明"裸组按遍历/字典序选件会选错 `class/` 件"；答案由 loader 约定钉死而约定埋在框架深处 | 宪章第四条预留的"再被打穿就换取舍/排序"通道；集合成员判据消失，饱和定义不再适用 |
| 判据类型 | **代价**（同 recall 门槛下 credits 中位比） | 对错（定位型） | 取舍/排序（top-K + Kendall τ） |
| 需要桥的出口 | `$/phpls/impact`（主）+ `table`/`members` | `$/phpls/members {withLive}` | `impact`（只取位点清单，判级靠人） |
| 闸门 8' 实跑 | 朴素脚本 vs 新卷：**0.5049 / 0.2549**（双 ≤0.7；成本轴按第 14 条本就豁免）| 字典序脚本 vs 7 簇卷：**0 / 0**（通过）| 不适用（非集合判定），改为 rubric 可判性抽查 |
| 出卷硬闸 | 新卷 105 行、原始 grep 面 2,107 行 / 281,655 字节（≥800 ✓）| **FAIL：金标仅 7 簇、集中 2 模块（第 10 条精神 ≤1/3 不满足）** | 需先写排序打分器（新测量件，判例 C 未清账面） |
| 判 | **可发射**（前置：重冻结、emptyReason、出卷方重裁新卷） | 挂 reserve，等更多 ext 部署面复量 | 轴 I/II 双双饱和后的保底测面 |

被本轮闸门 8' 直接杀掉的形状（登记为判例 A 第 4 例）：
**新靶 `policy.status`**——独立建卷 56 行（`gold-r8-policy.json`，逐条人工读 ±15 行），
最强朴素裸脚本（`gate8bare.py`，发射 301 条）打分 **recall 0.9107 / precision 0.1789**
⇒ recall>0.7 按第 13 条对错轴作废；56<80 行按第 14 条成本闸也不达标 ⇒ **该卷不作第八轮题**，
转为 §5 出口回归件（它同时暴露 impact 出口对新靶只有 0.7679/0.5658 的覆盖缺口）。

## 2. 轴 I 详设（α′ 成本轴 v2）

### 2.1 题面（双臂逐字同版，仅"额外工具"段不同；无臂名，第 17 条③）

> 在 `/example/corpora/legacy-cms` 的一方代码（`app/`、`app/`、`Addons/`）里，
> 列出**表 `order` 的列 `status` 进入真正发往数据库的 SQL 的全部位点**：谓词（`where/whereIn/whereOr`）、
> 写入值（`save/update/setField/insert` 的数组或变量）、投影（`field('…status…')`）、原生 SQL 串（含子查询与 join）。
> 落点＝消费该句柄的动词行；列在同函数更早行进入被消费变量的，计入（注 `inject:<变量>@<行>`）。
> 消费**跨过程返回值**（如 `$w = $model->generateQueryParams($p)` 之后 `->where($w)`）属开集，不要列。
> 句柄必须绑定到 `order` 表宿主族：`$tableName='order'` 的类及其一方子类，经 `use`/`new X`/`D('…')` 逐文件解析。
> 输出契约：`[{file(仓库相对路径), line(1基), op(read|write)}]` 顶层数组，写 `<outdir>/<编号>.json`；
> 过程元数据写旁挂 `.meta.json`，不得混进答案数组。

（题面不含金标行数/读写数原值——第 16 条 E6；判别点示例不进共用口径段——第 7 条末款。）

### 2.2 金标构建（新建卷，不复用 α 冻结件）

1. **起点**＝`r8adj/gold-prime.json`（87+18 差分）**仅作线索集**；出卷方对全部 105 行 + 102 条 excluded
   **逐行重裁**：每条落点读函数体源码取证，`form`/`inject@行` 全部回写实测值。
2. **reason 书写新规**（本轮闸门 9 实跑的教训，§4.2）：`excluded[].reason` 必须精确到
   "变量名 + 本函数内进袋行号或'无该行'的行区间"，禁止"取决于入参/helper 返回值"这类模板句。
3. **分层人工抽检 ≥15 行贴原文**（literal / inject / rawsql / proj 四类各 ≥3，含 `Order.php:906/907` 簇）。
4. 金标答案无关声明 + `md5sum`；差分件继续留在 `results/`，**新卷重裁完成前不进 `golden/`**（第 19 条①②）。
5. **重冻结 D1 仍需用户裁定**——本片按 D2 双口径预设：主口径对新冻结卷，α 历史分数标注"与第八轮不可比"。

### 2.3 判据与阈值（发射前写死，跑后不改）

| 项 | 口径 |
|---|---|
| 前提条 | 六臂 recall 中位 ≥0.9（门槛对**新卷**读；第七轮实数据 bare 0.9417 / bridged 0.9515，可达） |
| 主判 | `bridged 中位 credits ≤ bare × 0.6` **AND** `bridged recall 中位 ≥ bare − 0.05` |
| 治疗剂量有效性 | 每臂**真实桥查询 ≥ N=3**（宿主类 3 个 ⇒ 每确认一宿主先查桥）；不足 N 的臂**不进成本比、只登记**（第 17 条⑥） |
| 时序有效性 | 首次真实桥查询须发生在 ≤50% assistant 回合处；超出记 `LATE`，与 `PATH_MISMATCH` 同进"仅合规臂"敏感性口径（第 17 条⑤） |
| 成本取数 | 交卷回调后 `costledger.py` 树口径（含 `<sessionId>/subagents/*.jsonl`）+ `--selftest`；jsonl 路径发射前预登记 `usage.tsv`（第 14 条③） |
| 无效 | 任一臂产物缺失 / rep<3 / 裸臂出现桥字样（`grep -l 'phpls|workspace/symbol|textDocument'`）⇒ 该轮作废 |
| 次指标 | tool_use、max(ctx_ratio)、墙钟、precision 分布——全报 min/max（第 5 条组内方差披露） |

### 2.4 双臂编排（发射清单）

1. **重冻结**：HEAD worktree 干净构建 `phpls-probe/phpls-server` 一对，落 `freeze4/` + md5；跑数目录只允许这一对；提示词内路径＝在场件（md5 断言脚本随发）。
2. **发射前置闸（顺序不可换）**：① `emptyReason` 改造落地过 `spec-empty-answer-reasons.md §3` A1–A8 + N1–N3 变异负控（闸门 10 本轮实测 FAIL，见 §4.4）；② 重冻结后复跑 `impact-posctl.sh` 双口径过线；③ 新卷重裁 + 闸门 9 矛盾率 ≤10%；④ 闸门 7 真实裸组预跑 1 会话（判据＝证据搬进上下文的实测，非 recall≤0.7——第 14 条豁免口径）。
3. **空记忆工作区**（新目录/无 MEMORY.md slug）；跑数期间冻结本仓记忆写入（第 17 条①实测MEMORY索引会实时注入在跑会话）；发射前把第八轮相关记忆行移出并 runlog 登记。
4. bare×3 + bridged×3 主控直发 `callbackMode=supervise`，物理目录隔离；`arm-prompt-diff.txt` 随档；交卷后跑 `bridge_exposure_scan.py --expect freeze4` 并存档 txt。
5. 每臂落盘答案原件 + meta + 金标 md5（第 8 条回评可复算）。

### 2.5 止损条款

- 轴 I 若在高剂量 + 新出口下仍 FAIL（比值>0.6）⇒ **不再开第三个成本变体**；转轴 III 一次性试排序题。
- 轴 III 若两组排序同质（τ 差不可测）⇒ 触发宪章第三条止损：agent 轴收敛为"够用的编辑器 parity"，
  转 roadmap §20.4 D3（工具可用性路线）+ P5 诊断回路，A/B 会话线整体停发。

## 3. 闸门 7 实跑（复用已付会话的重评口径）

`spec-round7-cost-axis.md §5②`：成本轴的闸门 7 判据是"证据量是否真被搬进上下文"，不是 ≤0.7。
第七轮三根裸臂已付成本，本轮把其答案原件对**新卷（差分口径 105 行）**重评：

```
for f in …/answers/T7-alpha-order-status_bare_{1,2,3}.json; do
  phpls-probe score -gold ~/tmp/r8adj/gold-prime.json -actual "$f" -tol 2 -kinds read,write -scope closed; done
bare_1 recall=0.7282 precision=0.8621 (returned 87)
bare_2 recall=0.9417 precision=0.8739 (returned 111)
bare_3 recall=0.9515 precision=0.9159 (returned 107)   ⇒ 中位 recall 0.9417 / precision 0.8739
```

结论：① 新卷把 α 卷"看不见"的差分行照样被真实裸组以 107–111 条发射吃下 ⇒ **对错轴对新卷同样饱和，
第八轮不得按对错发射**；② 前提条（可达 0.9）成立 ⇒ 成本判据生效。③ 正式发射前仍需 1 次新卷真实裸组预跑
（题面措辞不同了，旧会话答案不覆盖新题面的 prompt 有效性）——列在 §2.4 前置闸④。

## 4. 闸门 8'/9/10 实跑输出

### 4.1 闸门 8'（第 12/13 条口径）

- **轴 II**：`live_census.py` 普查 zentao 合并簇 **7 簇**（全部含 `class/` 或 `hook/` 同名陷阱件）；
  字典序裸脚本（`find+首中`）金标打分 `probe score -gold gold-r8-live.json -actual ans-bare-live.json -tol 2 -kinds definition`
  ⇒ **recall 0 / precision 0**（7 条首中全落 `ext/model/class/xuanxuan.class.php`，无一等于生效件）。通过——但卷本身作废（§1 表）。
- **被杀新靶 policy.status**：`python3 gate8bare.py` ⇒ emitted 301 / raw verb hits 1781；
  `probe score -gold gold-r8-policy.json -actual ans-gate8.json -tol 2 -kinds read,write -scope closed`
  ⇒ **recall 0.9107 / precision 0.1789**。recall>0.7 ⇒ 对错轴作废（第 13 条），**不用加密度/加跳数救**。
- **轴 I**（成本卷，第 14 条豁免满分判负，报双数）：朴素同方法追踪全量发射 219 条对差分卷
  `probe score -gold r8adj/gold-prime.json -actual r7invisible/answer-inject.json …`
  ⇒ **recall 0.5049 / precision 0.2549**（两条都 ≤0.7）；成本下界＝原始 grep 面 2,107 行 / 379 文件 / 281,655 字节（alphaspec goldStats，≥800 ✓）、金标 105 行（≥80 ✓）。

### 4.2 闸门 9（reason-vs-源码可核性，自查方法与结果）

方法：对每条声称"函数内无(有) status 赋值源"的 excluded，回读语料本函数窗口（函数头起、封顶 ±30 行），
机器判 `'status' =>` 是否存在；存在 ⇒ 矛盾。工具 `r8axis` 内联 python（本文 §4.2 命令形态：
`re.search(r"没有.*赋值源|无.*赋值|赋值源", reason)` + 函数窗 `'status'\s*=>` 扫描）。

- 对**差分卷 gold-prime.json**：87 条声称中 **24 条矛盾（23.3% ＞ 10% 阈值）⇒ 该卷现状不得发射**，
  必须先按 §2.2 第 2 条重写 reason（多数是"变量确实有进袋行、但被排除的是另一个变量/另一张表"的模板句糊弄）。
- 对**本轮新裁 gold-r8-policy.json**（7 条 excluded 全部按"变量名+行号"书写）：矛盾 **0 条** ⇒ 口径示范有效。
- 该检查固化建议：并进 `sheetcheck.py` E 组（AB-PROTOCOL 第 19 条⑥已有待办，此处补实测阈值 10% 与窗口口径）。

### 4.3 出口级正控（发射前置闸②复算）

`bash testdata/agent/impact-posctl.sh` ⇒ `recall 0.9412 / precision 0.8163`（冻结口径，封顶根因已登记判例 C⑦）；
差分口径既有档 0.9515 / 1.000。出口对**新靶** `impact {table:"policy",column:"status"}`：
76 sites、openTotal 93、scanned 148、hostResolved 2 ⇒ 对新卷 **0.7679 / 0.5658**——缺口见 §5。

### 4.4 闸门 10（坏输入静默面）

`phpls-probe query --file req-bad.json`（A1 空 table / A2 未知表 / A4 impact 缺参 / A5 未知列 / A6 未知 host / A7 未知键）
⇒ **6/6 例 `total=0` 均无 `emptyReason` 键**（仅 A7 有 `warn:"unknown-keys:[colunm]"`）；
`grep -rn emptyReason internal/ cmd/`＝0 命中 ⇒ **`docs/spec-empty-answer-reasons.md` 未落地，闸门 10 FAIL**，
列为第八轮发射前置（§2.4 前置闸①）。原始件 `r8axis/bad-input-raw.json`。

## 5. policy 卷转出口回归件（实测 miss 四类）

impact 对 `gold-r8-policy.json` 的 13 条 missing 归为四类，建议逐类进 `cases.json`/回归：
① `new \Acme\Insurance\Model\Policy` FQN 直构（`Cli/OrderController.php:368→378`）；
② 原生 SQL 子查询 `from policy … status`（`Auser/Order.php:918`、`Model/Order.php:1033`）；
③ 动词行与列字面量跨行距 >窗口（`Cli/OrderController.php:49/50`、`PolicyLogic.php:678` 类）；
④ `field('id')->where([...])` 链首行判定（`ClaimReportLogic.php:572` 类）。
（`inject-feasibility.md §3` 的"句柄级表绑定"结论在新靶上再次成立。）

## 6. 如果这三条轴也饱和，说明什么

- 轴 I 饱和（高剂量仍不省）⇒ 说明"把遍历搬到进程外"在**单查询就能 grep 出来的形状**上没有成本优势，
  桥的价值主张收缩为 §4.3 出口正控所证的**判卷完备面**（跨表 binding + openTotal 边界），
  而不是"替 agent 省 token"——终局 KPI 改写为**误改率/漏改率**型（dogfood 化，见下）。
- 轴 II 饱和（裸组读 loader 后全对）⇒ 判例 A 吞掉最后一个"约定深处"族；框架规则层（P6）按产品价值而非 A/B 价值排期。
- 轴 III 饱和（人 rubric 排序两组无差）⇒ **A/B 会话测法整体退役**（宪章第三条止损正式触发）。替代度量：
  ① **dogfood 可测化**：在真实工单（如禅道 ext 定制、legacy-cms 列改造）里记录"改动引发回归缺陷数/误改处数"
  与"带桥 vs 裸 grep"的相关性——成本一次性摊在真实任务上，不再造题；
  ② **漏改注入负控**：故意改列语义，测两臂提交的补丁是否拦截全部位点（判据＝拦截率，连续量）；
  ③ 全线转出口质量指标（posctl 双口径 + 闸门 10 reason 完备率 + `openTotal` 对账率），停止人桥轴烧会话。
  三条都写不进"桥让 agent 读懂胖 PHP"的强主张——那就是止损条款该说的话。

## 7. 我没能证明什么

- 新卷 105 行的**独立重裁尚未完成**（§2.2），24 条 reason 矛盾必须在出卷棒里清账；本片数字全部是对
  **中间态差分卷**的测量。
- 闸门 7 的真实裸组**新题面预跑**未跑（复用旧会话重评只覆盖判卷口径维度，不覆盖新题面措辞的有效性）。
- 轴 I 的"高剂量下省成本"仍是外推（第七轮单臂最好值 0.465 过线但第 7 条禁止引用）；动态范围存在性以发射实跑为准。
- 冻结件污染事件（§0）说明"正控脚本"与"冻结纪律"存在冲突，需要主控给 posctl 加 `--no-build` 变体。

## 8. 复算命令索引

```
python3 ~/tmp/r8axis/live_census.py; probe score -gold gold-r8-live.json -actual ans-bare-live.json -tol 2 -kinds definition
python3 ~/tmp/r8axis/gate8bare.py; probe score -gold gold-r8-policy.json -actual ans-gate8.json -tol 2 -kinds read,write -scope closed
probe score -gold ~/tmp/r8adj/gold-prime.json -actual ~/tmp/r7invisible/answer-inject.json -tol 2 -kinds read,write -scope closed
for f in …answers/T7-alpha-order-status_bare_*.json; do probe score -gold r8adj/gold-prime.json -actual $f …; done
bash testdata/agent/impact-posctl.sh          # 注意会重建 freeze3，见 §0
probe query --root …/legacy-cms --file ~/tmp/r8axis/req-impact-policy.json   # 新靶出口体检
probe query --root …/legacy-cms --file ~/tmp/r8axis/req-bad.json            # 闸门10
```

### 闸门 10 复测（23:3x 主控，emptyReason 落地后）

棒当时量到的是 **6/6 坏输入静默空答、`grep emptyReason` 命中 0** ⇒ 判 FAIL 并列前置条件①。
该改造已落地（`89f9b19`），我用自己的构建件在 legacy-cms 复跑同一批坏输入：

| 输入 | 空答归因 |
|---|---|
| `table {table:""}` | `empty-param` |
| `table {column:"get.status"}`（顶层键写错） | `unknown-keys:[column]` |
| `table {table:"zz_no_such_table"}` | `target-not-resolved` |
| `members {host 查无此类}` | `target-not-resolved` |
| `members {}` | **无键**——它根本不是空答（`total=86907`），有结果不许出现该键 |
| `impact {table:"zz_no_such_table"}` | `target-not-resolved` |

⇒ 前置条件①**已满足**（5 例空答全部带归因，第 6 例按规则正确沉默）。
本文件其余结论按棒当时口径保留，未复跑。
