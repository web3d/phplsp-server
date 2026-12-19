package semantic

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
)

// TestRefsInvertedEquivalence 证明工作区级全局倒排（Workspace.RunsOf/PropRuns）与实时全文扫
// （FindIdentRuns / FindPropRuns）逐 token 等价——这是把 references/rename 换成
// 免读盘倒排的口径护栏。覆盖仓库内置 fixtures + corpus；可选 PHPLS_ZT_ROOT 指向大树加压。
func TestRefsInvertedEquivalence(t *testing.T) {
	dirs := []string{"../../testdata/fixtures", "../../testdata/corpus"}
	if root := os.Getenv("PHPLS_ZT_ROOT"); root != "" {
		dirs = append(dirs, root)
	}
	var files []string
	for _, d := range dirs {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			continue
		}
		_ = filepath.WalkDir(d, func(p string, de os.DirEntry, err error) error {
			if err == nil && !de.IsDir() && strings.HasSuffix(p, ".php") {
				files = append(files, p)
			}
			return nil
		})
	}
	if len(files) == 0 {
		t.Skip("no php fixtures found")
	}

	words, postings := 0, 0
	for _, p := range files {
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		// 每文件一个独立工作区，隔离 uri 便于比对。
		uri := "file://" + p
		w := index.New()
		if pf, perr := parser.Parse(src); perr == nil {
			fi := index.BuildFile(uri, pf)
			w.AddFile(fi)
			w.IndexRefs(fi, src)
			pf.Close()
		} else {
			// 解析失败仍建倒排：postings 只依赖字节扫描，不依赖 AST。
			fi := index.NewFileIndex(uri)
			w.AddFile(fi)
			w.IndexRefs(fi, src)
		}

		// 用与 IndexRefs 同口径的扫描枚举全部 distinct token。
		toks := map[string]bool{}
		for tk := range tokenSpans(src) {
			toks[tk] = true
		}

		for tk := range toks {
			words++
			got := sortRuns(w.RunsOf(tk)[uri])
			want := sortRuns(FindIdentRuns(src, 0, len(src), tk))
			if !eqRuns(got, want) {
				t.Fatalf("%s: RunsOf(%q) 不一致\n got=%v\nwant=%v", filepath.Base(p), tk, got, want)
			}
			postings += len(want)
		}
		// 属性口径：对每个裸标识符（去 $）比对 PropRuns。
		for tk := range toks {
			name := strings.TrimPrefix(tk, "$")
			if name == "" || strings.HasPrefix(tk, "$") {
				continue
			}
			got := sortRuns(w.PropRuns(name)[uri])
			want := sortRuns(FindPropRuns(src, name))
			if !eqRuns(got, want) {
				t.Fatalf("%s: PropRuns(%q) 不一致\n got=%v\nwant=%v", filepath.Base(p), name, got, want)
			}
		}
	}
	t.Logf("倒排等价: files=%d words=%d postings=%d 全部命中", len(files), words, postings)
}

// tokenSpans 复刻 IndexRefs 的扫描口径，产出 token -> [start,end)。仅测试用。
func tokenSpans(src []byte) map[string][][2]int {
	out := map[string][][2]int{}
	s := string(src)
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\'' || c == '"' {
			i = skipString(s, i)
			continue
		}
		if (c == '/' && i+1 < len(s) && s[i+1] == '/') || (c == '#' && !(i+1 < len(s) && s[i+1] == '[')) {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			i = skipBlockComment(s, i)
			continue
		}
		if identByte(c) || c == '$' {
			st := i
			if c == '$' {
				i++
			}
			for i < len(s) && identByte(s[i]) {
				i++
			}
			w := s[st:i]
			out[w] = append(out[w], [2]int{st, i})
			continue
		}
		i++
	}
	return out
}

func sortRuns(rs [][2]int) [][2]int {
	cp := append([][2]int(nil), rs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i][0] < cp[j][0] })
	return cp
}

func eqRuns(a, b [][2]int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
