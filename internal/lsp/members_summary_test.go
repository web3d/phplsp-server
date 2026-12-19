package lsp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// membersSummary 把 $/phpls/members 响应摊成两套 harness 共用的断言面。
// 行格式（spec-agent-protocol-extensions §3.1/§3.5 的可见性承诺，逐字进 hay）：
//
//	member <kind> <host>::<name> <file>:<line>:<col> first=<bool> [refs=<n> wf=<n> dropped=<n>[ refsBudgetSkipped]]
//	  ref <file>:<line>:<col>[ decl]
//
// 空结果时 text 置空，`absent` 断言才有意义（否则恒不空）。
func membersSummary(res membersResult, texts map[string][]byte) resultSummary {
	var sm resultSummary
	if res.EmptyReason != "" { // 同上：只进 labels，不污染 absent 判据
		sm.labels = append(sm.labels, "emptyReason="+res.EmptyReason)
	}
	if len(res.Members) == 0 {
		sm.count = res.Total
		return sm
	}
	parts := []string{fmt.Sprintf("query=%s total=%d truncated=%v budgetSkipped=%v lineBase=%d colBase=%d",
		res.Query, res.Total, res.Truncated, res.BudgetSkipped, res.LineBase, res.ColBase)}
	for _, m := range res.Members {
		line := fmt.Sprintf("member %s %s::%s %s:%d:%d first=%v", m.Kind, m.Host, m.Name, m.File, m.Line, m.Character, m.FirstParty)
		if m.Synthetic {
			line += " synthetic"
		}
		if m.Table != "" { // 切片 8 §2.4：宿主声明的表名进断言面（无表声明的既有用例逐字不变）
			line += " table=" + m.Table
		}
		if m.Refs != nil {
			line += fmt.Sprintf(" refs=%d wf=%d dropped=%d", m.Refs.Total, m.Refs.WordFace, m.Refs.Dropped)
			if m.Refs.Unjudged > 0 { // 额度内未判定的条数（docs/spec-typedref-budget.md §4）；0 时不追加，既有行逐字不变
				line += fmt.Sprintf(" unjudged=%d", m.Refs.Unjudged)
			}
			if m.Refs.BudgetSkipped {
				line += " refsBudgetSkipped"
			}
		}
		parts = append(parts, line)
		sm.basenames = append(sm.basenames, m.File)
		if txt := lineAt(texts, m.File, m.Line); txt != "" {
			sm.lines = append(sm.lines, txt)
		}
		for _, r := range refItems(m) {
			tag := ""
			if r.Declaration {
				tag = " decl"
			}
			parts = append(parts, fmt.Sprintf("  ref %s:%d:%d%s", r.File, r.Line, r.Character, tag))
			sm.basenames = append(sm.basenames, r.File)
			if txt := lineAt(texts, r.File, r.Line); txt != "" {
				sm.lines = append(sm.lines, txt)
			}
		}
	}
	sm.text = strings.Join(parts, "\n")
	sm.count = len(res.Members)
	sm.nonEmpty = true
	return sm
}

func refItems(m memberItem) []memberRefItem {
	if m.Refs == nil {
		return nil
	}
	return m.Refs.Items
}

// TestMembersWithRefsCounters 钉住 withRefs 确实复用了 typedMemberRefs 这条判定路径，
// 且查询不往倒排里写东西（§4 只读铁律的「不回填 postings」半边）。
func TestMembersWithRefsCounters(t *testing.T) {
	s, _, _ := fixtureServer(t)
	read := func() statsReport {
		v, err := s.onStats(nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.(statsReport)
	}
	before := read()
	out, err := s.onMembers(json.RawMessage(`{"name":"mdProbeMember","withRefs":true}`))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(membersResult)
	after := read()
	if len(res.Members) == 0 {
		t.Fatal("members 查询无结果，用例前提不成立")
	}
	if after.MembersQueries != before.MembersQueries+1 {
		t.Errorf("membersQueries %d→%d，应 +1", before.MembersQueries, after.MembersQueries)
	}
	if after.TypedRefQueries <= before.TypedRefQueries {
		t.Errorf("withRefs 未走 typedMemberRefs：typedRefQueries 仍为 %d", after.TypedRefQueries)
	}
	if after.TypedRefDropped <= before.TypedRefDropped {
		t.Errorf("withRefs 没过滤掉任何落点：dropped 仍为 %d", after.TypedRefDropped)
	}
	if after.Terms != before.Terms || after.Postings != before.Postings {
		t.Errorf("查询改动了倒排规模：terms %d→%d postings %d→%d",
			before.Terms, after.Terms, before.Postings, after.Postings)
	}
	// docs/files 规模这里**不**断言：fixture 全部以打开态载入，恒真无鉴别力（§5.2）。
}

// TestMembersRefSessionReleases 钉 spec-agent-protocol-extensions §3.8 第 3 条的落地边界：
// refSession 允许在一次请求内复用候选 AST，但请求结束必须全部 release。
//
// 说明鉴别力边界：`docs/files/terms` 规模不变那半边由 `TestTypedRefsQueryDoesNotMutateIndex`
// 守着（members 走的是同一段过滤代码）；扫描态文件本就在 `s.docs` 里，
// 在 fixture 规模上再写一条"没新增 doc"的断言是恒真的，已按 §5.2 报"无鉴别力"而不是留着充数。
func TestMembersRefSessionReleases(t *testing.T) {
	s, _, _ := fixtureServer(t)
	// candDocFor 只对 light 文档临时解析（打开态自带 AST，不 owned）；
	// 不降级就永远走不到 release 分支，这条断言会恒真。
	for _, d := range s.docs {
		d.f, d.open = nil, false
	}
	rs := s.newRefSession()
	refs := s.typedMemberRefsIn(rs, "file:///nonexistent", 0, "mdProbeMember", s.ws.LookupClass("MDBase"))
	if len(refs) == 0 {
		t.Fatal("过滤结果为空，用例前提不成立")
	}
	held := 0
	for _, cd := range rs.cache {
		if cd != nil && cd.owned && cd.pf != nil {
			held++
		}
	}
	if held == 0 {
		t.Fatal("整次查询没有临时解析过任何候选 AST，缓存路径没被走到")
	}
	rs.close()
	for _, cd := range rs.cache {
		if cd != nil && cd.pf != nil {
			t.Fatalf("close 后仍持有临时 AST（owned=%v）", cd.owned)
		}
	}
	if len(rs.cache) != 0 {
		t.Fatalf("close 后缓存未清空，仍有 %d 条", len(rs.cache))
	}
	// 生产路径的 release 也要钉住：只测自建 session 的 close()，删掉 onMembers 里的 defer rs.close() 不会有任何反应（负控 M8 实测）。
	s.onMembers(json.RawMessage(`{"name":"mdProbeMember","host":"MDBase","withRefs":true}`))
	if got := s.refSessionsOutstanding; got != 0 {
		t.Errorf("onMembers 结束后仍有 %d 个 refSession 未释放", got)
	}
}

// TestMembersLimitBoundsRefWork 钉 §3.1 的 limit 口径：limit 是**计算**上限，不只是输出上限。
// 首版把 refs 算完再截断，limit:1 与全量同价（负控 M10：把第二阶段挪回循环内 ⇒ 本例转红）。
func TestMembersLimitBoundsRefWork(t *testing.T) {
	s, _, _ := fixtureServer(t)
	queries := func() int {
		v, err := s.onStats(nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.(statsReport).TypedRefQueries
	}
	base := queries()
	if _, err := s.onMembers(json.RawMessage(`{"name":"mdProbeMember","withRefs":true,"limit":1}`)); err != nil {
		t.Fatal(err)
	}
	one := queries() - base
	if one != 1 {
		t.Errorf("limit=1 仍付了 %d 次 typed 过滤查询，应为 1 次", one)
	}
	base = queries()
	if _, err := s.onMembers(json.RawMessage(`{"name":"mdProbeMember","withRefs":true}`)); err != nil {
		t.Fatal(err)
	}
	all := queries() - base
	if all <= one {
		t.Errorf("全量查询只付 %d 次，limit=1 付 %d 次 ⇒ 截断没起到省成本作用", all, one)
	}
}

// TestMembersHostSortOrder 钉 §3.5 的排序口径：first-party 优先，其余按**宿主限定名**字典序（大小写不敏感），
// 与文件扫描顺序无关。membersort.php 故意把长名宿主写在前面，所以"首条是 SB"只能来自排序。
// 曾按"宿主短名长度"排（更像基类）——legacy-cms 实测把已知真主 `Acme\Insurance\Model\Policy` 压到 6/55，无证据支持，已废。
func TestMembersHostSortOrder(t *testing.T) {
	s, _, _ := fixtureServer(t)
	out, err := s.onMembers(json.RawMessage(`{"name":"mdSortProbe"}`))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(membersResult)
	if len(res.Members) != 2 {
		t.Fatalf("应命中 2 条声明，实得 %d：%v", len(res.Members), res.Members)
	}
	if got := res.Members[0].Host; got != `Acme\Sort\SB` {
		t.Errorf("字典序首条宿主应为 `Acme\\Sort\\SB`，实得 %q", got)
	}
	if got := res.Members[1].Host; got != `Acme\Sort\VeryLongHostNameForSortProbe` {
		t.Errorf("第二条宿主应为长名，实得 %q", got)
	}
	// kind 过滤：method 不改序不丢条目，property 应为空数组（不是 null）
	out, err = s.onMembers(json.RawMessage(`{"name":"mdSortProbe","kind":"method"}`))
	if err != nil {
		t.Fatal(err)
	}
	again := out.(membersResult)
	if len(again.Members) != 2 || again.Members[0].Host != res.Members[0].Host {
		t.Errorf(`kind:"method" 后结果漂移：len=%d first=%q`, len(again.Members), again.Members[0].Host)
	}
	out, err = s.onMembers(json.RawMessage(`{"name":"mdSortProbe","kind":"property"}`))
	if err != nil {
		t.Fatal(err)
	}
	if props := out.(membersResult); len(props.Members) != 0 || props.Members == nil {
		t.Errorf(`kind:"property" 应回空数组，实得 len=%d nil=%v`, len(props.Members), props.Members == nil)
	}

	// 域划分必须先于宿主字母序：`mdProbeMember` 的依赖域宿主 `Acme\VendorStub\MDVendorOrder` 字典序比
	// MDBase/MDSibling 都小，若 first-party 不参与排序键它就会占掉首位（负控 M12 撤掉该键 ⇒ 本段转红）。
	// 这不是美学问题：语料里 vendor 声明远多于一方，limit 截断时把一方挤出结果正是 §15 抱怨的那件事。
	out, err = s.onMembers(json.RawMessage(`{"name":"mdProbeMember"}`))
	if err != nil {
		t.Fatal(err)
	}
	mixed := out.(membersResult)
	if len(mixed.Members) != 3 {
		t.Fatalf("mdProbeMember 应命中 3 条（2 一方 + 1 依赖），实得 %d", len(mixed.Members))
	}
	for i, m := range mixed.Members {
		want := i < 2
		if m.FirstParty != want {
			t.Errorf("第 %d 条 %s::%s 一方标志应为 %v（实得 %v）——排序把依赖域提前了",
				i+1, m.Host, m.Name, want, m.FirstParty)
		}
	}
}

// lineAt 取 fixture 第 line 行（**1 基**，与 members 出口同口径）。
func lineAt(texts map[string][]byte, file string, line int) string {
	src, ok := texts[filepath.Base(file)]
	if !ok || line < 1 {
		return ""
	}
	lines := strings.Split(string(src), "\n")
	if line > len(lines) {
		return ""
	}
	return lines[line-1]
}

// TestMembersExitSemantics 直接钉住 §3.8 的三条口径：短名宿主取同名类全集、限定名宿主只命中自己、
// 空结果序列化为 [] 而非 null。这几条 map 迭代顺序相关，断言比 harness 更直白。
func TestMembersExitSemantics(t *testing.T) {
	s, _, _ := fixtureServer(t)
	call := func(params string) membersResult {
		t.Helper()
		out, err := s.onMembers(json.RawMessage(params))
		if err != nil {
			t.Fatalf("onMembers(%s): %v", params, err)
		}
		res, ok := out.(membersResult)
		if !ok {
			t.Fatalf("onMembers(%s) 返回类型 %T", params, out)
		}
		return res
	}
	hosts := func(res membersResult) []string {
		var out []string
		for _, m := range res.Members {
			out = append(out, m.Host)
		}
		return out
	}
	has := func(list []string, want string) bool {
		for _, v := range list {
			if v == want {
				return true
			}
		}
		return false
	}

	short := call(`{"name":"mdHostProbe","host":"MDdup"}`)
	if got := hosts(short); !has(got, "Acme\\HostOne\\MDdup") || !has(got, "Acme\\HostTwo\\MDdup") {
		t.Errorf("短名宿主应覆盖全部同名类，实得 %v", got)
	}
	strict := call(`{"name":"mdHostProbe","host":"Acme\\HostOne\\MDdup"}`)
	if got := hosts(strict); len(got) != 1 || got[0] != "Acme\\HostOne\\MDdup" {
		t.Errorf("限定名宿主只应命中自己，实得 %v", got)
	}
	// 同名歧义下重复多次：结果必须一致（旧实现靠 map 顺序，会翻脸）
	for i := 0; i < 20; i++ {
		if got := hosts(call(`{"name":"mdHostProbe","host":"MDdup"}`)); len(got) != 2 {
			t.Fatalf("第 %d 次短名宿主查询不稳定，实得 %v", i+1, got)
		}
	}

	empty := call(`{"name":"zzNoSuchMemberAtAll"}`)
	if empty.Members == nil {
		t.Errorf("空结果 members 应为 [] 而非 null")
	}
	raw, err := json.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"members":[]`) {
		t.Errorf("空 members 序列化应出现 \"members\":[]，实得 %s", raw)
	}
}
