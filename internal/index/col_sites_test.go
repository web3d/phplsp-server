package index

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/web3d/phplsp-server/internal/parser"
)

// ScanColumnSites 的表驱动钉桩：docs/spec-impact-exit.md §3.2/§3.3/§7.2 的词法事实层。
// 每个"关键行为"一个用例；源码全部内联（不新增 testdata 文件）。

func colScan(t *testing.T, src, col string) []ColumnSite {
	t.Helper()
	f, err := parser.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return ScanColumnSites([]byte(src), f, col)
}

func dumpColSites(sites []ColumnSite) string {
	var b strings.Builder
	for i, s := range sites {
		fmt.Fprintf(&b, " [%d v=%s e=%s var=%q lit=%v h=%q/%s host=%q off=%d]",
			i, s.Verb, s.Entry, s.Var, s.Literal, s.Handle, s.HandleKind, s.Host, s.ColOff)
	}
	return b.String()
}

// wantCol 是断言模板：零值字段表示"不关心"（Line/ColOff 之外的强字段逐条钉）。
type wantCol struct {
	Line   int // 0 ⇒ 由源码字符串定位自动换算
	Verb   string
	Entry  string
	Var    string
	Lit    bool
	Handle string
	Kind   string
	Host   string
}

// lineOfFrag 返回 frag 首次出现的 1 基行号（源码内联后不再手数行号）。
func lineOfFrag(t *testing.T, src, frag string) int {
	t.Helper()
	i := strings.Index(src, frag)
	if i < 0 {
		t.Fatalf("源码里没有片段 %q", frag)
	}
	return strings.Count(src[:i], "\n") + 1
}

// colOffOnLine 返回 col 在 frag 所在行内的字节偏移（本行首个词边界出现处）。
func colOffOnLine(t *testing.T, src, frag, col string) int {
	t.Helper()
	li := strings.Index(src, frag)
	if li < 0 {
		t.Fatalf("源码里没有片段 %q", frag)
	}
	ls := strings.LastIndex(src[:li], "\n") + 1
	le := strings.Index(src[li:], "\n")
	hi := len(src)
	if le >= 0 {
		hi = li + le
	}
	lower := strings.ToLower(src[ls:hi])
	p := 0
	for {
		i := strings.Index(lower[p:], strings.ToLower(col))
		if i < 0 {
			return -1
		}
		i += p
		okL := i == 0 || !isIdentByte(lower[i-1])
		e := i + len(col)
		okR := e >= len(lower) || !isIdentByte(lower[e])
		if okL && okR {
			return i
		}
		p = i + 1
	}
}

func checkColSites(t *testing.T, src, col string, want []wantCol) []ColumnSite {
	t.Helper()
	sites := colScan(t, src, col)
	if len(sites) != len(want) {
		t.Fatalf("位点数 = %d want %d：%s", len(sites), len(want), dumpColSites(sites))
	}
	for i := range want {
		g, w := sites[i], want[i]
		if w.Line > 0 && g.Line != w.Line {
			t.Fatalf("sites[%d].Line = %d want %d：%s", i, g.Line, w.Line, dumpColSites(sites))
		}
		if g.Verb != w.Verb || g.Entry != w.Entry || g.Var != w.Var || g.Literal != w.Lit ||
			g.Handle != w.Handle || g.HandleKind != w.Kind || g.Host != w.Host {
			t.Fatalf("sites[%d] = %+v want %+v（%s）", i, g, w, dumpColSites(sites))
		}
	}
	return sites
}

// 关键行为 1：字面量数组消费 ⇒ Literal、Var=""、predicate。
func TestScanColumnSitesLiteralArray(t *testing.T) {
	src := `<?php
namespace Acme\Kb;
class Kb1
{
    public function f()
    {
        $list = $this->where(['status' => 1]);
        return $list;
    }
}
`
	sites := checkColSites(t, src, "status", []wantCol{{
		Line: lineOfFrag(t, src, "$list = $this->where"), Verb: "where", Entry: "predicate",
		Var: "", Lit: true, Handle: "$this", Kind: "this", Host: `Acme\Kb\Kb1`,
	}})
	if want := colOffOnLine(t, src, "$list = $this->where", "status"); sites[0].ColOff != want {
		t.Fatalf("ColOff = %d want %d", sites[0].ColOff, want)
	}
}

// 关键行为 2：变量消费 ⇒ Var 给名、Literal=false、ColOff=-1（taint 由调用方跑）。
func TestScanColumnSitesVarArg(t *testing.T) {
	src := `<?php
$order = M('order');
$order->where($where);
`
	checkColSites(t, src, "status", []wantCol{{
		Line: lineOfFrag(t, src, "$order->where($where)"), Verb: "where", Entry: "predicate",
		Var: "where", Lit: false, Handle: "$order", Kind: "var", Host: "",
	}})
}

// 关键行为 3：一行链式两环 ⇒ 每动词一环一个位点；首环=链头，次环 kind=chain。
func TestScanColumnSitesChainPerVerb(t *testing.T) {
	src := `<?php
$r = $order->where($where)->where(['status' => 1]);
`
	got := checkColSites(t, src, "status", []wantCol{
		{Line: 2, Verb: "where", Entry: "predicate", Var: "where", Lit: true, Handle: "$order", Kind: "var"},
		{Line: 2, Verb: "where", Entry: "predicate", Var: "", Lit: true, Handle: "$order->where($where)", Kind: "chain"},
	})
	// ColOff 是行内首个词边界命中（第一环消费的是变量，但 status 在本行字面量里可见）。
	off := colOffOnLine(t, src, "$r = $order->where", "status")
	for i := range got {
		if got[i].ColOff != off {
			t.Fatalf("sites[%d].ColOff = %d want %d", i, got[i].ColOff, off)
		}
	}
}

// 关键行为 4：$this 接收符 ⇒ Handle "$this"、kind=this。
func TestScanColumnSitesThisReceiver(t *testing.T) {
	src := `<?php
class Kb4
{
    public function f()
    {
        return $this->field('status');
    }
}
`
	checkColSites(t, src, "status", []wantCol{{
		Line: lineOfFrag(t, src, "return $this->field"), Verb: "field", Entry: "projection",
		Var: "", Lit: true, Handle: "$this", Kind: "this", Host: "Kb4",
	}})
}

// 关键行为 5：D/M/I 全局工厂 ⇒ kind=factory，Handle 保留引号原文。
func TestScanColumnSitesFactoryHandles(t *testing.T) {
	src := `<?php
$a = D('Order')->where(['status' => 1]);
$b = M('order')->where(['status' => 'ok']);
$c = $this->where(array('status' => I('get.status')));
`
	checkColSites(t, src, "status", []wantCol{
		{Line: 2, Verb: "where", Entry: "predicate", Var: "", Lit: true, Handle: "D('Order')", Kind: "factory"},
		{Line: 3, Verb: "where", Entry: "predicate", Var: "", Lit: true, Handle: "M('order')", Kind: "factory"},
		{Line: 4, Verb: "where", Entry: "predicate", Var: "", Lit: true, Handle: "$this", Kind: "this"},
	})
}

// 关键行为 6：new 限定类 ⇒ kind=new，Handle 取 new 表达式原文。
func TestScanColumnSitesNewReceiver(t *testing.T) {
	src := `<?php
$r = (new \Acme\Insurance\Model\Order())->where(['status' => 1]);
`
	checkColSites(t, src, "status", []wantCol{{
		Line: 2, Verb: "where", Entry: "predicate", Var: "", Lit: true,
		Handle: `new \Acme\Insurance\Model\Order()`, Kind: "new",
	}})
}

// 关键行为 7：静态调用与静态工厂链 ⇒ kind=static。
func TestScanColumnSitesStaticReceiver(t *testing.T) {
	src := `<?php
$r = Order::getModel()->where(['status' => 1]);
$x = X::find('status');
`
	checkColSites(t, src, "status", []wantCol{
		{Line: 2, Verb: "where", Entry: "predicate", Var: "", Lit: true, Handle: "Order::getModel()", Kind: "static"},
		{Line: 3, Verb: "find", Entry: "projection", Var: "", Lit: true, Handle: "X", Kind: "static"},
	})
}

// 关键行为 8：词边界闸——order_status / status_text / getStatus() 一律不 fire。
func TestScanColumnSitesWordBoundary(t *testing.T) {
	src := `<?php
class Kb8
{
    public function f()
    {
        $a = $row['order_status'];
        $b = $row['status_text'];
        $c = $order->getStatus();
        $d = $order->where(['pay_status' => 1]);
        $e = $order->where(['status' => self::STATUS_PAYED]);
        return [$a, $b, $c, $d, $e];
    }
}
`
	sites := checkColSites(t, src, "status", []wantCol{{
		// 只有第 10 行的真 'status' 键成位点；STATUS_PAYED 常量名粘着下划线，不数。
		Line: lineOfFrag(t, src, "$e = $order->where"), Verb: "where", Entry: "predicate",
		Var: "", Lit: true, Handle: "$order", Kind: "var", Host: "Kb8",
	}})
	if sites[0].ColOff != colOffOnLine(t, src, "$e = $order->where", "status") {
		t.Fatalf("ColOff = %d（%s）", sites[0].ColOff, dumpColSites(sites))
	}
}

// 关键行为 9：注释（//、#、/* */、docblock）、`?>` 后内联 HTML、串里的伪动词都不成位点；
// 行尾注释里的 col 不算"本行可见"（Literal 必须为 false）。
func TestScanColumnSitesIgnoredContexts(t *testing.T) {
	src := `<?php
class Kb9
{
    /** docblock: $db->query('status') 不算 */
    public function f()
    {
        // $db->query('status');
        # $db->query('status');
        /* $db->execute("status = 1"); */
        $s = '$db->query("status")';
        $db->query($x); // status 只在行尾注释里 ⇒ Literal=false
        return $s;
    }
}
?>
<div>$db->query('status')</div>
<?php
$after = $db->query($y);
`
	// 期望恰两条：query($x)（Var=x、Lit=false）与 $after 行的 query($y)。
	// `$s = '...'` 行：串里的 ->query 被字符串态吞掉，不成事件（表面对象就是它自己也带 status）。
	checkColSites(t, src, "status", []wantCol{
		{Line: lineOfFrag(t, src, "$db->query($x); //"), Verb: "query", Entry: "rawsql",
			Var: "x", Lit: false, Handle: "$db", Kind: "var", Host: "Kb9"},
		{Line: lineOfFrag(t, src, "$after = $db->query"), Verb: "query", Entry: "rawsql",
			Var: "y", Lit: false, Handle: "$db", Kind: "var", Host: ""},
	})
}

// 关键行为 10：heredoc 体不检文本（本切片欠报，见 col_sites.go 注释）——
// `$db->query($sql)` 照常成位点，但 Literal=false、ColOff=-1，绝不把串里的 status 谎成本行事实。
func TestScanColumnSitesHeredocQuery(t *testing.T) {
	src := `<?php
$sql = <<<SQL
select ` + "`status`" + ` from order_table where id = 1
SQL;
$res = $db->query($sql);
$echo = "multi
line status string";
$n = $db->execute($echo);
`
	sites := checkColSites(t, src, "status", []wantCol{
		{Line: lineOfFrag(t, src, "$res = $db->query"), Verb: "query", Entry: "rawsql",
			Var: "sql", Lit: false, Handle: "$db", Kind: "var"},
		{Line: lineOfFrag(t, src, "$n = $db->execute"), Verb: "execute", Entry: "rawsql",
			Var: "echo", Lit: false, Handle: "$db", Kind: "var"},
	})
	if sites[0].ColOff != -1 || sites[1].ColOff != -1 {
		t.Fatalf("跨行/掩码串不得给 ColOff：%s", dumpColSites(sites))
	}
}

// 关键行为 11：同行反引号列名（原生 SQL）⇒ rawsql + Literal，反引号是合法词边界。
func TestScanColumnSitesBacktickRawSQL(t *testing.T) {
	src := `<?php
$db->execute("update order_table set ` + "`status`" + ` = 1 where id = 2");
`
	sites := checkColSites(t, src, "status", []wantCol{{
		Line: 2, Verb: "execute", Entry: "rawsql", Var: "", Lit: true, Handle: "$db", Kind: "var",
	}})
	if want := colOffOnLine(t, src, "$db->execute", "status"); sites[0].ColOff != want || want < 0 {
		t.Fatalf("ColOff = %d want %d", sites[0].ColOff, want)
	}
}

// §3.3 四态归一表全动词覆盖 + unknown 桶（不许并进四态、不许静默丢）。
func TestScanColumnSitesEntryMapping(t *testing.T) {
	src := `<?php
$db->where(['status' => 1]);
$db->having(['status' => 1]);
$db->order('status desc');
$db->exp('status');
$db->whereOr(['status' => 1]);
$db->whereIn('status', [1, 2]);
$db->whereBetween('status', [1, 2]);
$db->save($order);
$db->update(['status' => 2]);
$db->delete(['status' => 0]);
$db->inc('status');
$db->data($payload);
$db->setField(['status' => 3]);
$db->field('status');
$db->fieldRaw('status');
$db->getField('status');
$db->getFieldSet('status');
$db->select('status');
$db->find('status');
$db->findOne('status');
$db->count('status');
$db->max('status');
$db->min('status');
$db->sum('status');
$db->avg('status');
$db->query($sql);
$db->execute($sql);
$db->group('status');
$db->dec('status');
$db->join('t ON t.status = s.id');
$db->whereRaw('status = 1');
$db->havingRaw('status = 1');
$db->orderRaw('status desc');
`
	type we struct {
		verb  string
		entry string
	}
	rows := []we{
		{"where", "predicate"}, {"having", "predicate"}, {"order", "predicate"},
		{"exp", "predicate"}, {"whereOr", "predicate"}, {"whereIn", "predicate"},
		{"whereBetween", "predicate"},
		{"save", "write"}, {"update", "write"}, {"delete", "write"},
		{"inc", "write"}, {"data", "write"}, {"setField", "write"},
		{"field", "projection"}, {"fieldRaw", "projection"}, {"getField", "projection"},
		{"getFieldSet", "projection"}, {"select", "projection"}, {"find", "projection"},
		{"findOne", "projection"}, {"count", "projection"}, {"max", "projection"},
		{"min", "projection"}, {"sum", "projection"}, {"avg", "projection"},
		{"query", "rawsql"}, {"execute", "rawsql"},
		{"group", "unknown"}, {"dec", "unknown"}, {"join", "unknown"},
		{"whereRaw", "unknown"}, {"havingRaw", "unknown"}, {"orderRaw", "unknown"},
	}
	want := make([]wantCol, len(rows))
	for i, r := range rows {
		w := wantCol{Line: i + 2, Verb: r.verb, Entry: r.entry, Handle: "$db", Kind: "var"}
		switch r.verb {
		case "save":
			w.Var, w.Lit = "order", false
		case "data":
			w.Var, w.Lit = "payload", false
		case "query", "execute":
			w.Var, w.Lit = "sql", false
		default:
			w.Lit = true
		}
		want[i] = w
	}
	sites := colScan(t, src, "status")
	if len(sites) != len(rows) {
		t.Fatalf("位点数 = %d want %d：%s", len(sites), len(rows), dumpColSites(sites))
	}
	for i := range rows {
		g := sites[i]
		if g.Line != i+2 || g.Verb != rows[i].verb || g.Entry != rows[i].entry {
			t.Fatalf("sites[%d] = %+v want verb=%s entry=%s @%d：%s",
				i, g, rows[i].verb, rows[i].entry, i+2, dumpColSites(sites))
		}
		if want[i].Lit != g.Literal || want[i].Var != g.Var {
			t.Fatalf("sites[%d] lit/var = %v/%q want %v/%q", i, g.Literal, g.Var, want[i].Lit, want[i].Var)
		}
	}
}

// 发射过滤器与入参护栏：col 空/带非标识符字节整趟作废；无 lit 无 var 的动词不进 sites；
// col 比较大小写不敏感；输出按行升序。
func TestScanColumnSitesGuardsAndFilter(t *testing.T) {
	f, err := parser.Parse([]byte(`<?php
$order->select();
$this->where(['status' => 1]);
`))
	if err != nil {
		t.Fatal(err)
	}
	src := []byte(`<?php
$order->select();
$this->where(['status' => 1]);
`)
	if got := ScanColumnSites(src, f, ""); got != nil {
		t.Fatalf("空 col 必须整趟作废：%s", dumpColSites(got))
	}
	if got := ScanColumnSites(src, f, "get.status"); got != nil {
		t.Fatalf("点形 col 不得做部分匹配：%s", dumpColSites(got))
	}
	got := ScanColumnSites(src, f, "STATUS") // 大小写不敏感
	if len(got) != 1 || got[0].Verb != "where" || !got[0].Literal {
		t.Fatalf("select() 无 lit 无 var 不得进 sites，STATUS 大小写须不敏感：%s", dumpColSites(got))
	}
	if got[0].ColOff != 15 { // `$this->where(['` 共 15 字节，status 从行内偏移 15 起
		t.Fatalf("ColOff = %d want 19", got[0].ColOff)
	}
}

// 回归护栏：CRLF 文件里行号/行内偏移口径不漂（本仓 phpls-netbeans 侧刚修过同类 bug）。
func TestScanColumnSitesCRLF(t *testing.T) {
	src := "<?php\r\n$db = M('order');\r\n$db->where(['status' => 1]);\r\n"
	sites := checkColSites(t, src, "status", []wantCol{{
		Line: 3, Verb: "where", Entry: "predicate", Var: "", Lit: true, Handle: "$db", Kind: "var",
	}})
	if want := strings.Index(src, "status") - (len("<?php\r\n$db = M('order');\r\n")); sites[0].ColOff != want {
		t.Fatalf("CRLF 行内偏移 = %d want %d", sites[0].ColOff, want)
	}
}

// 链式跨行：落点行=动词行，Handle 取到链头原文（receiver 回越过换行但停在 ';' 语句边界内）。
func TestScanColumnSitesMultilineChain(t *testing.T) {
	src := `<?php
$r = $order
    ->where($w)
    ->where(['status' => 1]);
`
	checkColSites(t, src, "status", []wantCol{
		{Line: 3, Verb: "where", Entry: "predicate", Var: "w", Lit: false, Handle: "$order", Kind: "var"},
		{Line: 4, Verb: "where", Entry: "predicate", Var: "", Lit: true,
			Handle: "$order\n    ->where($w)", Kind: "chain"},
	})
}

// TestScanColumnSitesChainAttribution 钉住同行多环链的归属（复核禅道 DAO 链时发现的语义缺陷）。
//
// `select('id, title')->from(TABLE_STORY)->where('id')` 三环在同一行：
// 只有 select 环的实参里有列名。若归并只看"行内可见"，每环都声称拿到了列，
// entry 会被排前的 where 环抢走 ⇒ 投影误标成 predicate/where（禅道实测 18/22 条如此）。
func TestScanColumnSitesChainAttribution(t *testing.T) {
	src := []byte("<?php\nclass ZtChainModel\n{\n    public function ztChainTitle()\n    {\n        return $this->dao->select('id, title')->from(TABLE_STORY)->where('id')->in($ids)->fetchAll();\n    }\n}\n")
	f, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	sites := ScanColumnSites(src, f, "title")
	if len(sites) == 0 {
		t.Fatal("一条位点都没有：链式归属判定失效")
	}
	var carriers []ColumnSite
	for _, s := range sites {
		if s.InArg {
			carriers = append(carriers, s)
		}
	}
	if len(carriers) != 1 {
		t.Fatalf("恰好一个环应声称拿到列，实得 %d：%+v", len(carriers), carriers)
	}
	if carriers[0].Entry != "projection" || !strings.EqualFold(carriers[0].Verb, "select") {
		t.Errorf("承载环应是 select/projection，实得 verb=%s entry=%s", carriers[0].Verb, carriers[0].Entry)
	}
	for _, s := range sites {
		if !s.InArg && s.ArgAbs >= 0 {
			t.Errorf("InArg 与 ArgAbs 不自洽：%+v", s)
		}
	}
}

// TestScanColumnSitesCallCloseCapped 钉住成本闸：未闭合的 '(' 不得扫穿整份文件。
func TestScanColumnSitesCallCloseCapped(t *testing.T) {
	// 半截字符串 + 永不闭合的动词括号：早先版本在这里一路扫到 EOF，
	// 全仓查询退化成"事件数 × 文件大小"，实测 200 s 不返回。
	body := "<?php\nclass ZtCapModel\n{\n    public function ztCap()\n    {\n        $this->where(\"oops " + strings.Repeat("x", 5000) + "\n    }\n}\n"
	f, err := parser.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { done <- len(ScanColumnSites([]byte(body), f, "title")) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ScanColumnSites 在未闭合括号上卡住：跨度上限失效")
	}
}
