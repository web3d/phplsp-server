# Spec: 切断接收者链的局部变量自指互递归（chain recursion guard）

Status: 待实现
Date: 2026-12-18
Depends: 无（`internal/semantic` 独立切片；与 `docs/spec-anchor-ast-gate.md` 同波次落地，见 §6）

## 1. 现象（实测，非推断）

一次普通的 `textDocument/references` 直接打死 server 进程。

复现一（真实语料，zentao，只读）：命令集
`testdata/agent/results/2026-12-18-basis-taxonomy/crash-fetchAll-commands.json`
= `didOpen` + `references(module/user/control.php, line 678, char 133)`，锚点是
`$this->view->users = $this->dao->select('*')->…->fetchAll('id');` 的 `fetchAll`。

```
$ phpls-probe query --root ~/PHP/pms-fork --server /tmp/phpls-server-main < crash-fetchAll-commands.json
{"id":"open","method":"textDocument/didOpen","ok":true}
{"error":"EOF","id":"ref","method":"textDocument/references","ms":5011}
{"error":"write |1: broken pipe","id":"s","method":"$/phpls/stats","ms":0}
```

关键取证（`crash-fetchAll.txt`，本次独立复跑一致）：

- `fatal error: stack overflow`，`runtime: goroutine stack exceeds 1000000000-byte limit`；
- 崩溃帧计数 `...4301724 frames elided...`；
- 循环节严格五帧，`fp` 每轮下移：
  `localTypeOf (var.go:435) → localType (var.go:423) → localTypeAt (receiver.go:554) → chainOrigin (receiver.go:311) → resolveExpr (receiver.go:53)`；
- **`off` 全程恒为 `0x4770`**（同一光标），`lo/hi` 恒为 `[0x3c2b, 0x481b)`（同一函数体），
  `word` 长度恒 9 ⇒ 不是"链条太长"，是**同一个变量的不动点**。

后果分级：Go 的 stack overflow 是 **fatal error，不是 panic**，`recover()` 拦不住——
进程直接消失，同一条 stdio 连接上的**所有后续请求**都变成 `broken pipe`。
在 agent 桥场景这意味着一次查询把整个会话打挂，桥只能报 `{"error":"EOF"}`。

复现二（最小化 fixture，可提交、无版权依赖）：10 行 PHP，锚点 `$comments->fetchAll` 的调用位点，
在**含调用锚 AST 闸门修复后的当前工作树**上独立实测：

```
{"error":"EOF","id":"ref","method":"textDocument/references","ms":1417}
fatal error: stack overflow
  internal/semantic.splitTop(...)
  internal/semantic.resolveExpr(..., {ptr, 0x106, 0x120}, 0xd2, ...)
```

触发形态就是 PHP 里极常见的一行：

```php
$comments = new RecBase();
$comments = $comments->fetchAll('revision');   // ← 自指赋值
```

## 2. 根因

`assignment()`（`internal/semantic/var.go:325`）按 NB「就近绑定」语义选取**距光标最近且不晚于光标**
的 `$word =` 右值。自指赋值时它选中的正是这一行自身，右值链的头段又仍是 `$word`，于是

`localTypeOf(word)` → `resolveExpr(rhs)` → `chainOrigin("$word")` → `localTypeAt(word)` → `localType` → `localTypeOf(word)`

以完全相同的入参回到起点。`localTypeOf:433` / `localTypeAt:549` / `chainOrigin:260` 全链**没有任何递归深度或访问集约束**，
`resolveExpr:53` 也无条件把 `$word` 交回 `chainOrigin`，因此没有出口。

互递归的唯一入口边是 **`receiver.go:311`**：`chainOrigin` 里"`$var` 是裸变量名 ⇒ 用局部赋值推断"这一分支。
全仓 `localTypeAt` 只有这一个调用点（`grep` 核实），`chainStep` / `methodReturn` / `staticFactoryReturn`
均不回进 `localTypeAt`——所以守卫只需钉在这一条边上，不需要给整张调用图加深度参数。

## 3. 方案选型

| 方案 | 判定 |
| --- | --- |
| `recover()` 吞掉 | 不可行：Go 栈溢出是 fatal error，`recover` 无效，进程仍死。 |
| 仅加深度上限（如 ≤12） | 能止血但语义错位：合法的多跳链会被误杀，且要凭经验调参；同一不动点仍会白烧 12 层。 |
| 包级计数器 | 否决：`Workspace` / server 是跨请求共享状态，并发下互相污染。 |
| **DFS 灰集（本方案）** | 精确：只切断"正在推断中的同一个变量"；无需魔法常数；顺带修正语义。附带实测结论——今天的调用图只有一条脊柱（`chainStep` 不回进 `chainOrigin`），所以"灰集 vs 永久已访问集"两种写法**不可区分**（负控 N2/N3 全绿），见 §5.1。 |

**语义正当性**：`$x = $x->m()` 这一行本身**不能**告诉你 `$x` 的类型——它的类型取决于 `$x` 更早的绑定。
把这条边判为"推不出"而不是"无限递归"，是更正确而非更宽松的结果。

## 4. 设计

在 `internal/semantic` 引入只跨越递归环的访问集，作为参数贯穿五个函数，**三个公有入口各自新建**：

```go
// chainGuard 记录"本次链解析中正在推断类型的局部变量名"。
// 环只可能从 chainOrigin 的裸 $var 分支重新进入（receiver.go:311），
// 因此只需在这条边上进出记账，无需给整张调用图加深度参数。
type chainGuard map[string]bool
```

- 签名增补 `g chainGuard`：`chainOrigin` / `resolveExpr` / `localTypeAt` / `localType` / `localTypeOf`。
- 入口新建：`Chain`（`receiver.go:14`）、`ReceiverClass`（`receiver.go:68`）、`hoverVar`（`var.go:156`）。
  三处 `g := chainGuard{}`，其内所有 `chainOrigin` / `localTypeOf` 调用透传同一 `g`。
- 记账点唯一，在 `chainOrigin` 的 `$var` 分支：

```go
if strings.HasPrefix(name, "$") && !strings.ContainsAny(name, "->:(") {
    if g[name] {            // 该变量正在被本层之上的调用推断：自指/环形赋值，不再下探
        return nil, false
    }
    g[name] = true
    defer delete(g, name)   // 离开即销账：菱形复用（同变量两条独立分支）仍应各自推断
    return typeToClass(fi, w, nil, localTypeAt(f, fi, w, src, off, name, g)), name != ""
}
```

- 不改任何导出 API 的形状（`ReceiverClass` / `Chain` 对外签名不变），因此 `internal/lsp` 三处调用点零改动，
  与本波次的 AST 闸门改动写集不相交。
- 不做无关清理：`var.go:401` 的 `_ = tokenStart` 等既有异味报而不夹带。

## 5. 验收（已实测，2026-12-18）

落地后基线：`testdata/cases.json` **194 例** / 内部 `REGRESSION pass=193 fail=0 xfail=1` /
线 `WIRE pass=190 fail=0 xfail=1 asserted=191`（增长链 193→194，只增不破；旧例无一变色）。
新增例 `refs-selfrec-cycle-terminates`（fixture `testdata/fixtures/selfrec.php`，声明锚 `fetchAll`）
断三条落点 `basis=anchor / fail-open / fail-open` 并 `notContains` typed/family/whole-word。

1. **崩溃消失**：`selfrec.php` 在守卫前后对撞实测——
   改前 `{"error":"EOF","ms":1363}` + 后续请求 `broken pipe` + stderr `fatal error: stack overflow`；
   改后 `ms=0 n=3` 正常返回，`$/phpls/stats` 连接仍活、`refSessionsOutstanding=0`。
   zentao 真实复现同样从 `EOF/5011ms` 变为 **453ms 正常返回**。
   zentao 命令集**不在验收内**（专有语料，仅作取证基线，仓库不落盘其输出）。
2. **单元回归**（`internal/semantic/chain_guard_test.go`，无 corpus 依赖）：
   自指赋值、跨变量环形互指各一条"必须终止"例；
   另两条"仍须推出类型"例防止守卫过严。
3. **判分面不变色**：既有 193 例双 harness 结果未因本改动改变。
4. **机检**：`go build ./... && go vet ./... && gofmt -l` 干净，`go test ./... -count=1` 全绿。

## 5.1 负控结果（`testdata/agent/results/2026-12-18-recursion-guard/negative-controls-guard.{py,txt}`，改码后 `md5sum` 校验还原）

| 编号 | 变异 | 预测 | 实测 | 判定 |
| --- | --- | --- | --- | --- |
| N1 | 整块删除（无读账/写账/销账） | 崩溃 | 单测 **RED + stack overflow**；线 harness **RED + crash** | 守卫是承重的，新例与单测都有鉴别力 |
| N2 | 只删 `defer delete`（记账变永久） | 未知 | 单测 + `./internal/semantic` 全量 + `./internal/lsp` 全量 **全绿** | **等价变异**：当前 DFS 只有一条脊柱（`chainStep` 不回进 `chainOrigin`），不存在兄弟重入 |
| N3 | 键由 `name` 换成 `len(g)>0`（颗粒度写错） | 期望过度拦截翻红 | **全绿——预测落空** | **等价变异**：同 N2，环上任何时刻 `g` 只有一条，`len(g)>0` 与 `g[name]` 在此路径上不可区分 |
| N4 | 裸 `$var` 分支整体 `return nil,false`（比"过度拦截"更彻底） | 干净链必须红 | `TestGuardDoesNotOverblock` 与 `TestGuardIsPerResolutionNotGlobal` **RED** | 证明那两条"仍须推出类型"的断言不是恒真空话 |

N2/N3 的如实结论：**本改动可观测的只有"守卫存不存在"**，键的颗粒度与销账时机在今天的调用图上门槛不可测。
`defer delete` 仍保留——`g` 的注释声明的是"正在推断中"（visiting），删掉 `delete` 会让这句注释变成假话；
这是让命名与语义一致，不是为未来需求预留。
`TestGuardIsPerResolutionNotGlobal` 的名字主张"每次解析各自一份"，而 N2 表明该主张目前无变异可证伪：
它真正承重的是 N4 那一半（脏解析之后干净解析仍须出类型），测试内注释已按此改写。


## 6. 与同波次改动的关系

调用锚 AST 闸门（`docs/spec-anchor-ast-gate.md`，已落地）让闭包文档在 `references` 路径上**首次获得 AST**，
等于把进入 `internal/semantic` 链解析的流量放大（实测 legacy-cms 单锚 `typedRefQueries` 0→1、14 锚合计 dropped 0→917）。
本守卫必须与它同波次落地：闸门放开后，原先根本不跑的这条边一旦命中自指赋值，就是从"查不到"升级为"打死 server"。

## 7. 已知残留（报而不顺手修）

- `assignment()` 对三元/复杂表达式会切出畸形右值（实测取证里出现过 `word="$idAsKey ? $dao"`）。
  守卫能挡住它引发的递归，但右值切分本身的质量问题属另一切片，本 spec 不扩大范围。
- catch 变量不可解析导致的大面 whole-word 回落（legacy-cms 实测 2,630 hits）属类型推断缺口，另计。
