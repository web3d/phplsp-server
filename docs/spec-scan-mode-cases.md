# spec: 扫描态（scan-state）回归用例的可表达性——harness 第三流（SCAN）

- 日期：2026-12-19
- 前置取证：`testdata/agent/results/2026-12-18-round6-precheck/PANIC-FINDING.md`、
  `docs/spec-hover-nil-ast.md`（`enclosingClassInfo` 的 `f==nil` 收口修复）
- 写边界：仅 `internal/lsp/**`（不含 `typed_refs.go`）、`testdata/scan-cases.json`（新）、
  `testdata/fixtures/scan/`（新 fixture 目录）、本 docs 文件。**不碰** `testdata/cases.json`、
  `Makefile`、`cmd/phpls-probe/**`、`internal/semantic/**`、`internal/index/**`、`testdata/agent/**`。
  负控对 `internal/semantic/hover.go` 的改动只允许"改前 md5 登记 → 突变 → 立即还原 → md5 复核"，
  验证一律走突变期间编译出的独立测试二进制，源文件不留痕。

## 1. 问题（结构性盲区，非某条用例的缺失）

扫描态文档（从未 `didOpen`）只保留 `FileIndex + src`，`d.f == nil`（`server.go:333 loadLight`）。
P0 崩溃族就住在这条路径上（hover/definition/typeDefinition/completion/signatureHelp 五入口
共用 `enclosingClassInfo` 收口）。单测已在 `internal/semantic/` 钉住修复，但**两套回归 harness
在结构上无法表达扫描态**：

- `internal/lsp/regress_test.go:73-86` `fixtureServer()` 对每个 fixture 调 `s.OpenDocument(...)`
  （＝`loadFull`，`d.f != nil`）；
- `internal/lsp/wire_regress_test.go:44-60` 线 harness 对**全部** fixture 发
  `initialize + textDocument/didOpen`。

⇒ `testdata/cases.json` 的 216 例全部跑在**已打开**文档上。任何"文档必须保持未打开"才能触发的
回归（本崩溃族即此类）对 `make regress` 永久不可见。下次再出现半截护栏（只修打开态、漏扫描态），
216 流依然是绿的。这就是"内部绿≠线上绿"事故的镜像：**两层的开档口径一致地错了**。

## 2. 设计：第三流（SCAN），双 harness 各一条，独立计数

### 2.1 方案取舍

**(a) 从 didOpen 集合里剔除某 fixture**（单一 server 会话内混合开/关）——否：
216 例里有跨文件用例依赖"全部 fixture 已索引"，剔除动作对哪些例可见不可静态判定；
且 `publishDiagnostics` 帧序、`didOpen` 通知账目都会被扰动，基线两行的字节稳定无从保证。

**(b) 第二会话（选定）**：扫描态用例整体走**独立会话**——
- 内部层：新建 scan server，对每个 fixture 调 `loadLight`（＝生产扫描的同一条轻载路径，
  `d.f==nil, d.open==false`），只跑 `testdata/scan-cases.json`；
- 线层：`initialize(rootUri=fixtures 绝对路径) + initialized`（真实触发 `scanWorkspace` 冷扫）
  + 请求帧，**全程零 didOpen**。
两条流各自打一条 `SCAN` 汇总行，**不进 216 账目**。

选 (b) 的硬理由：基线两行 `REGRESSION: pass=215 …` / `WIRE: pass=212 …` 被大量文档逐字引用，
约束就是"216 计数不许动"；把扫描态混进主循环（无论加路由还是加计数键）都让主循环代码路径
重新可变。独立会话让主 harness 两个测试函数**一行不改**（仅在 `cCase` 结构体上加字段），
基线字节稳定性由"未触碰"而非"小心翼翼"保证。

### 2.2 用例声明字段

`cCase` 新增 `NoOpen *bool \`json:"noOpen"\``：该用例的靶文件必须处于扫描态。语义约定：
- `testdata/scan-cases.json` 里**每条**用例必须显式 `"noOpen": true`，缺失即 harness 判红
  （测量工具哨兵，防止将来合并进 cases.json 后用例被两套语义不同的流悄悄共用）；
- `testdata/cases.json`（主控持有，本切片不写）今天没有 noOpen 例；若将来合并，主循环
  **不会**消费该字段——合并时需另立切片把路由接进主循环，本 spec §5 已登记该欠账。

### 2.3 fixture 面隔离

新 fixture 放 `testdata/fixtures/scan/`（子目录），主 harness 的 `fixtureFiles()`
（只 glob 顶层 + `vendor/`）**看不见它** ⇒ 216 流的 fixture 集、workspace 内容、
`$/phpls/table` 类全局汇总断言零扰动。SCAN 两套 harness 的可见集＝顶层 ∪ vendor ∪ scan/，
线层由 `scanWorkspace` WalkDir 自然覆盖（walk 递归、`scan` 不在 ignoreDirs）。

### 2.4 扫描态自证哨兵（防 harness 自身腐化）

"scan harness"这个名称不构成扫描态证明；证明必须是断言：
- 内部层：建会话后遍历 `s.docs`，任一 `d.f != nil || d.open` ⇒ `t.Fatalf`（会话没进扫描态）；
- 线层：`Serve` 结束后逐用例 URI 检查 `s.docs[uri]` 存在且 `!open && f==nil`，
  否则 `t.Fatalf`（rootUri/initialized 没接通或路径口径不一致时，用例会在"无此文档→合法空响应"
  上假绿——onHover 对 `d==nil` 直接返回 null，这是必须堵死的假绿面）。
- 线层 `PHPLS_USERDIR=t.TempDir()` 钉死冷扫（杜绝 warm cache 跳 Parse 的口径漂移），
  并避免测试往用户缓存目录写产物。

## 3. 用例集（7 条，`testdata/scan-cases.json`）

崩溃族复现（锚位复用已打开态 216 流的既有锚式，镜像 `thisannot-*` 三例）：

| id | request | 靶 | 钉住什么 |
|---|---|---|---|
| `scan-this-hover-inherited` | hover | `scan/scanthis.php` `$this->scanThisProbe` | 扫描态跨类继承成员 hover 非空＋docblock 摘要；M2 型退化（有树不借）必红 |
| `scan-this-def-inherited` | definition | 同上 | Decl 落 `function scanThisProbe` 行（基类声明在**本文件**、类不同——Merge 祖先链在 `f==nil` 下不退化） |
| `scan-this-completion-ancestor` | completion | `$this->` 之后 | label 含祖先方法 `scanThisProbe`（completion 的 `s.enclosingClass` 对 `d.f==nil` 返回 nil 后由 semantic 借树兜住——正是收口路径） |
| `scan-this-sighelp-args` | signatureHelp | 实参列表内 | label 含 `scanThisProbe(`（PANIC-FINDING 更正段：signatureHelp 游标移进括号同样中） |
| `scan-hookthis-hover` | hover | `hookthis.php` `$this->probeField` | classless `@var TYPE $this` 注解兜底通路在扫描态与打开态同答（镜像 `thisannot-hover-field`） |
| `scan-hookthis-def` | definition | `hookthis.php` `$this->probeMethod` | 扫描态定义跨文件落 `thisannot.php`（镜像 `thisannot-def-method`） |
| `scan-hookthis-completion` | completion | `hookthis.php` `->` 后 | labels `probeField`/`probeMethod`（镜像 `thisannot-completion`） |

镜像 `thisannot-*` 的用意：**打开态与扫描态钉同一批断言字面量**，"扫描态==打开态"
（spec-hover-nil-ast §3 答案质量口径）在回归面成立，而不只在单测面成立。

## 4. 验收判据（先注册，后实施）

- **A1 基线不动**（逐字，Makefile grep 口径）：
  `REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216`
  `WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0`
- **A2 第三行**（前缀含 `REGRESSION`/`WIRE` 以便经 Makefile 既有 grep 直通显示，`SCAN` 前缀防撞）：
  - 内部层：`SCAN REGRESSION: pass=7 fail=0 todo=0 total=7`
  - 线层：`SCAN WIRE: pass=7 fail=0 asserted=7 totalCases=7 skipped=0 notLocated=0`
  账目恒等式与其它两套同构：asserted+skipped+notLocated==totalCases，差额入 fail。
- **A3 哨兵生效**：§2.4 三条哨兵为真（scan server 全部 doc `f==nil&&!open`；线层逐 URI 复核；
  USERDIR 隔离生效——二次运行仍走冷扫）。
- **A4 全仓门**：`make regress` rc=0（build/vet/test 前置全绿）；`gofmt -l internal/lsp` 空。
- **A5 负控（突变必须翻红且基线必须不翻）**，全部在 `internal/semantic/hover.go` 上操作，
  改前 `md5sum` 登记、编译出突变二进制后立即还原并 `md5sum -c` 复核，判定用
  `go test -c` 产出的独立二进制跑（绕开缓存，逐二进制 md5(12) 留档）：
  - **M1（pre-fix 复原）**：删 `f==nil` 借树块＋去 `if f != nil` 包裹 ⇒ 裸 `f.Decls`。
    预期：`TestScanRegressionCases` 与 `TestScanRegressionOverWire` **panic 红**（进程级死亡即红）；
    `TestRegressionCases`/`TestRegressionOverWire` 216 两行绿且逐字不变。
  - **M2（借树死枝）**：`parser.Parse(src)` → `parser.Parse(nil)`（借树恒失败，退化为
    spec-hover-nil-ast §2(a) 的"有树不解析"）。预期：`scan-this-*` 4 例红（hover/def/completion
    空、sighelp 落 `(…)` 兜底则看 label 口径——若 label 断言仍绿则该例登记为"测不到"）；
    `scan-hookthis-*` 3 例**保持绿**（注解兜底本就不需要树）——如实登记为 M2 的判别边界。
  - 任何"撤护栏仍绿"的断言按等价突变登记，不粉饰。

## 5. 不做的事（登记）

- 不把 noOpen 路由接进主循环（合并 scan-cases.json → cases.json 时另立切片）；
- 不动 cases.json / Makefile / probe / semantic / index（本切片全部证据在 lsp harness 面）；
- 不给 signatureHelp 加新入口能力——它只吃既有 `wireMethod` 通道；
- 不处理 warm-cache 态扫描（`loadCache` 命中路径的 docState 构造与 `loadLight` 同口径，
  哨兵 A3 只钉冷扫；warm 面差异归 spec-scan-src-eviction 管辖）。

## 6. 实施后校准

（实施后回填；与 §4 已注册判据的偏离只记录不改判据。）

- 建树时点：本切片开工时工作树 `internal/semantic/receiver.go` 处于并发 agent 的半成品态
  （build 失败），A1/A2/A5 的跑数在树恢复可编译后执行；实测开工树基线两行与 §4 注册值逐字一致，
  无参照系漂移。
- **锚点修正（唯一用例面偏差）**：§3 表中 `scan-this-sighelp-args` 原设计 `cursor: "dollar"`，
  实测 `cursorOffset` 的 dollar 语义是"从锚点**往左**找最近的 `$`"——锚在 `$in` 上时游标被搬到了
  `$this` 的 `$`，`callNameBefore` 左侧不是 `(` ⇒ 恒空。已改为默认 cursor（直接置于锚点即 `$in`
  的 `$`，左邻恰是 `(`）。属 harness 既有语义的正确使用，不改 `cursorOffset` 本体。
- **A1/A2 实测（还原后终局）**：`make regress` rc=0；
  `SCAN REGRESSION: pass=7 fail=0 todo=0 total=7`、
  `SCAN WIRE: pass=7 fail=0 asserted=7 totalCases=7 skipped=0 notLocated=0` 经 Makefile 既有
  grep（`REGRESSION|WIRE:`）直通显示，基线两行逐字未动。
- **A5 负控结论**（突变均只动 `hover.go`，编译期在场、运行期已还原，`md5sum -c` 全 OK）：
  - M1（裸 `f.Decls` 复原，二进制 md5(12) `82391d74e495`）：两套 SCAN 流 **SIGSEGV panic 红**
    （addr=0x28，与 PANIC-FINDING 同形）；216 两行在 M1 下**逐字绿**——这正是本流存在的证明：
    崩溃族整族撤除后旧 harness 依然全绿。
  - M2（借树死枝，二进制 md5(12) `4a26439428f4`）：内部与线层各自 `pass=3 fail=4`，
    红的恰是 `scan-this-*` 4 例（hover/def/completion 空、sighelp 落 `(…)` 兜底）；
    `scan-hookthis-*` 3 例保持绿——**这是设计内的判别边界而非等价突变漏网**：注解兜底通路
    本就不需要借树，spec-hover-nil-ast §2(a) 的降级形态对 classless 注解文件无差异。
    若未来兜底通路本身要防回归，需另立带"注解+无树"专属哨兵的用例，登记为欠账。
- §5 欠账不变；新增：typeDefinition 入口未建 SCAN 例（崩溃族五入口已覆盖 4 个，第 5 个
  与 hover 共用同一收口且断言面等价，按成本取舍暂不建，见 §3 注）。
