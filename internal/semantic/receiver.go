package semantic

import (
	"bytes"
	"strings"
	"unicode"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
)

// chainGuard 记录"本次链解析中正在推断类型的局部变量名"。
// 环只可能从 chainOrigin 的裸 $var 分支重新进入（见 docs/spec-chain-recursion-guard.md），
// 因此只需在这条边上进出记账，无需给整张调用图加深度参数。
type chainGuard map[string]bool

// Chain 解析光标处成员访问（`->`/`?->`/`::`）的接收者链，产出成员 Result。
// 覆盖 $this-> / Class:: / (new X)-> / $var-> / f()-> / Class-> / M('t') /
// loadModel('x') 及多段链的 @return / @property / self / static / parent / 裸 return new。
func Chain(fi *index.FileIndex, w *index.Workspace, f *parser.File, src []byte, off int) *Result {
	word, isVar, ws, we, ok := TokenAt(src, off)
	if !ok || isVar {
		return nil
	}
	sep, isStatic, ok := LeftSep(src, ws)
	if !ok {
		return nil
	}
	head := src[chainStart(src, sep):sep]
	segs := splitTop(strings.TrimSpace(string(head)))
	if len(segs) == 0 {
		return nil
	}
	cur, ok := chainOrigin(f, fi, w, src, off, strings.TrimSpace(segs[0]), chainGuard{})
	if !ok || cur == nil {
		return nil
	}
	for _, s := range segs[1:] {
		cur, ok = chainStep(f, fi, w, src, cur, strings.TrimSpace(s), off)
		if !ok || cur == nil {
			return nil
		}
	}
	view := w.Merge(fi, cur)
	r := memberResult(f, fi, w, src, view, cur, word, isStatic, ws, we)
	if r != nil {
		r.RecvQualified = cur.Qualified
	}
	return r
}

// resolveExpr 把一个表达式串（如 `$this->makeUser(0)`、`new X()->m()`）按顶层链折叠为类。
// 供局部变量赋值右值复用链引擎；无法解析时返回 nil。
func resolveExpr(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, off int, expr string, g chainGuard) *index.ClassInfo {
	segs := splitTop(strings.TrimSpace(expr))
	if len(segs) == 0 {
		return nil
	}
	cur, ok := chainOrigin(f, fi, w, src, off, strings.TrimSpace(segs[0]), g)
	if !ok || cur == nil {
		return nil
	}
	for _, s := range segs[1:] {
		cur, ok = chainStep(f, fi, w, src, cur, strings.TrimSpace(s), off)
		if !ok || cur == nil {
			return nil
		}
	}
	return cur
}

// ReceiverClass 解析光标（通常紧跟 `->`/`::` 之后，正在补全成员名）左侧接收者链，返回目标类。
// 供 completion 列出 $var-> / f()-> / new X()-> / M('t')-> 等接收者的成员。
func ReceiverClass(fi *index.FileIndex, w *index.Workspace, f *parser.File, src []byte, off int) (*index.ClassInfo, bool) {
	i := off
	for i > 0 && (src[i-1] == ' ' || src[i-1] == '\t') {
		i--
	}
	for i > 0 && isIdentByte(src[i-1]) { // 跨过已输入的（可能为空的）成员名
		i--
	}
	sep, _, ok := LeftSep(src, i)
	if !ok {
		return nil, false
	}
	head := string(src[chainStart(src, sep):sep])
	segs := splitTop(strings.TrimSpace(head))
	if len(segs) == 0 {
		return nil, false
	}
	cur, ok := chainOrigin(f, fi, w, src, off, strings.TrimSpace(segs[0]), chainGuard{})
	if !ok || cur == nil {
		return nil, false
	}
	for _, s := range segs[1:] {
		cur, ok = chainStep(f, fi, w, src, cur, strings.TrimSpace(s), off)
		if !ok || cur == nil {
			return nil, false
		}
	}
	return cur, true
}

// LeftSep 取成员名左侧的 `->`/`?->`/`::` 分隔符位置（无则 ok=false）。
// sep 是分隔符首字节；isStatic 标记 `::`。供接收者定型与成员位点判定复用。
func LeftSep(src []byte, nameStart int) (sep int, isStatic bool, ok bool) {
	i := nameStart
	for i > 0 && (src[i-1] == ' ' || src[i-1] == '\t' || src[i-1] == '\n' || src[i-1] == '\r') {
		i--
	}
	switch {
	case i >= 2 && src[i-2] == ':' && src[i-1] == ':':
		return i - 2, true, true
	case i >= 2 && src[i-2] == '-' && src[i-1] == '>':
		return i - 2, false, true
	case i >= 3 && src[i-3] == '?' && src[i-2] == '-' && src[i-1] == '>':
		return i - 3, false, true
	}
	return 0, false, false
}

// chainStart 从分隔符向左扫到语句/表达式边界（跳过平衡括号）。
// 换行只在顶格续行处让路：本行首个非空白是 `->`/`?->`/`::` 时说明链是换行写的；
// 否则换行仍是边界——不然上一行的注释文字或无关语句会被卷进链首，整条链解析不出来。
func chainStart(src []byte, sep int) int {
	depth := 0
	i := sep
	for i > 0 {
		c := src[i-1]
		switch {
		case c == ')' || c == ']':
			depth++
		case c == '(' || c == '[':
			if depth == 0 {
				i--
				goto done
			}
			depth--
		case depth == 0 && (c == '=' || c == ';' || c == '{' || c == '}' || c == ','):
			goto done
		case depth == 0 && (c == '\n' || c == '\r'):
			if !leadChainSep(src, i, sep) {
				goto done
			}
		}
		i--
	}
done:
	start := i
	for start < sep && (src[start] == ' ' || src[start] == '\t' || src[start] == '\n' || src[start] == '\r') {
		start++
	}
	// `=>` 是数组键箭头，不是链的一部分：'k' => $o->m() 的链首是 $o（spec §3.5）。
	// `>=`/`==`/`!=` 命中同一分支时，被剥掉的 `>` 属于上一个操作数，链首仍是正确接收者。
	if start < sep && src[start] == '>' {
		start++
		for start < sep && (src[start] == ' ' || src[start] == '\t') {
			start++
		}
	}
	return start
}

// unwrapParenWrap 剥掉**纯包裹**括号：`($v)` → `$v`，`(($s))` → `$s`。
// 判定标准是首尾那对括号之间从不在深度 0 断开，所以 `(a)+(b)` 这类操作数不会被剥；
// `(new X())->m()` 的链首按 chainStart 的走位是 `(new X())`，整对括号确属包裹，剥后得到 `new X`。
// 老 PHP 代码里 `($var)->m()` 与 `$var->m()` 同义（legacy-cms PolicyLogic.php:2152），
// 不剥会让整条链解不出接收者：definition 直接不答，引用侧走 fail-open 漏进兄弟类。
func unwrapParenWrap(seg string) string {
	for i := 0; i < 4; i++ {
		seg = strings.TrimSpace(seg)
		if len(seg) < 3 || seg[0] != '(' || seg[len(seg)-1] != ')' {
			return seg
		}
		inner := seg[1 : len(seg)-1]
		depth := 0
		for j := 0; j < len(inner); j++ {
			switch inner[j] {
			case '(':
				depth++
			case ')':
				depth--
			}
			if depth < 0 || (depth == 0 && j < len(inner)-1) {
				return seg
			}
		}
		if depth != 0 {
			return seg
		}
		seg = inner
	}
	return strings.TrimSpace(seg)
}

// leadChainSep 判断 [from,sep) 的首个非空白内容是否以链分隔符开头（即 `->m()` 顶格续行）。
// 全段空白也算：那正是 `->` 自己顶在行首、分隔符就在 sep 的情形。
func leadChainSep(src []byte, from, sep int) bool {
	k := from
	for k < sep && (src[k] == ' ' || src[k] == '\t' || src[k] == '\n' || src[k] == '\r') {
		k++
	}
	if k >= sep {
		return true
	}
	switch {
	case k+1 < sep && src[k] == '-' && src[k+1] == '>':
		return true
	case k+2 < sep && src[k] == '?' && src[k+1] == '-' && src[k+2] == '>':
		return true
	case k+1 < sep && src[k] == ':' && src[k+1] == ':':
		return true
	}
	return false
}

// splitTop 按顶层 `->`/`?->`/`::` 切分链（括号深度 0 才切）。
func splitTop(s string) []string {
	var segs []string
	depth := 0
	var quote byte
	var cur strings.Builder
	flush := func() {
		if t := strings.TrimSpace(cur.String()); t != "" {
			segs = append(segs, t)
		}
		cur.Reset()
	}
	for i := 0; i < len(s); {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				cur.WriteByte(c)
				if i+1 < len(s) {
					cur.WriteByte(s[i+1])
					i += 2
					continue
				}
			}
			if c == quote {
				quote = 0
			}
			cur.WriteByte(c)
			i++
			continue
		}
		switch {
		case c == '\'' || c == '"':
			quote = c
			cur.WriteByte(c)
			i++
		case (c == '(' || c == '['):
			depth++
			cur.WriteByte(c)
			i++
		case (c == ')' || c == ']'):
			if depth > 0 {
				depth--
			}
			cur.WriteByte(c)
			i++
		case depth == 0 && c == ':' && i+1 < len(s) && s[i+1] == ':':
			flush()
			i += 2
		case depth == 0 && c == '-' && i+1 < len(s) && s[i+1] == '>':
			flush()
			i += 2
		default:
			cur.WriteByte(c)
			i++
		}
	}
	flush()
	return segs
}

// calleeArg 把 `name(args)` 拆成 (name, args, hasArgs)。
func calleeArg(seg string) (string, string, bool) {
	k := strings.IndexByte(seg, '(')
	if k < 0 {
		return strings.TrimSpace(seg), "", false
	}
	name := strings.TrimSpace(seg[:k])
	end := strings.LastIndexByte(seg, ')')
	args := ""
	if end > k {
		args = seg[k+1 : end]
	}
	return name, strings.TrimSpace(args), true
}

// chainOrigin 解析链首段为类。失败后带一次「链首污染」重试（docs/spec-r1-model-prop-injection.md §3.4）：
// chainStart 把 `)` 记为深度++，`if(cond) $this->m()` 这类控制流尾形的 `if(...)` 会整段并进首段，
// 首段解为 `$this` 失败、整链在任何成员上判死（金标位点 module/action/model.php:1350）。
// 只在主解析 miss（nil,false）时取最后一个深度归零 `)` 之后的尾段重解一次；成功路径零改动。
// 尾段必须以 `$` 或 ASCII 标识符字节起头，长度严格缩短 ⇒ 递归必然终止。
func chainOrigin(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, off int, seg string, g chainGuard) (*index.ClassInfo, bool) {
	ci, ok := chainOriginPrimary(f, fi, w, src, off, seg, g)
	if ci != nil || ok {
		return ci, ok
	}
	i := lastTopClose(seg)
	if i < 0 || i+1 >= len(seg) {
		return nil, false
	}
	tail := strings.TrimSpace(seg[i+1:])
	if tail == "" || len(tail) >= len(seg) || !(tail[0] == '$' || isASCIIIdentByte(tail[0])) {
		return nil, false
	}
	return chainOriginPrimary(f, fi, w, src, off, tail, g)
}

// lastTopClose 返回串内最后一个「深度归零」的 `)`/`]` 下标（引号感知，无则 -1）。
func lastTopClose(s string) int {
	depth := 0
	var quote byte
	last := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
			if depth == 0 {
				last = i
			}
		}
	}
	return last
}

// chainOriginPrimary 解析链首段为类（原始判据，无首段重试）。
func chainOriginPrimary(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, off int, seg string, g chainGuard) (*index.ClassInfo, bool) {
	seg = stripLeadKw(seg)
	if seg == "$this" {
		c := enclosingClassInfo(f, fi, w, src, off)
		return c, c != nil
	}
	if seg == "self" || seg == "static" {
		c := enclosingClassInfo(f, fi, w, src, off)
		return c, c != nil
	}
	if seg == "parent" {
		if cur := enclosingClassInfo(f, fi, w, src, off); cur != nil && len(cur.Extends) > 0 {
			return w.ResolveTypeName(fi, cur.Extends[0]), true
		}
		return nil, false
	}
	if strings.HasPrefix(seg, "new ") {
		toks := strings.Fields(seg[4:])
		if len(toks) == 0 {
			return nil, false
		}
		return w.ResolveTypeName(fi, cutCall(toks[0])), true
	}
	name, args, hasArgs := calleeArg(seg)
	// 模型/框架工厂约定
	if ci, ok := conventionClass(name, args, w, fi); ok {
		return ci, true
	}
	if hasArgs {
		// 全局函数调用作接收者：@return / 声明返回 / 裸 return new（按 ns→全局作用域回退）
		if ents, ok := w.LookupFuncScoped(fi, name); ok && len(ents) > 0 {
			ty := ents[0].Type
			if ty == "" {
				ty = funcBodyReturn(f, src, name)
			}
			return typeToClass(fi, w, nil, ty), ty != "" && scalarGuard(ty) != ""
		}
		// 静态工厂 Class::method()
		if i := strings.LastIndex(name, "::"); i >= 0 {
			recv := name[:i]
			meth := name[i+2:]
			return staticFactoryReturn(f, fi, w, src, off, recv, meth), true
		}
		return nil, false
	}
	// 裸类名
	if ci := w.ResolveTypeName(fi, name); ci != nil {
		return ci, true
	}
	// `$var`（简单变量名，非链）：从局部赋值推断类型。
	// 唯一能重新进入本链解析的边——自指/环形赋值（`$x = $x->m()`）在此形成不动点，
	// 实测可烧出 430 万帧栈溢出并打死 server 进程，故先判环再下探。
	if strings.HasPrefix(name, "$") && !strings.ContainsAny(name, "->:(") {
		if g[name] {
			return nil, false
		}
		g[name] = true
		defer delete(g, name)
		return typeToClass(fi, w, nil, localTypeAt(f, fi, w, src, off, name, g)), name != ""
	}
	return nil, false
}

// chainStep 沿链推进一段（方法返回类型 / 属性类型）。
// useOff：链光标位点（与链各段同行，见 chainStart 的 `\n` 截断），供 R1 让位门
// 按"读取位点所在函数"收窄判定（docs/spec-prop-ambiguous-scope.md §2）。
func chainStep(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, cur *index.ClassInfo, seg string, useOff int) (*index.ClassInfo, bool) {
	name, args, hasArgs := calleeArg(seg)
	// 约定 hop（loadModel/M/D 也可出现在链中）
	if ci, ok := conventionClass(name, args, w, fi); ok {
		return ci, true
	}
	view := w.Merge(fi, cur)
	if hasArgs {
		for i := range view.Methods {
			if view.Methods[i].Name == name {
				return methodReturn(f, fi, w, src, cur, &view.Methods[i]), true
			}
		}
		return nil, false
	}
	// 字段段：@property / 声明类型
	for i := range view.Properties {
		if strings.TrimPrefix(view.Properties[i].Name, "$") == name {
			return typeToClass(fi, w, cur, view.Properties[i].Type), true
		}
	}
	// R1 框架约定注入（docs/spec-r1-model-prop-injection.md §3）：
	// 属性视图 miss 后、判死之前，按 `__get`+`loadModel` 宿主 + 类存在 + 让位文本赋值 补出模型类。
	if ci := r1ModelProp(f, fi, w, src, view, cur, name, useOff); ci != nil {
		return ci, true
	}
	return nil, false
}

// methodReturn 解析某方法调用的返回类（@return/声明 → self/static/parent → 裸 return new）。
func methodReturn(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, cur *index.ClassInfo, e *index.Entry) *index.ClassInfo {
	if e.Type != "" {
		return typeToClass(fi, w, cur, e.Type)
	}
	if e.URI == fi.URI {
		if ty := bodyReturn(src, e.NameEnd); ty != "" {
			return typeToClass(fi, w, cur, ty)
		}
	}
	return nil
}

func staticFactoryReturn(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, off int, recv, meth string) *index.ClassInfo {
	var cur *index.ClassInfo
	switch recv {
	case "self", "static":
		cur = enclosingClassInfo(f, fi, w, src, off)
	case "parent":
		if c := enclosingClassInfo(f, fi, w, src, off); c != nil && len(c.Extends) > 0 {
			cur = w.ResolveTypeName(fi, c.Extends[0])
		}
	default:
		cur = w.ResolveTypeName(fi, recv)
	}
	if cur == nil {
		return nil
	}
	view := w.Merge(fi, cur)
	for i := range view.Methods {
		if view.Methods[i].Name == meth {
			return methodReturn(f, fi, w, src, cur, &view.Methods[i])
		}
	}
	return nil
}

// conventionClass 处理 M('table') / D('Class:table') / loadModel('module') 约定。
func conventionClass(name, args string, w *index.Workspace, fi *index.FileIndex) (*index.ClassInfo, bool) {
	arg := unquoteArg(args)
	switch name {
	case "M", "table":
		if cls := tableToClass(arg); cls != "" {
			if ci := w.LookupClass(cls); ci != nil {
				return ci, true
			}
			if ci := w.ResolveTypeName(fi, cls); ci != nil {
				return ci, true
			}
		}
	case "D", "loadModel":
		var cls string
		if name == "D" {
			if k := strings.IndexByte(arg, ':'); k >= 0 {
				cls = arg[:k]
			} else {
				cls = tableToClass(arg)
			}
		} else { // loadModel('x') -> xModel
			cls = arg + "Model"
		}
		if cls != "" {
			if ci := w.LookupClass(cls); ci != nil {
				return ci, true
			}
			if ci := w.ResolveTypeName(fi, cls); ci != nil {
				return ci, true
			}
		}
	}
	return nil, false
}

func unquoteArg(s string) string {
	s = strings.TrimSpace(s)
	if k := strings.IndexByte(s, ','); k >= 0 {
		s = strings.TrimSpace(s[:k])
	}
	return strings.Trim(s, "'\"")
}

// tableToClass 表名 → 驼峰类名：fixture_order -> FixtureOrder。
func tableToClass(t string) string {
	if t == "" {
		return ""
	}
	var b strings.Builder
	up := true
	for _, r := range t {
		if r == '_' {
			up = true
			continue
		}
		if up {
			b.WriteRune(unicode.ToUpper(r))
			up = false
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// typeToClass 把一个类型原文（可能 self/static/parent/标量/限定名）解析为类。
func typeToClass(fi *index.FileIndex, w *index.Workspace, cur *index.ClassInfo, raw string) *index.ClassInfo {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "|&") {
		if !strings.Contains(raw, "|") {
			// 允许单一 `?Foo`
		} else {
			raw = strings.Split(raw, "|")[0]
		}
	}
	raw = strings.TrimPrefix(raw, "?")
	switch strings.ToLower(strings.TrimPrefix(raw, "\\")) {
	case "":
		return nil
	case "$this", "this":
		// NB 口径：@return $this 与 self/static 同级，回指接收者类（fluent builder）。
		return cur
	case "self", "static":
		return cur
	case "parent":
		if cur != nil && len(cur.Extends) > 0 {
			return w.ResolveTypeName(fi, cur.Extends[0])
		}
		return nil
	}
	if scalarGuard(raw) == "" {
		return nil
	}
	return w.ResolveTypeName(fi, raw)
}

// stripLeadKw 去掉链首残留的语句关键字。
func stripLeadKw(seg string) string {
	seg = strings.TrimSpace(seg)
	for {
		low := strings.ToLower(seg)
		for _, kw := range []string{"return", "echo", "print", "if", "elseif", "while", "and", "or", "else"} {
			if strings.HasPrefix(low, kw+" ") {
				seg = strings.TrimSpace(seg[len(kw):])
				break
			}
		}
		// `!` 只出现在左侧；`(` 必须**成对**处理：只吃左侧会把 `return ($v)` 削成 `$v)`，
		// 留下悬空右括号让整条链解不出接收者（spec-agent-protocol-extensions §3.6）。
		if strings.HasPrefix(seg, "!") {
			seg = strings.TrimSpace(strings.TrimLeft(seg, "!"))
			continue
		}
		if strings.HasPrefix(seg, "(") {
			seg = strings.TrimSpace(seg[1:])
			if strings.HasSuffix(seg, ")") {
				seg = strings.TrimSpace(seg[:len(seg)-1])
			}
			continue
		}
		if !strings.HasPrefix(strings.ToLower(seg), "return ") && !strings.HasPrefix(strings.ToLower(seg), "echo ") &&
			!strings.HasPrefix(strings.ToLower(seg), "if ") && !strings.HasPrefix(strings.ToLower(seg), "while ") {
			break
		}
	}
	return seg
}

// memberResult 在合并视图里查成员，构造 Result。
// f/fi/w/src 供 R1 框架约定注入使用（docs/spec-r1-model-prop-injection.md §3）。
func memberResult(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, view *index.ClassView, cur *index.ClassInfo, member string, isStatic bool, ws, we int) *Result {
	if isStatic {
		for i := range view.Consts {
			e := view.Consts[i]
			if e.Name == member {
				return &Result{Kind: KindConstant, Name: member, Class: cur.Name, Doc: e.Doc, Decl: &view.Consts[i], StartByte: ws, EndByte: we}
			}
		}
	}
	for i := range view.Methods {
		if view.Methods[i].Name == member {
			e := view.Methods[i]
			return &Result{Kind: KindMethod, Name: member, Class: cur.Name, Type: scalarGuard(e.Type), Doc: e.Doc, Decl: &view.Methods[i], StartByte: ws, EndByte: we}
		}
	}
	for i := range view.Properties {
		p := view.Properties[i]
		if strings.TrimPrefix(p.Name, "$") == member {
			e := view.Properties[i]
			return &Result{Kind: KindProperty, Name: "$" + member, Class: cur.Name, Type: p.Type, Doc: p.Doc, Decl: &e, StartByte: ws, EndByte: we}
		}
	}
	// R1 框架约定注入（docs/spec-r1-model-prop-injection.md §3）：成员位本身是 magic prop
	// （`$this->gitlab` 词面 hover / definition）时，先于魔术兜底给出模型类宿主。
	if !isStatic {
		if ci := r1ModelProp(f, fi, w, src, view, cur, member, ws); ci != nil {
			e := classEntry(ci)
			return &Result{Kind: KindProperty, Name: "$" + member, Class: cur.Name, Type: ci.Name,
				Doc:       "__get 约定注入：" + ci.Name + "（框架规则 R1，非显式声明）",
				Decl:      e,
				StartByte: ws, EndByte: we}
		}
	}
	// 魔术分发兜底：成员未声明但类定义了 __call/__get（NB 魔法前缀自动识别）。
	if !isStatic {
		for i := range view.Methods {
			if view.Methods[i].Name == "__call" {
				e := view.Methods[i]
				return &Result{Kind: KindMethod, Name: member, Class: cur.Name, Doc: "__call 魔术分派", Decl: &e, StartByte: ws, EndByte: we}
			}
		}
		for i := range view.Properties {
			if view.Properties[i].Name == "__get" {
				e := view.Properties[i]
				return &Result{Kind: KindProperty, Name: "$" + member, Class: cur.Name, Doc: "__get 魔术属性", Decl: &e, StartByte: ws, EndByte: we}
			}
		}
	}
	return nil
}

// localTypeAt 暴露 hoverVar 的局部类型推断给链使用。
func localTypeAt(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, off int, word string, g chainGuard) string {
	lo, hi := 0, len(src)
	if s, e, _, has := f.EnclosingFunc(off); has {
		lo, hi = s, e
	}
	return localType(f, fi, w, src, lo, hi, word, off, g)
}

// bodyReturn 从方法体首句扫返回类型：`return $this`→self；`return new X`→X（唯一时）。
func bodyReturn(src []byte, from int) string {
	open := indexBrace(src, from)
	if open < 0 {
		return ""
	}
	depth := 0
	body := ""
	for i := open; i < len(src); i++ {
		if src[i] == '{' {
			depth++
		} else if src[i] == '}' {
			depth--
			if depth == 0 {
				body = string(src[open+1 : i])
				break
			}
		}
	}
	if body == "" {
		return ""
	}
	var classes []string
	hasThis := false
	for _, ln := range strings.Split(body, "\n") {
		t := strings.TrimSpace(ln)
		if !strings.HasPrefix(t, "return") {
			continue
		}
		if strings.Contains(t, "$this") {
			hasThis = true
		}
		if k := strings.Index(t, "new "); k >= 0 {
			rest := strings.Fields(t[k+4:])
			if len(rest) > 0 {
				classes = append(classes, cutCall(rest[0]))
			}
		}
	}
	if len(classes) == 1 {
		return classes[0]
	}
	if len(classes) == 0 && hasThis {
		return "self"
	}
	return ""
}

// funcBodyReturn 顶层函数体裸 return new 推断。
func funcBodyReturn(f *parser.File, src []byte, name string) string {
	if f == nil {
		return ""
	}
	for _, d := range f.Decls {
		if d.Kind == "function" && d.Name == name {
			return bodyReturn(src, d.StartByte)
		}
	}
	return ""
}

func indexBrace(src []byte, from int) int {
	for i := from; i < len(src); i++ {
		if src[i] == '{' {
			return i
		}
	}
	return -1
}

// cutCall 取 `Foo(...)` / `Foo();` / `(new Foo)` 残留片段里的裸名 Foo
// （切到首个 `(`、`)`、`]`、空格或 `;`）。
// 收 `)`/`]` 是因为链首若写作 `(new Foo)`，stripLeadKw 只剥掉左括号，右括号会粘在类名尾。
func cutCall(tok string) string {
	if p := strings.IndexAny(tok, "( ;)]"); p >= 0 {
		return tok[:p]
	}
	return tok
}

// ---------------------------------------------------------------------------
// R1 框架约定注入（ZenTao baseControl/baseModel::__get → modelByGuess → <prop>Model）
// 设计与判据见 docs/spec-r1-model-prop-injection.md §3。要点：
//   - 让位优先：显式声明/@property 合成（view.Properties）→ 文本赋值（运行期
//     property_exists 转真，__get 不再触发）→ 都不让位才走约定；
//   - 宿主门：合并视图须同时含 `__get` 与 `loadModel`（ZenTaoPHP 基类形状；
//     Think\Model 有 __get 无 loadModel，被挡）；
//   - 类存在门：候选链 `ext<prop>Model → <prop>Model` 经命名空间感知的
//     ResolveTypeName（歧义= nil= 不猜）；
//   - cur 的类体必须在当前文档内（跨文件 cur 拿不到身体、无法证明让位 ⇒ 不猜）。
// f 可能为 nil（扫描态）：需要类体区间时借 src 临时解析、用完即 Close，
// 绝不裸解引用 AST（docs/spec-hover-nil-ast.md）。
// ---------------------------------------------------------------------------

// r1ModelProp 按框架约定把 `$this-><prop>` 推断为模型类；任一判据不满足返回 nil。
// useOff：读取位点偏移（成员词起点或光标位），让位门据此收窄到函数作用域
// （docs/spec-prop-ambiguous-scope.md §2）。
func r1ModelProp(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, view *index.ClassView, cur *index.ClassInfo, prop string, useOff int) *index.ClassInfo {
	if cur == nil || fi == nil || w == nil || view == nil || len(src) == 0 || !isPlainIdent(prop) {
		return nil
	}
	if cur.URI != fi.URI { // 类体不在当前文档：让位不可证，不猜
		return nil
	}
	// 宿主门：`__get` + `loadModel` 齐备才是框架注入形状
	if !hasViewMethod(view, "__get") || !hasViewMethod(view, "loadModel") {
		return nil
	}
	// 让位：视图内已有声明/注解合成（含继承，baseObject 的 65 条 @property 在列）
	for i := range view.Properties {
		if strings.TrimPrefix(view.Properties[i].Name, "$") == prop {
			return nil
		}
	}
	// 让位：文本赋值 `$this->prop =`（动态赋值后 property_exists 转真 ⇒ __get 不再走）。
	// 判定窗口按读取位点收窄到函数作用域（docs/spec-prop-ambiguous-scope.md §2.1）：
	// 同函数赋值 / 类内任意引用赋值 / 构造器·初始化方法赋值 ⇒ 弃权；
	// 兄弟普通方法的赋值不再连坐其他方法读取；函数作用域定位失败退整个类体窗口。
	lo, hi := classBodyRange(f, src, cur)
	if r1AssignYields(f, src, cur, lo, hi, useOff, prop) {
		return nil
	}
	// 类存在门 + 候选链（本 fork 实测仅 `ext<prop>Model`/`<prop>Model` 两级有实例，
	// appName 前缀候选词法不可知且 0 实例，不做）。
	lower := strings.ToLower(prop)
	for _, cand := range []string{"ext" + lower + "Model", lower + "Model"} {
		if ci := w.ResolveTypeName(fi, cand); ci != nil && ci.Qualified != cur.Qualified {
			return ci
		}
	}
	return nil
}

func hasViewMethod(view *index.ClassView, name string) bool {
	for i := range view.Methods {
		if view.Methods[i].Name == name {
			return true
		}
	}
	return false
}

// isPlainIdent PHP 成员名（ASCII 标识符，不含 `$`）：R1 只处理干净名字。
func isPlainIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			continue
		}
		if i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

func isASCIIIdentByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// classBodyRange 取 cur 在本类的声明区间（让位扫描窗口）；f==nil 借 src 临时解析。
// 定位失败退整个 src（保守多让位 = 宁缺勿错）。
func classBodyRange(f *parser.File, src []byte, cur *index.ClassInfo) (int, int) {
	if f == nil {
		if pf, err := parser.Parse(src); err == nil && pf != nil {
			defer pf.Close()
			f = pf
		}
	}
	if f != nil {
		for _, d := range f.Decls {
			switch d.Kind {
			case "class", "interface", "trait", "enum":
			default:
				continue
			}
			if d.Name == cur.Name && cur.NameStart >= d.StartByte && cur.NameStart < d.EndByte {
				return d.StartByte, d.EndByte
			}
		}
		for _, d := range f.Decls {
			switch d.Kind {
			case "class", "interface", "trait", "enum":
			default:
				continue
			}
			if d.Name == cur.Name {
				return d.StartByte, d.EndByte
			}
		}
	}
	return 0, len(src)
}

// thisPropAssigned 在 src[lo:hi] 内找 `$this->prop` 紧跟 `=` 的文本赋值
//（排除 `==`/`=>`；prop 右邻须非标识符字节，防 `$this->taskId =` 误伤 `task`）。
// 命中含字符串/注释里的同形文本——那是保守让位（不答），方向安全。
func thisPropAssigned(src []byte, lo, hi int, prop string) bool {
	if lo < 0 {
		lo = 0
	}
	if hi > len(src) {
		hi = len(src)
	}
	needle := []byte("$this->" + prop)
	for i := lo; i+len(needle) <= hi; {
		k := bytes.Index(src[i:hi], needle)
		if k < 0 {
			return false
		}
		p := i + k + len(needle)
		i = p
		if p < len(src) && isIdentByte(src[p]) {
			continue // 更长名字的共享前缀
		}
		q := p
		for q < hi && (src[q] == ' ' || src[q] == '\t' || src[q] == '\n' || src[q] == '\r') {
			q++
		}
		if q < hi && src[q] == '=' && (q+1 >= hi || (src[q+1] != '=' && src[q+1] != '>')) {
			return true
		}
	}
	return false
}

// r1AssignYields R1 让位文本赋值判定（docs/spec-prop-ambiguous-scope.md §2.1，规则编号即注释编号）：
//  1. useOff 所在函数 F 内有 `$this->prop =` ⇒ 弃权（同函数赋值，负控核心）；
//  2. 类体窗口内任意位置有引用赋值 `$this->prop =& …` ⇒ 弃权（引用跨作用域生效，文本不可定位失效点）；
//  3. 构造器/初始化方法（__construct/initialize/init/与类同名）区间内有赋值 ⇒ 全类弃权
//     （框架生命周期先于任何读取执行；r1 spec §6 T4 的 init() 形态由本条保持绿）；
//  4. 其余跨方法普通赋值 ⇒ 不让位（本次收窄的增量）；
//  5. F 定位失败（useOff 不在任何函数内，或 f==nil 且临时解析失败）⇒ 退回整个类体窗口
//     （现行为，保守多让位）。
// 闭包/匿名函数无独立作用域（parser 只建 method/顶层 function），折叠进外层 F ⇒ 同函数判据
// 天然覆盖"方法内闭包赋值压方法内读取"，方向保守。
func r1AssignYields(f *parser.File, src []byte, cur *index.ClassInfo, lo, hi, useOff int, prop string) bool {
	if f == nil { // 扫描态：借 src 临时解析，用完即 Close（与 classBodyRange 同构，绝不裸解 nil AST）
		if pf, err := parser.Parse(src); err == nil && pf != nil {
			defer pf.Close()
			f = pf
		}
	}
	if flo, fhi, _, ok := f.EnclosingFunc(useOff); ok {
		if thisPropAssigned(src, flo, fhi, prop) {
			return true
		}
		if thisPropRefAssigned(src, lo, hi, prop) {
			return true
		}
		for i := range f.Decls {
			d := &f.Decls[i]
			switch d.Kind {
			case "class", "interface", "trait", "enum":
			default:
				continue
			}
			if d.StartByte < lo || d.EndByte > hi {
				continue
			}
			for _, m := range d.Members {
				if m.Kind == "method" && r1InitMethodName(m.Name, d.Name) &&
					thisPropAssigned(src, m.StartByte, m.EndByte, prop) {
					return true
				}
			}
		}
		return false
	}
	return thisPropAssigned(src, lo, hi, prop)
}

// thisPropRefAssigned 在 src[lo:hi] 内找 `$this->prop` 赋值且右值带 `&`
//（`=&` 与 `= &` 两形）——引用绑定的生命周期无法从文本判定，类级弃权。
// 与 thisPropAssigned 同法扫 raw 文本（字符串/注释命中=保守让位）。
func thisPropRefAssigned(src []byte, lo, hi int, prop string) bool {
	if lo < 0 {
		lo = 0
	}
	if hi > len(src) {
		hi = len(src)
	}
	needle := []byte("$this->" + prop)
	for i := lo; i+len(needle) <= hi; {
		k := bytes.Index(src[i:hi], needle)
		if k < 0 {
			return false
		}
		p := i + k + len(needle)
		i = p
		if p < len(src) && isIdentByte(src[p]) {
			continue // 更长名字的共享前缀
		}
		q := p
		for q < hi && (src[q] == ' ' || src[q] == '\t' || src[q] == '\n' || src[q] == '\r') {
			q++
		}
		if q >= hi || src[q] != '=' {
			continue
		}
		r := q + 1
		for r < hi && (src[r] == ' ' || src[r] == '\t' || src[r] == '\n' || src[r] == '\r') {
			r++
		}
		if r < hi && src[r] == '&' {
			return true
		}
	}
	return false
}

// r1InitMethodName 构造器/框架初始化方法名（§2.1-3 名单，写死）：
// __construct、initialize（ThinkPHP 生命周期钩子）、init（T4 已注册的让位形态）、
// 以及与类同名的 PHP4 式旧构造器。
func r1InitMethodName(meth, cls string) bool {
	switch strings.ToLower(meth) {
	case "__construct", "initialize", "init":
		return true
	}
	return cls != "" && meth == cls
}
