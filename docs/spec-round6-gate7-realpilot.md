# Round-6/7 闸门 7 真实预跑 + 三棒出卷波（2026-12-18 19:38 CST）

## 0. 这片要解决什么

第六轮卡在闸门 7：**sheet12 饱和**（真实裸组 19 调用 `1.0/1.0`，见
`testdata/agent/results/2026-12-18-round6-reserve/../2026-12-18-wave-rod-audit.md` 与 roadmap §18）。
第一版 reserve 卷因**位点文件不存在 + 宿主自声明**作废（roadmap §18.1）。
本片做两件事：① 把通过三条硬闸的第二版 reserve 卷送进**真实裸组预跑**；
② 并行开三棒，分别补上"轴更深"和"结构性不同轴"的候选卷，以及 R1 的正确率欠账。

## 1. 第二版 reserve 卷的主控独立复核（不采信棒的脚本）

卷：`testdata/agent/results/2026-12-18-round6-reserve/`（`gold-reserve.json` md5 `317e2da000c7c89875f4bcc15f125d28`、
`reservespec.json` md5 `cfbc4855ba67e1f08dca259c44d8cf65`）。我的复核脚本
`~/tmp/r6res2/audit.py`，输出 `~/tmp/r6res2/main_audit.txt`：

```
groups: lists×1 | ok×2 | query×2 | error×2 | unicode_decode×1 | adapterClassName×2 | getConfig×1 | display×1 = 12 题
sites parsed from question: 47   declared sum: 47
GATE1 site files missing: 0
GATE2 site line text mismatch: 0
GATE3 landing line does not declare method: 0
GATE4 host class self-declares same method: 0
distinct site files: 26  all exist: True
STRICT LEAKS: 0
```

- GATE4 这次按**类作用域**判定（先定位位点所属类，再看该类自己的方法清单），
  不是文件级 grep ⇒ 上一版的 7 处送分题在这版为 0。
- 零泄漏第一版用裸 `basename` 子串假阳性 5 条（`Controller.php` 是 `ArticleController.php` 的后缀）；
  改成**路径成分边界**匹配 + 行号只在同条含 basename 时算 ⇒ `STRICT LEAKS=0`。
- 棒自己照实报的不达标项（我认可，并作为本片的核心风险登记）：
  合成 **B 档**（grep + 读一跳 `extends` 基名）= **0.75 / 0.8182 > 0.7**；
  `deep.py` 显示 **10/12 题只需 1 跳** ⇒ 硬度在候选密度/同签名孪生，不在链深。
  A 档（纯 grep）0.5/0.6 过判据。

## 2. 判据修正（这片新增，后续轮沿用）

**合成 A 档不是裸组的代理**。裸组 agent 会读文件、会跟一跳链，其行为下界是 **B 档**。
⇒ 闸门 7 的**合成前置筛**从"recall ≤0.7"改为 **A 档与 B 档的 recall、precision 全部 ≤0.7**；
只有 B 档过筛的卷子才值得花 1 个真实会话（≈1–2M token）去预跑。
理由：sheet12 当年若有 B 档筛，0.75 这种数就在投会话之前暴露了。

## 3. 真实裸组预跑（已发射）

| 项 | 值 |
|---|---|
| 卷 | 第二版 reserve（`T7-reserve12`，12 题 47 位点） |
| 提示词 | `~/tmp/ab6r/pilot-reserve/round6-reserve-T7-reserve12-bare-1.md` md5 `1f27126d83231a0becf29d09d820abef` |
| 生成方式 | `testdata/agent/gen-prompt.py --spec .../reservespec.json`（**不手抄**；bridge-usage 段取自 `AB-PROTOCOL.md:40-119 md5=c1bb318d146b654d27219bc982b3bd6c`） |
| 双臂对称 | `-arm-prompt-diff.txt` `+89/-5`；两份提示词 `每项形如` 重复数 = 0 |
| 会话 | `ee0dd9da-8066-5fc5-a55b-f0d61181ce7a`（**主控直发**，callbackMode=supervise） |
| 自证要求 | 交卷必须贴 `ls -la` + `md5sum` + `json.load` 条数原始输出；条数须 = 47 |
| 记账 | `~/tmp/ab6r/usage.tsv` 发会话**前**预登记（19:37:40 CST） |

**判读口径**（跑完照此记账，不许事后改判据）：
打分 `probe score -gold gold-reserve.json -actual T7-reserve12_bare_1.json -tol 2 -kinds definition -scope closed`。

- `recall ≤ 0.7` **或** `precision ≤ 0.7` ⇒ 卷子有判别力，进入第六/七轮 6 会话编排（成对 A/B）。
- 两者都 > 0.7 ⇒ 判负，本卷转作证据存档，**正式轮改用 B 档压到 ≤0.7 的新卷**（三棒正在出）。
- 无论正负：**只认磁盘产物**。文件缺失 ⇒ 该次预跑作废、token 记为浪费，不许按报告的数字记账。

**实测落点（19:40 CST）：判负** —— `recall=1.0 / precision=1.0`，见 §6。


## 4. 三棒波（并行，写边界互斥）

| 棒 | 任务 | 产物目录 | 临时目录 |
|---|---|---|---|
| `aac47305e614cdeed` | **R1 逐位点对错核算**：core 27 条全量 + ratio 按 (宿主类,prop,方法) 去重分层抽 60 组；判 `correct/wrong/unverifiable`，逐条贴取证；核心问题是 ratio `29→371` 那 +342 条里有多少**错锚**（错锚=净伤害） | `results/2026-12-18-r1-accounting/` | `~/tmp/r1acct/` |
| `a84c40935646110e1` | **reserve v2 加固卷**：换掉两档都白送的 5 行（成对约束：同短名的 Q4/Q5 不能拆），硬度改压"多跳错锚诱饵 / 同签名孪生 / 壳类短路径陷阱 / 跨 ns 同名类"，判据 **B 档 ≤0.7** | `results/2026-12-18-round6-reserve-v2/` | `~/tmp/r6v2/` |
| `a668475e5444d2309` | **axisD 魔术注入卷**（zentao `$this->Prop->method()` 约定注入）：这条轴不在 `extends` 链上，"读一跳父类名"结构性失效；额外要求 C 档（prop 名当类名直查）低于正解 | `results/2026-12-18-axisD-magic/` | `~/tmp/r6magic/` |

三棒共同硬纪律（写进各自 prompt）：三条出卷硬闸 + 路径成分级零泄漏自检必须贴原始输出；
金标**禁止**由桥的输出派生；**凑不满 12 题照实报、禁止放宽判据凑数**；
不写 `/tmp`（tmpfs 配额）；只写自己目录，`AB-PROTOCOL.md` / `docs/**` / `golden/*` / `tasks.json` /
`cases.json` / `internal/**` / `cmd/**` 主控独占；交卷贴 `ls -la` + `md5sum`。

## 5. 我没能证明什么

- 还没证明第二版 reserve 卷的真实裸组分数（会话在跑）；§1 的 A/B 档是**合成**基线，不是 agent 实测。
- 还没证明 R1 的答案**正确**——只证明了"可解析位点数增加、无丢失"。§4 第一棒正是补这条。
- 三棒的数字在落盘并由我逐条复验前，一律不进结论（上一批三棒全部自称归档而目录空，见
  `results/2026-12-18-wave-rod-audit.md`）。
- 轴是否真的"结构性不可 grep"只有普查棒的定性说法支撑；若 axisD 的 C 档 ≥0.7，说明注入约定也能被
  直觉猜中，那条轴同样作废。

## 6. 闸门 7 实测结果：**第二版也判负**（2026-12-18 19:40 CST）

`probe score -tol 2 -kinds definition -scope closed`，二进制 md5 `74cda1da3de79c6609ffe637d62f4f40`：

```json
{"task":"T7-reserve12","valid":true,"goldTotal":12,"returnedTotal":12,"hit":12,
 "missing":[],"extra":[],"recall":1,"precision":1,"loosePathMatches":0,
 "goldRows":12,"returnedRows":47,"goldClusters":12,"returnedClusters":12}
```

- 答案 47 行、`site` 全唯一、与题面 47 位点一一对上；产物已随档
  （`results/2026-12-18-round6-reserve/T7-reserve12_bare_1{,.meta}.json`，
  md5 `f0c1a2a9a3cc8b61b5158b453a9c8f9c`），记账在 `~/tmp/ab6r/usage.tsv`（第二行）。
- **13 次工具调用**。裸组的自报（`meta.notes`，逐字）说它**主动点名并避开了我为它设计的三个陷阱**：
  "同短名摊平或只查直接父类就会错" ⇒ 陷阱被识别，不是被绕过。
- ⇒ **`extends` 链这一整个题族作废**：sheet12 与加固版 reserve 两次真实裸组都是满分。

### 6.1 根因（这条比分数重要，写进 roadmap）

裸组不是"grep 一下猜一个"，它**在 13 次调用里自己把倒排索引建了一遍**：
批量 `grep` 出全部 `namespace` / `use` / `class X extends Y`，
在脑内组一张命名空间感知的继承表，再对 47 个位点逐条走链。
它中途还踩了 zsh 未加引号 `--include=*.php` 的通配符失配并自己纠正。

⇒ **判据从"grep 能不能分辨"改成"答案能不能被一次确定性脚本推出来"。**
凡是"给定仓库文本 + 一条确定性遍历规则"就能算出来的落点，
对会写批量检索的 agent **恒为饱和**，与候选密度、链深、同签名孪生都无关——
第二版卷把密度从 4 拉到 27、把孪生和壳类陷阱全放进去，B 档合成基线 0.75，
真实裸组依然 1.0，**密度这条轴被证伪**。
⇒ 剩下能用的轴必须满足：**文本里没有确定性可推的路径**（运行期配置、DB 里的值、
动态派发 `$this->$m()`、插件/hook 注册表、跨语言边界、需要读第二份产物才知道的事实）。
axisD（魔术注入）在这一点上同样存疑——注入约定是 `__get`+`loadModel` 的文本规则，
可被同一招脚本推出来。**若 axisD 预跑也满分，A/B 实验要换题型**：
从"定位型"改成"取舍型"（改动影响面、回归风险、需要跨多份异构产物对齐的判定），
那类答案没有单一确定性算法可写。

### 6.2 它到底做了什么（`read_chat_session` 逐工具取证，19:41 CST）

会话 `ee0dd9da-8066-5fc5-a55b-f0d61181ce7a` 于 19:39:49 CST **成功结束**，
`runtimeState=ready`、**14 次工具调用**（12×Bash/Read + 2×Write），序列是：

1. `md5sum` 核冻结提示词 → `Read` 全文；
2. 批量 `grep` 全部**宿主文件**的 `namespace` + `class X extends Y`（一次调用覆盖 12 个文件）；
3. 批量 `grep` 这些文件的 `use` 导入（解析非限定基名所需）；
4. 全仓 `grep 'class <基名>'` 定位基类文件（撞 zsh 未加引号的 `--include=*.php` 通配符失配，**自己纠正**）；
5. 扩大搜索补齐 `Job` / `BaseSync` / `BaseHandle` / `AddonController` / `BaseController`；
6. 对**中间基类**再解一轮 `namespace`/`extends`/`use`（沿链递归）；
7. 全仓 `grep 'function <m>('` 逐方法名拉声明面，并限定到已识别的基类文件；
8. 复核 `class` 行上是否漏了 `extends`（正则截断风险自查）；
9. 写答案 + meta，跑自证三连。

⇒ **它就是"批量抽符号 → 自建命名空间感知继承表 → 逐位点求解"这条确定性脚本的人肉执行版**。
这正是 §6.1 把判据改成"答案能否由一次确定性脚本推出"的直接依据，
也是 `testdata/agent/AB-PROTOCOL.md` 第 12 条（闸门 8）要求出卷方**先把这条脚本真写出来并打分**的原因。

**记账更正**：`meta.toolCalls` 自报 13 是检索类调用数，平台侧实际 **14 次**（含 2 次 Write）。
`read_chat_session` 与完成通知都**不回传 token 数** ⇒ `usage.tsv` 第二行保持
`selfreport_toolcalls+pending_platform`，**本轮成本按"未获得"登记，不许拿自报数冒充平台 usage**。



## 7. 闸门 8 首战：axisD 魔术注入卷**未投放即判负**（2026-12-18 19:49 CST）

axisD 棒（`a668475e5444d2309`）交卷：12 题 / 46 位点，合成基线 A/B/C 三档 **recall 与 precision 全 0.0**，
自报"三档都远低于 0.7 ⇒ 有判别力"。同时它自己在 §6.1 写了保留意见：
"裸组若 grep 到 `function __get` 并顺藤读到 `modelByGuess`，prop→`module/<prop>/model.php` 映射即透明"。

我按新立的闸门 8 直接打它，**一个真实会话都没花**。脚本
`~/tmp/r6magic/gate8.py`（131 行 python，模型就是 §6.2 取证到的裸组九步动作）：

1. 全仓扫 `.php`，正则建 `method -> [(file,line)]` 与 `class -> [(file,line,extends)]` 两张表；
2. `grep "function __get("` = **4 命中**（`control.class.php:127`、`model.class.php:150`、
   `router.class.php:2873`、`lib/purifier/.../Token.php:48`）——框架入口一跳即得；
3. `grep modelByGuess|ucfirst($ext` = **4 命中** ⇒ 约定 `module/<strtolower(prop)>/model.php` +
   `class <Prop>Model` 直接可读，**不需要任何运行期信息**；
4. 逐位点从题面行取 `prop`/`method`，按约定定位注入类文件，在该文件内取 `function <method>(` 行，
   落空则沿 `extends` 上跳，再落空回退"全仓同名取最短路径"。

打分（`probe score -tol 2 -kinds definition -scope closed`，二进制 md5 `74cda1da3de79c6609ffe637d62f4f40`）：

```json
{"task":"TD-magic12","valid":true,"goldTotal":12,"returnedTotal":12,"hit":12,"missing":[],
 "extra":[],"recall":1,"precision":1,"loosePathMatches":0,
 "goldRows":12,"returnedRows":46,"goldClusters":12,"returnedClusters":12}
```

- 不止满分：**46/46 行号逐行精确命中**，12 个落点簇与金标集合 `identical sets: True`（零容差兜底）。
- 卷本身是**合格的**：我的独立结构复核（`~/tmp/r6magic/audit.txt`）给出
  46 位点全存在、行原文全对、12 落点全为真声明、题面零泄漏——**失败在轴，不在制作质量**。
- ⇒ 这条轴的"结构性不同"（注入类不在宿主 `extends` 链上）**不成立**：
  链不在文本里，但**约定在文本里**。判据"答案能否由一次确定性脚本从仓库文本推出"照样过不了。

### 7.1 方法论负结（比单张卷作废更重要）

三档合成基线（A 纯 grep / B +一跳 extends / C prop 名当类名）**不只是不够严，而是反保守**：

| 卷 | A 档 | B 档 | C 档 | 闸门 8 脚本 | 真实裸组 |
|---|---:|---:|---:|---:|---:|
| T7-sheet12 | — | — | — | 未跑（当时无闸） | **1.0/1.0** |
| reserve v2 | 0.5/0.6 | 0.75/0.82 | — | 未跑 | **1.0/1.0** |
| axisD TD-magic12 | **0.0/0.0** | **0.0/0.0** | **0.0/0.0** | **1.0/1.0** | 未投放（闸门 8 拦截） |

⇒ **合成档位度量的都是"某个固定启发式能不能猜中"，而裸组的行为上界是"现场写一条脚本"**。
三档全 0 与真满分并存，说明用三档筛卷**必然**放行饱和卷。
**今后出卷只认闸门 8 的 agent 风格脚本作为合成筛**，A/B/C 档降级为"描述陷阱在哪"的文档，不再进判据。

### 7.2 顺带解锁：成本轴的度量源在盘上（此前认为不可测）

`read_chat_session` 与完成通知都不回传 token（§6.2 已记），但答题会话自己的 transcript
`~/.qoder-cn/projects/<project>/<sessionId>.jsonl` 每轮 `message.usage` 带平台计费字段：

```
ee0dd9da（本次 gate-7 预跑）: tool_use=14  credits=3.8678  billable=15  max context_usage_ratio=0.32
```

- `input_tokens/output_tokens` 恒为 0（平台脱敏），**`credits` 是实数** ⇒ 成本轴可用 `credits` +
  `tool_use` 次数 + 峰值上下文占比三个平台侧数字，满足 AB-PROTOCOL 第 8 条"只认平台数"。
- 全盘扫描 12-15 以后所有项目目录，**只有本次预跑一个会话在本机** ⇒ 第三～五轮答题会话的
  transcript 不在本机（跨设备），它们的 13.24M token 只有通知口径、无平台账本可复算。
  ⇒ 欠账登记：**第七轮的账本必须在发会话前就写死取数路径**，历史轮不补。
