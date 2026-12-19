package index

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/parser"
)

// TestBuildFileDocIsSummary 是切片 A（Entry.Doc 摘要化）的回归锁：
// 常驻索引里不得再出现 docblock 原文（多行、围栏、@tag 行），否则每个符号都要多拽一份全文。
func TestBuildFileDocIsSummary(t *testing.T) {
	src := []byte("<?php\n/**\n * 类正文\n * @property fooModel $foo\n */\nclass A {\n" +
		"/**\n * 方法正文\n * @param int $x 入参\n * @return mixed\n */\npublic function m($x){}\n" +
		"/**\n * 属性正文\n * @var int\n */\npublic $p;\n}\n")
	f, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	fi := BuildFile("file:///a.php", f)
	if len(fi.Entries) == 0 {
		t.Fatal("no entries")
	}
	seen := 0
	for _, e := range fi.Entries {
		if e.Doc == "" {
			continue
		}
		seen++
		if strings.ContainsAny(e.Doc, "\n") {
			t.Errorf("%s %q 的 Doc 仍是多行原文：%q", e.Kind, e.Name, e.Doc)
		}
		if strings.Contains(e.Doc, "/*") || strings.Contains(e.Doc, "*/") ||
			strings.HasPrefix(strings.TrimSpace(e.Doc), "*") {
			t.Errorf("%s %q 的 Doc 残留围栏：%q", e.Kind, e.Name, e.Doc)
		}
		// 注意：@tag 尾巴按 NB 口径保留（见 doc.TestSummaryKeepsAnnotationTail），
		// 这里只钉"不再是整块原文"这一内存契约。
		if !strings.Contains(e.Doc, "正文") {
			t.Errorf("%s %q 的 Doc 丢了正文：%q", e.Kind, e.Name, e.Doc)
		}
	}
	if seen < 3 { // 类 + 方法 + 属性都该带上摘要
		t.Fatalf("带 Doc 的条目过少 seen=%d，摘要链路可能未生效", seen)
	}
}

func TestBuildFileSynthProperties(t *testing.T) {
	src := []byte("<?php\n/**\n * @property fooModel $foo\n * @property-read bar $b\n * @method void doIt(int $x)\n */\nclass A extends B { public string $real = 'x'; function own(){} }\n")
	f, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	fi := BuildFile("file:///a.php", f)
	ci := fi.Classes["A"]
	if ci == nil {
		t.Fatalf("class A not indexed; classes=%d", len(fi.Classes))
	}
	if len(ci.Properties) != 3 { // real + 2 synth
		t.Fatalf("properties = %d: %+v", len(ci.Properties), ci.Properties)
	}
	if len(ci.Methods) != 2 { // own + 1 synth
		t.Fatalf("methods = %d", len(ci.Methods))
	}
	// 校验合成项
	var foo, doIt bool
	for _, p := range ci.Properties {
		if p.Name == "$foo" {
			foo = p.Synthetic && p.Type == "fooModel"
		}
	}
	for _, m := range ci.Methods {
		if m.Name == "doIt" {
			doIt = m.Synthetic && m.Type == "void"
		}
	}
	if !foo || !doIt {
		t.Fatalf("synth wrong: foo=%v doIt=%v", foo, doIt)
	}
}

func TestBuildFileRealCorpus(t *testing.T) {
	fp := filepath.Join("..", "..", "testdata", "corpus", "object.class.php")
	src, err := os.ReadFile(fp)
	if err != nil {
		t.Skip("no corpus")
	}
	f, _ := parser.Parse(src)
	fi := BuildFile("file:///"+fp, f)
	// baseObject 有 @property 合成（$app/$dao 等在 NB 版是 @property 声明）
	found := false
	for _, ci := range fi.Classes {
		for _, p := range ci.Properties {
			if p.Synthetic {
				found = true
			}
		}
	}
	if !found {
		t.Logf("warn: object.class.php 无合成 @property（可能全是真实声明）")
	}
	if len(fi.Classes) == 0 {
		t.Fatalf("no classes indexed")
	}
}
