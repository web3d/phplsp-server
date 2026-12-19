package lsp

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
	"github.com/web3d/phplsp-server/internal/semantic"
)

// locOf 用某文档 mapper 把字节区间转 Location。目标文件未打开时按需读盘建索引。
func (s *Server) locOf(uri string, start, end int) (Location, bool) {
	if s.docs[uri] == nil {
		s.ensureDoc(uri)
	}
	d := s.docs[uri]
	if d == nil {
		return Location{}, false
	}
	a, b := s.docMapper(uri, d).ByteRange(start, end)
	return Location{URI: uri, Range: Range{
		Start: Position{Line: a.Line, Character: a.Character},
		End:   Position{Line: b.Line, Character: b.Character},
	}}, true
}

// collectRefs 汇总 word 的引用范围。变量限当前函数作用域；其余全工作区。
// rename / documentHighlight / harness 走这条薄壳：自开一个 session 再委派，
// 每请求 session 数与重构前一致（原先由 typedMemberRefs 自开）。
func (s *Server) collectRefs(uri string, off int) map[string][][2]int {
	rs := s.newRefSession()
	defer rs.close()
	return s.collectRefsIn(rs, uri, off)
}

// collectRefsIn 是真正的汇总；rs 由调用方持有，好让 references 一条请求内
// 候选文档缓存与溯源账本同层复用（spec-agent-protocol-extensions §3.2.1 第 3 条）。
func (s *Server) collectRefsIn(rs *refSession, uri string, off int) map[string][][2]int {
	d := s.docs[uri]
	if d == nil {
		return nil
	}
	word, isVar, ws, _, ok := semantic.TokenAt(d.src, off)
	if !ok {
		return nil
	}
	// 惰性位点闸门（spec §3.1）：字符串/行注释/普通块注释内的位置不答任何查询。
	// docblock（`/**`）内的注解仍可答，见 semantic.InertPos。
	if semantic.InertPos(d.src, off) {
		return nil
	}
	out := map[string][][2]int{}
	if isVar && semantic.IsPropDecl(d.f, off, word) {
		// 属性声明名：成员名引用全工作区，匹配 `$name` 声明与 `->name` 访问两类。
		// 走工作区级全局倒排：跨文件不再全文扫 src，evict 模式下也彻底免读盘。
		name := strings.TrimPrefix(word, "$")
		for u, runs := range s.ws.PropRuns(name) {
			if len(runs) > 0 {
				rs.markFile(u, runs, basisWholeWord)
				out[u] = runs
			}
		}
		return out
	}
	if isVar {
		lo, hi := 0, len(d.src)
		if fs, fe, _, has := d.f.EnclosingFunc(off); has {
			lo, hi = fs, fe
			runs := semantic.FindIdentRuns(d.src, lo, hi, word)
			rs.markFile(uri, runs, basisWholeWord)
			out[uri] = runs
			return out
		}
		// 文件作用域变量：跨函数仅计入声明了 `global $var` 的别名。
		if runs := semantic.FileScopeVarRuns(d.f, d.src, strings.TrimPrefix(word, "$")); len(runs) > 0 {
			rs.markFile(uri, runs, basisWholeWord)
			out[uri] = runs
		}
		return out
	}
	// 非变量整词引用。先过关键字/成员位点两道判定（spec §3.2、§3.3），
	// 全局标识符（类名/函数名/常量名）仍走整词面——NB 刻意的 "right reach" 不在此分叉。
	_, _, memberPos := semantic.LeftSep(d.src, ws)
	if memberPos && word == "class" {
		return nil // `Foo::class` 是取限定名的魔术常量，不是可查引用的符号
	}
	if !memberPos && refKeywordAt(word) {
		s.keywordRefRejects++
		return nil
	}
	if host, ok := s.memberHost(rs, uri, d, off, ws, word); ok {
		if refs := s.typedMemberRefsIn(rs, uri, off, word, host); refs != nil {
			return refs
		}
		// 只有"类规模超限、族闭包算不动"这一条会返回 nil（typedRefSkipped 已计数），
		// 此处回退整词面（basis 记为 whole-word 的 (b) 类）。候选条数/文件数超限不再走到这里：
		// 过滤改为有界执行，未判定的成员位点带着 basis=budget-unjudged 留在结果里
		// （docs/spec-typedref-budget.md §3.1）。
	}
	for u, runs := range s.ws.RunsOf(word) {
		if len(runs) > 0 {
			rs.markFile(u, runs, basisWholeWord)
			out[u] = runs
		}
	}
	return out
}

// --- references ---

type refParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
	Context  struct {
		IncludeDeclaration bool `json:"includeDeclaration"`
	} `json:"context"`
	// Phpls 是请求侧的非标准过滤位（spec-agent-protocol-extensions §3.3，落地片
	// docs/spec-request-side-filters.md §2.1）。指针 + 值域只有 "first"：
	// 读不懂（nil / 未知取值）＝完全按不带处理，一个字节不改既有行为。
	// 今天所有已存在的客户端发的就是这个形状（缺键）。
	Phpls *reqFilter `json:"_phpls"`
}

// reqFilter 是标准 references params 里唯一被读取的非标准键容器。
// 新增字段要另立 spec 并自带调用方证据（spec-request-side-filters §7 风险 1），
// `kind`/`host`/`limit` 之类一律走 §3.1 自定义出口，不许从这里进标准入口。
type reqFilter struct {
	Scope string `json:"scope,omitempty"`
}

// wantFirst 只有显式 scope=="first" 才为真；其余一律 false（＝不收窄）。
// 大小写敏感、不 trim、不做别名表：members 出口同口径（members.go 的 mp.Scope == "first"），
// 两片行为分叉比"错误不报"更贵（spec §2.1 收窄 2/3、§2.4）。
func (f *reqFilter) wantFirst() bool { return f != nil && f.Scope == "first" }

func (s *Server) onReferences(p json.RawMessage) (any, error) {
	var rp refParams
	if err := json.Unmarshal(p, &rp); err != nil {
		return nil, err
	}
	// 未知取值不报错、静默忽略（§2.4 选定），但累计可见（§2.4 登记的代价面）：
	// 非空且 != "first" 的 scope 值计一次，进程累计、无逐响应归因（§4 第 2 条不做）。
	if rp.Phpls != nil && rp.Phpls.Scope != "" && !rp.Phpls.wantFirst() {
		s.refsScopeUnknown++
	}
	uri := rp.TextDocument.URI
	d := s.docs[uri]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(rp.Position.Line, rp.Position.Character)
	return s.references(uri, off, rp.Phpls), nil
}

// references 装配结果集。f（请求侧过滤位）只影响"哪些条目进响应"，
// 不参与任何一条落点的判定（spec §2.2：过滤是视图裁剪，不是判定输入）。
// 过滤落在装配循环内、locOf 之前（§1.4）：collectRefsIn 被 rename/highlight 共用，
// 那三条出口绝不允许受 scope 影响（§1.3 红线），故这里不收 *reqFilter 下沉。
func (s *Server) references(uri string, off int, f *reqFilter) []Location {
	firstOnly := f.wantFirst()
	rs := s.newRefSession() // 与 §3.2.1 同层：一次请求一条 session，溯源账本随它释放
	rs.enableTrace()
	defer rs.close()
	var res []Location
	for u, runs := range s.collectRefsIn(rs, uri, off) {
		if firstOnly && isDependencyURI(u) {
			// 计数在丢弃前（§2.3：删了东西就要说得出来；§4 第 5 条：不计 TypedRefDropped）。
			s.refsScopeFiltered += len(runs)
			continue
		}
		for _, r := range runs {
			loc, ok := s.locOf(u, r[0], r[1])
			if !ok {
				continue
			}
			// 挂载位只在这里，绝不下沉到 locOf：后者被 definition/rename/classLoc 共用，
			// 那些出口根本没做类型判定，挂上去就是编造（§5.2 V4）。
			if b, has := rs.basisOf(u, r); has {
				loc.Phpls = &locTrace{Basis: b, Receiver: rs.receiverOf(u, r)}
			}
			res = append(res, loc)
		}
	}
	return res
}

// --- rename ---

func (s *Server) onRename(p json.RawMessage) (any, error) {
	var rp RenameParams
	if err := json.Unmarshal(p, &rp); err != nil {
		return nil, err
	}
	d := s.docs[rp.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(rp.Position.Line, rp.Position.Character)
	word, _, _, _, ok := semantic.TokenAt(d.src, off)
	if !ok {
		return nil, nil
	}
	changes := map[string][]TextEdit{}
	for u, runs := range s.collectRefs(rp.TextDocument.URI, off) {
		dd := s.docs[u]
		m := s.docMapper(u, dd)
		for _, r := range runs {
			a, b := m.ByteRange(r[0], r[1])
			changes[u] = append(changes[u], TextEdit{
				Range:   Range{Start: Position{Line: a.Line, Character: a.Character}, End: Position{Line: b.Line, Character: b.Character}},
				NewText: rp.NewName,
			})
		}
	}
	_ = word
	return WorkspaceEdit{Changes: changes}, nil
}

// --- implementation ---

type implParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
}

func (s *Server) onImplementation(p json.RawMessage) (any, error) {
	var ip implParams
	if err := json.Unmarshal(p, &ip); err != nil {
		return nil, err
	}
	d := s.docs[ip.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(ip.Position.Line, ip.Position.Character)
	word, isVar, _, _, ok := semantic.TokenAt(d.src, off)
	if !ok || isVar {
		return nil, nil
	}
	// 目标类的短名
	target := filepath.Base(strings.ReplaceAll(word, "\\", "/"))
	_ = target
	return s.implementations(word), nil
}

func (s *Server) implementations(name string) []Location {
	var res []Location
	for _, ci := range s.ws.AllClasses() {
		if matchesSuper(ci, name) {
			// 找该类名的字节位置
			if start, end, ok := s.classDeclRange(ci); ok {
				if loc, ok2 := s.locOf(ci.URI, start, end); ok2 {
					res = append(res, loc)
				}
			}
		}
	}
	return res
}

func matchesSuper(ci *index.ClassInfo, name string) bool {
	for _, ext := range ci.Extends {
		if shortName(ext) == name {
			return true
		}
	}
	for _, impl := range ci.Implements {
		if shortName(impl) == name {
			return true
		}
	}
	return false
}

// classDeclRange 在 FileIndex.Entries 里找该类的名字字节区间。
func (s *Server) classDeclRange(ci *index.ClassInfo) (int, int, bool) {
	d := s.docs[ci.URI]
	if d == nil {
		return 0, 0, false
	}
	for _, e := range d.fi.Entries {
		if e.Kind != "property" && e.Kind != "method" && e.Kind != "const" &&
			e.Name == ci.Name && e.StartByte != e.NameStart {
			return e.NameStart, e.NameEnd, true
		}
	}
	// 回退：从 Decl 里找。light 文档 f 已释放 → 临时解析、用完即 Close，不常驻 AST。
	tmp := d.f
	if tmp == nil {
		src := s.docBytes(ci.URI, d)
		if len(src) == 0 {
			return 0, 0, false
		}
		pf, err := parser.Parse(src)
		if err != nil {
			return 0, 0, false
		}
		defer pf.Close()
		tmp = pf
	}
	for _, decl := range tmp.Decls {
		if (decl.Kind == "class" || decl.Kind == "interface" || decl.Kind == "trait" || decl.Kind == "enum") && decl.Name == ci.Name {
			return decl.NameStart, decl.NameEnd, true
		}
	}
	return 0, 0, false
}

// --- completion ---

type completionParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
}

func (s *Server) onCompletion(p json.RawMessage) (any, error) {
	var cp completionParams
	if err := json.Unmarshal(p, &cp); err != nil {
		return nil, err
	}
	d := s.docs[cp.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(cp.Position.Line, cp.Position.Character)
	return CompletionList{Items: s.completion(cp.TextDocument.URI, off)}, nil
}

func (s *Server) completion(uri string, off int) []CompletionItem {
	d := s.docs[uri]
	if d == nil {
		return nil
	}
	h := semantic.Analyze(d.src, off)
	// `$this->` / `Class::` / `new X->` 成员补全：解析接收者类，列成员
	var ci *index.ClassInfo
	switch {
	case h.RecvThis:
		ci = s.enclosingClass(d, off)
	case h.RecvClass != "":
		ci = s.ws.ResolveTypeName(d.fi, h.RecvClass)
	}
	if ci == nil {
		// 接收者链引擎：$var-> / f()-> / new X()-> / M('t')-> / 多段链
		if rc, ok := semantic.ReceiverClass(d.fi, s.ws, d.f, d.src, off); ok {
			ci = rc
		}
	}
	if ci != nil {
		view := s.ws.Merge(d.fi, ci)
		var items []CompletionItem
		for _, m := range view.Methods {
			items = append(items, CompletionItem{Label: m.Name, Kind: SymMethod})
		}
		for _, m := range view.Properties {
			items = append(items, CompletionItem{Label: strings.TrimPrefix(m.Name, "$"), Kind: SymProperty})
		}
		return items
	}
	// 内建类静态成员补全：Iterator::| → current/next/…
	if h.RecvClass != "" {
		if names := semantic.Builtins().MethodNames(h.RecvClass); len(names) > 0 {
			var items []CompletionItem
			for _, n := range names {
				items = append(items, CompletionItem{Label: n, Kind: SymMethod})
			}
			return items
		}
	}
	// 裸词前缀：函数名 + 类名（项目索引 + 内建库），大小写不敏感前缀匹配。
	if h.Member != "" || (h.RecvClass == "" && !h.RecvThis) {
		if items := s.bareCompletion(d, off); len(items) > 0 {
			return items
		}
	}
	return nil
}

// bareCompletion 按光标左侧的部分标识符前缀，返回全局函数名 + 类名候选（内建 + 项目）。
func (s *Server) bareCompletion(d *docState, off int) []CompletionItem {
	prefix := identPrefix(d.src, off)
	if prefix == "" {
		return nil
	}
	low := strings.ToLower(prefix)
	seen := map[string]bool{}
	var items []CompletionItem
	add := func(name string, kind int) {
		ln := strings.ToLower(name)
		if !strings.HasPrefix(ln, low) || seen[ln] {
			return
		}
		seen[ln] = true
		items = append(items, CompletionItem{Label: name, Kind: kind})
	}
	// 项目函数
	for _, e := range s.ws.AllFuncs() {
		add(e.Name, SymFunction)
	}
	// 项目类
	for _, ci := range s.ws.AllClasses() {
		add(ci.Name, SymClass)
	}
	// 内建函数 + 类
	b := semantic.Builtins()
	for _, n := range b.FuncNames() {
		add(n, SymFunction)
	}
	for _, n := range b.ClassNames() {
		add(n, SymClass)
	}
	if len(items) > 80 {
		items = items[:80]
	}
	return items
}

// identPrefix 取光标左侧连续的标识符字符（不含 $）。
func identPrefix(src []byte, off int) string {
	i := off
	for i > 0 && (isNameByte(src[i-1]) || src[i-1] == '\\') {
		i--
	}
	seg := src[i:off]
	if j := strings.LastIndexByte(string(seg), '\\'); j >= 0 {
		seg = seg[j+1:] // 取最后一段命名空间限定名
	}
	return string(seg)
}

func (s *Server) enclosingClass(d *docState, off int) *index.ClassInfo {
	cls := d.f.EnclosingClass(off)
	if cls == nil {
		return nil
	}
	qual := cls.Name
	if cls.Namespace != "" {
		qual = cls.Namespace + "\\" + cls.Name
	}
	return s.ws.LookupClass(qual)
}

// --- signatureHelp ---

type sigParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
}

func (s *Server) onSignatureHelp(p json.RawMessage) (any, error) {
	var sp sigParams
	if err := json.Unmarshal(p, &sp); err != nil {
		return nil, err
	}
	d := s.docs[sp.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(sp.Position.Line, sp.Position.Character)
	return s.signatureHelp(sp.TextDocument.URI, off), nil
}

func (s *Server) signatureHelp(uri string, off int) *SignatureHelp {
	d := s.docs[uri]
	if d == nil {
		return nil
	}
	name := callNameBefore(d.src, off)
	if name == "" {
		return nil
	}
	// 先当全局函数（按 ns→全局作用域回退），再当成员方法
	if ents, ok := s.ws.LookupFuncScoped(d.fi, name); ok && len(ents) > 0 {
		return &SignatureHelp{Signatures: []SignatureInformation{{Label: name + "(" + paramLabels(d, ents[0]) + ")"}}}
	}
	// 内建全局函数（array_map/strlen…）：权威 phpsig 签名
	if sig, ok := semantic.Builtins().Func(name); ok && sig.Params != "" {
		return &SignatureHelp{Signatures: []SignatureInformation{{Label: name + "(" + sig.Params + ")"}}}
	}
	// 成员方法：向左看 `->name(` / `::name(`
	if h := semantic.Analyze(d.src, methodCallOffset(d.src, off, name)); h.Member != "" {
		r := semantic.Resolve(d.fi, s.ws, d.f, d.src, h, off)
		if r == nil {
			r = semantic.Chain(d.fi, s.ws, d.f, d.src, methodCallOffset(d.src, off, name))
		}
		if r != nil && r.Decl != nil {
			if r.Decl.Params != "" {
				return &SignatureHelp{Signatures: []SignatureInformation{{Label: name + "(" + r.Decl.Params + ")"}}}
			}
			return &SignatureHelp{Signatures: []SignatureInformation{{Label: name + "(…)"}}}
		}
		// 内建类静态方法：DateTime::createFromFormat 等
		if h.RecvClass != "" {
			if sig, ok := semantic.Builtins().Method(h.RecvClass, name); ok && sig.Params != "" {
				return &SignatureHelp{Signatures: []SignatureInformation{{Label: name + "(" + sig.Params + ")"}}}
			}
		}
	}
	return &SignatureHelp{Signatures: []SignatureInformation{{Label: name + "(…)"}}}
}

func shortName(n string) string {
	if i := strings.LastIndexByte(n, '\\'); i >= 0 {
		return n[i+1:]
	}
	return n
}

// callNameBefore 从 off 往左找最近一个 `name(` 的 name。
func callNameBefore(src []byte, off int) string {
	k := off
	for k > 0 && (src[k-1] == ' ' || src[k-1] == '\t') {
		k--
	}
	// 光标在引号内的实参里（如 classs('we|ssion')）：跨过开引号继续找 `(`。
	if k > 0 && (src[k-1] == '\'' || src[k-1] == '"') {
		k--
		for k > 0 && (src[k-1] == ' ' || src[k-1] == '\t') {
			k--
		}
	}
	if k == 0 || src[k-1] != '(' {
		return ""
	}
	k--
	e := k
	for k > 0 && (isNameByte(src[k-1]) || src[k-1] == '\\') {
		k--
	}
	return string(src[k:e])
}

func isNameByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// methodCallOffset 返回 `->name` 中 name 的起点（用于复用 Analyze 解析成员）。
func methodCallOffset(src []byte, off int, name string) int {
	i := strings.LastIndex(string(src[:off]), name)
	if i < 0 {
		return off
	}
	return i + len(name)
}

func paramLabels(d *docState, e index.Entry) string {
	// 索引期已固化形参（跨文件函数也能拿到）；无则回退当前文档 AST 扫描。
	if e.Params != "" {
		return e.Params
	}
	if d == nil || d.f == nil {
		return ""
	}
	for _, decl := range d.f.Decls {
		if decl.Kind == "function" && decl.Name == e.Name {
			var ps []string
			for _, p := range decl.Params {
				if p.Type != "" {
					ps = append(ps, p.Type+" "+p.Name)
				} else {
					ps = append(ps, p.Name)
				}
			}
			return strings.Join(ps, ", ")
		}
	}
	return ""
}
