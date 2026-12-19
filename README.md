# phplsp-server

> Go PHP language server (`go get github.com/web3d/phplsp-server`).
> 早期内部代号为 `phpls-go`：`docs/` 里的 spec 与运行时缓存目录名仍见该字样，指同一项目。

> A Go language server for **legacy, framework-magic-heavy PHP**, built with one goal in mind:
> let an AI coding agent (or a human) answer *"who touches this column / which declaration is actually live / who owns this table"* in a single query, instead of grepping a 1,100-file codebase for an hour.

用 Go 写的 PHP 语言服务器，面向**老式、框架魔术密集的 PHP 项目**（ThinkPHP 3.2、禅道这类）。
真正的目标不是取代编辑器补全，而是**让 coding agent 能读懂胖 PHP**：
一列在哪些行进了 SQL、一个方法在框架合并机制下哪条声明运行期生效、一张表被哪些类继承持有。

**当前阶段：研究/内测**。它已经能稳定输出可复算的结构事实，但还没有接进任何编辑器，
索引增量与多框架覆盖仍在推进中。

---

## 目录

- [为什么不是普通 LSP](#为什么不是普通-lsp)
- [架构](#架构)
- [快速开始](#快速开始)
- [Agent 出口（核心能力）](#agent-出口核心能力)
- [怎么读一个结果（重要）](#怎么读一个结果重要)
- [测试与回归](#测试与回归)
- [仓库结构](#仓库结构)
- [已知边界与不做的事](#已知边界与不做的事)
- [关于本仓库的证据数据](#关于本仓库的证据数据)
- [许可证](#许可证)

---

## 为什么不是普通 LSP

标准 LSP 的 `definition` / `references` 回答的是**符号级**问题，而遗留 PHP 的难点在**语义级**：

```php
$where = [];
$where['status'] = Order::STATUS_PAYED;      // 列名在这里进袋
$order->where($where)->select();             // 落点在这一行 —— 但这一行没有 status 字样
```

`grep status` 找不到第二行，`references` 也帮不上：列名只是数组里的一个字符串键。
这类"注入型位点"在真实项目里能占到答案的一半以上。

所以我们把这类**索引期可算、但标准协议无处安放**的事实，做成了一组只读的非标准出口
（`$/phpls/*`），通过 `Experimental.phpls` 通告，标准 LSP 面保持零改动。

---

## 架构

```
PHP 源码
  └─ internal/parser      tree-sitter (smacker/go-tree-sitter) + 自研薄封装，产出带类型的 CST 切片
      └─ internal/index   单遍状态机扫描：类/成员/常量/表名事实；倒排 postings；可持久化快照
          └─ internal/lsp 标准协议面（hover / definition / references / completion / …）
              └─ 只读出口  $/phpls/members · $/phpls/table · $/phpls/impact · $/phpls/stats
```

两个可执行文件：

| 二进制 | 用途 |
|---|---|
| `cmd/phpls-server` | LSP 服务器（stdio），也可 `--selftest` 自检 |
| `cmd/phpls-probe` | 面向 agent / 评测的 CLI：`bench` · `query` · `score` · `ab` |

约 3.1 万行 Go，50 个源文件 / 62 个测试文件；依赖只有 tree-sitter 一个外部包。

---

## 快速开始

```bash
go 1.26+ 

make deps      # 拉依赖
make build     # 构建 phpls-server / phpls-probe 到仓库根
make regress   # 构建 + vet + 全量测试 + 回归基线打印 + server 自检

# 起一个服务并问一条结构事实
cat > cmd.json <<'JSON'
[{"id":"i","method":"$/phpls/impact",
  "query":"{\"table\":\"order\",\"column\":\"status\",\"limit\":200,\"withHost\":true}"}]
JSON
./phpls-probe query --root /path/to/your/php/project --server ./phpls-server --file cmd.json
```

> `$/phpls/*` 的入参**只走 `query` 字段的裸 JSON**。写成顶层键会被探针静默丢弃，
> 服务器会回 `warn:"unknown-keys:[…]"`——看到它说明命令写错了，不是"没有结果"。

---

## Agent 出口（核心能力）

| 出口 | 回答什么 | 关键出参 |
|---|---|---|
| `$/phpls/impact` | 某张表的**某一列**在哪些行进入 SQL（谓词 / 写值 / 投影 / 原生 SQL） | `sites[].form`（含 `inject:<var>@<line>` 注入型）、`counts`、`openTotal`、`basis` |
| `$/phpls/table` | 谁持有这张表（`$tableName` 字面量 + 继承家族 + 禅道式 `define('TABLE_X', …)` 常量通道） | `classes[]`、`sites[]`、`consts[]` |
| `$/phpls/members` | 成员声明面；`withLive:true` 时回答"框架合并机制下哪条声明运行期活着" | `items[]`、`live.declaredIn/excluded[]/nextHop` |
| `$/phpls/stats` | 索引规模、内存、截断计数——用于自证"我扫到了什么" | `files`、`symbolEntries`、`postings`、`heapSysKB` |

`$/phpls/impact` 的 `sites[]` 字段刻意与评测金标逐字对齐（`file/line/entry/form/stmt/guard/via/kind/basis`），
这样同一条查询结果可以直接被 `phpls-probe score` 打分，不需要中间转换层。

---

## 怎么读一个结果（重要）

**`total=0` 不等于"没有"。** 这个项目的历史缺陷里，最贵的一类不是算错，而是**把空结果读成结论**。
每个出口在结果为空时都会带 `emptyReason`，取值是封闭集：

| 取值 | 含义 |
|---|---|
| `no-match` | 入参合法、靶已解析、扫完未触顶，确实没有位点（**唯一可当结论的值**） |
| `empty-param` | 关键入参缺失 |
| `unknown-keys:[…]` | 命令里写了白名单外的键（通常就是拼错） |
| `target-not-resolved` | 给了靶但解析不出（如表名在本仓还原不出宿主） |
| `scan-capped` | 候选文件触扫描上限、整次放弃 |
| `open-only` | 闭集为空，但有跨过程候选——**本片刻意不判**，见 `openTotal` |

配套的自见字段一律要一起读：`truncated` / `returned` vs `total`、`openTotal`、
`scanned` / `candidatesTotal` / `candidatesUnscanned`、以及每条位点的 `basis`
（`anchor` 字面闭合 / `family` 沿继承还原 / `fail-open` 句柄推定，最后一档不可当事实用）。

完整调度方法与提示词写法见 [docs/playbook-phpls-dispatch.md](docs/playbook-phpls-dispatch.md)。

---

## 测试与回归

```bash
make regress
# REGRESSION: pass=274 fail=0 xfail=1 xpass=0 todo=0 total=275
# SCAN REGRESSION: pass=14 fail=0 total=14
# WIRE: pass=271 fail=0 xfail=1 asserted=272 totalCases=275
# phpls-server selftest ok
```

三条纪律，是这个项目能一路修 bug 不塌的原因：

1. **用例即规格**：`testdata/cases.json` 里每条用例都带 `origin`（指向具体 spec 章节），
   并跑两套 harness——内存态（`runRequest`）与真实 JSON-RPC 线（`wire`），外加扫描态双流。
2. **加用例必须同步改哨兵**：`internal/lsp/scan_regress_test.go` 断言主流/扫描流的精确条数，
   防止"加了用例但没进闸"。
3. **负控不可省**：每条"应该为空/应该报错"的断言都要与非空前提配在**同一条用例**里，
   并且用变异（故意拆掉修复）证明它会翻红——本项目多次靠变异抓到"恒绿的假测试"。

---

## 仓库结构

```
cmd/phpls-server        LSP 服务入口
cmd/phpls-probe         评测/agent CLI（bench · query · score · ab）
internal/parser         tree-sitter 封装 + PHP 语法切片
internal/index          索引事实层（类/成员/表名/列位点/常量）与持久化快照
internal/lsp            协议面 + 非标准出口 + 回归 harness
testdata/fixtures       合成 PHP 靶（不来自任何真实项目）
testdata/agent          评测协议、金标、历轮结果
docs/                   每个切片的 spec（先有 spec 再有代码）、宪章、手册
```

---

## 已知边界与不做的事

诚实清单，按影响排序：

1. **跨过程数据流只计数不判定**。`$where = $this->buildWhere()` 之后 `->where($where)` 这类位点
   一律进 `openTotal`，不进闭集。要覆盖它需要一跳跨函数内联，尚未做。
2. **框架规则按生态分片推进**。ThinkPHP 的 ORM 链与表归属已完成；禅道的 `ext/model` 合并、
   `define('TABLE_X', 前缀拼接)` 刚开始接（`table` 已通，`impact` 待补）；
   换一个 PHP 框架 ≈ 一片新工作，不是一个开关。
3. **没有编辑器接入**。`Experimental.phpls` 目前只有自研 probe 消费；
   主流客户端（含 NetBeans 的 LSP 客户端模块）不支持自定义 `$/` 请求，接线需要插件层改动。
4. **索引新鲜度与增量同步未完成**。天天在编辑器里用必然撞编辑态，这块是后续阶段。
5. **规模上限是显式的**。候选文件、结果条数都有硬上限（触顶会有 `budgetSkipped` /
   `candidatesUnscanned` 信号，不会假装扫完）。
6. **不做取舍/排序型能力**（影响面优先级、回归风险打分）——那是另一片。

---

## 关于本仓库的证据数据

`testdata/agent/golden*/` 与 `testdata/agent/results/` 里的评测产物，
包含**来自第三方私有代码库的逐行源码摘录与真实文件路径**（约 2,000 行源码文本）。
这些内容不属于本项目的授权范围：**公开本仓库前必须先清理**，
清单与处理方案见 [docs/public-release-checklist.md](docs/public-release-checklist.md)。

`testdata/fixtures/` 里的 PHP 文件全部是**为测试专门编写的合成代码**，不含任何真实项目内容，可安全公开。

---

## 许可证

代码采用 **MIT**（见 `LICENSE`），第三方义务记录在 `NOTICE`：

| 组件 | 许可 |
|---|---|
| 本项目 Go 代码 | MIT |
| `smacker/go-tree-sitter` | MIT |
| tree-sitter 运行时与 PHP 语法 | BSD-2-Clause / MIT（上游自述） |
| `internal/semantic/data/phpsigfiles.zip`（v1.8） | **CC-BY-3.0** — 由 PHP 手册生成，版权归 PHP Documentation Group；zip 内含 `META-INF/phpsigfiles-1.8-{license,notice}.txt`，须随发行版原样保留 |

`docs/` 里的行为对照对象是 NetBeans 的 PHP 语言服务器（内部 parity 基线，**不随本仓库分发**）；
公开版本中的语料名、绝对路径、私有目录结构与内部工单号均已做同构替换，
处理过程与复核命令见 `docs/public-release-checklist.md`。
