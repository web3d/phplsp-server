package semantic

import (
	"bytes"
	"testing"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
)

func build(t *testing.T, srcs map[string]string) (uri string, f *parser.File, fi *index.FileIndex, w *index.Workspace) {
	w = index.New()
	for u, s := range srcs {
		pf, err := parser.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		fidx := index.BuildFile(u, pf)
		w.AddFile(fidx)
	}
	return
}

func hoverAt(t *testing.T, w *index.Workspace, src string, needle string) *Result {
	f, err := parser.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	fi := index.BuildFile("file:///x.php", f)
	w.AddFile(fi)
	idx := bytes.Index([]byte(src), []byte(needle))
	if idx < 0 {
		t.Fatalf("needle not found: %q", needle)
	}
	// 光标放在 needle 词尾
	return HoverAt(f, fi, w, []byte(src), idx+len(needle))
}

func TestHoverThisProperty(t *testing.T) {
	w := index.New()
	src := "<?php\nclass A { /** @var int */ public $count; function f(){ $x = $this->count; } }\n"
	idx := bytes.Index([]byte(src), []byte("->count"))
	r := HoverAt(func() *parser.File { f, _ := parser.Parse([]byte(src)); return f }(),
		index.BuildFile("file:///x.php", parseMust(t, src)), w, []byte(src), idx+len("->count"))
	if r == nil || r.Kind != KindProperty {
		t.Fatalf("want property, got %+v", r)
	}
	if r.Type != "int" {
		t.Fatalf("prop type = %q", r.Type)
	}
}

func parseMust(t *testing.T, src string) *parser.File {
	f, err := parser.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestHoverInheritedViaMerge(t *testing.T) {
	w := index.New()
	base, _ := parser.Parse([]byte("<?php\n/**\n * @property fooModel $foo\n */\nclass Base { protected $dbh; }\n"))
	w.AddFile(index.BuildFile("file:///base.php", base))
	childSrc := "<?php\nclass Child extends Base { function f(){ $y = $this->foo; } }\n"
	cf, _ := parser.Parse([]byte(childSrc))
	cfi := index.BuildFile("file:///child.php", cf)
	w.AddFile(cfi)
	idx := bytes.Index([]byte(childSrc), []byte("foo;"))
	r := HoverAt(cf, cfi, w, []byte(childSrc), idx+3)
	if r == nil || r.Kind != KindProperty || r.Type != "fooModel" {
		t.Fatalf("inherited @property hover = %+v", r)
	}
}

func TestHoverStaticClassMethod(t *testing.T) {
	w := index.New()
	h, _ := parser.Parse([]byte("<?php\nclass Helper { function run(): bool { return true; } }\n"))
	w.AddFile(index.BuildFile("file:///h.php", h))
	src := "<?php\nuse Helper;\nclass C { function f(){ Helper::run(); } }\n"
	cf, _ := parser.Parse([]byte(src))
	cfi := index.BuildFile("file:///c.php", cf)
	w.AddFile(cfi)
	idx := bytes.Index([]byte(src), []byte("run("))
	r := HoverAt(cf, cfi, w, []byte(src), idx+3)
	if r == nil || r.Kind != KindMethod || r.Type != "bool" {
		t.Fatalf("static method hover = %+v", r)
	}
}

func TestHoverGlobalFunction(t *testing.T) {
	w := index.New()
	fn, _ := parser.Parse([]byte("<?php\nfunction zget($k): string { return ''; }\n"))
	w.AddFile(index.BuildFile("file:///fn.php", fn))
	src := "<?php\n$x = zget('a');\n"
	f, _ := parser.Parse([]byte(src))
	fi := index.BuildFile("file:///u.php", f)
	w.AddFile(fi)
	idx := bytes.Index([]byte(src), []byte("zget("))
	r := HoverAt(f, fi, w, []byte(src), idx+4)
	if r == nil || r.Kind != KindFunction {
		t.Fatalf("global func hover = %+v", r)
	}
}

func TestNewClass(t *testing.T) {
	w := index.New()
	c, _ := parser.Parse([]byte("<?php\nclass Widget { /** doc */ public $a; }\n"))
	w.AddFile(index.BuildFile("file:///w.php", c))
	src := "<?php\n$o = new Widget();\n"
	f, _ := parser.Parse([]byte(src))
	fi := index.BuildFile("file:///u.php", f)
	w.AddFile(fi)
	idx := bytes.Index([]byte(src), []byte("Widget"))
	r := HoverAt(f, fi, w, []byte(src), idx+3)
	if r == nil || r.Kind != KindClass {
		t.Fatalf("new class hover = %+v", r)
	}
}

// TestHoverFluentReturnThis 证明 `@return $this` 的链式调用后一段仍能解析成员：
// 类型回指接收者类（NB PhpWorkspace.java:2392 同口径），而非断成未知类型。
func TestHoverFluentReturnThis(t *testing.T) {
	w := index.New()
	m, _ := parser.Parse([]byte("<?php\nclass Model {\n/**\n * @return $this\n */\npublic function where($w, $p = null) { return $this; }\npublic function getField($f, $s = null) { return null; }\n}\n"))
	w.AddFile(index.BuildFile("file:///model.php", m))
	b, _ := parser.Parse([]byte("<?php\nclass BaseModel extends Model {}\n"))
	w.AddFile(index.BuildFile("file:///base.php", b))
	s, _ := parser.Parse([]byte("<?php\nclass AgencySalesman extends BaseModel {}\n"))
	w.AddFile(index.BuildFile("file:///sub.php", s))

	src := "<?php\n$sm = new AgencySalesman();\n$set = $sm->where(['a' => 1])->getField('agency_id', true);\n"
	f, _ := parser.Parse([]byte(src))
	fi := index.BuildFile("file:///main.php", f)
	w.AddFile(fi)
	idx := bytes.Index([]byte(src), []byte("getField"))
	r := HoverAt(f, fi, w, []byte(src), idx+3)
	if r == nil || r.Kind != KindMethod || r.Name != "getField" {
		t.Fatalf("fluent @return $this 后段 hover = %+v", r)
	}
}

// TestHoverParenNewReceiver 证明括号形式的 new 接收者 `(new X)->` 也能解析：
// stripLeadKw 只剥左括号，右括号会粘在类名尾，cutCall 须把它切掉。
func TestHoverParenNewReceiver(t *testing.T) {
	w := index.New()
	m, _ := parser.Parse([]byte("<?php\nclass Model {\n/**\n * @return $this\n */\npublic function where($w, $p = null) { return $this; }\npublic function getField($f, $s = null) { return null; }\n}\n"))
	w.AddFile(index.BuildFile("file:///model.php", m))
	s, _ := parser.Parse([]byte("<?php\nclass AgencyUser extends Model {}\n"))
	w.AddFile(index.BuildFile("file:///au.php", s))

	src := "<?php\n$id = (new AgencyUser)->where(['uid' => 1])->getField('department_id');\n"
	f, _ := parser.Parse([]byte(src))
	fi := index.BuildFile("file:///main.php", f)
	w.AddFile(fi)
	for _, needle := range []string{"where", "getField"} {
		idx := bytes.Index([]byte(src), []byte(needle))
		r := HoverAt(f, fi, w, []byte(src), idx+3)
		if r == nil || r.Kind != KindMethod || r.Name != needle {
			t.Fatalf("(new X)->%s hover = %+v", needle, r)
		}
	}
}

// TestHoverNewQualifiedClass 证明 `new \Exception()` 这类带前导 `\` 的 new 也能 hover：
// `\` 不是标识符字节，Analyze 回看 `new` 关键字时须先剥掉类名左侧的 `\`，
// 否则 RecvClass 为空、名字后带 `(` 会被当成全局函数调用而落空。
func TestHoverNewQualifiedClass(t *testing.T) {
	w := index.New()
	lib, _ := parser.Parse([]byte("<?php\nnamespace Lib;\nclass Widget { /** doc */ public $a; }\n"))
	w.AddFile(index.BuildFile("file:///lib.php", lib))

	builtin := "<?php\nthrow new \\Exception('boom');\n"
	f, _ := parser.Parse([]byte(builtin))
	fi := index.BuildFile("file:///b.php", f)
	w.AddFile(fi)
	idx := bytes.Index([]byte(builtin), []byte("Exception"))
	if r := HoverAt(f, fi, w, []byte(builtin), idx+3); r == nil || r.Kind != KindClass || !r.Builtin {
		t.Fatalf("new \\Exception hover = %+v", r)
	}

	proj := "<?php\nnamespace Api;\n$o = new \\Lib\\Widget();\n"
	pf, _ := parser.Parse([]byte(proj))
	pfi := index.BuildFile("file:///p.php", pf)
	w.AddFile(pfi)
	idx = bytes.Index([]byte(proj), []byte("Widget"))
	if r := HoverAt(pf, pfi, w, []byte(proj), idx+3); r == nil || r.Kind != KindClass || r.Name != "Widget" {
		t.Fatalf("new \\Lib\\Widget hover = %+v", r)
	}
}

// TestHoverNewlineContinuedChain 证明顶格续行的 `->` 不断链：
// leftSep 原先只跳空格/Tab，chainStart 又把 `\n` 当边界，于是
// `$a->where([...])\n    ->getField()` 这类写法整条链解析不出来。
func TestHoverNewlineContinuedChain(t *testing.T) {
	w := index.New()
	m, _ := parser.Parse([]byte("<?php\nclass Model {\n/**\n * @return $this\n */\npublic function where($w, $p = null) { return $this; }\n/**\n * @return $this\n */\npublic function limit($n) { return $this; }\npublic function getField($f, $s = null) { return null; }\npublic function __construct($c = '') {}\n}\n"))
	w.AddFile(index.BuildFile("file:///model.php", m))
	s, _ := parser.Parse([]byte("<?php\nclass AgencyUser extends Model {}\n"))
	w.AddFile(index.BuildFile("file:///au.php", s))

	src := "<?php\n$a = new AgencyUser;\n$x = $a->where(['uid' => 1])\n    ->getField('department_id');\n$y = (new AgencyUser(['uid' => 2]))\n    ->where(['uid' => 3]);\n$z = $a->where(['uid' => 4])\n    ->limit(1)\n    ->getField('name');\n"
	f, _ := parser.Parse([]byte(src))
	fi := index.BuildFile("file:///main.php", f)
	w.AddFile(fi)
	for _, needle := range []string{"getField", "where(['uid' => 3]", "limit", "getField('name'"} {
		idx := bytes.Index([]byte(src), []byte(needle))
		if idx < 0 {
			t.Fatalf("needle missing: %q", needle)
		}
		r := HoverAt(f, fi, w, []byte(src), idx+2)
		if r == nil || r.Kind != KindMethod {
			t.Fatalf("换行续链 ->%s hover = %+v", needle, r)
		}
	}
}

// TestHoverNewlineNotContinuation 证明换行只在真正的续行处让路：本行首不是 `->` 时，
// 上一行的行内 @var 注解（该行无 `=`/`;` 收口）不得并进链首，否则链首变成注解文字，
// 局部变量类型推断整条落空（testdata/fixtures/annotated.php 同形）。
func TestHoverNewlineNotContinuation(t *testing.T) {
	w := index.New()
	m, _ := parser.Parse([]byte("<?php\nclass Model {\n/**\n * @return $this\n */\npublic function where($w, $p = null) { return $this; }\npublic function getField($f, $s = null) { return null; }\n}\n"))
	w.AddFile(index.BuildFile("file:///model.php", m))
	c, _ := parser.Parse([]byte("<?php\nclass AnnotDep extends Model {}\n"))
	w.AddFile(index.BuildFile("file:///annot.php", c))

	src := "<?php\n$annotDep = factory_dep('x'); /** @var AnnotDep $annotDep */\necho $annotDep->getField('name');\n"
	f, _ := parser.Parse([]byte(src))
	fi := index.BuildFile("file:///main.php", f)
	w.AddFile(fi)
	idx := bytes.Index([]byte(src), []byte("getField"))
	r := HoverAt(f, fi, w, []byte(src), idx+2)
	if r == nil || r.Kind != KindMethod || r.Class != "AnnotDep" {
		t.Fatalf("上一行注解不得并入链首，getField hover = %+v", r)
	}
}
