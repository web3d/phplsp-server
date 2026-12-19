# 执行颗粒度规划（opencode × 本地模型限制）

> begin_at: 2026-12-17 00:01:30 +0800
> 模型: i5pc/qwen4-35b-a3b-compact（**上下文 131072 / 输出 32768**，本地 0 成本）
> 原则: 一票=一个编译器/测试可独立验收的最小闭环；票间用**新 session**（不 --continue），防上下文累积爆 128k。

## 1. 为什么这样切

- **输出 32k/回合**：单票目标产物 ≤ 2–3 个文件、≤ ~250 行。超过就拆子票（如 parser 拆 types/build/symbols）。
- **输入 128k**：编译-修复循环会把每次 `go build` 报错、读文件的内容累加进上下文。弱模型 + 大文件 = 很快撑爆。所以每票**限定可读文件清单**、**禁止读 >500 行的文件**、**把第三方 API 事实直接写进工单**（不让它去 pkg/mod 翻，也顺带绕开 opencode 的 `external_directory` 权限墙）。
- **oracle 优先**：每票必须以 `go build ./... && go test ./internal/<pkg>/...` 绿收尾；有纯函数的优先让它自写 table-driven 测试（positions/doc），编译器+测试替我们把关。
- **硬片降级**：S3/S4/S9 的语义设计由我出接口 + NetBeans 行为契约，opencode 只填实现；填不对我改 spec 重派，而不是让它自由发挥。

## 2. 票粒度清单（S0→S1 先行）

| 票 | 产出文件 | 行数上限 | 依赖外部 API | oracle | 风险 |
|---|---|---|---|---|---|
| T-S0-server | cmd/phpls-server/main.go | ~90 | 无(纯 stdlib) | build+`--selftest` | 低 |
| T-S0-make | Makefile/CI 微调(我已建骨架，此票仅补 selftest) | ~30 | 无 | `make regress` | 低 |
| T-S1-positions | internal/positions/{mapper.go,mapper_test.go} | ~220 | 无 | `go test` 表驱动(含CJK/代理对/CRLF/tab负控) | 中(纯函数) |
| T-S1-doc | internal/doc/{docblock.go,docblock_test.go} | ~180 | tree-sitter(接口写入票) | go test | 中 |
| T-S1-parser-a | internal/parser/types.go | ~160 | 无 | build | 低 |
| T-S1-parser-b | internal/parser/build.go(CST→typed) | ~250 | tree-sitter(接口写入票) | go test 快照 | 高→拆 |
| T-S1-parser-c | internal/parser/symbols.go | ~150 | 无(用 types) | go test | 中 |
| T-S1-parse | internal/parser/parse.go(入口+增量) | ~140 | tree-sitter | go test | 中 |

parser-b 若单回合撑不住，进一步按节点类别拆（class/method/property 一组、expr/chain 一组）。

## 3. 每票执行协议（我会做的）

```
1) 写 ticket 到 spike/../tickets/T-*.md（含: 目标、允许读的文件、内联的第三方API事实、
   必须自写的测试、收尾命令、"不要 git commit"、"不要改列表外文件"）
2) opencode run -m i5pc/qwen4-35b-a3b-compact --dir ~/Go/phpls-go --title <票> \
     --format json "$(cat tickets/T-*.md)"   # 后台，超时兜底
3) 我独立复跑 go build && go test（不轻信交卷）+ 读 diff
4) 绿→记录，红→按报错收紧工单重派一次；仍红→我接手该票并记为"本地模型扛不动"，
   作为后续是否临时切强模型的证据
```

## 4. 当前进度

- 仓库 infra 已就绪：目录、.gitignore、Makefile、go.mod(仅 tree-sitter)、基线 build 绿。
- vendor 试验失败（tree-sitter cgo 头文件与 vendor 布局冲突），改用模块缓存 + 工单内联 API。
- 真实禅道语料已拷入 `testdata/corpus`（4 文件）、`testdata/fixtures`（5 个解析相关 NB 夹具）。

下一步：派 **T-S0-server** 验证 opencode 端到端链路（无外部 API，最干净的探针），通过后再上 positions。
