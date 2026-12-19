package lsp

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestTableSitesEmptyIsSlice 钉 spec §2 空值口径：sites 恒为 []，不是 null
// ——与 classes 的 N8 教训同款（`null` 与 `[]` 对消费方不等价）。
func TestTableSitesEmptyIsSlice(t *testing.T) {
	s, _, _ := fixtureServer(t)
	res := callTable(t, s, `{"table":"zt_site_no_such_table"}`)
	if res.Sites == nil {
		t.Fatal("无命中时 sites == nil，必须是空 slice")
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"sites":[]`) {
		t.Fatalf("sites 序列化不是 []：%s", trunc(string(b)))
	}
	if strings.Contains(string(b), `"sites":null`) {
		t.Fatal("sites:null")
	}
	// 空串短路（table.go 既有分支）同样不得漏 sites 的 [] 不变式。
	res0 := callTable(t, s, `{"table":""}`)
	if res0.Sites == nil || res0.SitesTotal != 0 {
		t.Fatalf("空串查询短路后 sites=%v total=%d", res0.Sites, res0.SitesTotal)
	}
}

// TestTableSitesLimitTwoPhase 钉 spec §2 "limit 是计算上限不只输出上限"：
// limit=1 时 sitesTotal 仍是截断前命中数、sitesTruncated=true、只回 1 条，
// 且回的是排序首位（File→Line 定序，非命中序泄漏）。
func TestTableSitesLimitTwoPhase(t *testing.T) {
	s, _, _ := fixtureServer(t)
	full := callTable(t, s, `{"table":"zt_site_beta"}`)
	// 前提非空：beta 有 2 个 sql 位点（:20 裸 from、:21 delete from），无声明类。
	if full.SitesTotal != 2 || len(full.Sites) != 2 || full.SitesTruncated {
		t.Fatalf("前提不成立：sitesTotal=%d len=%d truncated=%v", full.SitesTotal, len(full.Sites), full.SitesTruncated)
	}
	one := callTable(t, s, `{"table":"zt_site_beta","limit":1}`)
	if one.SitesTotal != 2 {
		t.Fatalf("limit 后 sitesTotal 变了（total 记的是截断后数）：%d", one.SitesTotal)
	}
	if !one.SitesTruncated || len(one.Sites) != 1 {
		t.Fatalf("截断标记/条数不符：truncated=%v len=%d", one.SitesTruncated, len(one.Sites))
	}
	if got := one.Sites[0]; got.Line != 20 || got.Kind != "sql" {
		t.Fatalf("留下应是排序首位 :20，实得 %+v", got)
	}
}

// TestTableSitesWithFamilyDeclSites 钉 spec §5.3：withFamily 只管**合成面**——
// false 时 sites 只有声明者；true 时追加后代 declaration 位点且 line=后代 class 声明行
// （继承不物化：行号来自后代自身文件，basis=family via=inherit）。
func TestTableSitesWithFamilyDeclSites(t *testing.T) {
	s, _, _ := fixtureServer(t)
	const child = `Acme\TabSites\ZtSiteDupChild`

	off := callTable(t, s, `{"table":"zt_site_dup"}`)
	if off.SitesTotal != 2 {
		t.Fatalf("withFamily=false 应只见两个声明者位点，sitesTotal=%d：%v", off.SitesTotal, off.Sites)
	}
	for _, st := range off.Sites {
		if st.Host == child || st.Via == "inherit" {
			t.Fatalf("withFamily=false 出现了继承位点：%+v", st)
		}
		if st.Kind != "declaration" || st.Basis != siteBasisAnchor || st.Via != "literal" || st.Name != "zt_site_dup" {
			t.Fatalf("声明合成位点形状不符：%+v", st)
		}
	}

	on := callTable(t, s, `{"table":"zt_site_dup","withFamily":true}`)
	if on.SitesTotal != 3 {
		t.Fatalf("withFamily=true 应 3 个位点，sitesTotal=%d：%v", on.SitesTotal, on.Sites)
	}
	var cs *tableSite
	for i := range on.Sites {
		if on.Sites[i].Host == child {
			cs = &on.Sites[i]
		}
	}
	if cs == nil {
		t.Fatal("后代 DupChild 的继承位点没出现")
	}
	// fixture tabsites.php:110 = `class ZtSiteDupChild extends ZtSiteDupA`。
	if cs.Kind != "declaration" || cs.Basis != siteBasisFamily || cs.Via != "inherit" || cs.Line != 110 {
		t.Fatalf("继承位点形状/行号不符（应钉后代 class 声明行 110）：%+v", cs)
	}
	if !cs.FirstParty {
		t.Fatalf("fixture 里后代必须 firstParty：%+v", cs)
	}
}
