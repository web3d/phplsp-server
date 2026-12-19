package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type cExpect struct {
	Contains          []string `json:"contains"`
	NotContains       []string `json:"notContains"`
	Basenames         []string `json:"basenames"`
	ForbiddenBasename []string `json:"forbiddenBasename"`
	LineContains      string   `json:"lineContains"`
	AnyLineContains   []string `json:"anyLineContains"`
	Labels            []string `json:"labels"`
	NotLabels         []string `json:"notLabels"` // 空答归因面的 negation 断言（spec-empty-answer-reasons §2 规则 1：有结果不许出现 emptyReason）
	Absent            *bool    `json:"absent"`
	NonEmpty          *bool    `json:"nonEmpty"`
	MinCount          *int     `json:"minCount"`
	ExactCount        *int     `json:"exactCount"`
}

type cCase struct {
	ID                 string `json:"id"`
	Origin             string `json:"origin"`
	File               string `json:"file"`
	Find               string `json:"find"`
	At                 string `json:"at"`
	Request            string `json:"request"`
	Cursor             string `json:"cursor"`
	Query              string `json:"query"`
	NewName            string `json:"newName"`
	IncludeDeclaration *bool  `json:"includeDeclaration"`
	// Params 是整包 params 覆盖/并键通道（docs/spec-request-side-filters.md §5.1）：
	// members/table＝原样透传（这两个出口本就没有 harness 拼装位）；
	// references/rename＝把顶层键并到 harness 拼好的 textDocument/position(/newName) 之上，
	// 这样标准请求也能携带 `_phpls` 等非标准键——否则请求侧入参根本进不了断言面。
	// 非法 JSON 直接 panic（坏用例必须炸响，不能静默退化成"没带 params"）。
	Params json.RawMessage `json:"params"`
	// NoOpen 声明"该用例的靶文件必须处于扫描态（从未 didOpen/loadFull，d.f==nil）"。
	// 见 docs/spec-scan-mode-cases.md §2.2 + docs/spec-harness-consolidation.md §2：
	// scan-cases.json 已并入 cases.json（文件合并），但主/线两流按 noOpen 路由分流，
	// noOpen 例只走 SCAN 第三流（scan_regress_test.go 的两套独立会话），
	// 不进本流的 pass/fail/total 账目（流不合并，216 基线不许动）。
	NoOpen *bool   `json:"noOpen"`
	Xfail  *string `json:"xfail"`
	Expect cExpect `json:"expect"`
}

// mergeParams 把用例 params 的顶层键并到 harness 拼好的标准请求 map 上（spec-request-side-filters §5.1）。
// 两套 harness 共用这一条通道：内部与线面对同一份 cases.json 必须投递交同样的字节，
// 否则又会留下"内部绿、线上红"的盲区（wire_regress_test.go 头部记过的那次事故）。
func mergeParams(dst map[string]any, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var extra map[string]any
	if err := json.Unmarshal(raw, &extra); err != nil {
		panic("case params 不是合法 JSON object: " + err.Error())
	}
	for k, v := range extra {
		dst[k] = v
	}
}

// fixtureFiles 列出用例可见的 fixture：顶层 + vendor/ 子目录（依赖域样本，见 spec-agent-protocol-extensions §3.4）。
// 两套 harness 共用，避免"内部绿≠线上绿"里 fixture 面不一致的老坑。
func fixtureFiles(dir string) []string {
	out, _ := filepath.Glob(filepath.Join(dir, "*.php"))
	nested, _ := filepath.Glob(filepath.Join(dir, "vendor", "*.php"))
	return append(out, nested...)
}

// fixtureServer 把 testdata/fixtures 下所有 php 载入一个服务实例（跨文件可见）。
func fixtureServer(t *testing.T) (*Server, string, map[string][]byte) {
	dir := filepath.Join("..", "..", "testdata", "fixtures")
	texts := map[string][]byte{}
	s := NewServer()
	for _, fp := range fixtureFiles(dir) {
		src, err := os.ReadFile(fp)
		if err != nil {
			continue
		}
		texts[filepath.Base(fp)] = src
		s.OpenDocument("file:///"+fp, src)
	}
	return s, dir, texts
}

// cursorOffset 依据 find/at/cursor 计算请求的字节偏移（相对该文件）。
func cursorOffset(text, find, at, cursor string) (int, bool) {
	re, err := regexp.Compile(find)
	if err != nil {
		return 0, false
	}
	loc := re.FindStringIndex(text)
	if loc == nil {
		return 0, false
	}
	if at == "" {
		return loc[0], true
	}
	rel := strings.Index(text[loc[0]:], at)
	if rel < 0 {
		return 0, false
	}
	atIdx := loc[0] + rel
	switch cursor {
	case "after":
		return atIdx + len(at), true
	case "dollar":
		// 光标置于 `$`：从 atIdx 往左找 '$'
		k := atIdx
		for k > 0 && text[k-1] != '$' {
			k--
		}
		if k > 0 && text[k-1] == '$' {
			return k - 1, true
		}
		return atIdx, true
	default:
		return atIdx, true
	}
}

func TestRegressionCases(t *testing.T) {
	casesPath := filepath.Join("..", "..", "testdata", "cases.json")
	raw, err := os.ReadFile(casesPath)
	if err != nil {
		t.Skip("no cases.json")
	}
	var cases []cCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	s, dir, texts := fixtureServer(t)

	var pass, fail, xfailOK, xfailUnexpected, todo, scanRouted int
	var failedIDs []string
	for _, c := range cases {
		c := c
		// 分流哨兵（spec-harness-consolidation §2）：noOpen 例属 SCAN 流（断言口径为
		// 扫描态 d.f==nil），在本流会对着已打开文档假绿/假红，必须路由出去且不入 total。
		if boolOf(c.NoOpen) {
			scanRouted++
			continue
		}
		text := string(texts[c.File])
		if text == "" {
			todo++
			continue
		}
		off, ok := cursorOffset(text, c.Find, c.At, c.Cursor)
		if !ok {
			t.Errorf("[%s] 找不到定位 %q/%q", c.ID, c.File, c.Find)
			fail++
			continue
		}
		uri := "file:///" + filepath.Join(dir, c.File)

		summary, handled := runRequest(s, c, uri, off, dir, texts)
		if !handled {
			todo++
			continue
		}
		ok2, why := checkExpect(c, summary, s, dir, texts, off, uri)
		if ok2 {
			pass++
			if c.Xfail != nil {
				xfailUnexpected++
				t.Logf("XPASS %s（xfail 但已通过）", c.ID)
			}
		} else {
			if c.Xfail != nil {
				xfailOK++ // 预期失败
			} else {
				fail++
				failedIDs = append(failedIDs, c.ID+" "+why)
				t.Errorf("FAIL [%s] %s req=%s: %s", c.ID, c.origin(), c.Request, why)
			}
		}
		_ = summary
	}
	t.Logf("REGRESSION: pass=%d fail=%d xfail=%d xpass=%d todo=%d total=%d",
		pass, fail, xfailOK, xfailUnexpected, todo, len(cases)-scanRouted)
	// 路由可见性（spec-harness-consolidation §2）：分流不是静默丢弃，条数单列一行。
	t.Logf("REGRESSION routing: noOpen=%d 例已分流至 SCAN 流（不计入上行 total）", scanRouted)
	sort.Strings(failedIDs)
	if len(failedIDs) > 0 {
		t.Logf("first failures:\n  %s", strings.Join(failedIDs[:min(25, len(failedIDs))], "\n  "))
	}
}

func (c cCase) origin() string { return c.Origin }

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// resultSummary 是各 request 归一化的结果视图。
type resultSummary struct {
	text       string // hover/signature/documentSymbol 的可断言文本
	nonEmpty   bool
	count      int
	labels     []string
	lines      []string // 各 location 命中的源码行文本
	basenames  []string
	workspaces []string // workspaceSymbol 命中的 basename
}
