package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeScanServer 建一个 root=dir、缓存隔离到独立目录的 Server，并跑一次 scanWorkspace。
func writeScanServer(t *testing.T, dir, cacheDir string) *Server {
	t.Helper()
	t.Setenv("PHPLS_USERDIR", cacheDir)
	s := NewServer()
	s.root = dir
	s.scanWorkspace()
	return s
}

func indexedClass(s *Server, name string) bool {
	for _, ci := range s.ws.AllClasses() {
		if ci.Name == name {
			return true
		}
	}
	return false
}

// TestIndexPersistenceRoundTrip 验证冷扫落盘后，新进程 warm 载入磁盘索引即可跨文件导航，
// 且扫描文档仍是轻态（f==nil）——落盘不是把 AST 也存回去。
func TestIndexPersistenceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "widget.php"),
		[]byte("<?php\nclass Base {}\nclass Widget extends Base { public function go() {} }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.php"),
		[]byte("<?php\n$w = new Widget();\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	s1 := writeScanServer(t, dir, cache)
	if !indexedClass(s1, "Widget") || !indexedClass(s1, "Base") {
		t.Fatalf("冷扫未索引类： %+v", s1.ws.AllClasses())
	}
	// 缓存文件应已生成。
	if _, err := os.Stat(filepath.Join(cache, cacheKey(dir), "index.json")); err != nil {
		t.Fatalf("index.json 未落盘：%v", err)
	}
	if _, err := os.Stat(filepath.Join(cache, cacheKey(dir), "manifest.json")); err != nil {
		t.Fatalf("manifest.json 未落盘：%v", err)
	}

	// 新进程：warm 载入后仍能从未打开的扫描文件解析 definition，且保持轻态。
	s2 := writeScanServer(t, dir, cache)
	for uri, d := range s2.docs {
		if d.f != nil || d.open {
			t.Errorf("warm 后扫描文件 %s 非轻态：f!=nil=%v open=%v", filepath.Base(uri), d.f != nil, d.open)
		}
	}
	muri := pathToURI(filepath.Join(dir, "main.php"))
	src := string(s2.docs[muri].src)
	off := strings.Index(src, "Widget")
	locs := s2.definitionLocs(muri, off+1)
	if !hasBase(locs, "widget.php") {
		t.Fatalf("warm 载入后 definition Widget 未命中 widget.php：%+v", locs)
	}
}

// TestIndexIncrementalSkip 验证增量正确性 + 真正的"跳过未变更文件不重析"：
//   - 改动的文件（size 变）重析 → 新符号出现；
//   - 未改动文件（人为改成同长度并还原 mtime，使 manifest 仍匹配）→ 信任缓存、跳过磁盘重析，
//     故磁盘上的新符号不会被看到、旧符号仍在 → 证明 warm 未对它 Parse。
func TestIndexIncrementalSkip(t *testing.T) {
	dir := t.TempDir()
	ap := filepath.Join(dir, "a.php")
	bp := filepath.Join(dir, "b.php")
	if err := os.WriteFile(ap, []byte("<?php\nclass A1 {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bp, []byte("<?php\nclass B1 {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	s1 := writeScanServer(t, dir, cache)
	if !indexedClass(s1, "A1") || !indexedClass(s1, "B1") {
		t.Fatal("冷扫基线缺 A1/B1")
	}
	mtimeB := s1.manifest[pathToURI(bp)].Mtime

	// 改动 a.php（增一个类，size 变）→ 应被重析。
	if err := os.WriteFile(ap, []byte("<?php\nclass A1 {}\nclass A2 {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 篡改 b.php：内容改成 B2 但同长度，再把 mtime 还原成 manifest 记录值 → manifest 判定"未变更"。
	if err := os.WriteFile(bp, []byte("<?php\nclass B2 {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stamp := time.Unix(0, mtimeB)
	if err := os.Chtimes(bp, stamp, stamp); err != nil {
		t.Fatal(err)
	}

	s2 := writeScanServer(t, dir, cache)
	if !indexedClass(s2, "A2") {
		t.Errorf("a.php 变更未被重析：缺 A2")
	}
	if !indexedClass(s2, "B1") {
		t.Errorf("未变更 b.php 的缓存索引丢失：缺 B1")
	}
	if indexedClass(s2, "B2") {
		t.Errorf("增量失效：B2 不该出现——说明 b.php 被重新解析而非信任缓存")
	}
}

// TestIndexCorruptCacheFallback 验证坏缓存一律回退冷扫（fail-safe）：导航结果与冷扫一致。
func TestIndexCorruptCacheFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "widget.php"),
		[]byte("<?php\nclass Widget { public function go() {} }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	writeScanServer(t, dir, cache) // 先落一份有效缓存
	// 覆盖为坏 JSON。
	idx := filepath.Join(cache, cacheKey(dir), "index.json")
	if err := os.WriteFile(idx, []byte("{ this is not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := writeScanServer(t, dir, cache)
	if !indexedClass(s, "Widget") {
		t.Fatalf("坏缓存应回退冷扫并索引 Widget，实得 %+v", s.ws.AllClasses())
	}
}

// TestWarmRestartKeepsRefs 补切片 D 与 P1 的交叉缺口：倒排 postings 刻意不落盘，
// warm 载入后靠 scanWorkspace 的命中分支重跑 IndexRefs 重建。既有 round-trip 只验了
// definition（走符号表），这里锁 references/rename——它们全押在 postings 上，
// 一旦重建断链，跨 warm 的引用查询会静默变空。
func TestWarmRestartKeepsRefs(t *testing.T) {
	dir := t.TempDir()
	widget := "<?php\nclass Widget { public function go() {} }\n"
	main := "<?php\n$w = new Widget();\n$c = new Widget();\n"
	if err := os.WriteFile(filepath.Join(dir, "widget.php"), []byte(widget), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.php"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	cold := writeScanServer(t, dir, cache)
	muri := pathToURI(filepath.Join(dir, "main.php"))
	if coldRefs := cold.references(muri, strings.Index(main, "Widget")+1, nil); !hasBase(coldRefs, "widget.php") {
		t.Fatalf("冷扫基线 references 就该命中 widget.php：%+v", coldRefs)
	}

	s := writeScanServer(t, dir, cache) // 第二个进程：warm 命中 manifest，跳过 tree-sitter
	for uri, d := range s.docs {
		if d.f != nil || d.open {
			t.Errorf("warm 后 %s 非轻态", filepath.Base(uri))
		}
	}
	refs := s.references(muri, strings.Index(main, "Widget")+1, nil)
	if !hasBase(refs, "widget.php") {
		t.Fatalf("warm 重启后 references Widget 丢了 widget.php（postings 未重建）：%+v", refs)
	}
	if len(refs) < 3 { // widget 声明 1 处 + main 两处使用
		t.Fatalf("warm 后 references 数量异常：%d %+v", len(refs), refs)
	}
	per, total := s.renameCount(muri, strings.Index(main, "Widget")+1, "Wiz")
	if total < 3 {
		t.Fatalf("warm 后 rename Widget 期望 ≥3 处，实得 total=%d per=%v", total, per)
	}
	if !hasBase(s.classLoc("Widget"), "widget.php") {
		t.Fatalf("warm 后 classLoc Widget 未命中 widget.php")
	}
}
