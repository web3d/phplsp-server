package parser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestGolden 把 testdata/corpus 下每个文件的符号表序列化成 <name>.symbols.json，
// 与 testdata/golden 基线比对。首次或 UPDATE_GOLDEN=1 时写基线。
func TestGolden(t *testing.T) {
	corpusDir := filepath.Join("..", "..", "testdata", "corpus")
	goldenDir := filepath.Join("..", "..", "testdata", "golden")
	files, _ := filepath.Glob(filepath.Join(corpusDir, "*.php"))
	if len(files) == 0 {
		t.Skip("no corpus")
	}
	update := os.Getenv("UPDATE_GOLDEN") == "1"
	if update {
		os.MkdirAll(goldenDir, 0o755)
	}
	for _, fp := range files {
		src, err := os.ReadFile(fp)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Parse(src)
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(fp), err)
		}
		syms := f.Symbols()
		strs := make([]string, 0, len(syms))
		for _, s := range syms {
			strs = append(strs, s.String())
		}
		sort.Strings(strs)
		payload, _ := json.MarshalIndent(map[string]any{
			"namespace": f.Namespace,
			"imports":   f.Imports,
			"globals":   f.Globals,
			"symbols":   strs,
		}, "", "  ")
		base := filepath.Base(fp)
		gp := filepath.Join(goldenDir, base+".symbols.json")
		if update {
			os.WriteFile(gp, append(payload, '\n'), 0o644)
			continue
		}
		want, err := os.ReadFile(gp)
		if err != nil {
			t.Fatalf("缺少 golden 基线 %s（跑 UPDATE_GOLDEN=1 生成）: %v", gp, err)
		}
		if string(want) != string(payload)+"\n" {
			t.Errorf("golden 漂移 %s；跑 UPDATE_GOLDEN=1 复核后更新", base)
		}
	}
}
