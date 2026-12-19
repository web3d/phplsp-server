package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/web3d/phplsp-server/internal/jsonrpc"
)

// 本文件钉的是 probe 读侧的一条硬要求：**从对端活着的第一秒起就要一直读它的 stdout**。
//
// 为什么值得单独一套测试：A/B 与金标打分都只从 `query` 取数，而 `query` 最常见的命令集形状就是
// "先把整个仓库 didOpen 预热，再统一问"。server 每收一条 didOpen 就同步推一帧
// publishDiagnostics（internal/lsp/server.go 的 onDidOpen → publishDiagnostics），
// 约 320 条通知就能把 64 KiB 管道灌满：server 停在 write(1) 上不再读 stdin，
// probe 反过来卡在写 stdin——双向无超时死锁。
// 实测两种现场：legacy-cms 语料留下 482 行 broken pipe（卡点 open#318）；小语料那次
// **一行错误都没有**，只是再也不动了（卡点 open#460）。后者更危险：结果文件缺了后半截，
// 前半截看着完全正常，拿它算召回就是编故事。详见 docs/spec-probe-stdio-drain.md §1。

const (
	floodOpens    = 600 // >500（工单要求）且远超 spec §1.3 实测的 322 帧管道饱和点
	floodWatchdog = 20 * time.Second
)

// TestProbeSurvivesNotificationFlood 端到端：真实 server 二进制 + 600 条连续 didOpen 通知
// 必须全部写完，随后一条 hover 必须正常返回。
//
// 这条就是本缺陷的回归测试：不修则 notify 卡死在写 stdin 上，20 s 看门狗翻红并直接点名
// "管道饱和互锁"（而不是等 go test 默认 10 分钟超时撞死——那种红看不出是谁在等谁）。
func TestProbeSurvivesNotificationFlood(t *testing.T) {
	serverBin := buildServerBinary(t)
	root, files := buildFloodWorkspace(t, floodOpens)

	p, err := start(serverBin, root, filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatalf("起 server 失败: %v", err)
	}
	t.Cleanup(func() {
		// 不用 p.close()：卡死场景下 notify("exit") 自己就会堵住，清理路径必须无条件生效。
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		_ = p.cmd.Wait()
	})

	if _, _, err := p.call("initialize", map[string]any{"rootUri": "file://" + root}); err != nil {
		t.Fatalf("initialize 失败: %v", err)
	}
	if err := p.notify("initialized", nil); err != nil {
		t.Fatalf("initialized 失败: %v", err)
	}
	if _, _, err := p.call("workspace/symbol", map[string]any{"query": "Drain"}); err != nil {
		t.Fatalf("预热（冷扫栅栏）失败: %v", err)
	}

	// 洪泛阶段：只发通知、一次都不读——正是踩坑的那条路（notify 设计上不取响应）。
	done := make(chan error, 1)
	go func() {
		for i, f := range files {
			src, err := os.ReadFile(f)
			if err != nil {
				done <- fmt.Errorf("读 fixture %d 失败: %w", i, err)
				return
			}
			if err := p.notify("textDocument/didOpen", map[string]any{
				"textDocument": map[string]any{
					"uri": "file://" + f, "languageId": "php", "version": 1, "text": string(src),
				},
			}); err != nil {
				done <- fmt.Errorf("第 %d 条 didOpen 通知失败: %w", i, err)
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("didOpen 洪泛失败: %v", err)
		}
	case <-time.After(floodWatchdog):
		t.Fatalf("连发 %d 条 didOpen 后 %v 内没写完 ⇒ stdio 管道饱和互锁复发："+
			"server 停在写 publishDiagnostics、probe 停在写 stdin（spec §2）", floodOpens, floodWatchdog)
	}

	// 后续请求必须照旧正常：证明卡点不是"慢"，也证明读侧交接没把请求链路弄坏。
	target := files[0]
	line, char := hoverAnchor(t, target)
	res, dt, err := p.call("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": "file://" + target},
		"position":     map[string]any{"line": line, "character": char},
	})
	if err != nil {
		t.Fatalf("洪泛后的 hover 失败（连接未恢复）: %v", err)
	}
	if len(res) == 0 {
		// server 对"查不到"直接把 result 键省掉（jsonrpc response.Result 带 omitempty），
		// 空帧就是 miss：先把它报成"锚点没命中"，别让它伪装成 JSON 语法错。
		t.Fatalf("hover 返回空结果 ⇒ 锚点未命中（line=%d char=%d），测试自身的锚点算错了", line, char)
	}
	var hv struct {
		Contents struct {
			Kind  string `json:"kind"`
			Value string `json:"value"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(res, &hv); err != nil {
		t.Fatalf("hover 结果不是预期 JSON 对象（读侧可能错位一格）: %v / %s", err, res)
	}
	if !strings.Contains(hv.Contents.Value, "property n") || !strings.Contains(hv.Contents.Value, "DrainHandle0000") {
		t.Fatalf("hover 内容不像话，读侧可能错位了一格: %q", hv.Contents.Value)
	}
	t.Logf("hover ok ms=%d value=%q", dt.Milliseconds(), hv.Contents.Value)

	// 反证：这 600 帧是**被读掉的**，不是 server 恰好没推。
	// 顺序是确定的：hover 的响应是 server 最后写的一帧，reader 又是单 goroutine 串行记账，
	// 所以调用方拿到响应时，前面 600 条通知必然已计入 notes。
	notes, nbytes, orphans, bads := p.drained()
	if got := notes["textDocument/publishDiagnostics"]; got != floodOpens {
		t.Fatalf("publishDiagnostics 记账 = %d，期望 %d（每个 didOpen 恰好推一条）", got, floodOpens)
	}
	if nbytes <= 0 {
		t.Fatalf("通知字节记账 = %d，期望 >0", nbytes)
	}
	if orphans != 0 || bads != 0 {
		t.Fatalf("读侧出现孤儿响应/坏帧（分类判据漂了）: orphan=%d bad=%d", orphans, bads)
	}
	t.Logf("drain 记账: notifications=%d bytes=%d", notes["textDocument/publishDiagnostics"], nbytes)
}

// TestProbeDrainsWhilePeerBlocksOnWrite 用两条真 OS 管道复刻同一形状，不依赖 server 二进制：
// 假对端像真 server 那样"读一帧、推一条通知"，且从不读 probe 的输出面之外的东西——
// 它的写侧一旦灌满就停住不再读，只有 probe 的常驻 reader 在动，双方才解得开。
//
// 为什么还要这条：端到端那条要编译 + 冷扫，几秒起步；这条毫秒级，
// 是"reader goroutine 没起来 / 起来就退"这类回归的快哨。
func TestProbeDrainsWhilePeerBlocksOnWrite(t *testing.T) {
	const n = 1500 // 1500×204 B ≈ 300 KiB，远超单条管道 64 KiB：不 drain 必死

	toProbeR, toProbeW, err := os.Pipe() // 对端 → probe
	if err != nil {
		t.Fatal(err)
	}
	fromProbeR, fromProbeW, err := os.Pipe() // probe → 对端
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = toProbeW.Close()
		_ = fromProbeW.Close()
		_ = toProbeR.Close()
		_ = fromProbeR.Close()
	})

	// 假对端：读 probe 的每一帧，回推一条 publishDiagnostics；写满就阻塞（这正是 server 的行为）。
	go func() {
		in := jsonrpc.New(fromProbeR, nil)
		out := jsonrpc.New(nil, toProbeW)
		for i := 0; i < n; i++ {
			if _, err := in.Read(); err != nil {
				return
			}
			body := fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/publishDiagnostics",`+
				`"params":{"uri":"file:///tmp/probe-drain-%04d.php","diagnostics":[]}}`, i)
			if err := out.Write([]byte(body)); err != nil {
				return
			}
		}
	}()

	p := newWireProbe(&exec.Cmd{}, fromProbeW, toProbeR)

	done := make(chan error, 1)
	go func() {
		for i := 0; i < n; i++ {
			if err := p.notify("textDocument/didOpen", map[string]any{
				"textDocument": map[string]any{
					"uri":        fmt.Sprintf("file:///tmp/probe-drain-%04d.php", i),
					"languageId": "php", "version": 1, "text": "<?php\nclass C\n",
				},
			}); err != nil {
				done <- fmt.Errorf("第 %d 条通知失败: %w", i, err)
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("通知洪泛失败: %v", err)
		}
	case <-time.After(floodWatchdog):
		t.Fatalf("probe 未在 %v 内写完 %d 条通知 ⇒ 常驻 reader 没有在消费对端 stdout", floodWatchdog, n)
	}
	waitDrained(t, p, n)
}

// TestProbeReaderFailureWakesWaiters 钉 spec §4.4：连接死了，在飞等待者必须被唤醒并拿到死因，
// 之后的调用要快速失败，而不是再挂 20 秒。删掉 failAll 的广播那段就退回"换个姿势永挂"。
func TestProbeReaderFailureWakesWaiters(t *testing.T) {
	toProbeR, toProbeW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	fromProbeR, fromProbeW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = fromProbeW.Close()
		_ = toProbeR.Close()
		_ = fromProbeR.Close()
	})

	p := newWireProbe(&exec.Cmd{}, fromProbeW, toProbeR)

	// 在飞请求：对端先收下帧、故意不作答，然后直接断流（模拟 server 崩溃 ⇒ EOF）。
	got := make(chan error, 1)
	go func() {
		_, _, err := p.call("textDocument/hover", map[string]any{})
		got <- err
	}()
	if _, err := jsonrpc.New(fromProbeR, nil).Read(); err != nil {
		t.Fatalf("对端读请求帧失败: %v", err)
	}
	if err := toProbeW.Close(); err != nil {
		t.Fatalf("关闭 server→probe 流失败: %v", err)
	}
	select {
	case err := <-got:
		if err == nil {
			t.Fatal("连接已死但 call 返回了成功——死因没派给在飞等待者")
		}
		t.Logf("在飞等待者拿到死因: %v", err)
	case <-time.After(floodWatchdog):
		t.Fatal("在飞等待者未被唤醒：reader 终止时没广播死因（spec §4.4）")
	}

	// 死因要传染：后续 call / notify 立即失败，不再往死管道里灌。
	callErr := make(chan error, 1)
	go func() {
		_, _, err := p.call("textDocument/hover", map[string]any{})
		callErr <- err
	}()
	select {
	case err := <-callErr:
		if err == nil {
			t.Fatal("连接已死，后续 call 竟返回成功")
		}
	case <-time.After(floodWatchdog):
		t.Fatal("连接已死，后续 call 仍在等待（粘性错误没生效）")
	}
	if err := p.notify("textDocument/didOpen", map[string]any{}); err == nil {
		t.Fatal("连接已死，notify 竟返回无错")
	}
}

// --- 辅助 ---

// buildServerBinary 现编一个真实 phpls-server。
// 为什么不用预置二进制：那测的是某个历史快照；本片要钉的是"当前树编出来的 server
// 会把 didOpen 洪泛成什么样"，服务端推送行为变了也必须在这条测试上反映出来。
func buildServerBinary(t *testing.T) string {
	t.Helper()
	goBin := "go"
	if g := runtime.GOROOT(); g != "" {
		if p := filepath.Join(g, "bin", "go"); fileExists(p) {
			goBin = p
		}
	}
	bin := filepath.Join(t.TempDir(), "phpls-server")
	cmd := exec.Command(goBin, "build", "-o", bin, "./cmd/phpls-server")
	cmd.Dir = repoRootForTest(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("编译 phpls-server 失败: %v\n%s", err, out)
	}
	return bin
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func repoRootForTest(t *testing.T) string {
	t.Helper()
	// 测试的工作目录是 cmd/phpls-probe。
	abs, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// buildFloodWorkspace 造 n 个合法 PHP 文件（嵌套目录，URI 长度贴近真实仓库）。
// 刻意不依赖任何专有语料：fixture 就地生成在 t.TempDir()，用完即弃。
func buildFloodWorkspace(t *testing.T, n int) (string, []string) {
	t.Helper()
	root := t.TempDir()
	var files []string
	for i := 0; i < n; i++ {
		dir := filepath.Join(root, "Module", "Insurance", "Logic", "Handle", fmt.Sprintf("Batch%02d", i%12))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		name := filepath.Join(dir, fmt.Sprintf("DrainHandle%04d.php", i))
		src := fmt.Sprintf(`<?php
/**
 * Drain fixture %d：只为把 server 的 publishDiagnostics 推送灌满管道而存在。
 */
class DrainHandle%04d
{
    /** @var int */
    public $n = %d;

    public function run(): int
    {
        $x = $this->n;
        return $x;
    }
}
`, i, i, i)
		if err := os.WriteFile(name, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, name)
	}
	return root, files
}

// hoverAnchor 取 `$x = $this->n;` 里那个 n 的行列。
//
// 口径：`textDocument/*` 的位置入参是 **0 基**（internal/positions 的 ByteToPos/PosToByte 即 0 基，
// testdata/agent/AB-PROTOCOL.md 亦明写"members 的 line 是 1 基，而位置类查询入参是 0 基，别混"）。
// 这里就地把锚点算出来而不写死数字：fixture 形状一改就红，而不是悄悄漂到下一行去命中别的东西。
func hoverAnchor(t *testing.T, path string) (int, int) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, ln := range strings.Split(string(b), "\n") {
		if j := strings.Index(ln, "->n"); j >= 0 {
			return i, j + 2 // n 的 0 基行/列
		}
	}
	t.Fatal("fixture 里找不到 hover 锚点 ->n")
	return 0, 0
}

// waitDrained 等假对端把最后几条通知也推完并被我方记账（对端读一帧才回推一条，
// 故我方写完最后一帧时对端可能还差几条）。
func waitDrained(t *testing.T, p *probe, want int) {
	t.Helper()
	for i := 0; i < 200; i++ {
		notes, _, _, _ := p.drained()
		if notes["textDocument/publishDiagnostics"] >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	notes, _, _, _ := p.drained()
	t.Fatalf("等 %d 条通知记账超时，实际记账 %v", want, notes)
}
