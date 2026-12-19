package index

import (
	"fmt"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/parser"
)

// —— P6 第一片（跨仓取证 §2 的禅道通道）：define('TABLE_X', …) 表名常量还原。
// 源码全部内联（不落 testdata 文件），任务书六条规则各一个测试。

// ctBT 反引号字面量（禅道 "`' . $p . 'x`'" 拼接形要往 Go raw string 里塞反引号，
// 沿袭 table_sites_test.go 的 +"`"+ 写法，只是这里频次高到值得一个常量）。
const ctBT = "`"

func scanConstSnippet(t *testing.T, src string) []ConstTable {
	t.Helper()
	f, err := parser.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return ScanConstTables([]byte(src), f)
}

func dumpConstTables(list []ConstTable) string {
	var b strings.Builder
	for i, c := range list {
		fmt.Fprintf(&b, " [%d %s Table=%q Logical=%q Pfx=%q @%d st=%s]",
			i, c.Name, c.Table, c.Logical, c.PrefixSrc, c.Line, c.State)
	}
	return b.String()
}

// wantCT 断言模板：Frag 非空时用 lineOfFrag 换算 1 基行号（源码内联后不手数行号）。
type wantCT struct {
	Name    string
	State   ConstTableState
	Table   string
	Logical string
	Prefix  string // PrefixSrc
	Frag    string
}

func assertConstTables(t *testing.T, src string, got []ConstTable, want []wantCT) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("表名常量数 = %d want %d：%s", len(got), len(want), dumpConstTables(got))
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.Name != w.Name || g.State != w.State || g.Table != w.Table ||
			g.Logical != w.Logical || g.PrefixSrc != w.Prefix {
			t.Fatalf("consts[%d] = %+v want %+v", i, g, w)
		}
		if w.Frag != "" {
			if wl := lineOfFrag(t, src, w.Frag); g.Line != wl {
				t.Fatalf("consts[%d] %s Line = %d want %d（frag %q）", i, g.Name, g.Line, wl, w.Frag)
			}
		}
		if g.File != "" {
			t.Fatalf("consts[%d] Scan 期 File 必须留空（调用方回填）：%+v", i, g)
		}
	}
}

// 规则 1：禅道主形 `define('TABLE_STORY', '`' . $config->db->prefix . 'story`')`——
// Table 还原成含占位前缀的 "{prefix}story"，PrefixSrc 记取值线索，Logical=story。
// **前缀未定不得凭空造出 zt_story**（"zt_" 是禅道默认值，不是本文件的事实）。
func TestConstTablesRule1ZentaoPrefixedConcat(t *testing.T) {
	src := `<?php
if (!defined('TABLE_STORY')) define('TABLE_STORY', '` + "`'" + ` . $config->db->prefix . '` + "story`'" + `);
define('TABLE_SEARCHDICT', $config->db->prefix . 'searchdict');
define('TABLE_WPPOSTS', $tablePrefix . 'posts');
define('TABLE_DEDE', DB_PREFIX . 'dede_archives');
define('TABLE_GLOBALS', $GLOBALS['table_prefix'] . 'users');
`
	got := scanConstSnippet(t, src)
	assertConstTables(t, src, got, []wantCT{
		{Name: "TABLE_STORY", State: ConstTablePrefixed, Table: "{prefix}story", Logical: "story",
			Prefix: "$config->db->prefix", Frag: "define('TABLE_STORY'"},
		{Name: "TABLE_SEARCHDICT", State: ConstTablePrefixed, Table: "{prefix}searchdict", Logical: "searchdict",
			Prefix: "$config->db->prefix", Frag: "TABLE_SEARCHDICT'"},
		{Name: "TABLE_WPPOSTS", State: ConstTablePrefixed, Table: "{prefix}posts", Logical: "posts",
			Prefix: "$tablePrefix", Frag: "TABLE_WPPOSTS'"},
		{Name: "TABLE_DEDE", State: ConstTablePrefixed, Table: "{prefix}dede_archives", Logical: "dede_archives",
			Prefix: "DB_PREFIX", Frag: "TABLE_DEDE'"},
		{Name: "TABLE_GLOBALS", State: ConstTablePrefixed, Table: "{prefix}users", Logical: "users",
			Prefix: "$GLOBALS['table_prefix']", Frag: "TABLE_GLOBALS'"},
	})
	for _, c := range got {
		if strings.Contains(c.Table, "zt_") {
			t.Fatalf("凭空造出了禅道默认前缀：%s %+v", c.Name, c)
		}
	}
}

// 规则 2：纯字面量 define 直接命中；已含前缀保留原样、不猜拆；外层反引号剥掉；
// 全字面量多段拼接先还原成整串。
func TestConstTablesRule2PureLiteral(t *testing.T) {
	src := `<?php
define('TABLE_X', 'x');
define('TABLE_Y', 'zt_y');
define('TABLE_Z', '` + ctBT + `zt_z` + ctBT + `');
define('TABLE_W', 'pre_' . 'fix_t');
define("TABLE_Q", "dq");
`
	got := scanConstSnippet(t, src)
	assertConstTables(t, src, got, []wantCT{
		{Name: "TABLE_X", State: ConstTableLiteral, Table: "x", Frag: "TABLE_X'"},
		{Name: "TABLE_Y", State: ConstTableLiteral, Table: "zt_y", Frag: "TABLE_Y'"}, // 不猜 "zt_" 是前缀 → Logical 空
		{Name: "TABLE_Z", State: ConstTableLiteral, Table: "zt_z", Frag: "TABLE_Z'"},
		{Name: "TABLE_W", State: ConstTableLiteral, Table: "pre_fix_t", Frag: "TABLE_W'"},
		{Name: "TABLE_Q", State: ConstTableLiteral, Table: "dq", Frag: "TABLE_Q"},
	})
	for _, c := range got {
		if c.Logical != "" || c.PrefixSrc != "" {
			t.Fatalf("纯字面量不该有去前缀/前缀线索：%+v", c)
		}
	}
}

// 规则 3：拼接带非前缀运行期项（变量/他常量/函数调用/插值 dstring）→ runtime，
// Table 不还原但**在返回里可区分**"值依赖运行期"与"值不是表名"（not_table）；
// 名不像表名且不可还原的 define 整条不收录（防灌噪声）。
func TestConstTablesRule3RuntimeVsNotTable(t *testing.T) {
	src := `<?php
define('TABLE_R1', '` + "`'" + ` . $config->db->name . '` + "r1`'" + `);
define('TABLE_R2', '` + "`'" + ` . DB_NAME . '` + "r2`'" + `);
define('TABLE_R3', sprintf('%s_user', $env));
define('TABLE_R4', "` + `zt_${env}_r4` + `");
define('TABLE_N1', 'select * from t where 1');
define('TABLE_N2', 5);
define('APP_MODE', $runtime);
define('APP_TAG', 'release-1');
`
	got := scanConstSnippet(t, src)
	assertConstTables(t, src, got, []wantCT{
		{Name: "TABLE_R1", State: ConstTableRuntime, Table: "", Frag: "TABLE_R1'"},
		{Name: "TABLE_R2", State: ConstTableRuntime, Table: "", Frag: "TABLE_R2'"},
		{Name: "TABLE_R3", State: ConstTableRuntime, Table: "", Frag: "TABLE_R3'"},
		{Name: "TABLE_R4", State: ConstTableRuntime, Table: "", Frag: "TABLE_R4'"},  // 插值 dstring＝运行期
		{Name: "TABLE_N1", State: ConstTableNotTable, Table: "", Frag: "TABLE_N1'"}, // 静态可判：值不是表名
		{Name: "TABLE_N2", State: ConstTableNotTable, Table: "", Frag: "TABLE_N2'"}, // 数字＝静态标量
	})
}

// 规则 4（本项目踩过的坑：naive 正则扫会假命中）——已注释、`?>` 后内联 HTML、
// heredoc/nowdoc 体、字符串内容里的同名 define 一律不产出；有效 define 照常、
// 复位后行计数不漂。类常量 `const TABLE_X = '…'` 形本片不收（欠覆盖已登记）。
func TestConstTablesRule4LexerTraps(t *testing.T) {
	src := `<?php
// define('TABLE_C1', 'c1');
# define('TABLE_C2', 'c2');
/* define('TABLE_C3', 'c3'); */
/**
 * docblock 散文里 define('TABLE_C4', 'c4'); 不是事实
 */
define('TABLE_OK1', '` + "`'" + ` . $config->db->prefix . '` + "ok1`'" + `);
?>
<script>
var d = 'define("TABLE_H1", "h1")';
</script>
<?php
$h = <<<EOD
define('TABLE_H2', 'h2');
EOD;
$n = <<<'EOT'
define('TABLE_H3', 'h3');
EOT;
class TrapConstScan {
    const TABLE_INSIDE = 'inner';
    public $s = 'define("TABLE_H4", "h4")';
}
define('TABLE_OK2', 'ok2');
`
	got := scanConstSnippet(t, src)
	assertConstTables(t, src, got, []wantCT{
		{Name: "TABLE_OK1", State: ConstTablePrefixed, Table: "{prefix}ok1", Logical: "ok1",
			Prefix: "$config->db->prefix", Frag: "define('TABLE_OK1'"},
		{Name: "TABLE_OK2", State: ConstTableLiteral, Table: "ok2", Frag: "define('TABLE_OK2'"},
	})
	joined := ""
	for _, c := range got {
		joined += c.Name + "|"
	}
	for _, bad := range []string{"TABLE_C1", "TABLE_C2", "TABLE_C3", "TABLE_C4",
		"TABLE_H1", "TABLE_H2", "TABLE_H3", "TABLE_H4", "TABLE_INSIDE"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("陷阱 define 进了结果表：%s（%s）", bad, joined)
		}
	}
}

// 规则 5：同一常量重复 define（条件加载）→ 返回两条、不去重、文件序；
// ResolveTableRef 取列表中第一条可还原的，优先级决策留给调用方。
func TestConstTablesRule5DuplicateDefines(t *testing.T) {
	src := `<?php
if (!defined('TABLE_DUP')) define('TABLE_DUP', '` + "`'" + ` . $config->db->prefix . '` + "dup`'" + `);
define('TABLE_DUP', 'dup2');
`
	got := scanConstSnippet(t, src)
	assertConstTables(t, src, got, []wantCT{
		{Name: "TABLE_DUP", State: ConstTablePrefixed, Table: "{prefix}dup", Logical: "dup",
			Prefix: "$config->db->prefix", Frag: "if (!defined('TABLE_DUP')"},
		{Name: "TABLE_DUP", State: ConstTableLiteral, Table: "dup2", Frag: "TABLE_DUP', 'dup2'"},
	})
	res, ok := ResolveTableRef("TABLE_DUP", got)
	if !ok || res.Line != got[0].Line || res.State != ConstTablePrefixed {
		t.Fatalf("Resolve 应取第一条可还原（列表序），实得 %+v ok=%v", res, ok)
	}
}

// 规则 6 + Resolve 语义：词边界与大小写——TABLE_STORY2 / my_TABLE_STORY 不得命中
// TABLE_STORY；define 常量大小写敏感；引用方前导 `\` 全局分隔符可剥。
func TestConstTablesRule6WordBoundaryAndResolve(t *testing.T) {
	src := `<?php
define('TABLE_STORY2', 'story2');
define('my_TABLE_STORY', 'my');
define('table_lower', 'low');
$TABLE_STORY = 'shadow';   // 变量不是常量 define
if (defined('TABLE_UNDEF')) { echo 1; } // defined() 守卫不产事实
`
	got := scanConstSnippet(t, src)
	if len(got) != 3 {
		t.Fatalf("常量数 = %d want 3：%s", len(got), dumpConstTables(got))
	}
	if c, ok := ResolveTableRef("TABLE_STORY", got); ok || c.Name != "" {
		t.Fatalf("词边界被越（TABLE_STORY2/my_TABLE_STORY 冒充 TABLE_STORY）：%+v ok=%v", c, ok)
	}
	if c, ok := ResolveTableRef("TABLE_STORY2", got); !ok || c.Table != "story2" {
		t.Fatalf("TABLE_STORY2 应精确命中：%+v ok=%v", c, ok)
	}
	if c, ok := ResolveTableRef(`\TABLE_STORY2`, got); !ok || c.Table != "story2" {
		t.Fatalf(`\TABLE_STORY2 全局分隔符形应命中：%+v ok=%v`, c, ok)
	}
	if c, ok := ResolveTableRef("my_TABLE_STORY", got); !ok || c.Table != "my" {
		t.Fatalf("my_TABLE_STORY 应命中自身：%+v ok=%v", c, ok)
	}
	if c, ok := ResolveTableRef("TABLE_LOWER", got); ok || c.Name != "" {
		t.Fatalf("define 常量大小写敏感，TABLE_LOWER 不得命中 table_lower：%+v ok=%v", c, ok)
	}
	if c, ok := ResolveTableRef("table_lower", got); !ok || c.Table != "low" {
		t.Fatalf("table_lower 应精确命中自身：%+v ok=%v", c, ok)
	}
	// 未命中原因三分（ResolveTableRef 文档口径）：
	// ① 未定义 → 零值；②/③ 见 TestConstTablesResolveReasons。
	if c, ok := ResolveTableRef("TABLE_UNDEF", got); ok || c != (ConstTable{}) {
		t.Fatalf("未定义应回零值+false（值里有 defined() 守卫也不算）：%+v ok=%v", c, ok)
	}
}

// ResolveTableRef 的"已定义但不可还原"半边：返回条目本身（State 自证原因），ok=false。
func TestConstTablesResolveReasons(t *testing.T) {
	src := `<?php
define('TABLE_RT', '` + "`'" + ` . getPrefix() . '` + "rt`'" + `);
define('TABLE_NT', 'join a b c');
`
	got := scanConstSnippet(t, src)
	if c, ok := ResolveTableRef("TABLE_RT", got); ok || c.State != ConstTableRuntime || c.Name != "TABLE_RT" {
		t.Fatalf("runtime 未命中应带因返回：%+v ok=%v", c, ok)
	}
	if c, ok := ResolveTableRef("TABLE_NT", got); ok || c.State != ConstTableNotTable || c.Name != "TABLE_NT" {
		t.Fatalf("not_table 未命中应带因返回：%+v ok=%v", c, ok)
	}
}

// 收录判据钉桩：值静态还原成表名形状→不看常量名一律收；不可还原且名不含 TABLE 词段→不收。
func TestConstTablesInclusionPolicy(t *testing.T) {
	src := `<?php
define('APP_NAME', 'MyApp');            // 值形状是表名 → 收（literal）
define('APP_MODE', 'cli');              // 同上
define('APP_DEBUG', true);              // 不可还原 + 名不像表名 → 不收
define('MODE', $config->db->name);      // 同上
define('TABLE_OK', 'ok');               // 基准对照组
`
	got := scanConstSnippet(t, src)
	assertConstTables(t, src, got, []wantCT{
		{Name: "APP_NAME", State: ConstTableLiteral, Table: "MyApp", Frag: "APP_NAME'"},
		{Name: "APP_MODE", State: ConstTableLiteral, Table: "cli", Frag: "APP_MODE'"},
		{Name: "TABLE_OK", State: ConstTableLiteral, Table: "ok", Frag: "TABLE_OK'"},
	})
}
