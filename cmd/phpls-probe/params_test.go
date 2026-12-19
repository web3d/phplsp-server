package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web3d/phplsp-server/internal/jsonrpc"
)

// 本文件钉 docs/spec-probe-request-params.md 的验收面：
// probe 的 `query` 命令新增可选 `params`，在**标准位点方法**上浅合并进探针组装的请求体，
// 撞键不发送、逐命令报错点名两侧；非位点方法（workspace/symbol、didOpen、$/phpls/*）带非空
// params 一律挡下。最重要的一条不是"能发出去"，而是**不发出去的也发不出去**：
// 不带 params 的既有命令必须与改前逐字节同帧（T1），否则 A/B 的基线臂就不是基线臂了。

// --- 假对端：抓原始请求帧，按 id 回空结果 ---

// runAgainstPeer 在 os.Pipe 假对端上执行 runQueries，返回（stdout 的 JSON 行, 对端收到的帧体）。
//
// 假对端逐帧记账、有 id 就回 `result:[]`。runQueries 拿到最后一份响应时该帧早已入账
// （对端先记帧再写响应），故返回后读 frames 无需轮询。
func runAgainstPeer(t *testing.T, qs []query) ([]map[string]any, []string) {
	t.Helper()
	toProbeR, toProbeW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	fromProbeR, fromProbeW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var frames []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		in := jsonrpc.New(fromProbeR, nil)
		out := jsonrpc.New(nil, toProbeW)
		for {
			b, err := in.Read()
			if err != nil {
				return
			}
			mu.Lock()
			frames = append(frames, string(b))
			mu.Unlock()
			var f struct {
				ID json.RawMessage `json:"id"`
			}
			if json.Unmarshal(b, &f) != nil || len(f.ID) == 0 {
				continue // 通知不回帧
			}
			resp := append([]byte(`{"jsonrpc":"2.0","id":`), f.ID...)
			resp = append(resp, `,"result":[]}`...)
			if out.Write(resp) != nil {
				return
			}
		}
	}()
	p := newWireProbe(&exec.Cmd{}, fromProbeW, toProbeR)
	t.Cleanup(func() {
		_ = fromProbeR.Close()
		_ = toProbeR.Close()
	})
	var buf bytes.Buffer
	runQueries(p, qs, &buf)
	_ = fromProbeW.Close() // 假对端读到 EOF 即退出并关 done；probe 侧 reader 同理收摊
	<-done
	var lines []map[string]any
	for _, ln := range strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		if ln == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("stdout 出现非 JSON 行（数据面被污染）: %q: %v", ln, err)
		}
		lines = append(lines, m)
	}
	if len(lines) != len(qs) {
		t.Fatalf("stdout 行数 %d ≠ 命令数 %d（每命令恰一行的数据面契约破了）", len(lines), len(qs))
	}
	return lines, frames
}

func framesOf(frames []string, method string) []string {
	var out []string
	for _, f := range frames {
		if strings.Contains(f, `"method":"`+method+`"`) {
			out = append(out, f)
		}
	}
	return out
}

// paramsSection 从帧体里切出 "params":<json> 段的原始字节，用于逐字节对撞。
// 值按括号深度配平截取（串内大括号/转义引号都跳过），否则会把信封的收尾 `}` 一起带出来。
func paramsSection(t *testing.T, frame string) string {
	t.Helper()
	const key = `"params":`
	i := strings.Index(frame, key)
	if i < 0 {
		t.Fatalf("帧里没有 params 段: %s", frame)
	}
	rest := frame[i+len(key):]
	if rest == "" || rest[0] != '{' {
		// 非对象值（本片不该出现）：取到下一个逗号或帧尾前。
		if j := strings.IndexByte(rest, ','); j >= 0 {
			return rest[:j]
		}
		return strings.TrimSuffix(rest, "}")
	}
	depth, inStr, esc := 0, false, false
	for j := 0; j < len(rest); j++ {
		c := rest[j]
		if inStr {
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return rest[:j+1]
			}
		}
	}
	t.Fatalf("params 段不是配平的 JSON 对象: %s", frame)
	return ""
}

// --- T1：不带 params 的命令逐字节不变 ---

// TestPositionParamsByteIdentical 把"既有命令逐字节同今天"钉成断言而不是假设。
//
// 期望串是**独立复写**的旧字面量（HEAD main.go:485 与改前工作树 main.go:665-666 逐字同源：
// map[string]any{"textDocument":…{"uri":"file://"+q.File},"position":{"line","character"}}，
// json.Marshal 对 map 键按字典序排，id/jsonrpc/method/params 同法）——
// 实现若在缺省路径上多塞任何一个键、改任何一个键名，这条立刻红（spec §3 T1、负控 N4）。
func TestPositionParamsByteIdentical(t *testing.T) {
	qs := []query{
		{ID: "open1", Method: "textDocument/didOpen", File: "/x/A.php"},
		{ID: "refs", Method: "textDocument/references", File: "/x/A.php", Line: 5, Char: 20},
		{ID: "hover", Method: "textDocument/hover", File: "/x/B.php", Line: 0, Char: 3},
	}
	// didOpen 走真实读文件：给一个存在的源。
	dir := t.TempDir()
	src := filepath.Join(dir, "probe-bytes.php")
	if err := os.WriteFile(src, []byte("<?php\nclass ProbeBytes {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	qs[0].File = src

	_, frames := runAgainstPeer(t, qs)
	if len(frames) != 3 {
		t.Fatalf("帧数 = %d，期望 3（didOpen 通知 + 2 请求）: %v", len(frames), frames)
	}
	wantRefs := `{"position":{"character":20,"line":5},"textDocument":{"uri":"file:///x/A.php"}}`
	wantHover := `{"position":{"character":3,"line":0},"textDocument":{"uri":"file:///x/B.php"}}`
	if got := paramsSection(t, frames[1]); got != wantRefs {
		t.Errorf("references 帧的 params 段变了:\n got %s\nwant %s", got, wantRefs)
	}
	if got := paramsSection(t, frames[2]); got != wantHover {
		t.Errorf("hover 帧的 params 段变了:\n got %s\nwant %s", got, wantHover)
	}
	// 整帧（含信封键序）也钉死一条，证明外层组装同样没漂。didOpen 是通知不占 id，
	// 故 refs 的 id 仍是 "1"——这同时钉住"通知不得消耗请求计数"这条既有行为。
	want := `{"id":"1","jsonrpc":"2.0","method":"textDocument/references","params":` + wantRefs + `}`
	if frames[1] != want {
		t.Errorf("整帧不等：\n got %s\nwant %s", frames[1], want)
	}
}

// fakeLSPServerSrc 是一个最小假 server：把收到的每一帧体原样记进日志，按 id 回 `result:[]`。
// 只为一个目的——让**改前与改后两个真二进制**把同一批不带 params 的命令发到同一假对端，
// 请求帧日志逐字节对撞（spec §3 T1 的二进制级半边；单元级半边是上一条）。
const fakeLSPServerSrc = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

func main() {
	// probe 的 start() 起 server 时不传命令行参数，日志路径走环境变量（由测试注入到 probe，
	// probe 再原样继承给 server 子进程）。
	logPath := os.Getenv("FAKE_WIRE_LOG")
	if logPath == "" {
		logPath = os.DevNull
	}
	lf, err := os.Create(logPath)
	if err != nil {
		panic(err)
	}
	defer lf.Close()
	r := bufio.NewReader(os.Stdin)
	w := bufio.NewWriter(os.Stdout)
	for {
		clen := 0
		for {
			ln, err := r.ReadString('\n')
			if err != nil {
				return
			}
			ln = strings.TrimRight(ln, "\r\n")
			if ln == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(ln), "content-length:") {
				clen, _ = strconv.Atoi(strings.TrimSpace(ln[len("content-length:"):]))
			}
		}
		body := make([]byte, clen)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		fmt.Fprintf(lf, "%s\n", body)
		_ = lf.Sync()
		var f map[string]json.RawMessage
		_ = json.Unmarshal(body, &f)
		method := strings.Trim(string(f["method"]), "\"")
		if method == "exit" || method == "shutdown" {
			return
		}
		if id := f["id"]; len(id) > 0 {
			resp := "{\"jsonrpc\":\"2.0\",\"id\":" + string(id) + ",\"result\":[]}"
			fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(resp), resp)
			_ = w.Flush()
		}
	}
}
`

// buildFakeLSPServer 把上面的假 server 编成可执行文件（独立临时 module，只用标准库）。
func buildFakeLSPServer(t *testing.T) string {
	t.Helper()
	goBin := goBinary(t)
	dir := filepath.Join(t.TempDir(), "fakesrv")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module fakesrv\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(fakeLSPServerSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "fakesrv")
	cmd := exec.Command(goBin, "build", "-o", bin, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("编译假 server 失败: %v\n%s", err, out)
	}
	return bin
}

func goBinary(t *testing.T) string {
	t.Helper()
	if g := runtime.GOROOT(); g != "" {
		if p := filepath.Join(g, "bin", "go"); fileExists(p) {
			return p
		}
	}
	return "go"
}

// TestProbeOldNewWireBytesIdentical 跨二进制逐字节对撞：同一批不带 params 的命令
// 分别交给改前二进制（基线快照）与当前树新编译的二进制，两边发给假 server 的帧日志必须全等。
//
// 基线快照缺失时跳过（保持套件自洽）；它的存在与来源记录在
// testdata/agent/results/2026-12-18-probe-params/。
func TestProbeOldNewWireBytesIdentical(t *testing.T) {
	const beforeBin = "/tmp/probeparams-probe-before"
	if !fileExists(beforeBin) {
		t.Skipf("缺少基线二进制 %s（开工时的 /tmp 快照），跨二进制对撞降级为 TestPositionParamsByteIdentical", beforeBin)
	}
	goBin := goBinary(t)
	repo := repoRootForTest(t)
	newProbe := filepath.Join(t.TempDir(), "phpls-probe-new")
	bcmd := exec.Command(goBin, "build", "-o", newProbe, "./cmd/phpls-probe")
	bcmd.Dir = repo
	if out, err := bcmd.CombinedOutput(); err != nil {
		t.Fatalf("编译当前树 probe 失败: %v\n%s", err, out)
	}
	fakeSrv := buildFakeLSPServer(t)

	root := t.TempDir()
	src := filepath.Join(root, "ProbeSame.php")
	if err := os.WriteFile(src, []byte("<?php\nclass ProbeSame { public function mdSame() {}\n public function useIt() { $s = new ProbeSame(); return $s->mdSame(); } }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmds := fmt.Sprintf(`[
 {"id":"open1","method":"textDocument/didOpen","file":%q},
 {"id":"sym","method":"workspace/symbol","query":"Probe"},
 {"id":"refs","method":"textDocument/references","file":%q,"line":1,"character":22},
 {"id":"mem","method":"$/phpls/members","query":"{\"name\":\"ProbeSame\"}"}
]`, src, src)
	cmdFile := filepath.Join(t.TempDir(), "cmds.json")
	if err := os.WriteFile(cmdFile, []byte(cmds), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(probeBin, cache, log string) string {
		t.Helper()
		cmd := exec.Command(probeBin, "query", "--root", root, "--server", fakeSrv, "--cache", cache, "--file", cmdFile)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		cmd.Env = append(os.Environ(), "FAKE_WIRE_LOG="+log)
		done := make(chan error, 1)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%s 退出非零: %v\nstderr: %s", probeBin, err, stderr.String())
			}
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatalf("%s 30s 未退出", probeBin)
		}
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	logBefore := filepath.Join(t.TempDir(), "before.wire")
	logAfter := filepath.Join(t.TempDir(), "after.wire")
	gotBefore := run(beforeBin, filepath.Join(t.TempDir(), "c1"), logBefore)
	gotAfter := run(newProbe, filepath.Join(t.TempDir(), "c2"), logAfter)
	if gotBefore != gotAfter {
		t.Errorf("不带 params 的命令在改前/改后二进制间帧日志不逐字节相等：\n--- before ---\n%s\n--- after ---\n%s", gotBefore, gotAfter)
	}
	// 顺带证明对撞的不是两条空日志。
	if !strings.Contains(gotBefore, "textDocument/references") {
		t.Fatalf("假 server 没记到 references 帧，对撞无意义:\n%s", gotBefore)
	}
}

// --- T2：浅合并形状 ---

func TestPositionParamsMerge(t *testing.T) {
	// params 值走 RawMessage：命令里写的字节原样进帧，不经 float64 重编码。
	qs := []query{{
		ID: "rn", Method: "textDocument/rename", File: "/z.php", Line: 2, Char: 4,
		Params: map[string]json.RawMessage{
			"_phpls":  json.RawMessage(`{"scope":"first"}`),
			"context": json.RawMessage(`{"includeDeclaration":true}`),
			"newName": json.RawMessage(`"alpha"`),
			"count":   json.RawMessage(`1e2`),
		},
	}}
	_, frames := runAgainstPeer(t, qs)
	if len(frames) != 1 {
		t.Fatalf("帧数 = %d，期望 1: %v", len(frames), frames)
	}
	// 顶层键字典序：_phpls < context < count < newName < position < textDocument。
	want := `{"_phpls":{"scope":"first"},"context":{"includeDeclaration":true},"count":1e2,"newName":"alpha","position":{"character":4,"line":2},"textDocument":{"uri":"file:///z.php"}}`
	if got := paramsSection(t, frames[0]); got != want {
		t.Errorf("合并后的 params 段不等：\n got %s\nwant %s", got, want)
	}
	// 走真实 JSON 入口（模拟命令文件里带空格的原始值）：解码→再编码后仍为紧凑原形。
	var decoded []query
	raw := `[{"id":"a","method":"textDocument/references","file":"/a.php","line":1,"character":2,"params":{"_phpls": {"scope": "first"}}}]`
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatal(err)
	}
	_, frames2 := runAgainstPeer(t, decoded)
	if len(frames2) != 1 || !strings.Contains(paramsSection(t, frames2[0]), `"_phpls":{"scope":"first"}`) {
		t.Errorf("命令文件里的 params 未原样（紧凑化）进帧: %v", frames2)
	}
}

// --- T3：端到端（真 server）——请求侧过滤经 probe 可达 ---

// buildProbeScopeWorkspace 生成一方声明+调用与 vendor 依赖域调用点的临时工作区
// （形状镜像 testdata/fixtures/memberscope.php + vendor/memberscopedep.php；
// 按工单边界**不在 testdata/ 下新增文件**，全部落在 t.TempDir()）。
func buildProbeScopeWorkspace(t *testing.T) (root, host, dep string, line, char int) {
	t.Helper()
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "vendor", "acme"), 0o755); err != nil {
		t.Fatal(err)
	}
	host = filepath.Join(root, "app", "ProbeScopeHost.php")
	dep = filepath.Join(root, "vendor", "acme", "ProbeScopeDep.php")
	hostSrc := `<?php
namespace PP\ProbeFilter;

class ProbeScopeHost
{
    public function mdProbeParam($x) { return 'probeDecl'; }

    public function firstPartyUse()
    {
        $h = new ProbeScopeHost();
        return $h->mdProbeParam(7);
    }
}
`
	depSrc := `<?php
namespace PP\VendorStub;

class ProbeScopeDep
{
    public function callHost()
    {
        $v = new \PP\ProbeFilter\ProbeScopeHost();
        return $v->mdProbeParam(9);
    }
}
`
	if err := os.WriteFile(host, []byte(hostSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dep, []byte(depSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	// 锚点就地算（0 基行/列，声明行上的 mdProbeParam），fixture 形状一改就红而不是漂到别处命中。
	for i, ln := range strings.Split(hostSrc, "\n") {
		if j := strings.Index(ln, "mdProbeParam"); j >= 0 && strings.Contains(ln, "function mdProbeParam") {
			return root, host, dep, i, j
		}
	}
	t.Fatal("host fixture 里找不到声明锚点")
	return
}

func TestProbeParamsScopeFilterEndToEnd(t *testing.T) {
	serverBin := buildServerBinary(t)
	root, host, dep, line, char := buildProbeScopeWorkspace(t)
	vendorURI := "file://" + dep

	p, err := start(serverBin, root, filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatalf("起 server 失败: %v", err)
	}
	t.Cleanup(func() {
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		_ = p.cmd.Wait()
	})
	if _, _, err := p.call("initialize", map[string]any{"rootUri": "file://" + root}); err != nil {
		t.Fatalf("initialize 失败: %v", err)
	}
	if err := p.notify("initialized", nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.call("workspace/symbol", map[string]any{"query": "Probe"}); err != nil {
		t.Fatalf("预热栅栏失败: %v", err)
	}

	refs := func(id string, params map[string]json.RawMessage) query {
		return query{ID: id, Method: "textDocument/references", File: host, Line: line, Char: char, Params: params}
	}
	qs := []query{
		{ID: "open1", Method: "textDocument/didOpen", File: host},
		{ID: "open2", Method: "textDocument/didOpen", File: dep},
		refs("refs-all", nil),
		refs("refs-first", map[string]json.RawMessage{"_phpls": json.RawMessage(`{"scope":"first"}`)}),
		{ID: "rn", Method: "textDocument/rename", File: host, Line: line, Char: char,
			Params: map[string]json.RawMessage{"newName": json.RawMessage(`"mdRenamed"`)}},
		{ID: "rn-scoped", Method: "textDocument/rename", File: host, Line: line, Char: char,
			Params: map[string]json.RawMessage{
				"newName": json.RawMessage(`"mdRenamed2"`),
				"_phpls":  json.RawMessage(`{"scope":"first"}`),
			}},
	}
	var buf bytes.Buffer
	runQueries(p, qs, &buf)
	if strings.Contains(buf.String(), "# probe drain") {
		t.Fatal("drain 记账漏进数据面（stdout）——spec §2.5 的数据面纪律破了")
	}
	byID := map[string]map[string]any{}
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != len(qs) {
		t.Fatalf("stdout 行数 %d ≠ 命令数 %d", len(lines), len(qs))
	}
	for _, ln := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("数据面出现非 JSON 行: %q", ln)
		}
		byID[m["id"].(string)] = m
	}

	locCount := func(id string) (int, bool, string) {
		m, ok := byID[id]
		if !ok {
			t.Fatalf("结果行缺失: %s", id)
		}
		if e, has := m["error"]; has {
			t.Fatalf("%s 返回错误: %v", id, e)
		}
		var locs []struct {
			URI string `json:"uri"`
		}
		raw, _ := json.Marshal(m["result"])
		if err := json.Unmarshal(raw, &locs); err != nil {
			t.Fatalf("%s 结果不是 Location[]: %s", id, raw)
		}
		n := 0
		hasVendor := false
		for _, l := range locs {
			n++
			if l.URI == vendorURI {
				hasVendor = true
			}
		}
		return n, hasVendor, string(raw)
	}

	// 基线臂：3 个落点，vendor 在。
	all, allVendor, allRaw := locCount("refs-all")
	if all != 3 || !allVendor {
		t.Fatalf("refs-all = %d hits（vendor=%v），期望 3 且含 vendor: %s", all, allVendor, allRaw)
	}
	// 过滤臂：更少，且 vendor 不在——本片存在的意义就是这两行能同时成立。
	first, firstVendor, firstRaw := locCount("refs-first")
	if first >= all {
		t.Fatalf("带 params._phpls.scope=first 的 hits (%d) 没有比不带 (%d) 少 ⇒ probe 根本没把键发出去", first, all)
	}
	if first != 2 || firstVendor {
		t.Fatalf("refs-first = %d hits（vendor=%v），期望 2 且无 vendor: %s", first, firstVendor, firstRaw)
	}
	t.Logf("端到端: refs-all=%d(含vendor) refs-first=%d(无vendor)", all, first)

	// rename 经 params 拿到 newName，且绝不受 scope 键影响（服务端红线，见 spec §2.6）。
	editsOf := func(id string) (int, bool) {
		m := byID[id]
		if e, has := m["error"]; has {
			t.Fatalf("%s 返回错误（rename 通道没打通?）: %v", id, e)
		}
		var we struct {
			Changes map[string]json.RawMessage `json:"changes"`
		}
		raw, _ := json.Marshal(m["result"])
		if err := json.Unmarshal(raw, &we); err != nil {
			t.Fatalf("%s 结果不是 WorkspaceEdit: %s", id, raw)
		}
		n, hasVendor := 0, false
		for u, edits := range we.Changes {
			if u == vendorURI {
				hasVendor = true
			}
			var arr []json.RawMessage
			if err := json.Unmarshal(edits, &arr); err != nil {
				t.Fatal(err)
			}
			n += len(arr)
		}
		return n, hasVendor
	}
	n1, v1 := editsOf("rn")
	if n1 != 3 || !v1 {
		t.Fatalf("rename(newName via params) edits=%d vendor=%v，期望 3 且含 vendor", n1, v1)
	}
	n2, v2 := editsOf("rn-scoped")
	if n2 != 3 || !v2 {
		t.Fatalf("rename 带 _phpls.scope=first 后 edits=%d vendor=%v，期望仍 3 含 vendor（rename 绝不过滤）", n2, v2)
	}
}

// --- T4：撞键报错、不发送、点名两侧 ---

func TestPositionParamsCollisionFailsLoudly(t *testing.T) {
	qs := []query{
		{ID: "c1", Method: "textDocument/references", File: "/a.php", Line: 1, Char: 2,
			Params: map[string]json.RawMessage{"position": json.RawMessage(`{"line":9,"character":9}`)}},
		{ID: "c2", Method: "textDocument/references", File: "/a.php", Line: 1, Char: 2},
		{ID: "c3", Method: "textDocument/references", File: "/a.php", Line: 3, Char: 4,
			Params: map[string]json.RawMessage{
				"textDocument": json.RawMessage(`{"uri":"file:///evil"}`),
				"position":     json.RawMessage(`{"line":9,"character":9}`),
			}},
	}
	lines, frames := runAgainstPeer(t, qs)

	errOf := func(i int) string {
		e, ok := lines[i]["error"]
		if !ok {
			t.Fatalf("命令 %v 没有 error 字段（撞键被静默放过了）: %v", lines[i]["id"], lines[i])
		}
		return fmt.Sprint(e)
	}
	msg1 := errOf(0)
	// 点名两侧：params 侧、探针组装侧、具体键名、以及"没发送"这个事实；
	// 并同时排除覆盖与丢弃两种静默。
	for _, tok := range []string{"params", "探针组装字段", `"position"`, "未发送", "不覆盖", "丢弃"} {
		if !strings.Contains(msg1, tok) {
			t.Errorf("撞键错误没点名 %s（负控 N3）: %s", tok, msg1)
		}
	}
	msg3 := errOf(2)
	iPos, iTd := strings.Index(msg3, `"position"`), strings.Index(msg3, `"textDocument"`)
	if iPos < 0 || iTd < 0 {
		t.Errorf("双撞键只报了一半: %s", msg3)
	} else if iPos > iTd {
		t.Errorf("撞键清单未排序（同一命令文件重复跑会报不同句子）: %s", msg3)
	}
	if lines[1]["error"] != nil {
		t.Errorf("无 params 的后续命令被连坐了: %v", lines[1])
	}

	// 最关键的一条：c1/c3 的帧**根本没出现在线上**——只有 c2 一条 references。
	refs := framesOf(frames, "textDocument/references")
	if len(refs) != 1 {
		t.Fatalf("references 帧数 = %d，期望 1（撞键命令不得发送）: %v", len(refs), refs)
	}
	for _, f := range frames {
		if strings.Contains(f, "file:///evil") {
			t.Fatalf("params 里的 textDocument 泄漏到了线上: %s", f)
		}
	}
	// c2 用的 id 与今天同款计数（c1/c3 未消耗 id 不影响：它们没走到 call）。
	if !strings.Contains(refs[0], `"id":"1"`) {
		t.Errorf("唯一发出的帧 id 异常: %s", refs[0])
	}
}

// --- T5：非位点方法带 params ⇒ 挡下；params:{} ⇒ 等价于不带 ---

func TestParamsRejectedOnNonPositionMethods(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "probe-rej.php")
	if err := os.WriteFile(src, []byte("<?php\nclass ProbeRej {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pj := map[string]json.RawMessage{"_phpls": json.RawMessage(`{"scope":"first"}`)}
	qs := []query{
		{ID: "sym-rej", Method: "workspace/symbol", Query: "a", Params: pj},
		{ID: "mem-rej", Method: "$/phpls/members", Query: `{"name":"X"}`, Params: pj},
		{ID: "open-rej", Method: "textDocument/didOpen", File: src, Params: pj},
		{ID: "sym-empty", Method: "workspace/symbol", Query: "a", Params: map[string]json.RawMessage{}},
		{ID: "mem-empty", Method: "$/phpls/members", Query: `{"name":"X"}`, Params: map[string]json.RawMessage{}},
		{ID: "open-ok", Method: "textDocument/didOpen", File: src},
	}
	lines, frames := runAgainstPeer(t, qs)
	for i, wantMethod := range []string{"workspace/symbol", "$/phpls/members", "textDocument/didOpen"} {
		e, ok := lines[i]["error"]
		if !ok {
			t.Fatalf("%s 带 params 竟然放行（负控 N5）: %v", wantMethod, lines[i])
		}
		if !strings.Contains(fmt.Sprint(e), wantMethod) || !strings.Contains(fmt.Sprint(e), "不接受 params") {
			t.Errorf("拒绝错误没点名方法与规则: %v", e)
		}
	}
	// 挡下的三条必须一帧不发：帧里只剩空 params 放行的两条请求 + 一条 didOpen 通知。
	if len(frames) != 3 {
		t.Fatalf("帧数 = %d，期望 3（被挡的三条不得发送）: %v", len(frames), frames)
	}
	syms := framesOf(frames, "workspace/symbol")
	if len(syms) != 1 || paramsSection(t, syms[0]) != `{"query":"a"}` {
		t.Errorf("params:{} 的 workspace/symbol 与不带时不同帧: %v", syms)
	}
	mems := framesOf(frames, "$/phpls/members")
	if len(mems) != 1 || paramsSection(t, mems[0]) != `{"name":"X"}` {
		t.Errorf("params:{} 的 members 与不带时不同帧: %v", mems)
	}
	if lines[5]["ok"] != true {
		t.Errorf("didOpen（不带 params）应照常成功: %v", lines[5])
	}
}
