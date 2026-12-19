# A/B 成本账本取数规范（costledger.py）

## 为什么

自报数字不可靠：gate-7 预跑会话 `ee0dd9da-8066-5fc5-a55b-f0d61181ce7a` 自报 13 次工具调用，
平台侧 transcript 实际 **14 次**。且 `read_chat_session` 与完成通知都不回传 token 数。
唯一可信取数通路是答题会话自己的 transcript。

## 取数路径

```
~/.qoder-cn/projects/<project-slug>/<sessionId>.jsonl
```

逐行 JSON（每行一条记录）。工具逐行**流式**解析（单文件最大 52MB，禁止整读入上下文），
只输出聚合数字。用法：

```bash
python3 testdata/agent/costledger.py --selftest                          # 断言 gate-7 预跑实测值
python3 testdata/agent/costledger.py --session <sessionId|jsonl路径>      # text 输出
python3 testdata/agent/costledger.py --session <...> --format json
python3 testdata/agent/costledger.py --session <...> --tsv-row task,arm,rep,note   # 账本一行
```

sessionId 按 `~/.qoder-cn/projects/*/<id>.jsonl` 自动定位；**找不到即非零退出，绝不静默返回 0**。

## 字段语义

| 字段 | 位置 | 说明 |
|---|---|---|
| `credits` | assistant 行 `message.usage.credits` | 平台实数，逐 usage 行求和，**可用** |
| `billable` | `message.usage.billable` | 每行是布尔值；工具统计 True 的行数 = **计费轮次数** |
| `context_usage_ratio` | `message.usage.context_usage_ratio` | 每轮上下文占用比，取 max 即**峰值** |
| `tool_use_total` / `tool_use_by_name` | `message.content[].type=="tool_use"` 的 `name` | 平台侧真实工具调用次数与构成 |
| `first_ts` / `last_ts` / `duration_ms` | 各行顶层 `timestamp`（ISO8601 UTC） | 墙钟时长 |
| `input_tokens` / `output_tokens` / `cache_*` | `message.usage` | **恒为 0（平台脱敏），不是用量** |
| `skipped_lines` | — | 坏行计数；非零时照实入注，不许手改 jsonl |

注意：usage 在 `message.usage`，**不是**顶层 `usage`；selftest 跑不过先怀疑解析路径，
不许改期望值（`tool_use_total=14`、`credits=3.8678`、`billable=15`、`ratio=0.32` 为人工核算确认值）。

## 三条禁令

1. **不得**用 `input_tokens` / `output_tokens`（含 cache_*）当用量——平台已脱敏为 0，
   写进账本只会制造假的归零数据。
2. **不得**拿 agent 自报数冒充平台数——自报已被 gate-7 证伪（13 vs 14）。账本里
   `source=platform_jsonl` 只允许来自本工具输出；自报数如需留档另设列并明确标注。
3. **credits 不得折算成 token**——任何汇率换算都是编造。账本 `subagent_tokens` 列
   **固定写 `na_platform_redacted`**，成本轴一律用 `credits`。

## 记账流程（发射前后）

1. **发会话前**：先向 `~/tmp/ab6r/usage.tsv` 预登记一行占位
   （`source=pending`、填 `pre_registered_at`，工具调用/token/时长留空），
   防止会话跑完人忘了记、或事后编数。
2. **交卷后**：用本工具回读该平台 transcript（`--tsv-row task,arm,rep,note`），
   把输出行回填/替换占位行：`tool_uses`、`duration_ms` 取平台实测，
   `subagent_tokens=na_platform_redacted`、`source=platform_jsonl`，
   `pre_registered_at` 保留预登记时刻，`credits` / `billable` / `max_context_usage_ratio`
   等明细以 `--format json` 输出存档在 note 或旁边注记里。
3. 两个时间戳（预登记、回读）都齐了才算一笔完整账。

## 已知边界

- 跨设备会话的 transcript 不在本机 `~/.qoder-cn/projects/` 下时本工具取不到数，
  见脚本 `--session` 报错退出；处理办法见「我没能证明什么」相关讨论（需先同步
  jsonl 到本地再指路径，路径直传模式已支持）。
- `credits` 为 usage 行求和，若平台后续改成行内累计值需重新核对口径。
