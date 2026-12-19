# spec：`make regress` 看不见 probe 测试，且基线两行不可见

- begin_at: 2026-12-18 16:23 CST
- 登记来源：`docs/spec-agent-comprehension-roadmap.md` §16.7 第 1 条（"改法是一行，按规矩另立票，本轮未动"）
- 影响面：只改 `Makefile` 的 `test:` 与 `regress:` 两个目标，不动任何 Go 代码、不动 `testdata/`

## 1. 现状缺陷（两条，都实测过）

1. **`Makefile:10` 的 `test:` 只跑 `./internal/...`**，而 `cmd/phpls-probe` 现有测试
   （drain / request-params / ab / score / wire 若干）不在其中。
   ⇒ `make regress` 绿色 ≠ 全仓绿色。本仓此前已有"把 harness 绿当成测量绿"的前科
   （§16.3 stdio 互锁、§16.11 交卷只留一句绿），这条把同类陷阱固化在构建脚本里。
2. **`make regress` 全程看不到基线两行**。`REGRESSION: pass=…` 与 `WIRE: pass=…` 是
   `internal/lsp` 里的 `t.Log` 输出，需要 `-v` 才打印；现在的 `go test ./internal/...` 无 `-v`
   ⇒ 只回一个 `ok`。216 基线（内部 215 / 线上 212、asserted 213）是这个项目的核心账目，
   却不在最常被运行的入口上显示。

## 2. 改法

```make
test:
	$(GO) test ./...
regress: build vet test
	$(GO) test -count=1 -v ./internal/lsp 2>&1 | grep -E 'REGRESSION|WIRE:'
	$(GO) run ./cmd/phpls-server --selftest
```

要点与取舍：

- `./...` 覆盖 `cmd/` 与 `spike/`；实测全仓 `go test ./...` 墙钟 **2.0 s**（probe 1.293 s、
  lsp 1.676 s、semantic 1.483 s，其余 cached/无测试），成本可忽略。
- 新增的 grep 行**故意用非锚定** `REGRESSION|WIRE:`：这两行带 `wire_regress_test.go:152: ` 这类
  文件行号前缀，`grep -E '^REGRESSION'` 会**静默返回空**（§17.2 写过的坑）。
- 用 `grep` 而非 `tee`/`cat` 的副作用是：一行都没匹配到 ⇒ 退出码 1 ⇒ `make regress` 失败。
  这是要的行为——"基线没打印出来"本身就是回归，不该被静默放过。
- `-count=1` 防结果缓存让基线行不重打（本项目已有绕缓存复验的成例）。
- 不新增 `Makefile` 目标、不改 `deps/vendor/golden`，避免与在跑的切片撞写边界。

## 3. 验收

1. `make test` 输出含 `ok github.com/web3d/phpls-go/cmd/phpls-probe`；
2. `make regress` 打印出现 `REGRESSION: pass=215 fail=0 xfail=1 xpass=0 todo=0 total=216`
   与 `WIRE: pass=212 fail=0 xfail=1 xpass=0 asserted=213 totalCases=216 skipped=3 skipNoWire=3 notLocated=0`；
3. 负控：临时把 grep 模式改成一个不存在的串（如 `NOSUCHLINE`）⇒ `make regress` 必须非零退出。
   该负控只动 `Makefile` 一处字符串，跑完逐字还原。
4. 不做的事：不在 `regress` 里塞真语料探针（`testdata/agent` 那套要读私有语料，不进 CI 口）。

## 4. 风险

- 全仓 `./...` 会把 `spike/` 拉进来：实测其两个 cmd 包"no test files"，无影响。
- 若将来 `internal/lsp` 的基线行被改名，本条 grep 会红——那是期望行为（账目化优先于静默）。

## 5. 执行记录（2026-12-18 16:25 CST，红→绿→负控→还原）

| 步骤 | 结果 |
|---|---|
| 改前全仓 `go test ./...`（先验可行性） | 绿，墙钟 **2.0 s**（probe 1.293s / lsp 1.676s / semantic 1.483s） |
| `make regress`（改后） | rc=0，墙钟 **5.2 s**，输出含两行基线原文（`regress_test.go:176` / `wire_regress_test.go:152`）+ `phpls-server selftest ok` + `REGRESS OK` |
| 负控（§3.3）：grep 模式换成 `NOSUCHLINE-ZZ` | **rc=2**，`make: *** [Makefile:18: regress] Error 1` ⇒ 证实"基线没打印"确实会让 regress 失败，不是静默放过 |
| 还原 | `Makefile` md5 `160b006b3301979c8520b08723f56da4`（改前/还原后一致），`git diff --stat Makefile` = 3 insertions / 1 deletion |

环境注：本机 `/tmp` 是接近满的 25G tmpfs，`go test` 需 `TMPDIR`/`GOTMPDIR` 指向
`~/tmp/…` 才不被 `disk quota exceeded` 打断；这是环境问题，未写进 `Makefile`
（`Makefile` 只 `export PATH`，不改运行环境，避免与其它并行棒撞面）。

未动：`deps/build/vet/golden/vendor` 目标、`.PHONY` 列表、任何 Go 代码。
