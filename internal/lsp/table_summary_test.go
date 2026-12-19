package lsp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/semantic"
)

// tableSummary 把 $/phpls/table 响应摊成两套 harness 共用的断言面（切片 8 §5.1）。
// 行格式（对齐 membersSummary 的可见性承诺）：
//
//	table <host> via=<via> <file>:<line> first=<bool> [tableName=..] [trueTableName=..]
//	  by <host> <file> declared|inherited
//
// 空结果 text 置空，`absent` 才有意义；`classes:null` 与 `classes:[]` 不等价（§6 N8），
// nil 必须显式翻红而不是静默通过 absent。
func tableSummary(res tableResult, texts map[string][]byte) resultSummary {
	var sm resultSummary
	// emptyReason 进 labels 而不是 text：`absent` 判据是 "count==0 且 text 为空"
	// （regress_dispatch_test.go），写进 text 会把既有的两条空答用例误翻红。
	if res.EmptyReason != "" {
		sm.labels = append(sm.labels, "emptyReason="+res.EmptyReason)
	}
	if res.Classes == nil {
		sm.text = "classes=null"
		sm.nonEmpty = true
		sm.count = res.Total
		return sm
	}
	if len(res.Classes) == 0 && len(res.Sites) == 0 && len(res.Consts) == 0 {
		sm.count = res.Total + res.ConstsTotal
		return sm
	}
	parts := []string{fmt.Sprintf("query=%s total=%d truncated=%v sitesTotal=%d sitesTruncated=%v constsTotal=%d constsTruncated=%v lineBase=%d", res.Query, res.Total, res.Truncated, res.SitesTotal, res.SitesTruncated, res.ConstsTotal, res.ConstsTruncated, res.LineBase)}
	// 常量归属段（禅道 define 通道）：与 classes/sites 平级，逐条一行，供 cases 断言行号与 refs。
	for _, ct := range res.Consts {
		cl := fmt.Sprintf("const %s table=%s state=%s %s:%d refs=%d", ct.Name, ct.Table, ct.State, ct.File, ct.Line, len(ct.ReferencedBy))
		if ct.Logical != "" {
			cl += " logical=" + ct.Logical
		}
		if ct.PrefixSrc != "" {
			cl += " prefixSrc=" + ct.PrefixSrc
		}
		parts = append(parts, cl)
	}
	for _, st := range res.Sites {
		line := fmt.Sprintf("site %s", st.Kind)
		if st.Func != "" {
			line += " func=" + st.Func
		}
		line += fmt.Sprintf(" %s:%d name=%s resolved=%s basis=%s", st.File, st.Line, st.Name, st.Resolved, st.Basis)
		if st.Via != "" {
			line += " via=" + st.Via
		}
		if st.Host != "" {
			line += " host=" + st.Host
		}
		line += fmt.Sprintf(" first=%v", st.FirstParty)
		parts = append(parts, line)
	}
	for _, c := range res.Classes {
		line := fmt.Sprintf("table %s via=%s %s:%d first=%v", c.Host, c.Via, c.File, c.Line, c.FirstParty)
		if c.Table != "" {
			line += " tableName=" + c.Table
		}
		if c.TrueTable != "" {
			line += " trueTableName=" + c.TrueTable
		}
		parts = append(parts, line)
		sm.basenames = append(sm.basenames, c.File)
		if txt := lineAt(texts, c.File, c.Line); txt != "" {
			sm.lines = append(sm.lines, txt)
		}
		for _, d := range c.DeclaredBy {
			tag := "declared"
			if d.Inherited {
				tag = "inherited"
			}
			parts = append(parts, fmt.Sprintf("  by %s %s %s", d.Host, d.File, tag))
			sm.basenames = append(sm.basenames, d.File)
		}
	}
	sm.text = strings.Join(parts, "\n")
	sm.count = len(res.Classes)
	sm.nonEmpty = true
	return sm
}

// callTable 跑一次 $/phpls/table 并断返回类型（unit 用，不经 harness）。
func callTable(t *testing.T, s *Server, params string) tableResult {
	t.Helper()
	out, err := s.onTable(json.RawMessage(params))
	if err != nil {
		t.Fatalf("onTable(%s): %v", params, err)
	}
	res, ok := out.(tableResult)
	if !ok {
		t.Fatalf("onTable(%s) 返回类型 %T", params, out)
	}
	return res
}

// TestTableQueryFamilyExpansion 钉 §5.3 第二条与 §2.2 末条"不物化继承"：
// withFamily=true ⇒ ZtTableChild 出现在 declaredBy 且 inherited=true；关闭时整个结果里不出现。
// 负控 N6（把归属物化到每个子类）在 withFamily:false 分支翻红——cases.json 全绿守不住这条，
// spec §6 已登记为"只有 unit 能守"。
func TestTableQueryFamilyExpansion(t *testing.T) {
	s, _, _ := fixtureServer(t)
	// 前提非空：声明宿主本身必须在索引里有值，否则下面全是恒真。
	ci := s.ws.LookupClass("Acme\\TableOwn\\ZtTableBase")
	if ci == nil || ci.Table != "zt_own_base" {
		t.Fatalf("前提不成立：ZtTableBase 索引值缺失 %+v", ci)
	}
	// 不物化：子类的 Table 必须保持空（继承闭包属查询期，不属存储期）。
	child := s.ws.LookupClass("Acme\\TableOwn\\ZtTableChild")
	if child == nil || child.Table != "" {
		t.Fatalf("继承被物化进 ClassInfo 了：%+v", child)
	}

	off := callTable(t, s, `{"table":"zt_own_base"}`)
	if len(off.Classes) != 1 {
		t.Fatalf("withFamily=false 应只回声明者，实得 %d 条：%v", len(off.Classes), off.Classes)
	}
	if hosts := declaredHosts(off.Classes[0]); strings.Contains(strings.Join(hosts, " "), "ZtTableChild") {
		t.Fatalf("withFamily=false 时后代不该出现：%v", hosts)
	}
	if len(off.Classes[0].DeclaredBy) != 1 || off.Classes[0].DeclaredBy[0].Inherited {
		t.Fatalf("关闭展开时 declaredBy 应只剩声明者(declared)：%v", off.Classes[0].DeclaredBy)
	}

	on := callTable(t, s, `{"table":"zt_own_base","withFamily":true}`)
	if len(on.Classes) != 1 {
		t.Fatalf("withFamily=true 不该改 top-level 条数，实得 %d", len(on.Classes))
	}
	var hit *tableDecl
	for i := range on.Classes[0].DeclaredBy {
		d := &on.Classes[0].DeclaredBy[i]
		if d.Host == "Acme\\TableOwn\\ZtTableChild" {
			hit = d
		}
	}
	if hit == nil {
		t.Fatalf("withFamily=true 时 declaredBy 缺 ZtTableChild：%v", on.Classes[0].DeclaredBy)
	}
	if !hit.Inherited {
		t.Errorf("ZtTableChild 应标 inherited=true：%+v", hit)
	}
	if hit.File != "tableown.php" {
		t.Errorf("declaredBy.file 应为仓库相对路径，实得 %q", hit.File)
	}
}

func declaredHosts(c tableClass) []string {
	var out []string
	for _, d := range c.DeclaredBy {
		out = append(out, d.Host)
	}
	return out
}

// TestHoverTableKeyOnlyWithDecl 钉 §2.4 末段硬线 + §5.3 第三条：
// `_phpls.table` 只在 r.Decl != nil 且限定名在手时挂；receiverClass 猜出来的链不补。
// 三段都有鉴别力：漏挂 / 从接收者挂 / 键名写错（raw JSON 面）分别在这里红。
func TestHoverTableKeyOnlyWithDecl(t *testing.T) {
	s, _, texts := fixtureServer(t)

	// 1) Decl 在手且声明宿主有表名 ⇒ 键出现，且取的是**声明宿主**而非接收者短名。
	uri := "file:///" + filepath.Join("..", "..", "testdata", "fixtures", "tableown.php")
	off := anchorOff(t, texts, "tableown.php", "return \\$c->ztOwnRow\\(\\);", "ztOwnRow")
	md, tr, ok := s.hoverTraceByteOff(uri, off)
	if !ok || tr == nil {
		t.Fatalf("前提不成立：锚点 hover 无结果（md=%q）", trunc(md))
	}
	if tr.DeclClass != "Acme\\TableOwn\\ZtTableBase" || tr.ReceiverClass != "Acme\\TableOwn\\ZtTableChild" {
		t.Fatalf("判型前提漂移：decl=%q recv=%q", tr.DeclClass, tr.ReceiverClass)
	}
	if tr.Table != "zt_own_base" {
		t.Errorf("hover _phpls.table 应为声明宿主的 zt_own_base，实得 %q", tr.Table)
	}
	raw := string(rawJSON(tr))
	if !strings.Contains(raw, `"table":"zt_own_base"`) {
		t.Errorf("线键名/omitempty 不符：%s", raw)
	}

	// 2) Decl==nil、只有猜出来的接收者 ⇒ _phpls 非空（前提）但 table 键必须缺席。
	//    若实现从 receiverClass 补 table（对 M('x') 类猜型链"凑字段"），这条红。
	tr2 := s.hoverTraceOf(&semantic.Result{RecvQualified: "Acme\\TableOwn\\ZtTableBase"})
	if tr2 == nil || tr2.ReceiverClass == "" || tr2.DeclClass != "" {
		t.Fatalf("前提不成立：无 Decl 的 trace 应为非空且 declClass 缺位：%+v", tr2)
	}
	if strings.Contains(string(rawJSON(tr2)), `"table"`) {
		t.Errorf("Decl 缺席仍挂了 table 键（§2.4 硬线被违反）：%s", rawJSON(tr2))
	}

	// 3) Decl 在手但宿主没声明表 ⇒ 键省略而不是空串（与 Receiver 同法）。
	tr3 := s.hoverTraceOf(&semantic.Result{Decl: &index.Entry{Qualified: "Acme\\TableOwn\\ZtTableChild"}})
	if tr3 == nil || tr3.DeclClass == "" {
		t.Fatalf("前提不成立：trace 应非空：%+v", tr3)
	}
	if tr3.Table != "" || strings.Contains(string(rawJSON(tr3)), `"table"`) {
		t.Errorf("未声明表的宿主不该带 table 键（含空串形式）：%+v %s", tr3, rawJSON(tr3))
	}
}

// TestTableExitEmptyShape 钉 §2.4 的空值口径：查无此表回 `"classes":[]` 而非 null（§6 N8）。
// 这条和 tableSummary 的 classes=null 分支互为两面：handler 侧钉 JSON 形状，摘要侧钉 absent 不误绿。
func TestTableExitEmptyShape(t *testing.T) {
	s, _, _ := fixtureServer(t)
	res := callTable(t, s, `{"table":"zt_own_nomatter"}`)
	if res.Classes == nil {
		t.Fatal("查无此表 Classes 为 nil，必须是空切片")
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"classes":[]`) {
		t.Fatalf("空结果序列化应出现 \"classes\":[]，实得 %s", raw)
	}
	if !strings.Contains(string(raw), `"declaredBy"`) == false {
		// 空结果没有条目，declaredBy 无从谈起；该键的形状由 TestTableQueryFamilyExpansion 的条目钉。
		_ = raw
	}
}

// TestMembersItemTable 钉 §2.4 末步（落地顺序第 4 步）：members 出参带宿主声明的表名，
// 让 T4 那条"同名方法→哪张表→哪个宿主"链一次调用闭合。
// 口径与索引一致：只回**声明**（ZtTableChild 继承来的不落字段，§2.2 不物化）。
func TestMembersItemTable(t *testing.T) {
	s, _, texts := fixtureServer(t)
	out, err := s.onMembers(json.RawMessage(`{"name":"ztOwnRow"}`))
	if err != nil {
		t.Fatal(err)
	}
	res, ok := out.(membersResult)
	if !ok {
		t.Fatalf("onMembers 返回类型 %T", out)
	}
	if len(res.Members) != 1 {
		t.Fatalf("ztOwnRow 应恰有 1 条声明（tableown.php），实得 %d：%v", len(res.Members), res.Members)
	}
	m := res.Members[0]
	if m.Host != "Acme\\TableOwn\\ZtTableBase" || m.Table != "zt_own_base" {
		t.Fatalf("memberItem.table 应为声明宿主的 zt_own_base：%+v", m)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"table":"zt_own_base"`) {
		t.Errorf("members 线 JSON 缺 table 键：%s", trunc(string(raw)))
	}
	// 无表宿主不挂键（不放 "table":""）：同 fixture 的局部 $tableName 不是成员声明。
	out2, err := s.onMembers(json.RawMessage(`{"name":"ztOwnCall"}`))
	if err != nil {
		t.Fatal(err)
	}
	res2 := out2.(membersResult)
	if len(res2.Members) != 1 {
		t.Fatalf("ztOwnCall 前提不成立（1 条声明）：%v", res2.Members)
	}
	if res2.Members[0].Table != "" {
		t.Errorf("ZtTableCaller 未声明表名，不该带 table：%+v", res2.Members[0])
	}
	if sm := membersSummary(res2, texts); strings.Contains(sm.text, " table=") {
		t.Errorf("摘要面漏进空表：%q", trunc(sm.text))
	}
}
