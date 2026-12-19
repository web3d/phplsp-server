package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lookup_scope_test.go 覆盖 spec-cross-file-lookup-parity 的两条真实编辑器主路径，
// 是回归 harness（把全部 fixture 走 OpenDocument 全态）此前覆盖不到的盲区：
//   A. 全局函数在带命名空间的调用点解析（def/hover/signature）
//   B. 跨文件、无声明返回类型的 `new X()->m()->` 裸 return 链续接
// 混合「扫描=轻态目标文件」与「打开=全态当前文件」，贴近真实多文件工程。

// writeProject 落盘一组文件，scan 全部（轻态）后把 focus 文件按全态打开。返回 server 与 focus uri。
func writeProject(t *testing.T, files map[string]string, focus string) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PHPLS_USERDIR", t.TempDir()) // 隔离缓存目录
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := NewServer()
	s.root = dir
	s.scanWorkspace()
	fpath := filepath.Join(dir, focus)
	src := files[focus]
	s.OpenDocument(pathToURI(fpath), []byte(src))
	return s, pathToURI(fpath)
}

func hasLabel(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// A：全局函数从带 namespace 的调用点应能 def/hover/signature（此前返回空）。
func TestGlobalFuncFromNamespacedCaller(t *testing.T) {
	ns := `<?php
namespace ZenTao;
class Coder {
    public function run() {
        $x = lang('a', 1);
        return $x;
    }
}
`
	s, uri := writeProject(t, map[string]string{
		"core.php": "<?php\n/** translate */\nfunction lang($k, $d=null) { return $k; }\n",
		"ns.php":   ns,
	}, "ns.php")

	off := strings.Index(ns, "lang(")
	locs := s.definitionLocs(uri, off)
	if len(locs) != 1 || baseOf(locs[0].URI) != "core.php" {
		t.Fatalf("定义 lang 应落 core.php，实得 %+v", locs)
	}

	if md, ok := s.HoverByteOff(uri, off+2); !ok || !strings.Contains(md, "lang") {
		t.Fatalf("悬停 lang 应含函数名，得 md=%q ok=%v", md, ok)
	}

	// 光标进括号内触发 signatureHelp：应带索引期固化的形参。
	if got := s.signatureLabel(uri, off+5); got != "lang($k, $d)" {
		t.Fatalf("signature lang( => %q, want %q", got, "lang($k, $d)")
	}
}

// A 负控：两个同名 f，一个在 namespace A、一个全局；调用点在 A → 应命中 A\f（当前 ns 优先，未被回退带偏）。
func TestCurrentNamespacePriority(t *testing.T) {
	caller := `<?php
namespace A;
$y = f();
`
	s, uri := writeProject(t, map[string]string{
		"a.php":      "<?php\nnamespace A;\nfunction f() { return 1; }\n",
		"g.php":      "<?php\nfunction f() { return 2; }\n",
		"caller.php": caller,
	}, "caller.php")
	off := strings.Index(caller, "f()")
	locs := s.definitionLocs(uri, off)
	if len(locs) != 1 || baseOf(locs[0].URI) != "a.php" {
		t.Fatalf("当前 ns 应优先命中 a.php，实得 %+v", locs)
	}
}

// B：跨文件、无声明返回类型时，靠 return new X / return $this 续链；混合返回不误判（空）。
func TestCrossFileChainReturnNew(t *testing.T) {
	main := `<?php
namespace Admin;
use App\Widget;
$w = new Widget();
$a = $w->go()->
$b = $w->me()->
$c = makeWidget()->
$d = mixed(1)->
`
	s, uri := writeProject(t, map[string]string{
		"widgets.php": `<?php
namespace App;
class Widget {
    public function go() { return new Gear(); }
    public function me() { return $this; }
    public function top() { return 1; }
}
class Gear { public function spin() {} }
`,
		"factory.php": `<?php
use App\Widget;
function makeWidget() { return new Widget(); }
function mixed($c) { if ($c) { return new Gear(); } return new Widget(); }
`,
		"main.php": main,
	}, "main.php")

	for _, p := range []struct{ mark, want string }{
		{"$w->go()->", "spin"},   // go(): return new Gear（跨文件裸 return）
		{"$w->me()->", "top"},    // me(): return $this → self → Widget
		{"makeWidget()->", "go"}, // 跨文件全局函数体 return new Widget
		{"mixed(1)->", ""},       // 负控：多分支不同 new → 类型不确定 → 补全应为空
	} {
		c := strings.Index(main, p.mark) + len(p.mark)
		got := s.completionLabels(uri, c)
		if p.want == "" {
			if len(got) != 0 {
				t.Errorf("链 %s 期望空（歧义），实得 %v", p.mark, got)
			}
			continue
		}
		if !hasLabel(got, p.want) {
			t.Errorf("链 %s 期望含 %q，实得 %v", p.mark, p.want, got)
		}
	}
}
