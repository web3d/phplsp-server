# spec：金标落点塌缩让 1-1 贪心打分器把满分答案算成 0.297

- begin_at: 2026-12-18 16:50 CST
- 影响文件：只改 `cmd/phpls-probe/score.go`（+ 新单测），不动 Go 业务码、不动 `testdata/`
- 触发源：T7 金标棒 `a6f12fc16c63b3457` 的 openQuestion 1；主控独立复验时量化确认
  （复验记录 `testdata/agent/results/2026-12-18-round6-precheck/main-verification-t7-budget.md`）

## 1. 缺陷（实测数字，不是推演）

`score.go:63 scoreSet` 对金标行与答案落点做**逐行 1-1 贪心匹配**：一条答案落点被某金标行占用后
（`used[i]=true`）不能再服务其它金标行。于是**当多行金标指向同一个物理落点**时，
即便答案完全正确，recall 也被"唯一落点数 / 金标行数"钉死。

我用打分器自己的路径等价口径（`sameFile` 的目录边界后缀规则 + `tol=2` 行聚簇）扫全部金标：

| 金标 | 行数 | 唯一落点簇 | 落在碰撞簇里的行 | 满分答案的 recall 上限 |
|---|---:|---:|---:|---:|
| T1 / T1.v2 / T1.v3 | 88 / 111 / 113 | 88 / 111 / 113 | 0 | 1.000 |
| T2 | 7 | 7 | 0 | 1.000 |
| T3 | 17 | 16 | 2 | 0.941 |
| T4 | 23 | 23 | 0 | 1.000 |
| T5 | 30 | 30 | 0 | 1.000 |
| T6 | 14 | 13 | 2 | 0.929 |
| **T7** | **74** | **22** | **62** | **0.297** |

T7 的塌缩是轴本身决定的，不是金标做错了：`$this->error(` 一方 PHP 位点实测 **1,417** 处
（我 17:28 用 `grep -rEn --include="*.php"` 现取；含 vendor 的 PHP 文件 1,441，全部文件形态 1,454），
沿继承链就近绑定的**真落点**只有 `Api/Base/BaseController.php:41/59/87/100` 与
`vendor/ThinkPHP/Library/Think/Controller.php:202/215/228` 这几行（top 簇 13/9/8/8/8/6/4 行）。
**"多处调用绑到同一声明"恰恰是本题的正确答案**，而 1-1 匹配把它当成"只答对了一题"。

> 口径更正（17:28 CST，round6-sheet 棒指出后我实测确认）：本行原文写的是"这类位点在全仓有 **1,118** 个"。
> 1,118 不是全仓数，而是 `results/2026-12-18-round6-precheck/README.md` §2 里
> **严格候选 2,550 → ≥2 跳继承链桶中方法名为 `error` 的位点数**。引用它当"全仓规模"是我贴错标签，
> 全仓/一方口径以本节实测 1,417/1,441/1,454 为准。

同时 precision 也失真：一个把 74 个位点逐条列出（同一落点重复 13 次）的答案，
`returned=74` 而 `hit≤22` ⇒ precision ≤ 0.297，**答得越全分数越低**。

⇒ 直接后果：第六轮若按整卷口径用 T7 跑 A/B，**两组都会被这个上限压到 0.3 附近，
差分被测量工具而不是能力决定**。这与 §16.3（stdio 互锁）、§16.11（交卷只留一句绿）
同属"把 harness 绿当成测量绿"这一类前科，必须在开跑第六轮之前修掉。

## 2. 改法：打分前按落点聚簇（金标与答案两侧同规则）

在 `scoreSet` 前加一步规范化，**匹配判据不变**（仍是同文件 + `|Δline| ≤ tol` 的贪心），
只是参与匹配的两侧元素先各自塌缩成簇。两条**注册后修订**见 §5.1（原文保留，不回改）：
金标侧 kind 不参与分簇；答案侧不做 1-1 占用。

```go
// collapse 把同一文件内「行距 ≤tol 的传递闭包」并成一簇。
// 同侧分组键用 normPath(file) 全等（不用 sameFile）：同一侧内部路径写法本就一致，
// 跨侧的相对/绝对差异留给匹配阶段的 sameFile 宽松分支处理。
func collapse(xs []loc, tol int) []locCluster
```

- **簇要带 `[min,max]` 区间，不是"取最小行号当代表"**（原文此处写的是最小行号，实现时纠正）：
  传递并簇 `1,3,5` 后若只留 `1`，答在 `5` 的正确答案会因 `|5-1| > tol` 被判 miss——
  修一个假失分制造另一个。匹配用 `clusterHit`（同文件 + 区间间距 ≤tol，有重叠记 0）。
- **两侧都聚簇**：金标聚簇修 recall 上限，答案聚簇修 precision 的重复惩罚；
  `precision = 有用的答案簇 / 答案簇`（分母不再是行数）。
- **传递闭包**：`1,3,5` 在 `tol=2` 下并为**一簇**（不是两簇）。这是刻意的——
  与匹配规则 `abs(x.Line-g.Line) <= tol` 的贪心行为保持一致：若不做传递闭包，
  答案给 `3` 时金标 `1` 和 `5` 会争用同一条落点，又回到人工塌缩的老问题。
- 新增可观测字段（**只加不改名**，历史 JSON 消费方不破）：
  `goldRows` / `returnedRows`（聚簇前原行数）与 `goldClusters` / `returnedClusters`（聚簇后），
  外加 `collapsed bool` 与 `collapseNote string`（`goldRows != goldClusters` 时为真）。
  `GoldTotal` 继续等于**分母**（聚簇后的金标簇数），使 recall 语义保持"命中簇/总簇"。
- `Valid=false` 的既有红线不动：**金标为空仍判失效**（否则裸组什么都不答也能 recall=1.0）。
  聚簇不允许把非空金标并成空。

## 3. 验收（先注册，跑完不许回改预期）

1. 新单测 `TestCollapseGoldClusters`：金标 3 行（同文件 `10/11/40`，`tol=2`）⇒ `goldClusters=2`；
   答案只给 `10` 和 `40` ⇒ `recall=1.0`（改前会是 0.667）。
2. 新单测 `TestCollapseRepeatedAnswer`：金标 1 行 `20`，答案给 `20/21/22` ⇒ `returnedClusters=1`、
   `precision=1.0`（改前 0.333）。
3. 新单测 `TestCollapseChaining`：金标 `1,3,5` ⇒ 一簇（钉住"传递闭包"这个刻意决定，防被"优化"回两簇）。
4. 新单测 `TestCollapseAcrossDirs`：`module/task/model.php:100` 与 `module/action/model.php:100`
   **不得**并簇；同时金标相对路径 vs 答案绝对路径必须仍能靠 `sameFile` 后缀分支对上（`LoosePaths` 计入）。
5. 空金标仍失效：`TestCollapseEmptyGoldStillInvalid`。
6. `make regress` 两行基线逐字不变：
   `REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216` /
   `WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0`
   （注：本轮 `make regress` 已含 `go test ./...`，probe 侧新测试会在 regress 里跑到——
   正是 `docs/spec-make-regress-full-tree.md` 要的效果）。
7. **历史漂移量化**：用新打分器重算已归档的第三/四/五轮答案（`probe ab -dir …`），
   给出与存档值的差；预期 T3/T6 之外零漂移。数字写进本 spec §5，不静默覆盖旧结果目录。
8. 负控（变异，绕 `go test` 缓存：`go test -c` 后跑编译二进制，逐轮贴 md5）：
   - M1 去掉金标聚簇（只留答案聚簇）⇒ 验收 1 必须红；
   - M2 去掉答案聚簇 ⇒ 验收 2 必须红；
   - M3 聚簇时忽略文件同一性（跨目录并簇）⇒ 验收 4 必须红；
   - 跑完逐字还原并用 md5 证明还原。

## 4. 风险与不做的事

- **历史可比性**：老打分器在 T3/T6 上分别有 0.941/0.929 的上限，即已存档的 recall 可能被压低
  ≤0.06；但第三/四/五轮的差分结论是"两组答案逐字相同"（Δrecall=0.00pp），
  那是**答题内容**问题，不是本缺陷造成，修完也不会翻案。本 spec 只做 §3.7 的漂移登记，
  不重跑任何 A/B 会话。
- 不做：不在打分器里做"按位点拆题"的出题逻辑（那是 `testdata/agent` 的出题侧，另立）；
  不改 `sameFile` 的宽松后缀规则（它有 `LoosePaths` 记账，另议）；
  不动 `tol` 默认值；不改 `probe score` 的 CLI 形态。
- 聚簇会让"金标里同落点的多行"失去逐位点归因能力（答对了不知道是哪个位点）。
  这是**有意取舍**：整卷口径本来就不做位点归因；要归因就按 §4「不做」那条走逐题切片。

## 5. 执行记录（2026-12-18 17:10 CST 回填）

改后 `cmd/phpls-probe/score.go` md5 = `4c510c2db9699495e5f7606b54501630`；
HEAD 版 = `db26eafc65fd0e0648a11b79d1024ca3`。对照二进制用 `git worktree --detach HEAD`
干净检出各自 build（`probe-head` / `probe-work`），**不靠 stash、不靠工作树来回改**。

### 5.1 注册后的两条反转（原 §2/§3 文本保留，不回改）

**反转 A：kind 不参与分簇，也不参与匹配。**
注册时我认为"同一落点、行距 ≤tol、kind 不同"是两条独立主张（definition 与 read 该分开算），
并写了 `TestCollapseKeepsKindsApart`。实测相反：答案格式只有 `file+line`，**表达不出 kind**，
分开算 ⇒ 一条答案落点同时白拿两条金标命中（当时直接 panic 在 `Missing` 为空上）。
T1 金标里这种跨 kind 同落点有 5 对。改为 kind-blind 并簇，`Kind` 降级为只作报告；
测试换成 `TestCollapseMergesAcrossKinds`（钉"必须并簇"，防被反向"优化"回去）。

**反转 B：答案侧不做 1-1 占用。**
注册时写的是"仍是 1-1 贪心"。开发中给 T1 重算时每条答案被首个金标"占用"后不再服务其它金标 ⇒
**每轮凭空少 4 命中**。机制：相邻答案行在 tol=2 下并成一簇后，一个宽簇
（如答案 `100,101`）对金标 `99` 与 `102` 各只差 1 ⇒ 本就该算两条命中。
最终实现去掉答案侧占用，`precision = 有用的答案簇 / 答案簇`。
- 证据强度要说清：单测 `TestCollapseAnswerClusterServesSeveralGolds` 钉住这条；
  把占用规则加回去的变异二进制（`probe-mutexcl`，md5 前 12 位 `d640d2771f14`）**只**让这一条转红；
  但**存档答案面上看不出差异**——T5/T6/T7 用 `probe-mutexcl` 与最终版逐轮命中数完全相同
  （T5 29/29/29、T6 bare 13/12/13、bridged 13/13/13），因为它们的落点簇彼此相距 >2tol。
  当年观测到损失的 T1 原始答案文件**未存档**（只剩 `ab_*.json` 汇总，无落点），
  所以"少 4 命中"这个数值**不可复现**，只作为机制发现过程登记，不作为结论引用。

### 5.2 验收结果（§3.1–3.8 逐条）

| 条目 | 结果 |
|---|---|
| 3.1 `TestCollapseGoldClusters` | ✅ rows 3 / clusters 2 / hit 2 / recall 1.0 |
| 3.2 `TestCollapseRepeatedAnswer` | ✅ rows 3 / clusters 1 / precision 1.0 / extra 空 |
| 3.3 `TestCollapseChaining` | ✅ `1,3,5` 一簇；答在簇尾 5 记命中 |
| 3.4 `TestCollapseAcrossDirs` | ✅ 不同目录不并簇；相对 vs 绝对仍对上且 `LoosePaths=1` |
| 3.5 空金标仍失效 | ✅ 另加 `TestCollapseDropsMalformed`（空文件/非正行号不入簇） |
| 3.6 `make regress` 两行基线 | ✅ rc=0 逐字不变，见 §5.4 |
| 3.7 历史漂移 | ⚠️ 只能重算存档有落点的 T5/T6，见 §5.3；T1/T3/T4 无存档答案，**做不到** |
| 3.8 负控 M1/M2/M3 | ✅ 见 §5.5 |
| （新增）`TestCollapseMergesAcrossKinds` | ✅ 反转 A 的钉 |

### 5.3 漂移登记（`probe ab` 双二进制，口径逐字沿用当时 README）

| 题/组 | 改前 (gold, hits, rMed/rMin) | 改后 (gold, hits, rMed/rMin) | Δ |
|---|---|---|---|
| T5 bare | 29, [29,29,29], 1.0/1.0 | 29, [29,29,29], 1.0/1.0 | **0** |
| T5 bridged | 29, [29,29,29], 1.0/1.0 | 29, [29,29,29], 1.0/1.0 | **0** |
| T6 bare | 14, [14,13,14], 1.0/0.9286 | 13, [13,12,13], 1.0/0.9231 | 金标 14→13 簇；med 不变，min −0.0055 |
| T6 bridged | 14, [14,14,14], 1.0/1.0 | 13, [13,13,13], 1.0/1.0 | 满分仍满分 |

- 校准：用 `probe-head` 重跑 T6 得到的 `recallMed/precisionMed` 与存档 `ab_T6.json` 逐字相同
  ⇒ HEAD 确为当年打分器，比的是同一基线。
- 交叉校验通过 ⇒ 第五轮"两组 Δrecall=0.00pp"的**无效测量**判定不因本修复翻案。

### 5.4 双 harness 基线

`make regress` rc=0：
`REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216` /
`WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0`，
`phpls-server selftest ok`（日志 `~/tmp/collapse/regress2.log`）。
probe 侧新测试确实被 regress 里的 `go test ./...` 跑到（`docs/spec-make-regress-full-tree.md` 的效果）。

### 5.5 负控（编译测试二进制跑，绕 `go test` 缓存）

| 变异 | 二进制 md5(12) | 转红用例 |
|---|---|---|
| 原始 | `ada3f8425082` | 无（PASS） |
| M1 去掉金标聚簇 | `e65264c1ec49` | `TestCollapseGoldClusters` / `TestCollapseChaining` / `TestCollapseMergesAcrossKinds` |
| M2 去掉答案聚簇 | `bfa966ac34af` | `TestCollapseRepeatedAnswer` / `TestCollapseAnswerClusterServesSeveralGolds` |
| M3 跨目录并簇 | `151888311819` | `TestCollapseAcrossDirs` |
| M4（补）答案侧恢复 1-1 占用 | `d640d2771f14` | 仅 `TestCollapseAnswerClusterServesSeveralGolds` |

还原证明：`md5sum -c ~/tmp/collapse/score.keep.md5` → `cmd/phpls-probe/score.go: OK`
（钉值 `4c510c2db9699495e5f7606b54501630`，与 §5 开头同值）。

### 5.6 T7 端到端演示（本缺陷的核心证据，双二进制重跑）

| 答案 | 改前 | 改后 |
|---|---|---|
| 22 个唯一落点（精简的正确答案） | gold=74 hit=22 **recall=0.2973** prec=1 | gold=22 hit=22 **recall=1.0** prec=1 |
| 74 行逐位点（同落点重复 13 次） | gold=74 hit=74 **recall=1.0** prec=1 | gold=22 hit=22 **recall=1.0** prec=1 |

⇒ 改前"答得准而精简"=0.297、"把重复写满"=满分。第六轮禁用整卷 T7 跑 A/B 之前，此缺陷必须先修。
配套复验记录：`testdata/agent/results/2026-12-18-round6-precheck/main-verification-t7-budget.md`。

## 6. 第六轮的出题约束（由本缺陷直接推出）

- 金标每个落点簇**至多 1 行**：`collapse` 已能兜住重复，但出题侧留重复会让 §5.6 那类
  "答案侧靠 padding 抬分"的诱惑重新出现。
- 混合上限：`BaseController` 家族落点不超过整卷 1/3。实测分布（我 17:28 用自己的塌缩脚本重算）：
  狭义两文件（`Api/Base/BaseController.php` + `vendor/ThinkPHP/Library/Think/Controller.php`）
  = **22 簇里的 7 簇 / 56 行（75.7%）**；把 `Admin/Base/Controller.php` 也算进来是 **12 簇 / 61 行**。
  原文"8 簇同源"是凭 top 簇尺寸（13/9/8/8/8/6/4 里有三个 8）口算的，非实测，作废。
  出题侧按**广义 12 簇**这个更严的口径执行。
- 只走闭集出口（`definition` / `$/phpls/members` / `$/phpls/table`）；裸 `references` 千行量级
  已实测无判别力（复验记录 §2.4）。

