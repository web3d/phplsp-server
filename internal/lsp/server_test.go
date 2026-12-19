package lsp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/jsonrpc"
)

// frameReq 生成一帧请求。
func frameReq(buf *bytes.Buffer, id string, method string, params any) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "method": method, "params": params})
	c := jsonrpc.New(nil, buf)
	_ = c.Write(b)
}

func frameNotify(buf *bytes.Buffer, method string, params any) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	c := jsonrpc.New(nil, buf)
	_ = c.Write(b)
}

func TestServerEndToEndHover(t *testing.T) {
	var in bytes.Buffer
	frameReq(&in, "1", "initialize", map[string]any{})
	// LSP DidOpenTextDocumentParams：text 必须嵌在 textDocument 内。
	// 曾经的 bug：处理器读了顶层 text，导致线上加载空文档、所有能力哑火。
	frameNotify(&in, "textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri": "file:///t.php", "languageId": "php", "version": 1,
			"text": "<?php\nclass A { /** @var int */ public $n; function f(){ $x = $this->n; } }\n",
		},
	})
	frameReq(&in, "2", "textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": "file:///t.php"},
		"position":     map[string]any{"line": 1, "character": 64},
	})
	frameReq(&in, "3", "textDocument/semanticTokens/full", map[string]any{"textDocument": map[string]any{"uri": "file:///t.php"}})
	frameReq(&in, "4", "textDocument/documentSymbol", map[string]any{"textDocument": map[string]any{"uri": "file:///t.php"}})
	frameReq(&in, "5", "textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": "file:///t.php"},
		"position":     map[string]any{"line": 1, "character": 64},
	})
	frameNotify(&in, "exit", nil)

	var out bytes.Buffer
	s := NewServer()
	if err := s.Serve(bytes.NewReader(in.Bytes()), &out); err != nil {
		t.Fatal(err)
	}

	rd := jsonrpc.New(bytes.NewReader(out.Bytes()), nil)
	var results [][]byte
	for {
		b, err := rd.Read()
		if err != nil {
			break
		}
		results = append(results, b)
	}
	if len(results) < 2 {
		t.Fatalf("want >=2 responses (initialize+hover), got %d: %q", len(results), out.String())
	}
	// initialize
	var initResp struct {
		Result struct {
			Capabilities struct {
				HoverProvider bool `json:"hoverProvider"`
			} `json:"capabilities"`
		} `json:"result"`
	}
	json.Unmarshal(results[0], &initResp)
	if !initResp.Result.Capabilities.HoverProvider {
		t.Fatalf("hoverProvider not advertised: %s", results[0])
	}
	hoverFrame := frameByID(results, "2")
	if hoverFrame == nil {
		t.Fatalf("hover response (id=2) not found in %q", out.String())
	}
	var hoverResp struct {
		Result struct {
			Contents struct {
				Value string `json:"value"`
			} `json:"contents"`
		} `json:"result"`
	}
	json.Unmarshal(hoverFrame, &hoverResp)
	if !strings.Contains(hoverResp.Result.Contents.Value, "property") || !strings.Contains(hoverResp.Result.Contents.Value, "int") {
		t.Fatalf("hover value = %q", hoverResp.Result.Contents.Value)
	}
	// 线上守卫：didOpen 载入真实文本后，这几个能力必须各自返回非空结果。
	if d := rawResultField(frameByID(results, "3"), "data"); len(d) < 5 {
		t.Fatalf("semanticTokens over wire empty: %s", frameByID(results, "3"))
	}
	if ds := frameByID(results, "4"); !jsonArrayNonEmptyField(ds, "result") {
		t.Fatalf("documentSymbol over wire empty: %s", ds)
	}
	if df := frameByID(results, "5"); !jsonArrayNonEmptyField(df, "result") {
		t.Fatalf("definition over wire empty: %s", df)
	}
	// 断言 didOpen 确实推送了 publishDiagnostics 通知（能力已接通）。
	var sawDiag bool
	for _, b := range results {
		var m struct {
			Method string `json:"method"`
		}
		if json.Unmarshal(b, &m) == nil && m.Method == "textDocument/publishDiagnostics" {
			sawDiag = true
		}
	}
	if !sawDiag {
		t.Fatalf("expected publishDiagnostics notification in %q", out.String())
	}
}

// frameByID 在响应帧里按字符串 id 定位（id 是数字，按原样比较 JSON 字面量）。
func frameByID(results [][]byte, id string) []byte {
	for _, b := range results {
		var probe struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal(b, &probe) == nil && string(probe.ID) == id {
			return b
		}
	}
	return nil
}

// rawResultField 取 result 下某字段的 JSON 数组长度（缺失返回 0）。
func rawResultField(frame []byte, field string) []json.RawMessage {
	if frame == nil {
		return nil
	}
	var r struct {
		Result map[string]json.RawMessage `json:"result"`
	}
	if json.Unmarshal(frame, &r) != nil {
		return nil
	}
	var arr []json.RawMessage
	_ = json.Unmarshal(r.Result[field], &arr)
	return arr
}

// jsonArrayNonEmptyField 判断 result（顶层数组）非空。
func jsonArrayNonEmptyField(frame []byte, _ string) bool {
	if frame == nil {
		return false
	}
	var r struct {
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(frame, &r) != nil || len(r.Result) == 0 {
		return false
	}
	var arr []json.RawMessage
	return json.Unmarshal(r.Result, &arr) == nil && len(arr) > 0
}

func TestRealCorpusHoverPipeline(t *testing.T) {
	fp := filepath.Join("..", "..", "testdata", "corpus", "object.class.php")
	src, err := os.ReadFile(fp)
	if err != nil {
		t.Skip("no corpus")
	}
	s := NewServer()
	uri := "file:///" + fp
	s.OpenDocument(uri, src)
	// 找一个 $this->X 引用点，验证管线能解析出成员（或至少不崩）。
	hits := 0
	probe := 0
	for i := 0; i+7 <= len(src); i++ {
		if string(src[i:i+7]) == "$this->" {
			// 名字从 i+7 起
			j := i + 7
			for j < len(src) && (src[j] == '_' || isAlnum(src[j])) {
				j++
			}
			if j > i+7 {
				probe++
				if _, ok := s.HoverByteOff(uri, j); ok {
					hits++
				}
			}
			i = j
		}
	}
	if probe == 0 {
		t.Skip("no $this-> refs")
	}
	if hits == 0 {
		t.Fatalf("pipeline resolved 0/%d $this-> refs", probe)
	}
	t.Logf("resolved %d/%d $this-> references", hits, probe)
}

func isAlnum(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func TestDocumentSymbolAndFolding(t *testing.T) {
	s := NewServer()
	uri := "file:///ds.php"
	src := []byte("<?php\nclass Widget {\n  public $a;\n  function go() {\n    return 1;\n  }\n}\n")
	s.OpenDocument(uri, src)
	res, err := s.onDocumentSymbol(mustJSON(t, map[string]any{"textDocument": map[string]any{"uri": uri}}))
	if err != nil {
		t.Fatal(err)
	}
	syms := res.([]DocumentSymbol)
	if len(syms) != 1 || syms[0].Name != "Widget" {
		t.Fatalf("docSymbol = %+v", syms)
	}
	if len(syms[0].Children) != 2 { // $a + go
		t.Fatalf("children = %+v", syms[0].Children)
	}
	// folding：class 块应折叠 2..6，go 方法 3..5
	fold, _ := s.onFoldingRange(mustJSON(t, map[string]any{"textDocument": map[string]any{"uri": uri}}))
	fr := fold.([]FoldingRange)
	if len(fr) < 1 {
		t.Fatalf("no folding ranges: %+v", fr)
	}
}

func TestWorkspaceSymbol(t *testing.T) {
	s := NewServer()
	s.OpenDocument("file:///a.php", []byte("<?php\nclass Alpha {}\nfunction beta(){}\n"))
	s.OpenDocument("file:///b.php", []byte("<?php\nconst GAMMA = 1;\n"))
	res, err := s.onWorkspaceSymbol(mustJSON(t, map[string]any{"query": "alph"}))
	if err != nil {
		t.Fatal(err)
	}
	ws := res.([]WorkspaceSymbol)
	if len(ws) != 1 || ws[0].Name != "Alpha" {
		t.Fatalf("wsSymbol(alph) = %+v", ws)
	}
	res2, _ := s.onWorkspaceSymbol(mustJSON(t, map[string]any{"query": ""}))
	if len(res2.([]WorkspaceSymbol)) < 3 {
		t.Fatalf("empty query should list all, got %d", len(res2.([]WorkspaceSymbol)))
	}
}

func mustJSON(t *testing.T, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestInitializeWorkspaceFoldersWins 走真实 stdio 线，钉 initialize 的根选择优先级：
// 合规客户端上报的 workspaceFolders[].uri 必须压过 rootUri。
//
// 曾经的缺陷：InitializeParams 的 tag 写成 `json:"url"`，而 LSP 3.17 的
// WorkspaceFolder 字段名是 `uri`（export interface WorkspaceFolder { uri: URI; name: string }）。
// 于是 roots[0].URI 对任何合规客户端都恒空 → 恒回落 rootUri，且这条分支从未在真线上被驱动过
// （wire 用例只喂 rootUri）——与 didOpen 读错 text 嵌套层是同一类哑火盲区。
// 混合多根仓（legacy-cms-repo：PHP 根与 TS/Go 根并列）会以错误的根建索引。
func TestInitializeWorkspaceFoldersWins(t *testing.T) {
	// folder 根里放一个独有类，rootUri 根里放另一个独有类。
	dirA := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirA, "a.php"),
		[]byte("<?php\nclass OnlyInFolderA {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirB := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirB, "b.php"),
		[]byte("<?php\nclass OnlyInRootB {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 缓存隔离到独立目录，避免 TempDir 路径复用到旧缓存。
	t.Setenv("PHPLS_USERDIR", t.TempDir())

	var in bytes.Buffer
	frameReq(&in, "1", "initialize", map[string]any{
		// rootUri 指向 dirB；workspaceFolders 指向 dirA——按规范 dirA 应胜出。
		"rootUri": "file://" + dirB,
		"workspaceFolders": []map[string]any{
			{"uri": "file://" + dirA, "name": filepath.Base(dirA)},
		},
	})
	frameNotify(&in, "initialized", nil) // 触发 scanWorkspace：只扫胜出的那个根
	frameNotify(&in, "exit", nil)

	var out bytes.Buffer
	s := NewServer()
	if err := s.Serve(bytes.NewReader(in.Bytes()), &out); err != nil {
		t.Fatal(err)
	}
	// 扫的应是 dirA（workspaceFolders 胜出），而非 dirB（rootUri）。
	if s.root != dirA {
		t.Fatalf("workspaceFolders 未压过 rootUri：root=%q want=%q（tag 写成 url 而非 uri？）", s.root, dirA)
	}
	// dirA 的类应被索引到。
	if !indexedClass(s, "OnlyInFolderA") {
		t.Fatalf("workspaceFolders 根 %s 的类未被索引", dirA)
	}
	// dirB 的类不应出现（证明没退回去扫 rootUri）。
	if indexedClass(s, "OnlyInRootB") {
		t.Fatalf("rootUri 根 %s 被误扫：workspaceFolders 未生效", dirB)
	}
}
