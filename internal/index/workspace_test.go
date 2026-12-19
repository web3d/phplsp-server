package index

import (
	"testing"

	"github.com/web3d/phplsp-server/internal/parser"
)

func mustIdx(t *testing.T, uri, src string) *FileIndex {
	f, err := parser.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return BuildFile(uri, f)
}

func TestCrossFileInherit(t *testing.T) {
	w := New()
	base := mustIdx(t, "file:///base.php", "<?php\n/**\n * @property fooModel $foo\n */\nclass Base { protected $dbh; function hi(){ return $this->foo; } }\n")
	child := mustIdx(t, "file:///child.php", "<?php\nclass Child extends Base { function own(){} }\n")
	w.AddFile(base)
	w.AddFile(child)

	ci := w.LookupClass("Child")
	if ci == nil {
		t.Fatal("Child not found")
	}
	v := w.Merge(child, ci)
	// 合并应含继承自 Base 的 $dbh, 合成的 $foo, 继承方法 hi, 自身 own
	hasProp := map[string]bool{}
	for _, p := range v.Properties {
		hasProp[p.Name] = true
	}
	if !hasProp["$dbh"] || !hasProp["$foo"] {
		t.Fatalf("inherit props missing: %v", hasProp)
	}
	hasMeth := map[string]bool{}
	for _, m := range v.Methods {
		hasMeth[m.Name] = true
	}
	if !hasMeth["hi"] || !hasMeth["own"] {
		t.Fatalf("inherit methods missing: %v", hasMeth)
	}
}

func TestResolveViaUse(t *testing.T) {
	w := New()
	m := mustIdx(t, "file:///m.php", "<?php\nnamespace App;\nuse Lib\\Widget;\nclass M { function f(): Widget { return new Widget(); } }\n")
	lib := mustIdx(t, "file:///lib.php", "<?php\nnamespace Lib;\nclass Widget { public string $color; }\n")
	w.AddFile(m)
	w.AddFile(lib)
	ci := w.LookupClass("App\\M")
	if ci == nil {
		t.Fatal("App\\M missing")
	}
	got := w.ResolveTypeName(m, "Widget")
	if got == nil || got.Qualified != "Lib\\Widget" {
		t.Fatalf("resolve Widget = %+v", got)
	}
}

func TestRemoveFile(t *testing.T) {
	w := New()
	w.AddFile(mustIdx(t, "file:///a.php", "<?php\nclass A {}\n"))
	if w.LookupClass("A") == nil {
		t.Fatal("A should exist")
	}
	w.RemoveFile("file:///a.php")
	if w.LookupClass("A") != nil {
		t.Fatal("A should be gone")
	}
}
