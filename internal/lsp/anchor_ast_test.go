package lsp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/jsonrpc"
	"github.com/web3d/phplsp-server/internal/positions"
)

// 本文件钉 docs/spec-anchor-ast-gate.md：闭合（仅扫描、无 AST）文档的**调用侧**锚点
// 必须和打开态走同一套类型过滤判定。
//
// 为什么不在 testdata/cases.json 里钉：两套 harness 都会把每个 fixture 变成打开态
// （regress_test.go:62 的 OpenDocument、wire_regress_test.go:38-49 的 didOpen），
// 整词面旁路在结构上不可能被它们触发 ⇒ 见 spec §5.1 末段与 §7。

// 线 fixture：三个类、一个基类方法名、三种接收者（基类＝typed、子类＝family、兄弟类＝应被丢弃）。
const anchorLibSrc = `<?php
class AnchorBase
{
    public function anchorProbe($x) { return 'base'; }
}

class AnchorChild extends AnchorBase
{
}

class AnchorSibling
{
    public function anchorProbe($x) { return 'sibling'; }
}
`

// 锚点文件：游标在 $b->anchorProbe(1) 的成员名上。
const anchorCallerSrc = `<?php
class AnchorCaller
{
    public function calls()
    {
        $b = new AnchorBase();
        $r1 = $b->anchorProbe(1);
        $c = new AnchorChild();
        $r2 = $c->anchorProbe(2);
        $o = new AnchorSibling();
        $r3 = $o->anchorProbe(3);
        return array($r1, $r2, $r3);
    }
}
`

// 另一文件里的同类型调用点，保证 typed 不是只在锚点文件内部自证。
const anchorUseSrc = `<?php
class AnchorOther
{
    public function useIt()
    {
        $q = new AnchorBase();
        return $q->anchorProbe(9);
    }
}
`

// anchorLines 把一批 Location 归一化成排序后的 "文件:行:basis"，供跨态逐字比对。
func anchorLines(locs []Location, texts map[string][]byte) []string {
	var out []string
	for _, l := range locs {
		b := "<none>"
		if l.Phpls != nil {
			b = l.Phpls.Basis
		}
		out = append(out, filepath.Base(uriToPath(l.URI))+":"+strconv.Itoa(l.Range.Start.Line)+":"+b)
	}
	sort.Strings(out)
	return out
}

// TestAnchorClosedCallSiteOverWire 走**真实 stdio 线**：initialize → initialized（扫描）
// → references，全程**不发 didOpen**。锚点文件因此是 loadLight 产物：FileIndex+src 在场、f==nil。
//
// 改前实测（spec §1）：闭合调用锚 205×whole-word、typedRefQueries=0；打开态才是 9 条过滤结果。
// 这里钉四件事：①闭合态进了过滤器（出现 anchor/typed/family，整词标记消失）；
// ②兄弟类落点被丢弃；③闭合与打开两态逐字相同（闸门没引入第二种判定）；
// ④只读铁律在线上可见：过滤计数涨了，索引/文档规模一位没动。
func TestAnchorClosedCallSiteOverWire(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPLS_USERDIR", t.TempDir()) // 索引缓存隔离到临时目录，绝不在仓里落盘
	srcs := map[string]string{"anchorlib.php": anchorLibSrc, "anchorcall.php": anchorCallerSrc, "anchoruse.php": anchorUseSrc}
	texts := map[string][]byte{}
	for name, src := range srcs {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		texts[name] = []byte(src)
	}
	anchorURI := pathToURI(filepath.Join(dir, "anchorcall.php"))
	off, ok := cursorOffset(anchorCallerSrc, `\$b->anchorProbe\(1\)`, "anchorProbe", "")
	if !ok {
		t.Fatal("锚点定位失败：$b->anchorProbe(1)")
	}
	p := positions.NewMapper([]byte(anchorCallerSrc)).ByteToPos(off)
	rp := map[string]any{
		"textDocument": map[string]any{"uri": anchorURI},
		"position":     map[string]any{"line": p.Line, "character": p.Character},
		"context":      map[string]any{"includeDeclaration": true},
	}

	var in bytes.Buffer
	frameReq(&in, "1", "initialize", map[string]any{"rootUri": "file://" + dir})
	frameNotify(&in, "initialized", nil)
	frameReq(&in, "2", "$/phpls/stats", map[string]any{})
	frameReq(&in, "3", "textDocument/references", rp) // 闭合态：从未 didOpen
	frameReq(&in, "4", "$/phpls/stats", map[string]any{})
	frameNotify(&in, "textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": anchorURI, "languageId": "php", "version": 1, "text": anchorCallerSrc},
	})
	frameReq(&in, "5", "textDocument/references", rp) // 打开态对照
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

	before := wireStats(t, frames, "2")
	after := wireStats(t, frames, "4")
	closedRaw := wireLocs(resultRaw(frameByID(frames, "3")))
	openRaw := wireLocs(resultRaw(frameByID(frames, "5")))
	if len(closedRaw) == 0 || len(openRaw) == 0 {
		t.Fatalf("references 返回空（closed=%d open=%d），用例前提不成立", len(closedRaw), len(openRaw))
	}

	// ① 闭合态必须进过滤器
	got := map[string]int{}
	for _, l := range closedRaw {
		b := "<none>"
		if l.Phpls != nil {
			b = l.Phpls.Basis
		}
		got[b]++
	}
	for _, want := range []string{basisAnchor, basisTyped, basisFamily} {
		if got[want] == 0 {
			t.Errorf("闭合文档未进类型过滤：缺 basis=%s（分布 %v）", want, got)
		}
	}
	if got[basisWholeWord] != 0 {
		t.Errorf("闭合文档仍有 %d 条整词面落点（闸门没开）：%v", got[basisWholeWord], got)
	}

	// ② 兄弟类 AnchorSibling 的调用与声明都必须被丢弃
	for _, l := range closedRaw {
		line := strings.TrimSpace(lineText(texts, l))
		if strings.Contains(line, "anchorProbe(3)") || strings.Contains(line, "'sibling'") {
			t.Errorf("兄弟类落点未被判掉：%s", line)
		}
	}

	// ③ 闭合 == 打开：闸门只通路，不分叉判定
	closed, open := anchorLines(closedRaw, texts), anchorLines(openRaw, texts)
	if strings.Join(closed, ",") != strings.Join(open, ",") {
		t.Errorf("闭合/打开两态结果不一致（判定分叉）：\n  closed=%v\n  open  =%v", closed, open)
	}
	if wordFace := strings.Count(anchorLibSrc+anchorCallerSrc+anchorUseSrc, "anchorProbe"); len(closed) >= wordFace {
		t.Errorf("闭合态命中数 %d 未少于整词面 %d，过滤没生效", len(closed), wordFace)
	}

	// ④ 只读铁律 + 生命周期
	if after.TypedRefQueries == 0 {
		t.Errorf("闭合查询没产生类型过滤计数：typedRefQueries=%d（改前该值恒 0）", after.TypedRefQueries)
	}
	if before.Docs != after.Docs || before.OpenDocs != after.OpenDocs ||
		before.Terms != after.Terms || before.Postings != after.Postings ||
		before.SrcBytes != after.SrcBytes {
		t.Fatalf("references 改动了索引/文档规模（违反只读铁律）：before=%s after=%s",
			statsScaleLine(before), statsScaleLine(after))
	}
	if after.RefSessionsOutstanding != 0 {
		t.Errorf("闭合查询后 refSession 未释放：%d", after.RefSessionsOutstanding)
	}
	for uri, d := range s.docs {
		if uri == anchorURI {
			continue // 末尾那次 didOpen 让它合法持有 AST
		}
		if d.f != nil || d.open {
			t.Errorf("查询把 AST 回填进了扫描文档 %s：f!=nil=%v open=%v", filepath.Base(uriToPath(uri)), d.f != nil, d.open)
		}
	}
}

func wireStats(t *testing.T, frames [][]byte, id string) statsReport {
	t.Helper()
	f := frameByID(frames, id)
	if f == nil {
		t.Fatalf("stats 帧 %s 无响应", id)
	}
	var r struct {
		Result statsReport `json:"result"`
	}
	if err := json.Unmarshal(f, &r); err != nil {
		t.Fatal(err)
	}
	return r.Result
}

func statsScaleLine(r statsReport) string {
	return "docs=" + strconv.Itoa(r.Docs) + " openDocs=" + strconv.Itoa(r.OpenDocs) +
		" terms=" + strconv.Itoa(r.Terms) + " postings=" + strconv.Itoa(r.Postings) +
		" srcBytes=" + strconv.FormatInt(r.SrcBytes, 10)
}

// forceClosed 把 fixture 服务实例降级成"仅扫描"态：释放常驻 AST、清 open 标记，
// 保留 src+fi+mapper —— 与 loadLight 的 keep 模式产物逐字段同形（server.go:319）。
// 不用 `d.f = nil` 直赋：那会跳过 closeAST 的 cgo 释放，把树丢给 finalizer。
func forceClosed(s *Server) {
	for _, d := range s.docs {
		d.closeAST()
		d.open = false
	}
}

// closedDocURI 取某 fixture 的 URI，并断言它此刻真是闭合态（前提不成立就报，而不是静默空跑）。
func closedDocURI(t *testing.T, s *Server, base string) (string, *docState) {
	t.Helper()
	for uri, d := range s.docs {
		if filepath.Base(uriToPath(uri)) == base {
			if d.f != nil || d.open {
				t.Fatalf("%s 不是闭合文档（f!=nil=%v open=%v），用例前提不成立", base, d.f != nil, d.open)
			}
			return uri, d
		}
	}
	t.Fatalf("fixture %s 未载入", base)
	return "", nil
}

// TestAnchorClosedSiblingDropped 钉"闸门打开的是取舍，不只是记账"：
// memberdisc.php 降级为闭合态后，从调用锚 `$b->mdProbeMember(3)` 查引用，
// 兄弟类 MDSibling 的调用与声明必须缺席，同族各形状必须在场且 basis 逐条正确。
// 改前闭合态这里给整词面全量（含兄弟类、全标 whole-word），本例的 typed/family 断言必红（spec §6 N1）。
func TestAnchorClosedSiblingDropped(t *testing.T) {
	s, _, texts := fixtureServer(t)
	forceClosed(s)
	uri, _ := closedDocURI(t, s, "memberdisc.php")
	off, ok := cursorOffset(string(texts["memberdisc.php"]), `return \$b->mdProbeMember\(3\)`, "mdProbeMember", "")
	if !ok {
		t.Fatal("锚点定位失败：$b->mdProbeMember(3)")
	}
	got := map[string]string{}
	for _, loc := range s.references(uri, off, nil) {
		line := strings.TrimSpace(lineText(texts, loc))
		b := "<none>"
		if loc.Phpls != nil {
			b = loc.Phpls.Basis
		}
		got[line] = b
	}
	for mark, want := range map[string]string{
		"return $b->mdProbeMember(3);":                         basisAnchor, // 锚点自身
		"return ($v)->mdProbeMember(1);":                       basisTyped,  // 同宿主
		"return (($s))->mdProbeMember(2);":                     basisTyped,
		"return (new MDBase())->mdProbeMember(6);":             basisTyped,
		"public function mdProbeMember($x) { return 'base'; }": basisFamily, // 族内同名声明
		"return ($c)->mdProbeMember(5);":                       basisFamily, // MDBChild ⊂ family(MDBase)
	} {
		if b, has := got[mark]; !has {
			t.Errorf("同族落点被误删：%s（现有 %v）", mark, got)
		} else if b != want {
			t.Errorf("%s 的 basis=%s，期望 %s", mark, b, want)
		}
	}
	for _, mark := range []string{
		"return ($o)->mdProbeMember(4);",
		"public function mdProbeMember($x) { return 'sibling'; }",
	} {
		if _, has := got[mark]; has {
			t.Errorf("MDSibling 的落点未被判掉（整词面旁路仍在）：%s", mark)
		}
	}
	if len(got) >= strings.Count(string(texts["memberdisc.php"]), "mdProbeMember") {
		t.Errorf("命中数 %d 未少于该文件整词面，过滤没生效", len(got))
	}
}

// TestAnchorClosedNoASTBackfill 钉 spec §3.3 的三条禁令：不 ensureDoc、不回填 AST、
// 不动 postings/索引规模。负控 N2（把临时树写回 d.f）只能让这里翻红。
func TestAnchorClosedNoASTBackfill(t *testing.T) {
	s, _, texts := fixtureServer(t)
	forceClosed(s)
	uri, _ := closedDocURI(t, s, "memberdisc.php")
	off, _ := cursorOffset(string(texts["memberdisc.php"]), `return \$b->mdProbeMember\(3\)`, "mdProbeMember", "")

	v, err := s.onStats(nil)
	if err != nil {
		t.Fatal(err)
	}
	before := v.(statsReport)
	refs := s.references(uri, off, nil)
	a, _ := s.onStats(nil)
	after := a.(statsReport)

	if len(refs) == 0 {
		t.Fatal("闭合锚点查询返回空，用例前提不成立")
	}
	if after.TypedRefQueries <= before.TypedRefQueries {
		t.Errorf("闭合锚点没进类型过滤：typedRefQueries %d→%d", before.TypedRefQueries, after.TypedRefQueries)
	}
	if after.TypedRefDropped <= before.TypedRefDropped {
		t.Errorf("闭合锚点没判掉任何落点：typedRefDropped %d→%d", before.TypedRefDropped, after.TypedRefDropped)
	}
	if after.Docs != before.Docs || after.OpenDocs != before.OpenDocs || after.Terms != before.Terms ||
		after.Postings != before.Postings || after.SrcBytes != before.SrcBytes {
		t.Fatalf("查询改动了只读规模：%s → %s", statsScaleLine(before), statsScaleLine(after))
	}
	for u, d := range s.docs {
		if d.f != nil || d.open {
			t.Errorf("查询把临时 AST 回填进了 %s（违反只读铁律）", filepath.Base(uriToPath(u)))
		}
	}
	if after.RefSessionsOutstanding != 0 || s.refSessionsOutstanding != 0 {
		t.Errorf("references 结束后 refSession 未释放：stats=%d 水位=%d", after.RefSessionsOutstanding, s.refSessionsOutstanding)
	}
}

// TestAnchorClosedSessionReleases 钉 §3.2 的生命周期：锚点视图只在 rs.cache 里，
// 释放责任完全交给既有的 close() 排空循环；**早退路径同样已入缓存**（解不出接收者时树照样得还）。
// 负控 N3（删掉 release 循环）与 N4（owned 恒 false）都只能让这里翻红。
func TestAnchorClosedSessionReleases(t *testing.T) {
	for _, tc := range []struct {
		name  string
		file  string
		find  string
		word  string
		wants bool // memberHost 是否应给出宿主类
	}{
		{"判定成功（MDBase 接收者）", "memberdisc.php", `return \$b->mdProbeMember\(3\)`, "mdProbeMember", true},
		{"判定失败早退（工厂返回类型未知）", "typedref.php", `\$u->oneBySn\('m4'\)`, "oneBySn", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, texts := fixtureServer(t)
			forceClosed(s)
			uri, d := closedDocURI(t, s, tc.file)
			off, ok := cursorOffset(string(texts[tc.file]), tc.find, tc.word, "")
			if !ok {
				t.Fatalf("锚点定位失败：%s", tc.find)
			}
			if d.f != nil {
				t.Fatal("前提不成立：文档仍有 AST")
			}

			rs := s.newRefSession()
			host, ok := s.memberHost(rs, uri, d, off, off, tc.word)
			if ok != tc.wants {
				t.Fatalf("memberHost ok=%v，期望 %v", ok, tc.wants)
			}
			if tc.wants && (host == nil || shortName(host.Qualified) != "MDBase") {
				t.Fatalf("宿主类不对：%+v", host)
			}
			cd, has := rs.cache[uri]
			if !has || cd == nil {
				t.Fatalf("锚点视图没进 rs.cache（早退路径漏缓存？）：has=%v", has)
			}
			if cd.pf == nil || !cd.owned {
				t.Fatalf("闭合锚点没有临时解析（pf==nil=%v owned=%v）", cd.pf == nil, cd.owned)
			}
			if s.docs[uri].f != nil {
				t.Fatal("临时 AST 被回填进 doc 状态")
			}
			rs.close()
			if cd.pf != nil {
				t.Errorf("rs.close() 后临时 AST 未释放（owned=%v）", cd.owned)
			}
			if len(rs.cache) != 0 {
				t.Errorf("rs.close() 后缓存未清空，仍有 %d 条", len(rs.cache))
			}
			if s.refSessionsOutstanding != 0 {
				t.Errorf("水位未归零：%d", s.refSessionsOutstanding)
			}
		})
	}
}

// TestAnchorBorrowedASTNotClosed 钉"只关自己借的树"：candDocFor 对**打开态**文档是直接借用常驻
// AST，owned 必须保持 false。本片把同一条函数请到了锚点侧（anchorDocFor→candDocFor），
// 所以这条不变量归本片守。
//
// 为什么直接调 candDocFor 而不绕 references：打开态 fixture 里唯一带语法错误的
// attrunclosed.php 每个标识符都只出现一次，而 typed_refs.go:250 把锚点自身那条 run 标 anchor 后
// continue，候选侧永远不会对该文档调 candDocFor——绕查询构造不出"借用的恰是带错常驻树"的场景。
// 白盒断言 + 语法诊断见证更直白：Close() 后 SyntaxErrors() 因 tree==nil 返回空（parse.go:36-47/82-89），
// 而 Decls/Members 是 Go 侧副本、关掉树照跑——这是 N5 早先翻不了红的原因（spec §6 N5）。
func TestAnchorBorrowedASTNotClosed(t *testing.T) {
	s, _, _ := fixtureServer(t)
	uri := ""
	for u := range s.docs {
		if filepath.Base(uriToPath(u)) == "attrunclosed.php" {
			uri = u
			break
		}
	}
	if uri == "" {
		t.Fatal("attrunclosed.php 未载入")
	}
	before := len(s.buildDiagnostics(uri))
	if before == 0 {
		t.Fatal("前提不成立：attrunclosed.php 没有语法诊断，见证失效（换 fixture 或登记为不可测）")
	}
	cd := s.candDocFor(uri)
	if cd == nil || cd.pf == nil {
		t.Fatal("打开态文档拿不到视图，探针失效")
	}
	if cd.owned {
		t.Errorf("打开态文档的常驻 AST 被标成 owned=true ⇒ refSession.close() 会去 Close 别人的树")
	}
	cd.release() // 借用方释放必须是 no-op
	if got := len(s.buildDiagnostics(uri)); got != before {
		t.Errorf("release() 之后语法诊断 %d→%d ⇒ 借来的常驻 AST 被 Close()", before, got)
	}
	if s.docs[uri].f == nil {
		t.Fatal("打开态文档的常驻 AST 指针被清掉")
	}
	// 经请求路径同样不得伤树：references 内部走 rs.cache→close() 排空
	if refs := s.references(uri, mustCursor(t, s, uri, "public function afterBroken\\(\\)", "afterBroken"), nil); len(refs) == 0 {
		t.Error("查询返回空，候选路径没跑起来")
	}
	if got := len(s.buildDiagnostics(uri)); got != before {
		t.Errorf("references 之后语法诊断 %d→%d", before, got)
	}
}

// mustCursor 把锚点声明名换成字节偏移（fixture 用 loadFull，偏移按常驻 src 算）。
func mustCursor(t *testing.T, s *Server, uri, find, at string) int {
	t.Helper()
	off, ok := cursorOffset(string(s.docs[uri].src), find, at, "")
	if !ok {
		t.Fatalf("锚点定位失败：%s in %s", find, filepath.Base(uriToPath(uri)))
	}
	return off
}

// TestAnchorClosedDeclarationUnchanged 钉对称性的另一半：声明锚在闭合态一直好使
// （declaredMemberHost 吃 FileIndex.Entries，不需要 AST），本片不得把它改坏。
// 断言口径是"闭合 == 打开"而不是写死命中数——写死数字会让后续无关改动误伤。
func TestAnchorClosedDeclarationUnchanged(t *testing.T) {
	sOpen, _, texts := fixtureServer(t)
	declOff, ok := cursorOffset(string(texts["memberdisc.php"]),
		"public function mdProbeMember\\(\\$x\\)", "mdProbeMember", "")
	if !ok {
		t.Fatal("声明锚定位失败")
	}
	uri := ""
	for u := range sOpen.docs {
		if filepath.Base(uriToPath(u)) == "memberdisc.php" {
			uri = u
			break
		}
	}
	if uri == "" {
		t.Fatal("memberdisc.php 未载入")
	}
	openRefs := anchorLines(sOpen.references(uri, declOff, nil), texts)

	sClosed, _, _ := fixtureServer(t)
	forceClosed(sClosed)
	uriC, _ := closedDocURI(t, sClosed, "memberdisc.php")
	closedRefs := anchorLines(sClosed.references(uriC, declOff, nil), texts)

	if len(openRefs) == 0 {
		t.Fatal("声明锚无结果，用例前提不成立")
	}
	if strings.Join(openRefs, ",") != strings.Join(closedRefs, ",") {
		t.Errorf("声明锚在闭合/打开态结果不同（本片不该动它）：\n  open  =%v\n  closed=%v", openRefs, closedRefs)
	}
	joined := strings.Join(openRefs, ",")
	for _, want := range []string{basisAnchor, basisTyped} {
		if !strings.Contains(joined, want) {
			t.Errorf("声明锚结果缺 basis=%s：%v", want, openRefs)
		}
	}
	if strings.Contains(joined, basisWholeWord) {
		t.Errorf("声明锚出现整词面落点，说明没进过滤器：%v", openRefs)
	}
}
