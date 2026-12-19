# spec：成员引用的接收者类型过滤 + 惰性位点闸门

- 日期：2026-12-18
- 授权：用户在 §12 三选一里选 **C**（"先修桥的精度缺陷再重跑同题"）。主控当时给了反对意见（T1 逐点交叉显示桥的**独占命中点为 0**，
  修精度可能只是把 0 修成 0），用户仍选 C，故本 spec 附带 §6 的**预登记止损判据**，避免重演 §12 里"用直觉替代测量"。
- 改动面：`internal/lsp`（查询侧）+ `internal/semantic`（位点判定）。**不动索引数据结构。**
- 基线纪律：改完必须 `REGRESSION pass=166 fail=0 xfail=1` 与 `WIRE pass=163 … asserted=164` 逐字复现（[AB-PROTOCOL.md](file://~/Go/phpls-go/testdata/agent/AB-PROTOCOL.md) 第 6 条闸门）。

---

## 1. 取证（三条独立来源，均可复现）

1. **名称聚合过报**——第二轮 4/4 个带桥会话主动报告同一件事（非主控推断）：
   查 `app/insurance/Model/Order.php:692` 的 `oneBySn` 会把 `RechargeOrder::oneBySn`（5+2 处调用）与
   `PolicyCombination::makeSn` 一并返回，"照单全收就会把 recharge_order 表的行误算成 order 表"。
   主控复现：`references@RechargeOrderPaymentController.php:173:28` → 15 处命中，跨 `OrderPaymentController` /
   `PaymentController` / `PaymentLogic` 等**不同接收者类**混在一起。
2. **注释代码被当活代码**——`api/Controller/RechargeOrderPaymentController.php` 第 169 行是
   `/*public function wxpay(` 块注释起点，173 行 `         $order = $model->oneBySn($order_sn);` 在注释体内。
   主控复现：该位置的 `definition` → `RechargeOrder.php:313`、`references` → 15 处、`hover` → 完整方法卡片。
   对照实验：`workspace/symbol` 查 `wxpay` 无该符号（21 命中里没有）⇒ **工作区符号索引是干净的**（倒排 `IndexRefs` 也跳注释），
   缺陷只在"光标位点解析"这一层：它不看光标自己是否在注释里。
3. **关键字位点的巨型噪声**——首轮带桥会话（bridged-1）把 `character` 写偏到 `function` 关键字上，
   服务端返回约 34 MB 的全仓 `function` 落点。词法整词索引对关键字无感知。

## 2. 根因（代码级）

| 症状 | 根因位置 | 说明 |
|---|---|---|
| 同名异表调用混报 | [internal/lsp/handlers.go:64-69](file://~/Go/phpls-go/internal/lsp/handlers.go#L64-L69) | 非变量整词直接查 `s.ws.RunsOf(word)`，零类型过滤。倒排本身（[internal/index/refs.go:28-74](file://~/Go/phpls-go/internal/index/refs.go#L28-L74)）按词元建 postings，天然不分接收者 |
| 注释内代码可查询 | [internal/semantic/var.go:10-15](file://~/Go/phpls-go/internal/semantic/var.go#L10-L15) | `inertPos` **有意**把块注释判为非惰性（注释原文："其中 `@var Type` 注解仍需能被 hover"），且只在 [hover.go:386](file://~/Go/phpls-go/internal/semantic/hover.go#L386) 一处使用；`definition`/`references` 路径完全不过这个闸 |
| 关键字位点回全仓 | [internal/semantic/token.go:6-41](file://~/Go/phpls-go/internal/semantic/token.go#L6-L41) | `TokenAt` 只按 `identByte` 取整词，`function`/`class`/`new` 与用户标识符不可区分 |

关键结论：**这不是索引脏，是查询侧把"词"当"符号"用。** 所以修在查询侧，索引与倒排结构一行不动（见 §4 契约）。

## 3. 设计

### 3.1 惰性位点闸门（新 `semantic.InertPos`，导出）

把现有 `inertPos` 提升为导出函数 `semantic.InertPos(src []byte, off int) bool`，并**收窄块注释豁免**：

- 字符串字面量、`//`、`#`（非 `#[` 属性组）内 → 惰性（与现状一致）。
- 块注释内：仅当该块是 **docblock**（`/**` 或 `/*!` 起头）才**非惰性**——保留 `@var Type` 可 hover 的原设计意图；
  普通 `/* … */` 内的文本判为惰性。
- 位置类请求入口过闸：`definition` / `typeDefinition` / `implementation` / `references` / `hover`。命中即返回 `null`（LSP 语义：无结果），不报错。
- **两处实测偏离（已判读，不是遗漏）**：
  - `signatureHelp` 不闸门。NB parity 的 `sig-callfn-member-param`、`sig-fluent-returnthis` 故意把游标放在字符串字面量里
    （`classs('we|ssion')`、`getField('agency_|')`），其 `callNameBefore` 需要跨过引号取函数名；上闸会砸掉既有基线。
  - `prepareRename` / `rename` 不闸门。重命名是编辑器 affordance，NB 口径本就按整词全reach；
    裸关键字另有 `bareReserved` 名单在 `prereq-rename-reserved` 里拒绝，无需再引惰性位点概念。

判据要能回答"为什么 docblock 例外"：**docblock 里的 `@var $x Type` 是人写给工具读的，`/* dead code */` 是人写给编译器忽略的。**

### 3.2 关键字闸门

实现口径（落地后确定）：词表取 `internal/lsp/extras.go` 的 `phpKeywords`（NB semanticTokens 的着色关键字集），
再补 `self parent static true false null this` 与标量类型词 `int float string bool void object iterable mixed never`，
`sync.Once` 建集；**只认全小写拼写**——PHP 常量大小写敏感，`INT`/`Array`/`List` 这类拼写可能是真符号，不能一刀切。
闸门只吃**非成员位点**：`$o->int()`、`Foo::class` 里的词是成员名，照原路径走类型过滤，不被关键字表误杀
（`Foo::class` 因此返回空是靠"它不是任何类的成员"判出来的，不是靠关键字表）。
理由：编辑器里在关键字上"找引用"没有语义，返回全仓命中只是成本与误导（§1 第 3 条实测约 34MB）。

### 3.3 成员引用的接收者类型过滤（本 spec 主体）

**只对"成员位点"生效**，全局标识符（类名/函数名/常量名）面**保持现状**——这正是路线图 §1 里 NB 侧刻意保留的
"right reach for a global identifier"，也是 `PolicyUtil::getPagingObj` 那种 200 落点用例的语义来源。分叉需记 ADR（§5.4）。

判定流程（`collectRefs` 的非变量分支里插入）：

1. 取词元区间 `[start,end)`，用已有的 [`semantic.leftSep`](file://~/Go/phpls-go/internal/semantic/receiver.go#L94) 判左侧分隔符：
   仅当紧邻是 `->` / `?->` / `::` 时才进入"成员模式"。左侧是 `$`（变量名本身）或声明形态的，走原路径。
2. 确定**目标类**（`targetClass`）：
   - 光标在调用侧（`$model->oneBySn(`）：`ReceiverClass(fi, w, f, src, off)` 解析左侧链 → `ClassInfo`。
   - 光标在定义侧（`class Order { public function oneBySn }`）：`targetClass` = 光标所在类声明。
3. 候选集仍是 `ws.RunsOf(name)`（**不新建第二套真相源**，只是给候选加视图过滤）。
4. 逐候选点判型：读该文件（`ensureDoc` 按需读盘，与 `locOf` 同一降级路径），确认左侧是 `->`/`?->`/`::`，
   再 `ReceiverClass` 解出接收者类；与 `targetClass` 比较，**含祖先链与后代链**（`Extends`/`Implements`/`TraitNames` 闭包，
   经 `w` 查限定名）——子类调用父类方法必须算命中。
5. **fail-open**：接收者解析不出来（未知类型、超预算、`M('x')` 约定外的动态名）→ **保留该命中**，不丢。
   理由：本改动目标是削误报，不能拿召回换精度（路线图 §10 的"类型过滤引入漏报"风险条）。
   属性声明（`PropRuns`）与变量作用域两条分支一行不改。
6. **预算闸门**：候选点 > `maxTypedRefCandidates`（初值 2000，实测后定）或候选文件 > 400 时，退回不过滤并在
   `$/phpls/stats` 里计数（可观测优先于静默降级）。

### 3.4 明确不做

- 不改倒排 `IndexRefs` / `purgeRefs` / `refTerms` 结构，不新增第二套索引。
- 不做 `callHierarchy`（P4 的事）；本次只让 `references` 在成员位点不再跨类混报。
- 不改 `workspace/symbol` 的 200 截断与 vendor 排序（属 P3 仓库分层，另案）。
- 不改 NB parity 用例断言来"让测试通过"；若有用例因新行为 xpass/fail，一律停下重判语义，不动基线数字口径。

### 3.5 附带修复：`=>` 箭头打断接收者链（`semantic.chainStart`）

实测（§5.3）暴露的残留泄漏有同一根因，且不在 §3.3 的判定逻辑里，而在它复用的共享内核：

- 现场：`'sn' => $model->makeSn($uid)`（legacy-cms `AgencyDepartment.php:582`、`RechargeOrder.php:730`）。
- `chainStart` 从成员分隔符向左扫，遇 `=` 即视为语句边界停下，于是链首被切成 `> $model`，
  `chainOrigin` 解不出 → `ReceiverClass` 返回 `ok=false` → §3.3 第 5 条 fail-open 保留，误报。
- 最小复现（`testdata/fixtures/typedref3.php` 形状 C）：同一文件里 `$model->buildSn(1)` 与
  `$this->buildSn(2)` 都能正确判掉，只有写成 `'sn' => $model->buildSn(4)` / `$this->buildSn(5)` 时漏。

修法：`chainStart` 在边界后跳过**一个**紧跟边界的 `>`（数组键箭头 `=>` 不是链的一部分），再跳空白。
比较运算符 `>=`/`==`/`!=` 落进同一分支时，剥掉的 `>` 本就属于上一个操作数，链首仍是正确接收者，行为不退化。

影响面（必须复核）：`ReceiverClass` 同时服务 `completion`、`hover`、`signatureHelp` 的链式接收者，
本修复让这些出口在 `'k' => $o->m(` 位点也能定型——属精度单向改善，不退化任何既有断言。
基线口径（166/163）不变才算通过；若有用例因此变化，停下重判语义，不动数字。

## 4. 必须守住的既有契约

- [phpls-refs-summary-contracts](file://~/.qoder-cn/projects/-home-zzm-Java-phpls-netbeans/memory/phpls-refs-summary-contracts.md)：
  倒排的写侧测试要同时断言 `len(w.terms)`/键存在性；`doc.Summary` 保留 `@tag` 行（本改动不碰 `internal/doc`）。
- 查询侧**无副作用**原则：类型过滤若触发 `ensureDoc` 读盘，等于给 `s.docs` 加条目；
  按 [缺陷修复与回归测试规范](file://~/.qoder-cn/projects/-home-zzm-Java-phpls-netbeans/memory/project-scm-configuration-65eda87f.md)
  与既有约定，需补一条非查询断言钉住"过滤不改变索引可见规模"（`$/phpls/stats` 的 `terms`/`postings` 在查询前后不变）。
- 一份索引三条出口：编辑器和 probe 必须走同一段 `collectRefs`，不得给 agent 单开一套判定。

## 5. 验收（TDD 顺序，先红后绿）

### 5.1 新 fixture 与用例（`testdata/fixtures/typedref.php` 等）

| 用例 id | 断言 |
|---|---|
| `refs-member-typed-excludes-sibling` | 两个类各有一个同名 `oneBySn`（fixture 内），从 `A::oneBySn` 定义处查引用 → `contains` A 的调用行，`notContains` B 的调用行 |
| `refs-member-typed-includes-subclass` | `Sub extends Base`，`$sub->shared()` 的调用点必须出现在 `Base::shared` 的引用里（祖先/后代闭包） |
| `refs-member-typed-failopen-unknown-receiver` | 接收者类型不可解（形参无注解）→ 该调用点**仍在**结果里（钉住 fail-open） |
| `refs-global-identifier-unchanged` | 全局函数/类名引用仍走整词面（钉住"NB right reach"分叉边界） |
| `refs-dead-code-comment-block` | `/* $x->m(); */` 块注释内的位点发 `references`/`definition`/`hover` → `absent`（空） |
| `hover-docblock-still-works` | `/** @var \Type $v */` 内 `$v` 的 hover 仍有类型（钉住 docblock 例外不被闸门砸掉） |
| `refs-keyword-position-empty` | 光标在 `function` 关键字上发 `references` → 空 |
| `refs-query-no-index-mutation` | 连续两次 `$/phpls/stats`：跑完上述成员过滤查询后 `terms`/`postings` 不变 |
| `refs-member-typed-array-arrow` + `TestTypedRefsExcludesSiblingShapes` | §3.5 的四种形状：`$m = new S;` 隔行调用、本类 `$this->同名()`、以及它们的 `'k' => …` 数组键写法，全部不得出现在 `T3Base::buildSn` 的引用面里；`$b->buildSn(3)` 这类同族调用必须仍在 |
| `refs-magic-class-constant-empty` | `T3Base::class` 上的 `class` 发 `references` → 空（成员位点走类型判定，不吃关键字表） |

顺序：先加 fixture + 用例（红）→ 最小实现（绿）→ 负控（把 fail-open 改成 fail-close，`refs-member-typed-failopen-*` 必须挂；
把 docblock 例外去掉，`hover-docblock-still-works` 必须挂）。负控跑挂才算测到了东西。

### 5.2 基线

`go test ./internal/lsp -run 'TestRegressionCases|TestRegressionOverWire' -count=1 -v` → 原 166/163 基线逐字复现，`xpass=0`；
本轮新增用例后现为 `REGRESSION: pass=178 fail=0 xfail=1 xpass=0 todo=0 total=179`、
`WIRE: pass=175 fail=0 xfail=1 xpass=0 asserted=176 totalCases=179`。
`go test ./... -count=1` 全绿；`go vet ./...` 干净。

### 5.3 效果实测（不是断言，是取证）

驱动脚本 `/tmp/verify_typed_refs.py`（不入仓：语料是私有的）在 legacy-cms（8382 文件 / 71120 词桶 / 1704919 postings）上
从 `app/insurance/Model/Order.php` 的**声明处**（`oneBySn`:692、`findBySn`:940、`makeSn`:626）发
`textDocument/references`，对照第二轮 T4 金标：`locations[kind=call]` 必须全被覆盖，`excluded` 必须全不出现。
块注释死代码位点 `RechargeOrderPaymentController.php:173`（在 169 行 `/*public function wxpay(` 的注释体内）另发
`references` 与 `definition`，两者必须为空。

修复后实测（`VERDICT: PASS`）：

| 查询 | 返回命中 | gold 调用点 | 缺失 | 干扰命中 | 延迟 |
|---|---|---|---|---|---|
| `references@Order::oneBySn` | 7 | 6 | 0 | 0 | 63ms |
| `references@Order::findBySn` | 4 | 3 | 0 | 0 | 25ms |
| `references@Order::makeSn` | 3 | 2 | 0 | 0 | 59ms |
| `references` @ 块注释内 `oneBySn` | 0（期望 0） | — | — | — | <1ms |
| `definition` @ 块注释内 `oneBySn` | 0（期望 0） | — | — | — | <1ms |

即 11/11 个 gold 调用点全覆盖，12 个跨表干扰点全部缺席（`RechargeOrder` / `PolicyCombination` / `AgencyDepartment` 的同名成员）。
`$/phpls/stats` 同期读数：`typedRefQueries=3`、`typedRefDropped=15`、`typedRefSkipped=0`、`keywordRefRejects=0`
——整词面 14+15=29 处，被类型过滤判掉 15 处，与 §1 记录的过报量级一致。

预算闸门与关键字闸门在同一语料上的读数（锚点 `vendor/ThinkPHP/Library/Think/Model.php:2190 public function where(...)`）：

| 位点 | 结果 | 读数 |
|---|---|---|
| `references` @ `where` 成员名 | 3585 命中 / 18ms | `typedRefSkipped=1`、`typedRefQueries=0` ⇒ 候选面超 `maxTypedRefCandidates=2000`，**退回整词面**且不卡死（§3.3 第 6 条） |
| `references` @ 同行 `function` 关键字 | 0 命中 / 0ms | `keywordRefRejects=1`（对照 §1 第 3 条：修复前这类位点吐出约 34MB） |
| `references` @ 同行 `public` 关键字 | 0 命中 / 0ms | `keywordRefRejects=1` |

首轮复现曾留下 2 处泄漏（`AgencyDepartment.php:582`、`RechargeOrder.php:730`），逐点取证显示都是
`ReceiverClass` 返回 `ok=false` 走 fail-open；根因是 `'sn' => $x->m()` 的数组键箭头切断接收者链，见 §3.5。
补上该修复后重放才是上表的全绿。负控：把 §3.5 的剥箭头分支短路为 `if false`，
`TestTypedRefsExcludesSiblingShapes` 只挂 `'k' =>` 那两条（其余两条仍过），
两套 harness 各挂 1 例（`REGRESSION: fail=1`、`WIRE: fail=1`），证明钉的是真语义而非口径巧合。

### 5.4 ADR（已落地）

已记入 `docs/spec-agent-comprehension-roadmap.md` §14：`textDocument/references` 在**成员位点**偏离 NB 的整词全reach
（NB 是刻意过报，Go 改为类作用域 + fail-open），全局标识符面保持对齐；关键字位点与惰性位点一并收窄，docblock 例外保留。

### 5.5 §6 判定回填（2026-12-18 第三轮，同题同协议同金标）

- 判据 ①（桥独占命中点 ≥1）**未达标：T1、T4 均为 0**，直接命中该行自带的止损条款。
- 判据 ②（Δrecall 中位 ≥ +5pp）**未达标：0.00pp**。第二轮同题是 −1.76pp，本轮判 `tie`——
  本 spec 的修复把桥从「负贡献」买到「无差异」（桥组 precision 中位 1.000，噪声面确实削平），但没换来召回。
- 判据 ③（轮数/token ≤ 裸组 ×0.85）：T1 点估计满足（tokens 0.714 / tool_uses 0.768），T4 不满足（1.051 / 0.968）；
  n=3–5、置换 p=0.11–0.19，只算方向性证据。其语义是「成本降了、质量没升」，够不到终局目标要的「grep 到不了的理解」。

**结论：转 A 止损**，逐点数落在 `testdata/agent/results/2026-12-18-round3/`，机制解释见 roadmap §15
（瓶颈在 `workspace/symbol` 不返回成员名，新修的引用面在真实任务里未被触发）。
本 spec 的精度修复**全部保留**：它们削掉的是实测约 34MB 的整词噪声、兄弟类泄漏与死注释命中，与 A/B 止损结论正交。

## 6. C 路线自身的止损判据（预登记，跑前先钉死）

修复后重跑**同题、同协议、同金标**：T1（gold-v3，n=5×2 组）+ T4（n=3×2 组）。出口条件：

| 条件 | 阈值 | 未达标的处置 |
|---|---|---|
| 桥独占命中点（只有带桥找到的金标点） | **≥ 1 个** | 若仍为 0 ⇒ 判定"信息增量"不存在，**回到 §13.5 选项 A 止损**，不再追加第三轮 |
| Δrecall（中位） | ≥ +5pp | 与上一行同时不满足才止损；只满足本行则算"精度换召回"部分成功，转 B 讨论 |
| 轮数比 / token 比 | ≤ 裸组 × 0.85 | 未达标则记为"质量提升但成本不降"，交用户判是否仍值得 |

三条**全部**不满足 ⇒ C 失败，结论并入 §13 的阴性；**不得**再改判据续测（改判据即 §12 反对的那件事）。

## 7. 风险

| 风险 | 处置 |
|---|---|
| `ReceiverClass` 在成百上千候选点上被逐点调用 → 查询延迟从 10ms 涨到秒级 | 预算闸门（§3.3 第 6 条）+ 实测 P95 写进 §5.3；必要时按文件缓存判型结果（只缓存本次查询生命周期） |
| `ensureDoc` 按需读盘把 evict 模式的 IO 成本请回来 | 计数上报 stats；必要时给成员过滤加"仅已索引文件"开关 |
| 祖先/后代闭包把 trait、interface 的传递边算错 | 用例只钉已实现语义（`Extends`/`Implements`/`TraitNames` 一跳闭包按需扩），错判走 fail-open 保留命中 |
| 与 NB 分叉后 parity 用例被"顺手"改掉 | §3.4 明令禁止；提交前逐条 review `testdata/cases.json` 的 diff |
