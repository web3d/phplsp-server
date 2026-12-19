# Spec: 框架魔法调用普查与规则表草案（framework-rules-census）

> begin_at: 2026-12-18 16:30:00 +0800
> 仓库: `~/Go/phpls-go` ｜ 语料: `~/PHP/pms-fork`（主样本，2,067 php / 384,916 代码行，脱敏口径见 §1）、`~/PHP/legacy-cms-repo/legacy-cms`（对照，8,454 php / 1,476,879 行）
> 产物目录: [testdata/agent/results/2026-12-18-framework-rules/](file://~/Go/phpls-go/testdata/agent/results/2026-12-18-framework-rules/)（普查脚本、全量站点 JSON、probe 原始回执；语料内容不入库）
> 上游文档: [spec-agent-comprehension-roadmap.md](file://~/Go/phpls-go/docs/spec-agent-comprehension-roadmap.md) §2.2/§2.3/P6
> 本文只做普查与规则草案，不改生产代码；数字均为**实测**，旧数对账见 §6。

---

## 0. 一句话结论

**ZenTao 系魔法调用的可闭合上限比 roadmap 预想的小、也更集中**：真正需要"框架规则层"闭合的是 `$this-><模型prop>->` 里 prop 恰为模块名的那 **3,515 处 hop**（占 `$this->P->M(` 全族的 31%）加 `$this->dao->` 链 **3,640 处**加 `loadModel('<字面量>')` **~280 处**；`helper::` 门面、静态门面、`createLink('m','a')` 路由对里凡类名是真的就已被现有索引覆盖。**`::getInstance()`、`createModel`、`$this->xModel->`、`$xTable`、`parseParams` 在本 fork 全部为 0 或纯 vendor**——roadmap 按通用 ZenTao 印象列的这几族可以直接砍掉。桥（v216）对魔法 hop 的方法端已有**机会主义**解析（7 测 4 中），但接收符 prop 本身 4/4 全 null，且 references 全走整词底座（123 命中里只有 17 在真宿主文件）——这正是规则层要顶掉的噪声面。

---

## 1. 口径声明（任何数字先过这一节）

1. **单位**：`occ`=正则命中次数，`lines`=去重后的物理行数；一行为多个 occ 时两数不等。对账旧数（244/1,084）时一律用 **raw grep 行口径**（不剥注释/字符串），与旧口径一致；族内统计用**剥码口径**（见 3）。
2. **范围**：ZenTao 全仓 2,067 个 php 文件，分桶 `app(module)`（module/ 1,446）/ `framework`（framework/ 13）/ `lib-base`（lib/base/ 4）/ `vendor(lib)`（lib/ 其余 485）/ `other`（api/ 等 119）。"一方"= 前四桶除 vendor(lib)，规则表默认只算 `app(module)`+`framework`+`lib-base`。
3. **剥码**：`census_families.py::strip_noncode` 把注释/heredoc/视图内联 HTML 水平清空但**保留字符串字面量**（路由串、loadModel 参数都在字符串里，必须保留）。已知残余误伤：2 处 `loadModel` 命中实为多行字符串内部的字样（module/company/config.php:8、module/company/control.php:176，真行只含 `loadLang`），量级 <1%，在 §5 规则计数中已按 raw 行复核剔除。
4. **prop 归类**（F1 MAGIC? 判定）是**语料级**的粗筛：只要该 prop 名在全仓任何处被文本赋值或声明过，就整名记 ASSIGNED/DECLARED，不按宿主类切分。因此 **MAGIC? 的 3,588 hop 是规则可闭合量的下界**，真实上界还要加上"名字撞车"的那部分（如 `user` 666 hop 全仓只有 1 处赋值，其余 665 处几乎必然也是魔法注入）。
5. **probe 回执**：v216 预编译双件（md5 与 table-sites 轮一致），两批共 39 命令，行数=命令数、无 broken pipe/EOF/stack overflow；`$/phpls/members` 回执 `query` 回显为空串但 `total`/`members` 有值（≠"query 未传入"的静默空，那种 total=0）；`$/phpls/*` 行列为 1-based、`textDocument/*` 为 0-based，本文引用位点统一换算成 **file 行号(1-based):列(0-based)**。

---

## 2. 家族枚举实测（pms-fork）

| 族 | occ | lines | app(module) 桶 | 判定 |
|---|---|---|---|---|
| F1 `$this->P->M(` 调用形 | **11,355** | 11,098 | 10,804 | 见 §2.1 拆分 |
| F1 `$this->P->x` 读取形 | 13,547 | 10,674 | 13,277 | view 3,824 / lang 3,677 / config 2,255 / post 1,114 —— 大半是数据流不是导航 |
| F1 Service/Entity 后缀 hop | **0** | — | — | 本 fork 无 `->xxxService->m()` 实形 |
| F2 `loadModel/loadLang/...` | 377 | 377 | 279 | 字面参 330 / 变量参 45；`getModel` 0 |
| F2 `$this->dao->M` 链 | 3,640 | 3,640 | 3,606 | 方法名 25 个，`select` 1,897 独占半壁 |
| F2 `createModel` / `$xTable` / `fetchModel` | **0 / 0 / 0** | — | — | roadmap 预想族在本 fork 不存在（create_table 3 处为 vendor 噪声） |
| F3 `::getInstance()` | 4 | 4 | **0**（全 vendor） | PhpThumb/HTMLPurifier，一方为 0，**死族** |
| F3 `helper::` | 981 | 965 | 883 | 26 个方法名（createLink 320、now 222、log 95） |
| F3 小写静态门面（全量） | 6,620 | 5,780 | 4,287 | 去 self/parent/static 后一方 4,327 / 47 类：helper 970、js 962、dao 890、html 466、common 444、fixer 201 |
| F4 `$obj->$m()` 裸形 | 7 | 7 | 6 | 极小 |
| F4 `->{"..."}()` 花括号形 | 133 | 101 | 118 | 多为固定字面量名，近lexical |
| F4 `call_user_func*` | 39 | 39 | 12 | |
| F4 `new $cls()` | 26 | 26 | 3 | |
| F4 动态静态调用 | 617 | 593 | 256 | 大头在 vendor |
| F5 `m=&f=` 路由串 | **12** | 12 | 1 | 且多在 lang/doc 文案里，**准死族** |
| F5 `createLink('m','a',…)` 字面对 | **428**（210 对） | 378 | 419 | `parseParams` 0 |
| F5 对参数含变量 | 105 | 99 | 93 | |
| F6 `$$var` | 7 | 7 | 5 | |
| F6 `compact` / `extract` | 10 / 124 | — | 0 / 22 | compact 全 vendor |
| F6 魔法方法**定义** | **共 10 处** | | | __get 4（baseControl/model/super/imModel… 见 §3）+ __call 6（baseDAO、imModel、5 个 vendor） |

对照面（用于"是不是魔法"的证伪）：全仓 `$this->P=` 文本赋值仅 1,077 occ（其中 910 在 vendor）、属性显式声明 1,623（1,206 vendor）。module/ 里 F1 的 178 个 distinct prop 中 **78 个从未被文本赋值也从未被声明**（MAGIC? 候选，合计 3,588 hop）；其中 **62 个 prop 名存在 `module/<prop>/model.php`，覆盖 3,515 hop** —— 这就是 R1 规则的直接闭合面。剩 16 prop（weekly 17、workflowfield 13、issue 7、risk 6、flow 6、programplan 6…共 73 hop）无同名模块目录，走 extension/子 app 运行期路径，词法不可闭。另有 DECLARED 组 5 prop 678 hop（product 363、project 249、extension 50…）—— 有显式声明但类型多来自 docblock `@var`，属常规类型索引能否吃下的问题，不算规则层新增量。

样本（file:line，1-based，均 app(module) 桶）：
- F1 MAGIC hop：module/action/model.php:65:27（`$this->file->processImgURL`）、module/action/model.php:66:33、module/action/control.php:63:24
- F2 字面 loadModel：module/biztracker/control.php:436:24 起连续三行（testcase/testtask/action）
- F2 变量参：module/api/control.php:51:23、module/bug/control.php:342:31
- F4 花括号：module/action/model.php:712:66、727:45；F5 动态对：module/action/model.php:446:70
- F5 字面对 top：story,view ×17、task,view ×16、bug,view ×10（module/action/model.php:316:49/96 等）

## 2.1 F1 的三分天下（为什么"11,355"不能直接当规则收益）

`$this->P->M(` 的 prop 频次 top：dao 3,638、app 986、user 666、session 517、action 509、product 362、im 342……按 §1.4 口径拆成三类：
1. **框架对象类 prop（app/session/config/lang/view/post…）**：接收符由构造期赋值/声明锚定（`$this->app = new app()` 一类），走常规数据流即可，R1 不该抢；其中 `post/get/server/cookie/session` 的读取形落到 `super::__get`（超全局映射），**是数据流不是类型导航**，规则层放弃（见 §5 不建模清单）。
2. **模型 prop（62 个可闭 + 16 个不可闭）**：R1 目标，3,515 hop。
3. **dao（3,640）**：prop 类型是 baseDAO 单例（基类声明处可见），链式方法名是 25 个真方法 + `findByXxx` 动态折叠 —— R3。

## 3. Fork 实测的机制 ground truth（规则映射的依据）

读自 framework 原文（窄窗口，只列锚点）：
- `baseControl::__get` framework/base/control.class.php:127 与 `baseModel::__get` framework/base/model.class.php:150 → 都转 `$this->app->modelByGuess($name)`；
- `router::modelByGuess` framework/base/router.class.php:1343：先看 `module/<name>/model.php` 是否存在，否则试 `<name>Service`/`<name>Entity` 后缀；
- `router::model()` framework/base/router.class.php:1394：类名候选链 `ext<app><mod><Ext>` → `<app><mod><Ext>` → `ext<mod><Ext>` → `<mod><Ext>`（本 fork 里 Ext 实为 Model/Control），并 memoize 进 `global $loadedModels`；
- `super::__get` framework/base/router.class.php:2873：`$this->post->x` ≡ `$_POST['x']`，`lang/view/config` 同理是数组/对象搬运；
- `baseDAO::__call` lib/base/dao/dao.class.php:997：`findByXxx()` 折成 `->where('xxx')->eq(...)->fetchAll()` 形态；
- 例外：`imModel::__call` module/im/model.php:833 —— 模块自建代理（REST 透传），不可词法闭。

## 4. 桥（v216）现状实测

两批 probe（39 命令；原始回执 `bridge-raw-v216.jsonl` / `probe2-raw.jsonl` 同名归档于结果目录）：

| 能力 | 位点证据 | 结果 |
|---|---|---|
| `$/phpls/members` 按类名 | host=taskModel → total=68 全带 file:line(1-based)；host=imModel → 34（截断 30）；host=task → task control 30 | **可用** ✓ |
| 魔法 prop 接收符 hover | module/action/model.php:1350:35（`task`）、module/block/control.php:616:21（`tasks`）、module/bug/control.php:763:17（`$repos`，回执明示"类型未能推断"） | **0/4 全 null** ✗ |
| hop 方法端 hover | ✓：module/block/control.php:616:42→taskModel::getUserTasks；module/caselib/control.php:512:33→fileModel::getUpload；module/action/model.php:65:35→fileModel::processImgURL；module/story/model.php:1906:37→taskModel::getIssueId ✗：module/action/model.php:1350:55（updateParentStatus，null，耗时 1,019ms）；module/bug/control.php:197:49（getByList，null） | **4/6 命中，机会主义**（同名多宿主时结果不可预测：updateParentStatus 双宿主→null，getUserTasks 双宿主→中） |
| 声明面 docblock | module/action/control.php:134:86 `$this->post`→ "property post of action @var super" | ✓（`super` 类型已知，但只到声明层） |
| 真类门面 hover | helper::createLink（module/action/model.php:316:90→class helper；:390:119→method createLink of helper）、common::hasPriv（:390:77→method of common） | ✓ |
| `__get` 定义 references | framework/base/control.class.php:127:20 → **n=1**（只有自身） | 魔法读取不产生任何调用边 ✗ |
| 方法定义 references（锚点） | taskModel::start module/task/model.php:1442:20 → n=123，全部 `_phpls.basis=whole-word`：lang 噪声 66、html 21、lib 5，module/task 仅 17（**类型级精度≈14%**） | 整词底座实锤 ✗ |
| 调用位点 references | module/action/model.php:1350:55 → n=25（含定义 module/task/model.php:599，basis=whole-word） | 能碰巧找回定义，但靠的是整词不是类型 |
| 高频名 budget 门 | `$this->dao->select` module/action/ext/model/xuanxuan.php:14:26 references → n=2,807（lang/view 全进）；批内 `typedRefQueries=2, typedRefDropped=83, typedRefSkipped=0` | 与 memory `phpls-typedref-budget-gate` 预警一致：高频名整体落回整词面 |
| 索引规模 | files=2,049, classes=800, methods=6,420, properties=1,808 | 参照 |

结论：**方法名反推宿主**这条路在桥里"有时行"，但既不确定也不可解释；规则层的价值恰恰是把 R1/R3 的接收符类型做成**可解释、可预算、可 A/B** 的边，顺带把 references 的整词噪声从千级压到宿主级。

## 5. 规则表草案（每条含：触发形状 → 映射 → 样本量 → 桥现状 → 预期 → 风险）

**R1 模型 prop 注入**（核心，收益最大）
- 触发：`$this-><prop>->` 且 prop 非本类声明/赋值、且 `module/<prop>/model.php` 存在（含 `module/<mod>/ext/model/*` 扩展文件）。
- 映射：`<prop>` : 类名链 `ext<app><prop>Model → <app><prop>Model → ext<prop>Model → <prop>Model`（router.class.php:1394），默认落在 `<prop>Model`。
- 样本：**3,515 hop**（62 prop；top：im 374、execution 293、file 241、story 210、setting 189、repo 147、bug 122、common 121、program 114、task 97）。样例 §2。
- 桥现状：接收符 0/4；方法端 4/6 碰运气。
- 预期：把 R1 面内 hop 的方法解析/跳转变确定性，并把这类 references 从 whole-word 收到宿主文件。
- 风险：①名字撞车 —— `user`(666)/`action`(509)/`product`(363) 等同时是模块名又在他处被赋值/声明，必须**按宿主类局部分支**：同 prop 在本类有显式声明或赋值时规则让位；②`ext` 前缀类名链要求读 ext 目录（`module/*/ext/model/`），只按主文件建类会漏 `ext…Model`；③16 个无模块目录 prop（73 hop）规则不触发，避免臆造。

**R2 loadModel/loadLang/createAction 字面参**
- 触发：`->loadModel('<lit>')` 等（FNMETH 形，含 `$app->loadModel`）；变量参不触发。
- 映射：字面量 → 同 R1 的 `<lit>Model`；返回值即接收符类型（`$x = $this->loadModel('m')` ⇒ `$x` : `mModel`）。loadLang 只建 lang 数组数据流，不做类型。
- 样本：字面参 **330**（module 桶内 loadModel 系 ≈132，其余为 loadLang），变量参 45 留 runtime。
- 桥现状：未测通（初挑两处实为字符串内假阳性，教训见 §1.3）；R2 与 R1 共享目标类，属低成本并入。
- 风险：15 个字面名无模块目录（workflow/workflowfield/…/baseline/durationestimation）——是 extension/子 app 语言包名，file_exists 判定必须先跑。

**R3 `$this->dao->` 链**
- 触发：prop=dao（ASSIGNED，类型 `baseDAO`，声明锚点在 baseModel）。
- 映射：25 个真方法名直连 `baseDAO::<m>`（select 1,897 / update 600 / insert 226 / get 210 / replace 143 / lastinsertid 139 / delete 137 / findbyid 123…）；`findByXxx` → `baseDAO::__call`（方法级可闭到 `__call` 定义，表级语义不可）。
- 桥现状：hover `$this->dao->select` null（module/action/ext/model/xuanxuan.php:14:26）；references n=2,807 whole-word。
- 预期：3,640 站的接收符一次点亮；`select/update/...` references 收进 dao 类定义。
- 风险：链式 `->where()->eq()` 的返回类型全部是 baseDAO 自身，简单；但 `findByXxx` 名空间无限，若做"折叠成 where 再找表"属第二层，勿混进本期。

**R4 helper:: 门面**
- 触发：`helper::<m>(`，m ∈ 实测 26 名闭集。
- 映射：`helper` 是真类，常规解析已够；规则增量是把 **createLink/inLink/rawLink('mod','act',…)** 的字符串对 `(mod,act)` 导航到 `module/<mod>/control.php::act`（含 ext 链）。
- 样本：helper:: 981；字面对 428/210 对（其中 417 站的 mod 有 model.php，control.php 存在率同类）；动态对 105 不做。
- 桥现状：helper 类 hover ✓（f3 两站）；`common::hasPriv` ✓；字符串对导航 ✗（现在根本没人做）。
- 风险：对的第一参数少数是变量（105 站）；`m=`&`f=` 串形态仅 12 处且基本是文案，**不单独立规则**，导航语义并入 R4。

**R5 小写静态门面（js/html/reg/sql/fixer/commonmodel…）**
- 触发/映射：47 个一方类名全部是真类（lib/form、framework 内声明），**不需要新规则**，只需确认索引对小写类名 `js::`/`html::` 的解析不被 `Class::` 大写惯例行遮蔽；`reg::` 68 处里混有正则串误伤，做时按 file_exists 复核。
- 样本：去 helper 后 ≈3,357（module 桶）。
- 桥现状：helper/common 两站 ✓，其余未逐一验；风险低。

**不建模清单（显式）**：`post/get/server/cookie/session->x` 的 super::__get 超全局数据流；`$$var`（7）；`compact`（0 一方）/`extract`（module 22）；F4 动态方法名（裸 `$obj->$m()` 7 + 花括号 133 + cuf 39 + new_dyn 26 + static_dyn module 256）；`parseParams`（0）；`::getInstance` 一方（0）；`createModel/getModel/fetchModel/$xTable`（全 0）；`imModel::__call` REST 透传。这些进 **axis D 弃权题**面（静态不可闭，agent 应弃权），不要伪造闭合。

## 6. 旧数对账（roadmap §2.2 / §2.3）

- **§2.3 ZenTao 1,084**：以 raw grep 行口径重跑 `module/` 内 `loadModel(` ∪ `createAction(` ∪ `$this->xModel->` ∪ `helper::` 四种形状，**union=1,084 行，精确复现**。但构成与 roadmap 行文暗示不同：helper:: 占 1,041 行、loadModel 43 行，createAction 与 xModel 贡献 **0**。⇒ 旧数没错，但它是"helper:: 一个形状的近全域计数"，不能当"四类魔法面"的分子来规划工作量。
- **§2.2 legacy-cms 244**：raw grep 口径 scope=Application+Addons+根层，实测 M=233（旧 233 ✓）、A=3（✓）、D=11（旧 8，**差 3**）、C=138（旧 131，差 7）、L=56（旧 58，差 2）、I=897（旧 894，差 3）；M+D+A=**247 ≠ 244（差 3，全部来自 D 形）**。非 vendor 扩围（+Public/tools）不改变 M/D/A。v216 期 table-sites 轮曾报 D=9，与本轮 D=11 差 2 —— 属行/occ 与 scope 根层是否含 index 入口的口径差，未逐条对行。⇒ 旧 244 记为"接近但不精确（247/±3）"。

## 7. 未尽事项 / 下一片建议

1. R1 的**按宿主类局部分支**实现前，先用 sites-zentao.json 里 62 闭包 prop × 各类赋值点做一次冲突枚举（user/action/product 三个撞车名是验收样）。
2. hop 方法端 4/6 的机会主义路径未归因（哪个索引在做功）——动规则层源码前先读那段实现，避免双轨解析打架。
3. `helper::createLink` 对 → control 动作的导航（R4 增量）需要新的 LSP 合成边形态，桥目前没有"字符串参→定义"通道，属 §11.3 L2/L3 工具议题。
4. 花括号 133 站里字面名占比未细分（高则可降级为 lexical 处理）。
5. 本轮所有闭包数字未做 A/B 题面换算；axis D 分母建议取 §5 不建模清单合计（≈1,300 一方站）而非全魔法面。
