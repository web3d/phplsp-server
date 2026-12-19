# Spec: 链式调用后续成员的 hover 缺失（`@return $this` 未回指接收者类）

## 1. 现象取证

真实仓库复现点：`/example/corpora/legacy-cms/app/insurance/Logic/ProductConfigLogic.php:146`

```php
$sm = new AgencySalesman();                                  // :133
$set = $sm->where([...])->getField('agency_id', true);       // :146
```

Kate 中光标停在 **`getField`**（链上后一段）→ hover 返回 "No results"。
链首 `$sm` 与 `where` 本身可正常 hover；只有穿过 `where(...)` 之后的段全部断链。

继承链与声明处：

| 位置 | 内容 |
|---|---|
| `app/insurance/Model/AgencySalesman.php` | `class AgencySalesman extends \Acme\Insurance\Model\Base\AgencySalesman` |
| `app/insurance/Model/Base/AgencySalesman.php` | `class AgencySalesman extends Model`（带 `@property` 注解） |
| `vendor/ThinkPHP/Library/Think/Model.php:2190` | `public function where(...)`，docblock `@return $this`，函数体 `return $this;` |
| `vendor/ThinkPHP/Library/Think/Model.php:1194` | `public function getField($field, $sepa = null)` |

## 2. 根因定位（代码级，非猜测）

链解析走 `internal/semantic/receiver.go`：`Chain` → `chainOrigin` → 逐段 `chainStep` → `methodReturn` → `typeToClass`。

1. `index.BuildFile`（`internal/index/file.go:118-127`）给方法条目定 `Type` 的顺序是
   `m.Return` → `returnFromDoc(m.Doc)` → `inferBodyReturn(...)`。
2. `returnFromDoc`（`file.go:275`）原样返回 `doc.Extract` 的 `L.Returns[0].Type`；
   `parseReturn`（`internal/doc/labels.go:138-144`）取 `strings.Fields` 首词，**不剥离 `$`**。
   ⇒ `where()` 的 `Entry.Type == "$this"`（非空）。
3. 因为 `Entry.Type` 已非空，`inferBodyReturn` 那条会把 `return $this` 归一成 `"self"` 的分支
   （`internal/index/infer.go:70-71`）**永远不会被触发**——跨文件时它本来也拿不到函数体。
4. `methodReturn`（`receiver.go:296-306`）见 `e.Type != ""`，直接 `typeToClass(fi, w, cur, "$this")`。
5. `typeToClass`（`receiver.go:399-424`）的归一 switch 只认 `self` / `static` / `parent`：
   `"$this"` 落到 `scalarGuard("$this")`（`var.go:462`，列表里没有 `$this`，原样返回）→
   `w.ResolveTypeName(fi, "$this")` → **nil**。
6. `chainStep` 返回 `(nil, true)`，`Chain` 见 `cur == nil` 直接 `return nil`
   → 后续段的成员引用类丢失 → hover "No results"。

同类断点（同一根因，顺带修）：
- `chainOrigin` 全局函数接收者分支 `receiver.go:249`，`ty == "$this"` 时同样断。
- `staticFactoryReturn` → `methodReturn`（`:326`）走同一个 `typeToClass`。
- `resolveExpr`（局部变量右值为链，`:53`）走同一个 `chainStep`。

## 3. NetBeans 口径对齐

Java 侧对 `$this` 的处理是把类型回指接收者类，与 `self`/`static` 同级，**不做字符串改名**：

- `server/src/PhpWorkspace.java:1880`：`tn.equals("$this") || tn.equals("self") || tn.equals("static") ...` → 保留接收者（fluent builder）。
- `server/src/PhpWorkspace.java:2392`：`t.startsWith("$this") || t.equals("self") ...` → magic `__call` 返回类型同规则。
- `server/src/PhpLspServer.java:2484`：首个类形 `@return`，`$this`/`self`/`static` 解析为 owner。

⇒ 本次修复只改**类型解析层**，`Entry.Type` 保留注解原文 `"$this"`（显示与持久化口径不变，
旧缓存索引加载后同样生效），不引入索引期字符串归一带来的 hover 措辞漂移。

## 4. 方案设计

```mermaid
flowchart TD
    A["hover getField<br/>off=146"] --> B["Chain: segs = ['$sm', 'where([...])']"]
    B --> C["chainOrigin('$sm')<br/>localTypeAt → AgencySalesman"]
    C --> D["chainStep('where([...])')<br/>view.Methods 命中 where"]
    D --> E["methodReturn: e.Type = '$this'<br/>(returnFromDoc 原文)"]
    E --> F{"typeToClass 归一"}
    F -- 现状 --> G["ResolveTypeName('$this') → nil<br/>✗ 断链 → No results"]
    F -- 修复 --> H["case '$this','this','self','static': return cur<br/>✓ cur = AgencySalesman"]
    H --> I["Merge + memberResult('getField')<br/>✓ hover 命中"]
```

改动点（一处，语义层）：

`internal/semantic/receiver.go` `typeToClass` 的归一 switch 增补 `$this` / `this` 与 `self`/`static` 同臂：

```go
switch strings.ToLower(strings.TrimPrefix(raw, "\\")) {
case "":
    return nil          // 保持旧行为：无类型即断链
case "$this", "this":
    return cur          // 新增：与 self/static 同义（NB PhpWorkspace.java:2392）
case "self", "static":
    return cur
case "parent":
    ...
}
```

说明与边界：
- `""` 单列返回 nil 不改判定：`chainStep:289` 的属性段若 `Type` 为空，旧路径断链，
  并入 `cur` 会把"无类型属性"误判成接收者自身。
- `chainOrigin:249`（全局函数 `@return $this`）此处 `cur == nil`，返回 nil 与今天一致，
  不引入虚假 hover；外层 `scalarGuard(ty) != ""` 守卫继续把关。
- 不动 `scalarGuard`：它同时服务 `var.go:455` 的类型显示判定，改它会把 `$this` 判成标量，
  影响面大于本问题。
- 不动 `doc.parseReturn` / `returnFromDoc`：保留原文 `"$this"` 才能匹配 NB 的显示与
  已落盘索引（IDXVersion=4）的兼容。
- `?->` 与 `::` 链共用 `leftSep`/`chainStep`，一并受益。

## 5. 交付项与验收（已执行）

| # | 交付 | 结果 |
|---|---|---|
| 1 | 复现用例：`testdata/fixtures/fluentthis.php`（`Query::where` 带 `@return $this`，跨文件）+ `fluentuse.php`（`SalesRow extends BaseRow`，`$sm->where([...])->getField(...)`） | 修复前 hover 空、definition 空；修复后两条均命中 |
| 2 | `typeToClass` 增 `$this`/`this` 臂（`receiver.go:409-414`） | 生效 |
| 3 | 永久回归用例 4 条（`hover-/def-/completion-/sig-fluent-returnthis*`）+ 单测 `TestHoverFluentReturnThis` | 已入库 |
| 4 | 回归基线更新 | internal `pass=166 fail=0 xfail=1 xpass=0 total=167`；wire `pass=163 fail=0 xfail=1 xpass=0 asserted=164`（较 162/159 各 +4 例，0 回归） |
| 5 | 倒排等价测试 | `files=30 words=1074 postings=3227 全部命中` |
| 6 | 负控（去掉修复臂重跑） | `hover-fluent-returnthis-crossfile`、`def-fluent-returnthis-crossfile` 与单测转 FAIL ⇒ 用例确有鉴别力。`completion-`/`sig-` 两条在无修复时仍 PASS：completion 落到 `__call` 魔术兜底、signatureHelp 有自身的当前文档回退，它们锁的是契约而非本 bug |
| 7 | 真实仓库验证 | 全仓扫描（~2s）后 `ProductConfigLogic.php:146` 的 `getField` hover 得 `method getField — method of \`AgencySalesman\`` + 注解摘要 |

NB 显示口径核对：`hoverChainMethod` 输出 ```` ```php getField() : mixed``` ```` + `method of \`<receiver FQN>\`` + `, declared in <file>`；
其中 `rm.owner = receiver`（`PhpLspServer.java:1097-1104`：方法沿继承链查，owner 仍是接收者类）。
⇒ Go 侧 `method of \`AgencySalesman\`` 的 owner 取值与 NB 一致；代码围栏与 "declared in" 尾串属既有的
P3 措辞加宽项，不在本次修复范围。


## 6. 不做的事

- 不做索引期 `"$this"` → `"self"` 字符串归一（会改 hover 显示原文、并使旧缓存与新索引口径不一致）。
- 不扩展 `@method` 合成成员的类型归一（`synthFromDoc` 走同一 `typeToClass`，已随本次覆盖）。
- 不引入 GOMEMLIMIT/GOGC 调参（另行立项）。
