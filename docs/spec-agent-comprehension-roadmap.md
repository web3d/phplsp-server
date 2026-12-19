# Spec: 让 coding agent 读懂胖 PHP 项目 — 现状评估与阶段计划

> begin_at: 2026-12-17 22:35:07 +0800
> 仓库: `~/Go/phpls-go` ｜ 基线: `~/Java/phpls-netbeans`（NetBeans 版，parity 参照）
> 语料: `~/PHP`（12,577 个 PHP 文件 / 2,229,920 LOC），主样本 `legacy-cms-repo/legacy-cms`（ThinkPHP 3.x）、`pms-fork`（无命名空间遗留）
> 本文把「对齐 NB」降级为**手段**，把「agent 在胖 PHP 项目上的代码理解接近 Java」定为**终点**，并给出可证伪的度量口径与 P1–P8 阶段计划。
> 配套: [feature-plan-full.md](file://~/Go/phpls-go/docs/feature-plan-full.md)（parity 清单）·
> [spec-resident-memory-slimming.md](file://~/Go/phpls-go/docs/spec-resident-memory-slimming.md)（内存切片 A/B/D）·
> [spec-missing-coverage-tests.md](file://~/Go/phpls-go/docs/spec-missing-coverage-tests.md)（缺账测试与负控纪律）

---

## 0. 一句话结论

**方向靠谱，但基准选错了。** 现在这条"逐能力对齐 NetBeans"的路线，对最终目标的贡献约三成（导航正确性那一块）；剩下七成落在三个现有 spec 里**完全没出现**的东西上：agent 侧的查询形态、框架字符串派发规则层、静态验证回路。更关键的是——

> **NB parity 本身就是 agent 可用性的天花板**，因为 NB 的 `references` 是**按整词名索引扫**、并明确接受过报。
> 证据（基线侧原文）：[PhpLspServer.java:2572-2580](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L2572-L2580) —
> *"the name-index scan can only over-report there (a parameter of PolicyUtil::getPagingObj answered **200 locations in 69 files**)"*，
> 并注明其余站点"keeps the index scan, which is **the right reach** for a global identifier"。

对人眼扫一列结果，过报可以接受；对按 token 付费、且会照着结果动手改代码的 agent，过报就是**误改率的直接来源**。所以本项目的正确 KPI 不是"NB 对齐度"，见 §5。

Go 侧现状与 NB 同构：[internal/lsp/handlers.go:64-69](file://~/Go/phpls-go/internal/lsp/handlers.go#L64-L69) 的非变量引用直接取 `ws.RunsOf(word)`，无任何类型/归属过滤。**对齐 NB 会把这个缺陷一起对齐过来。**

```mermaid
sequenceDiagram
  participant AG as coding agent
  participant LS as phpls-go references
  participant IX as ws.RunsOf("start")
  Note over AG: 想知道「谁调用了 taskModel::start」
  AG->>LS: references(module/task/model.php:1442)
  LS->>IX: 取整词 "start" 的 postings
  IX-->>LS: 全库所有 start（含 start() 定义、$start、'start' 数组键、别类的 ->start）
  LS-->>AG: N 个 location（N 与同名符号数同阶）
  Note over AG: ① token 成本按 N 计 ② 无法分辨哪些真是 taskModel 的调用<br/>③ 照着改 → 误改 ④ 全滤 → 漏改
```


---

## 1. 基准纠偏：agent 读 Java 强，主要不靠语言服务器

| # | 真实原因 | 是否工具可补 | 对 PHP 路线的含义 |
|---|---|---|---|
| 1 | 源码自带显式类型 + 强约定（interface/Impl、注解、泛型），裸 grep 就能拿到大半结构 | 部分 | PHP 侧要靠**索引补类型**，这条吃我们的引擎 |
| 2 | **有编译回路**：改完能 `mvn -q compile` 拿红绿；PHP 改完没有等价信号，agent 会自信地写错 | **是，且价值最高** | 必须把 phpls-go 扩成能出 machine-readable 诊断的分析器（P5）。这是 Java 优势里唯一纯工具可拿回的一条 |
| 3 | 训练分布：模型对 Java 惯例远比对同代 PHP 熟 | 否 | 别把这一维的收益记在本路线上 |
| 4 | jdtls 对 agent 的实际贡献 | — | **可就地证伪**：本会话（Qoder agent）手上的检索工具就是 `Grep`/`Read`/`SearchWorkspace`，**没有任何 Java 语言服务器**。agent 不吃 LSP 不是因为它弱，是因为 LSP 是"每坐标一问"的人机形态 |

结论：把 NB 的 hover 措辞对齐度当进度条，是在量一个对终点低价值的维度。

---

## 2. 语料取证：胖项目的真实形状

**口径声明**（先修测量工具，再报数字）：以下均为 `grep` 行计数，非 token 流解析，含误报，**只用于判量级、不保小数**。已知的一处测量错已剔除并在 §7.4 留档。

### 2.1 规模分布：一方代码只占 4.3%

```
~/PHP          12,577 文件   2,229,920 LOC
└── legacy-cms-repo/legacy-cms      8,454 文件
    ├── in-tree vendor   5,023 (59%)  Yeepay\Yop 3,557 / ThinkPHP / PhpOffice 295 / Symfony 193 / Monolog / EasyWeChat …
    └── 一方代码            362 (4.3%) = Application 324 + Addons 17 + root 入口 21
                                    └── 82,538 LOC，196 个类
```

> **含义**：agent 的理解负担不是 8k 文件，而是 ~360 个一方文件 + 「认得出哪些是基础设施」。
> 于是有一个当前完全没有、但性价比极高的能力：**一方/三方分层与仓库地图**（P3 的一部分），比更准的 hover 值钱。

命名空间覆盖并不差（7,186/8,454 文件有 `namespace`），所以 546 个重复短类名（`ServiceProvider` ×108、`Client` ×101）由命名空间消歧，**不是**索引障碍。

### 2.2 反直觉关键结果：框架魔术是一个可封顶的封闭集

ThinkPHP 一方代码（82,538 LOC）里真正会打断静态解析的派发魔术：

| 站点 | 计数 | 性质 |
|---|---|---|
| `M(` | 233 | 类派发（→ Model） |
| `C(` / `L(` | 131 / 58 | 配置/语言魔术 |
| `D(` / `A(` | 8 / 3 | 类派发 |
| `I(` | 894 | **不是派发**，是取参 → 数据流问题，非导航问题 |

**≈ 244 处类派发 / 82k LOC ≈ 3 处/千行。**"PHP 太动态所以静态分析没戏"这个 feared 障碍，在本项目上其实是**两百多条规则的封闭集**。

全库动态残留同样是千分之几量级：`->$var` 形 2,034 行/517 文件、`include $var` 745 行、`call_user_func` 527 行、`new $cls` 209 行、`eval` 96 行、`$$` 87 行。**可解析面远大于不可解析面。**

### 2.3 对照组：真正的难 case 是 ZenTao 式无命名空间 + 属性魔术

`pms-fork`：2,067 文件，仅 **165 有 namespace（8%）**；`module/` 下 `loadModel(`/`createAction(`/`$this->xModel->`/`helper::` 合计 **1,084** 处。

> **2026-12-18 更正（原描述会误导工作量规划）**：1,084 这个并集数**本身没错**
> （`module/` + `-g '*.php'` + raw grep 行口径，union=1,084 / `helper::` 1,041 / `loadModel(` 43 /
> `createAction(` **0** / `$this->xModel->` **0**，主控与普查棒各自独立复现到分毫），
> 但它**不是"四类框架魔法面"的分子**：96% 是 `helper::` 一个形状，另两类在 zentao 里压根不存在。
> 靶集真实形态见 §17.6；P6 的建模对象应以 **R1 模型 prop 注入（3,515 hop 可闭合）** 为首。

钉一个具体锚点（P1 任务 T2 用它）：

```
定义   module/task/model.php:1442        public function start($taskID)
调用 ×3  module/repo/model.php:1625       $changes = $this->task->start($taskID);
        module/task/control.php:782      $changes = $this->task->start($taskID);
        module/task/control.php:1075     $changes = $this->task->start($taskID);
```

`$this->task` 是 control 的 `__get` 魔术解析出的 model 单例。**任何按符号名的索引都连不上这条边**——从定义处往回查引用会落空，从调用处往前跳定义会落空。这类边的数量与分布，是 P1 必须量出来的第一个数。

---

## 3. 现状盘点：能复用的面 vs 缺口面

### 3.1 已经对路的资产

| 资产 | 提交 | 对 agent 目标的价值 |
|---|---|---|
| 工作区级倒排 postings + references 免读盘 | `a751a57` / `74e07d7` | agent 一次任务问几十次，查询成本就是可行性本身 |
| 索引落盘 + warm 重启 | `d78a0d2` / P1 轮 | 免去每次任务重新冷扫 |
| 跨文件类型链：裸 return 推断 / `@return $this` 链式 / 括号与全限定 `new` | `55ed20b` / `80e7e92` / `3414240` | "从入口往下追"的主干道，价值高于 hover |
| 真实 stdio 线回归 harness | `internal/lsp/wire_regress_test.go` | 本 spec 的可测性底座可直接复用 |
| 倒排等价差分 | `TestRefsInvertedEquivalence`（files=32 words=1109 postings=3271） | 已有一个"两份实现互证"的雏形，P2 往上盖 |
| 常驻内存治理 | `aee07e0` / `f741c78` / `f3dc0e7` | 让"索引整个胖库"在经济上成立 |

### 3.2 协议面与结构性缺口（逐条有 file:line）

| 缺口 | 证据 | 对 agent 的严重度 |
|---|---|---|
| **只有 stdio LSP 一个出口**，无桥、无批量 CLI、无 README | [cmd/phpls-server/main.go](file://~/Go/phpls-go/cmd/phpls-server/main.go)；22 个注册方法见 [server.go:75](file://~/Go/phpls-go/internal/lsp/server.go#L75)-93 | **致命**：桥不存在 → 索引做得再准，对 agent 收益为 0 |
| `callHierarchy` / `typeHierarchy` **全仓零命中** | `grep -rn "callHierarchy\|typeHierarchy\|incomingCalls" internal cmd` → 空 | **高**：agent 追影响面要的是 incomingCalls，不是 name-keyed references；现有 spec 把它排到 v2 是**优先级排错** |
| references 无类型过滤（过报） | [handlers.go:64-69](file://~/Go/phpls-go/internal/lsp/handlers.go#L64-L69) | **高**：见 §0，这是误改率来源 |
| 无静态诊断回路 | 只有 `textDocument/diagnostic`（[server.go:93](file://~/Go/phpls-go/internal/lsp/server.go#L93)），且 NB 有 `workspace/diagnostic`（[PhpLspServer.java:171](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L171)）Go 无 | **高**：§1 第 2 行，Java 唯一可工具化的优势 |
| 无框架语义层 | ThinkPHP `D/M/A`、ZenTao `$this->x->m()` / `m=&f=` 路由，索引看不到 | **高**：P6；但 §2.2 证明可封顶 |
| `workspace/didChangeWatchedFiles` 未注册 | server.go 注册表 | **对 agent 是正确性问题**：git checkout 后拿过期引用集改写 |
| 增量同步未接线 | [server.go:192](file://~/Go/phpls-go/internal/lsp/server.go#L192) 明确 Full；`parser.Reparse` 已实现且有单测（[reparse.go:19](file://~/Go/phpls-go/internal/parser/reparse.go#L19)），只有 LSP 层没接 | 中 |
| 配置只认环境变量；多根**完整支持**缺失（字段名 `url`→`uri` 已修，见 §11.5；扫全部 folder / 每根独立缓存 / `didChangeWorkspaceFolders` 仍未做，归 P3） | `PHPLS_EVICT_SCAN_SRC`/`PHPLS_USERDIR`/`PHPLS_COLD_START`；`initializationOptions` 只解析 `publishDiagnostics`；[cache.go:34](file://~/Go/phpls-go/internal/lsp/cache.go#L34) 按单根哈希 | 中：agent/CI 侧无法按项目配置；混合仓仍需完整多根才不漏根 |
| 无 CI、无 corpus bench、无单二进制发布 | 无 `.github/workflows`；`spike/` 只有 `dump`/`ts`，无基准 | 中：成果无法守护 |
| `tickets/`（11 文件，含 `T-S0-server.err` 运行日志）被 git 跟踪 | `git ls-files tickets` | 低（脏产物） |

---

## 4. 可达上限：把目标拆成四维再谈"接近 Java"

```mermaid
graph LR
  subgraph 吃索引["吃 phpls-go 索引（可接近/超过 Java）"]
    N1["导航：定义/类型/成员"]
    N2["影响面：谁调用我"]
    N3["仓库地图：一方/三方/入口"]
  end
  subgraph 吃规则["吃框架规则（可补，封闭集）"]
    F1["ThinkPHP D/M/A 244 处"]
    F2["ZenTao control→model 魔术"]
  end
  subgraph 不吃LSP["不吃 LSP（别记账在本路线）"]
    X1["为什么这么写：靠 AGENTS.md / 上下文包"]
    X2["训练分布差异"]
  end
  subgraph 需回路["需新物种"]
    V1["改完的红绿信号 = 静态分析器"]
  end
  style N1 fill:#d5f5e3
  style N2 fill:#d5f5e3
  style F1 fill:#fdebd0
  style V1 fill:#fdebd0
  style X1 fill:#fadbd8
  style X2 fill:#fadbd8
```

**可达判断**：在 ThinkPHP/ZenTao 这类项目上，**导航与影响面分析可以做到超过 Java 体感**——因为 PHP 是解释型，任意 checkout 直接索引；而 jdtls 要求项目先能编译，老 Java 项目经常卡死在这一步。这是 PHP 侧的**结构性优势**，应写进项目定位，比"对齐 NB"更有说服力。

---

## 5. KPI 换轴

```
旧 KPI：NB 对齐度（cases.json 通过数 / 167）
        └─ 只能证明"和另一个工具一样好"，且把 NB 的过报缺陷一起继承

新 KPI：同一真实重构任务，带工具 vs 不带工具的 agent，在
        ① 改动正确率（漏改点/误改点）② 所需轮数 ③ token ④ 墙钟
        上的差值
```

旧 KPI **保留为守门指标**（不得回退：internal `166/167`、wire `163/164`），但它不再是进度条。

---

## 6. 目标态架构：一份索引，三条出口

```mermaid
graph TD
  subgraph 内核["已有内核（不动语义，只加出口）"]
    IDX["index.Workspace<br/>倒排 postings + FileIndex + 落盘缓存"]
    SEM["semantic<br/>receiver/Chain/类型推断"]
    PARSER["parser(tree-sitter) + Reparse"]
    SEM --> IDX
    PARSER --> SEM
  end
  IDX --> E1["出口① stdio LSP<br/>编辑器人用（现状，继续 parity）"]
  IDX --> E2["出口② Agent 桥<br/>批量/结构化/省 token<br/>+ callHierarchy + 置信度"]
  IDX --> E3["出口③ 静态分析 CLI<br/>machine-readable 诊断<br/>改动的红绿信号"]
  RULES["框架规则层<br/>ThinkPHP/ZenTao 边补全"] -.->|注入边| IDX
  E2 --> AG["coding agent"]
  E3 --> CI["CI / agent 自检"]
  style E2 stroke-dasharray: 5 5,color:#c0392b
  style E3 stroke-dasharray: 5 5,color:#c0392b
  style RULES stroke-dasharray: 5 5,color:#c0392b
```

虚线 = 本 spec 要新建的。三条出口共用同一份索引，**这是不分裂真相源的前提**。

---

## 7. TDD 强化协议（本轮起对所有阶段生效）

用户要求："先拿到可测性，再逐步写代码修 bug"。落成五条硬规则：

### 7.1 每阶段先落红，再落实现

```mermaid
flowchart LR
  R["① 写测试<br/>（断言真实期望）"] --> RD["② 跑 → 必须红<br/>红不出 = 测试是摆设"]
  RD -->|"红因与缺陷一致"| IMPL["③ 写实现"]
  IMPL --> G["④ 跑 → 绿"]
  G --> NC["⑤ 负控：临时改坏实现<br/>→ 必须转红"]
  NC -->|"仍绿"| DEAD["判定为永真断言<br/>推倒重写用例"]
  NC -->|"转红"| FIX["⑥ 还原 → 提交"]
  style RD fill:#fadbd8
  style NC fill:#fdebd8
  style DEAD fill:#f5b7b1
```

### 7.2 负控不可省——本轮已两次踩实

`spec-missing-coverage-tests.md §5/§6` 的两条实录，作为制度而非故事保留：

1. `TestSummaryIdempotent` 首版：把"剥 `*/`"改掉**不转红** → 补鉴别输入 `"甲 */"`、`"/** 甲 @var int */"` 后才红。
2. `TestRemoveFilePurgesPostings` 首版：把 `RemoveFile` 里的 `w.purgeRefs(fi)` **整个删掉仍绿**——因为 `uriByID[id]=""` 是第二层防护。必须同时断言 `len(w.terms)` 与具体键存在性。

⇒ **新增规则**：任何"查询侧断言"的测试，若被测对象有副作用（内存账、写侧状态），必须补一条**非查询断言**。

### 7.3 测量工具本身要负控（哑火教训）

`wire_regress_test.go` 头部注释记录了当初"didOpen 读错 params.text 嵌套层、全线哑火却仍 159/160 全绿"。
⇒ P1 的 A/B 测量 harness 必须先做一次**注入已知错**的自检：故意给 agent 一个漏掉 3 个落点的金标，验证脚本能报出差异；报不出即判定 harness 无效，不得出任何数字。

### 7.4 报数字前先声明口径，并把口径 bug 留档

本轮实例：我第一版把 `::\$` 也当动态派发，虚高到 **11,705 行**；实为 `self::$prop`（完全可静态解析），真动态是 `::\{`。剔除后量级从"5%"跌到"千分之几"。
⇒ 任何量级结论必须写明：grep 行计数还是 token 计数、误报方向、是否只覆盖一方代码。

第二个实例（更贵，因为它伪造了一个产品缺陷）：probe 的 `call()` 读一帧即当响应，
`didOpen` 主动推的 `publishDiagnostics` 吞掉了第一格，**所有结果整体错位一格**，
我据此报了"相邻列 refs 在 0/7078/203 跳变的位置敏感性缺陷"并写进了本文与提交。
修复后（按 id 匹配 + 跳过通知/反向请求）同一组数字变成合规的 `function`/`start`/`$taskID` 三档。
⇒ **新增硬规矩**：① 测量工具自身必须有负控测试，和被测物同等对待；
② 任何"输入差一格、输出量级突变"的异常，先做**帧序/口径校验**，排除测量通路再报缺陷；
③ 已写进文档的结论若被证伪，**改写原文而不是加脚注**，并保留错因（见 §P1 执行记录）。

### 7.5 xfail 即规格，不是失败

现有 1 条 xfail（未闭合 `#[`）**不得当 bug 修**。新增的已知边界（H6 静态工厂接收者、闭包变量遮蔽、`$this->task->start` 魔术断链）一律**先以 xfail 入册并写明恢复条件**，让"知道但没修"变成可追踪的账，而不是脑子里的待办。

### 7.6 每阶段提交拆分

测试与实现分开提交（红→绿可二分定位）；文档单独提交；按产出逐笔拆分后推送，不在同一 commit 里混"改行为"和"补断言"。

---

## 8. 阶段计划

### 依赖图

```mermaid
graph TD
  P1["P1 测量切片<br/>薄桥 + 3 任务 A/B + 金标"]
  P2["P2 精度账<br/>name-keyed 过报量化 + 类型过滤"]
  P3["P3 Agent 批量查询面<br/>MCP/CLI + 仓库地图"]
  P4["P4 callHierarchy/typeHierarchy"]
  P5["P5 静态诊断回路<br/>machine-readable"]
  P6["P6 框架规则层<br/>ThinkPHP / ZenTao"]
  P7["P7 索引新鲜度 + 增量同步"]
  P8["P8 性能口径 + CI + 发布"]
  G1{"P1 差分显著？"}
  P1 --> G1
  G1 -->|"否 → 止损，收敛到够用导航"| STOP["冻结新特性<br/>只留 parity 维护"]
  G1 -->|"是"| P2 & P3 & P5
  P2 --> P4
  P3 --> P4
  P5 --> P8
  P4 --> P6
  P2 -.-> P7
  P6 -.-> P7
  style P1 fill:#d4e6f1
  style G1 fill:#fdf2e9
  style STOP fill:#fadbd8
```

**P1 是闸门**：它不产出产品特性，产出的是"后面该投哪几项"的决策依据。P2/P3/P5 可并行（包边界即写边界：`internal/lsp` / 新 `internal/agentapi` / 新 `internal/analyze`）。

---

### P1 · 测量切片（本阶段唯一目标：拿到可测性与第一组真实数字）

**不做**：不加 LSP 特性、不重构、不动倒排。

**交付物**

| # | 产出 | 位置 | 说明 |
|---|---|---|---|
| 1 | 薄桥（stdlib 优先） | `cmd/phpls-probe/` | JSON 命令 → stdio LSP 帧 → JSON 结果。约 200 行。支持 `refs/def/symbol/callers`，输出带 `uri:line` 与 enclosing 符号 |
| 2 | 任务集（3 条，锁真实文件） | `testdata/agent/tasks.json` | T1/T2/T3，见下 |
| 3 | 金标生成 + 人工核实 | `testdata/agent/golden/*.json` | 每条任务的"全部落点"清单，**双源交叉**：倒排结果 ∩ 全文扫 ∩ 人工确认。三者不符处逐条裁定 |
| 4 | 裸跑 harness | `testdata/agent/run_bare.md`（提示词）+ `cmd/phpls-probe/ab.go` | 两组：裸 grep agent / 带桥 agent；记轮数、命中、漏改、误改、token、墙钟 |
| 5 | harness 自检（7.3） | `cmd/phpls-probe/ab_selfcheck_test.go` | 注入已知漏 3 点的金标 → 脚本必须报差异；报不出即测试红 |
| 6 | 冷索引基准 | 同上 probe | `legacy-cms` 8,454 文件 / `pms-fork` 2,067 文件的冷扫耗时、RSS、P95 查询延迟 |
| 7 | ~~`workspaceFolders` 字段名修复~~ | `internal/lsp/server.go` + `server_test.go` | **已完成**：死分支复活 + 优先级 wire 用例，见 §11.5。不修它，后面所有测量都会建在错误的根上 |
| 8 | 索引规模与内存归属出口 | `internal/lsp/stats.go` + `$/phpls/stats` | **P1 首轮实测暴露的缺口**：probe 首版把 `workspace/symbol` 的返回长度当"索引符号数"，而该接口在 `symbols.go:125` 有 200 条硬截断，两个仓库都恰好报 200 → 指标是假的。按 §7.4「报数字前先修测量工具」补一个只读诊断方法，输出真实条目数、词表规模与 Go 堆明细。**只读、不参与任何产品能力声明。** |

**交付物状态（2026-12-18）**：1/2/3/4/6/8 完成（第 3 项的 T1 追加 v2 复核，见 §10）；
第 5 项自检落在 `ab_test.go` + `score_selfcheck_test.go`（文件名与表格所列 `ab_selfcheck_test.go` 不同，
按"打分层/汇总层分文件"拆分，两侧各有负控）；第 4 项的 agent 级对照已跑完并给出**不可判定**结论（§10）。
P1 剩余缺口不是代码，而是**测量力**：n=3 区间重叠、T2/T3 无判别力、T1 金标靠人工枚举——
追加一轮的口径见 §10 末「下一轮补测方案」。

**P1 首轮实测（2026-12-18，probe v1，冷扫 = `initialized` 后首个响应栅栏）**

| 仓库 | PHP 文件 | 冷扫 | 峰值 RSS | 扫后 RSS | 查询 P50/P95/max | `PHPLS_EVICT_SCAN_SRC` |
|---|---|---|---|---|---|---|
| pms-fork | 2,052 | 1.67 s | 174 MB | 182 MB | 0 / 1 / 1 ms | 默认(off) |
| pms-fork | 2,052 | 1.72 s | 145 MB | 147 MB | 1 / 44 / 59 ms | on |
| legacy-cms | 8,393 | 4.37 s | 770 MB | 771 MB | 10 / 19 / 21 ms | 默认(off) |
| legacy-cms | 8,393 | 4.63 s | 717 MB | 717 MB | 13 / 222 / 297 ms | on |

读数与判语：

1. **冷索引经济成立**：8,393 文件 4.4 s、initialize 后一个栅栏即就绪，§10 那条"冷索引在本机不可用"的风险**不成立**，无需退回"仅一方代码目录索引"。
2. **evict 开关名不副实**：打开后 legacy-cms 只省 7% RSS（770→717），zentao 省 16%。当初切片假设"扫描期 src 常驻是内存大头"，在胖库上被证伪——**770 MB 的大头不是 src**，归属待 `$/phpls/stats` 定量（候选：倒排 postings、`FileIndex.Entries`+Doc 字符串、phpsig stub）。P?（内存治理）的靶子要按实测换。
3. **evict 用延迟换内存**：legacy-cms P95 从 19 ms 涨到 222 MB→ms 级（×11）。默认关是对的；agent 场景常驻一个胖库时这 5% 的省法不值。
4. **`workspace/symbol` 静默截断 200**：对 agent 是实际危害——问"这个项目里有哪些 …Order"拿回 200 条且无 `isIncomplete` 信号，agent 会误以为穷尽。列入 P2/P3 的精度账处理（分页或显式截断标记）。

**P1 执行记录（第 2 轮：修尺子 + 端到端冒烟）**

诊断出口 `$/phpls/stats` 已按 §8 第 8 项落地（`internal/lsp/stats.go` + `stats_test.go`，
红→绿→负控：摘掉注册后 `TestStatsDidOpenCountsOpenDoc` 即刻转红），回归基线逐字未动
（`REGRESSION pass=166 fail=0 xfail=1 xpass=0 total=167`、`WIRE pass=163 … asserted=164`）。
用真尺子重跑后的归属结论（legacy-cms，冷扫默认 keep）：

| 指标 | 值 | 读数 |
|---|---|---|
| indexFiles / phpFiles | 8,382 / 8,393 | 11 个文件未入索引，未查因（P2 记一笔） |
| symbolEntries | 101,195 | method 62,202 + property 24,705 占 86%，workspace/symbol 口径只认 14,288 |
| wsSymbolMatches / firstPage | 14,288 / 200 | 客户端实收 1.4%，且无截断信号 |
| terms / postings | 71,120 / 1,704,919 | 倒排规模 |
| **srcResident** | **41 MB** | **仅占 RSS 的 6%** |
| heapAlloc / heapInuse / RSS | 442 / 492 / 694 MB | 大头是索引本体，Go 侧非堆约 100 MB |

⇒ 三条结论改写：

1. **evict 切片的靶子错了**。扫描期 src 常驻只有 41 MB，开与关都不可能在 694 MB 上省出大数；
   实测开启后 RSS 反而更高（heapSys 591→715，峰值 694→834，两轮样本，方差本身有待复测），
   而 P95 从 26 ms 恶化到 219 ms。这个开关**建议整体移除**，而不是调默认值——它买到的东西不存在。
   内存治理的下一个靶子应是 1.70 M 条 postings 与 101 k 条 Entry（含 Doc/Params 字符串）。
2. **RSS 峰值测量噪声不可忽略**：同配置 legacy-cms 峰值在 694–770 MB 间摆动。后续任何内存结论要用
   `heapAlloc`（稳定）而不是 VmRSS 峰值（受 GC 时机支配），并报出重复次数。
3. **我编造过一个不存在的缺陷（§7.4 案例二，最贵的一次）**：首轮列扫描报出"同一标识符内相邻列 refs 在
   0 / 7,078 / 203 跳变"，我据此写下"位置敏感性缺陷"并连带提交了 spec。**根因在 probe 不是一条产品缺陷**：
   [cmd/phpls-probe/main.go](file://~/Go/phpls-go/cmd/phpls-probe/main.go) 的 `call()` 读一帧就当响应，
   而 `didOpen` 会让服务端主动推 `textDocument/publishDiagnostics`，于是**每条结果整体错位一格**。
   修复后按 id 匹配、跳过通知与反向请求（`readReply` + `wire_test.go` 两条，负控：把 id 匹配退化成
   "取第一帧"即转红）。真实分布是：

   | character | 光标落在 | refs | 取词 | 判定 |
   |---|---|---|---|---|
   | 19 | `function` 后、空格前 | 7,078 | `function` | 左引力，合规 |
   | 20–25 | 标识符 `start` 内 | 203 | `start` | 正确 |
   | 26 | `(` 后、`$` 前 | 7 | `$taskID` | 局部变量限作用域，正确 |

   ⇒ 位置处理没有缺陷；`start` 的 203 条与参数 `$taskID` 的 7 条都符合设计。
   **教训已升级为 §7.3 的硬规矩**：probe 本身必须有负控测试，且任何"相邻输入给出量级突变"的异常，
   第一嫌疑是测量通路错位/串帧，必须先做**帧序校验**再报产品缺陷。
4. **真留下的两个小账**：(a) 关键字进了倒排——`function` 一个词在 2,052 文件上有 7,078 条 postings，
   既占内存又会在光标差一列时返回上千条；(b) `start` 一个方法名 203 条 = NB "the right reach" 的复现。
   两者同属 P2 精度账与词表治理。
5. **`11 个文件未入索引`（8,382/8,393）未查因**，登记待查。

**未完成项（诚实登记，勿当已完成引用）**：~~A/B 裸跑对照与 ≥3 次中位数（§8 第 5 项）尚未做~~
→ 已于 2026-12-18 跑完 18 个真实会话，矩阵与判定见 §10，**结论是"不可判定"，不是"路线成立"**；
出口判据三条都未被满足，但样本量与题目判别力都不足支持止损，故追加一轮补测（§10 末）后再判定。
下面第 9 项是**工具级差分**（grep vs LSP），与 §10 的 agent 级差分是两件事。
金标集 T1/T2/T3 与打分器已落地并经我逐行复验（§8 第 2 项完成，见下；T1 于 §10 后补 v2）。

### 9. T2 首个差分数字把出口判据打穿了（2026-12-18）

金标（`testdata/agent/golden/T2.json`，7 条 = 定义 1 + 魔术调用 3 + framework 机制 3；
我逐行读源核对，7/7 成立；打分只取 `definition,call` 四类，mechanism 是断链证据不是引用落点）：

```
arm          gold   返回  命中   漏  recall  precision
桥接 refs       4    203    4   0    1.00     0.0197
grep 整词        4    608    4   0    1.00     0.0066
grep 定向        4     43    3   1    0.75     0.0698   ← 漏的是定义处
```

三条改写路线图的结论：

1. **"T2 预期当前全漏"是错的，spec §2.3 的判语必须降级**。那 3 处 `$this->task->start(` 桥接**全命中**，
   原因很朴素：当前索引是**按词名的原文 postings**，`start` 这个词在调用处逐字出现，所以魔术边被
   "顺带"接上了。名字索引接不上的是**类型边**，不是文本边。§2.3 说"任何按符号名的索引都连不上这条边"
   在文本层不成立。
2. **出口判据第一条（召回 +20pp）在这类任务上恒不可达**：裸 grep 整词已经 recall=1.0。
   差分只能来自别处——候选规模（203 vs 608，喂给模型的 token 与翻页成本）、排序、以及
   **文本不匹配真符号**的场景（`D('Order')->makeSn()` vs `Order::makeSn`、字段名只存在于字符串字面量里）。
   判据应改为：召回持平下**候选规模 ≤ 裸组 ×0.3**，或在文本错配任务上召回 +20pp。
3. **精度是小数的争夺**：桥接 0.0197 只比裸整词好 3×，且被定向 grep（0.0698）反超。
   说明"会不会用工具"（选词精度）目前比"工具有多强"更决定结果——这直接指向 §1 的模型侧瓶颈。
   P2 的类型过滤若把 recall 从 1.00 打下来而精度没上去，就是净负面，必须按此口径验收。

**方法学留痕**：本节是工具级差分（同一金标、同一打分器、三种取候选的方式），
不含 LLM 参与；agent 级 A/B（§8 第 5 项）仍需 ≥3 次重复取中位数才能引用。

### 10. agent 级 A/B 首轮矩阵（交付物 5，2026-12-18）

采集：18 个真实子 agent 会话（T1/T2/T3 × bare/bridged × 3 rep），协议见
[testdata/agent/AB-PROTOCOL.md](file://~/Go/phpls-go/testdata/agent/AB-PROTOCOL.md)。
隔离核查：6 份裸跑答案里 `phpls` / `workspace/symbol` / `textDocument` 字样 **0 命中**，
17 份答案全部为合法顶层数组、0 条绝对路径。开销取自子 agent 完成通知回传的 usage（口径 `usage`，18/18 有账）。

| 任务 | 金标 | 裸跑 recall 中位[min..max] | 带桥 recall 中位[min..max] | Δpp | 裸/桥 precision | 裸/桥 轮数 | 裸/桥 token | token 比 |
|---|---|---|---|---|---|---|---|---|
| T1 v1（原始 88 点） | 88 | 0.7159 [0.6477..0.9091] | 0.8295 [0.6250..0.8409] | **+11.36** | 0.8750 / 0.9483 | 27 / 20 | 2,133,955 / 1,635,703 | 0.767 |
| T1 v2（复核后 111 点） | 111 | 0.6126 [0.5495..0.8739] | 0.7027 [0.5225..0.7027] | **+9.01** | 0.9444 / 1.0000※ | 27 / 20 | 同上 | 0.767 |
| T2 魔术断链 | 4 | 1.0000 [1.0000..1.0000] | 1.0000 [1.0000..1.0000] | **0.00** | 1.0000 / 1.0000 | 17 / 15 | 844,435 / 609,605 | 0.722 |
| T3 全量（17 点，含 open） | 17 | 0.4706 [0.4706..0.4706] | 0.4706 [0.4706..0.5294] | **0.00** | 0.4444 / 0.4737 | 20 / 20 | 758,417 / 981,555 | 1.294 |
| T3 closed（9 点） | 9 | 0.8889 [0.8889..0.8889] | 0.8889 [0.8889..0.8889] | **0.00** | 0.4444 / 0.4706 | 20 / 20 | 同上 | 1.294 |

※ T1 v2 的 precision **不可引用**：v2 补收以答题 extras 为入口，带桥组的 extras 被整体抬进分母，
precision=1.0 是构造出来的。v2 只用来检验 recall 差分的稳健性。

**出口判据逐条判定（§8 三条，满足任一即放行）**

```mermaid
flowchart TD
  C1{"带桥 recall ≥ 裸 +20pp?"} -- 否（最大 +11.4pp，v2 +9.0pp） --> C2
  C2{"带桥轮数 ≤ 裸 ×0.7?"} -- 否（T1 0.74 / T2 0.88 / T3 1.00） --> C3
  C3{"带桥 token ≤ 裸 ×0.7?"} -- 否（T1 0.767 / T2 0.722 / T3 1.294） --> X
  X["字面判定 = 止损<br/>但先问：尺子有没有判别力?"] --> Q{"三次采样区间是否重叠<br/>任务是否本就无法区分两组?"}
  Q -- 是（T2/T3 全平局，T1 裸跑最好一次超过带桥最好一次） --> I["结论：不可判定<br/>补测一轮后再谈放行/止损"]
  Q -- 否 --> S["结论：路线证伪，收敛为编辑器 parity"]
```

**判定 = 不可判定（inconclusive），不是放行也不是止损。** 依据：

1. T2/T3 在两种金标口径下都是**平局**（T2 双组天花板 1.00；T3 closed 双组同样漏同一条），
   这两道题当前**不具备判别力**，不能用来否证路线。
2. 唯一有信号的是 T1：方向稳定（+9~11pp，v1/v2 两套金标同号），但 n=3 下区间重叠——
   裸跑最好一次 v2 recall 0.8739 高于带桥最好一次 0.7027。这个差距落在运行间噪声里，
   不能宣称显著；也不能反过来宣称"桥无效"。
3. 三条出口判据都是**阈值型**（+20pp / ×0.7），而实测值全部落在阈值附近（0.722、0.741、0.767）
   而非"远未达标"。以 3 次样本按阈值止损，等于用噪声做不可逆决策。

**下一轮补测方案（P1 追加一轮，先修尺子再谈钱）**

- 只跑 T1（唯一有判别力的题），每组 **5 rep** 并做配对记录；同时报区间重叠率。
- 金标改由**答案无关的再扫描**产出：订单域同名候选 320 条已全部落盘
  （`/tmp/ab/t1_rescan_outside_gold.json`），逐行判定即可扩分母，不再以 extras 为入口。
- 新增 **T4 文本错配题**（`D('Order')->makeSn()` 这类"文本不等于符号名"的边）——
  §9 已证明名字索引接文本边不接类型边，判别力只能来自这类题。
- 开销口径固定 `usage`，账本在跑完当轮即校验行数（缺行即拒算，见下"尺子修正 1"）。

**三处尺子修正（都是 §7.4 的新增案例：数字先于结论被推翻）**

1. **开销账本漏记一行 → 造出"桥省一半 token"的假效应**。T1/bridged/rep1 的 usage 当时没写进账本，
   该次退回自报口径且 `tokens=0` 进了中位数，把带桥 token 中位从 1,635,703 压成 886,120（比值 0.43）。
   修：缺样本不进中位数、组内样本数或口径不等即 `costComparable=false`
   （`TestAbMissingUsageSampleNotCountedAsZero`，负控已验证拆掉守卫即转红）。
2. **T3 金标把 open 枚举混进分母 → 假平局**。六个运行 recall 恒等 0.4706 且漏的是同一批
   "订单域其它同形状链"行——那是无边界枚举，量的是答题方与金标作者想到一起没有。
   修：金标第二过滤轴 `scope`（closed/open），T3 拆成 9 closed + 8 open。
   closed 口径下两组都是 8/9，**T3 的结论从"桥无提升"改写为"T3 无法区分"**。
3. **T1 金标自身不完备 → 差分幅度虚高**。v1 的 88 点漏收 23 个真落点（`field('id, sn, …')` 字段清单、
   动态拼 where、`makeCheckSn` 定义、`Auser` 目录下的重复实现副本）。
   补收后 recallPP 从 +11.36 缩到 +9.01。教训：**"全文扫+人工核实"的完备性必须被复核，
   否则分母漏收会被算成答题方的功劳或罪过**。判定口径已写进 `golden/README.md`（改名是否必须动该行 ∧ 该行直连 DB）。

**桥的真实质量（答题方原话取证，指向 P2/P6 而非新增查询面）**

- `textDocument/references` 在 zentao 上返回 203（某次 7,078）条同词候选，噪声比 68:1～98:1；
- `workspace/symbol` 在 legacy-cms 被 vendor 同名常量淹没且 200 硬截断，裸桥组反馈"基本无用"；
- `definition` 对魔术链只回到 `@method` 文档行 `Model.php:20`，没回到 `__call:369`；偶发返回 null；
- 唯一被确认的收益在**精度侧**：桥把 `RechargeOrder` / `PolicyCombination` / `Policy` 的同名访问器排掉了。

⇒ 与 §9 结论一致：瓶颈是**候选质量（类型过滤 + 词表治理）**与**框架规则**，
即 P2 与 P6 的优先级高于 P3/P4 的新查询面。

**任务集**

- **T1（ThinkPHP 影响面）**：`module/…Order` 域。锚点 `Home/Controller/WorkOrderController.php:397`（`M('order')->where(['sn'=>…])->find()`）等 244 处类派发中取一子集。验收：列出某字段的全部读写落点。
- **T2（属性魔术断链）**：`module/task/model.php:1442 start()` ↔ 3 处 `$this->task->start(`（`module/repo/model.php:1625`、`module/task/control.php:782`、`:1075`）。**预期当前全漏**，作为 xfail 入册。
- **T3（跨文件链式）**：真实订单链（对应 `80e7e92` 已修的 `@return $this` 场景），验证链式在胖库上不退化。

**度量定义**

```
漏改点 = |金标 ∩ 未改动|      误改点 = |改动 ∩ 非金标|
召回   = 命中金标 / 金标总数  精度   = 命中金标 / 工具返回总数
差值   = (裸组指标 − 带桥组指标) / 裸组指标
```

**出口判据（可证伪）**

- 带桥组召回率 ≥ 裸组 +20 个百分点，**或**
- 带桥组完成同一任务的轮数 ≤ 裸组 ×0.7，**或**
- 带桥组 token ≤ 裸组 ×0.7

三条满足任一 → 路线成立，放行 P2/P3/P5。
全不满足 → 判定瓶颈在模型语料侧（§1 第 3 行），**止损**：项目收敛为"够用的编辑器 parity"，停止投入 agent 方向。

**风险**：agent 非确定性 → 每任务每组至少 3 次重复取中位数；重复成本是 P1 的主要开销。

---

### P2 · 精度账与类型过滤（依赖 P1 的数字）

- **先落红**：`internal/semantic/refs_precision_test.go`——在 `pms-fork` 高频名（`start`/`save`/`update`/`get`）上断言 references 过报率有界；当前必红。
- 实现：`collectRefs` 增加归属类型过滤（成员名 + 接收者类型可用时收窄；类型不可知时**保留并标注 `confidence:"low"`**，遵循 fail-fast 不加静默降级）。
- 出口：高频名召回不降、精度显著抬升，且 `cases.json` 基线不回退。
- 与 NB 的口径分叉要显式记录为 ADR：**此处故意比 NB 更严**（NB 认为过报是 right reach）。

### P3 · Agent 批量查询面 + 仓库地图

- **先落红**：`internal/agentapi/*_test.go` 断言批量语义（一次调用给 N 坐标 × M 方法）、结果 schema 稳定、token 预算字段；多根用例断言"两个 folder 各自的符号都可见且按根分组"。
- 交付：MCP server 或 `--query file.json` 批模式；`repo-map`（一方/三方分层 + 入口清单 + 每模块符号摘要）。
- **完整多根支持**（从 §11.4 拆出、字段名修复只是让它可达）：扫全部 `workspaceFolders`、每根独立缓存分区（现 `cacheKey` 只吃单根，[cache.go:34-40](file://~/Go/phpls-go/internal/lsp/cache.go#L34-L40)）、结果按根分组、跨根重名消歧、处理 `workspace/didChangeWorkspaceFolders`。这是仓库地图的前置：`legacy-cms-repo` 这类混合仓不先解决分区，地图会把 PHP 根和 TS/Go 根搅在一起。
- 出口：单任务工具调用次数从 O(坐标) 降到 O(1) 级。

### P4 · `callHierarchy` / `typeHierarchy`

> 分级依据见 §11.2：这两项原被 feature-plan §3 归入 v2，判据是"NB 也没做"。换轴后属**必做**——agent 追影响面吃的是 `incomingCalls`，不是 name-keyed references（§0）。

- **先落红**：xfail 用例 T2 与 H6（静态工厂接收者）作为验收靶。
- 交付：`initialize` 能力位 + `textDocument/prepareCallHierarchy`、`callHierarchy/incomingCalls`、`outgoingCalls`、`typeHierarchy/*`。
- 出口：`$this->task->start` 这类边在 P6 规则加持下可闭合。

### P5 · 静态诊断回路（Java 唯一可工具化优势的替身）

- **先落红**： fixtures 里造未定义符号、方法不存在、实参个数不符、抽象未实现 → 断言出诊断码。
- 交付：`internal/analyze` 规则集 + machine-readable 诊断码表 + CLI（`phpls-analyze --format json`），供 CI 与 agent 自检共用。
- 出口：agent 改完 PHP 能拿到 5 秒内的红绿信号。这是**终点最有价值的一项**。

### P6 · 框架规则层

> 成本比 feature-plan 估的低：基线侧已有 L2/L3 工具可直接移植，见 §11.3。

- **先落红**：以 §2.2 的 244 处与 ZenTao 的 1,084 处为靶集，逐族写断言。
- 交付：可配置规则包（`D('Admin/User')`→`Admin\Model\UserModel`；ZenTao `control->__get`→`<module>Model`；`m=&f=` 路由→action）。规则表来自实测枚举，**不凭记忆写规则**（先验证实际数据）。
- 出口：T2 从 xfail 转 pass。

### P7 · 索引新鲜度与增量同步

- **先落红**：外部改盘后 references 仍陈旧 → 用例红；Full-sync 大文件改动重扫成本超阈 → 基准红。
- 交付：`workspace/didChangeWatchedFiles` + `Reparse` 接 LSP 层 + 配置走 `initializationOptions`（保留 env 兜底）。

### P8 · 性能口径 · CI · 发布

- 交付：`.github/workflows`（`build vet test + regress` + 私有仓语料隔离）；冷扫/P95 基准入仓；单二进制跨平台构建；清 `tickets/` 跟踪；补 README（含"不需 build 即可索引"的定位）。
- 内存验收前先定口径：几个项目同开、多大仓库、多久稳定 RSS，再谈目标值。

---

## 9. 明确不做

详见 §11 的逐项重判——那里的结论是"哪些留 v2、哪些被旧轴判错"。此处只列**无论如何都不做**的：

- 不自研 formatter/range/onTypeFormatting：接外部 `php-cs-fixer` spawn 进程（基线侧 feature-plan 同一判断）。
- 不追 `semanticTokens/range`：NB 侧根本没实现 semanticTokens，Go 已有 full，是超集，边际价值最低。
- 不做 `declaration`（PHP 无头/实现分离，与 definition 重合）、不做 `codeLens`/`inlayHint` 的**显示层**（其底层推断随 P5 交付）。
- 不把 cases.json 通过数当终点 KPI 汇报。
- 不在 P1 结论出来之前投入 P4–P6 的实现代码。

---

## 10. 风险登记

| 风险 | 概率 | 处置 |
|---|---|---|
| P1 差分不显著（瓶颈其实在模型侧） | 中 | 就是设计目的——**花最小代价证伪**。止损路径已写明 |
| 金标构造成本高（人工核实 3 个胖任务） | 高 | 先只做 T2（3 处已知落点）+ T3；T1 取子集；宁可降级验收口径，不为凑数放宽判据 |
| agent 非确定性掩盖差异 | 高 | 每组 ≥3 次取中位数，报离散度 |
| 类型过滤引入漏报（P2 修精度砸了召回） | 中 | 召回与精度同图考核；fail-fast 标注 confidence 而非静默丢 |
| 私有语料泄漏（`~/PHP` 含真实业务码，本仓另有 4 个真实禅道文件） | 高 | 仓库必须保持 private；CI 与 fixture 一律脱敏；推送前逐条 review `git status` |
| 冷索引在本机不可用（8,454 文件） | 中 | P1 第 6 项专测，不达标则退回"仅一方代码目录索引 + 三方走符号名" |
| ~~`workspaceFolders` 字段名错（`url` vs `uri`）→ 多根分支恒不生效且零覆盖~~ | **已修** | §11.5：tag 改 `uri` + 一个 wire 用例（红→绿→负控→基线未变）。**完整多根支持仍欠**，归 P3 |

---

## 11. v2 判定重估（哪些真该推到 v2）

[feature-plan-full.md §3](file://~/Go/phpls-go/docs/feature-plan-full.md) 那份 9 项 v2 清单，是按**旧 KPI（对齐 NB + 人眼可见度）**判的。KPI 换轴后必须重判一遍——判错的两个方向都真实存在。

### 11.1 判定轴换了

```
旧轴：NB 做没做 × 编辑器里人眼看不看得见
新轴：agent 会不会消费这个出口 × 消费一次的成本

            agent 会用                        agent 不会用
        ┌──────────────────────────┬──────────────────────────┐
 人眼   │ ① 两头都值：先做          │ ② 只做显示层可延后        │
 也会用 │ callHierarchy/typeHier.  │ inlayHint / codeAction    │
        │ didChangeWatchedFiles    │ codeLens(显示) / resolve   │
        │ 多根 workspace ★         ├──────────────────────────┤
        │                          │ ④ 纯人眼，永久低优先       │
        ├──────────────────────────┤ semanticTokens/range      │
 人眼   │ ③ 只做数据出口：拆开做    │ (编辑器侧 Go 已是超集)     │
 不用   │ repo-map / 批量 refs     │ declaration / 自研format   │
        └──────────────────────────┴──────────────────────────┘
  ★ = 旧轴判为"超 parity 可不做"，新轴下是正确性 bug（见 §11.4）
```

判据落到一句话：**凡"数据"被 agent 消费的，数据出口进 P1–P8；只有"显示层"被消费的，留 v2。**

### 11.2 逐项重判

| 项目 | 旧判定(feature-plan §3) | 新判定 | 落点 | 重判理由 |
|---|---|---|---|---|
| `callHierarchy` | v2 再做 | **升档必做** | P4 | 它进 v2 的理由是"NB README:162 自己承认尚未实现"→ 被当成超 parity。但 agent 追影响面要的就是 `incomingCalls`；旧轴以"编辑器有没有这个菜单"为尺，判错 |
| `typeHierarchy` | v2（低成本可补） | **升档，与 callHierarchy 同批** | P4 | 改基类方法波及哪些子类，是 agent 重构的主要事故区；与 callHierarchy 共用 S3 符号图，增量成本近零 |
| `workspace/didChangeWatchedFiles` | 未列入 §3 | **升档必做** | P7 | 对编辑器是体验，对 agent 是**正确性**：拿过期引用集改写 |
| `workspace/diagnostic` | 未列入 §3 | **并入 P5** | P5 | NB 侧已有（[PhpLspServer.java:171](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java#L171)），Go 缺。agent/CI 要的正是"一次拉全仓诊断" |
| 多根 workspace | 未列入（当前"只取第一个 folder"） | **升档，且 P3 前置** | P3 | 见 §11.4：这不是"少做个功能"，是**索引根本没建起来** |
| `codeLens` | v2 | **拆两半**：数据出口 P3，显示层 v2 | P3 / v2 | "每符号引用数"是 agent 排优先级的依据；渲染成编辑器上方小字只有人用 |
| `formatting` | 不建议自研 | **维持不自研，但改判用途** | P5 附属 | 外部 `php-cs-fixer` spawn 一下即可。新用途：agent 改完跑一遍做**风格归一 gate**，属 P5 红绿信号的一部分，成本仍是"接进程"级 |
| `declaration` | v2 低成本 | **保持 v2，接近永久** | v2 | PHP 无 header/impl 分离，与 definition 语义重合。再入条件：做 C 扩展 stub 或混编 JNI 式边界时 |
| `completionItem/resolve` | 未列入 §3 | **保持 v2；agent 侧判为反目标** | v2 | 两段式补全是为人眼省流量；agent 要一次给全且批量。再入条件：仅当接 VSCode 类编辑器且 detail/doc 生成成本实测过高 |
| `inlayHint` | v2 中成本 | **拆两半**：推断引擎随 P5 建，显示层 v2 | P5 / v2 | 参数名 + 返回类型推断本就是 P5 诊断的中间产物；把它画进编辑器是另一件事 |
| `codeAction` | v2 中成本 | **保持 v2，绑 P5 之后** | v2 | quick fix 依赖 P5 的诊断码表；且 agent 自己会写代码，quick fix 对人类价值更高。再入条件：P5 码表落地后按码逐条补高频项 |
| `semanticTokens/range` | 未列入 §3 | **保持 v2，最低优先** | v2 | NB 侧根本没 semanticTokens（[PhpLspServer.java](file://~/Java/phpls-netbeans/server/src/PhpLspServer.java) 无该分支），Go 已有 full 即超集；agent 不渲染颜色 |
| `documentHighlight` / `foldingRange` | 建议 v1 补 | **已落地，无需再判** | 已完成 | 注册于 [server.go:84](file://~/Go/phpls-go/internal/lsp/server.go#L84)/:89 |

### 11.3 一项被低估的成本：P6 的现成资产

旧清单里 E7 魔法分发标的是"高难度、S9 切片"。但基线侧**已经把 L2/L3 做出来了**，可直接移植：

```
~/Java/phpls-netbeans/README.md:5    "L1 规则推断 + L2 调用点收割 + L3 运行时验证"
                            :26              tools/ = L3 运行时学习工具
                            :146-152         python3 tools/inject_probe.py inject
                                             python3 tools/harvest_dispatch_log.py → var/magic-dispatch.tsv
                            tools/inject_probe.py        61 行
                            tools/harvest_dispatch_log.py 50 行
```

```mermaid
flowchart RL
  L3["L3 运行时探针（已有 61+50 行脚本）<br/>真实跑一次，收 magic-dispatch.tsv"] --> L2["L2 调用点收割<br/>哪个魔术名实际解析到哪个类"]
  L2 --> L1["L1 规则表<br/>把已观测的边固化成规则"]
  L1 --> IDX2["索引注入边<br/>（闭合 §2.3 的 start 断链）"]
  style L3 fill:#d5f5e3
  style L2 fill:#d5f5e3
```

⇒ P6 从"逆向 ThinkPHP/ZenTao 约定然后猜"降级为"把已收割到的边固化成表"。这同时满足两条既有纪律：**禁止连续猜测**（先有观测数据再写规则）、**fail-fast**（观测不到的边不编）。§2.2 的 244 处 + ZenTao 的 1,084 处靶集因此都有 ground truth 可对。

### 11.4 重判时发现的一个实际缺陷（发现时只登记，经裁定后修）

多根 workspace 在旧轴上连清单都没进（"NB 也没做"）。查代码发现它不是"少个功能"，是**一条永远走不到的分支 + 零覆盖**：

[internal/lsp/server.go:107-109](file://~/Go/phpls-go/internal/lsp/server.go#L107-L109) 修复前声明的是 `json:"url"`：

```go
WorkspaceFolders []struct {
    URI string `json:"url"`      // LSP 规范字段名是 uri —— 修复前
} `json:"workspaceFolders"`
```

LSP 规范字段名是 `uri`，不是 `url`（[LSP 3.17 §Workspace Folders](https://microsoft.github.io/language-server-protocol/specifications/lsp/3.17/specification)：`export interface WorkspaceFolder { uri: URI; name: string }`）。
于是 [server.go:118](file://~/Go/phpls-go/internal/lsp/server.go#L118) 的 `roots[0].URI != ""` 对任何合规客户端都恒假 → **恒回落 `rootUri`**。叠加"只取第一个 folder"，后果是：

- 混合仓只索引一个根。`legacy-cms-repo` 正是这种形状（`legacy-cms/` PHP 353M + `daitou-agent/` TS/Go/Py 524M + 4 个前端目录）。若客户端以 folder 形式上报，Go 侧拿到的根可能压根不是 PHP 那个。
- 覆盖为零：`grep -rn workspaceFolders internal/lsp/*_test.go testdata/` → 无命中；[wire_regress_test.go:37](file://~/Go/phpls-go/internal/lsp/wire_regress_test.go#L37) 只喂 `rootUri`，所以这条分支从未在真线上被驱动过——与 `didOpen` 哑火那次是同一类盲区。

⇒ 这恰好是"先拿可测性"能白捡的一分：一个喂 `workspaceFolders` 的 wire 用例就会立刻红。

**裁定（已定）：拆两半，不在 P3/P7 之间二选一。**

| 子项 | 归口 | 状态 |
|---|---|---|
| 字段名 `url`→`uri`（让 folder 分支可达）+ 优先级用例 | **P1 附带** | **已完成**，见 §11.5 |
| 多根**完整支持**（扫全部 folder、每根独立缓存、结果按根分组、跨根重名消歧） | **P3**（仓库地图的前置） | 未做 |

理由：字段名修复是"死分支复活"，一行 + 一个用例，属 P1 可测性范畴；完整多根是索引/缓存分区的结构改动（`cacheKey(s.root)` 按单根哈希，[cache.go:34-40](file://~/Go/phpls-go/internal/lsp/cache.go#L34-L40)），归 P3 才有意义。**不修字段名，P3 的仓库地图会建在错误的根上。**

### 11.5 字段名修复的执行记录（红→绿→负控）

**新增用例**：[internal/lsp/server_test.go](file://~/Go/phpls-go/internal/lsp/server_test.go) `TestInitializeWorkspaceFoldersWins`——走真实 stdio 线（不走内部方法，否则复现不了当年的哑火盲区）：

- `rootUri` 指向 dirB（内含 `OnlyInRootB`），`workspaceFolders[0].uri` 指向 dirA（内含 `OnlyInFolderA`）；
- 三条断言：`s.root == dirA`、`indexedClass("OnlyInFolderA")` 为真、`indexedClass("OnlyInRootB")` 为假（证明没回落去扫 rootUri）。

**执行序**：

| 步 | 结果 |
|---|---|
| ① 先落红（未改实现） | FAIL：`root="…/002" want="…/001"` —— 红因与缺陷一致（恒回落 rootUri） |
| ② 改 [server.go:108](file://~/Go/phpls-go/internal/lsp/server.go#L108) tag `url`→`uri` | PASS |
| ③ 负控：把 tag 改回 `url` | 重新 FAIL，同一断言行 |
| ④ 还原 | PASS；`git diff` 确认 server.go 仅 1 行变更 |
| ⑤ 全量回归 | `go test ./...` 全绿；基线三项逐字未变：internal `pass=166 fail=0 xfail=1 total=167`、wire `pass=163 fail=0 xfail=1 xpass=0 asserted=164 totalCases=167`、倒排等价 `files=32 words=1109 postings=3271 全部命中`；`gofmt -l` 归零、`go vet ./...` 无输出 |

**遗留（不在本次提交范围）**：`workspaceFolders` 变化通知 `workspace/didChangeWorkspaceFolders` 未处理；缓存仍按单根哈希。随 P3 完整多根一并做。

---

## 12. 下一步（待批准）

P1 七项交付物状态见 §8 末「交付物状态」：**代码侧全部落地**（probe、金标、打分器、汇总器、自检、stats 出口、字段名修复），
**结论侧只到"不可判定"**（§10）。所以 P1 剩下的不是写代码，而是买测量力。

摆在面前的三选一，我**建议第 1 项**：

| 选项 | 内容 | 代价 | 风险 |
|---|---|---|---|
| ① 追加一轮补测（推荐） | 只跑 T1，每组 5 rep；金标用答案无关的 320 条再扫描候选扩分母；新增 T4 文本错配题 | 约 10 个子 agent 会话，无代码改动 | 可能仍不可判定，但至少能把"噪声"和"效应"分开 |
| ② 直接放行 P2 | 按 §10 的桥质量取证（refs 68:1 噪声、symbol 被 vendor 淹没、definition 回到 docblock）先做类型过滤与词表治理 | 3–5 天实现 | 出口判据没达标就开工，等于用直觉替代测量——正是 §0 反对的 |
| ③ 按字面止损 | 三条出口判据全未满足 → 收敛为编辑器 parity | 无 | 用 n=3、且 T2/T3 本就无判别力的数据做不可逆决策 |

选 ① 需要点头的是"再花一轮 agent 会话"；选 ② 需要先修订出口判据（把"召回 +20pp"改成
"召回持平下候选规模 ≤ 裸组 ×0.3"，理由见 §9 第 2 条），判据改动是**不可逆决策的地基**，我不擅自改。

本次改动（`cmd/phpls-probe` 汇总层与 scope 轴、金标 v2/scope 标注、AB-PROTOCOL、本文）按 §7.6 分笔提交，
**只在 phpls-go 本地提交，不推送**（推送未获授权）。

---

## 13. 第二轮补测结果（2026-12-18）：三条出口判据全不满足，且这次是可引用的阴性

用户选 §12 的 ①。跑了 16 个子 agent 会话（T1 5 rep × 2 组 + T4 3 rep × 2 组），
产物：`testdata/agent/results/2026-12-18-round2/`（数字/账本/基准）、`testdata/agent/prompts/`（逐字提示词）、
`golden/T1.v3.json`（答案无关金标）、`golden/T4.json`（同名异表题金标）。答案原文按私有纪律留在仓外
`~/Go/phpls-ab-runs/2026-12-18-round2/`。

### 13.1 数字

| 任务 | 组 | recall 中位 [min,max] | precision | 轮数 | token | 墙钟 | Δ 与显著性 |
|---|---|---|---|---|---|---|---|
| T1（gold-v3，113 点，n=5） | bare | 0.8850 [0.7345, 0.9115] | 1.000 | 84 | 11.90 M | 430 s | — |
| | bridged | 0.8673 [0.7522, 0.9115] | 1.000 | 91 | 11.04 M | 472 s | **−1.77pp，置换 p=0.98（不可区分）** |
| T4（13 点，n=3） | bare | 1.000 [0.9231, 1.000] | 1.000 | 20 | 1.40 M | 118 s | 0.00pp，verdict `no measurable difference` |
| | bridged | 1.000 [1.000, 1.000] | 1.000 | 29 | 1.38 M | 164 s | 轮数比 1.45 / token 比 0.98 / 墙钟比 1.39 |

三套金标同号（v1 88 点 Δ 0.00pp、v2 111 点 Δ −1.79pp、v3 113 点 Δ −1.76pp）→ 差分不依赖金标版本。
有效性闸门全绿：打分器与汇总层自检通过、`REGRESSION pass=166` / `WIRE pass=163` 本轮复现、裸组答案零桥泄漏、开销账本 16 行齐（全 `source=usage`）。

### 13.2 最有信息量的一条：桥没有独占信息

逐金标点交叉（113 点）：**只有带桥找到 = 0 点**；只有裸组找到 = 2 点；两组都漏 = 6 点；
命中并集 bare 107 / bridged 105。桥在本任务上**一个额外落点都没挖出来**，成本还略高。
这不是"桥算错了"，而是"桥给的信息裸组用 grep+回读也拿到了"——见 13.3 的机制解释。

### 13.3 机制：为什么这类语料上语言服务对 agent 无边际收益

三条实测支撑，且都指向同一个结论——**瓶颈不在符号解析，在候选面规模与判定成本**：

1. **胖 PHP 的一方代码面其实很小，且高度模板化**。legacy-cms 8,454 文件里 in-tree vendor 占 59%，一方仅 362 文件（§2）。
   一方代码里 `sn` 相关落点 113 个、同名访问器调用点仅 25 个，`grep -rn` 一次就能枚举完，
   而接收者赋值普遍在调用点 **1–2 行内**（T4 的 13 个 gold 全部如此）→ 逐行回读的代价低于误收返工。
2. **agent 的裸跑已经自带"穷人版类型推断"**。T4 六个会话（含三个裸组）都自发用
   "回读本函数最近一次 `$model = new X` + 用文件头 `use` 解析 FQCN + 读 `$tableName`" 这条链路，六/六 结论与金标一致。
   工具能给的是**权威跳转**，但跳转的增益被"候选面小到可以全读"吃掉了。
3. **桥当前的两处过报正好抵消掉它自己的增益**（本轮复现，见 AB-PROTOCOL 第二轮增量第 5 条）：
   `references` 按符号名聚合不做接收者过滤、位置查询不排除块注释内代码。
   带桥会话 4/4 主动报告"照单全收就会把 recharge_order 误算成 order"，它们是靠**回读原文**纠偏的——
   也就是说本轮量到的"带桥"其实是"带一个需要人工兜底的噪声源"。

**性能不是理由**：冷扫 legacy-cms 4.47 s / 峰值 RSS 785 MB，zentao 1.68 s / 177 MB，查询 P50 0–10 ms、P95 ≤ 20 ms（`bench_*.json`）。
索引既快又省，却没有换来任务级收益 ⇒ 投入方向错，而非实现质量差。

### 13.4 本次测量能说什么、不能说什么

能说：**在当前桥质量、当前题型族（字段影响面 / 同名归属）下，语言服务对 coding agent 的任务级理解没有可测收益**（n=5/3，尺子校验过，成本同图考核）。

不能说（三条边界，避免过度外推）：

- 不能否定 P6 框架规则层的价值。本轮所有题的断链面都很浅（魔术派发在 legacy-cms 一方代码约 3 处/千行，§2）；
  "规则表封闭集"真正能证明自己的题型是 **`D('X')`/`M('x')` 字符串派发跨目录**，本轮没测。
- 不能否定跨仓库/超大候选面场景。T1 的候选面 846 行已经让裸组跑到 84 次工具调用 / 11.9 M token；
  若候选面再大一个数量级（真·十万行级一方代码、或 vendor 不可区分），成本曲线可能反转。**本轮结论仅适用于一方代码 ≤ ~400 文件的胖项目。**
- 不能否定 P5 静态诊断回路。§1 第 2 条（编译回路的红绿信号）是路线图里价值最高的一项，本轮**一题未测**；
  T1–T4 全是"读代码找落点"，没有"改完代码判断有没有改坏"。

### 13.5 建议（待用户拍板，判据与方向我都不擅自改）

预登记的止损条款已触发（三条出口判据全不满足，且这次不是样本不足）。据此**建议**：

| 选项 | 内容 | 代价 | 我的判断 |
|---|---|---|---|
| **A 按字面止损（推荐）** | agent 方向（P2–P4/P6 的"为 agent 而建"部分）停投；项目收敛回"够用的编辑器 parity"，保留 probe/harness 作回归资产 | 无 | 证据支持：0 独占点 + 三项成本比 ≈1.0 + p=0.98 |
| B 只换题型再测一轮 | 保留判据，改测 P5 回路（改完出红绿）与 P6 字符串派发跨目录题 | 再 6–10 会话 | 若心里真正想要的是"agent 改老 PHP 不出事"，这是唯一还没证伪的路；但它已经是**新命题**，应另立判据，不该续用 +20pp 这条 |
| C 先修桥再重跑同题 | 做 references 接收者过滤 + 注释排除（P2 的精华两项），期望桥从"噪声源"变成"权威源" | 3–5 天实现 | **不建议**：13.2 显示桥的独占信息为 0，修精度只是把 0 修成 0；且这正是 §12 里被否掉的"用直觉替代测量" |

无论选哪项，本轮已产出的两条**缺陷应转入 parity 线**（与 agent 方向无关，编辑器侧同样受害）：
注释块内代码被 position 查询解析、`references` 无接收者过滤。前者建议进 `cases.json` 作 xfail 用例（需先按 §7 出改动 spec）。

## 14. ADR：`references` 在成员位点与 NB 刻意分叉（2026-12-18）

**状态**：已采纳（随 `docs/spec-typed-member-refs.md` 落地）。

**背景**。NetBeans 的 find-usages 对成员名走**整词全reach**：在 `Order::oneBySn` 上查引用，
会把 `RechargeOrder::oneBySn`、`PolicyCombination::makeSn` 这类同名异表成员一并返回。
这不是 NB 的 bug，是它的设计取向——宁可多给不漏给（"right reach for a global identifier"）。
本项目此前按 NB parity 口径复刻了这套行为，并用 `testdata/cases.json` 钉住。

第二轮 agent A/B（§13）里，桥（`cmd/phpls-probe`）把这套过报原样递给 agent：4/4 个带桥会话主动抱怨
"照单全收会把 recharge_order 的行误算成 order 表"，桥因此从信息源退化为噪声源。

**决策**。分叉只开在一条窄缝上，其余面保持对齐：

| 位点类型 | NB | 本项目（本轮起） | 理由 |
|---|---|---|---|
| 全局标识符（类名 / 函数名 / 常量名） | 整词全reach | **不变**，仍整词全reach | 这类名字全局唯一性高，过报即正确；parity 用例 `refs-global-identifier-unchanged` 钉住 |
| 成员位点（`->` / `?->` / `::` 之后） | 整词全reach | 按**宿主类家族**（自身+祖先+后代）过滤，解不出类型 **fail-open** 保留 | 同名跨类是胖 PHP 的常态，agent 需要的是"这个表的调用点" |
| 关键字位点（`function` / `public` …） | 返回全仓该词 | 返回空 | 关键字上无语义可答；实测一次吐出约 34MB |
| 惰性位点（字符串 / `//` / 普通 `/* */`） | 不解析 | 返回空；**docblock `/** */` 例外**保持可查 | 死代码不该被当成活引用；`@var` 注解是写给人和工具看的 |

**代价与边界**。
- `xpass=0`、原 166/163 基线逐字保住；parity 面没有为了让测试过而被改动（§7 铁律）。
- 编辑器侧同样受益：同一份 `collectRefs`，一份索引三条出口（§6 目标态），没有给 agent 单开判定。
- 降级必须可见：`$/phpls/stats` 新增 `typedRefQueries/Skipped/Dropped/keywordRefRejects`，
  候选面超预算时退回整词面并计数，不静默。
- 已知残留：接收者链依赖类型定型，`=>` 箭头曾断链（已修，见 §3.5 of the spec）；
  形参无注解、多态重赋值等场景仍走 fail-open，即**精度换召回的边界由 fail-open 守住，宁可多报不可漏报**。

**对 agent 路线的影响**。本轮修复使"桥=噪声源"这一条指控在 `references` 面上不再成立；
但 §13.2 的独占信息为 0 仍是未证伪的怀疑，故 C 路线的成败只由 §6 预登记的三条判据说话，不因本 ADR 追加解释。

## 15. 第三轮结果（2026-12-18）：噪声修平了，独占信息仍是 0，按 §6 转 A

C 路线（§13.5 选项 C：先修 `references` 精度再重跑同题）已跑完，全过程与逐点数落在
`testdata/agent/results/2026-12-18-round3/README.md`。此处只记判定与机制结论。

**同口径对照**（T1 用 gold-v3 113 闭合集、`-kinds definition,read,write,call -tol 2`；T4 用 13 闭合调用；
提示词逐字沿用第二轮，仅换工作目录；桥侧二进制含 §3.5 修复）。

| | 第二轮 | 第三轮 |
|---|---|---|
| T1 Δrecall 中位 | −1.76pp（`bare recall higher`） | **0.00pp**（`tie`；均值 −0.88pp，置换 p=0.816） |
| T1 桥组 precision 中位 | 1.000 | 1.000 |
| T4 Δrecall 中位 | 0.00pp（双方 13/13 打满） | 0.00pp（同上） |
| 桥独占金标命中点 | 0 | **0** |

**止损判据**（`docs/spec-typed-member-refs.md` §6，阈值未动，逐行对表）：
① 桥独占 ≥1 → **不满足**，且该行自带独立止损条款"若仍为 0 ⇒ 判定信息增量不存在，回到 §13.5 选项 A，不再追加轮次"——本轮直接命中该条；
② Δrecall 中位 ≥+5pp → **不满足**（0.00pp），与①构成"同时不满足"的第二重止损；
③ 轮数/token ≤ 裸组 ×0.85 → T1 点估计满足（tokens 0.714 / tool_uses 0.768，p=0.11/0.19），T4 不满足（1.05 / 0.97）。
③ 是本轮唯一没落空的轴，但它的原意是"质量提升但成本不降"的反面登记——**成本降了、质量没升**，
语义只是"更省力的 grep"，够不到终局目标（§1）要的"grep 到不了的理解"。**故选 A 止损**，③ 作为残值留档，不据此开新一轮。

**机制结论：桥独占为 0 的瓶颈在可达路径，不在过滤精度。**
修好之后 `references` 落在访问器定义上，是本轮唯一一条能一次给出双方都漏的金标点的查询
（`app/insurance/Model/Order.php:647` → 3 hits / 50ms，含 T1 共漏的 `OrderHandle.php:189`、`OrderLogic.php:301`）。
但桥组会话走不到这一步：`workspace/symbol` 对方法名一律返回空（`makeSn`/`makeCheckSn`/`oneBySn` 均 0 hits，类名 `RechargeOrder` 16 hits），
"访问器名 → 定义 → 引用"的第一环就断，agent 只能退回 grep，新修的引用面在真实任务里没被触发过。
配套：裸独占的 2 点（`'sn' => $lk,`）也是"想到了就搜到"的形状——本轮残差全部落在**枚举穷尽度**轴，
而桥的优势轴是**类型归属**轴，这套题目在两轴上不重叠。

**若日后重启，唯一值得先做的切片**（不排期、不启动，仅登记）：把成员名变成可发现入口
（方法级 `workspace/symbol`，或自定义 `$/phpls/members?name=`），并配一类**grep 确实判不动**的题型
（跨表同名 + 继承链 + 变量重赋值，且正例数量不足以靠穷举蒙对）。
否则再修引用精度，也仍然只是在打满的题上把 0 修成 0。

**报账不修**：`workspace/symbol` 被 vendor SDK 淹没 + 200 硬截断（≥2 个桥组会话共同抱怨）；
某会话自报"references 退化成上百条 5 字符宽区间"在真实位点复测为 **3 hits / 宽 18 / 44ms**，按不可采信自报记；
0 基/1 基行列混淆仍在发生。

## 16. 第四轮结果（2026-12-18）：可达性缺口已补上，但本轮是无效测量，不是证伪

用户在 §15 止损后明确「坚持 agent 方向，把需要的特性加上来」，并授权在非标准入口/出口字段上做协议扩展
（`docs/spec-agent-protocol-extensions.md`）。§15 登记的那个唯一待做切片——把成员名变成可发现入口——
已实现为自定义出口 `$/phpls/members`（`$/` 前缀是 LSP 基础协议保留位，`experimental` 能力位公示，
`workspace/symbol` 的 NB 对等口径不动）。第四轮（T5）就是带着这个入口跑的。
全过程与逐点数落在 `testdata/agent/results/2026-12-18-round4/README.md`。

**数字**（legacy-cms / `Acme\Insurance\Model\Order::generateQueryParams`，金标 closed call 29，
`-kinds call -scope closed -tol 2`，开销全部取平台 usage、零 meta 混算）：

| | 第三轮 | 第四轮 |
|---|---|---|
| 桥能否从成员名直达引用面 | **否**（`workspace/symbol` 查方法名恒空） | **是**（`$/phpls/members` → wordFace 212 / refs 31 / 267ms） |
| 桥组是否真的用了桥 | 否，退回 grep | 是，三次独立剔除同一条假阳性并交叉验证 |
| 桥独占金标命中点 | 0 | **0** |
| Δrecall 中位 | 0.00pp（p=0.816） | **0.00pp（p=1.000，两组均退化点质量）** |
| 成本中位（uses / tok / 墙钟） | T1 0.714× tok | 裸 51 / 5.11M / 304.5s；桥 46 / 3.22M / 181.2s（tok 0.631×、墙钟 0.595×、uses 0.902×） |

**判定：按 `spec-agent-protocol-extensions.md` §6 停止规则，①②同时落空本应触发"第二次证伪 → 转 A 冻结 agent 特性"。
但本轮数字不可对外引用为"桥无价值"，它踩了两个设计错误，①②在开跑前就注定落空：**

1. **判别力预检用错了预测量。** 我认的是「候选面/答案面 = 252/29 ≈ 8.7，远优于 T4 的 1.9」。
   实际裸组三次全部 29/29 顶满。比值只说明**候选不等于答案**，不说明**裸组在行级判不动宿主**：
   这 29 个答案点形状一致——接收者变量在**同一函数内 30 行**里被 `new Order` 赋值，`grep -rn` 拿到 252 处后
   逐个读 5 行上下文就能定宿主。正确的预测量应是「答案点里有多少需要跨函数/跨文件回溯定宿主」，本题该数为 **0**。
2. **金标落在了被测输出的子集里。** 冻结时已知 `bridgeMissed=[]`（桥 31 条 = 金标 29 + 声明行 + 1 条形参 fail-open）。
   「桥独占 ≥2」在开跑前就结构性不可满足。**我在看到"桥漏 0"这个数字之后仍然批准开跑**，这是流程失误。
   闸门已前置进 AB-PROTOCOL「第五轮起的判别题闸门」：开跑前桥漏必须 ≥2，否则换题，不进会话成本。

**这一轮真正买到的东西（不是差分，是两条机制确认）：**

- §15 的瓶颈假设**成立且已被解除**：入口通了之后，桥组会话确实把 `refs.dropped` 当证据在用
  （三次独立抓到并剔除 `InsurerClaimController.php:52`，理由一致且正确：无类型形参 `$model` 的实参唯一来自
  `new InsuerClaim()`，而 `Model\InsuerClaim:241` 自定义同名方法；rep1/3 还用 `textDocument/definition` 在该点返回 null 交叉暴露）。
  ⇒ **桥的 fail-open 泄漏被答题方自愈了一次**，说明 agent 在复核引用面而不是照抄桥。这是 §8 步骤 4
  （`Location._phpls.basis` / `Hover._phpls` 溯源字段）要放大的行为：把"agent 自己想起来要验"变成"出口直接写明这条落点凭什么"。
- 排除轴（同名异宿主 / 注释 / 文档行 / 声明行）口径写得清楚，裸组主动记录了排除决定且与金标一致，**无争议**。
  按「同一 order 表」口径（T4 用过）答案面会变 32 且需判 `Base\Order` 兄弟类归属，判别力会回来——
  但那是**换题**，属另一轮，另立判据。

**基线状态**（本轮复现）：`REGRESSION pass=188 fail=0 xfail=1 xpass=0 total=189`、
`WIRE pass=185 fail=0 xfail=1 asserted=186 totalCases=189`；§5 的 `$/phpls/members` 用例组与三项打分器自检全绿。

**下一步（待用户判，我不擅自改判据也不擅自宣布"再来一轮"）**：
(a) 执行 §6 停止规则转 A、把 agent 特性冻结在 `$/phpls/members`；
(b) 认定本轮为无效测量，按新闸门换题（跨函数回溯 ≥3 点 + 桥漏 ≥2）再跑一轮；
(c) 先做 §8 步骤 4 的溯源字段（spec 已写完，代码未动），它同时是 (b) 的题型素材来源——
    `basis` 一旦显式化，"哪些落点是类型判出来的、哪些是 fail-open 放行的"就能直接出题，
    不必再从答题会话的行为里反推。

### 16.1 选了 (c)：步骤 4 已落地（2026-12-18），并新出一条桥可用性缺口

用户判 (c)。`Location._phpls.basis` 五值 + `Hover._phpls` 已实现、验收 4 例 + 2 unit 全绿、
负控 V1–V8（V5 拆 a/b）跑完并回填 `spec-agent-protocol-extensions` §5.1/§5.2/§3.2.4/§8。
基线由 `189/188/186` 变 **`REGRESSION pass=192 fail=0 xfail=1 total=193` /
`WIRE pass=189 fail=0 xfail=1 asserted=190 totalCases=193`**（新增全是溯源例，取舍判定逐字未动）。

**跑数时抓到的新事实（比字段本身更要紧）**：legacy-cms 上同一个**调用锚**
（`LegacyDeptController.php:74` 的 `$model->pagingQuery`），
- 未 `didOpen` → **205 hits 全 `whole-word`、`typedRefQueries=0`**；
- 已 `didOpen` → **9 hits（typed 4 / fail-open 3 / family 1 / anchor 1）、`typedRefDropped=196`**。

根因是 `memberHost` 在调用侧要求 AST 在场（[typed_refs.go:69-70](file://~/Go/phpls-go/internal/lsp/typed_refs.go#L69)），
扫描态文档直接降级成整词面；声明侧不受影响（`declaredMemberHost` 走 `FileIndex.Entries`）。
⇒ 对第五轮的含义：**桥组若不调 `didOpen`，`_phpls` 只能诚实说"这是词面"**，
溯源字段在调用点上的价值被这条闸门吃掉一大半。两条处置待判：
①让调用侧借用 `candDocFor` 的"临时解析、用完即 Close"（属**判定变更**，205→9，须另开一片自带新例）；
②第五轮派生法里给桥组明确"先 didOpen 再问 references"（但这与 §8 步骤 4 的 AB-PROTOCOL 待决项叠在一起，
说明书每多一条，判据①的归因就从"桥的能力"往"桥 + 说明书"移一格）。
取证与原始输出：`testdata/agent/results/2026-12-18-round4/basis-evidence.txt`。

**16.1 的处置（2026-12-18 13:13 用户判）**：客户端容忍补验**先不做**（§3.2.4 的 flag 语义保持"服务端会发这个键"）；
调用锚 AST 闸门**要修**，已连同两条独立切片一起派工，写边界与用例见
`spec-agent-protocol-extensions.md` §8 末尾的第 6–9 步表。
其中第 8 步（表名→宿主模型 1:N 索引）是**第五轮题型的关键依赖**：
T4/T5 那一族"同名方法到底属于哪张表/哪个模型"的问题，今天只能靠 agent 自己回读几十个文件，
桥给不出归属——这正对应 §16 判定里"桥独占 0"的机制缺口之一，
比再修一遍引用精度更接近"grep 到不了的理解"。


### 16.2 第 6–7 步落地：调用锚 AST 闸门 + 一条被打死进程的递归（2026-12-18）

**① 调用锚 AST 闸门（第 6 步）已修。** `memberHost` 在 `d.f == nil` 时改为借用
`anchorDocFor → candDocFor`（缓存进 `rs.cache`，释放走既有 `refSession.close()` 抽干环），
不新增释放代码、不调 `ensureDoc`、不写 `d.f`。legacy-cms 闭包锚 `LegacyDeptController.php:73:33`
由 `205 hits 全 whole-word / typedRefQueries=0` 变 `9 hits（typed4/fail-open3/family1/anchor1）/ dropped=196 / 248ms`，
与"手工 didOpen 后"的结果逐字节一致；14 锚压测 post-closed == pre-open 14/14。
`refSessionsOutstanding` 归零，索引侧水位（docs/openDocs/terms/postings/srcBytes）不变。
spec 与负控 N1–N7b 见 `docs/spec-anchor-ast-gate.md`、`/tmp/anchor-ast-gate-evidence/`。

**② 修闸门当轮就撞上一条可用性缺陷，且它就在被放大的那条边上。**
`references` 在 zentao `module/user/control.php:679`（`->fetchAll('id')`）直接
`fatal error: stack overflow`——`...4301724 frames elided...`，`off` 与 `lo/hi` 全程恒定，
不是链条长而是**不动点**：`assignment` 按"就近绑定"选中 `$comments = $comments->fetchAll(...)`
这一行自身，右值头段又是 `$comments`，于是 `chainOrigin ⇄ localTypeOf` 无出口互递归。
Go 栈溢出是 fatal error，`recover()` 拦不住 ⇒ 进程消失，同连接后续请求全变 `broken pipe`，
桥侧只能报 `{"error":"EOF"}`。10 行 fixture `testdata/fixtures/selfrec.php` 独立复现同形崩溃。
修法与选型（DFS 灰集 vs 深度上限 vs recover）、负控 N1–N4 见 `docs/spec-chain-recursion-guard.md`：
改后 zentao 那条 **440ms 返回 732 条**、fixture `ms=0 n=3`，两侧连接均存活。

**基线由 193 例升到 194 例**：`REGRESSION pass=193 fail=0 xfail=1 total=194` /
`WIRE pass=190 fail=0 xfail=1 asserted=191 totalCases=194`（增长链 179→182→189→193→**194**，每片只增不破）。

**③ 顺带纠一个我自己报错的数（测量工具未修就报准确率的老坑，第三次）。**
§16.1 之后我跑的"hover 轴产出"样本报过 `null=60 (37.5%) / decl==recv=92 / decl!=recv=8 (5%)`。
复查 `/tmp/hover_sweep.err` 发现**第一个样本的 server 也是被上面这条递归打死的**：
160 条里第 110 条（`app/insurance/Model/Policy.php:460:29`）起 `EOF`，其后 51 条全是 `broken pipe`，
而我的分类脚本把 `result` 缺失等同于"hover 为空"——**真实是 9 条 null（8.3%），37.5% 是崩溃假象**；
`decl!=recv` 的比例同样该按有效应答重算。
**守卫版重跑 160 样本（seed 20261218，连接失败 0 条）实测**：
`null=16 (10.0%)`、`decl==recv=133 (83.1%)`、`decl!=recv=11 (6.9%)`，
且这 11 条的 `declClass` **全是 `Think\Model`**（框架基类声明、具体模型接收）——
即 `Hover._phpls` 在 legacy-cms 上是一个**近乎退化的信号**：唯一能报出的"声明位≠接收者"形态就是 ThinkPHP 继承。
400 样本（seed 777）重跑中，`/tmp/hover_s2_guarded.out`；旧数 `37.5% / 5%` 不再引用。
取证输出：`testdata/agent/results/2026-12-18-recursion-guard/hover-remeasure.txt`。
**⚠ 该 400 样本重跑从未产出数字**：它在 open 阶段就死锁了，根因见 §16.3。上一条"重跑中"作废。

### 16.3 第二批测量工具的第二处缺陷：probe 与服务端的 stdio 互锁（2026-12-18）

> **已修复（2026-12-18 14:18，`docs/spec-probe-stdio-drain.md` 落地）**：probe 侧加了常驻
> `readLoop`，通知帧持续消费、按 id 投递响应、孤儿帧计数。端到端重放原始故障形态
> （真实语料 350 个**纯 didOpen** + 末条 hover）：`rc=0 / 6 秒 / 351 行输出 / 0 错误`，
> stderr 记账 `publishDiagnostics=350 bytes=64075 orphanResponses=0`。
> 因此本文里"批跑必须交错 open 与查询"的规避手法**作废**，不再是对测量有效性的要求；
> 但"输出行数 == 命令数"这条自检**保留**——它是发现该类缺陷的通用手段，不是本缺陷的补丁。
> 复验记录：`testdata/agent/results/2026-12-18-probe-drain/main-verification.md`。

`/tmp/hover_s2_guarded.out` 停在 318 行、11 分钟零字节增长，两个进程都活着但 CPU 几乎为 0。
`kill -QUIT` 取到的 goroutine dump（`/tmp/hover_s2_guarded.err`）把链条钉死在：

```
jsonrpc.(*Server).Serve  server.go:106 → dispatch :134
  → lsp.(*Server).onDidOpen  server.go:199 → publishDiagnostics :253
  → jsonrpc.(*Server).Notify :65 → writeJSON :146 → (*Codec).Write frame.go:82
  → syscall.write(fd=1, len=0xb4)  [blocked, 11 minutes]
```

**机制是双向管道死锁，不是慢**：

1. `cmd/phpls-probe` 的 `readReply` 只在 `p.call` 期间排空服务端 stdout；`didOpen` 走 `p.notify`，
   **发完就读**。一批纯 didOpen 命令里没有任何人读管道。
2. 服务端 `onDidOpen` 每次都主动推一条 `publishDiagnostics`（帧长 ~180–206 B），
   64 KiB 管道 ≈ 364 帧 ⇒ 第 318 个 open 之后服务端写阻塞。
3. 分派是单线程串行循环 ⇒ 服务端整体卡死，随后 probe 往已无人读的 stdin 写下一条 open 也卡住。
4. 杀掉服务端后，probe 立刻把 400 条 hover 全吐成 `{"error":"write |1: broken pipe"}`。

**这才是"第四次踩同一类坑"的真身**：如果我当时信了 `timeout 3000` 的收尾，拿到的是
400 条 broken pipe、分类脚本把它们记成"hover 为空"，于是"hover 空率"会显示成 **100%**——
和 §16.2 那条 37.5% 崩溃假象同一族，只是这次连 `stack overflow` 字样都没有，
`grep EOF` 之外还得看"输出行数是否停在某个 64 KiB 整数倍附近"。

三条口径因此写死：

- **客户端责任**：真实 LSP 客户端必须持续排空 stdout。probe 是我们自己的工具，缺后台读循环就是缺陷，
  不由服务端兜。（修法与负控见 `docs/spec-probe-stdio-drain.md`。）
- **顺带登记的符合性缺陷（本片不修）**：`onDidOpen`/`onDidChange` 无条件推 `publishDiagnostics`
  （server.go:197-203 / 220-230 / 251-255），**不检查 initialize 里客户端是否声明了该能力**。
  编辑器客户端总在读，所以今天看不见它；一旦客户端是批量灌通知的脚本，它就变成死锁的一半。
- **测量前的新增自检项**：批量跑完后先看"输出行数 == 命令数"与"有没有成片的 `broken pipe`"，
  再谈任何比率。行数停在三位数附近且 CPU 归零 ⇒ 判为工具互锁，不判为桥的产出。

同一轮里另一条工具侧纠偏：`docs/spec-hover-nb-wording.md` 的计数与行号需按现状重钉——
基线 ```` ```php ```` 实测是 **16 处字面量 `"```php\n"` / 25 行含围栏**（原文写 26），
且表归属切片落地后 `internal/lsp/server.go` 行号整体 +10（`method %s` 409→**419**、
`，类型定义于` 461→**471**）。**spec 里的行号是快照不是常量**，每次有片合入都要重新开文件核。

### 16.4 400 样本 hover 产出（交错命令集重跑，2026-12-18，`/tmp/hover_s3.out`）

命令集改为 **open→hover 成对交错**（801 条：400×2 + 1 条 stats），一次进程跑完：
**连接错误 0 条**，stats 回 `files=8382 / symbolEntries=101195 / openDocs=142 / refSessionsOutstanding=0`。
样本集与 §16.2 那 160 条不同（seed 777），字段名以实测为准：**`receiverClass`**（不是 `recvClass`），
且 `Hover._phpls` 是 `result` 的**同级键**、不在 `contents` 里——按 `contents._phpls` 解析会把 366 条全读成"无溯源"。

| 形状 | 条数 | 占比 |
| --- | --- | --- |
| 空 hover（`result` 为空） | 34 | 8.5% |
| `_phpls` 只有 `declClass` | 265 | 66.3% |
| `declClass` + `receiverClass` | 97 | 24.3% |
| 其中带 `table`（表归属顺带产出） | 11 | 2.8% |

`declClass == receiverClass` **61 条（15.2%）**，`declClass != receiverClass` **36 条（9.0%）**；
36 条里 `declClass` 是 **`Think\Model` 的有 33 条（91.7%）**，另 3 条是 `Acme\Insurance\Sync\BaseSync` 1 条、
`Swift_Mime_SimpleMessage` 2 条。⇒ 结论与 §16.2 同向但更硬：**legacy-cms 上 `Hover._phpls` 的"声明位≠接收者"
几乎等价于"这是 ThinkPHP 框架基类继承"**，它是一个窄信号，不能当通用归属轴用。

**⚠ 口径更正（同一族第五次）**：§16.2 写的 `decl==recv=133 (83.1%)` 里，
我把"没有 `receiverClass`"**并进了"相等"**——那 265 条这类 hover 根本没有接收者类可比。
按"两条类名都齐才比"的严格口径，160 样本那轮真正可比的只有 ~144 条中的 133 条为相等。
今后这条指标一律报三个数：**空率 / 双类名齐的条数 / 其中不等占比**，不得把缺字段算进任何一侧。
成本参考：400 条 hover 单进程跑完，p50 = 1ms、p95 = 11ms、max = 956ms。


### 16.5 调用锚 AST 闸门的收益第一次被量出来（2026-12-18，改前/改后二进制对撞）

同一批 26 个锚点（`testdata/agent/results/2026-12-18-basis-taxonomy/attribution.json`，
legacy-cms 13 + zentao 13），同一客户端 `/tmp/phpls-pin-probe`，两侧服务端分别是
README 当时的测量对象（13:15 构建）与含 AST 闸门 + 链守卫的构建（13:53）。
驱动脚本 `.../2026-12-18-basis-taxonomy/remeasure-old-vs-new.py`，输出 `/tmp/basis_remeasure_v2.txt`。

| 侧/模式 | 命中 | whole-word | 闭合集(anchor+typed+family) | fail-open | 进入过滤器的锚点 | typedRefDropped |
|---|---|---|---|---|---|---|
| 改前/closed | 10,368 | 10,354 (99.9%) | 7 (0.1%) | 7 | 4/26 | 13 |
| **改后/closed** | **8,963** | **8,652 (96.5%)** | **101 (1.1%)** | **210** | **10/26** | **1,418** |
| 改前/open | 9,067 | 8,756 (96.6%) | 101 (1.1%) | 210 | 10/26 | 1,418 |
| 改后/open | 9,067 | 8,756 (96.6%) | 101 (1.1%) | 210 | 10/26 | 1,418 |

改后 closed 侧 5 个锚点变化，**每一个都变成与 open 侧逐键相同**：
`save` 687 整词 → 85（84 fail-open + 1 anchor）、`getById` 439 → 100、`loadModel` 123 → 13、
`listen` 32 → 19（全部 typed/family/anchor，整词归零）、`add` 445 → 104。
open 侧改前改后逐字相同，是这条改动应有的负控——闸门只碰 closed 路径。

**这条为什么重要**：§15 的机制结论是"桥独占为 0 的瓶颈在可达路径，不在过滤精度"。
这是该路径被拓宽的第一次量化——agent 没 open 过的文件，成员查询不再退化成整词 dumping。
AB-PROTOCOL「桥的用法」里"位置类查询前必须 didOpen"的前置条件因此作废（已改）。

**口径限制**：26 条是设计样本，不是语料级比率；99.9%→96.5% 由 5 条锚点贡献，不得外推。
`add` 的 closed-after 集合里仍留着 24 条 whole-word，正是 §6 说的 (a)/(b) 边界未消。

另：README §3/§4 的 10,354 / (b) 8,783 = 84.8% 经复核**可从 `attribution.json` 逐行复算**
（`sum(rows[*].wholeWordClosed)`，且按 `class` 分组两个 b 桶相加 = 8,783）；
我一度判它"不可复算"是因为去加了被裁剪的 `raw.txt`（measure.py:30 明示只留 ≤3 例全数组）。
登记为归档文件的读取口径问题，不是报告缺陷。

### 16.6 第五轮判别题闸门：表归属题过关的只有 `order`（2026-12-18）

`testdata/agent/results/2026-12-18-table-index/round5-gate-verdict.md` 摘要：

| 表名 | 闸门1 正向(位点) | 闸门1 正向(类面) | 闸门1 反向(后代) | 闸门2 hardPoints |
|---|---|---|---|---|
| `auth_group_access` | 3 PASS | **1 FAIL** | 2 PASS | 7 PASS |
| **`order`** | 11 PASS | **5 PASS** | 2 PASS | 14 PASS |
| `order_holder` | 0 FAIL | 0 FAIL | 2 PASS | 3 PASS |

桥不建模的落表写法 = `M('order')`/`M('Order')` 5 处 + 原生 SQL `` from `order` `` 6 处，
`withFamily` 另有 2 个继承后代——双向都有独占面，且表前缀已核实为空
（全仓只有 `vendor/ThinkPHP/Conf/convention.php:63` 的 `'DB_PREFIX' => ''`，
`Conf/{dev,prod,test}.php` 均未覆盖）。
`auth_group_access` 的 3 个 `M()` 位点全在同一个类里，**类粒度过不去**，所以不能按
"哪些类读写这张表"出题——这正是 T5 那类"开跑前注定满分"的形状。

### 16.7 登记不修的工具链与协议缺口（2026-12-18 汇总）

1. **`make regress` 看不见 probe 的测试**：`Makefile:10` 的 `test:` 只跑 `./internal/...`，
   而 `cmd/phpls-probe` 现在有 24 个测试（drain 3 条 + request-params 6 条 + ab/score/wire 若干）。
   改法是一行 `$(GO) test ./...`，但按"任何代码改动先出 spec"另立票，本轮未动。
   在它改掉之前，**别把 `make regress` 的绿色当成全仓绿色**；我自己一律用 `go test ./...`。
   （probe-params 片自述曾"登记 §16.10"，但该节在并行编辑中未留下；本条即其持久落点。）
   **已闭环（2026-12-18 16:25，`docs/spec-make-regress-full-tree.md` §5）**：`test:` 改 `./...`，
   且 `regress` 现在强制打印两行基线（非锚定 grep，一行都没有即失败）；负控用假模式验过 rc=2。
2. **服务端无条件 `publishDiagnostics`（协议符合性缺陷）**：`internal/lsp/server.go:254/:262`
   两处 `rpc.Notify` 不查客户端能力位（`textDocument.publishDiagnostics` capability），
   而 probe 从不注册该能力。数据面无害（客户端按方法名跳过），
   但它正是本次互锁的燃料。probe 侧已修；服务端侧**登记不修**——修掉等于把下一处同类陷阱藏起来。
3. **`includeDeclaration` 解析但不生效**（`refParams.Context`）：标准位已在，语义未接。
   第五轮题面若涉及"声明是否算答案点"，必须在题面里写死，不能依赖这个字段。

### 16.8 请求侧过滤已实现但**客户端不可达**（2026-12-18 实测，第五轮前必须补）

`_phpls:{scope:"first"}` 在服务端与两套 Go harness 里都已钉住（§16.7 的 filter 片，
`refs-scope-first-drops-dependency` 双 harness 可翻红），但 **agent 实际用的 probe 发不出这个键**：
`cmd/phpls-probe/main.go` 的 `query` 结构体只有 `id/method/file/line/character/query`
（`:~590`），`default` 分支组请求时写死
`{"textDocument":{uri},"position":{line,character}}`（`:666`）。后果三条，都实测过形状：

1. 标准方法（`textDocument/references|definition|hover`）**无法带任何额外键** ⇒ 第五轮带桥组
   用不上请求侧过滤，桥的噪声仍只能靠 `basis` 读法在**答案侧**止损；
2. `textDocument/rename` 根本没有 `newName` 通道 ⇒ probe 走 rename 必失败（本项目的
   A/B 不使用 rename，登记即可，别当成已支持）；
3. `context.includeDeclaration` 同样发不出去（与服务端"解析但不生效"叠加，两头都断）。

**修法**：probe 侧加一个可选 `params` 对象，`default` 分支把它浅合并进组装好的请求
（`mergeParams` 的 CLI 对偶物），键冲突时以命令里的 `params` 为准并**原样报错不静默覆盖**。
已另立片 `docs/spec-probe-request-params.md`。

**该片落地后要顺手改的一处**：AB-PROTOCOL「术语撞车提醒」现在写着"该请求侧过滤位当前 probe
还发不出去，所以第五轮不要指望它"。`params` 通道一旦可用，这句话对答题 agent 就是错的引导，
且它会被 `gen-prompt.py` 原样注入带桥提示词（§16.9 的机制决定说明书只有一处真相）——
所以改 AB-PROTOCOL，不改生成出来的提示词。

**本片已落地（2026-12-18 收尾，本节的"发不出去"状态作废）**：`cmd/phpls-probe` 的 `query` 命令多了顶层
`params` 通道。主控独立复验（`testdata/agent/results/2026-12-18-probe-params/main-verification.md`）：
legacy-cms `vendor/ThinkPHP/Library/Think/Model.php:2190 where` 锚点上，不带 ⇒ **3,585 hits / 24 条 vendor**，
带 `params:{"_phpls":{"scope":"first"}}` ⇒ **3,561 hits / vendor 0**，同批 `$/phpls/stats` 的
`refsScopeFiltered` 0→24（键确实进了 handler，不是臂以为发了）；撞键命令不发送并点名两侧，
`workspace/symbol`/`didOpen`/`$/phpls/*` 带 `params` 逐命令报错，`rename` 经 `params.newName` 走通
（真实 `WorkspaceEdit`，22 文件 31 edit，语料未落盘）。自做 N1' 变异（撞键改静默覆盖）只红
`TestPositionParamsCollisionFailsLoudly`，md5 还原核对一致。AB-PROTOCOL「术语撞车提醒」已改写成"怎么发"，
`gen-prompt.py` 会把新版本原样注入第五轮提示词。

**一条命名冲突已裁定保留**：本项目里 `scope` 现在有三个意思——(a) 变量/参数作用域（`refs-var-param-scope`、`hover-self-scope-const` 等既有例名）、
(b) 金标行的可穷尽性（`AB-PROTOCOL` 打分器的 `--scope closed|open`）、
(c) 本片的"仅一方代码"过滤位。曾考虑改名 `party`/`origin` 消除 (b)(c) 混淆，
**决定不改**：`$/phpls/members` 出口的 `scope:"first"` 早于本片落地，
filter 片特意与之同口径（"两片行为分叉比错误不报更贵"）；改一个就得改两个并动已冻断言。
替代动作是把 (b)(c) 的区分写进 AB-PROTOCOL「桥的用法」，防答题 agent 把打分术语读进请求里。

### 16.9 提示词的真正单一来源是 `prompts/`，第四轮带桥组还带着一条已作废的指令（2026-12-18 接线 T6 时发现）

准备第五轮题面时核对"题目来自 tasks.json 原文"这句协议声明，实测两点不符：

1. **`tasks.json` 的 `question` 与真实提示词逐字不一致**。T4 在 `tasks.json` 里是摘要句
   （"legacy-cms 一方代码里 oneBySn / findBySn …"），而 `prompts/round3-T4-bare-1.md` 的用词是
   "仓库一方代码（app/、app/、Addons/ 与根 *.php，排除 vendor/ 与 vendor2nd/）里，…`"
   —— 两者都以"题目："段落在提示词里出现但措辞不同。**冻结的提示词才是被打分的那份文本**，
   `tasks.json` 只是索引。已在 AB-PROTOCOL §两组条件与「第五轮起的判别题闸门」第 6 条改口径。
2. **`T5` 在 `tasks.json` 里没有条目**（六次运行跑完才发现索引不全）。
   已按 `prompts/round4-T5-bare-1.md` 的原文补登记，并在 `notes` 里写明该题已作废、保留只为取证题型缺陷。

**顺带量到的一条处理组缺陷（不顺手改，登记）**：
`prompts/round4-T5-bridged-{1,2,3}.md` 里写着"位置类查询前必须先 `didOpen` 该文件"，
而同一天第 6 步（§16.2 的调用锚 AST 闸门）已经证明未开文档也能进类型过滤，
旧口径作废（AB-PRO§桥的用法 :48 已改）。也就是说**第四轮的带桥组被要求做一件无必要的事**，
它在桥独占面上是被额外削弱的——这不影响"该轮是无效测量"的判定（判定来自 bridgeMissed=[] 与 hardPoints=0，
先于任何会话），但引用那一轮的 tool_uses / token 成本时必须把这条写进 caveat。
第五轮的提示词由当前版本的 AB-PROTOCOL 重新生成，并强制产出 `arm-prompt-diff.txt`。

**修好了机制而不是修好了文本**：新增 `testdata/agent/gen-prompt.py`，
它把 AB-PROTOCOL 的 `## 桥的用法 … ## 答案契约` 整段原样注入带桥提示词，不再手抄；
`--check-only` 打印该段的来源行号与 md5（写本文时为 `:40-113` / `a3212a5d3713296b10f42d6365157bb9`，
值随协议编辑变动，**以脚本现输出为准**），供跨轮核对说明书漂移。
用第四轮 T5 的题面回填该脚本重跑，与存档的 `prompts/round4-T5-bridged-1.md` 对撞，
差出的正是那三条：**缺 `basis` 五值读法表、缺 `$/phpls/table` 出口、多一条已作废的
「位置类查询前必须先 didOpen」**。答案契约段的示例 `why` 也从"具体某行的例子"
改成中性占位符，避免示例本身泄漏题型。

### 16.10 第五轮 T6 结果（2026-12-18）：闸门过了，题还是满分题——解析式预测器第二次失效

跑前预登记：`testdata/agent/results/2026-12-18-round5/pre-registration.md`（14:52:08 冻结，判据一字未改）。
结果原件：同目录 `README.md` / `ab_T6.json` / `attribution_T6.txt` / `usage.tsv`。

**数字**：金标 closed site face 14。裸组 recall `0.9286 / 1.000 / 1.000`（min/中位/max），
带桥组 `1.000 / 1.000 / 1.000`，两组 precision 全 1.000。
`bridge_only = 0`（判据① 要 ≥2 FAIL）；Δrecall 中位 `0.00pp`、双侧置换 20,000 次 `p = 1.0000`
（判据② 要 ≥+10pp 且 p<0.05 FAIL）；成本比 uses `1.088` / tokens `0.905` / wall `1.023`
（判据③ 预登记为旁证，且本轮 wall 受我在测量窗口内并发重跑闸门脚本污染，已登记）。
本轮总开销 **13,240,397 tokens / 221 tool_uses**，六会话并行，跨度 4 分 08 秒。

**最能说明问题的一条**：**六份答案里有五份是同一组 14 行**，唯一缺口是成本最低那次裸跑
（bare rep2，25 uses）漏了 `cli/Controller/OrderController.php:690` 的
`` ->join('`order` o ON l.biz_sn = o.sn') ``。`tol 2` 预登记的担心没发生（636/638 六次全同时命中）。

**为什么这仍然是无效测量而不是证伪**：跑前闸门（§16.6）量的是「桥给不给得出」与「答案点要不要回溯」。
桥漏 9 个位点是真的（`$/phpls/table` 结构性看不见工厂调用与 SQL 表位），
但**"桥给不出"不等于"裸组拿不到"**——裸组用 `extends` 文本、`sed -n` 回看 `$sqlStr` 末次赋值、
按 `alter table` 找 DDL，25–45 次工具调用就把 14 行枚举干净，连迁移脚本"类名≠文件名"的坑都避开了。
⇒ 与第四轮同一个错的第二次表现：**用人类认知负荷（回溯深度）当预测器，而被测对象可以无限次 grep + 读上下文**。
新闸门 7 因此把预检从解析式改为**经验式**：冻金标前跑 1 次裸组（~2 M token），
要求 `recall ≤ 0.7 OR precision ≤ 0.7` 才允许进 6 会话成本。

**我自己的第二条账：题面泄题。** 两组共用的口径段里我举了
`M('Order')->query($sql)` 实跑 `` from `policy` `` 的例子——那正是金标 `CANDIDATE` 排除桶的 2 个位点。
臂对称没被破坏，但这 2 点白送，既不能记裸组能力也不能记桥功劳。已写进闸门 7 的最后一条禁令。

**有信息量的旁证（可引用，不是差分）**：
三次带桥运行**各自独立**报告 `references`/`members` 的落点"几乎全是 `basis=whole-word` 整词面、
零类型背书，照抄会虚高两个数量级"，并回退到 rg + 读原文定案
⇒ §8 第 4 步那份说明书（`basis` 五值读法）对 agent 是可执行纪律，不是装饰。
桥在本轮的净贡献形态是**先验确认**（`$/phpls/table{withFamily}` 一发闭合继承绑定），不是**新事实**。

**由此得到的能力缺口（下一片候选）**：`$/phpls/table` 要在这条轴上有独占面，必须把
ThinkPHP 的落表写法一并建模——`M()/D()` 工厂调用与原生 SQL/DDL 表位。
这是索引能力缺口，不是 agent 理解力问题；出 spec 时与 §16.7 的登记项并列。

### 16.11 落表位点建模落地（2026-12-18）：`$/phpls/table` 从"只会声明"到"给得出位点面"

切片单 `a60df6d0704882235` **在 150 回合上限被掐**（27,191,352 token / 174 次调用 / 36 分钟），
交卷只剩一句"New baseline at 216 green"，负控与报告未产出。主控接手自跑复验：

- `go build ./...` rc=0；`go test -v ./internal/lsp` → 53 unit PASS / 0 FAIL，
  `REGRESSION: pass=215 fail=0 xfail=1 total=216`、`WIRE: pass=212 fail=0 xfail=1 asserted=213`；
  基线 **206 → 216**（+10 条 `table-sites-*`）。xfail 仍是那条对齐 NB 的 unclosed `#[`，未"修好"。
- 真实仓库验证（legacy-cms 只读，`/tmp/phpls-{server,probe}-v216`）：
  `$/phpls/table{table:"order",withFamily:true}` 返回 `classes[]` 3 宿主 + **`sites[]` 15 条**，
  对 §16.6 金标 14 位点在 `tol 2` 下覆盖 **14/14**，**`bridgeMissed` 9 → 0**。
  site 字段：`kind∈declaration|factory|table|sql`、`via∈literal|inherit|normalize|explicit`、
  `resolved`（归一后表名）、`basis`、`host`、`firstParty`。
- 两条正确性判据：**迁移文件类名≠文件名**（`mig_250211000000_559_update.php:64` 的 `host` 回真实声明类）；
  **句柄≠落表未被静默混入**（多出的 `AgencyBillLogic.php:658/678` 带 `basis:"fail-open"`，
  按 §8 第 4 步的 `basis` 读法不可当闭合集）⇒ 索引承认自己看不见运行期 SQL 表位，而不是装懂。
- **调用坑（写死）**：`$/phpls/*` 入参只走 `query` 字段的裸 JSON 串，写成命令对象顶层键 ⇒
  静默返回 `{"query":"","total":0,"sites":[]}` 且 `rc=0`（`cmd/phpls-probe/main.go:695-701` 明确不接 `params`）。
  报任何 table/members 数字前先核回执 `result.query` 非空串。

**欠账（已派薄续跑棒 `ab5a6e6aa171b6d3b`，DoD 只有负控 + 报告，禁改逻辑）**：
10 条新用例**尚无一条被证明有鉴别力**——在负控跑完前它们只算"锁契约"，不算"钉住行为"
（§5.2 规矩：新增用例要逐条验"撤掉修复是否翻红"，本仓有 4 例里 2 例无修复也 PASS 的前科）；
另 spec §5.2 写"8 条"与实现 10 条不一致，待文档对齐。

**对测量线的直接后果**：表归属轴的 `bridgeMissed` 归零 ⇒ 该题面**永远过不了闸门 7 的裸组预跑**
（裸组第五轮 recall 已是 1.000），第六轮必须换答案面大到无法逐条读上下文的大规模轴。
这片的收益因此记在**能力账户**（agent 不必再用 25–45 次调用 / ~2M token 枚举"谁读写这张表"），
不记在差分账户。

## 17. 2026-12-18 下午：三笔闭环 + 一条把第六轮拦下来的实测

### 17.1 §16.11 的负控欠账已清（33 计账轮 + 主控 7 轮独立复跑）

续跑棒 `ab5a6e6aa171b6d3b` 交卷 `testdata/agent/results/2026-12-18-table-sites/slice-report.md`：
**33 个计账轮**（19 有效 / 7 仅单元 / 7 全绿等价）+ 2 个不计账尝试（R22 首版编译失败、R36 语义空操作）。
覆盖表证明 **10 条新用例每条都被至少一轮钉红**；`runtime-absent`(R16) 与 `comment-absent`(R07) 是单钉。
最大爆破 R33 `sc.line = 1 → 0` 钉红 8 条；R12 把 `collectTableSites` 返回值丢弃钉红 8 条；
R06 `tpParseName(base) != qL → !strings.EqualFold(base, qL)` 只钉 1 条且 `tpParseName` 无单测——这条是薄弱点。

主控没有照抄交卷，独立复跑了 7 轮并**绕开 `go test` 结果缓存**（`go test -c` 出包编译产物、
以包目录为 cwd 执行、逐轮报二进制 md5 互不相同）：R11 3 红、R33 8 红、R06 1 红、
R13/R15/R21 全绿（与报告"测不到/等价变异"的登记一致）。树态 10/10 md5 干净、
重建二进制与存档 v216 字节一致。⇒ **这 10 条用例现在算"钉住行为"，不只是"锁契约"。**

余账（登记不夹带）：5 道 scanner 闸门无覆盖、heredoc 断言是死断言、`tpParseName` 单点无护、
`withFamily:false` × sites 组合、`firstParty` × vendor 路径形状。
另 `docs/spec-table-usage-sites.md` §5.1 的 heredoc 陷阱描述**故意留着与实现不一致**（实现弱于 spec）。

### 17.2 第三批测量工具的第二处静默缺陷已修：WIRE 吞掉丢失的 fixture 锚

`a2c16e46ad27d76dc`（3.24 M token / 40 次调用 / 5.7 分钟，薄片）落地
`internal/lsp/wire_regress_test.go` 的账目化，新行格式带恒等哨兵
`asserted + skipped + notLocated == totalCases`：

```
WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0
```

此前 fixture 里的锚点被改名或整块删除 ⇒ 该用例**静默不进断言**，绿色照发。
主控用自己的脚本 `wire_ctrl.py`（逐字备份还原，不碰 git）复现两条负控：
`iface.php` 的 `IfaceImpl→IfaceImpx` 单点改名、删 `tabsites.php` 的 `class ZtSiteQuotedKw` 整块，
各自得到 `WIRE … fail=1 … asserted=212 … notLocated=1` + `WIRE FAIL [case] 找不到定位`。

**读法坑（写死）**：这两行是 `t.Log` 输出、带 `xxx_test.go:NNN:` 前缀 ⇒
`grep -E '^REGRESSION'` 这种行锚写法**静默返回空**，会让人误判基线没跑。
另外内部 harness 打印 `FAIL [case]`、wire 打印 `WIRE FAIL [case] [kind]`，
两侧同一用例的失败文本不同形，别拿一处的正则去找另一处的证据。

### 17.3 拦下第六轮的那条实测：类型背书在高频框架名上被预算闸门整体放弃

主控探针（v216、不 didOpen、10 个成员位点、legacy-cms 只读）：
**8 个 `->where(` 位点全部返回 3,585 命中、`basis` 直方图 100% `whole-word`**，
`$/phpls/stats` = `typedRefQueries=2 / typedRefSkipped=8 / typedRefDropped=1579`；
对照 `->find(` 117 命中拿到 `fail-open 110/typed 4/anchor 1/ww 2`、
`->save(` 505 命中拿到 `family 408/fail-open 84/typed 12/anchor 1`。
证据 `testdata/agent/results/2026-12-18-typedref-budget/{FINDING.md,main-measurement*}`。

根因**不是解析能力，是预算**：`internal/lsp/typed_refs.go:240` 的
`total > 2000 || files > 400 || ClassCount() > 20000` ⇒ `typedRefSkipped++; return nil`
⇒ 整查询回落原始整词面。主控 `rg` 预估（`PRECHECK.md`，口径已声明）给出两点：

1. **双重触发**：first-party `->where(` 3,802 次分布在 **411 个文件**，候选与文件两个闸门都超。
   ⇒ "只把 2000 调大"的交卷等于没修，复核必看这条。
2. **放开预算大概率仍不判别**：宿主族光声明文件就 321 个，调用点近似均匀（均值 9.3/最高 124，无头部集中）
   ⇒ 这些 `->where(` 的接收者**确实几乎全在 Model 族内**，类型过滤剪不掉多少，
   收窄面大概率还是百到千级。作废条件已写死：若 after 面 ≤300 且宿主可枚举，本判断被证伪。

**据此现在就定的设计结论（不等切片）**：类型预算切片的价值改成**协议诚实性与可观测性**
（现在高频名给的是与裸 grep 同构的整词面、却不带任何"我放弃判定"的标记），
第六轮的题**不问大规模引用面**，改用天然闭合集出口：`definition`（单一 vendor 落点）、
链式接收者 `hover`、`$/phpls/members`（有界）、`$/phpls/table.sites[]`（实测 15 条）。
判别力来自"裸组只能猜、桥组直接读出"的**小集合真值**，不是大集合上的百分比收窄。

### 17.4 在跑的三根棒与写边界

`ada333b1619caa79a`（zentao 框架魔法规则普查 → `docs/spec-framework-rules-census.md`）、
`a33c3010db2198da2`（轴 B 按**函数作用域**重推桶，回答"函数级归因后还剩几条真歧义位点"）、
`a79373edd797381b9`（类型预算闸门：spec → 实现 → 回归 → 真语料复核 → 报告）。
`testdata/cases.json` 写权当前只在 `a79373e…`（要求只增不改既有 216 行）。
交卷一律逐条独立复验后才引用（§17.1/§17.2 即该规矩的两次生效）。

### 17.5 轴 B 判死 + 一条 P0：第六轮的前置全部落在测量工具与崩溃上（16:26 CST）

**轴 B 塌陷已被两条独立取证钉住。** `a33c3010db2198da2` 重推 + 主控复核
（`testdata/agent/results/2026-12-18-axisB-funcscope/`、`../2026-12-18-round6-precheck/README.md`）：

- 普查的 `var_infile_multi` 实际是 **1,431**（`census-fixed-20261218.txt:211`）；
  此前被当作轴 B 题源的 **1,531 是 `1431(var) + 100(prop_ambiguous)` 两桶之和**（`:206`）——
  主控自己也曾把 1531 当作 var 桶引用，prop 那 100 条至今未做函数级复核（欠账）。
- 机制坐实在**文件级归因**：`census.py:272-283` 注释自述 "computed once per file"，
  `:727-730` 直接 `len(cands)>1 → multi`，且 `M(...)` 工厂被当字面 token `"M()"` 不解析。
  最小复现 `Admin/Base/Controller.php:294 ->where`（文件级 `['M()','Menu']`，
  函数 `getMenus()` 内 `$model = new Menu` 唯一）——**主控与重推棒互不参照地撞到同一位点同一结论**。
- 差分结果：1,431 里 **1,235（86.3%）在函数作用域下塌成唯一类**；函数级仍 >1 候选 81；
  **真歧义只剩 2 个点位**。放宽口径也只有 83 点位／48 组／14 文件。
  ⇒ 轴 B 按原设计**不够出题**，Δ=0 风险延续（表见 README §1）。

**新候选轴已量出供给**：`$this->` 祖先绑定 —— first-party `$this->` 11,554 点位里，
「本类未声明 ∧ 唯一祖先声明 ∧ 名字全仓 ≥2 宿主」= **2,550**，其中 **2,006 需要 ≥2 跳继承链**
（跳数 1/2/3 = 544/1834/172；top `error` 1118、`success` 529、`ajaxReturn` 191）。
答案面是闭合集（1 个声明落点），符合 §17.3 的定调。风险同批登记：
基类族集中会让裸组一次读通摊薄整卷、ThinkPHP `__call`（269 点位）属另一条轴勿混。
口径限制写死：行级大括号启发式，**只能估供给量，逐条不可当金标**。

**P0：扫描态文档上 `$this->` 位点让服务端 SIGSEGV。**
两文件 24 行 PHP 最小复现（`PANIC-FINDING.md`）：`textDocument/hover`、`textDocument/definition`、
`textDocument/typeDefinition` 三个入口**任意一条请求直接打死进程**，之后该连接全部回执
`{"error":"EOF"}`；`implementation` 不炸。根因 `internal/semantic/hover.go:318`
在 `f == nil` 上裸解引用 `f.Decls`——扫描态文档 `loadLight` 不留 AST（`d.f == nil`）。
**同一问题的 references 侧早已修**（`docs/spec-anchor-ast-gate.md`、`typed_refs.go:73-90` 的
`anchorDocFor`），护栏只建了一半。直接后果：本目录那次 24 位点抽样的 `no_answer=24`
**不是"桥答不出"，是进程第一条就死了**，该批数字作废；已修的测量侧教训是
**报任何"答不出"计数前先验进程存活**（`probe drain` 头两行的 orphan/malformed 计数不够，
要同时看 `error:EOF` 是否成批出现）。
历史轮次未见污染：`round{3,4,5}` 结果目录与 `/tmp/ab/*.err`（71 文件）`grep 'EOF|panic'` 零命中，
但那些轮次主打 `$/phpls/table` 与变量接收者位点，**不能据此宣称已排除**。
修复棒 `a6d67ec2352e6e7a7` 已派（写边界锁 `internal/semantic/**`，禁 `cases.json`——
基线用例位待崩溃修好后由主控自己补）。第六轮在崩溃修好前**不发任何会话**。

### 17.6 框架魔法规则普查交卷并复验（16:33 CST，棒 `ada333b1619caa79a`）

产物：`docs/spec-framework-rules-census.md` + `testdata/agent/results/2026-12-18-framework-rules/`
（21 文件，含 30+9 条桥命令的原始帧）。复验记录 `.../main-verification.md`。

**边界**：`cases.json` / 两个 fixture 的 md5 与 216 基线登记值逐字相同 ⇒ 未越界 ✓ 无 commit ✓。

**数字复验**（一律从它自己的 raw 帧或我的 rg 重算，不信它的 digest）：
桥侧 7 项全对（123/17、`__get` n=1、hover 13 帧中 4 空、`dao->select` 2,807、
`typedRefQueries=2 / skipped=0 / dropped=83`、零 `error` 帧）；
旧数对账 §2.3 **分毫复现**（1,084/1,041/43/0/0），并额外验证其口径为真：
去掉 `-g '*.php'` 我这边变成 1,087/1,043/44，差值全来自模板与 JS。

**一条被驳回的解读**：它把"123 条 references 里只有 17 条落在 `module/task`"说成"类型精度≈14%"。
不成立——目录共位不是正确性判据（跨模块 `loadModel('task')` 后调用是真引用），
且 `skipped=0` 说明过滤器真跑过，"精度"得按 `basis` 分布对金标算，不能拿 grep 给 grep 打分。
⇒ 引用本棒可用「魔法 prop hover 0/4 答不出」「R1 可闭合 3,515 hop」「1,084 实为单形状」；
**不可用**「references 类型精度 14%」。

**与 §17.5 P0 的相容性**（防误读成"崩溃不存在"）：本棒 didOpen 了 7 个 framework 文件、
且游标落在**属性名**上。所以崩溃条件应收窄表述为
**扫描态文档（`d.f == nil`）∧ 游标在 `$this->` 的成员/方法位点**，已写进修复棒工单。

**普查挖出的最高价值切片（待派，等 `internal/semantic/**` 写边界空出）**：
**R1 模型 prop 注入规则** —— `$this-><prop>->M()` 里 prop→`module/<prop>/model.php` 的命名约定，
zentao 实测可闭合 **3,515 hop**（另有 16 prop / 73 hop 无同名目录，属 runtime-only，不许伪造闭合），
而桥现在对魔法 prop 接收符 hover 是 **0/4**。这是 P6 的第一个可落地规则，
也直接服务第六轮的 `$this->` 祖先绑定轴（§17.5）。

### 17.7 P0 崩溃已修并复验（16:36 CST，棒 `a6d67ec2352e6e7a7`）

`docs/spec-hover-nil-ast.md` + `internal/semantic/hover.go`（`enclosingClassInfo` 单函数收口，
`f == nil` 时借 src 临时 `parser.Parse`、`defer Close` 归还、拿不到树落 `thisHostType` 注解兜底，
不回填 docState——与 references 侧 `anchorDocFor` 同构）+ 新单测 `hover_nil_ast_test.go`。
复验记录 `testdata/agent/results/2026-12-18-round6-precheck/main-verification-hover-nil.md`。

**主控自己重跑的结果**（不看它的结论）：

- 崩溃面比 §17.5 记载的更宽：**五个入口**共用该无护栏收口。方法名游标下
  hover/definition/typeDefinition/**completion** 全 PANIC；把游标移进实参列表，
  **signatureHelp** 也 PANIC。修复后五个入口全活（definition 落对 `Base.php`、
  hover 回 `method error — method of \`Job\``、completion 列出 `error`）。
  ⇒ §17.5 与 `PANIC-FINDING.md` 的"三个入口"表述已在原文件内就地更正，不靠删除记忆。
- 真语料 24 位点用独立缓存目录重跑：`bridge_has_answer=24 / same_host=22 / different_host=2`，
  与交卷值逐位相符；对照修复前同一脚本的 `no_answer=24 / 48 帧全 EOF`。
- `make regress` rc=0 且两行 216 基线逐字未变；`cases.json` 仍 `a4c40ca2…`（该片确实没碰写锁）。

**机制级收获（对第六轮是正面证据）**：那 2 条"桥与启发式不同宿主"我顺 `use` 与类头读回原文，
**两条都是桥对、我的行级启发式错**。根因查清了：legacy-cms 里**光叫 `Controller` 的一方类就有 ≥8 个**
且父类各不相同，而 `this_inherit_sizing.py` 按**短名**建继承图 ⇒ 同名异命名空间被并成一个节点。
⇒ `this_inherit_candidates.tsv` 的 `declaring/depth` 列**只可估供给量、不得当金标**（错向多算宿主，抽样 8%）；
同时也说明**命名空间感知的继承链解析确实是裸读/裸 grep 会答错的能力**——
这才是轴 C 该有的判别故事，比"答不出"更有说服力。

**欠账**：`cases.json` 的扫描态 `$this->` 位点待我补（写锁在 `a79373e…` 上）；
`HoverAt`/`Resolve` 形参顺序不一致仅登记不修；临时解析结果未做跨请求缓存（性能账另片）。

### 17.8 第三处静默测量缺陷：金标落点塌缩把满分答案算成 0.297（17:10 CST）

第三批测量工具修完 WIRE 吞锚（§17.2）后，T7 金标棒交卷**当场暴露**了另一处：
`score.go` 的 1-1 贪心遇上"多处调用绑到同一声明"＝金标 74 行只有 22 个唯一落点簇。
spec `docs/spec-ab-gold-collapse.md`，复验记录
`testdata/agent/results/2026-12-18-round6-precheck/main-verification-t7-budget.md`。

**端到端演示**（HEAD 与当前树各 build 一个 probe 对跑）：精简的正确答案（22 个唯一落点）
改前 recall **0.2973**、改后 **1.0**；把同一落点重复写满 74 行改前 **1.0**、改后 **1.0**。
⇒ 旧口径下**"padding 才是满分"**。T7 之外受影响的是 T3（cap 0.941）与 T6（cap 0.929）。

**两条注册后反转，原 §2/§3 文本保留不改**（§5.1）：
kind 不参与分簇（答案格式只有 file+line，分开算会让一条答案白拿 definition+read 两条命中）；
答案侧不做 1-1 占用（一个宽答案簇合法地服务两条相距 >tol 的金标）。

**验收 8 条单测全绿 + 四道变异**（M1/M2/M3/M4 各让**且只让**预测用例转红，
二进制 md5 `ada3f8425082`→`e65264c1ec49`/`bfa966ac34af`/`151888311819`/`d640d2771f14`，
还原 `md5sum -c` OK）；`make regress` rc=0 且两行 216 基线逐字未变。

**一条被自己驳回的数字**：开发中观测到"答案侧占用让 T1 每轮少 4 命中"，但 T1 的**原始答案文件没存档**
（只剩 `ab_*.json` 汇总，里面没落点）⇒ 该数值**不可复现**，已按"机制发现过程"登记，不作结论引用。
存档纪律补一条：**A/B 轮次必须留存逐位点落点**，否则打分器改版的历史漂移无从核对。

**新纪律（复验怎么拿对照二进制）**：并发切片会共用构建时间窗——
`/tmp/phpls-server-budget` 与更早 hovernil 棒的二进制 md5 **逐字相同**（`b5073418…`），
靠"我的二进制 vs 它的二进制"区分不了两片改动。
⇒ 以后对照一律 `git worktree add --detach … HEAD` 干净检出各自 build（本轮 `probe-head`
`db26eafc…`/`5894440e…` vs `probe-work` `4c510c2d…`/`74cda1da…`），用完 `worktree remove`，
不 stash、不在工作树里来回改。

**同批复验的两根棒**（结论都成立，细节见复验记录）：
- 预算闸门棒 `a79373edd797381b9`：我从它们的 raw 帧独立重算——before `87,906+4,737 = 92,643`、
  after `52,983+39,660 = 92,643`（候选全集守恒，无静默吞点）；`typedRefUnjudged = typedRefPartial × 1,570`
  两侧都自洽（37,680=24×1,570、我的独立题集 12,560=8×1,570）；真判别行 `typed+family` 1,272→8,463。
  **它的诚实结论我复验后同意**：`->where` 即使无限额度仍是 1,830–3,576 行/位点 ⇒ 裸 `references`
  对第六轮无判别力，题面必须走闭集出口。
- T7 金标棒 `a6f12fc16c63b3457`：我用自建**命名空间感知**类图（7,665 类/7,602 文件，解 `use`/前导 `\`/
  `extends`/trait，走链取最近声明）复现 **74/74** 落点一致、唯一落点 **22**、top 簇 **13/9/8/8/8/6/4** 全对；
  位点原文 73/74 含所问调用（1 行是金标 `line_text` 元数据截了 4 字符，坐标无误）。

**新登记的结构性缺口**：`cases.json` 的扫描态用例**两层 harness 都写不出来**——
`regress_test.go:73-86` 的 `fixtureServer` 与 `wire_regress_test.go:57` 都把 fixture **全部 didOpen**，
于是 §17.5/§17.7 那类只在 `d.f == nil` 触发的 P0 在 REGRESSION/WIRE 面上不可表达，
只能靠 `internal/semantic` 单测钉。要补得先给 harness 加"不打开文档"的用例通道＝代码改动，
**先出 spec**，且 216 基线在所有引用处要一起改。§17.7 那句"欠账：cases.json 的扫描态位点待我补"
因此不是补一条用例那么轻，本节把它改写成缺口。

**第六轮仍不拨款**，前置剩三件：题面按 spec §6 出题（每落点簇 ≤1 行、`BaseController` 家族 ≤1/3、
只用闭集出口）→ 主控直发 1 次裸组闸门 7 预跑（先写 `usage.tsv`）→ 过关才谈 6 个会话。

### 17.9 扫描态回归终于进得了 harness：第三条/第四条汇总流 `SCAN:`（17:20 CST，棒 `a740d4f72d7a70801`）

§17.8 登记的结构性缺口已补。产物：`docs/spec-scan-mode-cases.md`（spec-first + §6 实施后校准）、
`internal/lsp/scan_regress_test.go`（249 行，两套独立会话）、新用例文件 `testdata/scan-cases.json`
（7 例，逐例带 `noOpen`）、新 fixture `testdata/fixtures/scan/scanthis.php`（放子目录 ⇒
主 `fixtureFiles` 看不见，不污染 216 流）。`regress_test.go` 只加了 `cCase.NoOpen` 字段（注释写明
216 主流不消费它）；`cases.json`（`a4c40ca2…`）、`wire_regress_test.go`（mtime 16:11）、
`Makefile`（`160b006b…`）**一字未动**——四条流全靠 Makefile 既有 grep `REGRESSION|WIRE:` 顺带收走。

**主控独立复验（不信它的报告）**：

- 全部 md5 逐字对上。`internal/semantic/hover.go` = `b0b43308b22122fdb9f88749bd020219`
  与 §17.7 的修复钉值相同 ⇒ 变异确实还原干净（mtime 17:17 落在它的窗口内，但内容未变）。
- 我自己重跑 `make regress`：rc=0，四行逐字为
  `REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216` /
  `SCAN REGRESSION: pass=7 fail=0 todo=0 total=7` /
  `SCAN WIRE: pass=7 fail=0 asserted=7 totalCases=7 skipped=0 notLocated=0` /
  `WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0`
  ＋ `phpls-server selftest ok`（日志 `~/tmp/verify-scan-regress.log`）。216 两行分毫未动 ⇒ 基线不破。
- **最硬那条我自己复现**：把 `enclosingClassInfo` 的借树块改回裸 `f.Decls`——在
  `~/tmp/vscan` 的**整树副本**里做，不碰真仓库（r1 棒正在写 `internal/semantic/**`）——
  编译测试二进制（md5 `bb43876aa06d`）后单跑：`TestScanRegressionCases` **SIGSEGV panic**
  （栈停在 `hover.go:411` 的 `HoverAt`），而**同一二进制**上 `TestRegressionCases` 与
  `TestRegressionOverWire` 都 PASS ⇒ 旧两层对整类崩溃确实全盲。这条不是自证式声明。
- 扫描态是真钉的：`scan_regress_test.go:89/:125/:235` 三处 `t.Fatalf` 逐靶 URI 断言
  `d.f == nil` / 未 open，哨兵失效即红。

**它登记而我未追的欠账**（`docs/spec-scan-mode-cases.md` §5）：`scan-cases.json` 合并进
`cases.json` 需一条主控路由切片；`typeDefinition` 没有 SCAN 例（与 hover 同收口）；
warm-cache 扫描路径未被这条流覆盖。

**环境坑（本轮新踩，值得记）**：本机 `/tmp` 是 tmpfs 且**用户配额已打满**
（`quota -s`：tmpfs 25461M/25461M 用到 100%，而 `df` 只显示 81%）。
后果是**静默**的：zsh 给 heredoc 建临时文件在 `/tmp` ⇒ `write failed: disk quota exceeded` ⇒
`cat >> file <<'EOF'` 写进去是**空的**，而 `echo appended` 照样打印。
本节第一次尝试就是这么丢的。⇒ 本机上给仓库文件追加内容一律走编辑器工具，
或用 `printf`/`tee` 直写目标路径；写完**必须回读确认**，别信 echo 的收尾话。

## 18. 第六轮接线完成，卡在闸门 7（2026-12-18 17:36 CST）

`docs/spec-round6-wiring.md` 的四步全部落地，逐条独立复验见该 spec §1/§4；这里只记状态与新增纪律。

**已就位**

- 金标 `testdata/agent/golden/T7-sheet12.json`（12 题/46 行/12 簇，md5 `01e4f03b…`）；
  `probe score` 复跑 `goldRows=46 goldClusters=12 hit=12 recall=1.0 precision=1.0 valid=true`。
- `tasks.json` 第 7 条 `T7-sheet12` 注册（`ids = T1..T6, T7-sheet12`）。
- 提示词冻结在 `testdata/agent/prompts/round6-T7-sheet12-*`（bare 7,805B×3 / bridged 14,329B×3，
  arm diff `+89/-5`，`bridge-usage` 段 md5 与第五轮同值 ⇒ 说明书未漂移）。
- 本轮**桥二进制与工作目录一律落磁盘**：`~/tmp/ab6/{phpls-probe-r6,phpls-server-r6,…}`
  （probe `74cda1da…`、server `6cb284af…`，selftest ok），索引缓存显式指到磁盘，
  不再往 `/tmp` 堆 `phpls-probe-cache-*`——§17 那条环境坑的直接对策。

**闸门 7（先跑 1 次裸组，再决定要不要投 6 会话）——已跑完，判负**

- 判据注册在 `spec-round6-wiring.md` §2.5：`bare.recallMed ≤ 0.7` **或** `bare.precisionMed ≤ 0.7`
  才放行；两条都高 ⇒ 这条轴对裸组饱和，换簇。
- 预跑会话**主控直发**（agent `a70fe92535c8c5551`），目录隔离在 `~/tmp/ab6/pilot/`，
  `usage.tsv` 发会话前预登记。第五轮花 13.24M token 买到一次"六份答案五份相同"的无效测量，
  根因就是开跑前没测裸组天花板——这次把天花板测量放在成本前面。
- **实测：裸组 `recall=1.0 / precision=1.0`，19 次工具调用、103 秒、906,117 token，46 位点全对
  且 `extra=0`。⇒ 第六轮 6 会话不投。** 硬负结：**命名空间感知的继承链对能读文件的 agent 不难**；
  它甚至在自报里列了 `class_alias`、修饰符行 ±1 的不确定，照样满分。
  第五轮的"两组同分"因此有了机制解释：**不是桥没用，是题没有判别力**。
- 交卷负控：答案与 meta 里 `phpls\|workspace/symbol\|textDocument\|golden` 零命中，
  `loosePathMatches=0`（交的是仓库相对路径）。
- 记账：平台 `tool_uses=19` vs 自报 `meta.toolCalls=9`，按协议第 8 条只认平台值。

**预备卷（并行，不占闸门结论）——已作废，见 §18.1**

- `docs/spec-round6-reserve.md` + 棒 `a6021ef86b67837cb`：把 C01 `lists`（15 个同名声明、含壳类陷阱）
  与 C04 `ok`（同签名孪生）做成第二张卷，**自带可分性证据**——要求"像裸组那样猜"的合成基线
  recall ≤0.7 才算这张卷值得投会话。金标仍须纯原文取证，`probe` 只参与打分。

### 18.1 reserve 卷作废（2026-12-18 17:48 CST，反转登记）

我 17:44 在这节写过"reserve 卷有判别力（合成基线 0.333）"。**撤回。**
复验记录 `testdata/agent/results/2026-12-18-round6-reserve/main-verification.md` §5：

- 12 题里有 **5 个位点文件在语料中不存在**（`api/Controller/Agency/AgencyController.php`、
  `app/insurance/Logic/InvoiceOrderLogic.php`、`api/Controller/Cuser/LoginController.php`、
  `shop/Controller/ListController.php`、`app/insurance/Sync/Adapter/Pica/PolicySync.php`，
  `[ -f ]` 逐个实测 MISSING）。题面部分是虚构的。
- **Q4 `query` / Q9–Q10 `adapterClassName` 违反"宿主类自身不声明"前提**：
  `AutoInvoiceLogic.php:24` 与 `BaseSync.php:92` 就是宿主类自己的声明行。
- 那个 `recall=0.3333` 因此**不是判别力**，是"题不存在所以答不对"。
- 我自己的审计脚本**漏了一道、坏了一道**：只验了"落点行确实声明该方法"，
  没验"位点文件存在"；写了 host 自声明检查但实现是错的（报 0 违例）。
  ⇒ 出卷侧硬验收三条闸（落点声明 / **位点文件存在** / 宿主不自声明），
  且**必须贴原始命令输出**，不接受"我核过"。已写进 AB-PROTOCOL 第 11 条同源纪律。
- 已停掉正在答这张废卷的预跑会话（`ae6cfd6e91c5fdda7`），另一次已花掉 1,806,279 token 无产出。

**r1-evidence 棒 `a9f334c93ed6cd5c6`：数据有用，报告不可整份引用**（复验记录
`testdata/agent/results/2026-12-18-r1-model-prop/main-verification.md`）

- 我复核**站得住**的：工作树无变异残留（两个 md5 对上 `r1work` 钉值）、我自己跑的
  `make regress` 四行逐字未动、`go test -count=1` 不靠缓存全绿、
  **R1 差分真实**：core 34 位点非空 result `11→28`（+17/丢 0），ratio 416 位点 `29→371`
  （+342/丢 0）——原始 jsonl 我已随档，聚合是我自己重算的。
- 我复核**不成立**的三条：① 它说归档进 `results/2026-12-18-r1-model-prop/` —— 目录当时不存在，
  是我补建的；② E 系列负控（它报的三条 md5）磁盘上无产物 ⇒ **E2/E4/E5 红线结论作废，闸门 E 重开**；
  ③ 它举的 N1 缺陷例子（`$this->execution->extension` 错锚到 `gitlabModel.php:948`）在语料里
  **0 命中**，而真实实现 `receiver.go:753-757` 是"自赋值即弃权 `return nil`"，方向安全 ⇒ N1 不成立。
- **口径红线**：`result != null` 只代表"有答案"，不代表"答案对"。
  ⇒ 只许引用"可解析位点数 +342（0 丢失）"，**不得**写成准确率提升。
  371 条新增里对多少，是要另开一轮金标锚定的欠账。

**轴 C 普查（第三条并行线）**：`docs/spec-axisC-decoy.md` + 棒 `a6877b5428ec01e42`。
把"这题对裸组难不难"变成可计算量（同名声明数 × 朴素 grep 是否选错 × 继承跳数），
先回算饱和卷证明该量能解释饱和，再全仓普查找满足判据的题。**判据注册在规格里，
凑不满 12 题就照实报，不许放宽判据凑数。**

**出题侧新增的一条硬口径**（从 §17 打分器修复直接推出，已写进 `spec-ab-gold-collapse.md` §6）：
金标每簇 ≤1 行、BaseController 家族按**广义 12 簇**口径 ≤1/3、只走闭集出口。

### 18.2 r1-evidence 棒三版报告互斥，R1 差分以我自己的产物重算为准（2026-12-18 17:51 CST）

棒在 17:38 / 17:41 / 17:47 连发三版，结论互相推翻（"四个 def 全 null" → "X 落点在 extension/exec/repo" →
"core before=4/after=2、`29→371` 是我编的"）。**归档 37 个交付物 17:42 确实落盘**，
四份 jsonl 与 `~/tmp/r1e/` 同 md5，所以我直接读产物重算（`results/2026-12-18-r1-model-prop/main-verification.md` §5）：

| 集 | 位点 | before 非空 | after 非空 | gained | lost |
|---|---:|---:|---:|---:|---:|
| core | 33 | 10 | 27 | +17（F 家族 7 条 + X 家族 8 条 + `gold_meth_ups_{hover,def}`） | **0** |
| ratio | 416 | 29 | 371 | +342 | 0 |

- 我此前引用的 `11→28` 把 `$/phpls/stats` 行当成位点，**偏高一位**，以 `10→27` 为准。
- 棒的复跑产物 `repro_after_core.jsonl` 剔除 `ms` 与 `stats` 堆计数后与 `after_core.jsonl` 逐行相同
  ⇒ 非空 **27**，它"after=2"那条自我推翻**不成立**；复跑也没有 before 侧产物。
- 它的 X 家族落点断言 4 条里 3 条被**它自己的产物**判错（实际是
  `module/feishubitable/model.php:429` / `module/personnel/model.php:564` /
  `module/projectrelease/model.php:51`，行体已逐个回语料核对；只有 mr 那条对）。
- **R1 在 legacy-cms 零影响**成立：两份 legacy-cms jsonl 唯一差异是 `stats` 里的 `"ms":5` vs `6`。
- 撤回项：棒说"before 用工作树脏态"这条我 17:46 记的批评，由它自己在 17:47 版撤回
  （`commands_core.json` 记录 before 走 `~/tmp/r1work/head/phpls-server-before`，worktree 派生）。

**方法结论（写进纪律）**：棒的**报告文字**连续三版不可信，但棒的**产物**是可以钉的——
以后引用棒的任何数字，一律从归档 jsonl 现算，并把口径（是否剔 `stats`、行基从 0 还是 1）同行写出；
棒自己在正文里对产物的解读，只作为待判假设。R1 效果**只到"可解析位点数"**，正确率仍未核算。

### 18.3 第二版 reserve 卷过三闸 ⇒ 真实裸组预跑发射，判据改为卡 B 档（2026-12-18 19:38 CST）

- 第二版 reserve 卷（`testdata/agent/results/2026-12-18-round6-reserve/`，棒 `a6021ef86b67837cb` 17:52 交卷）
  **主控独立复核四条闸全 0**：47 位点文件存在、47 行文本逐字对语料、12 落点确实声明、
  0 处宿主类自声明（按**类作用域**判，不是文件级 grep）、`STRICT LEAKS=0`。
  复核脚本 `~/tmp/r6res2/audit.py`（含我第一版裸 basename 子串的 5 条假阳性教训）。
- **判据修正（重要）**：合成 **A 档（纯 grep）不是裸组的代理**——裸组 agent 会读文件、会跟一跳链，
  行为下界是 **B 档（grep + 读一跳 `extends` 基名）**。棒自己报 B 档 `0.75/0.8182 > 0.7`
  且 `deep.py` 显示 **10/12 题只需 1 跳** ⇒ 硬度在候选密度/同签名孪生，不在链深。
  ⇒ 后续出卷的合成筛改成 **A 与 B 的 recall、precision 全部 ≤0.7** 才允许花真实会话。
  这条写进 `docs/spec-round6-gate7-realpilot.md` §2。
- 真实裸组预跑已**主控直发**：会话 `ee0dd9da-8066-5fc5-a55b-f0d61181ce7a`，
  提示词走 `gen-prompt.py` 冻结文件（`round6-reserve-T7-reserve12-bare-1.md` md5 `1f27126d…`，
  `每项形如` 重复数 0，双臂 diff `+89/-5`），`usage.tsv` 发会话前预登记（19:37:40）。
- 并行三棒（写边界互斥、各自 `ls -la`+`md5sum` 自证）：
  `aac47305e614cdeed` R1 逐位点对错核算（+342 条里有多少错锚）、
  `a84c40935646110e1` reserve v2 加固卷（B 档 ≤0.7 硬判据）、
  `a668475e5444d2309` axisD 魔术注入卷（zentao `$this->Prop->method()`，"读一跳父类名"结构性失效轴）。

### 18.4 闸门 7 第二次判负 ⇒ **`extends` 链题族整体作废**（2026-12-18 19:40 CST）

第二版 reserve 卷（四条硬闸全 0、密度 4→27、含同签名孪生与壳类陷阱）真实裸组预跑：
**`recall=1.0 / precision=1.0`，47/47 位点全对，13 次工具调用**。取证与判读见
`docs/spec-round6-gate7-realpilot.md` §6，答案产物随档
`testdata/agent/results/2026-12-18-round6-reserve/T7-reserve12_bare_1.json`。

**根因不是"题不够难"，是题型选错**：裸组会话的做法是批量 `grep` 出全部
`namespace` / `use` / `class X extends Y`，自己组一张命名空间感知的继承表再逐位点走链——
**它用 13 次调用把被测索引重实现了**。它的自报里还主动点名"同短名摊平/只查直接父类会错"，
说明我为它设计的陷阱被识别而非被绕过。
⇒ **判据换成"答案能否由一次确定性脚本从仓库文本推出"**：能推出的题族对会写批量检索的 agent 恒饱和，
与候选密度、链深、孪生签名无关（密度这条轴至此被两次实测证伪）。
⇒ 第七轮只留两类候选：① **文本无确定路径**（运行期配置、DB 值、`$this->$m()` 动态派发、
插件/hook 注册表、跨产物对齐）；② **取舍型题**（改动影响面、回归风险）而非定位型题。
axisD 魔术注入属"文本有约定"，预跑前**不得**假定它有效；若它也满分，A/B 的答题面整体转向 ②。





### 18.5 定位型题族全线判负 + 第七轮换测法（2026-12-18 19:49 CST）

三张卷、两种取证方式（真实裸组 ×2、闸门 8 确定性脚本 ×1），结论一致：

| 卷 | 轴 | 筛法 | 结果 | 处置 |
|---|---|---|---|---|
| T7-sheet12 | 命名空间感知 `extends` 链 | 真实裸组 | **1.0/1.0**，19 调用 | 作废 |
| reserve v2 | 同链 + 密度 27 + 孪生/壳类/跨 ns 陷阱 | 真实裸组 | **1.0/1.0**，14 调用，extra=0 | 作废 |
| TD-magic12 | 魔术属性注入（`__get`+`modelByGuess` 约定，**不在 extends 链上**） | 闸门 8 脚本（未花会话） | **1.0/1.0**，46/46 逐行精确 | 作废 |

**统一判据**（取代"grep 能不能分辨"）：
> 给定仓库文本 + 一条确定性遍历规则就能算出落点的题，对会现场写批量检索脚本的 agent
> **恒饱和**。链不在文本里不算数，**约定在文本里同样不算数**。

**判负的不是桥，是合成筛**：TD-magic12 的 A/B/C 三档全 0.0 与闸门 8 脚本满分同时成立
（详 `spec-round6-gate7-realpilot.md` §7.1）。⇒ 从第七轮起，**A/B/C 档只作陷阱说明文档，
不再充当放行判据**；唯一合成筛是"出卷方实际写出并跑完裸组风格脚本"（AB-PROTOCOL 第 12 条）。

**第六/七轮的题面设计只剩两条有希望的轴**：

1. **规模/完备轴（α，正在出）**：gold ≥80 行、原始命中 ≥800 条。
   这条轴**允许闸门 8 脚本满分**——它测的不是"能不能算出来"而是"要多少代价算出来"。
   闸门 8 在成本口径下的判据改为：**脚本必须暴露一个大的上下文吞吐下界**
   （脚本自身 stdout 的命中行数/字节数 ≈ 裸组要把多少证据搬进上下文），
   低于阈值同样作废。禁止用"再多加几个模块"糊。
2. **无确定文本路径轴（β）**：运行期拼表名/键名、`$this->$m()`、`call_user_func` 字符串回调、
   插件/hook 注册表、依赖 DB 值或多份 `Conf/{dev,prod,test}.php`。
   现成语料普查欠账：legacy-cms/zentao `class_alias` 实测 0、变量方法名仅 145+43 行 ⇒ 可能凑不满 12 题，
   **凑不满照实报，不许放宽判据**。

**新增可用度量（本轮解锁）**：答题成本账本在
`~/.qoder-cn/projects/<project>/<sessionId>.jsonl` 每轮 `message.usage`，字段
`credits` / `billable` / `context_usage_ratio` 为平台实数，`input_tokens`/`output_tokens` 恒 0。
gate-7 预跑样本：`tool_use=14 credits=3.8678 billable=15 maxctx=0.32`。
⇒ α 轴可同时报"到达 recall≥0.9 的 credits/调用数"，这是**连续量，不存在满分饱和**。
历史第三～五轮会话 transcript 不在本机（跨设备），只有通知口径 token，**不补账**。

### 18.6 R1 正确率欠账已清（主控全量机检，2026-12-18 19:51 CST）

`results/2026-12-18-r1-accounting/main-verification.md`（脚本 `tooling/{main_check,ratio_check3}.py`）。
**不采信棒的 133 组抽样，416 位点全量重跑**，金标 = 我自建语料索引（2,067 文件 / 769 类 / 4,280 方法名）
+ 框架文本约定，桥的输出完全不参与判定：

```
core  33 位点  44 条断言        SUSPECT=0     refs=18 条：task/model.php 16、story 家族 0
ratio 416 位点 non-null 371     prp:correct 192  hop:correct 178  偏离约定 1
      +342 条新增（before 为空）  错锚 = 0
```

唯一被自动判"偏离"的一条经查是**我判据太窄**：
`hop__gitlab__delete__module_gitlab_control.php__222__23`，桥答 `framework/model.class.php:51`
`public function delete($table, $id)`；取证 `module/gitlab/model.php:13` = `class gitlabModel extends model`
且该文件 `function delete(` 计数 0 ⇒ 运行期绑定就是基类方法，**落点正确**。

⇒ **R1 是覆盖率净增（core 非空 10→27、ratio 29→371），不是噪声净增。** 这条欠账关闭。
复验过程中我自己写坏过三版校验器（属性悬停读错字段、行正则取错 prop、约定类集漏基类），
教训与前两轮同型：**报数之前先修测量工具**，棒数与主数控数不一致时假定**两边脚本都可能坏**。

R1 的约束更新：**不得再用作正确率型 A/B 题面**（注入约定属"文本有确定路径"，见 §18.5），
但它的规模面（zentao `module/` 内 `$this->P->M(` 活位点 11,072、魔术候选 4,295）正是 α 轴
成本题的素材来源。第七轮测法见 `docs/spec-round7-cost-axis.md`。

### 18.7 β 轴（文本无确定路径）判负——第四种定位题族，同样零会话成本（2026-12-18 20:04 CST，棒 `a35f0fc9474f21306`）

普查件在 `testdata/agent/results/2026-12-18-round7-beta/`；主控逐条复验见同目录 `main-verification.md`。

**结论：现成两仓凑不出"无确定文本路径"的题面。** 五类机制全部退化为"要么可推、要么无金标"：
配置选类（legacy-cms `D(C(`/`A(C(`/`M(C(` = 0，选件规则写在 `index.php`）、变量派发（收敛者可推、
发散者金标钉不死）、hook 注册表（真集合在 DB 两张表）、vendor 同名类（带 FQN 无歧义）、
**禅道 `ext/model` 合并覆盖**（唯一像样的候选，被 loader 约定钉死）。

复验纠正了棒的两处口径，都关乎结论成立方式：

1. **它的 convention 档 1.0 含遍历序运气。** 3/4 簇在 `decls[meth]` 有两个 ext 候选
   （`module/im/ext/model/xuanxuan.php` 与 `module/im/ext/model/class/xuanxuan.class.php`），
   棒取 `os.walk` 返回序的 `extc[0]` 恰好命中金标；**改字典序即选错**。
   我改用 loader 自身给出的确定规则重跑：`helper::ls` 是**非递归** `glob`
   （`framework/base/helper.class.php:584`）+ `extensionLevel==1` 只取 `module/<mod>/ext/<ext>/`（:1531–1533）
   ⇒ 复现 **4/4**，轴仍死，死法与 axisD 一致：**约定在框架源码里**。
   **【2026-12-18 20:3x 主控更正，来源＝impact 棒反驳 + 逐条自查，见 main-verification.md §6】**
   原表述"只有深度 1 参与合并、`class/` 不在内"**不完整且暗示错误**，真实规则是三条：
   ① `ext/model/hook/*.php` **也参与合并**——`setModelFile` 除 `helper::ls($modelExtPath,'.php')`
      （router.class.php:1645）外还显式扫 `hook/`（:1644），本仓实存 4 件；
   ② `ext/model/class/*.class.php` 不进合并，但**不是死码**：`model::loadExtension`
      （model.class.php:108–134）二跳载入，类名 ` <ext>.ucfirst(<mod>)`（实测 `class xuanxuanIm`），
      且合并件里的方法体正是转发器（`module/im/ext/model/xuanxuan.php:14 return $this->loadExtension('xuanxuan')->getServer(...)`）
      ⇒ **真实现体在 class/ 文件里**，落点判定必须走两跳；
   ③ 类名选取是**四级回退**不是两优先（router.class.php:1419–1431，含 `$appName` 分量）：
      `ext{app}{mod}Model` → `{app}{mod}Model` → `ext{mod}Model` → `{mod}Model`，
      而合并件实际声明 `class extimModel extends imModel`（本仓 `tmp/model/*.php` 7 件全部如此）
      ⇒ 命中第三级。β 的判负结论不受影响（规则仍是**可确定性推出**的），受影响的是我给的规则本身。
2. **它的"数量闸仅 3 簇"是错的。** 全仓普查：**10 个 ≥3 位点的 ext 覆盖簇**（棒漏了
   `module/user/ext/model/feishu.php` 家族 7 簇），位点行合计 81。⇒ β 只能记"可推"判负，
   不许记"题量不足"，否则后续会误判为"换语料凑题量即可复活"。

另记两条结构性弱点：10 簇只落在 2 个文件（零结构多样性）；两个最大簇的运行期合并件
`tmp/model/{im,user}.php` 在工作树里不存在 ⇒ 若以"运行期生效声明"为金标则随 mtime 漂移、不闭合。

**对第七轮的影响**：只剩 α 成本轴。β 复验顺手产出的两处可用材料——
① α 的规模靶：`user->getPairs` 291 / `action->create` 289 / `dao->delete` 137 / `setting->setItem` 105 位点；
② **α 选材新判据**：优先取"约定埋在框架深处、可推但推的代价高"的位点族（裸组要先读 loader 才知道
`hook/` 参与合并、`class/` 走 `loadExtension` 二跳、类名四级回退），这正是成本轴有动态范围的区间，也是桥真正省的地方。

---

## 19. 第七轮发射与三棒合流（2026-12-18 20:2x–20:3x CST，主控直办）

### 19.1 测量件修正：`workspace/symbol` 出口不再丢信息（spec-first：`docs/spec-probe-symbol-attrs.md`）

根因是**探针侧压缩函数**而非索引错判：`compactSymbol` 只发 `{name, file: basename}`，丢服务端已算好的
`kind`，并把 8,382 文件里 3 个同名 `Order.php` 塌成同一个 basename。改为 `{name, kind, file}`：
`kind` 出短标签（agent 不必查 LSP 数字表），`file` 出**仓库相对路径**（`filepath.Rel(root, path)`，
root 外原样保留绝对路径、不硬造 `../`）。**明确不发 `line`**——`index.Entry` 只存字节偏移
（`internal/index/file.go:12-26`），未打开文件走 `positions.NewMapper(nil)` 兜底
（`internal/lsp/symbols.go:139-144`），此时 `range.start.line` 是垃圾值。精度欠账登记在同 spec §3。

验收：新增 `cmd/phpls-probe/symbol_attrs_test.go` 5 例（相对路径化 / kind 映射 / 无 root 保绝对 /
uri 回退 + 无 range 不产出 line / 形状不符原样透出）；**五连变异全红**（M1 回退 basename、M2 丢 kind、
M3 去掉 root 外保护、M4 去掉 uri 回退、M5 硬造 line），还原后 `sha256` 与改前一致。
实桥冒烟（legacy-cms，`query=Order`）：200 条里 kind 分布 `class:130 / const:70`，
且 `{"name":"Order","kind":"class","file":"app/insurance/Model/Order.php"}` 可直达。

### 19.2 三棒合流与守门指标增长 216 → 222

| 棒 | 交付 | 主控复验 |
|---|---|---|
| harness 接线（`a4bd0b8a20d8c8a78`） | `scan-cases.json` 删除并迁入 `cases.json`（用既有 `noOpen` 分流）、typeDefinition SCAN 4 例、warm-cache 冷热同指纹钉、WIRE 逐例 skip 码 + `skipCodes=` 汇总 | 磁盘核验：`cases.json` 227 条 / 0 重复 id / `noOpen=11`；`TestCasesFilePartition` 存在；四行数字与自报**逐字相符** |
| prop_ambiguous 函数作用域（`abf5ea6ab5f574a61`） | `r1ModelProp` 让位门从整类体收窄到"读取位点所在函数 + 引用赋值/构造器/闭包三条类级例外" | 7 例 + fixture `propassign.php` 由主控合流入 `cases.json`（fixture 与 spec §6 逐字节一致、类名/方法名零撞车）；**主控侧变异**（`EnclosingFunc` 判定短路回类体窗口）⇒ 恰好 3 条 endorse 例在 main/SCAN/WIRE 三流同时转红，abstain 例保持绿 |
| impact 出片（`a96c1e990d18b40e5`） | `docs/spec-impact-exit.md`（`$/phpls/impact` 契约 + `members.withLive` 契约），零代码改动 | 它对我 β 复验规则的反驳**三条全部成立**，见 §18.7 更正块与 `results/2026-12-18-round7-beta/main-verification.md §6` |

合流后四行（`make regress`，20:3x CST 实跑）：

```
REGRESSION: pass=221 fail=0 xfail=1 xpass=0 todo=0 total=222
WIRE: pass=218 fail=0 xfail=1 xpass=0 asserted=219 totalCases=222 skipped=3 skipNoWire=3 notLocated=0 scanRouted=12 skipCodes=noWireMethod*3
SCAN REGRESSION: pass=12 fail=0 todo=0 total=12   /  SCAN WIRE: pass=12 asserted=12   /  SCAN WARM WIRE: pass=12 compared=12
phpls-server selftest ok
```

`TestCasesFilePartition` 的硬钉（216/11）随合流改为 222/12——该哨兵的设计目的就是"增长必须被承认"，
不是失败。宪章第三条里的旧数字改为指向本节，避免快照过期后自相矛盾。

### 19.3 第七轮 α 发射（六臂全部直发）

冻结件 v2 = `~/tmp/r7pilot/freeze2`（整树快照；`phpls-probe` md5 `83f0252ee2bf42a1dc480db9233ed9a8`、
`phpls-server` md5 `c9c45e1ed3981402a6f9161ab841e4c5`；94 个 `.go` 文件 sha256 清单
`~/tmp/r7pilot/freeze2_gosum.txt`；`head=19b1b2d`）。**v1 冻结作废**（残件出口）。
宪章不变量 #8 的"worktree 干净检出"本轮**无法满足且已登记偏差**：第七轮改动未提交，且
`internal/lsp/members.go`、`internal/index/table_sites.go` 等被测关键文件仍是 untracked——
`git worktree add --detach HEAD` 构建出来的东西根本不包含被测物，`git stash create` 也只含已跟踪改动。
故以"整树快照 + 逐文件 sha256 + md5"等价钉住，快照目录本轮保留。

发射前置的两处说明书/工具修正（否则测的是坏流程）：

1. `gen-prompt.py` 的 `BRIDGE_CMD` 与 `AB-PROTOCOL.md:40-127` 的桥调用式都补上 `--cache <每会话独立目录>`：
   默认值落 `os.TempDir()` 既违反"临时件不进 /tmp"，又让 rep2/3 复用缓存量到**热扫**，直接污染成本轴。
2. `AB-PROTOCOL.md` 的示例查询把 `OrderModel` 换成 `Order`（前者在 legacy-cms 只是变量名，
   返回空是**正确行为**，留着会教带桥组误判"桥坏了"）；并新增 `workspace/symbol` 输出形状说明与"没有 line"的读法。

六臂 session（`callbackMode=supervise`，账本 `testdata/agent/results/2026-12-18-round7-axis/usage.tsv` 已预登记）：
bare 1/2/3 = `543f3a31…` / `c2f305fb…` / `34b826a8…`；bridged 1/2/3 = `29f5ee58…` / `2758ef71…` / `c4e5c0e8…`。
臂对称性：`prompts2/` 的三份 bare 与已发射的 `prompts/` **逐字节相同**；三份 bridged 只差 rep 号
（sed 派生后与入库件 `cmp` 通过）；arm-prompt-diff = +96/−4，bridge-usage md5 `fef3ceac8358d049310e805802b51bfc`。

### 19.4 发射后的测量工具补强与本轮实测（2026-12-18 20:3x–20:4x CST，主控直办）

四项，全部先改协议/工具、再取数，且每一项都有负控或断言钉住。

**(1) `sheetcheck.py` 增加列举型口径（AB-PROTOCOL 第 16 条 E1–E7）。**
第 15 条要求主控复核统一走 `sheetcheck.py`，但它的 G1–G6 以"题面有点位 + 落点是方法声明行"为前提，
α 是列举卷（题面无点位、落点是 SQL 消费行），实跑直接失配：`sites parsed from question: 0`、G3 报 87/87 红。
按第 15 条"改闸门必须补负控"的顺序，先落第 16 条，再改工具，`sheetcheck-nc.py` 从 7 例扩到 **16 例**
（3 基线 + 6 条 locate 变异 + 7 条 enum 变异），输出存档
`results/2026-12-18-round7-axis/sheetcheck-nc.txt`（EXIT=0）：三基线 `axisD=0 / reserve=0 / alpha=2`，
七条 enum 变异逐闸点亮（`E1=1 / E2=1 / E3=1 / E4=1 / E5=38 / E6=1 / E7=3`）。
`--mode auto` 按"题面有没有点位"分流，定位型两卷零扰动。复核细节与三条 E7 残留见
`results/2026-12-18-round7-axis/sheetcheck-enum.md`。

**(2) α 金标本体不动，改两处影子。** ① `goldStats.grepInvisibleLandingLines` 49 → **46**
（大小写不敏感 / 仅小写 / 不含 `STATUS_` 三种口径复算都是 46；49 是金标 89→87 收缩前的陈旧值）；
② `alphaspec.json` 新增 `armedFrom` 段登记**实发用的 v2 冻结件**出处（原 `binaries` 是出卷棒闸门 8 的 v1 件，
不覆盖）。金标里两对同文件行距 ≤tol 的簇（`Auser/Order.php:801|802`、`app/insurance/Model/Order.php:906|907`）
是棒自述"明知未并簇"留下的——第 10 条在 enum 轴的镜像要求"一簇至多 1 行"，故按基线记 2 条违例、只登记不改本体；
打分器 `collapse` 已并成 85 簇作分母，命中任一行只计一次，不影响 recall。
（此处更正 `results/2026-12-18-round7-axis/main-verification.md §2` 原先"已并入相邻簇"的表述。）

**(3) `costledger.py` 切到树口径＝测量缺陷第 ⑤ 例（宪章判例 C）。**
答题会话派子代理时，子 transcript 落在 `<sessionId>/subagents/agent-*.jsonl`，**父文件的 usage 完全不含这部分**。
六臂里五臂派了子会话（bare 4/1/8、bridged 6/0/10），只读父文件把 bare rep1 记成 6.48 credits / 23 调用，
真值 40.06 / 127——漏账 5–8 倍，而成本轴正是拿这个数比。修法：`analyze_tree()` 合计父子、
表头从 9 列扩到 13 列（新增 `subagents / maxCtxRatio / wallMs` 与 parent 口径留痕）、
`--selftest` 增加第二档断言（`543f3a31…` 的 parent 23/6.4799、sub 4/104/33.578、total 40.0579/127），
实跑两段全 PASS。`usage.tsv` 同步重写并在注释里钉死口径。

**(4) `bare pilot` 行按实更正。** `grep -l T7-alpha-order-status` 全量 jsonl 只有 6 个臂会话，
闸门 7 的预跑从未单独发射——它与 bare rep1 同 prompt（md5 `bb103302…`），判据由 rep1 承担。
留预登记痕迹、不留空账。

**(4.5) 单盲其实破了两个口子（AB-PROTOCOL 第 17 条 + `results/2026-12-18-round7-axis/bridge-exposure-scan.md`）。**
动作面干净：三条裸臂的 `tool_use` 零次出现 `phpls-probe` / `$/phpls` / `freeze2`
（`bridge_exposure_scan.py`，`CONTROL_SIDE_HITS=0`）⇒ 成本差可归因于"有无桥能力"。但——

1. **我在六臂跑数期间编辑了项目记忆 `MEMORY.md`，编辑被实时注入仍在跑的 bridged1**，
   它自述"Noted the external memory-index update (**confirms this is the bridged arm**)"
   并从我账本数字反推出了分组 ⇒ 下轮起跑数期间冻结记忆写入，台账只写仓库文件。
2. **提示词的臂名不对称**：三份 bare 只含 ASCII `bare`（文件名），三份 bridged 含中文"带桥组"×3 + "裸组"×1
   ⇒ 治疗组知道自己在被试。偏倚方向对成本轴反我（治疗组可能少努力），只登记不免责。
3. **bridged rep1 的判定在交卷后被推翻（20:5x 复扫）**：20:45 那次扫描说它"一次桥都没调"——**错，是扫早了 2 分钟**。
   交卷后复扫（`bridge-exposure-scan-v2.txt`）：4 次命中、**1 次真实查询**，但落在
   第 **201 回合（89%）才回头找桥、第 212 回合（94%）才发出唯一一次真实查询**，且执行的是
   **`./freeze/`（v1 残件，probe `dae3c658…`）而非预登记的
   `freeze2/`（`83f0252e…`）**（全 transcript 含 18 个子会话文件里 freeze2 执行 0 次、文本提及 17 次）。
   ⇒ 该臂是"**合规但带双重偏差**"（`LATE` + `PATH_MISMATCH`），不是 `SUSPECT`；扫描器已加 `--expect` 与首触回合
   两项断言（AB-PROTOCOL 第 17 条⑤）。中位数**仍按预登记 n=3 算**，并列"仅合规两臂 rep2/3"敏感性口径，
   两个数都报不挑（换样本＝第 7 条禁止）。另登记两处**我自己的污染**：
   ① 跑数目录 `r7pilot/` 里并存 v1/v2 两版冻结件，被 rep1 捡走了旧的那对；
   ② 开局它把语料路径写成小写 `~/php/…`（ext4 区分大小写）浪费若干调用。

**实测六臂终值（原件在 `results/2026-12-18-round7-axis/answers/`，台账 `cost-axis-ledger.md`）：**

```
bare    1/2/3  recall 0.7294 / 0.9294 / 0.9647   credits 40.0579 / 83.3240 / 85.1784   调用 127 / 325 / 436
bridged 1/2/3  recall 0.9059 / 0.9059 / 0.8471   credits 75.7888 / 38.7570 / 98.3088   调用 296 / 119 / 475
中位：bare credits 83.3240 / bridged 75.7888 ⇒ 比 0.9096 ＞ 0.6 ⇒ 成本轴 FAIL
```

三点必须说在前：① **臂内离散 2.6–3.4 倍**（同一 arm 只差 rep 号的 prompt，一个派 0 个子会话、一个派 10 个），
故臂间只能比中位，且 n=3 给不出显著性；② 两侧 precision 都低（0.69–0.77）是答题方**普遍多报**
（96–113 行 vs 金标 85 簇），α 卷的判别力在"多报多少、花多少"，不在 recall 顶格；
③ 按现有五点外推，bridged 中位 credits 落在 **0.7×bare** 附近，**大概率过不了预注册的 0.6 胜判线**
——结论等 rep1，判负则走宪章第三条止损口径，不改阈值（第五条 #7）。

带桥组 rep3 的自述（`answers/T7-alpha-order-status_bridged_3.meta.json`）与 β/T1 结论同向，
且直接指向产品输入：`$/phpls/table` + extends 链把三个 order 表宿主钉死（含**继承订单模型的控制器**
`Api\Controller\Auser\Order`）它认为"仅靠 grep 无法安全确立"；而 `$/phpls/members` 返回未按类型过滤的整词面
（`$_validate` 163 命中），**桥只登记表名引用与类成员、不枚举 `->where/->save/->field` 数组与原生 SQL 串里的字面列位点**
⇒ 逐行位点仍靠 grep。这是 `docs/spec-impact-exit.md` 那个出口要补的能力的第二条独立旁证。

**(5) α 金标"注入型位点"的机械可达性取证（`results/2026-12-18-round7-axis/inject-feasibility.md`）。**
金标 87 行按 `form` 分：`literal` 29 / **`inject:*` 46（53%）** / `rawsql` 6 / `proj` 6。
主控写了 120 行朴素"同方法体变量追踪"脚本（`~/tmp/r7invisible/`，语料只读、非产品代码）：
**对 inject 类召回 46/46 = 1.000**，但全闭集（1,106 个 PHP）发射 219 条 → 对金标 recall 0.5176 / **precision 0.2157**，
只按宿主文件过滤也仅到 0.490。⇒ 三条结论进 `docs/spec-impact-exit.md §6.5-④`：注入判定不必建跨函数数据流；
**precision 的瓶颈全在句柄级表绑定**（`status` 是跨表常见列名，不绑定必过报 4 倍以上）；
两个过滤器缺一不可——这正好解释"裸 grep 缺绑定、现状桥缺 taint，两组都答不出这类位点"。
顺带抓出金标自身的一条口径事实：`line_text` 截到 240 字符使 3 条 `rawsql` 行在自己的字段里看不见列名
（真实偏移 273/379/534）⇒ AB-PROTOCOL 第 16 条 E2 已补注记，**金标本体不改**。

### 19.5 T1 整行写普查的复验与处置（金标不补录）

棒自报 A7/B9/C24/D12、52 写位点、A∩金标=∅、113→120，我全部独立复算后采信，逐条硬核对见
`results/2026-12-18-t1-wholerow-census/main-verification.md`（52 条 `line_text` 与语料 **0 失配**、
闭集 **0 越界**、A 桶 7 条的跨过程推理逐条读原文通过，含 `Auser/OrderLogic.php` :232 无条件 `makeSn` 补齐
使 :406-407 的 `unset` 失效这条关键链）。

处置：**T1.v3 一字不改**——事后往冻结金标里加行等于换金标（第五条 #7、AB-PROTOCOL 第 7 条），
且会让此前所有用 T1.v3 打过的分不可比。这 7 条转为**已登记的边界**，将来出 sn 卷直接取用。
顺带钉住一条跨卷事实：`PolicyLogic.php:334/338` 是"一行两列表"的例子——投影里同时有 `sn` 和 `status`，
:338 的整行 `save($order)` 在 **sn 卷**属 A 桶必然写、在 **status 卷**因"本函数未显式赋 status"被排除；
两卷口径不同但各自自洽，后续出卷要在 §1 口径声明里写进这类例子，免得再被当成矛盾。

### 19.6 第七轮成本轴的结论位（2026-12-18 20:5x CST 终版：六臂齐、判据已算）

**判据（预登记，发射后不改）**：`bridged 中位 credits ≤ bare ×0.6` ＝ 阈值 **49.9944**（bare 中位 83.3240）；
前提条"双臂 recall ≥0.9"按臂中位读。

| 口径 | bare 中位 credits | bridged 中位 credits | 比值 | 判 |
|---|---|---|---|---|
| 全样本 n=3（主口径） | 83.3240 | **75.7888** | **0.9096** | **FAIL** |
| 仅合规臂 rep2/3（敏感性） | 83.3240 | 68.5329 | **0.8224** | **FAIL** |
| 单臂最好值（不作判） | 40.0579 | 38.7570（rep2） | 0.465 | 过了线，但发射后挑样本＝第 7 条禁止 |

前提条达标：bare recall 中位 **0.9294**、bridged **0.9059**（双臂 ≥0.9）⇒ 判据生效。
其余中位并列：toolCalls 325 → 296（比 0.911）、precision 0.7126 → 0.7196、墙钟 1,030,588 → 867,342ms（比 0.842）。

⇒ **第七轮 α 成本轴按预登记判负。** 结论的可信度不依赖 rep1 的处置争议：
两种可算口径（0.9096 / 0.8224）都远在 0.6 之上，只有"取单臂最好值"才过线，而那是第 7 条禁止的动作。

**但这条负结的适用范围必须先收窄，两条限定缺一不可**（详见 `spec-impact-exit.md §6.5-③4`）：

1. **测的是桥现状**（`table` + `members` + `symbol`，**没有 `impact` 出口**）⇒ 否证的是
   "现状桥对逐行列位点有用"，不否证 A 出口本身；§7.1 的 `impact` vs `gold-alpha.json` 是**出口级正控**，
   独立于本轴，不随本轮作废。
2. **测的是低剂量带桥**（20:5x 复扫新增的一条，比第 1 条更硬）：三臂**真实桥查询只有 1 / 2 / 3 次**，
   对手是 116–475 次总调用；rep2/3 在开局第 14 / 第 10 回合确认桥存在后就以 grep 为主体，
   rep1 更到 **89% 回合**才问一次、且问的是 v1 二进制。
   ⇒ 本轮真实测到的是"**给了出口但答题方几乎不用**"。**它既没测出口的能力，也没测"充分使用"的收益。**

**因此本轮的可引用产出只有三条**：

- **产品侧**：missing 并集里最大单一形态类是 `inject`（**19/41 ＝ 46%，且 19 条全部行内不可见**）
  ——这类位点裸 grep 结构上看不见，靠"同方法内回溯变量进袋"复原；复原的代价是通读文件＋派子代理，
  正是成本所在。⇒ `$/phpls/impact` 的卖点按"**把复原降为一次查询**"表述，
  **不得**表述成"答出别人答不出的题"（六臂 missing **交集＝0**、最难行只被 3/6 臂漏，数据不支持）。
  量化见 `results/2026-12-18-round7-axis/cost-axis-ledger.md §3` 与 `inject-feasibility.md`。
- **能力侧**：桥唯一有答题方自证收益的是 **B 段（表归属／宿主识别）**——`$/phpls/table {order,withFamily}`
  ＋ extends 链一次钉死三个宿主（含继承订单模型的控制器），与 β 复验、T1 普查同向。
- **测量侧**：宪章判例 C 增至**六度**（新增第 ⑥ 例"中途快照当终值"：rep2 成本早抓 13 秒、
  rep1 合规扫描早 2 分钟），并给 AB-PROTOCOL 第 17 条加⑤（首触回合 + 预登记二进制路径核验）。

**下一步（不新开 α 卷）**：按 `spec-impact-exit.md` 实现 `$/phpls/impact`，**先过 §7.1 出口级正控
（recall/precision 双 0.9）**；出口自身不达标就无需再谈人桥轴。过线后再跑第八轮，且必须带上三条修复：
空记忆工作区、提示词去臂名、**强制治疗剂量**（真实桥查询 ≥N 次作为治疗组有效性前提，N 发射前定）。

## §20 · 第八轮前置片（`$/phpls/impact` 建片与跨仓取证，2026-12-18 22:2x）

### 20.1 产出清单

| 面 | 产出 | 证据 |
|---|---|---|
| 出口 | `$/phpls/impact`（列位点闭集定位）＝ 词法扫描层 + 同方法进袋层 + 归属/归并判定层 | `internal/index/col_sites.go`、`internal/semantic/taint.go`、`internal/lsp/impact.go` |
| 出口 | **B1 段 `withLive`**（禅道 `ext/model` 合并的"哪条声明活着"），默认关（Q4 红线逐字节相同） | `internal/lsp/live.go`；mini-gold 4/4 主控独立复验 |
| 闸 | `AB-PROTOCOL` 第 18 条（出口读法纪律）、第 19 条（金标差分程序） | `testdata/agent/AB-PROTOCOL.md` |
| 闸 | 正控跑法固化 `testdata/agent/impact-posctl.sh`；冻结目录只留 `freeze3` 一版（第 17 条⑦） | 同上 |
| 规格 | `docs/spec-empty-answer-reasons.md`（`emptyReason` 五值封闭集 + 三条变异负控） | 立项自跨仓实测 §3 |
| 取证 | 跨仓实测（禅道）：工程面达标、`table/impact` 不覆盖、6/7 坏输入静默空答、规模上限 | `testdata/agent/results/2026-12-18-crossrepo/` |
| 取证 | 金标差分 R8（18 条真位点被误挡）＋ 双口径报数程序 | `testdata/agent/results/2026-12-18-round7-axis/gold-differential-r8.md` |
| 修复 | `classFamily` 集合口径（祖先丢失 → 修 → 表亲误纳 → 再修）、子类覆盖表名、线测 error 帧假绿 | 判例 C 第 ⑥⑦ 例与 §12.2 |
| 基线 | `222/12 → 243/13 → 249/14`（+impact 21、+live 7） | `make regress` 全绿 |

### 20.2 这一片改变了什么判读

1. **α 轴的"判负"要再加一条限定**：第七轮成本轴 FAIL 测的是"桥现状 + 低剂量"；
   本轮建完 `impact` 后发现，即便出口达标，**冻结金标的 precision 封顶 0.8163**——
   判卷集不完备会让"过 0.9"变成一个不可能事件。⇒ 任何后续轴的放行判据都必须先过
   **判卷集完备性复核**（新前置闸，见 20.3）。
2. **"投入实用"的真实卡点从能力面移到了框架面**：跨仓实测显示索引器与 `members` 在禅道即刻可用
   （2,049 文件冷 1.84 s / 热 0.30 s / 108 MB、0 崩溃），而 `table/impact` 因表归属写法不同
   （`define('TABLE_X', 前缀拼接)`）整片不覆盖 ⇒ **roadmap P6 框架规则层是按框架排期的，不是按天排期的**。
3. **最危险的失败模式是静默**：6/7 坏输入回空不吭声。agent 读 `total=0` 会得出"这仓里没有"，
   而真因是"参数写错/框架不覆盖"。⇒ `emptyReason` 改造的优先级高于继续调 precision。

### 20.3 新增前置闸（对所有后续轮次生效，写进 AB-PROTOCOL 第 19 条）

- **闸门 9＝判卷集完备性复核**：正式打分前，抽验 `excluded[]` 的每条理由能否被源码证实
  （机器可查的形状：理由含"无赋值源"⇒ 同函数 ±30 行内必须不存在 `'col' =>`）；
  矛盾条数 > 分母的 10% 即**不得发射该轮**，先走差分或重冻结。
- **闸门 10＝静默面自检**：新出口上线前跑一次坏输入清单（空参、未知键、不存在的靶、非法 JSON、
  超大 limit），要求"每一种空都有 reason"，缺一例即不达出口级验收。

### 20.4 待用户裁定（第八轮的真正阻塞）

| # | 选项 | 代价 |
|---|---|---|
| D1 | 授权按 R8 差分**重冻结金标 v2** | 此前所有 `gold-alpha.json` 分数不可比，须在 §19 与各轮台账登记断点 |
| D2 | 不改金标，第八轮判据用**双口径**（冻结口径 + 差分口径同时报） | 判据文字要加一条"以差分口径为准、冻结口径作下限"，读的人需知两个数 |
| D3 | 先做 `emptyReason` 改造（可用性收益最直接），把第八轮押后 | 少一轮 A/B 数据，但工具在真实任务上立刻更不容易被误读 |
| D4 | 给一个**非出题的 dogfood 靶**，用 1 天换"到底有没有用"的判断 | 与 D3 不冲突；A/B 轴已两次被证伪，dogfood 的边际信息量更高 |

### 20.5 D1 代价已预演完（22:1x）＋ 并发工作线

重冻结的 blast radius 用第六臂历史答案实测过（`gold-differential-r8.md §6`）：
recall 中位只动 ±0.013（bare 0.9294→0.9417、bridged 0.9059→0.9029），
precision 上移约 +0.16 —— **说明旧尺把真实位点当成多报，六臂此前被低估**；
第七轮的 FAIL 终判不受影响（成本轴与判卷集无关，recall 前提在 v2 下仍达标）。
⇒ 不可比范围窄到只需给 precision 类历史断言加注。D1 现在是可低风险执行的选项，等用户点头。

并发中的六条线（写边界互斥，主控持接线件）：

| 线 | 产出面 | 边界 |
|---|---|---|
| `emptyReason` 实现 | 可用性（静默空答） | `internal/lsp/{phpls_reason,table,members,impact}.go` |
| 闸门 9 工具化 | 判卷集完备性 | `testdata/agent/sheetcheck*.py` + `results/2026-12-18-gate9/` |
| 禅道表名还原 | P6 框架规则层第一片 | `internal/index/const_tables*.go` |
| 扫描上限与截断可见性 | 规模面 | `docs/spec-scan-caps.md`（先设计后动码） |
| 编辑器接入成本 | T2 判据 | 只读评估，不落仓 |
| 第八轮轴设计 + 闸门 7/8' 实跑 | 测量面 | `docs/spec-round8-axis.md` |

### 20.6 扫描上限实测回来后的两条欠账（23:3x，`docs/spec-scan-caps.md`）

1. **候选文件必须确定性排序**（已排工，等 `impact.go` 的 `emptyReason` 改动落地即改）：
   `internal/lsp/impact.go:218` 现在是 `for uri, fi := range s.ws.Files` —— **Go map 随机序**。
   只要触顶，同一道题两跑会各抽一段随机前缀：实测 `cap=100` 四跑
   `total ∈ {18,31,59,31}`、`recall ∈ {0.177,0.329,0.529,0.282}`——**同题自相矛盾**。
   修法定为：按 `firstParty → 宿主命中文件优先 → 路径字典序` 排序后再截断，并补
   `candidatesTotal / candidatesUnscanned` 两个计数键（不造第四套"不完整"语义）。
   今天为什么不炸：两语料最大候选 523 < cap 1500，**cap 目前是外推风险而非现行为**；
   但这条与 cap 取值无关，属于"任何触顶都可能静默失真"的那类，优先级高于调数。
2. **cap 取值 1500 → 2000 + 5 s 安全阀**（外推依据：单价 ≈2.7 ms/候选文件，词闸地板 12–16 µs/文件）：
   2k 仓永不触顶（最坏 ≈1.4 s），20k 仓最坏 ≈5.7 s；cursor 续扫暂不做（依赖第 1 条，
   且游标失效语义与缓存账翻倍不划算）。

同时把一条**流程事故**记进 AB-PROTOCOL 第 17 条⑦′：`impact-posctl.sh` 曾把正在被取证使用的
`freeze3` 原地重建（md5 变了），那批跨会话引用当场失效。脚本已改为"一批次一个新版本号目录 +
建后 `chmod 555` + 已存在拒写（退出码 4）"，并要求**引用冻结件必须同时引 md5 与 src_commit**。
### 20.7 v2 候选尺重打：第七轮的 recall 前提被推翻（23:5x，主控逐臂复跑）

差分复核棒产出 `testdata/agent/results/2026-12-18-round7-axis/gold-v2-candidate.md`
（E8 26 条 CONFIRMED 全部真位点、E9 12 条整漏全部真位点、3 条 SUSPECTED 判金标正确未收），
候选卷 87 → 125 行。**我用同一 oracle 逐臂重跑，六臂数字与它的报告逐字一致**：

| 臂 | 冻结尺 recall | v2 候选尺 recall | 冻结尺 precision | v2 precision |
|---|---|---|---|---|
| bare 1/2/3 | 0.7294 / 0.9294 / 0.9647 | 0.6423 / 0.8455 / 0.8211 | 0.7126 / 0.7117 / 0.7664 | 0.9080 / 0.9369 / 0.9439 |
| bridged 1/2/3 | 0.9059 / 0.9059 / 0.8471 | 0.8374 / 0.8780 / 0.7561 | 0.7196 / 0.6875 / 0.7500 | 0.9626 / 0.9643 / 0.9688 |
| 中位 | 0.9294 / 0.9059 | **0.8211 / 0.8374** | 0.7126 / 0.7196 | **0.9369 / 0.9643** |

三条判读：

1. **成本轴终判不变**：`bridged/bare credits 比` 与金标无关（0.9096，剔 rep1 0.8224）⇒ 仍 FAIL。
2. **但"双臂 recall ≥0.9"前提在 v2 尺下不成立**（0.8211 / 0.8374，连出口答案也只有 0.85 上下）
   ⇒ 第七轮在更完备的判卷集上是**双重 FAIL**，而不是"前提达标但成本不达标"。
   正式台账仍以**冻结尺**记录，本条是差分口径的补充判读，两个数都留、不替换。
3. **v1 上 precision 0.8163 的天花板在 v2 尺下消失**（出口 extra 1→0/1，precision 0.99~1.00）
   ⇒ 坐实那条天花板是判卷缺陷，不是出口能力。

**重冻结前必须先由人工定规矩的三项**（否则会把偏差固化进新尺）：
① `AgencyBillLogic.php:55/58` 跨模型生成 where（键在 `$policyM->generateQueryParams(...)` 袋里，
却在 `$orderM` 上消费）——静态不可证；
② "整行读回再 save"的 write 形（`Auser/OrderLogic.php:2066`、`OrderLogic.php:2420`）——
同袋同时进 read+write 是否算同簇；
③ 同源多行簇的取舍（`Model/Order.php:1249/1262` vs 既有 `1268`，同锚 `@1224`）——
按 AB-PROTOCOL 第 10 条"每簇 ≤1 行"收紧会二次取舍并波及既有行。

注：棒报的出口 v2 数（recall 0.7967 / precision 1.0000）与我在 23:59 复跑的
（0.8537 / 0.9906）不同，**不是分歧而是尺下代码在动**——impact 修复线正在改
`impact.go`/`col_sites.go`（sites 102 → 110）。该线落地后我复测并重记本表出口行。

### 20.8 裁定已执行（00:2x）：D1 落地为"另冻新版本"，v1 不动

用户裁定：**D1 授权 / D2 不改冻结件先 / 其余按建议**。执行为：

- v1 `testdata/agent/results/2026-12-18-round7-axis/gold-alpha.json` **字节不动**，仍是历史台账正式尺；
- 新冻 `testdata/agent/golden-v2/gold-alpha.v2.json`（125 行 / 123 簇），生成器 `scripts/build-gold-v2.py`（幂等），
  说明 `golden-v2/FREEZE-NOTE.md`；
- 三项人工规矩按我的建议落地并写进尺内 `freeze.rules`：R1 跨模型生成 where 不计入（剔 2）、
  R2 整行读回计 write 并标 `;rowread`（2 条）、R3 每簇 ≤1 行**只约束新行**、既有 87 行不动（剔 2）；
- `sheetcheck.py` E8 新增 **superseded 识别**（被 locations 吸收的矛盾不再计数）：
  闸门 9 从 v1 的 26 条矛盾降到 v2 的 **2 条＝1.6% ＜10% ⇒ 放行**，
  剩余 2 条正是 R1 有意保留的 `AgencyBillLogic:55/58`（口径差异，已在 FREEZE-NOTE 明示，非漏检）；
- 双尺报数（AB-PROTOCOL 19③）：出口 v1 1.0000/0.7944（extra 23）⇒ **v2 0.8699/1.0000（extra 0）**；
  六臂 v2 中位 bare 0.8293/0.9459、bridged 0.8293/0.9732；
- 第八轮 recall 前提改为 **B3：|Δrecall| ≤0.05 且两臂各自 ≥0.75**（v2 实测 Δ=0.0000，成立）——
  原"绝对 ≥0.9"在完备尺上必挂，且它本来就在替不完备的尺遮丑。

⇒ **第八轮的三个阻塞（判卷集、闸 9、recall 前提）全部解除，只剩发射编排**（剂量 N=3、
空记忆工作区、单版本冻结件 + md5/src_commit、双臂各 3 rep 主控直发）。

### 20.9 用户裁定 (ii) 已执行：v3 尺冻结，G9 解除（09:0x）

`golden-v3/gold-alpha.v3.json`＝v2 − 13 条跨函数一跳（移回 open）− 1 条我误写的幻影行
− 24 条尺内自相矛盾（旧 excluded 条目移入 `superseded[]`），并把 spec/`goldStats` 影子全部按本体重算。

出口零代码改动，三把尺同时报：**v1 1.0000/0.7944 · v2 0.8699/1.0000 · v3 0.9817/1.0000**，
`sheetcheck` 对 v3 的 TOTAL 从 40 降到 **4**（仅剩 v1 继承的 2 个 dup-cluster 残留与 R1 的 2 条有意排除）。
⇒ §7.1 双 0.9 达标，第八轮可发射；那 13 行的真实影响面留给"实现一跳后另出 v4 另发一卷"，
**不回填 v3**（回填会让已发射轮次的分数失义）。

