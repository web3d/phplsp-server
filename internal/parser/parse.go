package parser

import (
	"context"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/php"
)

var language = php.GetLanguage()

// newParser 复用同一个 *sitter.Language。
func newParser() *sitter.Parser {
	p := sitter.NewParser()
	p.SetLanguage(language)
	return p
}

// Parse 解析整个 PHP 源文件为 typed-AST。
// tree-sitter 对语法错误是容错的：产出含 ERROR/MISSING 节点但不报错，
// 因此 error 仅来自底层无法初始化，不代表源码有语法问题。
func Parse(src []byte) (*File, error) {
	p := newParser()
	tree, err := p.ParseCtx(context.Background(), nil, src)
	if err != nil {
		return nil, err
	}
	return buildFile(tree, src), nil
}

// Close 主动释放 tree-sitter 的 C 侧树并断开源引用。
// smacker/go-tree-sitter 用 runtime.SetFinalizer 兜底，但对象只要被 docState 长期持有就永不触发；
// 扫描场景在 BuildFile 把符号拷进 FileIndex 后即可 Close，立即归还 cgo 内存，不必等 GC。
// Close 后该 *File 不可再用（SyntaxErrors/HasSyntaxError 安全返回空）。
func (f *File) Close() {
	if f == nil {
		return
	}
	if f.tree != nil {
		if t, ok := f.tree.(*sitter.Tree); ok {
			t.Close()
		}
		f.tree = nil
	}
	f.src = nil
}

// HasSyntaxError 报告 CST 是否含 ERROR/MISSING 节点（供 S8 诊断使用）。
func (f *File) HasSyntaxError() bool {
	if f == nil || f.tree == nil {
		return false
	}
	return nodeHasError(f.tree.(*sitter.Tree).RootNode())
}

func nodeHasError(n *sitter.Node) bool {
	if n == nil {
		return false
	}
	if t := n.Type(); t == "ERROR" || t == "MISSING" {
		return true
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if nodeHasError(n.NamedChild(i)) {
			return true
		}
	}
	return false
}

// SyntaxError 是一个顶层语法错误节点的字节区间。
// Missing=true 表示 tree-sitter 合成的缺失 token（宽度常为 0）。
type SyntaxError struct {
	StartByte int
	EndByte   int
	Missing   bool
}

// SyntaxErrors 返回 CST 中所有 ERROR/MISSING 节点区间（只取最外层，
// 不递归进 ERROR 子树以免噪声）。供 publishDiagnostics 使用。
func (f *File) SyntaxErrors() []SyntaxError {
	if f == nil || f.tree == nil {
		return nil
	}
	var out []SyntaxError
	collectErrors(f.tree.(*sitter.Tree).RootNode(), &out)
	return out
}

func collectErrors(n *sitter.Node, out *[]SyntaxError) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "ERROR", "MISSING":
		s, e := int(n.StartByte()), int(n.EndByte())
		if e < s {
			e = s
		}
		*out = append(*out, SyntaxError{StartByte: s, EndByte: e, Missing: n.Type() == "MISSING"})
		return
	}
	for i := 0; i < int(n.ChildCount()); i++ {
		collectErrors(n.Child(i), out)
	}
}

// builder 携带源字节，供按偏移切片取节点原文。
type builder struct{ src []byte }

func (b *builder) text(n *sitter.Node) string {
	if n == nil {
		return ""
	}
	s, e := int(n.StartByte()), int(n.EndByte())
	if s < 0 {
		s = 0
	}
	if e > len(b.src) {
		e = len(b.src)
	}
	if s > e {
		return ""
	}
	return string(b.src[s:e])
}

// child 取第一个指定类型的直接子节点（含匿名 token）。
func (b *builder) child(n *sitter.Node, typ string) *sitter.Node {
	if n == nil {
		return nil
	}
	for i := 0; i < int(n.ChildCount()); i++ {
		if c := n.Child(i); c.Type() == typ {
			return c
		}
	}
	return nil
}

// childAny 取第一个类型命中列表任一值的直接子节点。
func (b *builder) childAny(n *sitter.Node, typs ...string) *sitter.Node {
	if n == nil {
		return nil
	}
	for i := 0; i < int(n.ChildCount()); i++ {
		c := n.Child(i)
		for _, t := range typs {
			if c.Type() == t {
				return c
			}
		}
	}
	return nil
}

// children 取所有指定类型的直接子节点。
func (b *builder) children(n *sitter.Node, typ string) []*sitter.Node {
	var out []*sitter.Node
	if n == nil {
		return out
	}
	for i := 0; i < int(n.ChildCount()); i++ {
		if c := n.Child(i); c.Type() == typ {
			out = append(out, c)
		}
	}
	return out
}

// typeName 取类型节点的原文，去前导 `\` 并压缩空白。
func (b *builder) typeName(n *sitter.Node) string {
	if n == nil {
		return ""
	}
	t := strings.TrimSpace(b.text(n))
	t = strings.TrimPrefix(t, "\\")
	return t
}

// typeKinds 是可能出现声明类型的节点类型（属性/参数/返回值）。
var typeKinds = map[string]bool{
	"named_type":          true,
	"primitive_type":      true,
	"optional_type":       true,
	"union_type":          true,
	"intersection_type":   true,
	"disjointed_type":     true,
	"nullable_alias_name": true,
}

// firstTypeChild 返回 n 的第一个类型类子节点（按源序）。
func (b *builder) firstTypeChild(n *sitter.Node) *sitter.Node {
	if n == nil {
		return nil
	}
	for i := 0; i < int(n.ChildCount()); i++ {
		if typeKinds[n.Child(i).Type()] {
			return n.Child(i)
		}
	}
	return nil
}

// siblingAfter 返回 n 在 parent 里紧邻的下一个兄弟节点。
func (b *builder) siblingAfter(parent, n *sitter.Node) *sitter.Node {
	if parent == nil || n == nil {
		return nil
	}
	for i := 0; i < int(parent.ChildCount())-1; i++ {
		if parent.Child(i) == n {
			return parent.Child(i + 1)
		}
	}
	return nil
}

// isDoc 判断 comment 节点是否为 `/** ... */` 形式的 docblock。
func (b *builder) isDoc(n *sitter.Node) bool {
	if n == nil || n.Type() != "comment" {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(b.text(n)), "/**")
}

// buildFile 从 CST 根映射为 *File。
func buildFile(tree *sitter.Tree, src []byte) *File {
	b := &builder{src: src}
	f := &File{src: src, tree: tree}
	root := tree.RootNode()

	pendingDoc := ""
	// 处理可能存在的 braced namespace（declaration_list 直接挂在 program）。
	for i := 0; i < int(root.ChildCount()); i++ {
		c := root.Child(i)
		switch c.Type() {
		case "php_tag", "text_interpolation", "enclosed_string":
			// 跳过标签/嵌入文本
		case "comment":
			if b.isDoc(c) {
				pendingDoc = b.text(c)
			} else {
				pendingDoc = ""
			}
		case "namespace_definition":
			ns := ""
			if nsN := b.child(c, "namespace_name"); nsN != nil {
				ns = b.typeName(nsN)
				f.Namespace = ns
			}
			// 块状命名空间的 body 是 compound_statement（不是 declaration_list）；
			// 兼容某些语法产出 declaration_list 的情况。
			if dl := b.childAny(c, "compound_statement", "declaration_list"); dl != nil {
				b.decls(dl, f, ns)
				pendingDoc = ""
			}
		case "namespace_use_declaration":
			f.Imports = append(f.Imports, b.uses(c)...)
		case "declaration_list":
			b.decls(c, f, "")
			pendingDoc = ""
		case "class_declaration", "interface_declaration", "trait_declaration", "enum_declaration", "function_definition":
			d := b.decl(c, pendingDoc, f.Namespace)
			if d.Name != "" || d.Kind != "" {
				f.Decls = append(f.Decls, *d)
			}
			pendingDoc = ""
		case "const_declaration":
			b.collectTopConst(c, f)
			pendingDoc = ""
		case "expression_statement":
			b.collectDefine(c, f)
			pendingDoc = ""
		}
	}
	return f
}

// decls 遍历一个 declaration_list（类体或块状命名空间），抽顶层声明。
func (b *builder) decls(list *sitter.Node, f *File, ns string) {
	pendingDoc := ""
	for i := 0; i < int(list.ChildCount()); i++ {
		c := list.Child(i)
		switch c.Type() {
		case "comment":
			if b.isDoc(c) {
				pendingDoc = b.text(c)
			} else {
				pendingDoc = ""
			}
		case "class_declaration", "interface_declaration", "trait_declaration", "enum_declaration", "function_definition":
			d := b.decl(c, pendingDoc, ns)
			if d != nil {
				f.Decls = append(f.Decls, *d)
			}
			pendingDoc = ""
		case "namespace_definition":
			if nn := b.child(c, "namespace_name"); nn != nil {
				ns = b.typeName(nn)
			}
			if dl := b.childAny(c, "compound_statement", "declaration_list"); dl != nil {
				b.decls(dl, f, ns)
			}
		case "const_declaration":
			b.collectTopConst(c, f)
			pendingDoc = ""
		case "expression_statement":
			b.collectDefine(c, f)
			pendingDoc = ""
		}
	}
}

// decl 把一个声明节点映射为 *Decl。
func (b *builder) decl(n *sitter.Node, doc, ns string) *Decl {
	if n == nil {
		return nil
	}
	d := &Decl{Doc: doc, Namespace: ns}
	switch n.Type() {
	case "class_declaration":
		d.Kind = "class"
	case "interface_declaration":
		d.Kind = "interface"
	case "trait_declaration":
		d.Kind = "trait"
	case "enum_declaration":
		d.Kind = "enum"
	case "function_definition":
		d.Kind = "function"
	default:
		return nil
	}
	d.StartByte = int(n.StartByte())
	d.EndByte = int(n.EndByte())

	if nameN := b.declName(n); nameN != nil {
		d.Name = strings.TrimSpace(b.text(nameN))
		d.NameStart = int(nameN.StartByte())
		d.NameEnd = int(nameN.EndByte())
	}

	// extends / interfaces
	if bc := b.child(n, "base_clause"); bc != nil {
		d.Extends = b.nameList(bc)
	}
	if cic := b.child(n, "class_interface_clause"); cic != nil {
		d.Implements = b.nameList(cic)
	}

	// 返回类型（function）
	if d.Kind == "function" {
		if rt := b.returnType(n); rt != "" {
			d.Return = rt
		}
		if fp := b.child(n, "formal_parameters"); fp != nil {
			d.Params = b.params(fp)
		}
	}

	// 成员（class/interface/trait）
	if dl := b.child(n, "declaration_list"); dl != nil {
		d.Members = b.members(dl)
		for _, ud := range b.children(dl, "use_declaration") {
			for _, nm := range b.children(ud, "name") {
				d.Traits = append(d.Traits, b.text(nm))
			}
		}
	}
	// enum cases
	if edl := b.child(n, "enum_declaration_list"); edl != nil {
		for _, ec := range b.children(edl, "enum_case") {
			if nm := b.child(ec, "name"); nm != nil {
				d.Cases = append(d.Cases, b.text(nm))
			}
		}
	}
	return d
}

// declName 找声明的名字节点：function 用 child name，类用紧跟关键字的 name。
func (b *builder) declName(n *sitter.Node) *sitter.Node {
	if n == nil {
		return nil
	}
	// class/interface/trait/enum/function 的 name 是第一个名为 "name" 的直接子节点
	for i := 0; i < int(n.ChildCount()); i++ {
		if c := n.Child(i); c.Type() == "name" {
			return c
		}
	}
	return nil
}

// nameList 抽取 extends/implements 后的类型名列表。
func (b *builder) nameList(n *sitter.Node) []string {
	var out []string
	if n == nil {
		return out
	}
	collect := func(m *sitter.Node) {
		switch m.Type() {
		case "name", "qualified_name":
			out = append(out, b.typeName(m))
		}
	}
	for i := 0; i < int(n.ChildCount()); i++ {
		collect(n.Child(i))
	}
	// interface extends 可能包在 "name" 直接子节点，或 namespace_name
	for _, nn := range b.children(n, "namespace_name") {
		out = append(out, b.typeName(nn))
	}
	return out
}

// returnType 取函数/方法 ':' 之后的返回类型原文。
func (b *builder) returnType(n *sitter.Node) string {
	colon := b.child(n, ":")
	if colon == nil {
		return ""
	}
	rt := b.siblingAfter(n, colon)
	return b.typeName(rt)
}

// members 遍历类体 declaration_list，抽 method/property/const + trait use。
func (b *builder) members(list *sitter.Node) []Member {
	var out []Member
	pendingDoc := ""
	for i := 0; i < int(list.ChildCount()); i++ {
		c := list.Child(i)
		switch c.Type() {
		case "comment":
			if b.isDoc(c) {
				pendingDoc = b.text(c)
			} else {
				pendingDoc = ""
			}
		case "method_declaration":
			m := b.method(c, pendingDoc)
			out = append(out, m...)
			pendingDoc = ""
		case "property_declaration":
			out = append(out, b.property(c, pendingDoc)...)
			pendingDoc = ""
		case "const_declaration":
			out = append(out, b.classConst(c, pendingDoc)...)
			pendingDoc = ""
		}
	}
	return out
}

func (b *builder) method(n *sitter.Node, doc string) []Member {
	nm := b.declName(n)
	if nm == nil {
		return nil
	}
	m := Member{
		Kind:      "method",
		Name:      strings.TrimSpace(b.text(nm)),
		Modifiers: b.modifiers(n),
		Doc:       doc,
		Return:    b.returnType(n),
		StartByte: int(n.StartByte()),
		EndByte:   int(n.EndByte()),
		NameStart: int(nm.StartByte()),
		NameEnd:   int(nm.EndByte()),
	}
	if fp := b.child(n, "formal_parameters"); fp != nil {
		m.Params = b.params(fp)
	}
	return []Member{m}
}

func (b *builder) property(n *sitter.Node, doc string) []Member {
	typ := b.typeName(b.firstTypeChild(n))
	mods := b.modifiers(n)
	var out []Member
	for _, pe := range b.children(n, "property_element") {
		vn := b.child(pe, "variable_name")
		if vn == nil {
			continue
		}
		out = append(out, Member{
			Kind:      "property",
			Name:      b.text(vn),
			Type:      typ,
			Modifiers: mods,
			Doc:       doc,
			StartByte: int(pe.StartByte()),
			EndByte:   int(pe.EndByte()),
			NameStart: int(vn.StartByte()),
			NameEnd:   int(vn.EndByte()),
		})
	}
	return out
}

func (b *builder) classConst(n *sitter.Node, doc string) []Member {
	mods := b.modifiers(n)
	var out []Member
	for _, ce := range b.children(n, "const_element") {
		nm := b.child(ce, "name")
		if nm == nil {
			continue
		}
		out = append(out, Member{
			Kind:      "const",
			Name:      b.text(nm),
			Modifiers: mods,
			Doc:       doc,
			StartByte: int(ce.StartByte()),
			EndByte:   int(ce.EndByte()),
			NameStart: int(nm.StartByte()),
			NameEnd:   int(nm.EndByte()),
		})
	}
	return out
}

var modifierKinds = map[string]bool{
	"visibility_modifier": true,
	"final_modifier":      true,
	"abstract_modifier":   true,
	"static_modifier":     true,
	"readonly_modifier":   true,
}

func (b *builder) modifiers(n *sitter.Node) []string {
	var out []string
	for i := 0; i < int(n.ChildCount()); i++ {
		c := n.Child(i)
		if !modifierKinds[c.Type()] {
			continue
		}
		// 包裹节点内含关键字 token（可能是匿名子节点）
		if c.NamedChildCount() == 0 {
			t := strings.TrimSpace(b.text(c))
			if t != "" {
				out = append(out, t)
			}
			continue
		}
		for j := 0; j < int(c.ChildCount()); j++ {
			if t := strings.TrimSpace(b.text(c.Child(j))); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

// params 解析 formal_parameters。
func (b *builder) params(fp *sitter.Node) []Param {
	var out []Param
	for i := 0; i < int(fp.ChildCount()); i++ {
		c := fp.Child(i)
		switch c.Type() {
		case "simple_parameter", "variadic_parameter", "property_parameter":
			out = append(out, b.param(c))
		}
	}
	return out
}

func (b *builder) param(n *sitter.Node) Param {
	p := Param{
		StartByte: int(n.StartByte()),
		EndByte:   int(n.EndByte()),
		Variadic:  n.Type() == "variadic_parameter",
	}
	if tn := b.firstTypeChild(n); tn != nil {
		p.Type = b.typeName(tn)
	}
	if vn := b.child(n, "variable_name"); vn != nil {
		p.Name = b.text(vn)
		p.NameStart = int(vn.StartByte())
		p.NameEnd = int(vn.EndByte())
	}
	if b.child(n, "=") != nil || b.child(n, "default_value") != nil {
		p.Default = true
	}
	if n.Type() == "property_parameter" {
		mods := b.modifiers(n)
		if len(mods) > 0 {
			p.Promoted = strings.Join(mods, " ")
		} else {
			p.Promoted = "public"
		}
	}
	return p
}

// uses 解析 namespace_use_declaration，返回其中所有 use 条目。
func (b *builder) uses(n *sitter.Node) []Use {
	var out []Use
	kind := "normal"
	// use function / use const 由子节点类型标记
	for i := 0; i < int(n.ChildCount()); i++ {
		if c := n.Child(i); c.Type() == "function" || c.Type() == "const" {
			kind = c.Type()
		}
	}
	for _, clause := range b.children(n, "namespace_use_clause") {
		u := Use{Kind: kind}
		for i := 0; i < int(clause.ChildCount()); i++ {
			c := clause.Child(i)
			switch c.Type() {
			case "qualified_name", "namespace_name", "name":
				u.Names = append(u.Names, b.typeName(c))
			case "namespace_aliasing_clause":
				if a := b.child(c, "name"); a != nil {
					u.Alias = b.text(a)
				}
				// 被别名限定的原名
				for _, q := range []*sitter.Node{b.child(c, "qualified_name"), b.child(c, "namespace_name")} {
					if q != nil {
						u.Names = append(u.Names, b.typeName(q))
					}
				}
			}
		}
		if len(u.Names) > 0 || u.Alias != "" {
			out = append(out, u)
		}
	}
	return out
}

func (b *builder) collectTopConst(n *sitter.Node, f *File) {
	for _, ce := range b.children(n, "const_element") {
		if nm := b.child(ce, "name"); nm != nil {
			f.Globals = append(f.Globals, GlobalConst{
				Name:      b.text(nm),
				StartByte: int(nm.StartByte()),
				EndByte:   int(nm.EndByte()),
			})
		}
	}
}

// collectDefine 从 expression_statement 里识别 define('NAME', ...)。
func (b *builder) collectDefine(stmt *sitter.Node, f *File) {
	call := b.findCall(stmt, "define")
	if call == nil {
		return
	}
	args := b.child(call, "arguments")
	if args == nil {
		return
	}
	first := b.child(args, "argument")
	if first == nil {
		return
	}
	name := ""
	if s := b.child(first, "string"); s != nil {
		name = strings.Trim(b.text(s), `"'`)
	} else if s := b.child(first, "encapsed_string"); s != nil {
		name = strings.Trim(b.text(s), `"'`)
	}
	if name != "" {
		f.Globals = append(f.Globals, GlobalConst{
			Name:      name,
			StartByte: int(first.StartByte()),
			EndByte:   int(first.EndByte()),
		})
	}
}

// findCall 在子树里找函数名等于 fname 的 function_call_expression。
func (b *builder) findCall(n *sitter.Node, fname string) *sitter.Node {
	if n == nil {
		return nil
	}
	if n.Type() == "function_call_expression" {
		if fn := b.child(n, "name"); fn != nil && b.text(fn) == fname {
			return n
		}
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if r := b.findCall(n.NamedChild(i), fname); r != nil {
			return r
		}
	}
	return nil
}
