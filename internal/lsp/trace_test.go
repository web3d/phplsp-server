package lsp

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// spec-agent-protocol-extensions §5.1 的两条 unit：cases.json 的子串断言面覆盖不到的行为。

// TestNoTraceKeyOnUntouchedExits 钉 §3.2.3 的承载位表：`_phpls` 只准出现在 references（与自定义 members 出口）。
//
// 鉴别力分工（§5.2 V4）：
//   - definition 那半边**有**鉴别力——它确实走 locOf（harness_api.go:31 / handlers.go:198），
//     把挂载位从 references() 下沉到 locOf 会让这里立刻看见 _phpls。锚点必须取调用侧，
//     声明位点上 definition 是 null，断言会退化成恒真（首轮 V4 全绿就是这个原因）。
//   - workspace/symbol 那半边**只对"键名/omitempty 丢失"有鉴别力**：去掉 omitempty 后
//     内嵌的 Location 会序列化出 `"_phpls":null`，这里能抓到；但位点值是就地字面量构造
//     （symbols.go:113-120），挂载位下沉也不会让它带值 ⇒ 对"值泄漏"仍是恒绿哨兵，
//     不计入"已钉住"的账。ws-symbol-still-class-only 断的是符号种类，挡不住字段泄漏，两者不能互顶。
func TestNoTraceKeyOnUntouchedExits(t *testing.T) {
	s, dir, texts := fixtureServer(t)
	uri := "file:///" + filepath.Join(dir, "memberdisc.php")
	// 锚点必须选在**调用侧**：声明位点上 definition 返回 null，断"不含 _phpls"就成了恒真空话
	// （V4 首轮因此全绿，是这条断言自证的）。
	off := anchorOff(t, texts, "memberdisc.php",
		"return \\(\\$v\\)->mdProbeMember\\(1\\)", "mdProbeMember")

	def := rawJSON(s.definitionLocs(uri, off))
	if !strings.Contains(string(def), `"uri"`) {
		t.Fatalf("definition 在该锚点没产出 Location，泄漏断言会恒真：%s", trunc(string(def)))
	}
	if strings.Contains(string(def), "_phpls") {
		t.Errorf("definition 出口漏出 _phpls（挂载位下沉了？）：%s", trunc(string(def)))
	}
	sym := rawJSON(mustSymbols(t, s))
	if !strings.Contains(string(sym), `"name"`) {
		t.Fatal("workspace/symbol 无返回条目，哨兵会恒真")
	}
	if strings.Contains(string(sym), "_phpls") {
		t.Errorf("workspace/symbol（NB parity 面）漏出 _phpls：%s", trunc(string(sym)))
	}
	// 反向自检：references 同锚点必须带得出键，否则上面两条"不含"只是因为压根没实现。
	refs := rawJSON(s.references(uri, off, nil))
	if !strings.Contains(string(refs), `"_phpls"`) {
		t.Fatalf("references 没带 _phpls，负控前提不成立：%s", trunc(string(refs)))
	}
}

func mustSymbols(t *testing.T, s *Server) any {
	t.Helper()
	// 查**类名**：members 是方法名，workspace/symbol 恒回空，那半边的哨兵会退化成恒真。
	res, err := s.onWorkspaceSymbol(rawJSON(map[string]any{"query": "MDBase"}))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestMembersRefBasisMatchesReferences 钉 members 侧 refs.items[*].basis 与标准 references 同源。
// §5.1 已决定 membersSummary 的行格式本片不改（追加 basis 会搅浑 6 条 members 例的断言面），
// 于是 basis 不进任何子串 hay——**只有这条 unit 能翻红**（负控 V7：members 侧改回本地推断）。
func TestMembersRefBasisMatchesReferences(t *testing.T) {
	s, dir, texts := fixtureServer(t)
	uri := "file:///" + filepath.Join(dir, "memberdisc.php")
	off := anchorOff(t, texts, "memberdisc.php",
		"public function mdProbeMember\\(\\$x\\) \\{ return 'base'", "mdProbeMember")

	byRef := map[string]string{}
	for _, l := range s.references(uri, off, nil) {
		k := refKey(baseOf(l.URI), l.Range.Start.Line+1, l.Range.Start.Character+1)
		if byRef[k] != "" && l.Phpls != nil && byRef[k] != l.Phpls.Basis {
			t.Fatalf("同一落点在一次 references 里出现两种 basis：%s", k)
		}
		if l.Phpls == nil {
			t.Fatalf("references 落点缺 _phpls：%s:%d:%d", baseOf(l.URI), l.Range.Start.Line+1, l.Range.Start.Character+1)
		}
		byRef[k] = l.Phpls.Basis
	}
	if len(byRef) == 0 {
		t.Fatal("references 无结果，用例前提不成立")
	}

	out, err := s.onMembers(json.RawMessage(`{"name":"mdProbeMember","host":"MDBase","withRefs":true}`))
	if err != nil {
		t.Fatal(err)
	}
	res, _ := out.(membersResult)
	seen := 0
	for _, m := range res.Members {
		if m.Refs == nil {
			continue
		}
		for _, it := range m.Refs.Items {
			k := refKey(filepathBase(it.File), it.Line, it.Character)
			want, ok := byRef[k]
			if !ok {
				t.Fatalf("members 给出 %s 但 references 没有该落点（两侧口径已分叉）", k)
			}
			if it.Basis != want {
				t.Errorf("%s basis 不一致：members=%q references=%q", k, it.Basis, want)
			}
			seen++
		}
	}
	if seen == 0 {
		t.Fatal("members 侧一条 ref 都没带出来，比较未发生")
	}
	if got := s.refSessionsOutstanding; got != 0 {
		t.Errorf("refSession 水位未归零：%d", got)
	}
}

func refKey(file string, line, col int) string {
	return file + ":" + strconv.Itoa(line) + ":" + strconv.Itoa(col)
}

func filepathBase(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}
