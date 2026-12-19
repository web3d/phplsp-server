# spec-scan-caps：扫描侧硬上限的测量与重定（r8 备忘录）

日期 2026-12-18 23:2x CST · 作者 r8caps 测量代理 · 状态：**设计备忘，未动任何主线代码**

## 0. 问题

`$/phpls/impact` 等出口的三条硬闸——`impactScanCap=1500`（internal/lsp/impact.go:115）、
`symbolResultCap=200`（internal/lsp/stats.go:11）、`maxFileBytes=1MiB`（internal/lsp/scan.go:17）——
按第一语料定尺。第二语料实测（crossrepo README §4）已显示外推到 5k/20k 仓会常态触顶，
而**触顶的读端感受与"没有更多位点"无法区分**——与 `docs/spec-empty-answer-reasons.md` 的静默空答同族。
本轮回答三个问题：cap 现在卡掉了多少 recall、上限该按什么单位定、触顶怎么表达才算诚实。

## 1. 测量件与取数口径（AB-PROTOCOL 第 15 条）

| 件 | md5 | 用途 |
|---|---|---|
| freeze3/phpls-probe | 26bf0afce034b6f863a2077903b15078（本会话开始时） | 基线批次（§2）① |
| freeze3/phpls-server | ec9267a837476547c2dac803f26d23eb（本会话开始时） | 基线批次（§2）① |
| instr/phpls-probe | ab23d289c6454602d5a5d085828c07ee | cap 扫描、阶段计时（§3/§4） |
| instr/phpls-server | 0e6467763c735d339d6830bbecee1980 | cap 扫描、阶段计时（§3/§4） |

① **取证事故，必须留档**：`~/tmp/r8impact/freeze3/` 在 23:19:26 被并行代理**原地重建**
（新 md5 c2902da1…/0fe9972…，md5.txt 同步改写）。本会话基线批次的 probe 进程启动时刻
（out/raw-corpus-a.jsonl mtime 23:19:26.4）恰跨过该写入点，无法事后断定 exec 的是旧件还是新件。
消歧手段：基线四条查询的 `scanned/total/openTotal` 与 22:23 存档件
（r8impact/out/impact-raw.json，旧件产物）**逐字一致**（248/102/238），且 instr 件
（源码＝8a7c05a 的 internal/，`git diff 8a7c05a HEAD -- internal/lsp/{impact,stats,scan}.go` 当时为空）
也逐字复现同一组数——三个态行为等价，§2 表可信，但件号按纪律标"未知-其一"。

instr 件＝`cp -a` 到 `~/tmp/r8caps/repo` 的临时副本，改动仅两处测量用开关，
**主线树零写入**：`PHPLS_IMPACT_CAP` 覆盖 cap（≤0＝不封顶）＋ stats 增 9 个进程累计计账字段
（`impactSeenFiles/impactColHits/impactRelevantHits/impactPhase{Loop,Gate,Parse,Judge}Ns/impactSrcReadNs/impactScanSitesNs`）。
语料 `/example/corpora/legacy-cms`（8,382 索引文件 / 43.1 MB src）、
`/example/corpora/pms-fork`（2,049 / 15.7 MB）严格只读（缓存走 `PHPLS_USERDIR` 外置，
cmd/phpls-probe/main.go:92）；除注明外全部**暖缓存**态。

## 2. 实测候选分布（8 组查询；基线批次，件号见 §1①；RSS 行另标 instr 件）

| 查询 | scanned | total | openTotal | ms | 备注 |
|---|---|---|---|---|---|
| legacy-cms order::status | **248** | 102 | 238 | 930 | 金标题（gold-alpha） |
| legacy-cms order::id | **523** | 143 | 291 | 1429 | 高频列实测最坏 |
| legacy-cms recharge_order::status | 42 | 9 | 83 | 356 | |
| legacy-cms policy::status | 148 | 76 | 93 | 692 | |
| zentao product::status | 318 | 1 | 91 | 918 | zentao 表名走 define，绑定不覆盖（crossrepo §2） |
| zentao task::name | 323 | 0 | 80 | 840 | 同上 |
| zentao user::account | 295 | 1 | 90 | 712 | 同上 |
| zentao product::id | **506** | 1 | 86 | 1037 | 候选/文件比最坏 24.7% |

- **两语料 8 组查询无一触 1500 闸**；最大 scanned=523（legacy-cms order::id，6.2%）。
  `budgetSkipped` 全程未触发（stats `impactBudgetSkip=0`）。
- 整批 4 查询进程峰值 RSS（`/usr/bin/time -v`，instr 件）：legacy-cms 1,275 MB、zentao 639 MB；
  索引态堆基线 640 MB / 79 MB（stats0）。impact 查询自身只加瞬态垃圾
  （每查询全仓 src ToLower 一遍＝43.1/15.7 MB 分配，暖态 `impactSrcReadNs` 仅 28 ms/33,528 文件访问）。
- `maxFileBytes`：两语料最大 .php＝372 KB（find -printf %s），**从未触发**——该闸保持现状即可。
- `symbolResultCap`：legacy-cms `wsSymbolMatches=14288`→实回 200（截掉 98.6%）、
  zentao 1,511→200（86.8%）（stats，同 §1①件）。注意截断在 symbols.go:126 是**静默**的，
  信号只存在于 `$`/phpls/stats 诊断面，普通 workspace/symbol 客户端拿不到。

## 3. 每单位成本（instr 件 0e646…，8 组查询 stats 作差）

| 阶段 | 单价（实测均值） | 依据 |
|---|---|---|
| 词闸过路（读 src+ToLower+Contains+相关性判定） | **12–16 µs/文件/查询** | gate_ms 100–119 / 8382；zentao 32–34 / 2049 |
| parser.Parse（候选） | **2.3 ms/文件**（1.7–4.0 区间） | parse_ms 合计 5,423 / 2,403 候选 |
| index.ScanColumnSites | 0.13 ms/候选 | 314 ms / 2,403 |
| 位点判定 impactSiteFor＋splitLines | 0.30 ms/候选 | 731 ms / 2,403 |
| **每候选文件合计** | **≈2.7 ms** | parse+sites+judge |
| 全仓固定地板（N 文件） | ≈0.12 s@8.4k、0.03 s@2k → **N×15µs** | gate_ms |

闸前漏斗（legacy-cms，4 查询累计）：seen 33,528 → colHits 8,218（列名子串命中；`id` 单查询命中 62% 文件！）
→ relevant 961（=scanned）。**列名子串闸是成本主闸，`id/status/name` 类公共列把 colHits 抬到全仓的 25–62%**。

20k 仓外推（文件×2.4、src≈100 MB，候选率取实测 6%–25%）：候选 1,200–5,000 个；
墙钟 ≈ 0.3 s 地板 + 候选×2.7 ms ⇒ **不封顶最坏 13–14 s**，触顶与否取决于 cap 取值（§5.5）。

## 4. cap 扫描：0.9412 里有多少被卡掉（instr 件；尺＝第七轮同款，tol 2、kinds read,write、scope closed，
gold＝testdata/agent/results/2026-12-18-round7-axis/gold-alpha.json，85 簇；题＝legacy-cms order::status，候选 248）

| PHPLS_IMPACT_CAP | scanned | total | budgetSkipped | recall | precision |
|---|---|---|---|---|---|
| 不封顶 / 5000 / 1500 / 500 / 248 | 248 | 102 | 否 | **0.9412** | 0.8163 |
| 200 | 200 | 74 | 是 | 0.6824 | 0.8169 |
| 150 | 150 | 69 | 是 | 0.6000 | 0.7727 |
| 100 | 100 | 18 / 31 / 59 / 31（四跑） | 是 | 0.1765 / 0.3294 / 0.5294 / 0.2824 | 0.73–0.93 |
| 50 | 50 | 27 | 是 | 0.2235 | 0.7308 |
| 25 | 25 | 20 | 是 | 0.1647 | 0.7368 |

- **直接答案：现在被 cap 卡掉的 recall ＝ 0 pp**。金标题候选 248 « 1500，五档 cap（248/500/1500/5000/∞）
  打分逐字相同（0.9412/0.8163）；两语料八个查询也全部未触顶。0.9412 的 5 条 missing 全部是
  判据/绑定问题（r8impact 存档），与 cap 无关。**cap 是外推风险，不是现行为**——这点必须先钉死，
  防止按"cap 在吃掉 recall"立项。
- **但触顶形态实测是坏的**，且比"少几条"更糟：
  1. **非确定**：cap=100 连跑四次 total∈{18,31,59,31}，sites 集合哈希互不相同。根因是
     impact.go:205 `for uri, fi := range s.ws.Files` 走 **Go map 随机序**——触顶后回的是
     全排列上的随机前缀，同题两跑给 agent 两个矛盾答案，AB 复算直接失效。
  2. **量级不可估**：触顶只落 `budgetSkipped=true`（bool），响应里**没有"还剩几个候选没看"**
     的计数；stats 的计数又是进程累计。cap=200 时 48 个候选被静默吞掉，读端无法区分
     "48 个里没位点"和"位点都在那 48 个里"。
  3. precision 在 cap 砍 recall 时基本不跌（0.73–0.83）——**cap 是纯 recall 税**，
     而 recall 恰是第七轮判据的前提闸门。

## 5. 设计结论

### 5.1 上限按什么单位定：**候选文件数**（维持现状），加一个时间安全阀

- 每候选 2.7 ms、地板 N×15 µs（§3），候选数与墙钟在语料间近似线性，文件数是最稳的预算货币。
- **字节单位否决**：文件平均 5–8 KB、最大 372 KB（§2），字节数与文件数在本域高度共线，
  换单位只换来"均值漂移"的不可复现。
- **纯时间预算否决**：墙钟受 GC 时机、缓存冷热、同机负载影响（本次同配置 ms 波动 ±8%，
  248 候选跑出 871–1036 ms），时间上限直接破坏金标复算的确定性——AB-PROTOCOL 第 15 条的
  取数前提就是同输入同输出。时间只配当**安全阀**（见 5.5），且必须配合确定性扫描序才有意义。

### 5.2 触顶响应面：**不造第四套语义**，补两个数

既有三件套已覆盖语义轴，本轮全部沿用：
- `truncated`+`total>limit`＝结果超 limit（响应内已有，A8 用例已钉）；
- `budgetSkipped`＝候选超 cap 且**部分有果**（响应内已有）；
- `emptyReason=scan-capped`＝cap 砍到**空集**（spec-empty-answer-reasons §2；
  主线 23:2x 已由并行代理接入 impact.go——本文写作时该文件已带 `writeEmptyReason`，勿与本文副本混淆）。

缺的只是**量级**，两个新增整数字段即可，无新枚举、无新布尔：
```json
{"budgetSkipped":true, "candidatesUnscanned":48, "candidatesTotal":248}
```
`candidatesUnscanned` 只在 budgetSkipped/deadline 触发时非零（omitempty，字节面兼容，同 emptyReason 的 Q4 红线）。
读端纪律随 emptyReason §2 规则 4 一并扩：**引用 budgetSkipped 的响应必须连 unscanned 计数一起引**，
"扫了 1500/5200" 与 "扫完 1500/1500" 是两个可判读的命题。`truncated`（limit 面）与
`budgetSkipped`（cap 面）继续各管各的，`unjudged`（读不到源码）不动。

### 5.3 前置修复（比调 cap 优先级高）：**候选序确定性**

`range s.ws.Files` 改物化后排序，排序键建议 `(firstParty desc, 宿主声明文件优先, path asc)`——
cap 不再"随机抽前缀"而是"确定性最优前缀"：慢机/小 cap 拿到的是同一答案集的稳定头部。
这一步让 5.2 的计数与 5.5 的时间安全阀都变得可解释（前缀单调），也让 §4 的复算事故不再发生。
代价：每查询 O(N log N) 排序，N=20k 时 <10 ms，可忽略。

### 5.4 分批/续扫（cursor）：**暂不做**

| 方案 | 收益 | 代价 |
|---|---|---|
| cursor（`offset`/`nextCursor` 续扫） | 理论上可穷尽 >cap 候选 | 需要 §5.3 的确定性序先落地；要定义游标跨查询失效语义（索引编辑后 offset 漂移）＋per-query 候选列表缓存（内存与生命周期账）＋ 回归用例面翻倍；agent 侧多一轮交互 |
| 确定性序＋诚实计数＋cap=2000 | 2k/5k 仓永不触顶（§2 外推 5k×25%=1,250<2,000）；20k 仓触顶时读端知道剩多少、能拿 scope=first/列名细分重查 | 一行 cap 改动＋两字段 |

结论：**cursor 的诚实版依赖 §5.3，而 §5.3 落地后触顶面已可用"重查收窄"替代**，
在 20k 仓成为主负载之前做游标是给尚未证实的需求付维护税。列 Non-goal。

### 5.5 建议值：**impactScanCap 1500 → 2000，附 5 s 安全阀（默认关）**

- 取 2000 的理由：实测最坏候选率 24.7%（zentao product::id），2000 覆盖到 8k 文件仓的最坏情况
  全量（5k 仓 ×25%=1,250 仍不触顶）；对 20k 仓触顶时按 §5.2/5.3 诚实报数、确定性前缀。
- 最坏延迟外推（2.7 ms/候选 + N×15 µs 地板）：
  - **2k 仓**：0.03 s + 506×2.7 ms ≈ **1.4 s**（zentao product::id 实测 1.04–1.13 s，模型偏保守、同量级）；
  - **20k 仓**：0.3 s + 2000×2.7 ms ≈ **5.7 s**（安全阀若开 5 s，则墙钟封顶 5 s＋一检查点的粒度；
    触顶报 `budgetSkipped+candidatesUnscanned`）。RSS 增量仍是瞬态 ≈ 2×src（每查询全仓 ToLower 一遍，
    实测 legacy-cms +24 MB heapSys/4 查询），索引驻留内存才是 1.0–1.7 GB 主项（crossrepo §4 外推，本轮复核其成因在索引不在 impact）。
- `symbolResultCap=200`：**workspace/symbol 是标准 LSP 面，不动**（parity 红线）；
  但非标准出口的默认 `limit` 同源取 200，legacy-cms 实测 14,288 命中截掉 98.6%——建议
  `$`/phpls/* 的默认 limit 提至 1000 并在响应里保持既有 `total>returned→truncated` 三件套
  （`impactResult` 已有，缺的只是 default 太小）；标准面截断可见性属 empty-answer 工程范围，不在本文重复立项。
- `maxFileBytes=1MiB`：维持。两语料最大 372 KB；它防的是生成 stub，不是真实成本项。

## 6. Non-goals

1. 不改标准 LSP 面（workspace/symbol 的 200 截断只记录、不动）。
2. 不做 cursor/游标（§5.4）。
3. 不动 `emptyReason` 封闭集与 `writeEmptyReason` 唯一写入口——本文只沿用它，新增的是计数不是状态。
4. 不在本轮解决 zentao 的表名还原覆盖（crossrepo P6 那片另立项）；本轮 zentao 数据只用于**成本与候选分布**，不用于 recall 结论。
5. 不重建/覆盖 freeze3（该目录由并行代理持有，且本会话内已被改写，见 §1①）。

## 7. 复核清单（可直接重跑；全部只读语料）

```bash
cd ~/tmp/r8caps   # 产物目录（out/ 下同名文件可逐字节 diff）
# 0) 件号
md5sum instr/phpls-probe instr/phpls-server ~/tmp/r8impact/freeze3/phpls-server
# 1) 基线 8 组分布（§2 表）
instr/phpls-probe query --root /example/corpora/legacy-cms  --server instr/phpls-server --cache cache-corpus-a --file out/req-corpus-a.json
instr/phpls-probe query --root /example/corpora/pms-fork   --server instr/phpls-server --cache cache-zt  --file out/req-zt.json
# 2) cap 扫描 + 第七轮同款打分（§4 表；sweep.py 循环 PHPLS_IMPACT_CAP=0/5000/1500/500/248/200/150/100/50/25）
python3 sweep.py
# 3) 确定性实验（§4-1：多跑 total 漂移 18–59 量级；本次四跑 {18,31,59,31}）
for i in 1 2 3; do PHPLS_IMPACT_CAP=100 instr/phpls-probe query --root /example/corpora/legacy-cms \
  --server instr/phpls-server --cache cache-corpus-a --file out/sweep-100.jsonl | head -1 | python3 -c 'import json,sys;print(json.load(sys.stdin)["result"]["total"])'; done
# 4) 打分尺自证（与 round7 六臂同尺）
cd ~/Go/phpls-go/testdata/agent/results/2026-12-18-round7-axis && \
  ~/tmp/r8caps/instr/phpls-probe score -gold gold-alpha.json -actual ~/tmp/r8caps/out/sweep-0.jsonl.ans.json -tol 2 -kinds read,write -scope closed
```

## 8. 已知欠账（本轮没测到的）

- 真正的 20k 文件仓：全部外推基于两语料实测单价×线性比，候选率 25% 取的是 zentao 观测上限，未验证更大仓的长尾文件尺寸分布。
- 冷缓存态的 impact 墙钟（本轮全暖缓存；冷扫 1.79 s@zentao 见 bench_cold.json，legacy-cms 冷启未测）。
- zentao 侧的 cap→recall 曲线：该仓 `$/phpls/impact` 绑定不覆盖（total≈1），无法打分，曲线只在 legacy-cms 金标题上证。
- `symbolResultCap` 触顶对 agent 任务成败的实际影响（只测了截断比 7.6×/71×，没有 A/B 答案面证据）。
- deadline 安全阀的检查粒度成本（设计项，未实现未测）。
