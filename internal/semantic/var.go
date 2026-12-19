package semantic

import (
	"strings"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
)

// InertPos 判定 off 是否落在「不该响应位置类查询」的文本里：字符串字面量、行注释（`//`、`#`）
// 与普通块注释 `/* */`（人为标注的死代码，编译器忽略、工具也不该当真）。
// `/**` 与 `/*!` 起头的 docblock 例外：其中 `@var Type $x` 是人写给工具读的注解，必须仍可 hover/definition。
// 块注释整体仍要跳过，避免 docblock 里的撇号被误判为字符串起点。
// 见 docs/spec-typed-member-refs.md §3.1。
func InertPos(src []byte, off int) bool {
	if off <= 0 || off >= len(src) {
		return false
	}
	s := string(src)
	i := 0
	for i < len(s) {
		if i == off {
			return false // 落在普通代码位置
		}
		c := s[i]
		switch {
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			doc := i+2 < len(s) && (s[i+2] == '*' || s[i+2] == '!')
			j := strings.Index(s[i+2:], "*/")
			end := len(s)
			if j >= 0 {
				end = i + 2 + j + 2
			}
			if off < end {
				return !doc // docblock 内：非惰性；普通块注释内：惰性
			}
			i = end
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			end := len(s)
			if nl := strings.IndexByte(s[i:], '\n'); nl >= 0 {
				end = i + nl
			}
			if off < end {
				return true
			}
			i = end
		case c == '#':
			if i+1 < len(s) && s[i+1] == '[' { // 属性组，非注释
				i++
				continue
			}
			end := len(s)
			if nl := strings.IndexByte(s[i:], '\n'); nl >= 0 {
				end = i + nl
			}
			if off < end {
				return true
			}
			i = end
		case c == '\'' || c == '"':
			q := c
			j := i + 1
			for j < len(s) {
				if s[j] == '\\' {
					j += 2
					continue
				}
				if s[j] == q {
					j++
					break
				}
				if j == off {
					return true
				}
				j++
			}
			i = j
		default:
			i++
		}
	}
	return false
}

// enclosingFunc 找包含 off 的方法或顶层函数声明，返回可判参数/局部用的信息。
func enclosingFunc(f *parser.File, off int) (params []parser.Param, name string, fs, fe int, ok bool) {
	if f == nil {
		return nil, "", 0, 0, false
	}
	for _, d := range f.Decls {
		for _, m := range d.Members {
			if m.Kind == "method" && off >= m.StartByte && off < m.EndByte {
				return m.Params, m.Name, m.StartByte, m.EndByte, true
			}
		}
		if d.Kind == "function" && off >= d.StartByte && off < d.EndByte {
			return d.Params, d.Name, d.StartByte, d.EndByte, true
		}
	}
	return nil, "", 0, 0, false
}

// IsParam 判定游标处的变量名是否为所在函数的形参（定义应跳签名）。
func IsParam(f *parser.File, off int, word string) bool {
	params, _, _, _, ok := enclosingFunc(f, off)
	if !ok {
		return false
	}
	name := strings.TrimPrefix(word, "$")
	for _, p := range params {
		if strings.TrimPrefix(p.Name, "$") == name {
			return true
		}
	}
	return false
}

// IsPropDecl 判定游标是否正落在某属性声明的名字区间内（属性名是成员名，引用应全工作区匹配）。
func IsPropDecl(f *parser.File, off int, word string) bool {
	if f == nil {
		return false
	}
	d := enclosingType(f, off)
	if d == nil {
		return false
	}
	name := strings.TrimPrefix(word, "$")
	for _, m := range d.Members {
		if m.Kind == "property" && off >= m.NameStart && off < m.NameEnd &&
			strings.TrimPrefix(m.Name, "$") == name {
			return true
		}
	}
	return false
}

// enclosingType 返回包含 off 的 class/interface/trait/enum 声明。
func enclosingType(f *parser.File, off int) *parser.Decl {
	if f == nil {
		return nil
	}
	for i := range f.Decls {
		d := &f.Decls[i]
		switch d.Kind {
		case "class", "interface", "trait", "enum":
			if off >= d.StartByte && off < d.EndByte {
				return d
			}
		}
	}
	return nil
}

// hoverVar 处理裸标识符（变量 `$x` 或类常量声明名 `NAME`）的 hover：
// 属性声明 / 类常量声明 / 形参 / 局部变量。命中返回 Result，否则 nil。
func hoverVar(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, off int) *Result {
	word, isVar, ws, we, ok := TokenAt(src, off)
	if !ok {
		return nil
	}
	name := strings.TrimPrefix(word, "$")

	// 1) 属性声明：off 落在某 property member 的名字区间内；或 off 落在类成员区（非方法体内）
	//    且该类存在同名属性（覆盖属性自身 docblock 里 `@var TYPE $name` 注解 token 的 hover）。
	_, _, _, _, inFunc := enclosingFunc(f, off)
	if d := enclosingType(f, off); d != nil {
		for _, m := range d.Members {
			inRange := off >= m.NameStart && off < m.NameEnd
			annoHit := isVar && !inFunc && m.Kind == "property" &&
				strings.TrimPrefix(m.Name, "$") == name && annotationType(m.Doc, "$"+name) != ""
			if m.Kind == "property" && (inRange || annoHit) {
				r := &Result{Kind: KindPropDecl, Name: "$" + name, Class: d.Name, Owner: qualify(fi, d.Name), StartByte: ws, EndByte: we}
				if ty := annotationType(m.Doc, "$"+name); ty != "" {
					r.Type, r.Typed = ty, true
				} else if def := declDefault(src, m.NameEnd); def != "" {
					r.Default = def
					if sc := scalarLiteralType(def); sc != "" {
						r.Type, r.Typed = sc, true
					}
				}
				return r
			}
			if m.Kind == "const" && off >= m.NameStart && off < m.NameEnd && !isVar {
				return &Result{Kind: KindConstDecl, Name: name, Class: d.Name, Owner: qualify(fi, d.Name), Doc: m.Doc, StartByte: ws, EndByte: we}
			}
			// 方法声明名：hover 展示其 docblock 正文（declared()/contract() 等）。
			if m.Kind == "method" && !isVar && off >= m.NameStart && off < m.NameEnd {
				r := &Result{Kind: KindMethod, Name: m.Name, Class: d.Name, Doc: m.Doc, StartByte: ws, EndByte: we}
				if m.Return != "" {
					r.Type = m.Return
				} else if ty := returnFromDoc(m.Doc); ty != "" {
					r.Type = ty
				}
				return r
			}
		}
	}

	if !isVar {
		return nil
	}

	// 2) 形参：优先于局部（reassigned param 仍是"参数"）。
	params, fname, _, _, fok := enclosingFunc(f, off)
	if fok {
		for _, p := range params {
			if strings.TrimPrefix(p.Name, "$") == name {
				r := &Result{Kind: KindParam, Name: word, Owner: fname, StartByte: ws, EndByte: we}
				if p.Type != "" {
					r.Type, r.Typed = p.Type, true
				} else if ty := paramAnnotation(f, off, word); ty != "" {
					r.Type, r.Typed, r.ViaDoc = ty, true, true
				}
				if p.Default {
					r.Default = "…"
				}
				return r
			}
		}
	}

	// 3) 局部变量：作用域内找 `$name = expr`（顶层则扫描全文件，覆盖 classless 片段）。
	lo, hi := 0, len(src)
	if s, e, _, has := f.EnclosingFunc(off); has {
		lo, hi = s, e
	}
	if inlineTy := inlineVarType(src, lo, hi, word); inlineTy != "" {
		r := &Result{Kind: KindLocal, Name: word, Inline: true, StartByte: ws, EndByte: we}
		r.Type, r.Typed = inlineTy, true
		if cls, _ := chainOrigin(f, fi, w, src, off, "new "+inlineTy, chainGuard{}); cls != nil {
			r.Type, r.TypeFile = cls.Name, cls.URI
		}
		return r
	}
	if rhs, found, inline := assignment(src, lo, hi, off, word); found {
		r := &Result{Kind: KindLocal, Name: word, RHS: rhs, Inline: inline, StartByte: ws, EndByte: we}
		if cls, ty := localTypeOf(f, fi, w, src, lo, hi, word, off, chainGuard{}); cls != nil {
			r.Type, r.Typed, r.TypeFile = cls.Name, true, cls.URI
		} else if ty != "" {
			r.Type, r.Typed = ty, true
		} else if sc := scalarLiteralType(rhs); sc != "" {
			r.Type, r.Typed = sc, true
		}
		return r
	}
	return nil
}

// annotationType 从 docblock 里找 `@var TYPE $name` 或 `@property TYPE $name`。
func annotationType(doc, varName string) string {
	for _, ln := range strings.Split(doc, "\n") {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), "*"))
		if !strings.HasPrefix(t, "@var") && !strings.HasPrefix(t, "@property") {
			continue
		}
		fs := strings.Fields(t)
		if len(fs) >= 3 && fs[2] == varName {
			return fs[1]
		}
		if len(fs) >= 2 && !strings.HasPrefix(fs[1], "$") {
			// `@var TYPE`（无变量名）也接受，用于单属性 docblock
			if strings.HasPrefix(t, "@var") {
				return fs[1]
			}
		}
	}
	return ""
}

// paramAnnotation 在 off 所属方法的 docblock 里找 `@param TYPE $name`。
func paramAnnotation(f *parser.File, off int, word string) string {
	for _, d := range f.Decls {
		for _, m := range d.Members {
			if m.Kind == "method" && off >= m.StartByte && off < m.EndByte {
				return paramFromDoc(m.Doc, word)
			}
		}
		if d.Kind == "function" && off >= d.StartByte && off < d.EndByte {
			return paramFromDoc(d.Doc, word)
		}
	}
	return ""
}

func paramFromDoc(doc, word string) string {
	for _, ln := range strings.Split(doc, "\n") {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), "*"))
		if !strings.HasPrefix(t, "@param") {
			continue
		}
		fs := strings.Fields(t)
		for k := 1; k < len(fs); k++ {
			if fs[k] == word && k >= 2 {
				return fs[1]
			}
		}
		if len(fs) >= 2 && !strings.HasPrefix(fs[1], "$") {
			return fs[1]
		}
	}
	return ""
}

// declDefault 取属性声明名字之后的 `= <expr>`（到 `;` 或行尾），去引号。
func declDefault(src []byte, from int) string {
	rest := string(src[from:])
	eq := strings.IndexByte(rest, '=')
	if eq < 0 {
		return ""
	}
	rhs := strings.TrimSpace(rest[eq+1:])
	if sc := strings.IndexByte(rhs, ';'); sc >= 0 {
		rhs = rhs[:sc]
	}
	if nl := strings.IndexByte(rhs, '\n'); nl >= 0 {
		rhs = rhs[:nl]
	}
	return strings.TrimSpace(rhs)
}

// assignment 在 [lo,hi) 找 `$name =` 的右值，跳过字符串/注释里的同名文本，
// 并选取距光标 off 最近、且在 off 之前的那次赋值（无则取 off 之后首次），
// 复刻 NB 的「就近绑定」语义——否则文件作用域会误命中函数内 `static $res`。
// 返回右值、是否命中、其上方是否有行内 `/* @var TYPE $name */` 注解。
func assignment(src []byte, lo, hi, off int, word string) (string, bool, bool) {
	if hi > len(src) {
		hi = len(src)
	}
	if lo < 0 {
		lo = 0
	}
	seg := string(src[lo:hi])
	// 收集所有「word 后跟单个 `=`」的赋值点（seg 内 `=` 的位置）。
	var eqs []int
	for i := 0; i < len(seg); {
		c := seg[i]
		if c == '\'' || c == '"' {
			i = skipString(seg, i)
			continue
		}
		if (c == '/' && i+1 < len(seg) && seg[i+1] == '/') || (c == '#' && !(i+1 < len(seg) && seg[i+1] == '[')) {
			for i < len(seg) && seg[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(seg) && seg[i+1] == '*' {
			i = skipBlockComment(seg, i)
			continue
		}
		if identByte(c) || c == '$' {
			st := i
			if c == '$' {
				i++
			}
			for i < len(seg) && identByte(seg[i]) {
				i++
			}
			if seg[st:i] == word {
				k := i
				for k < len(seg) && (seg[k] == ' ' || seg[k] == '\t') {
					k++
				}
				if k < len(seg) && seg[k] == '=' &&
					(k+1 >= len(seg) || (seg[k+1] != '=' && seg[k+1] != '>')) {
					eqs = append(eqs, k)
				}
			}
			continue
		}
		i++
	}
	if len(eqs) == 0 {
		return "", false, false
	}
	// 选 off 之前最近者（abs 位置 <= off），否则 off 之后首个。
	pick := -1
	for _, k := range eqs {
		abs := lo + k
		if abs <= off {
			if pick < 0 || abs > lo+pick {
				pick = k
			}
		}
	}
	if pick < 0 {
		pick = eqs[0]
	}
	tokenStart := lo + pick
	// 回退到该 word token 起点，用于行内注解探测窗口。
	rest := strings.TrimLeft(seg[pick+1:], " \t")
	rhs := rest
	if sc := strings.IndexByte(rhs, ';'); sc >= 0 {
		rhs = rhs[:sc]
	}
	if nl := strings.IndexByte(rhs, '\n'); nl >= 0 {
		rhs = rhs[:nl]
	}
	rhs = strings.TrimSpace(rhs)
	inline := strings.Contains(seg[max(0, pick-80):pick], "@var")
	_ = tokenStart
	return rhs, true, inline
}

// inlineVarType 在 [lo,hi) 找 `@var TYPE $word` 行内/同行注解，返回 TYPE（供局部变量类型）。
func inlineVarType(src []byte, lo, hi int, word string) string {
	for _, ln := range strings.Split(string(src[lo:hi]), "\n") {
		if !strings.Contains(ln, "@var") || !strings.Contains(ln, word) {
			continue
		}
		fs := strings.Fields(ln)
		for k := 0; k+2 < len(fs); k++ {
			if fs[k] == "@var" && fs[k+2] == word && !strings.HasPrefix(fs[k+1], "@") {
				return strings.TrimPrefix(fs[k+1], "\\")
			}
		}
	}
	return ""
}

// localType 推断局部变量的类类型（字符串）。见 localTypeOf。
func localType(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, lo, hi int, word string, off int, g chainGuard) string {
	if cls, ty := localTypeOf(f, fi, w, src, lo, hi, word, off, g); cls != nil {
		return cls.Name
	} else if ty != "" {
		return ty
	}
	return ""
}

// localTypeOf 解析局部变量赋值右值的链（支持 $this->m() / new X()->m() / f()->m() 等），
// 命中类返回其 ClassInfo；行内 @var 注解退化返回类型名。二者皆无返回 (nil, "")。
func localTypeOf(f *parser.File, fi *index.FileIndex, w *index.Workspace, src []byte, lo, hi int, word string, off int, g chainGuard) (*index.ClassInfo, string) {
	if rhs, found, _ := assignment(src, lo, hi, off, word); found {
		if cls := resolveExpr(f, fi, w, src, off, rhs, g); cls != nil {
			return cls, ""
		}
	}
	// 赋值右值不可解析：退回到行内 `@var TYPE $word` 注解。
	if it := inlineVarType(src, lo, hi, word); it != "" {
		if cls, _ := chainOrigin(f, fi, w, src, off, "new "+it, g); cls != nil {
			return cls, ""
		}
		return nil, shortOf(it)
	}
	return nil, ""
}

// returnType 查某类方法的 @return / 声明返回类型；self 需调用方类名（简化：直接返回原名）。
func returnType(w *index.Workspace, fi *index.FileIndex, recv, meth string) string {
	ci := w.ResolveTypeName(fi, recv)
	if ci == nil {
		return ""
	}
	view := w.Merge(fi, ci)
	for _, m := range view.Methods {
		if m.Name == meth {
			return scalarGuard(m.Type)
		}
	}
	return ""
}

// scalarGuard 过滤标量/void/mixed 等非类返回词。
func scalarGuard(t string) string {
	switch strings.ToLower(strings.TrimPrefix(t, "\\")) {
	case "", "void", "null", "bool", "boolean", "int", "integer", "float", "double", "string", "array", "mixed", "self", "static", "object", "callable", "iterable", "false", "true":
		return ""
	}
	return t
}

// scalarLiteralType 字面量 → 伪类型名。
func scalarLiteralType(expr string) string {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return ""
	}
	c0 := expr[0]
	switch {
	case c0 == '\'' || c0 == '"':
		return "string"
	case c0 == '[':
		return "array"
	case c0 >= '0' && c0 <= '9', (c0 == '-' && len(expr) > 1):
		if strings.ContainsAny(expr, ".eE") && looksFloat(expr) {
			return "float"
		}
		return "int"
	}
	if len(expr) >= 6 && strings.ToLower(expr[:6]) == "array(" {
		return "array"
	}
	switch strings.ToLower(expr) {
	case "true", "false":
		return "bool"
	case "null":
		return "null"
	}
	return ""
}

func looksFloat(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return true
		}
	}
	return false
}

func shortOf(n string) string {
	n = strings.TrimPrefix(n, "\\")
	if i := strings.LastIndexByte(n, '\\'); i >= 0 {
		return n[i+1:]
	}
	return n
}

func qualify(fi *index.FileIndex, name string) string {
	if fi != nil && fi.Namespace != "" {
		return fi.Namespace + "\\" + name
	}
	return name
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// returnFromDoc 取 docblock 里 `@return TYPE` 的类型（跳过标量词）。
func returnFromDoc(doc string) string {
	for _, ln := range strings.Split(doc, "\n") {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), "*"))
		if !strings.HasPrefix(t, "@return") {
			continue
		}
		fs := strings.Fields(t)
		if len(fs) >= 2 {
			return fs[1]
		}
	}
	return ""
}
