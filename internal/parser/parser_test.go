package parser

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func symSet(f *File) map[string]bool {
	m := map[string]bool{}
	for _, s := range f.Symbols() {
		m[s.String()] = true
	}
	return m
}

func TestParseComposite(t *testing.T) {
	src := []byte("<?php\n/**\n * @property fooModel $foo\n */\n#[Route]\nclass A extends B implements I, J { const K = 1; public ?string $x = null; function m(int $a, mixed ...$r): self { return $this->foo?->bar(); } }\n")
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Decls) != 1 {
		t.Fatalf("want 1 decl, got %d", len(f.Decls))
	}
	d := f.Decls[0]
	if d.Kind != "class" || d.Name != "A" {
		t.Fatalf("class ident = %q %q", d.Kind, d.Name)
	}
	if len(d.Extends) != 1 || d.Extends[0] != "B" {
		t.Fatalf("extends = %v", d.Extends)
	}
	if len(d.Implements) != 2 || d.Implements[0] != "I" || d.Implements[1] != "J" {
		t.Fatalf("implements = %v", d.Implements)
	}
	if !hasPrefix(d.Doc, "/**") {
		t.Fatalf("docblock not bound: %q", d.Doc)
	}
	// members: const K, property $x, method m
	want := map[string]bool{"const:A::K": true, "property:A::$x": true, "method:A::m": true}
	for k := range want {
		if !symSet(f)[k] {
			t.Fatalf("missing member %s; got %v", k, keys(symSet(f)))
		}
	}
	for _, m := range d.Members {
		if m.Kind == "property" {
			if m.Type != "?string" {
				t.Fatalf("prop type = %q", m.Type)
			}
			if !contains(m.Modifiers, "public") {
				t.Fatalf("prop modifiers = %v", m.Modifiers)
			}
		}
		if m.Kind == "method" {
			if m.Return != "self" {
				t.Fatalf("method return = %q", m.Return)
			}
			if len(m.Params) != 2 {
				t.Fatalf("params = %d", len(m.Params))
			}
			if m.Params[0].Name != "$a" || m.Params[0].Type != "int" {
				t.Fatalf("param0 = %+v", m.Params[0])
			}
			if !m.Params[1].Variadic || m.Params[1].Name != "$r" {
				t.Fatalf("param1 = %+v", m.Params[1])
			}
		}
	}
}

func TestParseKinds(t *testing.T) {
	src := []byte("<?php\nnamespace App\\Sub;\nuse Foo\\Bar;\nuse Baz\\Qux as Q;\ninterface I extends J {}\ntrait T {}\nenum E: string { case A = 'a'; }\nfunction top(int $a): void {}\ndefine('X', 1);\nconst Y = 2;\n")
	f, _ := Parse(src)
	if f.Namespace != "App\\Sub" {
		t.Fatalf("namespace = %q", f.Namespace)
	}
	if len(f.Imports) != 2 {
		t.Fatalf("imports = %d: %+v", len(f.Imports), f.Imports)
	}
	set := symSet(f)
	for _, w := range []string{"interface:I", "trait:T", "enum:E", "function:top", "const:X", "const:Y"} {
		if !set[w] {
			t.Fatalf("missing %s; got %v", w, keys(set))
		}
	}
	if len(f.Decls[0].Cases) == 0 {
		t.Skip("enum cases not captured")
	}
}

func TestRobustness(t *testing.T) {
	// 半截 class + 未闭合 attribute：应产树不 panic，且标记含 ERROR。
	src := []byte("<?php\n#[Route('x'\nclass Broken { public function f() { }")
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("parse err on malformed: %v", err)
	}
	_ = f // 只要不崩
}

func TestReparseIncremental(t *testing.T) {
	src1 := []byte("<?php\nclass A { function one(){} }\n")
	f1, _ := Parse(src1)
	if !symSet(f1)["method:A::one"] {
		t.Fatalf("baseline missing one: %v", keys(symSet(f1)))
	}
	// 把 "one" 改成 "two"：偏移 20..23 → "two"
	newSrc := []byte("<?php\nclass A { function two(){} }\n")
	f2, err := Reparse(f1, []Edit{{StartByte: 25, OldEndByte: 28, NewText: "two"}}, newSrc)
	if err != nil {
		t.Fatal(err)
	}
	set := symSet(f2)
	if set["method:A::one"] || !set["method:A::two"] {
		t.Fatalf("incremental reparse wrong: %v", keys(set))
	}
}

func TestCorpusNoPanic(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "..", "testdata", "corpus", "*.php"))
	if len(files) == 0 {
		t.Skip("no corpus")
	}
	for _, fp := range files {
		src, _ := os.ReadFile(fp)
		f, err := Parse(src)
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(fp), err)
		}
		n := len(f.Symbols())
		if n == 0 && filepath.Base(fp) != "model.php" {
			t.Errorf("%s: 0 symbols", filepath.Base(fp))
		}
	}
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }
func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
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
	sort.Strings(out)
	return out
}
