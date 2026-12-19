package lsp

// scan_warm_test.go —— 钉住 warm-cache 扫描路径（docs/spec-harness-consolidation.md §6）。
// 既有 SCAN 线流（TestScanRegressionOverWire）把 PHPLS_USERDIR 钉死在空 TempDir ⇒ 恒冷扫；
// cache_test.go 的 warm 用例只住合成语料 + 内部 API，真实 fixture 语料过线后的冷/热一致性
// 没有任何用例钉住。本测试补齐：同一批 SCAN 用例、同一个 PHPLS_USERDIR，连开两次线会话——
//   - "同一请求"的定义：同一方法（wireMethod 映射后）、同一靶 URI、同一字节位点换算出的
//     line/character、同一 params 构造（wireParams），仅进程会话与缓存温度不同；
//   - 判据：每个请求归一化结果（count/text/basenames/lines/labels 全字段、含顺序）
//     热会话必须与冷会话逐项相等——缓存丢项、串项、顺序漂移都会翻红；
//   - 温度自证哨兵：冷会话 s.warmScan 必须为 false 且缓存两文件已落盘；
//     热会话 s.warmScan 必须为 true。否则本测试什么都没测（两次都冷＝假绿），直接 Fatalf。
// 扫描态自证与线流同款：两次会话里靶 doc 都必须 !open && f==nil（warm 分支不许夹带 AST）。

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/jsonrpc"
	"github.com/web3d/phplsp-server/internal/positions"
)

// fingerprintScanReply 把一个线响应归一化成可跨会话对账的指纹（全字段，保序）。
func fingerprintScanReply(request string, sm resultSummary) string {
	return fmt.Sprintf("req=%s count=%d text=%q bases=%q lines=%q labels=%q",
		request, sm.count, sm.text, strings.Join(sm.basenames, ","),
		strings.Join(sm.lines, " ⏎ "), strings.Join(sm.labels, ","))
}

// runScanWireSession 对 fixtures 根开一次真实 stdio 线会话（零 didOpen，冷/热由缓存目录温度决定），
// 返回逐用例指纹表。cacheDir 为空则不设 PHPLS_USERDIR（本测试总是传非空）。
func runScanWireSession(t *testing.T, cases []cCase, absDir string,
	texts map[string][]byte, uriByFile map[string]string, label string) map[string]string {
	t.Helper()

	var in bytes.Buffer
	frameReq(&in, "1", "initialize", map[string]any{"rootUri": "file://" + absDir})
	frameNotify(&in, "initialized", map[string]any{})

	type pend struct {
		c   cCase
		id  string
		uri string
	}
	var pends []pend
	next := 10
	for _, c := range cases {
		supp, method := wireMethod(c.Request)
		if !supp {
			t.Fatalf("[%s] scan-case %s 的请求 %s 无线通道，warm 对账无法覆盖（先补 wireMethod 再跑本流）",
				label, c.ID, c.Request)
		}
		text := string(texts[c.File])
		if text == "" {
			t.Fatalf("[%s] scan-case %s fixture 缺失 %q", label, c.ID, c.File)
		}
		off, ok := cursorOffset(text, c.Find, c.At, c.Cursor)
		if !ok {
			t.Fatalf("[%s] scan-case %s 锚不到 %q/%q", label, c.ID, c.Find, c.At)
		}
		pos := positions.NewMapper([]byte(text)).ByteToPos(off)
		id := fmt.Sprintf("%d", next)
		next++
		frameReq(&in, id, method, wireParams(c, uriByFile[c.File], pos.Line, pos.Character))
		pends = append(pends, pend{c: c, id: id, uri: uriByFile[c.File]})
	}
	frameNotify(&in, "exit", nil)

	var out bytes.Buffer
	s := NewServer()
	if err := s.Serve(bytes.NewReader(in.Bytes()), &out); err != nil {
		t.Fatalf("[%s] Serve 失败: %v", label, err)
	}
	// 温度自证：哨兵塌了本测试即失去测量对象（两次都冷＝没测 warm；该冷却热＝缓存串台）。
	if (label == "warm") != s.warmScan {
		t.Fatalf("[%s] 缓存温度自证失败: warmScan=%v（cold 会话必须 false，warm 会话必须 true）", label, s.warmScan)
	}
	// 扫描态自证（与 TestScanRegressionOverWire 同款）：warm 分支同样只许挂轻态 doc。
	for _, p := range pends {
		d := s.docs[p.uri]
		if d == nil || d.open || d.f != nil {
			t.Fatalf("[%s] 非扫描态: %s (d==nil:%v open:%v f!=nil:%v)", label, p.uri, d == nil,
				d != nil && d.open, d != nil && d.f != nil)
		}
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
	out2 := map[string]string{}
	for _, p := range pends {
		f := frameByID(frames, p.id)
		if f == nil {
			t.Fatalf("[%s] %s 无响应帧", label, p.c.ID)
		}
		sm, ok := wireSummary(p.c.Request, resultOrErrorRaw(f), p.uri, texts)
		if !ok {
			t.Fatalf("[%s] %s 无线归一化通道", label, p.c.ID)
		}
		out2[p.c.ID] = fingerprintScanReply(p.c.Request, sm)
	}
	return out2
}

// TestScanWarmCacheConsistency：冷会话建缓存 → 同参数热会话重放，落点全字段必须一致。
func TestScanWarmCacheConsistency(t *testing.T) {
	cases := loadScanCases(t)
	if cases == nil {
		t.Skip("no cases.json（SCAN 流用例源已合并）")
	}
	cache := t.TempDir()
	t.Setenv("PHPLS_USERDIR", cache)

	absDir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string][]byte{}
	uriByFile := map[string]string{}
	for _, fp := range scanFixtureFiles(absDir) {
		src, err := os.ReadFile(fp)
		if err != nil || len(src) == 0 {
			continue
		}
		texts[filepath.Base(fp)] = src
		uriByFile[filepath.Base(fp)] = pathToURI(fp)
	}

	cold := runScanWireSession(t, cases, absDir, texts, uriByFile, "cold")
	// 冷会话必须真的把索引落了盘，否则热会话的 warmScan=true 无从发生、对账对象为空谈。
	for _, name := range []string{"index.json", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(cache, cacheKey(absDir), name)); err != nil {
			t.Fatalf("冷扫未落盘缓存 %s（warm 流未被钉住）：%v", name, err)
		}
	}
	warm := runScanWireSession(t, cases, absDir, texts, uriByFile, "warm")

	var pass, fail int
	var diffs []string
	for id, coldFp := range cold {
		warmFp, has := warm[id]
		if !has {
			fail++
			diffs = append(diffs, fmt.Sprintf("%s: warm 会话缺该用例结果", id))
			continue
		}
		if coldFp != warmFp {
			fail++
			diffs = append(diffs, fmt.Sprintf("%s:\n    cold=%s\n    warm=%s", id, trunc(coldFp), trunc(warmFp)))
		} else {
			pass++
		}
	}
	t.Logf("SCAN WARM WIRE: pass=%d fail=%d compared=%d", pass, fail, len(cold))
	for _, d := range diffs {
		t.Errorf("SCAN WARM 冷热不一致 %s", d)
	}
	if fail > 0 {
		t.Fatalf("scan warm-cache consistency: %d 处冷热不一致", fail)
	}
}
