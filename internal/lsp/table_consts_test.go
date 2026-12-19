package lsp

import (
	"encoding/json"
	"strings"
	"testing"
)

// 本文件钉 $/phpls/table 的 **consts 段**（禅道式 `define('TABLE_X', 前缀拼接)` 归属通道）：
// 事实层 `internal/index/const_tables.go` 已 merge（f3b2e75），这里钉的是出口接进后的
// 匹配规则、占位不展开、状态硬闸、referencedBy 的词法口径，以及空值/空答归因两件套。
// fixture：testdata/fixtures/ztconstown.php。

const ztOwnFixture = "ztconstown.php"

// ztOwnLine 取 fixture 里首个含 needle 的行号（1 基）——行号随 fixture 演进，
// 硬编码数字会随插入注释漂移，故按锚点取。
func ztOwnLine(t *testing.T, texts map[string][]byte, needle string) int {
	t.Helper()
	src, ok := texts[ztOwnFixture]
	if !ok {
		t.Fatalf("fixture %s 未被载入", ztOwnFixture)
	}
	for i, ln := range strings.Split(string(src), "\n") {
		if strings.Contains(ln, needle) {
			return i + 1
		}
	}
	t.Fatalf("fixture %s 里找不到锚点 %q", ztOwnFixture, needle)
	return 0
}

// ztOwnConst 取命中条目（按常量名），取不到即失败。
func ztOwnConst(t *testing.T, res tableResult, name string) tableConst {
	t.Helper()
	for _, c := range res.Consts {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("consts 里没有 %s：%+v", name, res.Consts)
	return tableConst{}
}

// TestTableConstsPrefixedHit 钉占位形（prefixed）的正控：查询 `story` 必须命中
// `TABLE_ZTOWN_STORY`，且 table/logical/state/prefixSrc 四项与事实层一致。
func TestTableConstsPrefixedHit(t *testing.T) {
	s, _, texts := fixtureServer(t)
	res := callTable(t, s, `{"table":"story"}`)
	if res.ConstsTotal == 0 {
		t.Fatalf("禅道式 define 表名常量未进 consts 段：constsTotal=%d classes=%d", res.ConstsTotal, res.Total)
	}
	c := ztOwnConst(t, res, "TABLE_ZTOWN_STORY")
	// **占位原样回显**：绝不展开成 `zt_story` 之类的猜测名（index/const_tables.go:40-43 的理由）。
	if c.Table != "{prefix}story" {
		t.Errorf("prefixed 的 table 应是占位原样 {prefix}story，实得 %q", c.Table)
	}
	if c.Logical != "story" || c.State != "prefixed" {
		t.Errorf("logical/state 不符：%q / %q", c.Logical, c.State)
	}
	if c.PrefixSrc != "$config->db->prefix" {
		t.Errorf("prefixSrc 应记前缀取值线索，实得 %q", c.PrefixSrc)
	}
	if c.File != ztOwnFixture || c.Line != ztOwnLine(t, texts, "define('TABLE_ZTOWN_STORY',") {
		t.Errorf("file/line 不符（应 define 词首行）：%s:%d", c.File, c.Line)
	}
	// 同 logical 的第二条 define（条件加载形）按名字典型共存，不去重。
	if res.ConstsTotal != 2 {
		t.Fatalf("story 应有 TABLE_ZTOWN_STORY 与 _ALT 两条命中，实得 %d：%v", res.ConstsTotal, res.Consts)
	}
	// consts 是与 classes/sites 平级的**新增**段：既有通道语义一字未动（本 fixture 无宿主声明）。
	if res.Total != 0 {
		t.Errorf("consts 命中不该污染 classes 面，total=%d", res.Total)
	}
}

// TestTableConstsNoPrefixInvention 钉匹配规则的第二半：查询方自带前缀（`zt_story`）走后缀通道命中，
// 但回显仍是占位原样；占位串本身也可精确命中（`{prefix}story`）。
func TestTableConstsNoPrefixInvention(t *testing.T) {
	s, _, _ := fixtureServer(t)
	suffix := callTable(t, s, `{"table":"zt_story"}`)
	if suffix.ConstsTotal == 0 {
		t.Fatal("查询方自带前缀 zt_story 应经 `_logical` 后缀通道命中")
	}
	for _, c := range suffix.Consts {
		if c.Table == "zt_story" || !strings.HasPrefix(c.Table, "{prefix}") {
			t.Fatalf("出口凭空造了前缀名（应原样 {prefix}story）：%+v", c)
		}
	}
	ph := callTable(t, s, `{"table":"{prefix}story"}`)
	if ph.ConstsTotal == 0 {
		t.Fatal("占位形原样查询必须精确命中")
	}
	// 邻居名不得被命中：TABLE_ZTOWN_STORY2 的 logical 是 story2。
	for _, c := range suffix.Consts {
		if strings.HasSuffix(c.Name, "_STORY2") {
			t.Fatalf("TABLE_ZTOWN_STORY2 被 story 的后缀通道误命中：%+v", c)
		}
	}
	// 反向亦然：查 story2 只命中 _STORY2，且 logical 定长不串。
	two := callTable(t, s, `{"table":"story2"}`)
	if two.ConstsTotal != 1 || two.Consts[0].Name != "TABLE_ZTOWN_STORY2" {
		t.Fatalf("查 story2 应恰命中 TABLE_ZTOWN_STORY2，实得 %+v", two.Consts)
	}
}

// TestTableConstsLiteralAndStateGates 钉 literal 正控与三种"永不命中"的状态/形状：
// runtime、not_table、以及注释/heredoc 里的 define（连事实都不该存在）。
func TestTableConstsLiteralAndStateGates(t *testing.T) {
	s, _, texts := fixtureServer(t)
	lit := callTable(t, s, `{"table":"zt_const_user"}`)
	if lit.ConstsTotal != 1 {
		t.Fatalf("literal 表名应精确命中一条，实得 %d：%v", lit.ConstsTotal, lit.Consts)
	}
	c := lit.Consts[0]
	if c.Name != "TABLE_ZTOWN_USER" || c.State != "literal" || c.Table != "zt_const_user" || c.Logical != "" {
		t.Fatalf("literal 条目形状不符（无 logical 是事实层口径）：%+v", c)
	}
	// literal 无 logical ⇒ 不做后缀还原：查 `user` 不得命中 `zt_const_user`（宁欠不噪）。
	if got := callTable(t, s, `{"table":"user"}`); got.ConstsTotal != 0 {
		t.Errorf("literal 名不该被后缀通道反推命中：%+v", got.Consts)
	}
	// runtime（值依赖运行期）：查 story 时它排在字面量之后，绝不能混进闭合集。
	if got := ztOwnConstOpt(s, t, "story", "TABLE_ZTOWN_RUNTIME"); got != nil {
		t.Errorf("state=runtime 的事实进了命中集：%+v", *got)
	}
	// not_table（值不是表名）同上。
	if got := ztOwnConstOpt(s, t, "story", "TABLE_ZTOWN_NOT"); got != nil {
		t.Errorf("state=not_table 的事实进了命中集：%+v", *got)
	}
	// 表名只出现在 runtime 值里的形状：整条通道不可达。
	if got := callTable(t, s, `{"table":"ztownplain"}`); got.ConstsTotal != 0 {
		t.Errorf("$dbprefix 形（非前缀线索）应是 runtime，不该命中：%+v", got.Consts)
	}
	// 注释掉的 define 与 nowdoc 体里的 define：状态机口径下连事实都不产。
	for _, q := range []string{"ztowndead", "ztowndead2", "ztownheredoc"} {
		if got := callTable(t, s, `{"table":"`+q+`"}`); got.ConstsTotal != 0 {
			t.Errorf("注释/heredoc 里的 define 竟然命中（%s）：%+v", q, got.Consts)
		}
	}
	// 前提自证：这些锚点在 fixture 里确实存在，否则上面的负控全是恒真。
	for _, needle := range []string{"// define('TABLE_ZTOWN_DEAD'", "define('TABLE_ZTOWN_HEREDOC'", "TABLE_ZTOWN_RUNTIME", "TABLE_ZTOWN_NOT"} {
		if !strings.Contains(string(texts[ztOwnFixture]), needle) {
			t.Fatalf("负控前提缺失：fixture 里没有 %q", needle)
		}
	}
}

// ztOwnConstOpt 查一次并在结果里找某常量（找不到回 nil，供"不得命中"类断言）。
func ztOwnConstOpt(s *Server, t *testing.T, q, name string) *tableConst {
	t.Helper()
	res := callTable(t, s, `{"table":"`+q+`"}`)
	for i := range res.Consts {
		if res.Consts[i].Name == name {
			return &res.Consts[i]
		}
	}
	return nil
}

// TestTableConstsReferencedBy 钉引用位点的词法口径：只有代码态的 from/update/insert 调用头算引用，
// 串内文本、行/块注释、heredoc 体、`where(…)` 一律不算；via 区分 dao->/->/裸调用。
func TestTableConstsReferencedBy(t *testing.T) {
	s, _, texts := fixtureServer(t)
	res := callTable(t, s, `{"table":"story"}`)
	c := ztOwnConst(t, res, "TABLE_ZTOWN_STORY")
	want := []tableConstRef{
		{File: ztOwnFixture, Line: ztOwnLine(t, texts, "dao->from(TABLE_ZTOWN_STORY)->where"), Via: "dao->from"},
		{File: ztOwnFixture, Line: ztOwnLine(t, texts, "dao->update(TABLE_ZTOWN_STORY)"), Via: "dao->update"},
		{File: ztOwnFixture, Line: ztOwnLine(t, texts, "dao->insert(TABLE_ZTOWN_STORY"), Via: "dao->insert"},
		{File: ztOwnFixture, Line: ztOwnLine(t, texts, "other->from(TABLE_ZTOWN_STORY)"), Via: "->from"},
	}
	if len(c.ReferencedBy) != len(want) {
		t.Fatalf("referencedBy 条数不符，应恰 %d 条（串/注释/heredoc/where 都不算）：%+v", len(want), c.ReferencedBy)
	}
	for i, w := range want {
		got := c.ReferencedBy[i]
		if got != w {
			t.Errorf("referencedBy[%d] = %+v want %+v", i, got, w)
		}
	}
	// 同名多次 define：引用按常量名归属，两条声明各自带同一份清单（哪条生效是加载顺序问题）。
	alt := ztOwnConst(t, res, "TABLE_ZTOWN_STORY_ALT")
	if len(alt.ReferencedBy) != 0 {
		t.Errorf("ALT 没有引用点，实得 %+v", alt.ReferencedBy)
	}
	// 有定义无引用（查它自己的逻辑名）⇒ referencedBy 是 [] 不是 null。
	logRes := callTable(t, s, `{"table":"ztownlog"}`)
	if logRes.ConstsTotal != 1 {
		t.Fatalf("ztownlog 应恰命中一条（前缀线索形），实得 %d：%v", logRes.ConstsTotal, logRes.Consts)
	}
	log := logRes.Consts[0]
	if log.Name != "TABLE_ZTOWN_LOG" {
		t.Fatalf("命中名不符：%+v", log)
	}
	if log.ReferencedBy == nil {
		t.Fatal("TABLE_ZTOWN_LOG 的 referencedBy 是 nil，必须是空 slice")
	}
	raw, err := json.Marshal(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"referencedBy":[]`) {
		t.Errorf("referencedBy 序列化不是 []：%s", trunc(string(raw)))
	}
}

// TestTableConstsEmptyShape 钉空值与两阶段计数：`consts` 恒为 []（不是 null），
// limit=1 时 constsTotal 记截断前命中数、constsTruncated=true、留下的是 name 定序首位。
func TestTableConstsEmptyShape(t *testing.T) {
	s, _, _ := fixtureServer(t)
	one := callTable(t, s, `{"table":"story","limit":1}`)
	if one.ConstsTotal != 2 {
		t.Fatalf("limit 后 constsTotal 应仍是截断前命中数，实得 %d", one.ConstsTotal)
	}
	if !one.ConstsTruncated || len(one.Consts) != 1 {
		t.Fatalf("截断标记/条数不符：truncated=%v len=%d", one.ConstsTruncated, len(one.Consts))
	}
	if one.Consts[0].Name != "TABLE_ZTOWN_STORY" {
		t.Fatalf("留下应是 name 定序首位 TABLE_ZTOWN_STORY，实得 %s", one.Consts[0].Name)
	}

	none := callTable(t, s, `{"table":"zt_own_nomatter_ztown"}`)
	if none.Consts == nil {
		t.Fatal("无命中时 Consts 为 nil，必须是空切片")
	}
	raw, err := json.Marshal(none)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"consts":[]`) || strings.Contains(string(raw), `"consts":null`) {
		t.Errorf("空 consts 序列化应出现 \"consts\":[]，实得 %s", trunc(string(raw)))
	}

	// 空串短路（既有分支）：consts 的 [] 不变式一并钉住。
	empty := callTable(t, s, `{"table":""}`)
	if empty.Consts == nil || empty.ConstsTotal != 0 || empty.ConstsTruncated {
		t.Fatalf("空串短路后 consts=%v total=%d truncated=%v", empty.Consts, empty.ConstsTotal, empty.ConstsTruncated)
	}
}

// TestTableConstsEmptyReason 钉空答归因（docs/spec-empty-answer-reasons.md §2）：
//   - consts 是与 classes/sites 平级的证据段 ⇒ 只命中 consts 时回答**并不空**，键必须缺席；
//   - 仓里存在表名常量通道、但本表既无宿主声明也无常量 ⇒ 仍回 `target-not-resolved`
//     而非 `no-match`：`no-match` 的前置是"靶已解析"，而本出口的靶解析＝归属通道命中，
//     两条通道都空只可能是"本仓没声明这张表"（判定理由见 table.go 末段注释）。
func TestTableConstsEmptyReason(t *testing.T) {
	s, _, _ := fixtureServer(t)
	hit := callTable(t, s, `{"table":"story"}`)
	if hit.Total == 0 && hit.SitesTotal == 0 && hit.ConstsTotal > 0 && hit.EmptyReason != "" {
		t.Errorf("只有 consts 命中的回答被标成空答：emptyReason=%q", hit.EmptyReason)
	}
	if hit.EmptyReason != "" {
		t.Fatalf("有命中的回答不许出现 emptyReason：%q", hit.EmptyReason)
	}
	miss := callTable(t, s, `{"table":"zt_own_nomatter_ztown"}`)
	if miss.ConstsTotal != 0 || miss.Total != 0 || miss.SitesTotal != 0 {
		t.Fatalf("前提不成立：这条查询应两通道全空，实得 %+v", miss)
	}
	if miss.EmptyReason != reasonTargetNotResolved {
		t.Errorf("常量化后空答归因漂移：%q want %q", miss.EmptyReason, reasonTargetNotResolved)
	}
	// 既有 classes 通道不受影响：声明形仍走 classes，且 consts 面为空。
	own := callTable(t, s, `{"table":"zt_own_base"}`)
	if own.Total != 1 || own.ConstsTotal != 0 {
		t.Errorf("zt_own_base 应只走 classes 通道：total=%d constsTotal=%d %+v", own.Total, own.ConstsTotal, own.Consts)
	}
	// 空串短路的归因顺位不变（empty-param 强于 target-not-resolved）。
	if got := callTable(t, s, `{"table":""}`); got.EmptyReason != reasonEmptyParam {
		t.Errorf("空串短路归因漂移：%q", got.EmptyReason)
	}
}

// TestTableConstsOpenDocOnly 钉"打开态优先于磁盘"这条坑（impact.go:229-233 同取证）：
// 文档只活在内存里（URI 指向一个**磁盘上不存在**的路径），若实现走 os.ReadFile 就会静默 0 命中，
// 把"我刚写的常量"读成"这仓里没有"。正控＝通道接得上；同时钉 relPath 的回显。
func TestTableConstsOpenDocOnly(t *testing.T) {
	s := NewServer()
	const uri = "file:///nonexistent/r8tw/ztconstopen.php"
	s.OpenDocument(uri, []byte("<?php\ndefine('TABLE_ZTOPEN_ITEM', '`' . $config->db->prefix . 'ztopenitem`');\nclass ZtConstOpenHost\n{\n    public function ztOpenRead()\n    {\n        return $this->dao->from(TABLE_ZTOPEN_ITEM)->fetchAll();\n    }\n}\n"))
	res := callTable(t, s, `{"table":"ztopenitem"}`)
	if res.ConstsTotal != 1 {
		t.Fatalf("只存在于打开态内存里的 define 没被扫到（constsTotal=%d）⇒ 取值通道漏了 d.src", res.ConstsTotal)
	}
	c := res.Consts[0]
	if c.Name != "TABLE_ZTOPEN_ITEM" || c.Table != "{prefix}ztopenitem" || c.State != "prefixed" {
		t.Fatalf("打开态事实形状不符：%+v", c)
	}
	if len(c.ReferencedBy) != 1 || c.ReferencedBy[0].Via != "dao->from" || c.ReferencedBy[0].Line != 7 {
		t.Fatalf("打开态引用位点不符（define 在第 2 行、引用在第 7 行）：%+v", c.ReferencedBy)
	}
	if c.Line != 2 {
		t.Fatalf("define 行号应为 2，实得 %d", c.Line)
	}
}

// TestTableConstsDeterministic 钉确定序：同一进程内重复查询字节面一致，
// 且条目序＝name → file → line（`range map` 序泄漏会让跨机/跨跑答案互斥）。
func TestTableConstsDeterministic(t *testing.T) {
	s, _, _ := fixtureServer(t)
	var first string
	for round := 0; round < 3; round++ {
		res := callTable(t, s, `{"table":"story"}`)
		raw, err := json.Marshal(res.Consts)
		if err != nil {
			t.Fatal(err)
		}
		if round > 0 && string(raw) != first {
			t.Fatalf("第 %d 轮 consts 字节面漂移：\n%s\nvs\n%s", round, first, raw)
		}
		first = string(raw)
	}
	res := callTable(t, s, `{"table":"story"}`)
	for i := 1; i < len(res.Consts); i++ {
		a, b := res.Consts[i-1], res.Consts[i]
		if a.Name > b.Name || (a.Name == b.Name && (a.File > b.File || (a.File == b.File && a.Line > b.Line))) {
			t.Fatalf("consts 定序不符 name→file→line：%+v %+v", a, b)
		}
	}
}
