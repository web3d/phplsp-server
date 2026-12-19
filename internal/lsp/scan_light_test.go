package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScannedDocsEvictAST 锁定 P0 内存契约：工作区扫描产生的 docState 不驻留 tree-sitter AST
// （f==nil、open==false），但保留 src+fi+mapper，使跨文件 definition/references/implementation
// 仍能正确命中——且导航到未打开的扫描文件后不会把它"升级"回常驻 AST。
//
// 为什么单独有它：TestRegressionCases / TestRegressionOverWire 会把全部 fixture 走 OpenDocument
// （full），永远覆盖不到 f==nil 的轻态；真实编辑器里绝大多数文件是"扫描但未打开"，正是 OOM 主因所在。
func TestScannedDocsEvictAST(t *testing.T) {
	dir := t.TempDir()
	widget := `<?php
class Base {}
class Child extends Base {
    public function run() { return 1; }
}
class Widget {
    public function go() {}
}
`
	main := `<?php
$w = new Widget();
$c = new Child();
`
	wp := filepath.Join(dir, "widget.php")
	mp := filepath.Join(dir, "main.php")
	if err := os.WriteFile(wp, []byte(widget), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mp, []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}

	s := NewServer()
	s.root = dir
	t.Setenv("PHPLS_USERDIR", t.TempDir()) // 隔离缓存，勿污染真实用户缓存目录
	s.scanWorkspace()

	// 断言 1：扫描后每个 docState 都是轻态（AST 已释放）。
	if len(s.docs) < 2 {
		t.Fatalf("期望扫描到 ≥2 个文件，实际 %d", len(s.docs))
	}
	for uri, d := range s.docs {
		if d.f != nil {
			t.Errorf("扫描文件 %s 仍驻留 AST（f!=nil），P0 未生效", filepath.Base(uri))
		}
		if d.open {
			t.Errorf("扫描文件 %s open=true，应为轻态", filepath.Base(uri))
		}
		if d.fi == nil {
			t.Errorf("扫描文件 %s 缺 fi，索引未建", filepath.Base(uri))
		}
		if d.mapper == nil {
			t.Errorf("扫描文件 %s 缺 mapper，位置换算会崩", filepath.Base(uri))
		}
		if len(d.src) == 0 {
			t.Errorf("扫描文件 %s 缺 src，references 文本扫描会失效", filepath.Base(uri))
		}
	}

	wuri := pathToURI(wp)
	muri := pathToURI(mp)

	// 打开 main.php 模拟编辑器（full），widget.php 保持"扫描但未打开"（light）。
	s.OpenDocument(muri, []byte(main))
	if d := s.docs[muri]; d == nil || d.f == nil || !d.open {
		t.Fatalf("打开的 main.php 未进入 full 态")
	}

	widgetOff := strings.Index(main, "Widget")

	// 断言 2：跨文件 definition 从未打开的扫描文件命中。
	locs := s.definitionLocs(muri, widgetOff+1)
	if len(locs) == 0 || baseOf(locs[0].URI) != "widget.php" {
		t.Fatalf("definition Widget 应落在 widget.php，实得 %+v", locs)
	}

	// 断言 3：references 扫描到未打开文件的 src 出现。
	refs := s.references(muri, widgetOff+1, nil)
	if !hasBase(refs, "widget.php") {
		t.Fatalf("references Widget 应含 widget.php，实得 %+v", refs)
	}

	// 断言 4：implementation / classLoc 走 light 文件的 classDeclRange，不 panic 且能命中。
	impls := s.implementations("Base")
	if !hasBase(impls, "widget.php") {
		t.Fatalf("implementations Base 应落在 widget.php，实得 %+v", impls)
	}
	if cl := s.classLoc("Child"); !hasBase(cl, "widget.php") {
		t.Fatalf("classLoc Child 应落在 widget.php，实得 %+v", cl)
	}

	// 断言 5：以上导航不得把扫描文件"升级"为常驻 AST（内存不回涨）。
	if d := s.docs[wuri]; d == nil || d.f != nil || d.open {
		t.Fatalf("跨文件导航后 widget.php 被误升级为常驻 AST：f=%v open=%v", d != nil && d.f != nil, d != nil && d.open)
	}
}

func hasBase(locs []Location, base string) bool {
	for _, l := range locs {
		if baseOf(l.URI) == base {
			return true
		}
	}
	return false
}

func TestEvictScanSrcFromEnv(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"", false}, {"0", false}, {"false", false}, {"FALSE", false},
		{"1", true}, {"true", true}, {"TRUE", true}, {"yes", true},
	} {
		t.Run("PHPLS_EVICT_SCAN_SRC="+tc.in, func(t *testing.T) {
			t.Setenv("PHPLS_EVICT_SCAN_SRC", tc.in)
			if got := evictScanSrcFromEnv(); got != tc.want {
				t.Errorf("in=%q got=%v want=%v", tc.in, got, tc.want)
			}
		})
	}
}

// TestEvictScanSrcToggle 验证低内存开关：扫描文件的 src 与 mapper 都不常驻，
// 但跨文件 definition/references/rename/implementation 仍正确——它们改走按需读盘。
func TestEvictScanSrcToggle(t *testing.T) {
	dir := t.TempDir()
	widget := `<?php
class Base {}
class Child extends Base {
    public function run() { return 1; }
}
class Widget {
    public function go() {}
}
`
	main := `<?php
$w = new Widget();
$c = new Child();
`
	if err := os.WriteFile(filepath.Join(dir, "widget.php"), []byte(widget), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.php"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PHPLS_USERDIR", t.TempDir()) // 隔离缓存
	s := NewServer()
	s.root = dir
	s.evictScanSrc = true // 等价于 PHPLS_EVICT_SCAN_SRC=1（该字段本由 onInitialize 从 env 置）
	s.scanWorkspace()

	if len(s.docs) < 2 {
		t.Fatalf("期望扫描 ≥2 文件，实得 %d", len(s.docs))
	}
	for uri, d := range s.docs {
		if d.f != nil || d.open {
			t.Errorf("扫描文件 %s 不应驻留 AST", filepath.Base(uri))
		}
		if d.src != nil {
			t.Errorf("evict 模式扫描文件 %s 仍常驻 src", filepath.Base(uri))
		}
		if d.mapper != nil {
			t.Errorf("evict 模式扫描文件 %s 仍常驻 mapper（Mapper 拽住 src=白砍）", filepath.Base(uri))
		}
		if d.fi == nil {
			t.Errorf("扫描文件 %s 缺 fi", filepath.Base(uri))
		}
	}

	// 打开 main.php（full），对未打开、无 src 的 widget.php 做四类跨文件导航。
	muri := pathToURI(filepath.Join(dir, "main.php"))
	s.OpenDocument(muri, []byte(main))
	off := strings.Index(main, "Widget")

	if locs := s.definitionLocs(muri, off+1); !hasBase(locs, "widget.php") {
		t.Fatalf("evict: definition Widget 未命中 widget.php：%+v", locs)
	}
	if refs := s.references(muri, off+1, nil); !hasBase(refs, "widget.php") {
		t.Fatalf("evict: references Widget 未含 widget.php（按需读盘链路断）：%+v", refs)
	}
	if impls := s.implementations("Base"); !hasBase(impls, "widget.php") {
		t.Fatalf("evict: implementations Base 未落 widget.php：%+v", impls)
	}
	if cl := s.classLoc("Child"); !hasBase(cl, "widget.php") {
		t.Fatalf("evict: classLoc Child 未落 widget.php：%+v", cl)
	}
	// rename 需跨文件 docMapper（未常驻 → 现读磁盘建 mapper）。
	per, total := s.renameCount(muri, off+1, "Wiz")
	if total < 2 {
		t.Fatalf("evict: rename Widget 期望 ≥2 处（main+widget），实得 total=%d per=%v", total, per)
	}
}
