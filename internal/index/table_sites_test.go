package index

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/parser"
)

// TestTableSiteScanShapes 是 spec-table-usage-sites §5.3 第一条：文法边界的主防线。
// 对 tabsites.php 断**全量位点列表**（数量+逐条 kind/name/func/line/host），
// 再对三段内联 snippet（未闭合引号、`?>` 内联 HTML、nowdoc）断同一形状。
// 这里绕过查询层，直接钉扫描器的原始事实——行号 1 基、宿主限定名、被排除的陷阱。
func TestTableSiteScanShapes(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "tabsites.php"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	sites := scanTableSites(src, f)

	want := []TableSite{
		{Kind: "sql", Name: "zt_site_alpha", Line: 14, Host: `Acme\TabSites\ZtSiteSql`},
		{Kind: "sql", Name: "zt_site_beta", Line: 20, Host: `Acme\TabSites\ZtSiteSql`},
		{Kind: "sql", Name: "zt_site_beta", Line: 21, Host: `Acme\TabSites\ZtSiteSql`},
		{Kind: "factory", Func: "M", Name: "zt_site_gamma", Line: 31, Host: `Acme\TabSites\ZtSiteFactory`},
		{Kind: "factory", Func: "M", Name: "ZtSiteEpsilon", Line: 32, Host: `Acme\TabSites\ZtSiteFactory`},
		{Kind: "table", Name: "zt_site_zeta", Line: 41, Host: ""}, // 顶层函数，类外代码
		{Kind: "sql", Name: "zt_site_eta", Line: 53, Host: `Acme\TabSites\ZtSiteHeredoc`},
		// 79 行是 ZtSiteComment 里的**有效** M('zt_site_gamma')——
		// 该类同时含 // 与 /* */ 陷阱行，有效行存活证明注释是定点跳过而非整类丢弃。
		{Kind: "factory", Func: "M", Name: "zt_site_gamma", Line: 79, Host: `Acme\TabSites\ZtSiteComment`},
		{Kind: "factory", Func: "D", Name: "ZtSiteOrder", Line: 93, Host: `Acme\TabSites\ZtSiteD`},
		{Kind: "factory", Func: "D", Name: "Nope/ZtSiteGhost", Line: 94, Host: `Acme\TabSites\ZtSiteD`},
		// ->join 首参表位（§1.3 扩展）：原文入库，表名段在查询层剥离。
		{Kind: "table", Name: "`zt_site_join` j ON j.id=m.id", Line: 124, Host: `Acme\TabSites\ZtSiteJoin`},
		// 反引号即 quoted identifier（§1.4）：保留字 group 在反引号形里是合法表名。
		{Kind: "sql", Name: "group", Line: 133, Host: `Acme\TabSites\ZtSiteQuotedKw`},
	}
	if len(sites) != len(want) {
		t.Fatalf("位点数 = %d want %d：%s", len(sites), len(want), dumpSites(sites))
	}
	for i := range want {
		g := sites[i]
		if g.Kind != want[i].Kind || g.Name != want[i].Name || g.Func != want[i].Func ||
			g.Line != want[i].Line || g.Host != want[i].Host {
			t.Fatalf("sites[%d] = %+v want %+v", i, g, want[i])
		}
	}
	// 负面面（spec §5.1 陷阱靶）：这些名字**不得**以任何形状出现。
	joined := ""
	for _, s := range sites {
		joined += strings.ToLower(s.Name) + "|"
	}
	for _, bad := range []string{
		"zt_site_const",     // M(self::SITE) 常量不追
		"zt_site_blocked",   /* PHP 块注释 */
		"zt_site_jsstr",     // ?> 后 <script> 区
		"zt_site_dropped",   // heredoc 内 -- SQL 行注释
		"zt_site_hash",      // heredoc 内 # SQL 行注释
		"zt_site_commented", // // PHP 行注释
		"zt_site_wat",       // ->table($prefix . ' w') 运行期拼接
		"zt_site_split",     // 'select * from `' . $w 跨拼接不缝合
		"zt_site_rj",        // ->join('right join …') 连接类型前导形不是表名
	} {
		if strings.Contains(joined, bad) {
			t.Fatalf("陷阱名进了位点表：%s（%s）", bad, joined)
		}
	}
}

// 三段 snippet 逐条见 spec §5.3；期望值即 PHP 词法贪心语义的钉死。

func TestTableSiteScanUnterminatedString(t *testing.T) {
	// 未闭合 sstring：开引号一路吞到下一个 `'`（这里是 M(' 的**开**引号），
	// 与 PHP 对未闭合串的贪心处理一致；zt_snip_after 不是位点（它是串内容不是 token）。
	sites := scanSnippet(t, `<?php
class SnipA
{
    function f()
    {
        $x = 'select id from `+"`zt_snip_open`"+` where 1
        $y = M('zt_snip_after');
    }
}
`)
	if len(sites) != 1 {
		t.Fatalf("未闭合串后不该有第二个位点：%s", dumpSites(sites))
	}
	s := sites[0]
	if s.Kind != "sql" || s.Name != "zt_snip_open" || s.Line != 6 || s.Host != "SnipA" {
		t.Fatalf("sites[0] = %+v", s)
	}
}

func TestTableSiteScanInlineHTML(t *testing.T) {
	// `?>` 之后到下一个 `<?php` 之前是内联 HTML/JS，整段不参与；
	// 复位后 PHP 态照常收位点（切片 8 naiveTableScan 的毒药行形状）。
	sites := scanSnippet(t, `<?php
$before = M('zt_snip_pre');
?>
<script>
var q = 'select * from `+"`zt_snip_js`"+`';
</script>
<?php
class SnipB { $t = 'select a from `+"`zt_snip_post`"+`'; }
`)
	want := []TableSite{
		{Kind: "factory", Func: "M", Name: "zt_snip_pre", Line: 2, Host: ""},
		{Kind: "sql", Name: "zt_snip_post", Line: 8, Host: "SnipB"},
	}
	if len(sites) != 2 || sites[0].Name != want[0].Name || sites[1].Name != want[1].Name ||
		sites[0].Line != 2 || sites[1].Line != 8 || sites[1].Host != "SnipB" {
		t.Fatalf("内联 HTML 区形状不符：%s", dumpSites(sites))
	}
}

func TestTableSiteScanNowdoc(t *testing.T) {
	// nowdoc 内容整体只做 SQL 表位匹配（行号=内容行），串内的 M('…') 是文本不是 token。
	sites := scanSnippet(t, `<?php
class SnipC
{
    function g()
    {
        $sql = <<<'EOD'
select id from `+"`zt_snip_nowdoc`"+`
M('zt_snip_nowdoc_trap')
EOD;
        $x = 'select b from `+"`zt_snip_after_nowdoc`"+`';
    }
}
`)
	if len(sites) != 2 {
		t.Fatalf("nowdoc 位点数 = %d want 2：%s", len(sites), dumpSites(sites))
	}
	if sites[0].Kind != "sql" || sites[0].Name != "zt_snip_nowdoc" || sites[0].Line != 7 || sites[0].Host != "SnipC" {
		t.Fatalf("sites[0] = %+v", sites[0])
	}
	if sites[1].Kind != "sql" || sites[1].Name != "zt_snip_after_nowdoc" || sites[1].Line != 10 {
		t.Fatalf("sites[1] = %+v（heredoc 结束后行计数没复位？）", sites[1])
	}
}

func scanSnippet(t *testing.T, src string) []TableSite {
	t.Helper()
	f, err := parser.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return scanTableSites([]byte(src), f)
}

func dumpSites(sites []TableSite) string {
	var b strings.Builder
	for i, s := range sites {
		fmt.Fprintf(&b, " [%d %s/%s @%d host=%q]", i, s.Kind, s.Name, s.Line, s.Host)
	}
	return b.String()
}

// TestTableSitesSnapshotVersionGate 钉 spec §5.3 末条：v6 的两面。
// ① round-trip：TableSites 必须活着穿过序列化（漏字段/漏 tag 在这里红）；
// ② 版本闸门：伪造 v5 快照（有表归属、无位点表）必须被 Load 拒——
//
//	旧快照不 bump 就是 warm 路径上"sites 恒空"的静默假绿（切片 8 的教训本体）。
func TestTableSitesSnapshotVersionGate(t *testing.T) {
	if IDXVersion < 6 {
		t.Fatalf("IDXVersion=%d：v6（落表位点）未 bump，旧快照会被静默接受", IDXVersion)
	}
	src := []byte(`<?php
namespace Acme\Gate;
class ZtGateA
{
    function f() { return M('zt_gate_t'); }
}
`)
	f, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	fi := BuildFile("file:///tmp/gate_sites.php", f)
	if len(fi.TableSites) != 1 || fi.TableSites[0].Name != "zt_gate_t" {
		t.Fatalf("前提不成立，索引期位点没进 FileIndex：%+v", fi.TableSites)
	}
	w := New()
	w.AddFile(fi)
	dir := t.TempDir()
	p := filepath.Join(dir, "idx.json")
	if err := w.Save(p); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"TableSites"`) {
		t.Fatalf("TableSites 没进快照序列化：%s", trunc(string(raw), 300))
	}
	w2, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fi := range w2.Files {
		if len(fi.TableSites) == 1 && fi.TableSites[0].Name == "zt_gate_t" && fi.TableSites[0].Line == 5 {
			found = true
		}
	}
	if !found {
		t.Fatal("round-trip 后 TableSites 丢失（Line 1 基没保住也算这条）")
	}

	var snap map[string]any
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if v, _ := snap["Version"].(float64); int(v) != IDXVersion {
		t.Fatalf("快照版本 %v != IDXVersion %d", snap["Version"], IDXVersion)
	}
	stale := filepath.Join(dir, "stale.json")
	snap["Version"] = 5
	b, _ := json.Marshal(snap)
	if err := os.WriteFile(stale, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(stale); err == nil {
		t.Fatal("v5 旧快照被 Load 接受——warm 路径会静默回空 sites")
	}
}
