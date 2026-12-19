# Spec: 链式接收者 hover 的三处落空（括号 `(new X)->`、全限定名 `new \NS\C`、`->` 顶格续行）

> 状态：已实现，自测通过（含与 HEAD/base 二进制的逐行对照）
> 关联：`docs/spec-chain-return-this-hover.md`（同一条链引擎的上一个洞）、
> `docs/spec-scan-src-eviction.md`、`docs/spec-resident-memory-slimming.md`
> 目标：修掉 Kate 里两类高频真实写法出 "No results" 的问题，并记录稳态内存实测，
> 为 `scripts/kate.sh` 的 `GOMEMLIMIT` 默认值留证据。

## 1. 现象取证

复现仓库：`/example/corpora/legacy-cms`（8576 个 `.php` / 42.1 MB 源码）。

### 1.1 括号形式的 new 作接收者

`api/Controller/OrderController.php:65`

```php
use Acme\Insurance\Model\AgencyUser;                     // :14
$agencyId = (new AgencyUser)->where(['uid' => UID])->getField('agency_id');
```

`app/insurance/Logic/InvoiceApplyLogic.php:63` 同形：

```php
$influid = $invoiceApplyM->data($invoiceApply)->add();   // 这一行是好的（链首是变量）
```

改前 LSP 实测（`/tmp/chain_matrix.py`，10 种接收者形态矩阵）：

| 形态 | 改前 | 改后 |
|---|---|---|
| A `$x = new C; $x->where` | OK | OK |
| B `$x = new C(); $x->where` | OK | OK |
| C `$x = new \FQ\CN; $x->where` | OK | OK |
| D `$x = new \FQ\CN(); $x->where` | OK | OK |
| **E `(new C)->where`** | **MISS** | OK |
| **F `(new \FQ\CN)->where`** | **MISS** | OK |
| **G `$g = (new C)->where(); $g->getField`** | **MISS** | OK |
| **G2 接 G 的 `$g->getField`** | **MISS** | OK |
| H `C::where`（静态） | OK | OK |
| I `$a->where()->getField` | OK | OK |

A/B/C/D/H/I 改前即 OK，构成阳性对照——证明矩阵探针本身能产出 OK，MISS 不是探针噪声。

### 1.2 `new` 后面跟全限定名

`app/insurance/Logic/InvoiceApplyLogic.php:65`

```php
throw new \Exception('申请表数据保存出错!');
```

改前 LSP 实测（`/tmp/phpns_probe.py`，10 种内建类书写形态）：

| 形态 | 改前 | 改后 |
|---|---|---|
| **`throw new \Exception`** | **MISS** | OK |
| `throw new Exception`（不带 `\`） | OK | OK |
| **`new \ArrayObject()`** | **MISS** | OK |
| **`new \DateTime()`** | **MISS** | OK |
| **`new \Exception();`（语句式）** | **MISS** | OK |
| **`new \Acme\Insurance\Model\AgencyUser()`** | **MISS** | OK（且 definition 命中项目类） |
| `catch (\Exception $x)` | OK | OK |
| `catch (Exception $y)` | OK | OK |
| `function g(\Exception $z)` | OK | OK |
| `\Exception::class` | OK | OK |

规律：**只有紧跟在 `new` 之后的那一段带 `\` 会断**，其余位置的 `\` 都正常。

## 2. 根因定位（代码级，非猜测）

### 2.1 `(new X)->` —— `cutCall` 的切割集缺 `)`

链解析路径：`Chain`（`internal/semantic/receiver.go:14`）→ `chainStart` 取链首 → `splitTop` 切段 →
`chainOrigin` 解析链首段。

1. `chainStart`（`receiver.go:111`）从 `->` 左行、跳过平衡括号，停在 `=` 之后，
   得到链首段 `(new AgencyUser)`。
2. `stripLeadKw`（`receiver.go:430`）的 `TrimLeft(seg, "!(")` 只剥**左**括号 → `new AgencyUser)`。
3. `chainOrigin`（`receiver.go:230`）`HasPrefix(seg, "new ")` 成立 → `cutCall(toks[0])`。
4. `cutCall`（`receiver.go:573`）原切割集为 `"( ;"`，**不含 `)`** →
   返回 `"AgencyUser)"` → `w.ResolveTypeName(fi, "AgencyUser)")` → nil → `Chain` 返回 nil。

⇒ 一个字符的缺口。`receiver.go:12` 的函数注释里 `(new X)->` 本就列为已覆盖形态，
属"写了但没生效"，不是设计遗漏。

### 2.2 `new \NS\C` —— `Analyze` 回看 `new` 关键字时被 `\` 截断

hover 路径：`HoverAt`（`internal/semantic/hover.go:361`）→ `Analyze` 提取引用 handle → `Resolve`。

1. `isIdentByte`（`hover.go:134`）不含 `\`，所以光标词的 `name` 只到 `Exception`/`Widget`。
2. `Analyze` 判定 `new Class` 的方式是取光标词的左邻词（`hover.go:123`，
   `wordBefore(left)`，内部走 `lastToken`，`hover.go:163` 会沿标识符与 `\` 左行）：
   - `new Exception(` → 左邻词 `new` ✓ → `RecvClass="Exception"` → 命中
     `Resolve` 的 `case h.Member == "" && h.RecvClass != ""`（`hover.go:236`）→
     `builtinClassDoc` 出摘要。
   - `new \Exception(` → 左邻词是 `\` ✗；
   - `new \Lib\Widget(` → 左邻词是 `Lib` ✗。
3. 判不出 `new` 就退回默认 handle：`Member="Exception"`、`RecvClass=""`、且类名右侧紧跟 `(`
   ⇒ `IsCall=true`，于是命中 `hover.go:245` 的**全局函数调用**分支：
   `LookupFuncScoped("Exception")` 与 `builtinFuncResult("Exception")` 双双落空 → 返回 nil。

`ResolveTypeName`（`internal/index/workspace.go:202`）本身已 `TrimPrefix(name, "\\")` 并支持限定名直查，
`phpsigKey`（`internal/semantic/phpsig.go:132`）同样剥前导 `\`——**下游是好的，缺的是把限定名整段送进去**。

## 3. 修复

### 3.1 `cutCall` 收 `)`/`]`

```go
if p := strings.IndexAny(tok, "( ;)]"); p >= 0 {
```

一处改动同时覆盖 `(new C)->`、`(new \FQ\CN)->`、`$g = (new C)->…()` 后再链，
以及 `(M('t'))->` 这类残留右括号的链首。两个调用点
（`receiver.go:235` 的 `new` 分支、`receiver.go:537` 的裸 `return new X` 推断）都是
"从片段里抠裸类名"，语义一致。

### 3.2 `Analyze` 把限定名整段回扫后再判 `new`

```go
refStart := i
for refStart > 0 && (isIdentByte(src[refStart-1]) || src[refStart-1] == '\\') {
    refStart--
}
if wordBefore(trimNsSep(src[:refStart])) == "new" {
    h.RecvClass = name
    if refStart < i {
        h.RecvClass = string(src[refStart:i]) + name // `\NS\C` 整体
    }
    ...
}
```

配套新增 `trimNsSep`（右侧剥空白与 `\`）。要点：

- 先算出**整个限定名**的起点 `refStart`，再判它的前一个词是不是 `new`，
  这样 `new \Lib\Widget` 的左邻不再是 `Lib`。
- `RecvClass` 存 `\NS\C` 原文而非短名，交 `ResolveTypeName` 走限定名直查，
  比按短名撞"唯一命中"更准（项目类 `new \Acme\Insurance\Model\AgencyUser()` 的
  definition 因此能落到声明处）。
- 只在确认是 `new` 时才写 `RecvClass`，非 `new` 场景的 handle 与改前逐字节一致。

## 4. 验收

- 反向对照（校验手段能产出非零结果）：`git checkout -- internal/semantic/hover.go` 回 HEAD 跑
  新测试 → `new \Exception hover = <nil>` FAIL；`cutCall` 改回旧切割集 →
  `(new X)->where hover = <nil>` FAIL。恢复后两条均 PASS。
  中间态也留了证据：只剥单个 `\` 时 `new \Lib\Widget` 仍 MISS，证明多段限定名必须整段回扫。
- 新增回归用例 `internal/semantic/hover_test.go`：
  `TestHoverParenNewReceiver`（`(new X)->where()->getField()` 两段）、
  `TestHoverNewQualifiedClass`（内建 `\Exception` 走 `Builtin` 分支 + 项目 `\Lib\Widget` 走限定名直查）。
- 形态矩阵复测：1.1 表 10/10 OK、1.2 表 10/10 OK。
- 真实文件 `app/insurance/Logic/InvoiceApplyLogic.php` 全 6 项 OK：
  `\Exception`(L65)、`$this->addOperationLog`(L70→221)、
  `OperationLog::OPERATION_APPLY`(→`app/insurance/Model/OperationLog.php:43`)、
  `$invoiceApplyM->data(`(→`vendor/ThinkPHP/Library/Think/Model.php:1978`)、
  `->add(`(→`:458`)、`$invoiceApplyM : InvoiceApply`(→`:39`)。
- 全量：`gofmt -l` 归零、`go vet` 无输出、`go test ./... -count=1` 9/9 ok、
  `--selftest` ok；golden 套件 `REGRESSION: pass=166 fail=0 xfail=1 xpass=0 todo=0 total=167`
  与既有基线逐位相同（零回归）。
- 新旧二进制对照：`git worktree add --detach /tmp/phpls-head-src HEAD` 单独构建 HEAD 版二进制，
  同一 fixture、同一批偏移量各跑一遍后逐行 diff（见第 7 节），把"本次修好的"与
  "改前就缺的"分开，避免把既有缺口误记成回归、也避免把既有缺口当成本次的既成事实。

## 5. 附带：稳态内存实测（为 `scripts/kate.sh` 的 `GOMEMLIMIT=300MiB` 留证）

`PHPLS_EVICT_SCAN_SRC=1` 下 Kate 仍报 700+ MB。用暖缓存启动、等 `workspace/symbol`
命中数连续 3 轮不再增长（扫描是异步的，`initialize` 返回 5s 时采样会低估）后测：

| 配置 | 稳态 RSS | 40 次 hover 后 RSS / HWM | hover p50 / p90 | 正确性 |
|---|---|---|---|---|
| evict=1 不设限 | 641–706 MB | 735–804 / 804 MB | 0.6 / 3.5 ms | 40/40 |
| evict=1 + `GOMEMLIMIT=300MiB` | 266 MB | 327 / 498 MB | 3.3 / 8.8 ms | 40/40 |
| evict=1 + `GOMEMLIMIT=450MiB` | 446 MB | 497 / 533 MB | 0.6 / — ms | 40/40 |
| evict=1 + `GOGC=60` + `LIMIT=300MiB` | 253 MB | 333 / 485 MB | 2.0 / 7.7 ms | 40/40 |
| evict=0（保留 src） | 781 MB | 983 / 983 MB | — | — |

重活对照（每档 3 轮，取第 1/2/3 次耗时）：

```
baseline          references=8 命中 24,1,1ms   workspace/symbol=123 命中 21,20,21ms   rename 1,1,1ms
GOMEMLIMIT=300MiB references=8 命中 26,1,1ms   workspace/symbol=123 命中 21,21,28ms   rename 1,1,1ms
```

结论：

1. 这 700 MB 里约一半不是活对象，而是默认 `GOGC=100` 的堆余量与未及时归还的页。
   `spec-index-persistence-memory.md` 立项前测 `GOMEMLIMIT=700MiB` 无效（当时 1724 MB 全是
   常驻 `src`+AST 的活对象）；light-scan + evict 落地后活集只剩 ~250–280 MB，设限立即见效。
2. 设限不改变解析行为（references / workspace-symbol 命中数逐档一致），
   hover p50 从 0.6 ms 到 3.3 ms，量级上不可感知。
3. 所有档位第一次 hover 都有 3.4–4.3 s 尖峰（含不设限的基线），是 phpsig 懒加载与
   首解析的一次性成本，与 GC 参数无关。

`spec-resident-memory-slimming.md:122` 写的是"不引入 GOMEMLIMIT/GOGC 调参（另行立项）"，
因此本次**不改服务端代码**，只在 Kate 的 wrapper 里兜默认值（Kate 的 LSP 配置只有
program+argv、没有 env 字段）：`scripts/kate.sh` 默认 `GOMEMLIMIT=300MiB`，
显式传 `0`/`off` 关掉，传具体值原样透传。三条分支均实测子进程 `/proc/<pid>/environ`。

## 6. 追加：`->` 顶格续行的链整条断（第三处缺陷）

### 6.1 现象取证

`app/insurance/Logic/OrderLogic.php:89-90`（Kate 里 `allCoverAgeCodes` 出 "No results"）：

```php
$appendNames = (new \Acme\Insurance\Logic\Special\SpecialProduct\SpecialProduct($plan_code))
    ->allCoverAgeCodes(\Acme\Insurance\Logic\Special\SpecialProduct\SpecialProduct::PLAN_TYPE_APPEND);
```

A/B 对照（`/tmp/multiline_probe.py`，同一 fixture 分别跑 `c5ba5ea` 与 `f3dc0e7` 构建的二进制）：
两版逐行一致，全 MISS——证明这是独立既有缺口，不是第 3 节两处修复引入的回归：

| 形态 | 改前（两版一致） | 改后 |
|---|---|---|
| `$a->where([…])` ⏎ `->getField()` | **MISS** | OK |
| `(new AgencyUser([...]))` ⏎ `->where()` | **MISS** | OK |
| `$a->where([` ⏎ `…` ⏎ `])->getField()` | OK（括号内换行，原本就不断） | OK |
| `AgencyUser::where([…])` ⏎ `->getField()` | **MISS** | OK |
| 同行 `$a->where()` 对照 | OK | OK |
| 真实 `OrderLogic:90 → allCoverAgeCodes` | **MISS** | OK（definition 落到 `SpecialProduct.php:143`） |

### 6.2 根因

`chainStart`（`internal/semantic/receiver.go:112`）的深度 0 边界集里含 `\n`/`\r`：
链写成顶格续行时，从 `->` 左扫立刻撞上行首换行 → `head` 只剩空白 → `splitTop` 切不出段 →
`Chain` 在 `receiver.go:25` 直接返回 nil。`leftSep`（`receiver.go:96`）同样只跳空格/Tab，
于是 `$a->`⏎`name()` 这种分隔符留在上一行行尾的写法也接不上。

### 6.3 第一次尝试为何不成立

最省事的做法是把 `\n` 从边界集里删掉。实测把 golden 从 166 打到 164（2 红）：

- `def-inline-var-member`（`testdata/fixtures/annotated.php:14` `echo $annotDep->tagged();`）：
  上一行是 `$annotDep = unknown_fixture_factory('x'); /** @var AnnotFixtureDep $annotDep */`，
  `;` 收口在注解**之前**，注解体里没有 `= ; { } ,` 任何边界字符，于是跨行后
  `head = /** @var AnnotFixtureDep $annotDep */ echo $annotDep` → `chainOrigin` 认不出 →
  `HoverAt` 整体返回 nil（调试输出实测：`ReceiverClass -> nil ok=false`、`definitionLocs -> []`）。
- `thisannot-completion`（`testdata/fixtures/hookthis.php:10`）：跨行后 `head` 吞进 5–9 行块注释正文
  （注释里还写着 `$this`），同样归零。

⇒ 换行不能无条件让路，得有判据。

### 6.4 修复：只在"顶格续行"处让路

```go
case depth == 0 && (c == '\n' || c == '\r'):
    if !leadChainSep(src, i, sep) {
        goto done
    }
```

`leadChainSep(src, from, sep)` 看换行与 `sep` 之间首个非空白内容：是 `->`/`?->`/`::` 才让路；
全段空白也让路（那正是 `->` 自己顶在行首、分隔符就站在 `sep` 的情形）。
`leftSep` 的空白跳过顺带收 `\n`/`\r`，覆盖分隔符留在上一行行尾的写法。

效果：`$a->where()`⏎`->getField()` 与三行链都能接上；上一行的注解、注释、无关语句
仍在换行处收口。三行链的第二段换行同样成立，因为该段判据看的是"本行首个非空白是 `->`"。

### 6.5 验收

- 负对照：`git show HEAD:internal/semantic/receiver.go` 覆盖后跑新测试
  → `FAIL 换行续链 ->getField hover = <nil>`；换回修复版 → PASS。
- 中间态（无条件跨行）留证：`TestHoverNewlineNotContinuation` FAIL
  （`上一行注解不得并入链首，getField hover = <nil>`）且 golden 164/2。
- 新增单测：`TestHoverNewlineContinuedChain`（同段续行 + 括号 new 带参 + 三行链 `->limit()` 中转）、
  `TestHoverNewlineNotContinuation`（上一行行内 `@var` 不得并入链首）。
- 复测：`gofmt -l` 归零、`go vet` 无输出、`go test ./... -count=1` 9/9 ok、`--selftest` ok；
  golden `REGRESSION: pass=166 fail=0 xfail=1 xpass=0 todo=0 total=167`、
  wire `pass=163 fail=0 xfail=1 xpass=0 asserted=164`（与基线逐位相同）。
- 形态矩阵复测（新二进制）：`/tmp/chain_matrix.py` 10/10 OK、`/tmp/phpns_probe.py` 10/10 OK、
  `/tmp/multiline_probe.py` 7/7 OK；`/tmp/ab_probe.py` 新 vs base 逐行只差
  `new \FQ\AgencyUser()`（第 3 节的既有目标），本次改动零差异。

## 7. 已知边界

同一 fixture 在 HEAD 二进制与修复二进制上各跑一遍（`/tmp/ab_probe.py`，10 个悬停点），
逐行 diff 只有 1 行变化——即本次修复的目标形态；其余 9 行两版一致，证明零回归：

```
new \FQ\AgencyUser()   MISS  ->  OK      ← 唯一差异
new AU() with parens   OK    ->  OK      （use 别名路径两版都正常）
new AU;  AU::where     OK    ->  OK
: AU return type       OK    ->  OK
use-statement name     MISS  ->  MISS    ← 改前既有缺口
new self()             MISS  ->  MISS    ← 改前既有缺口
new static()           MISS  ->  MISS    ← 改前既有缺口
```

- **内建类 definition 仍为空**：`\Exception` / `\DateTime` 有 hover 摘要但跳不了——
  phpsig 只存签名与 doc 摘要，没有可跳转的源位置。要跳到 stub 定义需另立项。
- **`new self()` / `new static()` 不落**：`Resolve` 的 `case h.Member == "" && h.RecvClass != ""`
  （`hover.go:236`）直接 `ResolveTypeName(RecvClass)`，缺 `chainOrigin`（`receiver.go:216-229`）
  里那套 `self`/`static`/`parent` → `enclosingClassInfo` 的特判。属独立缺口，
  修法是让该 case 复用同一段分支。
- **`use` 语句里的类名 hover 不落**：同样两版一致，未在本次范围内。
- 匿名类 `new class {...}` 未处理，行为与改前一致。
- `chainStart` 不识别字符串与 heredoc（改前改后一致）；跨行判据只看顶格是否为 `->`/`?->`/`::`，
  因此理论上"多行字符串里有一行以 `->` 开头"仍会被并入链首。未见真实用例，不额外处理。

