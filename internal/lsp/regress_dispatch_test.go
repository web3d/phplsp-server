package lsp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/web3d/phplsp-server/internal/positions"
)

// runRequest 执行一个用例请求，归一化成 resultSummary。
func runRequest(s *Server, c cCase, uri string, off int, dir string, texts map[string][]byte) (resultSummary, bool) {
	var sm resultSummary
	switch c.Request {
	case "members":
		out, err := s.onMembers(c.Params)
		if err != nil {
			sm.text = "members error: " + err.Error()
			return sm, true
		}
		res, _ := out.(membersResult)
		return membersSummary(res, texts), true
	case "membersLive":
		// 同一个 $/phpls/members，只是把 withLive 打开（docs/spec-impact-exit §4.2 不新增方法名）：
		// 走独立 request 名是为了不动 membersSummary 的既有渲染——加行会让 243 例基线集体变色。
		// params 原样透传，withLive 就在里面。
		out, err := s.onMembers(c.Params)
		if err != nil {
			sm.text = "membersLive error: " + err.Error()
			sm.nonEmpty = true
			return sm, true
		}
		lres, _ := out.(membersResult)
		return membersLiveSummary(lres, texts), true
	case "table":
		out, err := s.onTable(c.Params)
		if err != nil {
			sm.text = "table error: " + err.Error()
			return sm, true
		}
		res, _ := out.(tableResult)
		return tableSummary(res, texts), true
	case "impact":
		out, err := s.onImpact(c.Params)
		if err != nil {
			sm.text = "impact error: " + err.Error()
			sm.nonEmpty = true
			return sm, true
		}
		res, _ := out.(impactResult)
		return impactSummary(res, texts), true
	case "hover":
		md, tr, ok := s.hoverTraceByteOff(uri, off)
		sm.text = md
		sm.nonEmpty = ok
		if ok {
			sm.count = 1
		}
		if tr != nil {
			sm.text += "#decl=" + tr.DeclClass + "#recv=" + tr.ReceiverClass
		}
		return sm, true
	case "definition":
		locs := s.definitionLocs(uri, off)
		fillLocs(&sm, locs, texts)
		return sm, true
	case "references":
		// 走 onReferences 真实入口（docs/spec-request-side-filters.md §5.1 前置 1）：
		// 直接调 s.references(uri, off) 会绕过入参解析，`_phpls` 这类请求侧键在内部面永远测不到。
		// 位点用 ByteToPos→(onReferences 内 PosToByte) 回环——与线 harness 完全同形（wire_regress_test.go）。
		pos := positions.NewMapper(texts[c.File]).ByteToPos(off)
		m := map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": pos.Line, "character": pos.Character},
			"context":      map[string]any{"includeDeclaration": boolOf(c.IncludeDeclaration)},
		}
		mergeParams(m, c.Params)
		raw, err := json.Marshal(m)
		if err != nil {
			sm.text = "references params 序列化失败: " + err.Error()
			return sm, true
		}
		out, err := s.onReferences(raw)
		if err != nil {
			sm.text = "references error: " + err.Error()
			return sm, true
		}
		locs, _ := out.([]Location)
		fillLocs(&sm, locs, texts)
		return sm, true
	case "implementation":
		locs := s.implementationsAt(uri, off)
		fillLocs(&sm, locs, texts)
		return sm, true
	case "typeDefinition":
		locs := s.typeDefinitionLocs(uri, off)
		fillLocs(&sm, locs, texts)
		return sm, true
	case "completion":
		labels := s.completionLabels(uri, off)
		sm.labels = labels
		sm.count = len(labels)
		sm.text = strings.Join(labels, " ")
		sm.nonEmpty = len(labels) > 0
		return sm, true
	case "signatureHelp":
		lbl := s.signatureLabel(uri, off)
		sm.text = lbl
		sm.nonEmpty = lbl != ""
		if lbl != "" {
			sm.count = 1
		}
		return sm, true
	case "documentSymbol":
		txt := s.documentSymbolText(uri)
		sm.text = txt
		sm.nonEmpty = txt != ""
		if txt != "" {
			sm.count = 1
		}
		return sm, true
	case "workspaceSymbol":
		ws := s.workspaceSymbolNames(c.Query)
		for _, w := range ws {
			sm.basenames = append(sm.basenames, baseOf(w.Location.URI))
		}
		sm.count = len(ws)
		sm.text = strings.Join(sm.basenames, " ")
		sm.nonEmpty = len(ws) > 0
		return sm, true
	case "rename":
		per, total := s.renameCount(uri, off, c.NewName)
		sm.count = total
		for b := range per {
			sm.basenames = append(sm.basenames, b)
		}
		sm.nonEmpty = total > 0
		sm.text = strings.Join(sm.basenames, " ")
		return sm, true
	case "semanticTokens":
		labels := s.semanticTokenLabels(uri)
		sm.labels = labels
		sm.count = len(labels)
		sm.text = strings.Join(labels, " ")
		sm.nonEmpty = len(labels) > 0
		return sm, true
	case "documentHighlight":
		labels := s.documentHighlightLabels(uri, off)
		sm.labels = labels
		sm.count = len(labels)
		sm.text = strings.Join(labels, " ")
		sm.nonEmpty = len(labels) > 0
		return sm, true
	case "prepareRename":
		_, _, ph, ok := s.prepareRenameAt(uri, off)
		sm.text = ph
		sm.nonEmpty = ok
		if ok {
			sm.count = 1
		}
		return sm, true
	case "foldingRange":
		txt, cnt := s.foldingRangeText(uri)
		sm.text = txt
		sm.count = cnt
		sm.nonEmpty = cnt > 0
		return sm, true
	case "diagnostics":
		txt, cnt := s.diagnosticsText(uri)
		sm.text = txt
		sm.count = cnt
		sm.nonEmpty = cnt > 0
		return sm, true
	}
	return sm, false
}

func fillLocs(sm *resultSummary, locs []Location, texts map[string][]byte) {
	sm.count = len(locs)
	sm.nonEmpty = len(locs) > 0
	for _, l := range locs {
		sm.basenames = append(sm.basenames, baseOf(l.URI))
		line := lineText(texts, l)
		if l.Phpls != nil {
			line += " basis=" + l.Phpls.Basis
		}
		sm.lines = append(sm.lines, line)
	}
	sm.text = strings.Join(append(append([]string{}, sm.basenames...), sm.lines...), " | ")
}

// haystack 是所有 contains/notContains 断言的检索面。
func (sm resultSummary) haystack() string {
	parts := []string{sm.text}
	parts = append(parts, sm.basenames...)
	parts = append(parts, sm.lines...)
	parts = append(parts, sm.labels...)
	return strings.Join(parts, "\n")
}

// checkExpect 返回是否通过 + 失败原因。
func checkExpect(c cCase, sm resultSummary, s *Server, dir string, texts map[string][]byte, off int, uri string) (bool, string) {
	e := c.Expect
	hay := sm.haystack()
	if e.Absent != nil && *e.Absent {
		if sm.count == 0 && sm.text == "" {
			return true, ""
		}
		return false, fmt.Sprintf("expected absent, got count=%d text=%q", sm.count, sm.text)
	}
	for _, want := range e.Contains {
		if !strings.Contains(hay, want) {
			return false, fmt.Sprintf("缺少 contains %q；hay=%q", want, trunc(hay))
		}
	}
	for _, bad := range e.NotContains {
		if strings.Contains(hay, bad) {
			return false, fmt.Sprintf("不应含 notContains %q；hay=%q", bad, trunc(hay))
		}
	}
	// basenames：每个结果文件都在允许集内，且允许集非空时至少命中其一
	if len(e.Basenames) > 0 {
		allow := map[string]bool{}
		for _, b := range e.Basenames {
			allow[b] = true
		}
		for _, b := range sm.basenames {
			if !allow[b] {
				return false, fmt.Sprintf("结果落在非允许文件 %q（允许 %v）", b, e.Basenames)
			}
		}
	}
	for _, fb := range e.ForbiddenBasename {
		for _, b := range sm.basenames {
			if b == fb {
				return false, fmt.Sprintf("结果出现在禁用文件 %q", fb)
			}
		}
	}
	if e.LineContains != "" {
		found := false
		for _, ln := range sm.lines {
			if strings.Contains(ln, e.LineContains) {
				found = true
				break
			}
		}
		if !found {
			return false, fmt.Sprintf("无结果行含 %q；lines=%q", e.LineContains, trunc(strings.Join(sm.lines, " ⏎ ")))
		}
	}
	for _, any := range e.AnyLineContains {
		found := false
		for _, ln := range sm.lines {
			if strings.Contains(ln, any) {
				found = true
				break
			}
		}
		if !found {
			return false, fmt.Sprintf("无任一结果行含 %q；lines=%q", any, trunc(strings.Join(sm.lines, " ⏎ ")))
		}
	}
	for _, nb := range e.NotLabels {
		for _, got := range sm.labels {
			if strings.Contains(got, nb) {
				return false, fmt.Sprintf("不应出现标签 %q；labels=%q", nb, sm.labels)
			}
		}
	}
	for _, lb := range e.Labels {
		found := false
		for _, got := range sm.labels {
			if got == lb || strings.Contains(got, lb) {
				found = true
				break
			}
		}
		if !found {
			return false, fmt.Sprintf("completion 缺 label %q；got=%v", lb, sm.labels)
		}
	}
	if e.NonEmpty != nil && *e.NonEmpty && !sm.nonEmpty {
		return false, "期望非空但无结果"
	}
	if e.MinCount != nil && sm.count < *e.MinCount {
		return false, fmt.Sprintf("count %d < minCount %d", sm.count, *e.MinCount)
	}
	if e.ExactCount != nil && sm.count != *e.ExactCount {
		return false, fmt.Sprintf("count %d != exactCount %d（bases=%v）", sm.count, *e.ExactCount, sm.basenames)
	}
	// 无任何断言字段时以 nonEmpty 兜底
	if len(e.Contains) == 0 && e.MinCount == nil && e.ExactCount == nil && e.NonEmpty == nil &&
		len(e.Labels) == 0 && e.LineContains == "" && len(e.AnyLineContains) == 0 && len(e.Basenames) == 0 {
		return sm.nonEmpty, "空结果且无断言"
	}
	return true, ""
}

func trunc(s string) string {
	if len(s) > 160 {
		return s[:160] + "…"
	}
	return s
}
