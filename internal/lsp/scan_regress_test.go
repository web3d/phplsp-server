package lsp

// scan_regress_test.go —— SCAN 第三流：扫描态（d.f==nil）回归用例。
// 设计登记在 docs/spec-scan-mode-cases.md；合并接线在 docs/spec-harness-consolidation.md。要点：
//   - 用例与主流同居 testdata/cases.json，以 "noOpen": true 标记分流（文件合并、流不合并）；
//     本流只消费 noOpen 例，216 主流账目零扰动；
//   - 内部层用 loadLight 建第二会话，线层 initialize+initialized 真实冷扫、零 didOpen；
//   - 两套会话都带"扫描态自证哨兵"：证明靶 doc 确实 f==nil && !open，
//     否则本流会退化成又一次"对着已打开文档测扫描态"的假绿。
// 为什么必须有这条流：PANIC-FINDING（2026-12-18）的崩溃族只住扫描态，
// 而 fixtureServer/wire harness 全量 didOpen ⇒ 该族在 216 流里结构性不可见。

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

// scanFixtureFiles 是 SCAN 流的可见 fixture 面：主 fixtureFiles（顶层+vendor）∪ scan/ 子目录。
// 子目录刻意不被主 harness 的 fixtureFiles glob 到 ⇒ 216 流的 fixture 集零扰动（spec §2.3）。
func scanFixtureFiles(dir string) []string {
	out := fixtureFiles(dir)
	nested, _ := filepath.Glob(filepath.Join(dir, "scan", "*.php"))
	return append(out, nested...)
}

// loadAllCases 读并解析 testdata/cases.json（合并后两条流的唯一用例源）。
func loadAllCases(t *testing.T) []cCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "cases.json"))
	if err != nil {
		return nil
	}
	var cases []cCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

// loadScanCases 从合并后的 cases.json 里切出 SCAN 流域（noOpen==true 例）。
// 分流是路由而非跳过：主/线两流（regress_test.go / wire_regress_test.go）镜像排除同一集合，
// 两侧并集恒等于全文件且交集为空（见 TestCasesFilePartition 哨兵）。
func loadScanCases(t *testing.T) []cCase {
	t.Helper()
	cases := loadAllCases(t)
	if cases == nil {
		return nil
	}
	var out []cCase
	for _, c := range cases {
		if boolOf(c.NoOpen) {
			out = append(out, c)
		}
	}
	// 哨兵（spec §2.2 原语义保留）：SCAN 流里的每条用例必须显式 noOpen——
	// 由过滤构造保证，此处只做防回归 tripwire，缺了即测量面自身被改坏。
	for _, c := range out {
		if !boolOf(c.NoOpen) {
			t.Errorf("scan-case %s 缺 \"noOpen\": true（SCAN 流只表达扫描态用例）", c.ID)
		}
	}
	return out
}

// TestCasesFilePartition：合并（scan-cases.json → cases.json）后的账目闭合哨兵。
// 断言：①全文件 id 唯一；②SCAN 流域与主流流域（noOpen!=true）不交不漏；
// ③主流 216 例、SCAN 11 例的逐项对账锚（7 原例 + 4 typeDefinition 新增，spec-harness-consolidation §4）。
// 任何一侧总数漂移必须在这里先显形，而不是混进两条流的 pass/fail 里靠人眼对。
func TestCasesFilePartition(t *testing.T) {
	cases := loadAllCases(t)
	if cases == nil {
		t.Skip("no cases.json")
	}
	seen := map[string]bool{}
	var mainN, scanN int
	for _, c := range cases {
		if seen[c.ID] {
			t.Errorf("用例 id 重复: %s", c.ID)
		}
		seen[c.ID] = true
		if boolOf(c.NoOpen) {
			scanN++
		} else {
			mainN++
		}
	}
	// 基线哨兵：加用例必须同时改这里（改数即改口径，见 docs/spec-impact-exit.md §7.1 第 5 条）。
	// 252 ＝ 222（第七轮欠账清理后的主流）+ 24（$/phpls/impact 建片：四态归一、进袋 via、规则 A/B 与两条剪枝、
	//        guard 结构判定、宿主类内别表句柄拒收、注释行、N7 空参、未知键告警、scope 双条…）
	// 272 ＝ 267（impact 候选确定序 + live 出口 6 例）+ 5（impact 四类 miss 回归件：
	//        类 1 FQN 直构、类 2 子查询 rawsql 由 SQL 自身点名、类 3 跨行窗口、
	//        类 4 链首行存活、§3.2 落点取"语句内最早行"的长链形；靶 testdata/fixtures/impactmiss.php）
	// 275 ＝ 272 + 3（impact 禅道式表名常量回退通道：语句窗正控、六类负控守卫、
	//        带前缀查询走 logical 后缀；靶 testdata/fixtures/impactzt.php）
	if mainN != 275 {
		t.Errorf("主流（!noOpen）应恒为 275，实得 %d", mainN)
	}
	// 13 ＝ 12（7 原有 + 4 typeDefinition + 1 propscope 扫描态）+ 1（impact 扫描态同指纹）
	if scanN != 14 {
		t.Errorf("SCAN 流域（noOpen）应为 14（12 原有 + 1 impact + 1 live 扫描态），实得 %d", scanN)
	}
	t.Logf("SCAN cases partition: main=%d scan=%d total=%d", mainN, scanN, len(cases))
}

// scanFixtureServer 将全部 fixture 走 loadLight——生产冷扫对未 didOpen 文件的同一条路径：
// Parse→BuildFile→Close，docState 只留 FileIndex+src（f==nil）。
// uriByFile 按 basename 记载入时用的 URI（scan/ 子目录的文件也走这张表，主流程 c.File 只写 basename）。
func scanFixtureServer(t *testing.T) (*Server, string, map[string][]byte, map[string]string) {
	dir := filepath.Join("..", "..", "testdata", "fixtures")
	texts := map[string][]byte{}
	uriByFile := map[string]string{}
	s := NewServer()
	for _, fp := range scanFixtureFiles(dir) {
		src, err := os.ReadFile(fp)
		if err != nil || len(src) == 0 {
			continue
		}
		base := filepath.Base(fp)
		texts[base] = src
		uriByFile[base] = "file:///" + fp
		s.loadLight(uriByFile[base], src)
	}
	assertScanState(t, s)
	return s, dir, texts, uriByFile
}

// assertScanState 扫描态自证：本会话里任何 doc 带 AST 或带 open 标记，都说明"扫描态"
// 这个测量对象本身已经塌了（等价于又回到 216 流的开档口径）。
func assertScanState(t *testing.T, s *Server) {
	t.Helper()
	var uris []string
	for uri := range s.docs {
		uris = append(uris, uri)
	}
	sort.Strings(uris)
	for _, uri := range uris {
		d := s.docs[uri]
		if d.open || d.f != nil {
			t.Fatalf("scan server 非扫描态: %s open=%v f!=nil=%v", uri, d.open, d.f != nil)
		}
	}
	if len(uris) == 0 {
		t.Fatal("scan server 一个文档都没有，SCAN 流无测量对象")
	}
}

// TestScanRegressionCases：内部层 SCAN 流。复用主流的 runRequest/checkExpect 断言面，
// 只换会话（扫描态）与用例源（scan-cases.json）。
func TestScanRegressionCases(t *testing.T) {
	cases := loadScanCases(t)
	if cases == nil {
		t.Skip("no cases.json（SCAN 流用例源已合并）")
	}
	s, dir, texts, uriByFile := scanFixtureServer(t)

	var pass, fail, todo int
	var failedIDs []string
	for _, c := range cases {
		text := string(texts[c.File])
		if text == "" {
			t.Errorf("[scan/%s] fixture 缺失或为空 %q", c.ID, c.File)
			fail++
			continue
		}
		off, ok := cursorOffset(text, c.Find, c.At, c.Cursor)
		if !ok {
			t.Errorf("[scan/%s] 找不到定位 %q/%q", c.ID, c.File, c.Find)
			fail++
			continue
		}
		uri := uriByFile[c.File]
		// 哨兵补位：靶 URI 必须在扫描态会话里且无 AST（d==nil 会让请求合法空返回→假绿）。
		d := s.docs[uri]
		if d == nil || d.open || d.f != nil {
			t.Fatalf("[scan/%s] 靶 URI 不在扫描态: %s (d==nil:%v)", c.ID, uri, d == nil)
		}
		summary, handled := runRequest(s, c, uri, off, dir, texts)
		if !handled {
			todo++
			continue
		}
		ok2, why := checkExpect(c, summary, s, dir, texts, off, uri)
		if ok2 {
			pass++
		} else {
			fail++
			failedIDs = append(failedIDs, c.ID+" "+why)
			t.Errorf("SCAN FAIL [%s] req=%s: %s", c.ID, c.Request, why)
		}
	}
	// 前缀刻意含 "REGRESSION"，让 make regress 既有 grep（REGRESSION|WIRE:）直通显示本行（spec §4-A2）。
	t.Logf("SCAN REGRESSION: pass=%d fail=%d todo=%d total=%d", pass, fail, todo, len(cases))
	sort.Strings(failedIDs)
	if len(failedIDs) > 0 {
		t.Logf("first scan failures:\n  %s", strings.Join(failedIDs[:min(25, len(failedIDs))], "\n  "))
	}
	if fail > 0 || todo > 0 {
		t.Fatalf("scan regression (internal): %d failures, %d unhandled", fail, todo)
	}
}

// TestScanRegressionOverWire：线层 SCAN 流。真实 stdio——initialize(rootUri=fixtures 绝对路径)
// + initialized（触发 scanWorkspace 冷扫）+ 每用例一请求，**全程零 didOpen**。
// 与内部层共享用例源与断言面，堵"内部绿≠线绿"在扫描态侧的镜像复发。
func TestScanRegressionOverWire(t *testing.T) {
	cases := loadScanCases(t)
	if cases == nil {
		t.Skip("no cases.json（SCAN 流用例源已合并）")
	}
	// 冷扫隔离：缓存目录挪进 t.TempDir()，杜绝 warm 命中跳 Parse 的口径漂移（spec §2.4）。
	t.Setenv("PHPLS_USERDIR", t.TempDir())

	relDir := filepath.Join("..", "..", "testdata", "fixtures")
	absDir, err := filepath.Abs(relDir)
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
		uriByFile[filepath.Base(fp)] = pathToURI(fp) // 与 scanWorkspace 产出的 URI 逐字节同形
	}

	// 账目键名/顺序对齐 WIRE 主流（下游同构取数）；asserted+skipped+notLocated==totalCases。
	var pass, fail, skipped, notLocated int
	var failed, skippedDetail []string

	var in bytes.Buffer
	frameReq(&in, "1", "initialize", map[string]any{"rootUri": "file://" + absDir})
	frameNotify(&in, "initialized", map[string]any{})
	// 零 didOpen：靶文档只能由 scanWorkspace 冷扫进会话——这正是本流的存在意义。

	type pend struct {
		c   cCase
		id  string
		uri string
		off int
	}
	var pends []pend
	next := 10
	for _, c := range cases {
		supp, method := wireMethod(c.Request)
		if !supp {
			// 与 WIRE 主流同款身份哨兵（spec-harness-consolidation §5）：跳过必落原因码。
			code := wireSkipCode(c.Request)
			if code == "" {
				fail++
				failed = append(failed, fmt.Sprintf("[%s] 跳过无原因码（silence forbidden）request=%s", c.ID, c.Request))
				continue
			}
			skipped++
			skippedDetail = append(skippedDetail, fmt.Sprintf("%s(%s/%s)", c.ID, c.Request, code))
			t.Logf("SCAN WIRE: skip id=%s request=%s skipped=%s", c.ID, c.Request, code)
			continue
		}
		text := string(texts[c.File])
		if text == "" {
			notLocated++
			fail++
			failed = append(failed, fmt.Sprintf("[%s] fixture 缺失或为空 %q", c.ID, c.File))
			continue
		}
		off, ok := cursorOffset(text, c.Find, c.At, c.Cursor)
		if !ok {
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
	// 扫描态自证（线侧）：每个靶 URI 必须由冷扫进了 docs 且 f==nil && !open。
	// 若 rootUri/initialized 没接通，请求会打在"d==nil→合法空响应"上假绿，这里必须堵死。
	for _, p := range pends {
		d := s.docs[p.uri]
		if d == nil || d.open || d.f != nil {
			t.Fatalf("scan wire 非扫描态: %s (d==nil:%v open:%v)", p.uri, d == nil, d != nil && d.open)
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
	for _, p := range pends {
		f := frameByID(frames, p.id)
		if f == nil {
			fail++
			failed = append(failed, p.c.ID+" 无响应帧")
			continue
		}
		sm, ok := wireSummary(p.c.Request, resultOrErrorRaw(f), p.uri, texts)
		if !ok {
			fail++
			failed = append(failed, fmt.Sprintf("[%s] 无线归一化通道 [%s]", p.c.ID, p.c.Request))
			continue
		}
		good, why := checkExpect(p.c, sm, s, relDir, texts, p.off, p.uri)
		if good {
			pass++
		} else {
			fail++
			failed = append(failed, fmt.Sprintf("%s [scan %s] %s: %s", p.c.ID, p.c.Request, p.c.origin(), trunc(why)))
		}
	}
	if len(pends)+skipped+notLocated != len(cases) {
		fail++
		failed = append(failed, fmt.Sprintf("账目不闭合: asserted %d + skipped %d + notLocated %d ≠ totalCases %d",
			len(pends), skipped, notLocated, len(cases)))
	}
	if skipped != len(skippedDetail) { // 跳过身份哨兵，与 WIRE 主流同构（spec-harness-consolidation §5）
		fail++
		failed = append(failed, fmt.Sprintf("跳过哨兵破裂: skipped=%d ≠ 带码明细 %d 条", skipped, len(skippedDetail)))
	}
	// 前缀含 "WIRE"（同 SCAN REGRESSION 的理由，spec §4-A2）。本流暂无 xfail 用例，不留 xfail/xpass 键。
	t.Logf("SCAN WIRE: pass=%d fail=%d asserted=%d totalCases=%d skipped=%d notLocated=%d",
		pass, fail, len(pends), len(cases), skipped, notLocated)
	if len(skippedDetail) > 0 {
		t.Logf("SCAN WIRE skipped（结构性跳过，逐条）: %s", strings.Join(skippedDetail, " "))
	}
	for _, f := range failed {
		t.Errorf("SCAN WIRE FAIL %s", f)
	}
	if fail > 0 {
		t.Fatalf("scan wire regression: %d failures", fail)
	}
}
