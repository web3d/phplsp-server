package lsp

import (
	"fmt"
	"strings"
	"testing"
)

// impactSummary 把 $/phpls/impact 的响应压成可断言文本（cases.json 的 contains/notContains 靶）。
//
// 口径与 tableSummary 一致：**每条位点一行**，行号 1 基、file 仓库相对，
// 于是 cases 里的 notContains 可以直接点名"别的表"或"被注释掉的那一行"，
// 而不是靠总数碰运气（总数断言在 fixture 增删行时会假绿）。
func impactSummary(res impactResult, texts map[string][]byte) resultSummary {
	var sm resultSummary
	sm.count = res.Total
	sm.nonEmpty = len(res.Sites) > 0
	if res.EmptyReason != "" { // 只进 labels：空集早退时 text 仍为空，absent 判据不受影响
		sm.labels = append(sm.labels, "emptyReason="+res.EmptyReason)
	}
	// 全空集早退：cases.json 的 absent 判的是"summary 文本为空"（tableSummary 同法），
	// 无条件渲染 header 会让 absent 用例永远红。自见字段 scanned/unjudged 只在有内容时才需要。
	if len(res.Sites) == 0 && len(res.HostResolved) == 0 && res.OpenTotal == 0 {
		return sm
	}
	parts := []string{fmt.Sprintf(
		"query=%s/%s total=%d returned=%d truncated=%v openTotal=%d lineBase=%d "+
			"counts predicate=%d write=%d projection=%d rawsql=%d unknown=%d scanned=%d unjudged=%d",
		res.Query.Table, res.Query.Column, res.Total, res.Returned, res.Truncated, res.OpenTotal, res.LineBase,
		res.Counts.Predicate, res.Counts.Write, res.Counts.Projection, res.Counts.Rawsql, res.Counts.Unknown,
		res.Scanned, res.Unjudged)}
	if res.Warn != "" {
		parts = append(parts, "warn="+res.Warn)
	}
	if res.BudgetSkipped {
		parts = append(parts, "budgetSkipped=true")
	}
	for _, h := range res.HostResolved {
		parts = append(parts, fmt.Sprintf("host %s via=%s %s:%d inherited=%v", h.Host, h.Via, h.File, h.Line, h.Inherited))
	}
	for _, st := range res.Sites {
		line := fmt.Sprintf("site %s %s:%d form=%s verb=%s kind=%s guard=%s basis=%s conf=%s first=%v stmt=%d-%d",
			st.Entry, st.File, st.Line, st.Form, st.Verb, st.Kind, st.Guard, st.Basis, st.Confidence,
			st.FirstParty, st.Stmt[0], st.Stmt[1])
		if st.Var != "" {
			line += " var=" + st.Var
		}
		if st.InjectLine > 0 {
			line += fmt.Sprintf(" inject=%d", st.InjectLine)
		}
		if st.Via != "" {
			line += " via=" + st.Via
		}
		if st.Host != "" {
			line += " host=" + st.Host
		}
		if st.Func != "" {
			line += " func=" + st.Func
		}
		parts = append(parts, line)
	}
	for _, o := range res.OpenSamples {
		parts = append(parts, fmt.Sprintf("open %s:%d reason=%s", o.File, o.Line, o.Reason))
	}
	sm.text = strings.Join(parts, "\n")
	return sm
}

// TestImpactSummaryShape 是 summary 自身的守卫：空集不能被打成 "null"，
// 且 inject 行必须同时出现 form=inject:<var>@<line> 与 inject=<line> 两种写法
// （前者对齐金标 form，后者给断言留个稳定的数字锚）。
func TestImpactSummaryShape(t *testing.T) {
	empty := impactSummary(impactResult{Sites: []impactSite{}, HostResolved: []impactHost{}, OpenSamples: []impactOpen{}}, nil)
	if empty.nonEmpty {
		t.Errorf("空集不应非空：%q", empty.text)
	}
	if strings.Contains(empty.text, "null") {
		t.Errorf("空集渲染出现 null 字样，违反 §3.1 空值口径：%q", empty.text)
	}
	one := impactSummary(impactResult{
		Query:       impactQuery{Table: "t", Column: "c"},
		Total:       1,
		Sites:       []impactSite{{File: "f.php", Line: 9, Entry: "predicate", Form: "inject:w@7", Var: "w", InjectLine: 7, Verb: "where", Kind: "read", Guard: "unconditional", Basis: "anchor", Confidence: "medium", Stmt: [2]int{8, 9}}},
		OpenSamples: []impactOpen{{File: "f.php", Line: 20, Reason: "interprocedural"}},
	}, nil)
	for _, want := range []string{"form=inject:w@7", "inject=7", "stmt=8-9", "open f.php:20"} {
		if !strings.Contains(one.text, want) {
			t.Errorf("summary 缺片段 %q：\n%s", want, one.text)
		}
	}
}
