package lsp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/semantic"
)

// definitionLocs 直接算某点跳转目标（复用 hover 内核的 Decl 位置）。
func (s *Server) definitionLocs(uri string, off int) []Location {
	d := s.docs[uri]
	if d == nil {
		return nil
	}
	// 惰性位点闸门（spec §3.1）：HoverAt 自身会判空，但下面的变量分支绕过它，故在此拦。
	if semantic.InertPos(d.src, off) {
		return nil
	}
	r := semantic.HoverAt(d.f, d.fi, s.ws, d.src, off)
	if r == nil || r.Decl == nil {
		// 变量/参数：走作用域内首次声明命中
		if word, isVar, _, _, ok := semantic.TokenAt(d.src, off); ok && isVar {
			return s.varDef(d, uri, off, word)
		}
		return nil
	}
	if loc, ok := s.locOf(r.Decl.URI, r.Decl.NameStart, r.Decl.NameEnd); ok {
		return []Location{loc}
	}
	return nil
}

// varDef：把 `$x` 定位到同函数内最近的绑定（游标或其之前最近的一次赋值，退化取首个）。
func (s *Server) varDef(d *docState, uri string, off int, word string) []Location {
	fs, fe, _, has := d.f.EnclosingFunc(off)
	if !has {
		fs, fe = 0, len(d.src)
	}
	runs := semantic.FindIdentRuns(d.src, fs, fe, word)
	if len(runs) == 0 {
		return nil
	}
	// 形参：定义跳签名（首个出现）；普通局部：游标前最近的赋值。
	pick := -1
	if !semantic.IsParam(d.f, off, word) {
		for i, rr := range runs {
			if !isAssign(d.src, rr[1]) {
				continue
			}
			if rr[0] <= off && (pick < 0 || runs[pick][0] < rr[0]) {
				pick = i
			} else if pick < 0 {
				pick = i
			}
		}
	}
	if pick < 0 {
		pick = 0
	}
	r := runs[pick]
	if loc, ok := s.locOf(uri, r[0], r[1]); ok {
		return []Location{loc}
	}
	return nil
}

// isAssign 判断 from 之后（跳空白）是否为赋值 `=`（排除 ==、===、=>）。
func isAssign(src []byte, from int) bool {
	k := from
	for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
		k++
	}
	if k >= len(src) || src[k] != '=' {
		return false
	}
	if k+1 < len(src) && (src[k+1] == '=' || src[k+1] == '>') {
		return false
	}
	return true
}

func (s *Server) implementationsAt(uri string, off int) []Location {
	d := s.docs[uri]
	if d == nil {
		return nil
	}
	word, isVar, _, _, ok := semantic.TokenAt(d.src, off)
	if !ok || isVar || semantic.InertPos(d.src, off) {
		return nil
	}
	return s.implementations(shortName(word))
}

// typeDefinitionLocs：hover 得到类型名 → 该类定义位置。
func (s *Server) typeDefinitionLocs(uri string, off int) []Location {
	d := s.docs[uri]
	if d == nil {
		return nil
	}
	r := semantic.HoverAt(d.f, d.fi, s.ws, d.src, off)
	if r == nil {
		// 局部变量：$x = new C() / = func()
		if word, isVar, _, _, ok := semantic.TokenAt(d.src, off); ok && isVar {
			if tn := s.varType(d, off, strings.TrimPrefix(word, "$")); tn != "" {
				return s.classLoc(tn)
			}
		}
		return nil
	}
	if r.Type != "" {
		return s.classLoc(shortName(r.Type))
	}
	return nil
}

// varType 在函数作用域内找 `$name = <expr>` 的类型线索：new C() 或 = f()→返回类型。
func (s *Server) varType(d *docState, off int, name string) string {
	fs, fe, _, has := d.f.EnclosingFunc(off)
	if !has {
		fs, fe = 0, len(d.src)
	}
	seg := string(d.src[fs:fe])
	// 找 "$name =" 右侧
	i := 0
	for {
		j := strings.Index(seg[i:], "$"+name)
		if j < 0 {
			return ""
		}
		j += i
		rest := seg[j+len("$"+name):]
		eq := strings.Index(rest, "=")
		if eq >= 0 && (eq == 0 || strings.TrimSpace(rest[:eq]) == "") {
			rhs := strings.TrimSpace(rest[eq+1:])
			if k := strings.Index(rhs, ";"); k >= 0 {
				rhs = rhs[:k]
			}
			return s.exprType(d, rhs)
		}
		i = j + 1
	}
}

func (s *Server) exprType(d *docState, expr string) string {
	expr = strings.TrimSpace(expr)
	if strings.HasPrefix(expr, "new ") {
		w := strings.Fields(expr[4:])[0]
		w = strings.TrimRight(w, "( ;")
		return shortName(w)
	}
	// funcName(  或 Class::m(  的返回类型
	if k := strings.Index(expr, "("); k > 0 {
		head := expr[:k]
		h := semantic.Analyze(d.src, offOfExpr(d, expr))
		_ = h
		// 直接查全局函数返回类型（按 ns→全局作用域回退）
		if ents, ok := s.ws.LookupFuncScoped(d.fi, shortName(head)); ok && len(ents) > 0 && ents[0].Type != "" {
			return shortName(ents[0].Type)
		}
	}
	return ""
}

func offOfExpr(d *docState, expr string) int { return len(d.src) }

func (s *Server) classLoc(name string) []Location {
	for _, ci := range s.ws.AllClasses() {
		if ci.Name == name {
			if a, b, ok := s.classDeclRange(ci); ok {
				if loc, ok2 := s.locOf(ci.URI, a, b); ok2 {
					return []Location{loc}
				}
			}
		}
	}
	return nil
}

func (s *Server) documentSymbolText(uri string) string {
	res, _ := s.onDocumentSymbol(rawJSON(map[string]any{"textDocument": map[string]any{"uri": uri}}))
	ds, ok := res.([]DocumentSymbol)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, d := range ds {
		b.WriteString(d.Name + " ")
		for _, c := range d.Children {
			b.WriteString(c.Name + " ")
		}
	}
	return b.String()
}

func (s *Server) workspaceSymbolNames(query string) []WorkspaceSymbol {
	res, _ := s.onWorkspaceSymbol(rawJSON(map[string]any{"query": query}))
	if ws, ok := res.([]WorkspaceSymbol); ok {
		return ws
	}
	return nil
}

// completionLabels 返回补全项 label。
func (s *Server) completionLabels(uri string, off int) []string {
	items := s.completion(uri, off)
	var out []string
	for _, it := range items {
		out = append(out, it.Label)
	}
	return out
}

func (s *Server) signatureLabel(uri string, off int) string {
	sh := s.signatureHelp(uri, off)
	if sh == nil || len(sh.Signatures) == 0 {
		return ""
	}
	return sh.Signatures[0].Label
}

// foldingRangeText 汇总某文档的折叠区间为 "start:end:kind " 序列 + 计数（NB-parity 断言面）。
func (s *Server) foldingRangeText(uri string) (string, int) {
	res, _ := s.onFoldingRange(rawJSON(map[string]any{"textDocument": map[string]any{"uri": uri}}))
	fr, ok := res.([]FoldingRange)
	if !ok {
		return "", 0
	}
	var b strings.Builder
	for _, f := range fr {
		fmt.Fprintf(&b, "%d:%d:%s ", f.StartLine, f.EndLine, f.Kind)
	}
	return b.String(), len(fr)
}

func (s *Server) renameCount(uri string, off int, newName string) (map[string]int, int) {
	res, _ := s.onRename(rawJSON(map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     posFromOff(s, uri, off),
		"newName":      newName,
	}))
	we, ok := res.(WorkspaceEdit)
	if !ok {
		return nil, 0
	}
	total := 0
	per := map[string]int{}
	for u, edits := range we.Changes {
		per[filepath.Base(u)] = len(edits)
		total += len(edits)
	}
	return per, total
}

// semanticTokenLabels 复刻 onSemanticTokens 的分类结果，返回 "词:类型名" 断言面（对齐 NB 图例）。
func (s *Server) semanticTokenLabels(uri string) []string {
	d := s.docs[uri]
	if d == nil {
		return nil
	}
	legend := semanticLegend().TokenTypes
	toks := lexPHP(d.src)
	var out []string
	for _, t := range toks {
		if t.typ < 0 || t.typ >= len(legend) {
			continue
		}
		word := string(d.src[t.start:t.end])
		out = append(out, word+":"+legend[t.typ])
	}
	return out
}

// documentHighlightLabels 返回本文档内某点符号的高亮标签 "词:read|write"（Go 侧自洽守卫，NB 无此能力）。
func (s *Server) documentHighlightLabels(uri string, off int) []string {
	d := s.docs[uri]
	if d == nil {
		return nil
	}
	var out []string
	for _, r := range s.collectRefs(uri, off)[uri] {
		kind := "read"
		if isAssign(d.src, r[1]) {
			kind = "write"
		}
		out = append(out, string(d.src[r[0]:r[1]])+":"+kind)
	}
	return out
}

// diagnosticsText 汇总拉取式诊断（数量 + 严重度 + 来源 + 消息），供 NB-parity 断言。
func (s *Server) diagnosticsText(uri string) (string, int) {
	items := s.buildDiagnostics(uri)
	var b strings.Builder
	fmt.Fprintf(&b, "count=%d ", len(items))
	for _, it := range items {
		fmt.Fprintf(&b, "sev=%d src=%s msg=%q ", it.Severity, it.Source, it.Message)
	}
	return b.String(), len(items)
}

// lineText 取某 location 指向源码的行内容。
func lineText(texts map[string][]byte, loc Location) string {
	base := filepath.Base(uriToPath(loc.URI))
	src, ok := texts[base]
	if !ok {
		return ""
	}
	lines := strings.Split(string(src), "\n")
	if loc.Range.Start.Line >= 0 && loc.Range.Start.Line < len(lines) {
		return lines[loc.Range.Start.Line]
	}
	return ""
}

func uriToPath(uri string) string { return strings.TrimPrefix(uri, "file://") }

// allLocs 汇总各 location 型 request 的结果，便于 lineContains/basename 断言。
func flattenLocs(locs []Location) (lines []string, bases []string) {
	return nil, nil
}

func baseOf(u string) string { return filepath.Base(uriToPath(u)) }

// 保留对 index 的引用（签名解析用）。
var _ = index.IDXVersion

func rawJSON(v any) []byte {
	b, _ := jsonMarshal(v)
	return b
}

func posFromOff(s *Server, uri string, off int) map[string]int {
	d := s.docs[uri]
	if d == nil {
		return map[string]int{"line": 0, "character": 0}
	}
	p := d.mapper.ByteToPos(off)
	return map[string]int{"line": p.Line, "character": p.Character}
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }
