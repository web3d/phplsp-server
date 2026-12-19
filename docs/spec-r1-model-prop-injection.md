# spec: R1 模型 prop 注入规则（framework model-prop injection）

> 日期：2026-12-18 ｜ 棒次：R1 能力切片
> 上游：`docs/spec-framework-rules-census.md` §2/§2.1/§3/§4/§5-R1、`docs/spec-agent-comprehension-roadmap.md` §16/§17
> 写边界：仅 `internal/semantic/**`（`receiver.go`）+ 新增单测 `internal/semantic/r1_modelprop_test.go`
> + 本 spec。不动 `internal/lsp/**`、`testdata/cases.json`、`cmd/**`、`Makefile`、`internal/index/**`（未用到索引侧新事实）。
> 语料：`/example/corpora/pms-fork`（只读，2,067 php）。对照 `/example/corpora/legacy-cms`（只读）。
> before 二进制：`~/tmp/r1bin/phpls-server-before`（md5 `b5073418111a10e5708cd7dea04e1924`）/
> `phpls-probe-before`（md5 `df1f038219b440c87975c994ae91c45a`），产物目录
> `testdata/agent/results/2026-12-18-r1-model-prop/`。

## 0. 一句话结论 + 前提更正（以实际为准）

R1 给"既没声明也没赋值的 `$this-><prop>->`，且存在 `<prop>Model` 类"的框架位点补上接收符类型
（命名约定 `module/<prop>/model.php`），并让位于一切既有数据流。
**但派工前提"census §4：magic prop hover 0/4 全 null"在当前工作树上被实测推翻**，本 spec 按实测重划收益面：

1. **本 fork 的 `framework/base/object.class.php:6-70` 自带 65 条类级
   `@property xxxModel $xxx` 注解**（覆盖 65 个模块 prop）。当前树的
   `synthFromDoc`+`Merge` 已把它们合成进每个 control/model 的成员视图，
   所以 census 点名的 magic prop 位点里，`task`/`file`/`user` 的 prop hover
   **今天已有答**（实测 `property task — property of \`actionModel\`: taskModel, declared in object.class.php`，
   `_phpls.declClass=baseObject`），`$this->task->getUserTasks` 的方法 hover 也已确定性地落在 taskModel。
   census 的 0/4 用的是 v216 预编译件 + 其中两个锚列本身落错位置（1350:35 在字符串 `'task'` 内、
   616:21 是 `view->tasks` 的数据属性）——旧数不再引用。
2. **真实剩余缺口有两块**（全部就地复测钉死，见 §7 表）：
   - **(a) 注解没跟上模块**：本 fork 83 个模块目录有 `model.php`，注解只列了 65 个；
     未覆盖的 18 个 prop（gitlab 89 hop、feishubitable 47、personnel 28、mr 17、projectrelease 14、
     dingtalkevent 3、redmine 3、feishuoauth 3、dingaisheet 2、elite 2、projectstory 1、x3_wework 1，
     automation/biztracker/cicdevent/codinghook/dingtalkbot/fsnotify 为 0）合计 **≈210 个 hop**，
     prop hover 与 hop 方法 hover/definition/references 今天全 null。R1 用"类存在"判定顶掉这张注解维护债。
   - **(b) `module/action/model.php:1350` 的 null 不是类型缺口，是链首污染**：
     `if($action->objectType == 'task') $this->task->updateParentStatus(...)` 里
     `chainStart` 把 `if(...'task')` 整段并进链首，`chainOrigin` 解不出 `$this`，
     整条链在任何 prop 上都断（对照干净行 `module/task/control.php:1333` 同形调用**今天已能答**，
     "双宿主→null"的机会主义叙事在该点同样作废——见 §4 更正）。
     本片带一个最小修复（§3.4）让金标位点可答，否则 R1 在该点无从验收。
3. census §5-R1 风险②（`ext<mod>Model` 类要读 ext 目录）**在本 fork 不成立**：
   `module/*/ext/model/*.php` 是无 class 声明的合并片段（`setModelFile`/`mergeModelExtFiles`，
   router.class.php:1618），全仓 `class ext*Model` / `class zentao*Model` 均为 0 处（实测 grep）。
   候选链仍按 router.class.php:1420-1430 实现 `ext<prop>Model → <prop>Model` 两级（防御性保留 ext 级，
   app 级候选 `ext<app><mod>Model`/`<app><mod>Model` 因 appName 词法不可知且零实例，不做——记未尽项）。
4. **让位面同样比派工描述的更靠前**：65 个注解 prop 的"让位"由既有 `findProp`/`chainStep`
   属性分支天然吃掉（先查 view.Properties，R1 只做 miss 后的兜底），不需要显式反注解逻辑；
   需要显式让位的是**文本赋值**（`module/im/model.php:32 $this->user = new user();`——
   运行期 `property_exists` 因动态赋值转真，`__get` 不再触发，真类型是 control 类 `user`，
   而 @property 路今天给它错答 userModel；R1 不得在同文件再犯，见 §3.2）。

## 1. 口径声明

1. 语料路径 `~/PHP/pms-fork`；**不 didOpen**（probe 仅显式 didOpen 命令才开文档），
   故所有位点是**扫描态**（`d.f==nil`，走 `spec-hover-nil-ast` 的临时解析路径）。
2. `textDocument/*` 行列为 **0-based**；引用原文行号 **1-based**。`file:line:col` 一律 `file:行(1-based):列(0-based)`。
3. hop 计数 = `$this-><prop>->` 出现次数（raw grep，不剥注释），与 census §2 同口径。
4. "含 vendor"：zentao 全仓扫描（含 lib/），R1 触发面按 §3 判据自动过滤（lib 类无 `__get`+`loadModel` 对）。
5. 基线两行逐字不变：
   `REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216` /
   `WIRE: pass=212 fail=0 xfail=1 xpass=0 todo=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0`。

## 2. 机制 ground truth（本 fork 实测，规则映射依据）

- `baseControl::__get` framework/base/control.class.php:127、`baseModel::__get`
  framework/base/model.class.php:150：`property_exists($this,$name)` 为假时转
  `$this->app->modelByGuess($name, $this->appName)`；**动态赋值后 `property_exists` 转真 ⇒ 赋值优先**（§0.4）。
- `router::modelByGuess` router.class.php:1343：先 `file_exists(getModulePath(app,name).'model.php')`，
  命中则 `model(name)`；否则试 `<name>Service/Entity` 后缀（本 fork 0 实例，不做）。
- `router::model` router.class.php:1394：类名候选 `ext<app><mod>Model → <app><mod>Model → ext<mod>Model → <mod>Model`，
  真命中链在本 fork 只有最后一级（§0.3）；`$moduleName=strtolower` 后拼 `Model`。
- 本 fork 无 `app/` 目录，moduleRoot=`<root>/module/`（router.class.php:588），getModuleRoot(appName≠'')
  返回不存在的 `<root>/<appName>/`——运行期实际按 appName='' 路径走共享 `module/`。
- 框架对象 prop（`app/config/lang/dao/post/get/session...`）**全部在 baseObject 显式声明**
  （framework/base/object.class.php，`protected $post; // @var super` 等）⇒ 既有 `findProp` 直接命中，
  R1 从结构上抢不到它们，**不需要额外 denylist**（这是对派工"让位条件"清单的简化，依据为声明面实测）。
- 84 个模块目录、83 个有 model.php（dingtalkoauth/projectbuild 无）；**每个 model.php 首类都叫
  `<mod>Model`**（python 全量核对，无 `post`-类名例外——`class post` 形态在此 fork 不存在）。
- 16 个无模块目录 prop（weekly/workflowfield/issue/risk/flow/programplan…）：**全仓不存在任何
  `class <prop>Model`**（对 7 个抽样名 grep 为空）⇒ 以"索引中类存在"为门，与 census 要求的
  file_exists 门对这些点位逐点等价；反向（有 model.php 而无 `<mod>Model` 类）不存在（上一条）。

## 3. 触发形状与判据（顺序即优先级，前者优先）

### 3.1 形状
成员访问链的**字段段**或**末段成员名** `$this-><prop>`（含 `?->`）：
- 入口 A（末段，prop 名本体的 hover/definition）：`Chain → memberResult` 的 Properties 循环 miss 后兜底；
- 入口 B（中间段，hop 方法的接收符）：`chainStep` 的字段段 miss 后兜底。
`Resolve` 的 RecvThis 分支**不动**——miss 后 `HoverAt` 自然落到 `Chain`，两入口已覆盖
hover/definition/completion/typed-refs（`memberHost → ReceiverClass → chainOrigin/chainStep`）。

### 3.2 判据（全部满足才触发）
1. `prop` 是纯标识符名（`^[A-Za-z_][A-Za-z0-9_]*$`）。
2. **宿主形状门**：cur 的合并视图同时含 `__get` 与 `loadModel` 两个方法条目（= ZenTaoPHP baseObject 系；
   挡住 ThinkPHP：`Think\Model` 有 `__get`（数据字段访问，语义完全不同）但**无** `loadModel`，
   legacy-cms 实测 Model.php:335 有 __get、全类无 loadModel）。
3. **prop 在本类视图无显式声明**：view.Properties（含继承、含 @property 合成）miss——65 个注解 prop
   因此天然让位（§0.4 首条）。
4. **让位文本赋值**：cur 类身体内存在 `$this-><prop>` 紧跟 `=`（排除 `==`/`=>`）⇒ 不触发。
   - 类身体按 `[d.StartByte,d.EndByte)` 定位；`f==nil`（扫描态）临时解析找身体、用完即 Close
     （与 enclosingClassInfo 同构，**绝不裸解引用 AST**）；解析失败退 whole src（保守让位）。
   - 命中判定要求 prop 名右侧不是标识符字节（防 `$this->taskId =` 误伤 `task`）。
5. **cur 的类体必须在当前文档里**（`cur.URI == fi.URI`）：跨文件 cur（链中段来自别的文件的类，
   如 `class imModel`）拿不到它的身体文本、无法证明让位 ⇒ 不猜（宁缺勿错，im 污染案例因此不误答，见 §9）。
6. **类存在门**：按候选链 `ext<prop小写>Model → <prop小写>Model` 用 `ResolveTypeName`
   （命名空间感知：限定名→use 别名→当前 ns→短名唯一→小写短名唯一；歧义= nil= 不触发）解析，
   命中的类不得就是 cur 自身（防自指）。**16 个无模块 prop 在此翻回 null**（§2 末条）。

### 3.3 产出
- `Result{Kind: KindProperty, Name:"$<prop>", Class: cur.Name, Type: <候选类短名>,
  Doc:"__get 约定注入：<Cls>（框架规则 R1，非显式声明）", Decl: classEntry(候选类), RecvQualified: cur.Qualified}`。
- hover 措辞沿用既有 KindProperty 模板（`property $x — property of \`C\`: T, declared in model.php`），
  符合 `spec-hover-nb-wording`（该分支现状不含围栏，本片不动 `format()`，`internal/lsp` 零改动）。
  溯源走既有通道：`_phpls.declClass=<候选类限定名>`（与注解路的 `baseObject` 天然区分）+ Doc 措辞。
  **不新增 `basis` 对外取值**（`internal/lsp/typed_refs.go` 归主控禁动，且 references 侧
  "约定推出来的接收符"目前会以 `basis=typed` 出现——诚实性缺口登记在 §9.2，不动 §3.2.1 表）。
- definition/跳转：Decl=候选类声明位（model.php 的 class 行）——"按约定猜出来的宿主"可直接打开。
- hop 方法解析、completion、references 类型过滤全部经 `ReceiverClass/Chain` 顺带点亮，无第二套逻辑。

### 3.4 链首污染最小修复（1350 金标点的前置）
`chainOrigin` 各调用方传首段失败时，加一步**尾段重试**：在段内做括号深度+引号感知的扫描，
取最后一个 `)` 之后的文本（非空且短于原段）递归一次 `chainOrigin`。
- 只修 `if(cond) $this->m()`/`elseif (c) $obj->m()` 这类控制流尾形；`&&`/`||`/三元污染**不在本片**（报而不修，§9.4）。
- 失败位点从"整链 null"变为"从尾段起链"；成功路径零改动（只在 miss 后追加），把行为变化面压到最小。

## 4. 对 census 的两处点名更正

1. **§4 "updateParentStatus 双宿主→null（机会主义不可预测）"**：该点的 null 是 §0.2(b) 链首污染，
   与双宿主无关——干净行 `module/task/control.php:1333`（同样双宿主名）今天已答
   `method updateParentStatus — method of \`taskModel\``、definition 落 `module/task/model.php:599`，
   `module/story/control.php:996` 落 storyModel。"机会主义不可预测"在**注解覆盖 prop + 干净链首**的面上
   当前不成立（它成立与否属方法端归因专题，即 census §7.2 的未归因项——本片不动方法端）。
2. **§4 "魔法 prop 接收符 hover 0/4 全 null"**：如 §0 所述，v216 旧数 + 两个锚列错位；
   当前树注解面内 4/4 有答（含 post 让位面），R1 的真实 before 面是 §0.2 的两块。

## 5. 行号/偏移口径

- `chainStart/chainStep/memberResult` 全程字节偏移（0-based byte in src）；
- LSP 面 0-based line/character 由 `d.mapper` 转换（本片不动）；
- 本 spec 引用的 corpus 位点：`file:行(1-based):列(0-based)`，与 census §1.5 同法。

## 6. 单测用例（注册后不许改；每条标注它给哪个负控当靶）

fixture 全部是内联 PHP 字符串（`baseObject` 形态复刻 `__get`+`loadModel`，非真语料文件），
新文件 `internal/semantic/r1_modelprop_test.go`：

| # | 用例 | 断言 | 靶 |
|---|---|---|---|
| T1 | TestR1PropHoverFires | `$this->gitlab->` 的 `gitlab`：Kind=Property、Type=`gitlabModel`、Doc 含 "R1"、Decl.URI=model.php | 规则本体 |
| T2 | TestR1HopMethodFires | `$this->gitlab->apiGetSinglePipeline()` 方法名位点：method of `gitlabModel`、RecvQualified=gitlabModel | 规则本体 |
| T3 | TestR1ReceiverClassFires | 同位点 `ReceiverClass` → gitlabModel（references/completion 入口） | 规则本体 |
| T4 | TestR1YieldsToTextAssignment | 本类体内有 `$this->gitlab = new stdclass();` ⇒ prop 与 hop 全 nil | **负控(a) 让位** |
| T5 | TestR1YieldsToDeclaredProp | 类内显式 `public $gitlab;` ⇒ 既有声明路命中，R1 不覆盖（Type≠gitlabModel） | 让位顺序 |
| T6 | TestR1YieldsToAnnotatedProp | 宿主 docblock `@property string $gitlab` ⇒ Type=string（注解优先于约定） | 让位顺序 |
| T7 | TestR1NoClassNoFire | `$this->weekly->x()`（无 weeklyModel 类）⇒ prop/hop 均 nil | **负控(b) 类存在门** |
| T8 | TestR1NonFrameworkHostNoFire | 宿主类无 `__get`/`loadModel` ⇒ 一律 nil | **负控(c) 宿主门（无条件生效变异）** |
| T9 | TestR1CrossFileCurNoFire | 链中段 cur 声明在另一文件（`@property otherModel $other` 再 `->personnel->`）⇒ nil | §3.2-5 跨文件守卫 |
| T10 | TestR1ScanStateNoAST | `f==nil` 扫描态：T1/T2 答案逐字段相同；T4 让位在扫描态同样成立 | 护栏（不得裸解 AST） |
| T11 | TestChainHeadRetry | `if($a->x == 'task') $this->gitlab->apiGetSinglePipeline();`：修复前 null ⇒ 方法位点有答 | **负控(d) 链首重试** |
| T12 | TestR1ExtCandidateChain | 只存在 `exttaskModel` 不存在 `taskModel` ⇒ 命中 exttaskModel | **负控(e) 候选链** |
| T13 | TestR1SelfRefGuard | cur 即 `<prop>Model`（在 taskModel 内写 `$this->task->`）⇒ 不触发不递归 | 守卫 |

## 7. 真语料验收（跑完不许改，先注册预期）

口径：pms-fork、扫描态、probe query、行 1-based/列 0-based。before 实值取自
`~/tmp/r1work/before*.jsonl`（同内容归档到结果目录）。

**必须从 null 翻到有答（R1 本体）**：
| 位点 | before | after 预期 |
|---|---|---|
| module/ci/model.php:91:26 prop `gitlab` | null | `property $gitlab — property of \`ciModel\`: gitlabModel` |
| module/ci/model.php:91:34 method `apiGetSinglePipeline` | null | method of `gitlabModel` |
| module/bug/model.php:114:19 prop `feishubitable` | null | … feishubitableModel |
| module/execution/model.php:462:19 prop `personnel` | null | … personnelModel |
| module/mr/control.php:33:20 prop `mr` | null | … mrModel |
| module/projectrelease/control.php:84:33 prop `projectrelease` | null | … projectreleaseModel |

**必须从 null 翻到有答（§3.4 链首修复 + 注解路）**：
| module/action/model.php:1350:55 method `updateParentStatus` | null | method of `taskModel`；definition → module/task/model.php:599 |
| references@1350:55 | n=25（整词面，含 storyModel 族噪声） | 收到 ≤10 且必含 task/model.php:599、action/model.php:1350、task/control.php:1333，story/model.php 各落点消失；>10 判不达标 |

**必须不回归（让位面，before==after 逐字）**：
prop `task`@1350:49、prop `task`@616:36、prop `file`@65:29、prop `user`@im/control.php:453:25、
method `getUserTasks`@616:42（含 declClass/receiverClass=taskModel）、prop `post`@65:76（`super` 声明路）、
**负控位点保持 null**：`workflowfield`@module/datatable/model.php:41:29、`issue`@module/block/control.php:1221:37。

**语料级比率（口径同上，声明为设计样本非穷尽）**：18 个未注解 prop 的 `$this->P->M(` 站点
before 全 null（hop 方法位点抽 ≥6 点验证）、after 全有答；两行基线逐字不变。

## 8. 风险

1. **约定误报**：prop 名撞模块名但运行期不是模型（本 fork 已知实例：`imModel::$this->user`，
   且它在注解面内 → R1 不背这个锅，是 @property 既有的错答；本片只保证 R1 不新增同类）。
2. **references 背书强度**：R1 推出的接收符在 `_phpls.basis` 里将以 `typed` 出现（判据没变），
   对 agent 是"略强于事实"的标签；typed_refs.go 禁动，登记待主控开值（§9.2）。
3. **hover/definition 延迟**：链式 miss 后多一次 map 查找 + 一次 src 文本扫描（单文件级，ms 以下）；
   扫描态多一棵临时 AST（与 enclosingClassInfo 同额成本，用完即 Close，不进缓存）。
4. **head 重试的过收面**：`x) $this` 形态从 null 变成"有答"——若有既有测试锚在"这类位点必须 null"上，
   基线两行会抖；`make regress` 是硬闸门，抖了就收紧判据（要求尾段以 `$`/标识符起头，已写死）。
5. **legacy-cms 误触发**：双门 `__get`+`loadModel` 实测挡 Think\Model；若 legacy-cms 某自建基类恰好两法齐备
   且存在同名 `<prop>Model` 类，仍可能误答——after 在 legacy-cms 跑对照批（§10.4）量化登记。

## 9. 未尽项 / 报而不修（发现的技术债，不在本片动）

1. `memberResult` 的 `__get` 魔术兜底扫的是 `view.Properties` 而非 `view.Methods`
   （receiver.go:550-555）——`__get` 永远不可能在那出现，属既有死支路；R1 不依赖它，未动。
2. `basis` 缺"框架约定"取值（§8.2）；需要动 `internal/lsp/typed_refs.go`（禁动区）与 §3.2.1 表。
3. 注解优先级缺陷：本类体内赋值应压过 baseObject 继承的 `@property`（im/user 案例），属注解路而非 R1，
   登记给主控。
4. `&&`/`||`/三元等其它链首污染形态（§3.4 只修 `)` 尾形）。
5. census §7.2 的"hop 方法端机会主义归因"仍未做（本片实测其现为确定性的注解路+数据流路，无需双轨担忧）。
6. app 级候选类名（`ext<app><mod>Model`）因 appName 词法不可知未实现（本 fork 0 实例）。
7. Service/Entity 后缀链（modelByGuess 第二路）不做（本 fork 0 实例）。
8. R2/R3/R4 全部未动。

## 10. 测量与负控执行计划（交卷必附）

1. before：§0/§7 各值（已跑，二进制 md5 见文头；输出行数==命令数、drain 无孤儿帧，§16.3 自检）。
2. 实现 + 单测全绿 + `make regress` 两行逐字。
3. after：同命令集重放（phpls-probe-after + phpls-server-after），逐点位差值进 slice-report。
4. legacy-cms 对照：抽 8 个 `$this->P->` 站点（Think\Model 宿主内）before/after 逐字等（预期 R1 零触发）。
5. 负控五轮（§6 靶 a=T4/b=T7/c=T8/d=T11/e=T12）：`go test -c -o <x>.test ./internal/semantic`
   在包目录跑，逐轮报测试二进制 md5 互不相同，变异逐字还原后用源码 md5 证明还原。
