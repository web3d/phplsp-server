票：T-<slice>-<slug>
tier: <C|B|A|D>   effort: <low|off|high>   依赖: <前置票/已就绪接口>

【唯一产出】只创建/修改 `internal/<pkg>/<file>.go`。禁止触碰其它任何文件。禁止 git commit。

【纪律】不要探索仓库、不要 ls/cat/read 其它目录、不要读 vendor 或 pkg/mod。所需事实全在本票。看到本行立刻动手。

【写死的接口】（Tier A 连函数体外壳都给，留 panic("TODO")）
```go
package <pkg>
// types / func 签名逐字给出
```

【已存在的 oracle】`internal/<pkg>/<file>_test.go` 我已写好，是验收标准。
- 严禁修改、放宽、删除任何断言。
- 你的唯一目标：让 `go test ./internal/<pkg>/...` 全 PASS。

【内联的外部事实】（用得到的第三方/框架事实贴全，免读源码）
- tree-sitter 节点类型: ...
- sitter Go API: ...
- LSP 字段语义: ...
- NetBeans 实测行为: ...

【负控向量（写死，跑不过是实现错）】
- 边界1: ...
- 边界2(CJK/代理对/CRLF/tab/未闭合…): ...

【收尾（你自跑并贴原始输出）】
```
cd ~/Go/phpls-go && export PATH=$HOME/.local/go/bin:$PATH
go vet ./internal/<pkg>/... && go test ./internal/<pkg>/... -v
```
