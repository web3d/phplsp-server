package semantic

import (
	"strings"
	"testing"
)

// TestCleanBuiltinDoc 锁定切片 B（phpsig 载入即归一）的清洗契约：常驻的是
// 剥过围栏/标签、解过实体、限长后的单段文本，不是 phpsig 原始 docblock。
func TestCleanBuiltinDoc(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"空串短路", "", ""},
		// FirstLine 即 doc.Summary：@tag 尾巴按 NB 口径保留，只剥围栏与换行。
		{"剥围栏并折行", "/**\n * Gets the first element\n * @param int $i index\n */",
			"Gets the first element @param int $i index"},
		{"剥 HTML 标签", "/** Returns the <b>bold</b> name */", "Returns the bold name"},
		{"解已知实体", "/** a &lt; b &amp;&amp; c &quot;q&quot; */", `a < b && c "q"`},
		{"未知实体转空格再收敛", "/** 甲 &copy; 乙 */", "甲 乙"},
		{"连续空格压单", "/** 甲     乙 */", "甲 乙"},
		{"制表符压单", "/** 甲\t\t乙 */", "甲 乙"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cleanBuiltinDoc(c.in); got != c.want {
				t.Errorf("cleanBuiltinDoc(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// TestCleanBuiltinDocTruncate 验证 400 rune 截断：停在窗口内最近的空格处并补 " …"，
// 不是硬切 rune（避免半个词进 hover）。
func TestCleanBuiltinDocTruncate(t *testing.T) {
	long := "word " + strings.Repeat("alpha ", 200) // 远超 400 rune
	got := cleanBuiltinDoc(long)
	if !strings.HasSuffix(got, " …") {
		t.Fatalf("超长未补省略号：…%q", got[len(got)-8:])
	}
	if n := len([]rune(got)); n > 402 {
		t.Fatalf("截断失效，rune=%d", n)
	}
	if !strings.HasSuffix(got, "alpha …") {
		t.Fatalf("未停在完整词尾：…%q", got[len(got)-16:])
	}
	// 未超长时不得添省略号。
	if short := cleanBuiltinDoc("短摘要"); strings.HasSuffix(short, "…") {
		t.Fatalf("短文本被误截：%q", short)
	}
}

// TestBuiltinsDocStoredClean 端到端一条：载入后的内建条目已是终态，
// 显示层再过一次 FirstLine 不变样（否则 hover 里会出现二次清洗的痕迹）。
func TestBuiltinsDocStoredClean(t *testing.T) {
	b := Builtins()
	n := 0
	for _, name := range b.FuncNames() {
		sig, ok := b.Func(name)
		if !ok || sig.Doc == "" {
			continue
		}
		n++
		if strings.ContainsAny(sig.Doc, "\n") {
			t.Fatalf("内建函数 %s 的 Doc 仍是多行原文：%q", name, sig.Doc)
		}
		if strings.Contains(sig.Doc, "/*") || strings.Contains(sig.Doc, "<p>") || strings.Contains(sig.Doc, "&lt;") {
			t.Fatalf("内建函数 %s 的 Doc 未清洗：%q", name, sig.Doc[:min(80, len(sig.Doc))])
		}
		if again := FirstLine(sig.Doc); again != sig.Doc {
			t.Fatalf("内建函数 %s 的 Doc 二次归一变形：\n 1)=%q\n 2)=%q", name, sig.Doc, again)
		}
		if n >= 200 {
			break
		}
	}
	if n < 50 {
		t.Fatalf("带 Doc 的内建函数过少 n=%d，phpsig 可能未载入", n)
	}
	t.Logf("抽查 %d 个内建函数 Doc：均单行、无围栏/标签/实体、二次归一不变", n)
}
