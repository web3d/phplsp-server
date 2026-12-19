# Spec: probe 的 stdio 常驻读循环（解除 didOpen 洪泛互锁）

Status: 已落地（2026-12-18；§5 为实测结果，§5.2 为负控逐条判定）
Date: 2026-12-18
Depends: 无（写集严格限于 `cmd/phpls-probe/`；与同波次 `internal/lsp` + `testdata/cases.json` 改动写集不相交）

## 1. 现象（实测，非推断）

`cmd/phpls-probe query` 在"先集中 didOpen、再集中查询"的命令集上**静默卡死**：
两个进程都活着、CPU 归零、无任何报错，只能靠外部 `timeout` 或 `kill -QUIT` 才看得见。

### 1.1 原始取证（专有语料 legacy-cms，只读；仅证现象，不落盘其输出、不进验收）

命令集 800 条 = 400× `textDocument/didOpen`（先行）+ 400× `textDocument/hover`。

```
$ timeout 3000 phpls-probe query --root ~/PHP/legacy-cms-repo/legacy-cms \
    --server /tmp/phpls-server-final --file /tmp/hover_s2.json \
    > out 2> err
```

- `out` 共 800 行：**前 318 行全是 `didOpen` 的 `"ok":true`**，第 318 行（`open318`）起
  连续 **482 行** `{"error":"write |1: broken pipe"}`（82 条是剩余 didOpen，400 条是 hover）。
- 运行冻结 11 分钟，server 累计 CPU 仅 `00:00:06`。
- `kill -QUIT` 的 goroutine 转储（355 行）里 server 主 goroutine 状态为 `[syscall, 11 minutes]`，
  阻塞链逐帧可查：

```
syscall.Syscall(0x1, 0x1, ..., 0xb4)                 ← fd=1(stdout), len=180
internal/poll.(*FD).Write(...)                       fd_unix.go:374
os.(*File).Write(...)                                file.go:215
jsonrpc.(*Codec).Write(...)                          internal/jsonrpc/frame.go:82
jsonrpc.(*Codec).writeJSON(...)                      internal/jsonrpc/server.go:146
jsonrpc.(*Server).Notify(...)                        internal/jsonrpc/server.go:65
lsp.(*Server).publishDiagnostics(...)                internal/lsp/server.go:253
lsp.(*Server).onDidOpen(...)                         internal/lsp/server.go:199
jsonrpc.(*Server).dispatch(...)                      internal/jsonrpc/server.go:134
jsonrpc.(*Server).Serve(...)                         internal/jsonrpc/server.go:106
main.main()                                          cmd/phpls-server/main.go:29
```

`Serve`（`internal/jsonrpc/server.go:93-125`）是**单线程帧循环**：一次只处理一帧，
写不出 publishDiagnostics 就连下一帧都不读，整条连接就此焊死。

> 锚点校正：转储里的 `internal/lsp/server.go:199 / :253` 对应**当前工作树**的
> `:201`（`onDidOpen` 调 `s.publishDiagnostics`）与 `:255`（`publishDiagnostics` 调 `s.rpc.Notify`）——
> `/tmp/phpls-server-final` 是早两个提交构建的二进制，行号已下移 2 行。链路形状不变。

### 1.2 本次独立复现（可提交 fixture，无专有语料依赖）

自建工作区 `/tmp/probe-drain-ws`：600 个合法 PHP 文件（嵌套 5 层目录，URI 长 85 字符），
命令集 = 600× didOpen + 1× hover，用**当前工作树**编译的 probe 跑：

```
$ timeout 60 probe-prefix query --root /tmp/probe-drain-ws --server <当前树 server> --file cmds.json
rc=124（超时被杀）；out = 460 行，全部是 didOpen 的 "ok":true，**一条错误都没有**
```

与 1.1 同一形态，但更阴：1.1 至少留下了 `broken pipe` 痕迹，这次连痕迹都没有——
probe 阻塞在写 stdin 上，永远走不到"输出错误行"那一步。

### 1.3 算术闭合（逐帧实测，非估）

本机管道容量（Go `StdoutPipe` 即 `os.Pipe`）：`F_GETPIPE_SZ = 65536`，不 drain 实测恰好吞 65536 字节。

在 1.1 的真实语料上逐帧算字节（含 `Content-Length: N\r\n\r\n` 头）：

| 量 | 实测 |
| --- | --- |
| `publishDiagnostics` 帧（server→probe） | avg **203.5 B**（min 180 / max 243），`n=400` |
| `didOpen` 帧（probe→server） | avg **14 164 B**（中位数 6 603 / max 108 832） |
| stdout 管道可容纳 | `65536 / 203.5 =` **322 帧** |
| stdin 管道可容纳 | `65536 / 14164 =` **4.6 帧** |
| 顺序模拟预测卡点 | server 消费到第 322 帧后阻塞写 ⇒ probe 再灌 3 帧塞满 stdin ⇒ **第 325 号 didOpen 卡住** |
| 实测卡点 | **第 319 号**（318 行 ok） |

预测 325 vs 实测 319，偏差 1.9%（我的 didOpen 尺寸按 Go `json.Marshal` 转义近似，
且未计 server 侧 `bufio` 与 initialize 响应占位）。机制得证。

**对上游简报的一处修正**：简报用 `65536 / 180 ≈ 364` 估卡点。180 B 是**帧体**长度
（正是转储里 `len=0xb4` 那一笔），算管道必须用**帧体 + 头**（avg 203.5 B），
并且卡点是**两条管道之和**（stdout 满 322 帧 + stdin 积压 4.6 帧）而不是单条。
按 364 单条估会预测"364 号才卡"，实测 319 号，差 14%；按本表模型预测 325，差 2%。

## 2. 根因：谁在等谁

不是慢，是**互锁成环**：

1. probe 的 `readReply`（`cmd/phpls-probe/main.go:122`）**只在一次 `call` 在飞期间**才读 server stdout；
   `didOpen` 走的是 `p.notify(...)`（`main.go:142`，调用点 `main.go:490`），**发完就读**。
2. 于是 400 条连续 didOpen 期间无人读 stdout ⇒ server 的 64 KiB stdout 管道写满
   ⇒ server 阻塞在 `frame.go:82` 的 `write(1, ...)`；
3. server 不再读 stdin ⇒ probe 的 64 KiB stdin 管道写满
   ⇒ probe 阻塞在下一次 `p.in.Write`；
4. 双方各持一把"等对方腾地方"的锁，且都在无超时的阻塞 syscall 里 ⇒ **永久死锁，无报错**。

责任判定：**这是尺子的缺陷，不是被测物的缺陷**。任何真实 LSP 客户端都必须常驻读对端流；
`probe` 自认"把 phpls-server 当作真实 stdio 线客户端驱动"（`main.go:1-5` 的文件注释），
却在读侧只做到了"请求-响应"一半。server 推 publishDiagnostics 是 LSP 正当行为。

危害不止于"这批跑不完"：`query` 是 A/B 与金标打分的唯一取数出口，卡死后若被外部 `timeout`
截断，落盘的就是**一份缺了后半截、且前 318 行看着完全正常**的结果文件——
拿它算召回会得到"服务端大面积漏答"的假结论。**测量工具的错比被测物的错更危险**
（同 `wire_test.go:16` 里那句教训）。

## 3. 方案选型

| 方案 | 判定 |
| --- | --- |
| (a) probe 起**常驻 reader goroutine**：独占 stdout 连续读帧，按 id 投递给等待者，服务端主动帧记账后丢弃 | **采用**。这正是每个真实 LSP 客户端的做法，也是本文件既有不变量（"必须跳过服务端主动帧"，`wire_test.go:10-16`）的自然完成态：那条测试只保证了"读响应时不错位"，没保证"没人读时不堆管道"。改动全在 `cmd/phpls-probe/`，不碰任何被测面。 |
| (b) 在 `internal/jsonrpc` 加写 deadline / 非阻塞写 | **否决**。①越界：`internal/jsonrpc` 属同波次另一工单写集；②它只把"死锁"变成"报错"，帧照样丢、批照样废——测量语义反而更糟（server 丢诊断后 hover 结果可能受影响，而 probe 以为一切正常）；③真正的病因是**没人读**，让写方超时是给症状开刀。 |
| (c) server 在客户端 `initialize` 未声明 `textDocument.publishDiagnostics` 能力时不推送 | **否决为本片修复，改登记为一致性缺口**（见 §7）。①越界（`internal/lsp` 属另一工单）；②它把 trap 藏起来而不是拆掉：任何如实声明了该能力的编辑器/桥接客户端仍会撞上同一条洪泛路径，而 probe 恰恰是替真实客户端探路的；③probe 现在的 `initialize` 不带任何 capabilities（`main.go:229, 443`），若 server 因此闭嘴，量到的就是"没有诊断推送的 server"，**与被测目标不是同一个东西**。 |
| (d) 只把命令文件改成 open/hover 交替 | **否决**。这是绕过而非修复：hover 的 `readReply` 顺手把诊断读掉了，但陷阱仍完整留着——任何 didOpen-only 的预热批、任何"先开满索引再统一问"的新命令集都会原地复发，且 1.2 已证明复发时**零报错**。命令文件是用户输入，不该由它来给尺子的缺陷打补丁。 |

## 4. 设计（全部落在 `cmd/phpls-probe/main.go`）

### 4.1 读侧常驻

```go
type probe struct {
	cmd  *exec.Cmd
	in   *jsonrpc.Codec // 写向 server 的 stdin
	mu   sync.Mutex     // 串行化 stdin 写
	next int

	// 读侧：reader goroutine 独占 server stdout，永不停读。
	rmu    sync.Mutex
	pend   map[string]chan callResult // id → 容量 1 的投递槽
	notes  map[string]int             // 服务端主动帧 method → 条数
	nbytes int64                      // 这些帧的总字节（证明读掉了，不是假装）
	rerr   error                      // reader 终止原因（EOF/协议错），之后一切调用快速失败
}
```

`start()` 起进程后立刻 `go p.readLoop()`。**关键不变量：从进程活着的第一秒起就有人在读 stdout。**

### 4.2 帧分类复用同一条既有判据

抽出 `classifyFrame(b) (id, method string)`，判据逐字沿用现 `readReply`（`main.go:128-138`）：
`method == ""` 且 id 归一后相等才算我方响应；`method != ""` 一律是服务端主动帧
（通知，或带 id 的反向请求）。`readReply` 保留并改为调用它——同步读循环在单测里仍有用，
且既有两条防错位测试继续承重。

### 4.3 注册先于写（否则自带丢帧竞态）

`call()` 的顺序必须是 **分配 id → 挂 `pend[id]` → 写帧 → 等投递**。反过来（先写后挂）会造出
新的丢帧竞态：响应被 reader 抢先读到、发现无人等待、当垃圾丢掉，调用方随后永挂。
投递槽容量 1，reader 的 send 永不阻塞，因此 reader 与任何调用方之间不存在新锁环。
`callResult{body, err}` 一次投递即从 `pend` 删除，保证 send 不重复。

### 4.4 连接死亡要传染，不要假装

reader 遇 EOF/错误时：记下 `rerr`，并把 `rerr` 派给**所有**在飞等待者（否则调用方在空 channel 上永挂——
那只是把死锁换了个姿势）。此后 `call`/`notify` 入口先看 `rerr`，非空即**快速失败**，不再往死管道里灌。

副作用要如实登记：连接死亡后，`query` 的后续行由现在的 `write \|1: broken pipe`
变成 **`EOF`**（真正的死因）。已归档证据里那些 `broken pipe` 行仍是同一事实，历史数据不作废。

### 4.5 记账可见（尺子要能说清自己读了什么）

`notes`/`nbytes` 不用于结果计算，只用于**反证**：如果哪天 server 真的一条诊断都不推了，
"卡死"会变成"静默通过"，只有计数能把它揪出来。出口两处，都不污染数据面：
`query` 收尾往 stderr 打一行
`# probe drain: textDocument/publishDiagnostics=600 bytes=108600 orphanResponses=0 malformedFrames=0`，
`bench` 的 JSON 加 `notifications` / `notificationBytes` / `orphanResponses` / `malformedFrames` 四个键。
`orphanResponses`（回来了却没人等的响应帧）与 `malformedFrames`（解不出 `{id|method}` 的帧）
是分类判据的哨兵：任一项非零就说明读侧在把该投递的东西当垃圾。

服务端主动帧**只计数不留 body**：留样会让 probe 的内存随批规模增长，而这条链路上没人需要回放内容。

落地差异（比本节的草图多两处，都是为了让上面这些能被打断言）：
`start()` 拆出 `newWireProbe(cmd, stdin, stdout)`，让测试能用两条真 `os.Pipe` 挂一个假对端
（`drain_test.go` 的快哨走这条路，不必等真进程）；`classifyFrame` 返回第三个值 `ok`，
把"帧体根本不是 JSON-RPC 形状"与"是服务端主动帧"分成两条可分别计数的路径。

### 4.6 不做的事

- 不改 `internal/jsonrpc`、`internal/lsp`、`internal/semantic`、`internal/index`、`testdata/cases.json`（他人写集）。
- 不给 server→client 反向请求**作答**：`grep` 核实当前 server 只发通知（`internal/lsp/server.go:247, 255`
  是唯一两处 `rpc.Notify`，无一处反向请求）。没有可测需求就不写投机分支，只在 `classifyFrame`
  的注释里写明"反向请求同样记为主动帧、不作答"，并登记进 §7。
- 不加 per-call 超时：超时是给"我不知道会不会好"用的，而本片把"会不会好"变成了确定的"会"。
  真挂了要让 `go test` 的 timeout 打出 goroutine 转储（正是这次取证救了我们），而不是被一个魔数吞掉。

## 5. 验收（已实测，2026-12-18）

1. **回归测试**（`cmd/phpls-probe/drain_test.go`，无专有语料依赖）：
   `TestProbeSurvivesNotificationFlood` —— 用 `go build` 现编一个真实 server 二进制，
   在 `t.TempDir()` 里造 600 个 fixture（>500 且远超 §1.3 的 322 帧饱和点），
   连续 600 条 `textDocument/didOpen` **通知**必须全部写完，随后一条 `textDocument/hover` 必须正常返回；
   open 洪泛放在带 20 s 看门狗的子 goroutine 里跑，超时即 `t.Fatal` 并打出"管道饱和互锁"的定位提示
   （不是靠 `go test` 10 分钟默认超时撞死）。
   同时断言 `notes["textDocument/publishDiagnostics"] == 600`：证明这 600 帧是**被读掉的**，
   不是"server 恰好没推"。
   另两条同文件测试：`TestProbeDrainsWhilePeerBlocksOnWrite`（两条真 `os.Pipe` + 假对端，
   1500 条通知毫秒级复现同形状，快哨）、`TestProbeReaderFailureWakesWaiters`（§4.4 的死因广播与粘性）。
2. **原始死锁形态复验**（手工，非测试）：1.2 的命令集
   改前 `rc=124`（60 s 超时被杀）、`out` 停在 **460 行全是 `"ok":true`、零错误行**；
   改后 `rc=0`、**601 行**、hover 命中
   `"property n — property of `DrainHandle0000`: int\n\n@var int"`，
   stderr 收尾 `# probe drain: textDocument/publishDiagnostics=600 bytes=108600 orphanResponses=0 malformedFrames=0`。
   整批耗时从"无限"变成 **0.1 s**。
3. **尺子形状未变**：同一真实语料（legacy-cms，8 393 个 PHP 文件，只读）、同一 warm 缓存目录，
   pre/post 交替各 5 轮 `bench` 中位数：
   `firstQueryMs` **1214 → 1195**（-1.6%，落在 run-to-run 散度 ±45 ms 内）、
   `queryP50Ms` 9→9、`queryP95Ms` 18→18、`queryMaxMs` 21→20、
   `peakRSSMB` 740.4→740.6、`heapInuseMB` 666.2→666.4。channel 交接的成本量不出来。
4. **既有断言不变色**：`cmd/phpls-probe` 原有 ab/score/wire 三套测试全绿（并新增撞号那条，见 §5.2）；
   `go test ./... -count=1` 全绿。`internal/lsp` 双 harness **颜色不变**：
   落地后 `REGRESSION: pass=202 fail=0 xfail=1 xpass=0 todo=0 total=203` /
   `WIRE: pass=199 fail=0 xfail=1 xpass=0 asserted=200 totalCases=203`。
   **对简报的一处更正**：简报给的基线是 `198/199` 与 `195/196`，我在本切片开工时（14:01）复核到的是
   **同一个数**；14:04 同波次另一工单往 `testdata/cases.json` 追加了 4 例（现 203 例），
   数字随之涨到 202/199，**颜色一个没变**（fail=0、xfail=1、xpass=0）。
   本片写集与它们无交集：`grep -rn "phpls-probe" internal/` 空命中，`internal` 不可能被 cmd 侧改动影响。
5. **机检**：`gofmt -l internal cmd` 空，`go build ./...`，`go vet ./...`，全绿。

## 5.1 落地时补的一条弱断言

`wire_test.go` 原有两条防错位测试里，`TestReadReplyNotifiesOnServerRequest` 用的是 **不撞号** 的
`"srv-1"`：把 `readReply` 的 `method == ""` 判据整条删掉它也照过（N2b 实测见下）。
真正会咬人的是撞号——probe 的 id 从 `"1"` 起数，server 反向请求若用整数 id `1`，只比 id 就会
把请求当成响应、全线错位一格。故补 `TestReadReplyIgnoresIdCollidingServerRequest` 钉住这一半。

## 5.2 负控结果（`testdata/agent/results/2026-12-18-probe-drain/negative-controls-drain.{py,txt}`，就地改码 + `md5sum -c` 还原，唯一被改文件 `cmd/phpls-probe/main.go`）

每条跑两套检查：A `go test ./cmd/phpls-probe -count=1 -timeout 60s`；
B `go test ./internal/lsp -run TestRegression -count=1 -v`（双 harness）。
B 在**全部 6 条变异下逐字不变色**（`REGRESSION pass=202 fail=0 xfail=1` / `WIRE pass=199 fail=0 xfail=1`），
符合预期：本片写集不碰 `internal/**`。
同目录另存两份取证：`n1-single-test-red.txt`（N1 的断言级 RED 原文）、
`drain-evidence.txt`（§1 的管道容量/帧尺寸/顺序模拟原始输出、§5 的 pre/post CLI 与 bench 交替配对表）。

| 编号 | 变异 | 预测 | 实测 | 判定 |
| --- | --- | --- | --- | --- |
| N1 | 常驻 reader 不起（`go p.readLoop(...)` → `_ = stdout`） | 新测试必须红（超时死锁）——它就是为这一条存在的 | 整包跑：**60 s 超时 HANG**，转储卡在 `main.go:233 res := <-ch` ← `drain_test.go:54` 的 `initialize`；单跑快哨测试则拿到**断言级 RED**（`n1-single-test-red.txt`）：`drain_test.go:202: probe 未在 20s 内写完 1500 条通知 ⇒ 常驻 reader 没有在消费对端 stdout` | **承重**。整包红形是 HANG 而非断言红：没有 reader 时连 `initialize` 都回不来，测试走不到那条 20 s 看门狗——这恰好说明 §4.2 的"从起进程那刻就在读"是无条件的。端到端同形证据见 §5(2)：改前二进制 60 s 只吐 460 行、零错误 |
| N2 | `readLoop` 废掉 `method != ""` 判据（服务端主动帧改走 id 投递） | 既有 `wire_test.go` 两条防错位断言必须红；否则那两条是恒真空话 | 新测试两条红：`drain_test.go:128 publishDiagnostics 记账 = 0，期望 600`、`drain_test.go:204 等 1500 条通知记账超时`；**`wire_test.go` 两条全绿** | **预测落空一半**：`readLoop` 侧靠 §4.5 的记账断言抓住了（不是靠"不卡"，它确实还读掉了），但 `wire_test` 抓不住——于是补 §5.1 的撞号测试 |
| N2b | `readReply` 废掉 `method == ""` 判据（撞号即当响应） | 新补的撞号测试必须红 | `TestReadReplyIgnoresIdCollidingServerRequest` **RED** | 补上后错位判据两侧都承重；同时坐实 §5.1：原 `srv-1` 那条测的是不撞号，本来就抓不住这一半 |
| N3 | `call` 改成先写帧后挂 `pend`（§4.3 顺序颠倒） | 期望丢响应/永挂 ⇒ 新测试红；若稳定绿如实记等价 | **全绿 ⇒ 等价变异**：写完最后一帧、hover、600/1500 条记账断言全部照过，一次都没丢响应 | **无鉴别力，不计入通过断言数**。原因：server 回帧的窗口是毫秒级，`arm()` 是微秒级，1500 次也撞不上。§4.3 的顺序仍按正确写法保留（零成本），但**不得声称有测试保护它** |
| N4 | `failAll` 不广播死因（只留 `rerr`） | server 崩溃后 `call` 必须永挂 ⇒ 新测试红 | `TestProbeReaderFailureWakesWaiters` **RED（20.01 s 看门狗）**，消息点名"reader 终止时没广播死因（spec §4.4）" | 承重：证明 §4.4 那段不是装饰——少了它，"修好死锁"只是把死锁从管道换成空 channel 永挂 |
| N5 | 只删记账（`notes`/`nbytes` 不再累加，帧照读） | 数据面无差异（预期等价），靠 `notes==600` 反证断言抓住 | 数据面确实等价（不卡、hover 正常返回），但两条**记账断言 RED**（`记账 = 0`） | §4.5 的反证断言承重。"等价"只在**结果面**成立；测试集合层面 N5 可测，故不算等价变异 |

**如实结论**：6 条变异里 5 条被抓住，**N3 是真正的等价变异**——本改动可观测的是
"有没有人在读"、"读到的帧分类对不对"、"死了有没有人收尸"，而**不是**"注册与写帧的先后"。
`arm` 先于 `write` 仍按 §4.3 保留，理由写进注释：它是正确性要求（丢帧窗口一旦被人调大就是永挂），
只是今天的测试证伪不了它。


## 6. 与同波次的关系

`internal/lsp` 正在扩 cases.json（现 199 例）与 publishDiagnostics 相关处理；本片刻意只动 `cmd/phpls-probe/`，
把 §7 那条能力协商缺口**报给那边**而不是顺手改掉，避免两个工单写同一文件。
probe 的读循环修好后，即使 server 仍无条件推送，A/B 批也不会再卡死——两片互不阻塞、可任意顺序落地。

## 7. 已知残留（报而不顺手修）

1. **一致性缺口（移交 `internal/lsp` 工单）**：`onDidOpen`（`internal/lsp/server.go:195-203`）、
   `onDidChange`（`:214-226`）、`onDidClose`（`:247`）、`publishDiagnostics`（`:254-258`）**无条件**推
   `textDocument/publishDiagnostics`，从不查客户端 `initialize` 是否声明了该能力。
   LSP 规范里 `publishDiagnostics` 属 push 型能力，服务端应向"未声明接受"的客户端沉默。
   本片不修（越界 + §3(c) 的理由），但登记在此：它决定了别的客户端会不会撞上同一条洪泛路径。
2. **probe 不作答反向请求**：`classifyFrame` 把带 id 带 method 的帧记为主动帧、不回复。
   当前 server 零反向请求（实测 grep 核实），一旦将来加了（如 `client/registerCapability`），
   probe 会让 server 挂在等响应上——那是另一片的地盘，此处只留注释与计数可见性。
3. **单线程 server 的吞吐下限**：修完只是不死了；600 条 didOpen 仍要走 600 次同步 `loadFull`。
   洪泛期间 probe 写 stdin 会被反压（这是正常背压，不是死锁），A/B 计时里含这段排队成本。
4. **`make test` 覆盖不到本片**：`Makefile` 的 `test` 目标是 `go test ./internal/...`，
   `cmd/phpls-probe` 的三条 drain 测试只在 `go test ./...` 下跑。本 spec 的机检用的是后者；
   要么把 Makefile 改成 `./...`，要么在 `make regress` 里补一行——属另一处写集，此处只登记。
