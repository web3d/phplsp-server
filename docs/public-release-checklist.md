# 公开前的阻断项与处理方案

生成时间：2026-12-19（扫描对象：工作树 `HEAD`，含未跟踪文件）
扫描范围与口径：`grep` 全仓文本文件（`*.md *.json *.py *.sh *.go *.tsv *.txt`），
统计"出现次数"与"涉及文件数"，不复制任何私有内容进本文件。

## 0. 结论

**不能直接切 public。** 阻断项不是"配置没设好"，而是仓库里确实存有**第三方私有代码库的逐行源码摘录**
与内部标识。这些材料的公开授权不归我们，删掉即可，但**必须连 git 历史一起处理**。

---

## 1. 阻断项清单（按严重度）

### P0 —— 第三方源码逐行摘录（法律/保密风险，必须清）

| 证据 | 数量 |
|---|---|
| `"line_text":` 字段（内嵌的真实源码行） | **2,090 处** |
| `"text":` 字段（含源码/上下文描述，需逐条判） | 401 处 |
| 涉及文件数 | 25 个 |
| 抽样 | `testdata/agent/golden/T1.json` 单条 `line_text` 长 84 字符（一行真实代码） |

主要分布：`testdata/agent/golden/`、`testdata/agent/golden-v2/`、`testdata/agent/golden-v3/`、
`testdata/agent/results/*/gold-*.json`、`testdata/agent/results/*/candidates*`、若干 `*.tsv` / `out*.jsonl`。

### P1 —— 私有语料的绝对路径与项目名

| 证据 | 数量 |
|---|---|
| 含 `/example/corpora/…` 的文件 | **213 个** |
| 含 `legacy-cms` / `zentao` / `task#0000` / `bug#` / 禅道字样的文件 | **186 个** |

风险不是代码本身，而是**泄露被分析系统的目录结构、内部任务号与项目命名**。
注意边界：**开源框架名（ThinkPHP、ZenTaoPHP）及其公开文件名不属于脱敏对象**——
它们是"本工具支持哪些生态"的用户可见信息，脱掉反而损害文档价值。真正要脱的是
私有商业语料的名字、路径、命名空间与内部目录结构。
`docs/` 里的 spec 大量引用 `app/insurance/Logic/OrderLogic.php:2609` 这类真实坐标。

### P2 —— 个人环境与运行痕迹

| 证据 | 处理建议 |
|---|---|
| `spike/z7-run.json` 里的会话 ID（`ses_…`、`prt_…`） | 删或替换为占位符 |
| 文档中的本机用户名、`~/…` 个人路径、内部主机名 | 统一替换为 `~/work/…` |
| 历轮 A/B 结果里的会话 UUID 台账（`usage.tsv`、`*.meta.json`） | 保留统计量，去掉 ID |
| `docs/` 中引用的私有基线仓库路径（Java/NetBeans 侧 file:line） | 改成"内部 parity 基线（本仓库未含）" |

### P3 —— 体积与依赖

- `testdata/` 约 **21 MB**，`docs/` 约 1 MB。公开前建议把大体积原始输出（`out*.jsonl`、`*.csv`）
  移出仓库或改用 release 附件。
- 依赖只有 `smacker/go-tree-sitter`（MIT）+ 内置 `tree-sitter-php`（BSD 系），公开需保留其版权声明。

---

## 2. 最关键的一条：光删文件没用

git 历史里已推送的提交仍包含这些内容。切 public 之前**必须**二选一：

**方案 A（推荐，最省事）：另建一个"公开镜像"仓，只推脱敏快照**

```bash
# 在临时目录里构造，不污染现有历史与工作流
git clone --depth 1 . /tmp/phpls-public          # 或从某 tag 起
# 按下面 §3 的清单删/替换，再
rm -rf .git && git init -b main && git add -A && git commit -m "Initial public release"
```

好处：私有仓历史、金标、评测记录原样保留继续用；公开仓是干净的单次提交。

**方案 B：在原仓做历史重写**

```bash
git filter-repo --invert-paths \
  --path testdata/agent/golden --path testdata/agent/golden-v2 --path testdata/agent/golden-v3 \
  --path-glob 'testdata/agent/results/**/gold-*.json' --path spike/z7-run.json
```

代价：所有 commit hash 变化，其他设备上的 `origin` 需重指，
且**已经引用过旧 hash 的文档/台账会失效**（本项目的 spec 里大量引用具体 commit）。
除非一定要保历史，否则选 A。

---

## 3. 脱敏动作清单（可执行顺序）

1. **整目录剔除**：`testdata/agent/golden*/`、`testdata/agent/results/`（评测金标与历轮产物）
2. **保留**：`testdata/fixtures/`（全为合成 PHP，不含真实项目内容）、`internal/`、`cmd/`、`Makefile`
3. **合成替身**：若要公开评测流程，用 `testdata/fixtures/` 造一份 mini golden（合成表名/列名），
   配一份 `docs/example-scoring.md` 演示 `probe score`
4. **docs 批量替换**：真实项目名 → `Corpus A` / `Corpus B`；真实路径 → 合成路径；
   禅道号 → `internal tracker`；文件坐标保留"形制"但换成 fixture：
   ```bash
   # 先看命中面，再决定替换粒度（不要一把 sed）
   grep -rlE "~/PHP|legacy-cms|zentao" docs testdata README.md | wc -l
   ```
5. **README 复核**：现在这版 README 已刻意使用"第三方私有代码库""ThinkPHP 3.2 / 禅道这类"
   的**通用描述**，不含具体项目名与路径；但若 §3-4 未完成，README 里那句
   "本仓库的证据数据…必须先清理"要保留，别删。
6. **LICENSE 决定**：选一个（代码建议 MIT / Apache-2.0；文档可 CC-BY-4.0），
   并补 `NOTICE` 说明 tree-sitter 与 PHP grammar 的第三方版权。
7. **SECURITY.md / 联系方式**（可选，公开仓建议有）。

---

## 4. 切 public 前的验收命令（全绿才切）

```bash
cd ~/Go/phpls-go

# a) 不应再有私有语料路径
grep -rn "~/PHP" --include="*" . | grep -v "^./.git/" | wc -l        # 期望 0

# b) 不应再有第三方项目名/内部任务号
grep -rniE "legacy-cms|zentao|task#[0-9]+|bug#[0-9]+" --include="*.md" --include="*.json" . | wc -l   # 期望 0

# c) 不应再有内嵌源码行字段
grep -rn '"line_text"' testdata/ | wc -l                                     # 期望 0

# d) 不应有个人主机名/用户名/会话 ID
grep -rnoE "my-host|ses_[0-9a-z]{8,}|29013329" . | grep -v "^./.git/" | head  # 期望空

# e) 构建与回归仍然全绿
make regress                                                                 # 期望 REGRESS OK
```

---

## 5. 公开后仍然存在的问题（提前写明，避免以后被问）

- 私有 parity 基线（Java/NetBeans 侧对照）不在公开仓里，README 提到的"零改动红线"对外无法复现；
  建议公开版删掉这类跨仓断言，或改写成"内部验证过"。
- 评测历史（历轮 A/B 的结论、判例、宪章）依赖私有语料，公开后读者只能看到方法学看不到数据；
  这是合理边界，但要在 README 里说清，别让人以为是遗漏。
