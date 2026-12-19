package index

import (
	"path/filepath"
	"testing"
)

func TestBuildDirAndPersistRoundTrip(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus")
	w, n, err := BuildDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if n < 3 {
		t.Fatalf("indexed %d files, want >=3", n)
	}
	if w.ClassCount() == 0 {
		t.Fatal("no classes from BuildDir")
	}
	// 落盘 + 载入
	tmp := filepath.Join(t.TempDir(), "idx.json")
	if err := w.Save(tmp); err != nil {
		t.Fatal(err)
	}
	w2, err := Load(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if w2.ClassCount() != w.ClassCount() {
		t.Fatalf("class count drift after reload: %d vs %d", w2.ClassCount(), w.ClassCount())
	}
	// 载入后跨文件解析仍可用（合并视图非空即证 Entries 完整）
	for _, ci := range w.byClass {
		if len(ci.Properties)+len(ci.Methods) > 0 {
			v := w2.Merge(w2.Files[ci.URI], w2.LookupClass(ci.Qualified))
			if v == nil {
				t.Fatalf("merge after reload nil for %s", ci.Qualified)
			}
			break
		}
	}
}
