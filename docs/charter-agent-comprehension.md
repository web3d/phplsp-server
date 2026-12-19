# phpls-go 宪章：让 coding agent 读懂胖 PHP

> 性质：本文件是项目的**定位文档（宪章）**，只回答"为什么做、做成什么样算成、边界在哪、哪些规矩不可破"。
> 执行细节一律以 spec / AB-PROTOCOL / roadmap 为准，本文件引用它们而不复述它们。
> 定稿：2026-12-18（初稿，待用户审定）｜ 起草口径来源见文末索引，全部为已入库文档与实测记录，不引记忆传闻。

---

## 第一条 · 初衷

用户于 2026-12-17 明确终局目标（原话记录）：

> 「让 coding agent 工具能大幅提升对胖 PHP 项目的代码理解能力，达到跟 Java 接近的程度。」

由此确立三条反直觉判断，作为立项根基（当日取证、用户接受）：

1. **NB parity 本身就是 agent 可用性的天花板，不是阶梯。** NetBeans 基线侧原文自证 `references` 是刻意过报（一个参数名答出 69 文件 200 处；[PhpLspServer.java:2572-2580](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L2572-L2580)）。对人眼无害，对按 token 付费、照结果改代码的 agent 是误改率来源。**继续对齐 NB 会把缺陷一起对齐过来**——本项目与 NB 有一处有意的分叉（成员位点 references 类型过滤，见 [roadmap §14 ADR](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md)）。
2. **agent 读 Java 强，主要不靠语言服务器。** 四条真因里唯一纯工具可拿回的是"编译回路的红绿信号"——所以**静态诊断回路（改完 5 秒内出 machine-readable 红绿）是全线最高价值项**，而它不在任何 parity 清单里。jdtls 的贡献可就地证伪：agent 手上的工具就是 grep/read，根本没有 jdtls。
3. **PHP 有对 agent 的结构性优势：不需要 classpath/build 就能索引任意 checkout。** jdtls 要求项目先能编译，老 Java 项目常卡死于此。这句定位比"对齐 NB"更有说服力，宪章予以明文确认。

另有一条语料级前提（[roadmap §2](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md) 实测）："PHP 太动态没法静态分析"是伪障碍——ThinkPHP 一方代码里真正断链的派发魔术 ≈ 244 处 / 82k 行 ≈ 3 处每千行，**是一个可封顶的封闭集**；真动态残留在千分之几量级。**可解析面远大于不可解析面。**

## 第二条 · 定位

**phpls-go 是"给 coding agent 用的 PHP 代码理解后端"，编辑器语言服务只是它的第一个宿主，不是评判它的尺子。**

"接近 Java"拆成四维后才可考核，且必须分账（[roadmap §4](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md)）：

| 维度 | 归属 | 判定 |
|---|---|---|
| 导航 / 影响面 / 仓库地图 | 吃 phpls-go 索引 | 可接近乃至**超过** Java 体感（结构性优势③） |
| 框架魔术边（D/M/A、control→model） | 吃规则层 | 封闭集，可补（P6，规则表必须实测枚举） |
| 改后红绿信号 | 需新物种（静态诊断回路） | 全线最高价值（P5） |
| "为什么这么写"、训练分布差异 | **不吃 LSP** | 不得记账在本路线头上 |

目标态架构是**一份索引，三条出口**，绝不允许分裂真相源（[roadmap §6](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md)）：

```mermaid
graph TD
  subgraph 内核
    IDX["index.Workspace 倒排+FileIndex+落盘缓存"]
    SEM["semantic 类型/链式/接收者推断"]
    RULES["框架规则层（ThinkPHP/ZenTao 边补全）"]
    RULES -.注入边.-> IDX
  end
  IDX --> E1["出口① stdio LSP（编辑器人用，parity=手段）"]
  IDX --> E2["出口② Agent 桥（批量/结构化/省 token + $/phpls/* 扩展出口）"]
  IDX --> E3["出口③ 静态分析 CLI（machine-readable 红绿信号）"]
  E2 --> AG["coding agent"]
  E3 --> CI["CI / agent 自检"]
```

协议立场：标准 LSP 没有的入口/出口字段，**只要不破坏协议就可以为 agent 扩展**（用户 2026-12-18 拍板；落地形如 `$/phpls/members`、`$/phpls/table`、`Location._phpls.basis`，读不懂的客户端等于没带，见 [spec-agent-protocol-extensions.md](file://~/Go/phpls-go/docs/spec-agent-protocol-extensions.md)）。

## 第三条 · KPI 与成功判据

**旧 KPI（cases.json 通过数 / NB 对齐度）降级为守门指标**：只许涨不许退（现行钉值见第七条现状快照，
增长链 167→179→…→216→222 逐笔留档；本文不复述数字，避免快照过期后自相矛盾）。唯一 xfail（对齐 NB 的未闭合 `#[`）**即规格，不是失败，不得"修好"**。

**新 KPI：同一真实任务下，带工具 vs 裸 grep 的 agent 差值。** 测法经历一次宪法级换轴：

```
对错轴（第 1–6 轮）              成本轴（第 7 轮起，现行）
两组 recall/precision 差值   →   同一 recall 门槛下的 credits / tool_use / 墙钟 差值
已被证明无动态范围（第四条判例A）    连续量，不饱和；判据发射前写死（bridged 中位 credits ≤ 裸组 ×0.6）
```

理由（[spec-round7-cost-axis.md](file://~/Go/phpls-go/docs/spec-round7-cost-axis.md)）：对错是 0/1 阈值量，两组触顶即零信息；成本是连续量，且"读懂的成本"本身就是终局目标的可读形态——裸组能把确定路径算出来（闸门 8 已证），但代价随规模线性增长，桥的卖点正是把这段遍历搬到进程外。

止损条款仍然有效并可触发：若成本轴亦无判别力，项目收敛为"够用的编辑器 parity"，停止 agent 方向投入——**这一条写入宪章，意味着 agent 轴不是信仰，是可证伪假设。**（历史：第三轮判负后用户裁定"坚持 agent 方向，把需要的特性加上来"，属**授权续命**而非修改判据；判据本身不得事后放宽。）

## 第四条 · 判例（负结即资产，禁止重复踩）

**判例 A —— 定位型正确率轴全线作废（2026-12-18，三卷两法硬负结）。**

| 卷 | 设计硬度 | 真实裸组 / 脚本 |
|---|---|---|
| T7-sheet12 | 每题同名候选 4–6 个 | 真实裸组 1.0/1.0，19 调用 |
| reserve v2 | 同名候选 27 + 同签名孪生 + 壳类陷阱 + 47 位点 | 真实裸组 1.0/1.0，extra=0 |
| TD-magic12（魔术注入） | 注入类不在 extends 链上；合成基线 A/B/C 全 0.0 | 闸门 8 脚本 1.0/1.0，46/46 逐行精确 |

机制：裸组不是"grep 一个词挑一个候选"——它批量抽 `namespace`/`use`/`class X extends Y`，在上下文里**重实现一遍被测索引**。判据从此不是"grep 能不能分辨"，而是 **"答案能否由一次确定性脚本从仓库文本推出"**；能推出 ⇒ 对会写脚本的 agent 恒饱和，与密度、链深、"链是否在文本里"无关。

**判例 B —— 合成 A/B/C 基线是反保守指标，废弃为放行判据。** 同一张 axisD 卷上"三档全 0"与"脚本满分"同时成立 ⇒ 用它筛卷必然放行饱和卷（[AB-PROTOCOL 第 13 条](file://~/Go/phpls-go/testdata/agent/AB-PROTOCOL.md)，仅留作陷阱说明文档）。

**判例 C —— 测量工具与判卷集七度静默失效，"报数字前先修测量工具"升为铁律。** 案例簿：① wire harness 全绿掩盖 didOpen 读错嵌套层；② 金标自身漏收 23 个真落点，把漏收记成答题方误报；③ 打分器 1-1 贪心把正确答案压到 recall 0.297（[spec-ab-gold-collapse.md](file://~/Go/phpls-go/docs/spec-ab-gold-collapse.md)）；④ server 崩溃被计数脚本当成"hover 为空"，`null=37.5%` 真值 8.3%；⑤ **成本账本只读父 transcript，漏掉 `<sessionId>/subagents/*.jsonl`**——第七轮六臂里五臂派了子会话，bare rep1 被记成 6.48 credits / 23 调用（真值 40.06 / 127，漏 5–8 倍），而成本轴正是拿这个数比（修法与断言见 [roadmap §19.4](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md)：`costledger.py` 切树口径 + `--selftest` 双档）。凡"断言某键不存在"必须自带"响应非空"前提（同类假绿已踩三次）；凡**跨会话聚合**必须先在已知样本上证明合计口径闭合。**⑦ 判卷集自身出错，且是第 ② 例的第二次复发**——`gold-alpha.json` 冻结后又被逐行源码复核出 **18 条真位点被误挡**（6 条 `excluded[].reason` 与源码直接矛盾：理由写着"本函数内无 status 赋值源"，而 `$orderWhere = [ … 'status' => Order::STATUS_OUT_UNDERWRITED … ]` 就写在同函数上 3~6 行；另 12 条 locations/excluded 全无记录＝整漏）。后果：出口把实现侧四类误报全修完后，冻结口径的 precision **封顶 0.8163**，再压只能靠"故意看不见真位点"。⇒ 新不变量：**`excluded[].reason` 必须与源码可核**（机器可查，已登记给 sheetcheck E 组）；金标有错时**登记差分件双口径报数，不改本体**（`testdata/agent/results/2026-12-18-round7-axis/gold-differential-r8.md`）。
**⑥ 取数时机早于事件完成，把中途快照当终值**——第七轮同一件事栽两处：成本行在 bridged rep2 交卷前 13 秒抓（记 116 调用 / 37.3240 credits，终值 119 / 38.7570）；合规扫描早 2 分钟，把 rep1 判成「一次桥都没调」的 SUSPECT（交卷后复扫实为 1 次真实查询，且执行的是已作废的 v1 二进制）。⇒ 凡在跑数会话未收尾时抓的数必须标注快照时刻，交卷后重取；本例中位未被推动纯属 rep2 恰在四分位（[AB-PROTOCOL 第 17 条⑤](file://~/Go/phpls-go/testdata/agent/AB-PROTOCOL.md)）。

**由此固化的两道前置闸**（成本从低到高排序，不许跳级）：

- **闸门 7（真裸组预跑）**：冻结金标前跑 1 次裸组，`bare recall ≤ 0.7 或 precision ≤ 0.7` 才允许投 6 会话成本。第五轮 13.24M token 买"六份答案五份相同"的教训换来自检。
- **闸门 8（脚本预跑闸）**：出卷方必须实际写出并跑完"裸组最可能写的那条脚本"，recall 和 precision **都 ≤0.7** 才放行；脚本写不出 = 通过；近满分 = 该轴作废，**不许用"再加密度/再加跳数"糊**（AB-PROTOCOL 第 12 条；α 规模轴按第 14 条豁免满分判负、改成本闸）。

还活着的候选轴只剩两类 + 一个换测法：① 候选面 ≫ 上下文容量的**规模/完备面轴**；② **文本无确定路径轴**（运行期拼表名、`$this->$m()`、字符串回调、依赖 DB 值）；③ 若再被打穿，换**取舍型/排序型**题或直接落止损条款。

## 第五条 · 不变量（任何阶段、任何改动都适用）

1. **单一真相源**：三条出口共用一份索引；出口可以加，索引语义不许分叉。
2. **私有性**：仓库必须 PRIVATE（corpus 含 4 个真实禅道文件）；CI/fixture 一律脱敏；push 前核 visibility、扫凭据。
3. **spec 先行**：所有代码改动先出 spec，一行改动也不例外；判据/协议变更同样先落文档再生效。
4. **红-绿-负控**：先落红再落实现；撤掉修复必须转红，永真断言推倒重写；负控跑完才算交卷，棒的交卷报告主控**逐条独立复验、不采信自报**（平台数 > 自报数，账本以 jsonl 为准）。
5. **量级结论先修口径**：任何计数/百分比先声明工具与口径（grep 行还是 token、误报方向、覆盖范围），已知口径 bug 留档不抹。
6. **金标独立性**：金标绝不允许来自被测桥的输出；金标必须答案无关（入口独立全扫）。
7. **判据预登记**：开跑前写死、跑后不改阈值不换金标不加 rep；"两组中位数相同"只能判 `no measurable difference`。
8. **A/B 答题会话主控直发**，提示词逐字入库、双臂只差"额外工具"段、物理目录隔离；对照二进制走 `git worktree --detach` 干净检出构建。
9. **fail-fast 不静默容错**：宁可显式降级计数（`budgetSkipped`、`typedRefQueries` 可见账）并如实汇报，不做掩盖缺陷的降级。
10. **提交纪律**：按产出逐笔拆分 commit、用户点名才 push；测试与实现分开提交（红→绿可二分定位），文档单独提交。
11. **xfail 即规格**：已知边界先入册并写明恢复条件，让"知道但没修"成为可追踪的账。

## 第六条 · 范围边界

**明确不做**（[roadmap §9](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md)）：自研 formatter（接外部 php-cs-fixer 或不做）、`semanticTokens/range`（Go 已是 NB 超集）、`declaration`（与 definition 重合）、codeLens/inlayHint 的**显示层**（底层推断随 P5 交付）、把 cases.json 数当终点 KPI 汇报。

**判定轴已重估**（[roadmap §11](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md)）：凡"数据"被 agent 消费的进主线（`callHierarchy`/`typeHierarchy` 升档必做、`didChangeWatchedFiles` 对 agent 是正确性、一方/三方**仓库地图**性价比高于更准的 hover、P5 静态诊断回路价值最高）；只有"显示层"被消费的留 v2。一句话尺子：**agent 会不会消费这个出口 × 消费一次的成本。**

## 第七条 · 现状快照与修订程序

截至 2026-12-18 20:5x：**守门指标现行钉值 `REGRESSION pass=221 fail=0 xfail=1 total=222` /
`WIRE asserted=219 skipped=3` / `SCAN 12/12`（含 SCAN WIRE、SCAN WARM WIRE 各 12）/ `phpls-server selftest ok`**
（增长与合流明细见 [roadmap §19.2](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md)）。
β（文本无确定路径轴）判负并已两处更正（遍历序运气、loader 规则不完整——`hook/` 参与合并、
`class/` 走 `loadExtension` 二跳、类名四级回退）；α 成本轴六臂已直发并**全部交卷**（bare×3 + bridged×3）。
**α 成本轴终判＝FAIL**：bare 中位 credits 83.3240 / bridged 中位 75.7888 ⇒ 比 **0.9096** ＞ 预登记胜判线 0.6；剔除 rep1（LATE + 跑错二进制）后的仅合规两臂中位 68.5329 ⇒ 比 0.8224，同样 FAIL；前提条 recall 双臂 0.9294 / 0.9059 均达标。**但本轮测的是「低剂量带桥」**——三臂真实桥查询只有 1 / 2 / 3 次（对手是 116–475 次总调用），rep1 更到 89% 回合才回头找桥、94% 才发出唯一一次真实查询 ⇒ 判负只否证「有出口但答题方不用」，**不否证 `$/phpls/impact` 出口本身**（冻结件 v2 与偏差登记见 roadmap §19.3，实测数与口径见 §19.4/§19.6）；
探针 `workspace/symbol` 出口已修（丢 kind / basename 塌缩）并五连变异钉住；
T1 整行写普查复验全绿、**处置为不补录冻结金标**（§19.5）。
工作树仍有未提交改动，等用户点名归档。

**修订程序**：本宪章第一、二、三条（初衷/定位/KPI）的变更须用户裁定，并同步登记 ADR；第四、五条（判例与不变量）只增不删，删除须引用新负结证据；具体测量条文以 [testdata/agent/AB-PROTOCOL.md](file://~/Go/phpls-go/testdata/agent/AB-PROTOCOL.md) 为唯一现行版，本文件与其冲突时以 AB-PROTOCOL 为准并回修本文件。

---

## 引用索引

| 文档 | 角色 |
|---|---|
| [spec-agent-comprehension-roadmap.md](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md) | 母计划：四维目标、P1–P8、§12–§18 历轮记录 |
| [AB-PROTOCOL.md](file://~/Go/phpls-go/testdata/agent/AB-PROTOCOL.md) | 测量协议唯一现行版（流程、判据、闸门 1–8+） |
| [spec-round6-gate7-realpilot.md](file://~/Go/phpls-go/docs/spec-round6-gate7-realpilot.md) | 判例 A/B 全案卷宗 |
| [spec-round7-cost-axis.md](file://~/Go/phpls-go/docs/spec-round7-cost-axis.md) | 现行测法：成本轴与 α 轴闸 |
| [spec-ab-gold-collapse.md](file://~/Go/phpls-go/docs/spec-ab-gold-collapse.md) | 判例 C③：打分器塌缩 |
| [feature-plan-full.md](file://~/Go/phpls-go/docs/feature-plan-full.md) | NB parity 清单（手段层，不作终点） |

**判例 A 补强（2026-12-18 23:5x）**：v2 候选尺重打第六臂后，"双臂 recall ≥0.9"前提**不再成立**
（中位 0.8211 / 0.8374）⇒ 第七轮实为双重 FAIL。正式口径仍记冻结尺，差分口径并列报（
`results/2026-12-18-round7-axis/gold-v2-candidate.md`、roadmap §20.7）。
教训入条：**判卷集不完备时，"前提达标"本身就是伪结论**——它是从"尺上有的题"里算出来的，
尺漏一半，两个臂的 recall 就会一起虚高。⇒ 闸门 9 之后仍是硬前置。
