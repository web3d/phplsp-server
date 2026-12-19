# opencode 监控协议（从 xyl-WWW 实战沉淀，迁移到 Go phpls）

> begin_at: 2026-12-17 00:40 +0800
> 来源父会话：`0912cfd6-0a84-8ed8-8005-9006f9041e1e`（cwd `~/PHP/xyl-WWW`，任务原话："后台挂定时任务，每半小时跟踪 opencode 执行情况，若退出则驱动其继续"）。
> 本文只留**可迁移的监控内核**，Go 版按 build/test 重新落地。

## 0. 一句话

监控的价值不在"盯着"，而在**不信模型自述 + 把判据和续跑状态固化到磁盘文件**，让无人值守闭环能自己判定下一步，而不是靠人（或 cron 提示词）的记忆。

## 1. 六条铁律（xyl 用血亏换来的）

| # | 铁律 | xyl 触发它的事故 | Go 版落地 |
|---|---|---|---|
| R1 | **不信自述，信 oracle** | RUN#27 模型谎称"38 行已过、39 行是 `<table>`"，实则 39 行就是挂掉的断言 | 验收只认 `go build ./... && go test ./internal/<pkg>/...`，我自己复跑（已进 watch.sh） |
| R2 | **判据/目标写进文件，别写进 cron 提示词** | 看护 DONE 规则写死 `DONE: phase2-5`，阶段一收口就卡住等人工改提示 | 票面在 `tickets/*.md`；续跑目标、RUN# 在 `.watch/`；心跳脚本读文件不读记忆 |
| R3 | **脱离会话 + 活性证据** | 会话内前台跑被掐断，进程随主控退出不自续 | `dispatch.sh`: `nohup … < /dev/null & disown` + `opencode.pid` + `RUN#` 标记 + `ALREADY_RUNNING` 判活 |
| R4 | **病征驱动自动处置，不靠人记** | RUN#26 明知上轮"输出截断"仍沿用 1.03MB 旧会话，两层防护都落空 | Go 版：一票=新 session（见 §3），从根上避免旧会话病；截断/0写入由 analyze 报给主控 |
| R5 | **退化/空转要可判定** | 弱模型长段呓语、或只 `ls`/`cat` 不写码 | `analyze_run.py`: 统计最近 RUN 块 `LAST_WRITE`/`LAST_TRUNC`；0写入轮=over-exploration→ALERT |
| R6 | **完成要过客观闸门** | 118 用例 mock 全绿仍漏 6 个运行时缺陷 | 位置映射这类**纯函数**，oracle 就是 table-driven 测试（`mapper_test.go` 我写死，opencode 只改实现） |

## 2. 本任务已交付的监控件

```
scripts/dispatch.sh     按票派发（R2/R3/R4：票面驱动、脱离会话、pid守护、RUN计数、DISABLED闸门）
scripts/watch.sh        30min 心跳（R1/R5：build+test oracle + 0写入/截断/停摆检测 → ALERT）
scripts/analyze_run.py  逐 RUN 体检器（R5：解析 run.log 工具事实）
.watch/                 运行态（run.log / opencode.pid / resume_count / DISABLED），已 gitignore
```

心跳每轮输出一行，交给 Monitor：
`LEVEL ts alive=… log_age=…s [RUNS=… LAST_TOOLS=… LAST_WRITE=… LAST_TRUNC=…] recent_go=… <ALERT详情>`

ALERT 触发词：`BUILD_BROKEN` · `TEST_FAIL:<pkg>` · `STALL:0-write-run`（跑了不写码）· `TRUNCATED-run`（输出截断）· `NO_PROGRESS`（无进程且35min无改动）。

## 3. 会话策略差异（为何 Go 版不照搬 xyl 的"续跑轮换"）

xyl 是**长任务反复续跑同一会话**，所以它需要"体积>1.2MB/截断/泄漏/tools>120 → 自动换新 session"这套轮换器。

Go 版按 `docs/execution-granularity.md`：**一票=一个新 session，不 `--continue`**。弱本地模型（128k ctx）编译-修复循环会把报错累积撑爆，故从设计上就不复用会话——**轮换器在这里是多余的**。取而代之：票失败→收紧票面重派一次→仍败主控接手（见 R1 的降级路径）。

## 4. 每票闭环（把 §3 协议跑起来）

```
1) 主控写/收紧 tickets/T-*.md（含：目标、唯一可改文件、内联第三方API事实、已存在的验收测试、
   "不要 commit"、"不要探索、立刻动手"）
2) bash scripts/dispatch.sh tickets/T-*.md      # 脱离、RUN#、pid
3) 心跳自动盯；票超时/交卷后主控【自己复跑】go build && go test（R1，不信交卷）
4) 绿→记录进度；红且 analyze 报 0写入→票面再收紧重派一次；再红→主控接手，记为"本地模型扛不动"证据
```

## 5. 停用与恢复

- 停：`echo "原因" > .watch/DISABLED`（dispatch 见即拒启）。
- 恢复：删该文件。**停用态以磁盘文件为准**（呼应"停自动化要直读底层复核"旧教训），别只信心跳没报。
- 单票杀进程：`kill -9 $(cat .watch/opencode.pid)`（node/opencode 类 SIGTERM 不释放）。
