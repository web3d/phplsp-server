# spec: 魔术属性赋值弃权从类体级收窄到函数作用域（prop_ambiguous function-scope narrowing）

> 日期：2026-12-18 ｜ 棒次：R7 弃权门收窄
> 上游：`docs/spec-r1-model-prop-injection.md` §3.2-4（让位文本赋值门的原始设计）、
> `docs/spec-round6-wiring.md` :94（"prop_ambiguous 函数作用域"登记欠账）、
> `testdata/agent/results/2026-12-18-axisB-funcscope/README.md` §5（census 桶跨类串扰）、
> `testdata/agent/results/2026-12-18-r1-accounting/verdict.md`（该门"从未被触达"首次发现）。
> 写边界：`internal/semantic/receiver.go` + `internal/semantic/r1_modelprop_test.go` + 本 spec。
> **禁动**：`testdata/cases.json`、`testdata/scan-cases.json`（另一棒独占写权，用例进 §6 待合流）；
> 语料 `/example/corpora/pms-fork`、`/example/corpora/legacy-cms` 只读。
> 取证据产物：`~/tmp/r7amb/quant.py`、`eligible_sites.json`、`cmds.json`、`before_out.jsonl`
> （before 二进制 `bin-before/phpls-server` md5 `6cb284af0cfc8a6406ef6e5fb5d079f4`）。

## 0. 一句话根因

`r1ModelProp` 的让位门用 `classBodyRange` 取**整个类体**做 `$this->P =` 文本扫描窗口
（`receiver.go:755-756` → `thisPropAssigned()` :838），与读取位点所在的函数无关——
类里任何一个方法赋过值，所有其他方法里的纯 `__get` 读取被连坐弃权。

## 1. 取证：门的输入、调用面与"prop_ambiguous"标识的来源去向

1. **输入**：`thisPropAssigned(src, lo, hi, prop)`（receiver.go:838）在 raw `src[lo:hi]`
   上找 `$this->P` 紧跟 `=`（排除 `==`/`=>`，右邻非标识符字节防前缀名误伤）；
   `lo,hi = classBodyRange(f, src, cur)`（:803）：按 `cur.Name` 在本文件 class 族声明里定位，
   **定位失败退整个 src**（:832 `return 0, len(src)`）。
2. **唯一调用者**：`r1ModelProp`（:756）。`r1ModelProp` 的调用点共两处：
   - `chainStep` :408（链中字段段 `$this->P->` 的 hop 入口）；
   - `memberResult` :607（成员位点本体是 magic prop 的 hover/definition 入口）。
3. **受影响的全部上游调用面**（均带位点偏移 `off`/`ws`，收窄后按位点所在函数判定）：
   | 入口 | 位置 | off 语义 |
   |---|---|---|
   | `Chain` | receiver.go:20（hover.go:421 转发） | 光标词位 |
   | `Chain → memberResult` | receiver.go:45/582 | `ws`＝成员词起点 |
   | `Chain/ReceiverClass/resolveExpr → chainStep` | :39/:96/:64 | 光标 `off` |
   | `resolveExpr` ← `localTypeOf`（局部变量右值链） | var.go:435 | 变量使用位 `off` |
   | `ReceiverClass` ← completion / typed_refs | handlers.go:353, typed_refs.go:104/455 | 位点 `off` |
   链首段经 `chainStart`（:123，遇 `\n` 截断）取，链各段与 `off` **同行** ⇒ 同函数，
   `off` 可作读取位点所在函数的代理（spec 边界见 §2.2）。
4. **弃权后上游如何标记**：`r1ModelProp` 返回 nil ⇒ 上层落到 `memberResult` 的魔术兜底
   （:615-629：仅当宿主视图含 `__call` 才给"魔术分派"弱答；`__get` 支路扫 Properties 是既有死路，
   见 r1 spec §9.1）或 hover/definition 直接 null。**Go 侧没有 `prop_ambiguous` 这个标识**——
   它来自 `testdata/agent/results/2026-12-18-round6-candidates/census.py:721/:1248` 的
   **离线普查桶**：按**全语料 prop 名**合并 `$this->P = <rhs>` 候选，`len(vals)>1` 即记
   `prop_ambiguous`（census-fixed 计数 first-party=100 / all=1160），与 Go 运行时弃权**无因果**
   （axisB README §5 自述"跨类串扰，本片未重算"）。派工里"约 100 个位点因此白白丢掉"即该桶数，
   下节实测证伪其归因。

## 2. 收窄定义与边界（实现即此，写死）

### 2.1 规则
读取位点偏移 `useOff`（成员位点取 `ws`，hop 取 `off`）。令 F = `f.EnclosingFunc(useOff)` 的
函数区间（parser/scopes.go:13——先查类内 method 成员、再查顶层 function，取**首个命中**；
`localTypeAt` var.go:636 已是同口径先例）。弃权判定改为：

1. **同函数赋值 ⇒ 弃权**：`thisPropAssigned(src, F)` 命中 ⇒ nil。（负控核心）
2. **引用赋值 ⇒ 类级弃权**：类体窗口 [lo,hi) 内存在 `$this->P = &…` / `=&` 形态 ⇒ 仍弃权。
   引用绑定跨作用域生效，文本上不可定位失效点，宁缺勿错。
3. **跨方法初始化 ⇒ 类级弃权**：类体内方法名 ∈ {`__construct`, `initialize`, `init`,
   与类名同名（PHP4 式构造器）} 的方法区间里存在 `$this->P =` ⇒ 全类读取仍弃权
   （框架生命周期里必先于任何读取执行；r1 spec §6 T4 的 `init()` 形态由此**原样保持绿**）。
4. **其余跨方法赋值 ⇒ 背书**（本次收窄的真实增量所在）：兄弟普通方法里的 `$this->P = 任意值`
   不再连坐其他方法的读取。
5. **定位失败退化**：`useOff` 不在任何可识别函数内（文件级片段/hook 形态），或 f==nil 临时解析
   失败 ⇒ 退回**现行为**（整个 [lo,hi) 窗口，含 :832 的 whole-src 保守退化）。

### 2.2 边界（闭包/匿名函数/嵌套声明，全部写死）
- **闭包/匿名函数/arrow-fn**：parser `Decls/Members` 不建独立作用域（types.go:34 只有顶层
  Decl + 类成员 method）⇒ 闭包体**折叠进外层 method 区间 F**：外层方法内任何位置（含闭包内）的
  赋值压住该方法内所有读取；**不**压其他方法（除非命中 §2.1-2/3）。PHP 语义下方法内闭包绑
  `$this`，折叠判定方向保守、与运行期一致。
- **类体内嵌函数声明**：PHP 不允许方法体内再声明"成员级函数"；顶层 function 与 class 平级，
  `EnclosingFunc` 先 method 后 function 的首中序不会串。
- **trait/enum 宿主**：method 成员同样在 `Decls[].Members[]` 里，判定一致。
- **字符串/注释里的同形文本**：仍按 raw 扫描计入 ⇒ 保守弃权（不改：现 :835 注释自述方向安全）。
- **已知漏检（报而不修，见 §5）**：`$this->P .= $x`、`$this->P += …` 复合赋值与
  `foreach (… as $this->P)`（无 `=` 紧随）现在和未来都不触发让位——收窄不引入新漏。

## 3. 量化收益（全部本棒自跑，脚本 quant.py，口径=本 spec 附注）

口径：语料 `/example/corpora/pms-fork`（2,067 php 实扫 1,999 可读目录遍历），
读取位点 = `$this->P->M(` 正则 occurrence（不去重）；"eligible" = 复刻 r1 spec §3.2 判据链
（prop 未声明/未注解 ∧ `<prop>Model`/`ext<prop>Model` 类全仓存在 ∧ 宿主 model/control 形状近似），
eligible 之后才轮到让位门。数字（2026-12-18 20:1x CST 实测）：

| 指标 | 值 |
|---|---|
| `$this->P->M(` 读取位点全量 | **11,305** |
| 其中类体内有 `$this->P =` 赋值（无任何前门过滤） | 443 |
| 被 声明/@property 合成门先拦（含 baseObject 65 注解面） | 10,991 |
| 被 类存在门 拦（无 `<p>Model`） | 120 |
| 被 宿主形状门（近似）拦 | 2 |
| **eligible（会真正触达 thisPropAssigned）** | **192** |
| eligible 中当前被类体级让位门弃权 ⇒ 收窄后翻背书 | **0** |
| eligible 中收窄后仍应弃权（同函数/引用/ctor-init） | **0** |
| whole-file 退化窗口额外压住的位点（同文件异类赋值） | **0** |
| legacy-cms 对照：eligible reads | **0**（Think\Model 无 loadModel，宿主门全拦） |

**结论（前提证伪）**：派工转述的"约 100 个白白丢掉位点"是 census.py 的 `prop_ambiguous`
离线桶（100/first-party，census-fixed:214），其判定是"全语料同名 prop 的 rhs 候选 >1"，
**不是** Go 侧 thisPropAssigned 的弃权面。本语料上该门**一次都没有触发**（r1-accounting
verdict.md :34-43 已首报，本棒全语料复扫证实：eligible=192、blocked=0）。
⇒ **弃权→背书的真实增减：改前弃权 0 处 / 改后弃权 0 处，净增背书 0 位点（两语料皆然）**。
本收窄是**前瞻性设计修正**（消除类体连坐这一未来会咬人的形状 + 为 §4 用例钉死语义），
不是本语料的收益收割；443 个"类内有赋值"读取全部在更前门让位，与本门无涉。
真服务端旁证：before 二进制 probe 62 查询（31 eligible (file,prop) 组）58 条有答、4 条 null——
null 逐条归因 `module/gitlab/model.php:405`（T13 自指守卫）、
`module/project/control.php:1254`（链首污染 `array(...)+$this->…`，r1 spec §3.4 未覆盖面），
均非让位门所致。样本位点（每条一行、截断）：
- flip 候选：无（0 个）。
- 同函数仍弃权语料样本：无；形态见 fixture（§6）。
- 类内有赋值但被注解门先拦（非本门）：`module/im/model.php:32  $this->user = new user();`
  （user 在 baseObject 注解面内，R1 路此前已让位于注解路）。

## 4. 验收口径

1. **四行基线逐字不变**（改动前已复现，2026-12-18 20:19 CST）：
   `REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216` /
   `WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0 scanRouted=11 skipCodes=noWireMethod*3` /
   `SCAN REGRESSION: pass=11 fail=0 todo=0 total=11`（**派工写的 7/7 与现状不符**——另一棒已把
   SCAN 流扩到 11 例，本棒原样记录不修）/ `phpls-server selftest ok`。
2. **既有单测 T1–T13 一字不改全绿**；尤其 T4（`init()` 跨方法赋值仍弃权——由 §2.1-3 保证）
   与 T10（扫描态同函数赋值弃权——由 §2.1-1 保证）必须保持弃权语义。
3. **新增单测 T14–T18 全绿**（负控：同函数赋值、ctor 赋值、`=&` 引用赋值、闭包折叠；
   正控：兄弟普通方法赋值不再连坐）。
4. **before/after probe 差分**：§3 的 62 条 eligible 查询 + r1 spec §7 金标位点，after 与 before
   逐字节一致（语料零翻转的硬验证；若出现任何抖动即本收窄有未被 §3 模型捕获的路径，停下重审）。

## 5. 我没能证明什么

1. **兄弟普通方法赋值的运行期先后**：§2.1-4 背书的前提是"该赋值不影响读取瞬间的运行时类型"；
   若兄弟方法在读取位点之前已执行且赋了非模型对象，则可能**错背书**（改前弃权不会）。
   无流分析/无调用图，未证伪该形态在本语料的实例=0 之外（443 个赋值位点全在注解门前，
   eligible 面内确实 0 个），未来语料出现时误背书风险由 §2.1-2/3 之外的窄面承担。
   （axisB 同款教训："函数内位点之后的赋值也计入"——本实现同样**流向不敏感**（F 内后置赋值
   也算），方向是保守侧。）
2. census 桶 `prop_ambiguous 100` 的**函数级重算**（对 Go 侧已无意义，对出题面是否归零）未做。
3. `foreach (… as &$this->P)` / 复合赋值 `.=` 等漏检面未扩（收窄前后一致，未回归验证）。
4. legacy-cms 只有 0 eligible 的"零触发"证据，未做全量 before/after probe 差分。

## 6. 待合流用例（本棒无权写 cases.json / scan-cases.json，由主控合流）

新 fixture `testdata/fixtures/propassign.php`（宿主基类**不定义** `__call`，保证弃权面返回
null/absent，与 T4 同构；语料私有性无关，纯合成件）：

```php
<?php
class paBaseObject
{
    public $post;
    public function __get($name) { return $this->app->modelByGuess($name); }
    protected function loadModel($moduleName = '', $appName = '') { return true; }
}
class paModel extends paBaseObject {}
class gitlabModel extends paModel { public function apiGetSinglePipeline($id) { return array(); } }
class teamModel extends paModel { public function listTeams($a) { return array(); } }
class flowModel extends paModel { public function trackFlow($a) { return array(); } }
class weeklyModel extends paModel { public function rollWeekly($a) { return array(); } }
class paCase extends paModel
{
    public function sameFn()
    {
        $this->gitlab = new stdclass();
        return $this->gitlab->apiGetSinglePipeline(1);
    }
    public function siblingSet()
    {
        $this->gitlab = new stdclass();
    }
    public function readSibling()
    {
        return $this->gitlab->apiGetSinglePipeline(2);
    }
    public function __construct()
    {
        $this->team = new stdclass();
    }
    public function readCtorInit()
    {
        return $this->team->listTeams(3);
    }
    public function refSet($obj)
    {
        $this->flow =& $obj;
    }
    public function readFlowRef()
    {
        return $this->flow->trackFlow(4);
    }
    public function closureScope()
    {
        $fn = function () { $this->weekly = new stdclass(); };
        $fn();
        return $this->weekly->rollWeekly(5);
    }
}
```

JSON 用例块（cases.json 合流；末条带 `noOpen` 走 SCAN 流）：

```json
[
  {"id": "r1-propscope-sibling-endorse-prop",
   "origin": "spec-prop-ambiguous-scope §2.1-4: sibling plain assign must not taint other-method read",
   "file": "propassign.php", "find": "function readSibling", "at": "gitlab", "request": "hover",
   "expect": {"contains": ["gitlabModel"]}},
  {"id": "r1-propscope-sibling-endorse-hop",
   "origin": "spec-prop-ambiguous-scope §2.1-4: hop receiver endorsed after narrowing",
   "file": "propassign.php", "find": "function readSibling", "at": "apiGetSinglePipeline", "request": "hover",
   "expect": {"contains": ["gitlabModel"]}},
  {"id": "r1-propscope-samefn-abstain",
   "origin": "spec-prop-ambiguous-scope §2.1-1 negative control: same-function assign then read",
   "file": "propassign.php", "find": "function sameFn", "at": "apiGetSinglePipeline", "request": "hover",
   "expect": {"absent": true}},
  {"id": "r1-propscope-ctor-init-abstain",
   "origin": "spec-prop-ambiguous-scope §2.1-3: __construct assign keeps class-wide abstain",
   "file": "propassign.php", "find": "function readCtorInit", "at": "listTeams", "request": "hover",
   "expect": {"absent": true}},
  {"id": "r1-propscope-ref-assign-abstain",
   "origin": "spec-prop-ambiguous-scope §2.1-2: reference assign anywhere keeps abstain at other-method read",
   "file": "propassign.php", "find": "function readFlowRef", "at": "trackFlow", "request": "hover",
   "expect": {"absent": true}},
  {"id": "r1-propscope-closure-folded-abstain",
   "origin": "spec-prop-ambiguous-scope §2.2: closure body folds into enclosing method",
   "file": "propassign.php", "find": "function closureScope", "at": "rollWeekly", "request": "hover",
   "expect": {"absent": true}},
  {"id": "r1-propscope-sibling-endorse-scan",
   "origin": "spec-prop-ambiguous-scope §2.1-4 scan-state (f==nil temp-parse path) parity",
   "file": "propassign.php", "find": "function readSibling", "at": "apiGetSinglePipeline", "request": "hover",
   "noOpen": true,
   "expect": {"contains": ["gitlabModel"]}}
]
```

## 7. 实现落点（改前先注册，改后不许漂移）

- `receiver.go`：`r1ModelProp` 增 `useOff int` 形参；:755-758 的窗口判定换成
  `r1AssignYields(f, src, cur, lo, hi, useOff, prop)`（§2.1 五规则）；新增
  `r1AssignYields` / `thisPropRefAssigned` / `r1InitMethodName`；`chainStep` 增 `useOff`
  形参并透传（3 个调用点各补 `off`）；`memberResult` 内传 `ws`。**零签名外溢**：
  `Chain/ReceiverClass/resolveExpr/HoverAt` 对外签名不变（`off` 本来就在）。
- 最小差异：不动 `classBodyRange`/`thisPropAssigned` 本体与其余让位门。

## 8. 执行记录（2026-12-18 CST，交卷时实况）

1. **改前基线**（20:19:33 复现）：`REGRESSION pass=215 fail=0 xfail=1 xpass=0 total=216` /
   `WIRE pass=212 … asserted=213 skipped=3` / `SCAN REGRESSION pass=11 fail=0 total=11` /
   `phpls-server selftest ok`（派工所称 SCAN 7/7 与现树不符，属另一棒 harness 扩例，见 §4-1）。
2. **实现后单测**：`go test -count=1 ./internal/semantic` 全绿；T1–T13 一字未改，
   新增 T14（收窄正控）/ T15（同函数负控）/ T16（ctor 负控）/ T17（`=&` 负控）/
   T18（闭包折叠负控）/ T19（扫描态 parity）全绿。
3. **变异核验**：把 `r1AssignYields` 的函数窗口判定短路回类体级（`false && ok`）后
   `TestR1Scope*` 变红，还原后全绿（`receiver.go` md5 前后一致 `2d80812d…`）⇒ T14 确实咬住新行为。
4. **真语料差分**（before/after 二进制各跑 62 查询，结果剥 `ms` 逐条比对）：**0 条结果差异**
   ——与 §3 预测一致（本门在语料上零触达，收窄不产生任何背书翻面，也无连带扰动）。
5. **改后 `make regress`**（20:22:58–20:23:03）：§4-1 四行逐字不变，`REGRESS OK`。
6. 边界外现状登记（报而不修）：工作树在我进场前已含另一棒对
   `internal/semantic/hover.go`、`var.go`、`internal/lsp/**`、`cmd/phpls-probe/**` 等的未提交改动；
   本棒未触碰这些文件。`r1_modelprop_test.go` 本身即 R1 棒的未跟踪新件，本棒在其尾部追加用例。

