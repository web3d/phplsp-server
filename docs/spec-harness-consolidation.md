# spec: 测量 harness 接线整合——scan 用例并档、typeDefinition SCAN 例、warm 一致性、WIRE 跳过码

- 日期：2026-12-19
- 前置：`docs/spec-scan-mode-cases.md`（§5 登记的两笔欠账：noOpen 路由接进主循环、
  typeDefinition 未建 SCAN 例）、`docs/spec-wire-skipped-accounting.md`（skipped 账目化）
- 写边界：`testdata/cases.json`（并档）、`testdata/scan-cases.json`（删除）、
  `internal/lsp/{regress,wire_regress,scan_regress}_test.go`、`internal/lsp/scan_warm_test.go`（新）、
  `testdata/fixtures/scan/tdneg.php`（新）、本 docs。**未碰** receiver.go / AB-PROTOCOL.md /
  spec-agent-comprehension-roadmap.md / Makefile / probe。生产代码仅加一个纯观测布尔位（§6.3）。

## 1. 结论速览

`make regress` 四行账目（改动前 → 改动后）：

| 流 | 改前 | 改后 |
|---|---|---|
| REGRESSION（内部，已打开态） | pass=215 fail=0 xfail=1 total=216 | **逐字不变** |
| WIRE（线，已打开态） | pass=212 asserted=213 totalCases=216 skipped=3 | 前九键不变；尾部 +`scanRouted=11 skipCodes=noWireMethod*3` |
| SCAN REGRESSION / SCAN WIRE | pass=7/7 | pass=11/11（+4，见 §4 对账） |
| selftest | ok | ok |

## 2. 文件合并、流不合并：字段语义与分流

### 2.1 唯一用例源

`testdata/scan-cases.json` 已删除，7 条原例逐字节迁入 `testdata/cases.json` 尾部
（217–223 位）。**分流字段就是既有的 `noOpen`**（spec-scan-mode-cases §2.2 预留的语义，
本片把它接进主循环）：

- `"noOpen": true` → 该例只属于 SCAN 流（靶文件必须处于扫描态 `d.f==nil && !open`）；
- 无 `noOpen`（或 false）→ 属于主 216 流（fixtureServer 全量 didOpen 的已打开态）。

不新增 `phase`/`mode` 键的理由：哨兵（scan server 逐 doc 的 `f==nil&&!open` 自证）已经
把"扫描态"钉死为可断言事实，再加一个自由字符串键只会造出 `mode:"scan"` 但没写 `noOpen`
的口径分裂面。`noOpen` 是布尔承诺——"该靶文件在本流会话里从未被打开"——与断言口径一一对应。

### 2.2 三条读取路径（谁读哪些例）

| 读取方 | 代码位置 | 过滤 | total 口径 |
|---|---|---|---|
| REGRESSION（内部主流） | `regress_test.go:147-151` | `boolOf(c.NoOpen)` → `scanRouted++` 后 continue | `total = len(cases)−scanRouted`，恒 216 |
| WIRE（线主流） | `wire_regress_test.go:46-58` | 同上，先物化成 `wireCases` 再进请求循环 | `totalCases = len(wireCases)`，恒 216 |
| SCAN（内部+线） | `scan_regress_test.go:52`（loadScanCases） | 只取 `noOpen==true` | 恒 11 |

分流**不是静默跳过**：主流各自把路由数入账可见
（`REGRESSION routing: noOpen=11` 行、WIRE 汇总行尾 `scanRouted=11`）。

### 2.3 并档闭合哨兵

`TestCasesFilePartition`（`scan_regress_test.go:78`）：全文件 id 唯一、主流域=216、
SCAN 域=11、两域并集=全文件。总数漂移先在这里显形，不会混进 pass/fail 靠人眼对。
注意它不带 `REGRESSION|WIRE:` 前缀，不进 Makefile grep 的显示行——它的失效模式是
测试判红（`make regress` rc≠0），不是少打一行。

## 3. 为什么 216 必须原样（不可混流的硬约束）

扫描态例若在已打开态跑，测量对象就变了：PANIC-FINDING 崩溃族只在 `d.f==nil` 触发
（spec-scan-mode-cases §1），fixtureServer 全量 `OpenDocument` ⇒ 这些例在主流恒绿，
等于把哨兵换成永真式；反向把主流例塞进 scan server 则会让依赖 AST 的位点直接行为漂移。
所以合并只做在**文件层**，两条流各自的账本一个键都没挪。

## 4. typeDefinition SCAN 用例（新增 4 例，含负控）

取证方式：临时 scratch 测试打印各候选位点在扫描态的实际落点，用完即删。

| id（cases.json 行） | 靶 | 预期 | 钉住什么 |
|---|---|---|---|
| `scan-td-newclass`（:3347） | `factory.php` `$loader = new FixtureLoader()` 光标 `loader` | 落 `class FixtureLoader`（factory.php） | 类名来源＝构造位点的类名字面量（镜像主流 `typedef-new-local`） |
| `scan-td-prop-var`（:3362） | `fixture_kernel()->bridge` 光标 `bridge` | 落 `class FixtureBridge` | 属性：@var 注解类型 → 目标类 |
| `scan-td-method-return`（:3377） | `$this->kernel()->classs(...)` 光标 `kernel` | 落 `class FixtureLoader` | 方法：@return 类型 → 目标类 |
| `scan-td-ghost-absent`（:3392） | `scan/tdneg.php` `$this->tdGhostProp`（@var TdGhostUndefined，全仓无定义） | `absent:true`（空手而归） | 负控：无定义类型不得瞎猜落点（退化跳属性声明/宿主类都算红） |

对账：SCAN total 7 → 11（+3 正例 +1 负控）；REGRESSION/WIRE total 恒 216；
WIRE asserted 恒 213（4 新例全走 noOpen 分流，不进 216 账）。

**取证登记的边界（写死在这里，防止将来误读）**：
- 光标直接打在**类名 token 本身**（如 `new FixtureLoader` 的 `FixtureLoader`、
  `extends ScanThisBase`）在扫描态实测 **0 落点**——`typeDefinitionLocs`
  （`harness_api.go:99`）只消费 `Result.Type`，类名位点该字段恒空。这是**服务端能力缺口、
  非扫描态专属**（同一函数在已打开态同形），本片不修语义，故"类名"例取"类型来自类名
  字面量的构造位点"口径。要钉"类名 token → 类自身"需先改 `typeDefinitionLocs`，已登记 §7。
- typed-param 位点（主流 `typedef-typed-param` 的镜像）在扫描态实测 0 落点
  （参数声明类型解析依赖 `d.f`），故未采用为 SCAN 正例——同样登记 §7，不留假绿断言。

## 5. WIRE identity sentinel：跳过必须落码

`wire_regress_test.go`：

- 原因码唯一出处 `wireSkipCode()`（:198），码表：

  | 码 | 触发条件 | 基线命中 |
  |---|---|---|
  | `noWireMethod` | `wireMethod()` 无该 request 的线方法（semanticTokens / documentHighlight） | semtok-hovervars-vocab、semtok-factory-qual、hi-var-readwrite 共 3 例 |

  （本片实跑后 skipped 三个例的码全部是 `noWireMethod`——即"token 流线面只回
  delta/range，无法还原词标签"那批既有结构性豁免，**没有新增或放宽任何跳过**。）
- 逐例显式输出：每条跳打在 `WIRE: skip id=… request=… skipped=<码>` 行（:99 调用点），
  天然过 Makefile 的 `WIRE:` grep；
- 汇总行尾部追加 `skipCodes=noWireMethod*3`（:182），前九键名与顺序逐字不变；
- 双哨兵：①`wireSkipCode` 返回空码 → 记 fail（"跳过无原因码＝silence forbidden"）；
  ②`skipped != len(skippedDetail)` → 记 fail（计数与带码明细必须一一对应）。
  以后任何人加跳过分支，不落码就红、漏明细也红。
- SCAN WIRE 侧同构落了双哨兵（`scan_regress_test.go` 用例循环与账目段），当前 0 跳过。

## 6. warm-cache 扫描路径钉死（scan_warm_test.go）

### 6.1 "同一请求"的定义

同一 LSP 方法（wireMethod 映射后）、同一靶 URI、同一字节位点（cursorOffset 锚定后经
positions.NewMapper 换算出的 line/character）、同一 params 构造（wireParams）——仅
**进程会话与磁盘缓存温度**不同。

### 6.2 判据与哨兵

`TestScanWarmCacheConsistency`：同一 `PHPLS_USERDIR` 连开两次真实线会话（零 didOpen）：

1. 冷会话：`s.warmScan` 必须 false，且 `index.json`+`manifest.json` 已落盘；
2. 热会话：`s.warmScan` 必须 true（**温度自证**：两次都冷＝什么都没测，直接 Fatalf）；
3. 对账：11 条 SCAN 用例的归一化结果指纹（count/text/basenames/lines/labels，全字段保序）
   热必须与冷逐项相等——丢项、串项、顺序漂移都会翻红；
4. 扫描态自证（两轮都要）：warm 分支重建的 doc 仍须 `!open && f==nil`。

负控实跑（一次性 scratch，未留档代码）：冷跑后把缓存 `index.json` 写成坏 JSON，
热会话按 fail-safe 回退冷扫，温度自证哨兵如期判红（`[warm] 缓存温度自证失败`）——
证明该哨兵是活的，不是永真式。

### 6.3 生产代码触点（如实申报）

`server.go:47` 加字段 `warmScan bool`、`scan.go:49` 一行赋值 `s.warmScan = warm`。
纯观测位，不参与任何行为分支；除此之外未动生产代码。

## 7. 我没能证明什么 / 未了欠账

1. **类名 token 直指位点与 typed-param 位点在扫描态均 0 落点**（§4），本片只登记不修；
   "typeDefinition 完整覆盖类名/属性/方法三种游标语义"未达成，达成的是"三类**类型来源**"。
2. warm 一致性只钉了 fixtures 语料（含 scan/ 子目录），**未**在真实大仓（corpus-a/zentao）
   跑冷热对账——那需要 agent 侧会话，成本不在本片。
3. `SCAN WARM WIRE` 的指纹对比以"同一进程先后两个 Server 实例"为形；跨**真进程**
   （server 重启）的等价性由 cache_test.go 的合成语料用例间接背书，线层真进程面没钉。
4. evict 模式（`PHPLS_EVICT_SCAN_SRC`）的 warm 路径未进冷热对账——warm+evict 组合下
   doc 无 src，本流断言面会整体变形，另立切片。
5. WIRE 码表目前只有一个码；"跳过程序性膨胀"（将来有人图省事把新例直接标跳）只有
   双哨兵兜底，没有"skipped 上升需审批"的流程闸。
6. 并发棒（receiver.go prop 收窄）若后续改动让主流回归变红，属其责任面；
   本片交卷时点（2026-12-19，make regress 全绿）与之无冲突记录。

## 8. 复跑口径

```
cd ~/Go/phpls-go && export PATH=$HOME/.local/go/bin:$PATH \
  && export TMPDIR=~/tmp/r7scan GOTMPDIR=~/tmp/r7scan && make regress
```

（禁写 /tmp：本机 tmpfs 配额会被写满并静默丢写。测试内所有 TempDir/PHPLS_USERDIR 均落在 TMPDIR 下。）
