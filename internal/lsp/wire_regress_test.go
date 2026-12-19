package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/jsonrpc"
	"github.com/web3d/phplsp-server/internal/positions"
)

// TestRegressionOverWire 用**真实 stdio 线**跑 cases.json：initialize + didOpen(全部 fixtures)
// + 每条 case 一个请求，解析响应帧后按 NB 同款断言校验。
//
// 为什么要有它：TestRegressionCases 直接调内部方法（HoverByteOff/definitionLocs…），
// 绕开了分帧与已注册 handler——当初 didOpen 读错 params.text 嵌套层、全线哑火却仍 159/160 全绿，
// 就是这个盲区放的。本测试逼协议层走完整路径，是"敢宣称对齐 NB"的地基。
func TestRegressionOverWire(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "cases.json"))
	if err != nil {
		t.Skip("no cases.json")
	}
	var cases []cCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join("..", "..", "testdata", "fixtures")
	files := fixtureFiles(dir)
	texts := map[string][]byte{}
	uriByFile := map[string]string{}

	// 账目计数器（spec-wire-skipped-accounting §3 + spec-harness-consolidation §5）：
	// skipped＝合法结构性跳过，每条必须带原因码（禁止无声跳过）；
	// notLocated＝锚点/空文本类错误（不递交请求、不入 pends）；
	// 恒等式 asserted + skipped + notLocated == totalCases 使汇总行自解释。
	var pass, fail, xfailOK, xpass int
	var skipped, notLocated, scanRouted int
	var failed, skippedDetail []string
	skipCodes := map[string]int{}

	// 分流哨兵（spec-harness-consolidation §2）：noOpen 例只走 SCAN 流（扫描态会话），
	// 在本流会对已打开文档断言扫描态、语义错位，路由出去且不入 totalCases（216 基线不动）。
	var wireCases []cCase
	for _, c := range cases {
		if boolOf(c.NoOpen) {
			scanRouted++
			continue
		}
		wireCases = append(wireCases, c)
	}

	var in bytes.Buffer
	frameReq(&in, "1", "initialize", map[string]any{"rootUri": "file://" + dir})
	for _, fp := range files {
		src, err := os.ReadFile(fp)
		if err != nil {
			// fixture 面静默缩小会让 workspace 级用例对着缺料语料假绿 → 必须报红
			fail++
			failed = append(failed, "fixture 不可读 "+fp+": "+err.Error())
			continue
		}
		base := filepath.Base(fp)
		texts[base] = src
		uri := "file:///" + fp
		uriByFile[base] = uri
		frameNotify(&in, "textDocument/didOpen", map[string]any{
			"textDocument": map[string]any{"uri": uri, "languageId": "php", "version": 1, "text": string(src)},
		})
	}

	type pend struct {
		c   cCase
		id  string
		uri string
		off int
	}
	var pends []pend
	next := 10
	for _, c := range wireCases {
		supp, method := wireMethod(c.Request)
		if !supp {
			// 合法跳过：token 流线面只回 delta/range，无法还原词标签（见 wireMethod 头注）。
			// 身份哨兵（spec-harness-consolidation §5）：跳过必须落原因码，
			// 每例逐条 Logf，汇总行尾列码——无码跳过＝测量缺陷，判红。
			code := wireSkipCode(c.Request)
			if code == "" {
				fail++
				failed = append(failed, fmt.Sprintf("[%s] 跳过无原因码（silence forbidden）request=%s", c.ID, c.Request))
				continue
			}
			skipped++
			skipCodes[code]++
			skippedDetail = append(skippedDetail, fmt.Sprintf("%s(%s/%s)", c.ID, c.Request, code))
			t.Logf("WIRE: skip id=%s request=%s skipped=%s", c.ID, c.Request, code)
			continue
		}
		text := string(texts[c.File])
		if text == "" {
			// 引用不存在/不可读的 fixture ≡ 锚不上（与 REGRESSION 侧同罪，spec §2 表 :67）
			notLocated++
			fail++
			failed = append(failed, fmt.Sprintf("[%s] fixture 缺失或为空 %q", c.ID, c.File))
			continue
		}
		off, ok := cursorOffset(text, c.Find, c.At, c.Cursor)
		if !ok {
			// R20 实锤的静默吞点：此前只 continue，fail 恒 0（spec §1）
			notLocated++
			fail++
			failed = append(failed, fmt.Sprintf("[%s] 找不到定位 %q/%q", c.ID, c.File, c.Find))
			continue
		}
		pos := positions.NewMapper([]byte(text)).ByteToPos(off)
		id := fmt.Sprintf("%d", next)
		next++
		frameReq(&in, id, method, wireParams(c, uriByFile[c.File], pos.Line, pos.Character))
		pends = append(pends, pend{c: c, id: id, uri: uriByFile[c.File], off: off})
	}
	frameNotify(&in, "exit", nil)

	var out bytes.Buffer
	s := NewServer()
	if err := s.Serve(bytes.NewReader(in.Bytes()), &out); err != nil {
		t.Fatal(err)
	}
	rd := jsonrpc.New(bytes.NewReader(out.Bytes()), nil)
	var frames [][]byte
	for {
		b, err := rd.Read()
		if err != nil {
			break
		}
		frames = append(frames, b)
	}

	for _, p := range pends {
		f := frameByID(frames, p.id)
		if f == nil {
			fail++
			failed = append(failed, p.c.ID+" 无响应帧")
			continue
		}
		sm, ok := wireSummary(p.c.Request, resultOrErrorRaw(f), p.uri, texts)
		if !ok {
			// 请求已递交却无归一化通道＝harness 自身失配（现结构不可达，防将来加方法时静默漏断言）
			fail++
			failed = append(failed, fmt.Sprintf("[%s] 无线归一化通道 [%s]", p.c.ID, p.c.Request))
			continue
		}
		good, why := checkExpect(p.c, sm, s, dir, texts, p.off, p.uri)
		switch {
		case good && p.c.Xfail != nil:
			xpass++
			t.Logf("XPASS %s（线 xfail 却通过）", p.c.ID)
		case good:
			pass++
		case p.c.Xfail != nil:
			xfailOK++
		default:
			fail++
			failed = append(failed, fmt.Sprintf("%s [%s] %s: %s", p.c.ID, p.c.Request, p.c.origin(), trunc(why)))
		}
	}
	// 恒等式即测量工具自身的哨兵：任何未入账的差额都判红（spec §3.4）。
	if len(pends)+skipped+notLocated != len(wireCases) {
		fail++
		failed = append(failed, fmt.Sprintf("账目不闭合: asserted %d + skipped %d + notLocated %d ≠ totalCases %d",
			len(pends), skipped, notLocated, len(wireCases)))
	}
	// 跳过身份哨兵（spec-harness-consolidation §5）：skipped 与带码明细必须一一对应，
	// 出现无明细的计数（或明细无码）即静默跳过复发，判红。
	if skipped != len(skippedDetail) {
		fail++
		failed = append(failed, fmt.Sprintf("跳过哨兵破裂: skipped=%d ≠ 带码明细 %d 条", skipped, len(skippedDetail)))
	}
	// 前九项键名与顺序不变（下游 grep 取数）；尾部追加路由与码表两项令差额自解释（spec §5）。
	t.Logf("WIRE: pass=%d fail=%d xfail=%d xpass=%d asserted=%d totalCases=%d skipped=%d skipNoWire=%d notLocated=%d scanRouted=%d skipCodes=%s",
		pass, fail, xfailOK, xpass, len(pends), len(wireCases), skipped, skipCodes["noWireMethod"], notLocated,
		scanRouted, formatSkipCodes(skipCodes))
	if len(skippedDetail) > 0 {
		t.Logf("WIRE skipped（结构性跳过，逐条 id(request/原因码)）: %s", strings.Join(skippedDetail, " "))
	}
	for _, f := range failed {
		t.Errorf("WIRE FAIL %s", f)
	}
	if fail > 0 {
		t.Fatalf("wire regression: %d failures", fail)
	}
}

// wireSkipCode 是跳过原因码的唯一出处：wireMethod 不支持的请求族 → 各自落码。
// 新增结构性跳过分支时必须在此登记，否则调用点判"跳过无原因码"红（spec-harness-consolidation §5 码表）。
func wireSkipCode(request string) string {
	switch request {
	case "semanticTokens", "documentHighlight":
		// token 流线面只回 delta/range，线 JSON 无法还原词标签；由内部 regress +
		// TestServerEndToEndHover 的 rawResultField 守卫覆盖（见 wireMethod 头注）。
		return "noWireMethod"
	}
	return ""
}

// formatSkipCodes 把码表渲染成稳定序 "code*n"（分号连接），空表渲染 "-"。
func formatSkipCodes(m map[string]int) string {
	if len(m) == 0 {
		return "-"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s*%d", k, m[k]))
	}
	return strings.Join(parts, ";")
}

// wireMethod 判断该 request 是否能走线并给出 LSP 方法名。
// 编码型 token 流（semanticTokens/documentHighlight）在线上只回 delta/range，无法还原词标签，
// 故不在此断言（由内部 regress + TestServerEndToEndHover 的 rawResultField 守卫覆盖）。
func wireMethod(request string) (bool, string) {
	switch request {
	case "members":
		return true, "$/phpls/members"
	case "membersLive":
		// withLive 是 $/phpls/members 的入参键，不是新方法名（spec §4.2）⇒ 线上仍发 $/phpls/members，
		// 归一化走带 live 段的 membersLiveSummary。
		return true, "$/phpls/members"
	case "table":
		return true, "$/phpls/table"
	case "impact":
		// 列位点出口必须走线（spec-impact-exit §7.1 第 5 条）：只测内部面会让线上契约漂移无人知。
		return true, "$/phpls/impact"
	case "hover":
		return true, "textDocument/hover"
	case "definition":
		return true, "textDocument/definition"
	case "references":
		return true, "textDocument/references"
	case "implementation":
		return true, "textDocument/implementation"
	case "typeDefinition":
		return true, "textDocument/typeDefinition"
	case "completion":
		return true, "textDocument/completion"
	case "signatureHelp":
		return true, "textDocument/signatureHelp"
	case "documentSymbol":
		return true, "textDocument/documentSymbol"
	case "prepareRename":
		return true, "textDocument/prepareRename"
	case "foldingRange":
		return true, "textDocument/foldingRange"
	case "rename":
		return true, "textDocument/rename"
	case "workspaceSymbol":
		return true, "workspace/symbol"
	case "diagnostics":
		return true, "textDocument/diagnostic"
	}
	return false, ""
}

func wireParams(c cCase, uri string, line, char int) any {
	switch c.Request {
	case "members", "table", "impact":
		// 非标准出口的入参整包走 query 裸 JSON 同义通道（§8.1），无 params 二途。
		if len(c.Params) == 0 {
			return map[string]any{}
		}
		return c.Params
	case "membersLive":
		// 与 members 同一条通道（withLive 只是 query JSON 里的一个键）。
		if len(c.Params) == 0 {
			return map[string]any{}
		}
		return c.Params
	case "workspaceSymbol":
		return map[string]any{"query": c.Query}
	case "documentSymbol", "foldingRange", "diagnostics":
		return map[string]any{"textDocument": map[string]any{"uri": uri}}
	case "rename":
		m := map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": line, "character": char},
			"newName":      c.NewName,
		}
		mergeParams(m, c.Params) // spec-request-side-filters §5.1：rename 的靶需要能带非标准键
		return m
	case "references":
		m := map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": line, "character": char},
			"context":      map[string]any{"includeDeclaration": boolOf(c.IncludeDeclaration)},
		}
		mergeParams(m, c.Params) // 同上：`_phpls` 等请求侧键从这里并进标准 params
		return m
	case "completion":
		return map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": line, "character": char},
			"context":      map[string]any{"triggerKind": 1},
		}
	case "signatureHelp":
		return map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": line, "character": char},
			"context":      map[string]any{"triggerKind": 1},
		}
	default: // hover / definition / implementation / typeDefinition / prepareRename
		return map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": line, "character": char},
		}
	}
}

func boolOf(b *bool) bool { return b != nil && *b }

// resultRaw 取响应帧里的 result 原始字节（无 result/为 null 返回 nil）。
// resultOrErrorRaw 把 **error 帧也带进归一化通道**。此前 error 帧被 resultRaw 读成 nil，
// 于是"期望报错"的用例在线上是假红、"期望空集"的用例在线上是**假绿**（报错被当成没结果）。
// 统一编码成 {"__rpcError": msg} 交给 wireSummary 渲染成 "<request> error: ..."，
// 与内部流 runRequest 的报错文案同形，用例就能双流同判。
func resultOrErrorRaw(frame []byte) json.RawMessage {
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(frame, &r) != nil {
		return nil
	}
	if r.Error != nil && strings.TrimSpace(r.Error.Message) != "" {
		b, err := json.Marshal(map[string]string{"__rpcError": r.Error.Message})
		if err == nil {
			return b
		}
	}
	return resultRaw(frame)
}

func resultRaw(frame []byte) json.RawMessage {
	var r struct {
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(frame, &r) != nil {
		return nil
	}
	if string(r.Result) == "null" || len(r.Result) == 0 {
		return nil
	}
	return r.Result
}

// wireSummary 把某 request 的线 JSON 归一化成 resultSummary，复用内部 checkExpect。
// rpcErrorText 取出 resultOrErrorRaw 塞进去的错误文本（无错误＝空串）。
func rpcErrorText(result json.RawMessage) string {
	if len(result) == 0 {
		return ""
	}
	var e struct {
		RPCError string `json:"__rpcError"`
	}
	if json.Unmarshal(result, &e) != nil {
		return ""
	}
	return e.RPCError
}

func wireSummary(request string, result json.RawMessage, uri string, texts map[string][]byte) (resultSummary, bool) {
	var sm resultSummary
	if result == nil {
		return sm, true // 空结果也是合法判定（含 absent 断言）
	}
	if msg := rpcErrorText(result); msg != "" {
		sm.text = request + " error: " + msg
		sm.nonEmpty = true
		return sm, true
	}
	switch request {
	case "members":
		var res membersResult
		if err := json.Unmarshal(result, &res); err != nil {
			sm.text = "members 响应解析失败: " + err.Error()
			sm.nonEmpty = true // 解析失败不能伪装成"空结果通过 absent 断言"
			return sm, true
		}
		return membersSummary(res, texts), true
	case "membersLive":
		var res membersResult
		if err := json.Unmarshal(result, &res); err != nil {
			sm.text = "membersLive 响应解析失败: " + err.Error()
			sm.nonEmpty = true // 解析失败不能伪装成"空结果通过 absent 断言"
			return sm, true
		}
		return membersLiveSummary(res, texts), true
	case "table":
		var res tableResult
		if err := json.Unmarshal(result, &res); err != nil {
			sm.text = "table 响应解析失败: " + err.Error()
			sm.nonEmpty = true
			return sm, true
		}
		return tableSummary(res, texts), true
	case "impact":
		var res impactResult
		if err := json.Unmarshal(result, &res); err != nil {
			sm.text = "impact 响应解析失败: " + err.Error()
			sm.nonEmpty = true
			return sm, true
		}
		return impactSummary(res, texts), true
	case "hover":
		var h struct {
			Contents struct {
				Value string `json:"value"`
			} `json:"contents"`
			Phpls *hoverTrace `json:"_phpls"`
		}
		_ = json.Unmarshal(result, &h)
		sm.text = h.Contents.Value
		sm.nonEmpty = sm.text != ""
		if sm.nonEmpty {
			sm.count = 1
		}
		if h.Phpls != nil {
			sm.text += "#decl=" + h.Phpls.DeclClass + "#recv=" + h.Phpls.ReceiverClass
		}
	case "definition", "references", "implementation", "typeDefinition":
		fillLocs(&sm, wireLocs(result), texts)
	case "rename":
		var we struct {
			Changes map[string][]json.RawMessage `json:"changes"`
		}
		_ = json.Unmarshal(result, &we)
		total := 0
		for u, edits := range we.Changes {
			sm.basenames = append(sm.basenames, baseOf(u))
			total += len(edits)
		}
		sm.count = total
		sm.nonEmpty = total > 0
		sm.text = strings.Join(sm.basenames, " ")
	case "completion":
		labels := wireCompletionLabels(result)
		sm.labels = labels
		sm.count = len(labels)
		sm.text = strings.Join(labels, " ")
		sm.nonEmpty = len(labels) > 0
	case "signatureHelp":
		var sh struct {
			Signatures []struct {
				Label string `json:"label"`
			} `json:"signatures"`
		}
		_ = json.Unmarshal(result, &sh)
		if len(sh.Signatures) > 0 {
			sm.text = sh.Signatures[0].Label
			sm.nonEmpty = sm.text != ""
			sm.count = 1
		}
	case "documentSymbol":
		var ds []struct {
			Name     string `json:"name"`
			Children []struct {
				Name string `json:"name"`
			} `json:"children"`
		}
		_ = json.Unmarshal(result, &ds)
		var b strings.Builder
		for _, d := range ds {
			b.WriteString(d.Name + " ")
			for _, c := range d.Children {
				b.WriteString(c.Name + " ")
			}
		}
		sm.text = b.String()
		sm.nonEmpty = sm.text != ""
		if sm.nonEmpty {
			sm.count = 1
		}
	case "workspaceSymbol":
		var ws []struct {
			Location struct {
				URI string `json:"uri"`
			} `json:"location"`
		}
		_ = json.Unmarshal(result, &ws)
		for _, w := range ws {
			sm.basenames = append(sm.basenames, baseOf(w.Location.URI))
		}
		sm.count = len(ws)
		sm.text = strings.Join(sm.basenames, " ")
		sm.nonEmpty = len(ws) > 0
	case "prepareRename":
		var pr struct {
			Placeholder string `json:"placeholder"`
		}
		_ = json.Unmarshal(result, &pr)
		sm.text = pr.Placeholder
		sm.nonEmpty = true
		sm.count = 1
	case "foldingRange":
		var fr []struct {
			StartLine int    `json:"startLine"`
			EndLine   int    `json:"endLine"`
			Kind      string `json:"kind"`
		}
		_ = json.Unmarshal(result, &fr)
		var b strings.Builder
		for _, f := range fr {
			fmt.Fprintf(&b, "%d:%d:%s ", f.StartLine, f.EndLine, f.Kind)
		}
		sm.text = b.String()
		sm.count = len(fr)
		sm.nonEmpty = len(fr) > 0
	case "diagnostics":
		var rep struct {
			Items []struct {
				Severity int    `json:"severity"`
				Source   string `json:"source"`
				Message  string `json:"message"`
			} `json:"items"`
		}
		_ = json.Unmarshal(result, &rep)
		var b strings.Builder
		fmt.Fprintf(&b, "count=%d ", len(rep.Items))
		for _, it := range rep.Items {
			fmt.Fprintf(&b, "sev=%d src=%s msg=%q ", it.Severity, it.Source, it.Message)
		}
		sm.text = b.String()
		sm.count = len(rep.Items)
		sm.nonEmpty = len(rep.Items) > 0
	default:
		return sm, false
	}
	return sm, true
}

// wireLocs 把线返回的 Location 数组解析成内部 Location（仅取 range.start.line 供断言）。
// 附带解 `_phpls.basis`：这条是**唯一真读 JSON 键名**的断言面（内部 harness 走结构体，
// 键名写错、omitempty 丢了、指针没赋上，只有这里能翻红）——见 spec §5.1 harness 改动段。
func wireLocs(result json.RawMessage) []Location {
	var arr []struct {
		URI   string `json:"uri"`
		Range struct {
			Start struct {
				Line int `json:"line"`
			} `json:"start"`
		} `json:"range"`
		Phpls *locTrace `json:"_phpls"`
	}
	_ = json.Unmarshal(result, &arr)
	out := make([]Location, 0, len(arr))
	for _, a := range arr {
		out = append(out, Location{
			URI:   a.URI,
			Range: Range{Start: Position{Line: a.Range.Start.Line}},
			Phpls: a.Phpls,
		})
	}
	return out
}

// wireCompletionLabels 兼容 CompletionList{items:[..]} 与裸数组 [..] 两种线形状。
func wireCompletionLabels(result json.RawMessage) []string {
	trimmed := bytes.TrimLeft(result, " \t\r\n")
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var arr []struct {
			Label string `json:"label"`
		}
		_ = json.Unmarshal(result, &arr)
		var out []string
		for _, it := range arr {
			out = append(out, it.Label)
		}
		return out
	}
	var o struct {
		Items []struct {
			Label string `json:"label"`
		} `json:"items"`
	}
	_ = json.Unmarshal(result, &o)
	var out []string
	for _, it := range o.Items {
		out = append(out, it.Label)
	}
	return out
}
