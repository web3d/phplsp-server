package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/semantic"
)

// anchorOff 将用例定位口径（find/at）复用到 Go 测试里。
func anchorOff(t *testing.T, texts map[string][]byte, file, find, at string) int {
	t.Helper()
	src := texts[file]
	if len(src) == 0 {
		t.Fatalf("fixture %s 未载入", file)
	}
	off, ok := cursorOffset(string(src), find, at, "")
	if !ok {
		t.Fatalf("定位失败 %s %q/%q", file, find, at)
	}
	return off
}

// spec §4 契约：类型过滤是只读视图，不得改变索引可见规模（terms/postings/files/docs）。
func TestTypedRefsQueryDoesNotMutateIndex(t *testing.T) {
	s, _, texts := fixtureServer(t)
	off := anchorOff(t, texts, "typedref.php",
		"public function oneBySn\\(string \\$sn\\) \\{ return 'baseDecl'", "oneBySn")

	read := func() statsReport {
		v, err := s.onStats(nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.(statsReport)
	}
	before := read()
	refs := s.references("file:///"+filepath.Join("..", "..", "testdata", "fixtures", "typedref.php"), off, nil)
	posted := len(s.ws.RunsOf("oneBySn")) > 0
	after := read()

	if !posted {
		t.Fatal("倒排里查不到 oneBySn，用例前提不成立")
	}
	if len(refs) == 0 {
		t.Fatal("成员引用过滤后为空，fail-open 未生效")
	}
	if after.Terms != before.Terms || after.Postings != before.Postings {
		t.Fatalf("查询改动了倒排规模：terms %d→%d postings %d→%d",
			before.Terms, after.Terms, before.Postings, after.Postings)
	}
	if after.Files != before.Files || after.Docs != before.Docs || after.SrcBytes != before.SrcBytes {
		t.Fatalf("查询改动了文档/索引常驻规模：files %d→%d docs %d→%d srcBytes %d→%d",
			before.Files, after.Files, before.Docs, after.Docs, before.SrcBytes, after.SrcBytes)
	}
	if after.TypedRefQueries == 0 || after.TypedRefDropped == 0 {
		t.Fatalf("过滤未真正执行：queries=%d dropped=%d", after.TypedRefQueries, after.TypedRefDropped)
	}
}

// 关键字闸门只吃非成员位点；成员位点（`->int()`）与大写拼写的常量/类名不受影响。
func TestRefKeywordGateScope(t *testing.T) {
	for _, w := range []string{"function", "class", "new", "array", "int", "true", "self"} {
		if !refKeywordAt(w) {
			t.Errorf("%q 应判为关键字", w)
		}
	}
	for _, w := range []string{"INT", "Array", "oneBySn", "Order"} {
		if refKeywordAt(w) {
			t.Errorf("%q 不应判为关键字", w)
		}
	}
}

// 惰性位点：docblock 非惰性、普通块注释惰性、行注释与字符串惰性。
func TestInertPosDocblockExemption(t *testing.T) {
	src := []byte("<?php\n$a = 1; /* dead $a */ /** @var T $b */ // tail $c\n$x = 'str $d';\n")
	pos := func(mark string) int {
		i := indexOf(string(src), mark)
		if i < 0 {
			t.Fatalf("找不到 %q", mark)
		}
		for j := i; j < i+len(mark); j++ {
			if src[j] == '$' {
				return j
			}
		}
		t.Fatalf("%q 里没有 $", mark)
		return 0
	}
	if !semantic.InertPos(src, pos("/* dead $a */")) {
		t.Error("dead 段本应惰性")
	}
	if semantic.InertPos(src, pos("@var T $b")) {
		t.Error("docblock 注解须保持非惰性（hover 可用）")
	}
	if !semantic.InertPos(src, pos("// tail $c")) {
		t.Error("行注释内应惰性")
	}
	if !semantic.InertPos(src, pos("'str $d'")) {
		t.Error("字符串内应惰性")
	}
}

// §5.3 legacy-cms 实测泄漏的两类形状，用最小 fixture 钉住：
// A `$m = new Sibling;`（无括号）隔行调用；B 兄弟类内 `$this->同名()` 且本类自带同名声明。
func TestTypedRefsExcludesSiblingShapes(t *testing.T) {
	s, _, texts := fixtureServer(t)
	off := anchorOff(t, texts, "typedref3.php",
		"public function buildSn\\(\\$uid\\) \\{ return 'baseSn'", "buildSn")
	uri := "file:///" + filepath.Join("..", "..", "testdata", "fixtures", "typedref3.php")
	refs := s.references(uri, off, nil)

	got := map[string]bool{}
	for _, loc := range refs {
		if filepath.Base(uriToPath(loc.URI)) != "typedref3.php" {
			continue
		}
		got[strings.TrimSpace(lineText(texts, loc))] = true
	}
	for _, mark := range []string{"$model->buildSn(1)", "$this->buildSn(2)",
		"$model->buildSn(4)", "$this->buildSn(5)"} {
		if containsSub(got, mark) {
			t.Errorf("兄弟类调用未被判掉：%s", mark)
		}
	}
	if !containsSub(got, "$b->buildSn(3)") {
		t.Errorf("T3Base 自身调用被误删：%v", keys(got))
	}
}

func containsSub(m map[string]bool, sub string) bool {
	for k := range m {
		if strings.Contains(k, sub) {
			return true
		}
	}
	return false
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
