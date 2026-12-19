# spec：备选卷（C01 `lists` / C04 `ok` hard 簇）预制片 + 可分性自证

- begin_at: 2026-12-18 17:36 CST（`date` 现取）
- 触发：`docs/spec-round6-wiring.md` §4.4 闸门 7 判负时（裸组 recall 与 precision 都 >0.7）
  ⇒ 当前 T7-sheet12 这条轴饱和，须按 `results/2026-12-18-round6-sheet/discriminability.md` §5 换备选簇。
  本片**预先**把备选卷做出来并自证更难，使闸门 7 判负后能立刻重跑闸门而不再排一轮。
- 产出目录（唯一可写区）：`testdata/agent/results/2026-12-18-round6-reserve/`
  临时工作区：`~/tmp/r6res/`（**禁写 `/tmp`**：tmpfs 按用户配额 25,461MB，
  今天 probe 缓存曾堆 234 目录/15.3GB 打满配额，导致所有 shell 包装器静默丢写）
- **不动**：`testdata/agent/golden/**`、`tasks.json`、`AB-PROTOCOL.md`、roadmap、`cases.json`、
  任何 Go 业务码、任何打分器；不 commit、不 push。
- 语料：`/example/corpora/legacy-cms`（专有、**只读**；引用原文最小化，别在报告里大段贴码）

## 1. 选材

从 round6-sheet 的备选清单取 hard 侧证据最强的两簇，扩成 **12 题** 卷（题数与 sheet12 对齐，便于替换）：

- **C01 `lists`**：全仓 15 个同名声明，含壳类陷阱 `admin/Controller/ThinkController.php:24`
  一类「短名对上但继承链不通」的候选。
- **C04 `ok`**：5 个声明，含同签名孪生 `admin/Base/LayuiController.php:14`。
- 剩余名额从 §5 备选（C09/C10/C15/C20 Admin Base 家族、C16 `ajaxReturn`）补，
  但**受家族预算约束**（见 §2.3）。

## 2. Registered 验收（跑完不许回改预期）

### 2.1 金标纯原文取证

- 每条金标行必须由**直接读语料**得出：落点 = 沿位点宿主类命名空间感知的 `extends` 链
  自下而上第一个声明该方法的那一行；位点宿主类自身**不声明**该方法（要逐条 grep 复核）。
- 金标**不得来自桥输出**（`probe` 的任何子命令都不许参与出题，只允许参与 §2.5 的打分复算）。
- 产出 `gold-reserve.json`，schema 与 `golden/T7-sheet12.json` 逐字段一致。

### 2.2 与既有卷不重复

- 备选卷的 12 个落点键（`file:line`）与 `golden/T7-sheet12.json` 的落点键**交集为 0**
  （重复行等于把已验证过的题再考一遍，判别力为零）。
- 同簇约束：每个落点簇 ≤1 行金标（塌缩口径：同文件、行距 ≤2 的传递闭包）。

### 2.3 混合预算

- 广义 BaseController 家族（`Api/Base/BaseController.php`、`vendor/ThinkPHP/Library/Think/Controller.php`、
  `Admin/Base/Controller.php`）落点 ≤ 整卷 **1/3**；`Admin/Base/*` 一并计入这条预算。
- 单个落点文件的行数 ≤ 1/3。

### 2.4 题面零泄漏

- 提示词可见区（题目 + 判定口径，不含答案附录）里：落点相对路径、`basename:line`、落点行号
  **0 命中**；口径段里不得出现任何一题的落点示例（第五轮 `M('Order')->query` 那次教训）。
- 陷阱只写进金标 `excluded`，不出现在题面。

### 2.5 可分性自证（本片的核心交付，不是附赠）

用磁盘上的本轮二进制 `probe score`（`~/tmp/ab6/phpls-probe-r6`，
md5 `74cda1da3de79c6609ffe637d62f4f40`）跑三档**合成答案**，报出每档
`goldRows/goldClusters/hit/recall/precision`：

1. **正确键答**（逐位点按金标答）⇒ 期望 `recall=1.0 precision=1.0`。
2. **「像裸组那样猜」基线**：对每题方法短名 `grep -rn "function <名>"`，
   取一个只看 grep 输出、不做继承链推演的答题者最可能选的那条（如同文件优先、
   路径最短优先、首个命中优先——把选择规则写进报告，可复算）。
   ⇒ **判据：`recall ≤ 0.7`**。这条不达标就说明该簇对裸组仍偏易，须换簇并在报告里点名。
3. **摊平基线**：同短名跨题共用一个落点 ⇒ 期望低于键答（钉住「不许摊平」确有代价）。

### 2.6 负控与还原

- §2.5 的判据要用**变异**证伪一次：把基线 2 的选择规则改成"按继承链正确答"⇒ recall 必须跳到 1.0，
  否则说明合成答案与金标同源于人工，基线 2 不是独立构造。
- 报告里逐条给出：12 题的位点行原文、落点行原文行号、以及"宿主类自身不声明该方法"的 grep 证据。

## 3. 交卷

`results/2026-12-18-round6-reserve/` 下：`gold-reserve.json`、`questions.md`（可直接进
`gen-prompt.py` 的题面+口径段）、`reservespec.json`（`answer_shape` 用 sheet12 同款，
**值本身不要再带「每项形如」前缀**——`ANSWER_RULES` 模板已有该词，重复会渲染成
「每项形如 每项形如」）、`score-out.txt`（§2.5 三档原始输出）、
`baseline-rule.md`（基线 2 选择规则的可复算描述）、`slice-report.md`（结论 + 未决项）。

报告抬头写 `date` 现取的 begin_at。前棒（含本片之前任何棒）的自述**不作为结论引用**，
所有断言给可复算证据。
