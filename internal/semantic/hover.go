// Package semantic 提供 S4 接收者解析与 hover/definition 的语义内核（子集）。
// 采用词法上下文判别（呼应 feature-plan §4 E1 的 4 形状 + E9 同名判别），
// 不依赖完整作用域，够驱动 corpus 上高频的 $this-> / Class:: / new / 全局函数。
package semantic

import (
	"strings"

	"github.com/web3d/phplsp-server/internal/doc"
	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
)

// Kind 标记被解析出的引用形状。
type Kind int

const (
	KindNone Kind = iota
	KindProperty
	KindMethod
	KindClass
	KindFunction
	KindConstant
	// 作用域变量形状（NB hover 词表）：局部变量 / 形参 / 属性声明 / 类常量声明。
	KindLocal
	KindParam
	KindPropDecl
	KindConstDecl
)

// Result 是一次解析产物。
type Result struct {
	Kind      Kind
	Name      string // 成员/函数名；property 含 `$`
	Class     string // 所属类短名（如已知）
	Type      string // 推断类型原文
	Doc       string // docblock 原文
	Decl      *index.Entry
	StartByte int // 引用标识符在源中的起止
	EndByte   int
	// 变量/属性/常量声明 hover 附加信息（对齐 NB 输出串）。
	Owner    string // 属性/常量所属类限定名，或参数所属方法名
	RHS      string // 局部变量赋值右值原文
	Default  string // 属性/参数默认值原文
	Typed    bool   // 参数/属性是否带类型声明或 @var/@param 类型
	Inline   bool   // 局部变量类型来自行内 @var 注解
	ViaDoc   bool   // 参数类型来自 @param 注释（非原生声明）
	Builtin  bool   // PHP 内置函数/常量（stub 表命中）
	TypeFile string // 局部变量推断类型的来源 URI（用于「类型定义于」）
	// RecvQualified 接收者类的限定名，仅链引擎产出填（Class 是短名且直接进 markdown，不能改它）。
	RecvQualified string
}

// Handle 描述光标处的引用上下文。
type Handle struct {
	RecvThis  bool   // $this->
	RecvClass string // 显式类名 / new X
	RecvVar   string // $var->
	Member    string // ->NAME 或 ::NAME 的名字
	IsCall    bool   // 形如 name(  → 方法/函数调用
	IsStatic  bool   // ::
	StartByte int
	EndByte   int
}

// Analyze 从源码 + 光标字节位提取引用 handle。
func Analyze(src []byte, off int) Handle {
	if off <= 0 || off > len(src) {
		return Handle{}
	}
	// 名字向左扩：允许 `$` 起始或字母数字下划线
	i := off
	for i > 0 && isIdentByte(src[i-1]) {
		i--
	}
	j := off
	for j < len(src) && isIdentByte(src[j]) {
		j++
	}
	// 若光标紧贴标识符右侧（如 "foo|"），上面向左扩已取到名字；否则尝试取左邻词。
	name := string(src[i:j])
	if name == "" {
		// 光标在分隔符处，取紧邻左侧的词
		k := off
		for k > 0 && isIdentByte(src[k-1]) {
			k--
		}
		// 需要至少 1 个左邻字节构成词
		if k == off {
			return Handle{}
		}
		_ = k
		return Handle{}
	}

	h := Handle{Member: name, StartByte: i, EndByte: j}
	// 名字右侧是否 `(`（跳过空白）
	h.IsCall = followByte(src, j, '(')

	// 向左找分隔符：`->` `?->` `::` `new ` `$this`
	left := trimRightSpace(src[:i])
	if len(left) >= 2 && string(left[len(left)-2:]) == "::" {
		h.IsStatic = true
		h.RecvClass = wordBefore(left[:len(left)-2])
		return finalizeThis(h)
	}
	if len(left) >= 2 && string(left[len(left)-2:]) == "->" {
		if len(left) >= 3 && left[len(left)-3] == '?' {
			left = trimRightSpace(left[:len(left)-2]) // 去 ?
		} else {
			left = trimRightSpace(left[:len(left)-2])
		}
		tok := lastToken(left)
		switch {
		case strings.HasSuffix(tok, "$this"):
			h.RecvThis = true
		case strings.HasPrefix(tok, "$"):
			h.RecvVar = tok
		default:
			h.RecvClass = tok
		}
		return h
	}
	// `new Class`（含 `new \NS\C`：`\` 不是标识符字节，须把限定名整段回扫出来再找 `new`，
	// 否则 `new \Lib\Widget` 的左邻词是 `Lib`、`new \Exception` 的左邻词是 `\`，都判不出 new，
	// 名字后带 `(` 又会被当成全局函数调用而落空）
	refStart := i
	for refStart > 0 && (isIdentByte(src[refStart-1]) || src[refStart-1] == '\\') {
		refStart--
	}
	if wordBefore(trimNsSep(src[:refStart])) == "new" {
		h.RecvClass = name
		if refStart < i {
			h.RecvClass = string(src[refStart:i]) + name // `\NS\C` 整体，交 ResolveTypeName 精确命中
		}
		h.Member = ""
		h.IsCall = false
		return h
	}
	return h
}

// trimNsSep 从右侧剥掉空白与命名空间分隔符 `\`（`new \Foo` 里 `new` 与类名之间那段）。
func trimNsSep(b []byte) []byte {
	k := len(b)
	for k > 0 {
		switch b[k-1] {
		case ' ', '\t', '\n', '\r', '\\':
			k--
		default:
			return b[:k]
		}
	}
	return b[:k]
}

func finalizeThis(h Handle) Handle { return h }

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func followByte(src []byte, from int, target byte) bool {
	for k := from; k < len(src); k++ {
		if src[k] == ' ' || src[k] == '\t' {
			continue
		}
		return src[k] == target
	}
	return false
}

func trimRightSpace(b []byte) []byte {
	k := len(b)
	for k > 0 && (b[k-1] == ' ' || b[k-1] == '\t' || b[k-1] == '\n' || b[k-1] == '\r') {
		k--
	}
	return b[:k]
}

// wordBefore 取字节切片末尾的完整词（反向扫到非标识符）。
func wordBefore(b []byte) string {
	tok := lastToken(b)
	return tok
}

// lastToken 取末尾的裸类名片段（可能含 `\`），去掉尾部 `)` 之类。
func lastToken(b []byte) string {
	// 先剥掉可能的方法链尾部 `)`（如 $a->b() 之后再 ->c）
	k := len(b)
	if k > 0 && b[k-1] == ')' {
		// 找到匹配左括号前的表达式，简化：退到最近的标识符段
		depth := 0
		for k > 0 {
			k--
			if b[k] == ')' {
				depth++
			} else if b[k] == '(' {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		b = trimRightSpace(b[:k])
	}
	i := len(b)
	for i > 0 && (isIdentByte(b[i-1]) || b[i-1] == '\\') {
		i--
	}
	return string(b[i:])
}

// Resolve 把 Handle 在索引里解析成 Result。
func Resolve(fi *index.FileIndex, w *index.Workspace, f *parser.File, src []byte, h Handle, off int) *Result {
	switch {
	case h.RecvThis && h.Member != "":
		cls := enclosingClassInfo(f, fi, w, src, off)
		if cls == nil {
			return nil
		}
		view := w.Merge(fi, cls)
		if e, ok := findProp(view.Properties, h.Member); ok {
			return &Result{Kind: KindProperty, Name: h.Member, Class: cls.Name, Type: e.Type, Doc: e.Doc, Decl: &e, StartByte: h.StartByte, EndByte: h.EndByte}
		}
		if e, ok := findEntry(view.Methods, h.Member); ok {
			return &Result{Kind: KindMethod, Name: h.Member, Class: cls.Name, Type: e.Type, Doc: e.Doc, Decl: &e, StartByte: h.StartByte, EndByte: h.EndByte}
		}
		return nil
	case h.IsStatic && h.Member != "":
		ci := w.ResolveTypeName(fi, h.RecvClass)
		if ci == nil {
			// 可能是 self/static
			if enclosing := enclosingClassInfo(f, fi, w, src, off); enclosing != nil && (h.RecvClass == "self" || h.RecvClass == "static") {
				ci = enclosing
			}
		}
		if ci == nil {
			// 内建类的静态成员：Class::method / Class::CONST
			if params, ret, doc, ok := builtinMethodResult(h.RecvClass, h.Member); ok {
				_ = params
				r := &Result{Kind: KindMethod, Name: h.Member, Class: shortOf(h.RecvClass), Doc: doc, Builtin: true, StartByte: h.StartByte, EndByte: h.EndByte}
				if sc := scalarGuard(ret); sc != "" {
					r.Type, r.Typed = shortOf(sc), true
				}
				return r
			}
			return nil
		}
		view := w.Merge(fi, ci)
		if e, ok := findEntry(view.Consts, h.Member); ok {
			return &Result{Kind: KindConstant, Name: h.Member, Class: ci.Name, Doc: e.Doc, Decl: &e, StartByte: h.StartByte, EndByte: h.EndByte}
		}
		if e, ok := findEntry(view.Methods, h.Member); ok {
			return &Result{Kind: KindMethod, Name: h.Member, Class: ci.Name, Type: e.Type, Doc: e.Doc, Decl: &e, StartByte: h.StartByte, EndByte: h.EndByte}
		}
		if e, ok := findProp(view.Properties, h.Member); ok {
			return &Result{Kind: KindProperty, Name: h.Member, Class: ci.Name, Type: e.Type, Doc: e.Doc, Decl: &e, StartByte: h.StartByte, EndByte: h.EndByte}
		}
		return nil
	case h.Member == "" && h.RecvClass != "": // new Class
		ci := w.ResolveTypeName(fi, h.RecvClass)
		if ci == nil {
			if doc, ok := builtinClassDoc(h.RecvClass); ok {
				return &Result{Kind: KindClass, Name: shortOf(h.RecvClass), Class: shortOf(h.RecvClass), Doc: doc, Builtin: true, StartByte: h.StartByte, EndByte: h.EndByte}
			}
			return nil
		}
		return &Result{Kind: KindClass, Name: ci.Name, Class: ci.Name, Doc: ci.Doc, Decl: classEntry(ci), StartByte: h.StartByte, EndByte: h.EndByte}
	case h.IsCall && h.RecvClass == "" && h.RecvVar == "" && !h.RecvThis:
		// 全局函数调用 name(  （E9：带 `(` 判函数）；按 PHP 作用域回退当前 ns→全局。
		if ents, ok := w.LookupFuncScoped(fi, h.Member); ok && len(ents) > 0 {
			e := ents[0]
			return &Result{Kind: KindFunction, Name: h.Member, Type: e.Type, Doc: e.Doc, Decl: &e, StartByte: h.StartByte, EndByte: h.EndByte}
		}
		if params, ret, doc, ok := builtinFuncResult(h.Member); ok {
			_ = params
			r := &Result{Kind: KindFunction, Name: h.Member, Doc: doc, Builtin: true, StartByte: h.StartByte, EndByte: h.EndByte}
			if sc := scalarGuard(ret); sc != "" {
				r.Type, r.Typed = shortOf(sc), true
			}
			return r
		}
		return nil
	default:
		// 裸词：优先类（H4），再全局常量（const / define）。
		if ci := w.ResolveTypeName(fi, h.Member); ci != nil {
			return &Result{Kind: KindClass, Name: ci.Name, Class: ci.Name, Doc: ci.Doc, Decl: classEntry(ci), StartByte: h.StartByte, EndByte: h.EndByte}
		}
		if e, ok := w.LookupConstScoped(fi, h.Member); ok {
			return &Result{Kind: KindConstant, Name: h.Member, Doc: e.Doc, Decl: &e, StartByte: h.StartByte, EndByte: h.EndByte}
		}
		// 内建类裸名（Iterator / ArrayObject …）
		if doc, ok := builtinClassDoc(h.Member); ok {
			return &Result{Kind: KindClass, Name: shortOf(h.Member), Class: shortOf(h.Member), Doc: doc, Builtin: true, StartByte: h.StartByte, EndByte: h.EndByte}
		}
		if desc, ok := builtinConstResult(h.Member); ok {
			return &Result{Kind: KindConstant, Name: h.Member, Doc: desc, Builtin: true, StartByte: h.StartByte, EndByte: h.EndByte}
		}
		return nil
	}
}

// classEntry 用 ClassInfo 的声明位置构造一个可跳转的 Entry（definition 用）。
func classEntry(ci *index.ClassInfo) *index.Entry {
	if ci == nil {
		return nil
	}
	return &index.Entry{
		Kind: "class", Name: ci.Name, Qualified: ci.Qualified, URI: ci.URI,
		NameStart: ci.NameStart, NameEnd: ci.NameEnd, StartByte: ci.NameStart, EndByte: ci.NameEnd,
	}
}

// enclosingClassInfo 找包含 off 的 class/interface/trait/enum 声明，并回查其 ClassInfo。
// 若光标不在任何类内（如 classless 的 view/hook 片段），退回到文件级 `@var TYPE $this` 注解宿主类。
//
// f==nil 是扫描态文档：loadLight（server.go:330）建完 FileIndex 即 Close 树，只留 FileIndex+src。
// 此前这里裸 `f.Decls` 是 P0 SIGSEGV 收口点，hover/definition/typeDefinition/completion/
// signatureHelp 五个入口全中（docs/spec-hover-nil-ast.md §1，PANIC-FINDING）。
// 修法是 references 侧同款（spec-anchor-ast-gate.md §2 / anchorDocFor）：借 src 临时解析，
// 树只存活于本次调用、defer Close 立即归还 tree-sitter C 树，绝不回填上层 docState.f；
// 解析失败拿不到树就不猜，落到下面 thisHostType 注解兜底。
func enclosingClassInfo(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, off int) *index.ClassInfo {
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
			if off >= d.StartByte && off < d.EndByte {
				qual := d.Name
				if d.Namespace != "" {
					qual = d.Namespace + "\\" + d.Name
				}
				if ci := w.LookupClass(qual); ci != nil {
					return ci
				}
				if fi != nil {
					if ci, ok := fi.Classes[qual]; ok {
						return ci
					}
				}
				return nil
			}
		}
	}
	if ty := thisHostType(src); ty != "" {
		return w.ResolveTypeName(fi, ty)
	}
	return nil
}

// thisHostType 从文件里 `@var TYPE $this` 注解中提取宿主类名（供 classless 片段解析 $this）。
func thisHostType(src []byte) string {
	for _, ln := range strings.Split(string(src), "\n") {
		if !strings.Contains(ln, "@var") || !strings.Contains(ln, "$this") {
			continue
		}
		fs := strings.Fields(ln)
		for k := 0; k+2 < len(fs); k++ {
			if fs[k] == "@var" && fs[k+2] == "$this" && !strings.HasPrefix(fs[k+1], "@") {
				return fs[k+1]
			}
		}
	}
	return ""
}

func findEntry(xs []index.Entry, name string) (index.Entry, bool) {
	for _, x := range xs {
		if x.Name == name {
			return x, true
		}
	}
	return index.Entry{}, false
}

// findProp 兼容 `->count` 与存储的 `$count`。
func findProp(xs []index.Entry, name string) (index.Entry, bool) {
	if e, ok := findEntry(xs, name); ok {
		return e, true
	}
	return findEntry(xs, "$"+name)
}

// FirstLine 取 docblock 摘要首句（去掉标签行，但 `@description` 例外取正文）。
// 归一逻辑下沉到 doc.Summary（索引期已预归一 Entry.Doc），此处保持原签名兼容调用点。
func FirstLine(block string) string {
	return doc.Summary(block)
}

// HoverAt 端到端：给定源码、光标字节位、单/跨文件索引，产出 Result。
func HoverAt(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, off int) *Result {
	// 光标落在字符串字面量、行注释或普通块注释内：抑制提示（docblock 注解除外，见 InertPos）。
	if InertPos(src, off) {
		return nil
	}
	h := Analyze(src, off)
	// 裸变量 / 属性声明 / 类常量声明：作用域内解析（参数 > 局部 > 属性 > 常量）。
	recv := h.RecvThis || h.RecvVar != "" || h.RecvClass != "" || h.IsStatic
	if !recv {
		if r := hoverVar(f, fi, w, src, off); r != nil {
			return r
		}
	}
	if h.Member == "" && h.RecvClass == "" {
		return nil
	}
	if r := Resolve(fi, w, f, src, h, off); r != nil {
		return r
	}
	// Resolve 未命中：走接收者链引擎（$var-> / f()-> / new X()-> / 多段链 / 工厂约定）。
	return Chain(fi, w, f, src, off)
}
