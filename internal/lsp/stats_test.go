package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/web3d/phplsp-server/internal/jsonrpc"
)

// TestStatsOverWire 走真实 stdio 线驱动 $/phpls/stats，钉住它作为诊断出口的语义。
//
// 为什么需要这个方法：P1 首轮 bench 把 workspace/symbol 的返回长度当成"索引符号数"，
// 而那个接口在 symbols.go 有 200 条硬截断，两个真实仓库都恰好报 200 —— 指标是假的。
// 诊断出口必须给出未截断的真实规模，否则后面所有覆盖率/内存归属数字都建立在坏尺子上。
func TestStatsOverWire(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "a.php")
	src := []byte("<?php\nclass Alpha {\n  public $n;\n  function go(){ $x = 1; }\n}\nfunction beta(){}\n")
	var big bytes.Buffer
	big.Write(src)
	for i := 0; i < 250; i++ {
		fmt.Fprintf(&big, "class Fill%03d {}\n", i)
	}
	if err := os.WriteFile(fp, big.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PHPLS_USERDIR", t.TempDir())

	var in bytes.Buffer
	frameReq(&in, "1", "initialize", map[string]any{"rootUri": "file://" + dir})
	frameNotify(&in, "initialized", nil)
	frameReq(&in, "2", "$/phpls/stats", map[string]any{})
	frameReq(&in, "3", "workspace/symbol", map[string]any{"query": ""})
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
	frame := frameByID(results, "2")
	if frame == nil {
		t.Fatalf("$/phpls/stats 无响应帧（方法未注册？）: %q", out.String())
	}
	var resp struct {
		Result struct {
			Files             int            `json:"files"`
			SymbolEntries     int            `json:"symbolEntries"`
			ByKind            map[string]int `json:"byKind"`
			Terms             int            `json:"terms"`
			Postings          int            `json:"postings"`
			SrcBytes          int64          `json:"srcBytes"`
			OpenDocs          int            `json:"openDocs"`
			HeapAllocKB       int64          `json:"heapAllocKB"`
			HeapInuseKB       int64          `json:"heapInuseKB"`
			SysKB             int64          `json:"sysKB"`
			NumGC             uint32         `json:"numGC"`
			WsSymbolMatches   int            `json:"wsSymbolMatches"`
			WsSymbolTruncated bool           `json:"wsSymbolTruncated"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(frame, &resp); err != nil {
		t.Fatalf("stats 响应解析失败: %v / %s", err, frame)
	}
	if resp.Error != nil {
		t.Fatalf("stats 返回错误: %s", frame)
	}
	got := resp.Result

	// 1) 真实条目数不受 workspace/symbol 的 200 截断影响，且覆盖 method/property
	//    ——这两类是 workspace/symbol 会过滤掉的，用它当代理必然少数。
	if got.Files != 1 {
		t.Fatalf("files = %d want 1", got.Files)
	}
	if got.ByKind["class"] != 251 || got.ByKind["function"] != 1 {
		t.Fatalf("byKind = %+v，应含 class=251（Alpha+250 填充）function=1", got.ByKind)
	}
	if got.ByKind["method"] != 1 || got.ByKind["property"] != 1 {
		t.Fatalf("byKind = %+v，应含 method=1 property=1（workspace/symbol 会滤掉这两类）", got.ByKind)
	}
	if got.SymbolEntries < 4 {
		t.Fatalf("symbolEntries = %d want >=4（Alpha/go/$n/beta）", got.SymbolEntries)
	}

	// 2) 倒排与常驻 src 要有可归属的量，否则内存账仍是黑箱。
	if got.Terms <= 0 || got.Postings <= 0 {
		t.Fatalf("terms=%d postings=%d，倒排统计未接通", got.Terms, got.Postings)
	}
	if got.SrcBytes <= 0 {
		t.Fatalf("srcBytes = %d，未统计常驻 src", got.SrcBytes)
	}
	if got.HeapAllocKB <= 0 || got.SysKB <= 0 {
		t.Fatalf("堆统计缺失 heapAllocKB=%d sysKB=%d", got.HeapAllocKB, got.SysKB)
	}

	// 3) 未打开任何编辑器文档时 openDocs=0（扫描态与打开态分得清）。
	if got.OpenDocs != 0 {
		t.Fatalf("openDocs = %d want 0（仅扫描，未 didOpen）", got.OpenDocs)
	}

	// 4) 哨兵字段：截断前真实命中数。query "a" 在这份源码里命中 Alpha/beta/go... 至少 2 条，
	//    必须等于未截断计数，而不是被 200 上限吞掉。
	// 4) 截断哨兵：诊断出口要给出「未截断的真实命中数」，并显式标记是否被上限吞掉。
	//    真实命中 = 250 个填充类 + Alpha + beta（function）= 252；method/property 不在 workspace/symbol 口径内。
	if got.WsSymbolMatches != 252 {
		t.Fatalf("wsSymbolMatches = %d want 252", got.WsSymbolMatches)
	}
	if !got.WsSymbolTruncated {
		t.Fatalf("wsSymbolTruncated = false，252 条命中应触发 200 上限告警")
	}
	// 对照：同一状态下走线的 workspace/symbol，返回长度必须恰好是被截断后的 200，
	// 这条把「索引真实规模」与「客户端实际拿到的数量」之差钉成可复现事实。
	var wsResp struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(frameByID(results, "3"), &wsResp); err != nil {
		t.Fatalf("workspace/symbol 解析失败: %v", err)
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(wsResp.Result, &arr); err != nil {
		t.Fatalf("workspace/symbol 不是数组: %s", wsResp.Result)
	}
	if len(arr) != 200 {
		t.Fatalf("workspace/symbol 返回 %d 条，与 200 上限不符", len(arr))
	}
	if got.WsSymbolMatches <= len(arr) {
		t.Fatalf("wsSymbolMatches=%d 应大于线返回长度 %d（否则截断没被量出来）", got.WsSymbolMatches, len(arr))
	}
}

// TestStatsDidOpenCountsOpenDoc 验证 didOpen 之后 openDocs 与常驻 src 口径正确：
// 打开态文档的 src 也计入，evict 只影响扫描态。
func TestStatsDidOpenCountsOpenDoc(t *testing.T) {
	t.Setenv("PHPLS_USERDIR", t.TempDir())
	var in bytes.Buffer
	frameReq(&in, "1", "initialize", map[string]any{})
	frameNotify(&in, "textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri": "file:///open-only.php", "languageId": "php", "version": 1,
			"text": "<?php\nclass OnlyOpen { function z(){} }\n",
		},
	})
	frameReq(&in, "2", "$/phpls/stats", map[string]any{})
	frameReq(&in, "3", "workspace/symbol", map[string]any{"query": ""})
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
	var resp struct {
		Result struct {
			Files    int `json:"files"`
			OpenDocs int `json:"openDocs"`
		} `json:"result"`
	}
	if err := json.Unmarshal(frameByID(results, "2"), &resp); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if resp.Result.OpenDocs != 1 {
		t.Fatalf("openDocs = %d want 1", resp.Result.OpenDocs)
	}
	if resp.Result.Files != 1 {
		t.Fatalf("files = %d want 1", resp.Result.Files)
	}
}
