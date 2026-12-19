// Command phpls-probe 是 P1 测量切片的探针：把 phpls-server 当作真实 stdio 线客户端驱动，
// 量冷扫耗时、常驻内存与查询延迟，并支持批量查询以便 A/B 对比。
//
// 为什么自己起进程而不是调内部方法：路线图的教训之一是"内部方法绕过分帧曾让全线哑火仍全绿"，
// 测量若不走线，量到的就不是 agent 真正会经历的代价。
//
// 走线就得承担线的全部义务：server 会主动推 publishDiagnostics，读侧一旦只在请求在飞时才转，
// 64 KiB 管道就会把双方焊死（docs/spec-probe-stdio-drain.md）。测量工具的错比被测物的错更危险。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/web3d/phplsp-server/internal/jsonrpc"
	"github.com/web3d/phplsp-server/internal/lsp"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "用法: phpls-probe bench --root <dir> [--server <bin>]\n"+
			"      phpls-probe query --root <dir> --server <bin> < commands.json\n"+
			"      phpls-probe score --gold <golden.json> --actual <落点文件> [--tol 2] [--kinds …] [--scope closed]\n"+
			"      phpls-probe ab --dir <运行目录> --gold-dir <金标目录> --task <T#> [--kinds …] [--scope closed] [--tol 2]")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "bench":
		benchMain(os.Args[2:])
	case "query":
		queryMain(os.Args[2:])
	case "score":
		scoreMain(os.Args[2:])
	case "ab":
		abMain(os.Args[2:])
	default:
		fmt.Fprintln(os.Stderr, "未知子命令:", os.Args[1])
		os.Exit(2)
	}
}

// --- 线客户端 ---

// probe 是 phpls-server 的 stdio 线客户端。
//
// 读侧必须由**常驻 goroutine** 独占（docs/spec-probe-stdio-drain §4）：server 每收一条 didOpen
// 就同步推一帧 publishDiagnostics，而"只在一次请求在飞期间才读"的写法会让 64 KiB 的 stdout
// 管道在约 320 条通知后写满——server 随即停在 write(1) 上不再读 stdin，probe 反过来卡在写
// stdin，双向无超时死锁，现场可以一条错误都不留（实测卡死时 probe 只吐了 460 行正常 ok）。
// 每个真实 LSP 客户端都从起进程那一刻就在读对端流，尺子必须和它一样。
type probe struct {
	cmd  *exec.Cmd
	in   *jsonrpc.Codec // 写向 server 的 stdin
	mu   sync.Mutex     // 串行化写帧（id 分配与写必须同序不交错）
	next int

	rmu          sync.Mutex                 // 只保护下面六个读侧字段，绝不持它阻塞
	pend         map[string]chan callResult // id → 容量 1 的投递槽
	notes        map[string]int             // 服务端主动帧 method → 条数
	nbytes       int64                      // 上述帧的总体积：证明读干了，不是假装读了
	orphanFrames int                        // 回来了但没人等的响应帧
	badFrames    int                        // 解不出 {id|method} 的帧
	rerr         error                      // reader 终止原因；非空即连接已死
	root         string                     // --root 绝对路径：把结果 URI 收成仓库相对路径
}

// callResult 是一次请求的收帧结果（body 与 err 恰有一个有意义）。
type callResult struct {
	body []byte
	err  error
}

// start 起一个隔离缓存目录的 server 进程。cache 为空则用临时目录（保证量到的是冷扫）。
func start(serverBin, root, cache string) (*probe, error) {
	if cache == "" {
		cache = filepath.Join(os.TempDir(), "phpls-probe-cache-"+strconv.Itoa(os.Getpid()))
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return nil, err
	}
	cmd := exec.Command(serverBin)
	cmd.Env = append(os.Environ(), "PHPLS_USERDIR="+cache)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := newWireProbe(cmd, stdin, stdout)
	p.root, _ = filepath.Abs(root)
	return p, nil
}

// newWireProbe 把线客户端接到一对已建好的流上。
//
// 单独成函数只为一件事：让"服务端只推不读"这条洪泛路径能在测试里用 os.Pipe 复现，
// 而不必等真进程——真进程那条留给端到端测试（drain_test.go）。
func newWireProbe(cmd *exec.Cmd, stdin io.WriteCloser, stdout io.Reader) *probe {
	p := &probe{cmd: cmd, in: jsonrpc.New(nil, stdin),
		pend: map[string]chan callResult{}, notes: map[string]int{}}
	go p.readLoop(jsonrpc.New(stdout, nil))
	return p
}

// readLoop 常驻消费 server stdout：响应按 id 投递，服务端主动帧记账后丢弃。
//
// 循环里不得持锁阻塞，也不得停下来等调用方——一旦停读，管道就会反过来把我们锁死（见 probe 注释）。
// 投递槽容量 1 且一 id 只投一次（投前先摘账），send 永不阻塞。
func (p *probe) readLoop(r *jsonrpc.Codec) {
	for {
		b, err := r.Read()
		if err != nil {
			// server 退出/管道断/帧坏：把死因派给每个在飞等待者，否则它们只是换个姿势永挂。
			p.failAll(err)
			return
		}
		id, method, ok := classifyFrame(b)
		if !ok || method != "" {
			// 通知，或 server 的反向请求（当前 server 一条都不发，见 spec §7.2），或解不出的帧：
			// 只记账不作答——"把它读掉"本身就是本片要买下的安全性。
			p.rmu.Lock()
			if method == "" {
				p.badFrames++
			} else {
				p.notes[method]++
				p.nbytes += int64(len(b))
			}
			p.rmu.Unlock()
			continue
		}
		p.rmu.Lock()
		ch := p.pend[id]
		delete(p.pend, id)
		p.rmu.Unlock()
		if ch != nil {
			ch <- callResult{body: b}
			continue
		}
		// 无人等待：该 id 已被 failAll 收走，或 server 多回了一帧。丢弃并计数，便于事后核对。
		p.rmu.Lock()
		p.orphanFrames++
		p.rmu.Unlock()
	}
}

// arm 挂上 id 的投递槽。连接已死时直接给出死因，不留下永不会有人投递的等待。
//
// 注册必须在写帧**之前**（spec §4.3）：反过来会造出丢帧竞态——reader 抢先把响应读到、
// 发现无人等待当垃圾扔掉，调用方随后在空 channel 上永挂。
func (p *probe) arm(id string, ch chan callResult) error {
	p.rmu.Lock()
	defer p.rmu.Unlock()
	if p.rerr != nil {
		return p.rerr
	}
	p.pend[id] = ch
	return nil
}

func (p *probe) disarm(id string) {
	p.rmu.Lock()
	defer p.rmu.Unlock()
	delete(p.pend, id)
}

// failAll 在 reader 终止时把死因广播给所有在飞等待者，并把它留成粘性错误。
func (p *probe) failAll(err error) {
	p.rmu.Lock()
	if p.rerr == nil {
		p.rerr = err
	}
	pend := p.pend
	p.pend = map[string]chan callResult{}
	p.rmu.Unlock()
	for _, ch := range pend {
		ch <- callResult{err: err}
	}
}

// dead 返回读侧已观测到的连接终止原因（连接仍活则 nil）。
func (p *probe) dead() error {
	p.rmu.Lock()
	defer p.rmu.Unlock()
	return p.rerr
}

// drained 返回观测到的服务端主动帧统计（method→条数、总字节、孤儿响应数、坏帧数）。
// 不参与任何结果计算，只用于反证"通知确实被读干了"——否则哪天 server 真闭嘴了，
// 卡死就会静默退化成"看起来通过"，只有计数能把它揪出来。
func (p *probe) drained() (map[string]int, int64, int, int) {
	p.rmu.Lock()
	defer p.rmu.Unlock()
	m := make(map[string]int, len(p.notes))
	for k, v := range p.notes {
		m[k] = v
	}
	return m, p.nbytes, p.orphanFrames, p.badFrames
}

func (p *probe) call(method string, params any) (json.RawMessage, time.Duration, error) {
	if err := p.dead(); err != nil {
		return nil, 0, err
	}
	p.mu.Lock()
	p.next++
	id := strconv.Itoa(p.next)
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	p.mu.Unlock()
	if err != nil {
		return nil, 0, err
	}
	ch := make(chan callResult, 1)
	if err := p.arm(id, ch); err != nil {
		return nil, 0, err
	}
	t0 := time.Now()
	if err := p.writeFrame(body); err != nil {
		p.disarm(id)
		return nil, 0, err
	}
	res := <-ch
	dt := time.Since(t0)
	if res.err != nil {
		return nil, dt, res.err
	}
	var resp struct {
		ID     json.RawMessage `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(res.body, &resp); err != nil {
		return nil, dt, err
	}
	if resp.Error != nil {
		return nil, dt, fmt.Errorf("%s 返回错误码 %d: %s", method, resp.Error.Code, res.body)
	}
	return resp.Result, dt, nil
}

// writeFrame 把一整帧写进 server 的 stdin。持写锁：两条命令的帧不能互相咬合。
func (p *probe) writeFrame(body []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.in.Write(body)
}

// classifyFrame 判定一帧是「我方请求的响应」还是「服务端主动帧」。
//
// 判据两条都要（与原 readReply 逐字同源）：只排「无 id 的通知」会把服务端主动帧当响应，
// 只认 id 相等会把「带 id 但带 method 的反向请求」当响应。首轮 bench 正因错位编造出一个
// 不存在的"位置敏感性缺陷"——测量工具的错比被测物的错更危险（见 wire_test.go 顶部注释）。
//
// ok=false 表示帧体不是 {id|method} 形状（被别的流污染的 stdout 之类），调用方按非响应丢弃。
func classifyFrame(b []byte) (id, method string, ok bool) {
	var f struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if json.Unmarshal(b, &f) != nil {
		return "", "", false
	}
	// 响应 id 经 JSON 回来带引号（"7"），与调用方用的裸十进制串归一后再比。
	return strings.Trim(string(f.ID), `"`), f.Method, true
}

// readReply 同步读到 id 匹配的响应帧为止（单测与离线复算用的读法）。
//
// 线上路径已改走 readLoop；这里保留是为了让"跳过服务端主动帧"这条不变量
// 在不需要真进程的情况下也能被断言。判据与 readLoop 共用 classifyFrame，杜绝两处漂移。
func readReply(r *jsonrpc.Codec, id string) ([]byte, error) {
	for {
		b, err := r.Read()
		if err != nil {
			return nil, err
		}
		got, method, ok := classifyFrame(b)
		if ok && method == "" && got == id {
			return b, nil
		}
	}
}

func (p *probe) notify(method string, params any) error {
	if err := p.dead(); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	if err != nil {
		return err
	}
	return p.writeFrame(body)
}

func (p *probe) close() {
	_ = p.notify("exit", nil)
	_ = p.cmd.Wait()
}

// rssKB 读 /proc/<pid>/status 的 VmRSS；非 Linux 返回 0。
func rssKB(pid int) int64 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(ln, "VmRSS:"); ok {
			f := strings.Fields(rest)
			if len(f) > 0 {
				n, _ := strconv.ParseInt(f[0], 10, 64)
				return n
			}
		}
	}
	return 0
}

// watchRSS 每 20ms 采样峰值；返回 (取峰值, 停止)。
func watchRSS(pid int) (func() int64, func()) {
	var mu sync.Mutex
	var peak int64
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(20 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				n := rssKB(pid)
				mu.Lock()
				if n > peak {
					peak = n
				}
				mu.Unlock()
			}
		}
	}()
	get := func() int64 { mu.Lock(); defer mu.Unlock(); return peak }
	return get, func() { close(done) }
}

// --- bench ---

func benchMain(argv []string) {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	root := fs.String("root", "", "工作区根目录（必填）")
	server := fs.String("server", "phpls-server", "phpls-server 可执行文件路径")
	cache := fs.String("cache", "", "索引缓存目录；留空=临时目录（冷扫）")
	rounds := fs.Int("rounds", 24, "符号查询轮数")
	_ = fs.Parse(argv)
	if *root == "" {
		fmt.Fprintln(os.Stderr, "bench: --root 必填")
		os.Exit(2)
	}
	abs, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bench:", err)
		os.Exit(1)
	}

	files := countPHP(abs)
	p, err := start(*server, abs, *cache)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bench: 起进程失败:", err)
		os.Exit(1)
	}
	defer p.close()

	peak, stop := watchRSS(p.cmd.Process.Pid)

	t0 := time.Now()
	if _, _, err := p.call("initialize", map[string]any{"rootUri": "file://" + abs}); err != nil {
		fmt.Fprintln(os.Stderr, "bench: initialize 失败:", err)
		os.Exit(1)
	}
	initDT := time.Since(t0)

	// initialized 触发 scanWorkspace（同步）。紧随其后的第一个响应必然在扫完之后才回，
	// 用一次 workspace/symbol 当"扫完了"的栅栏，其耗时即冷扫 + 查询。
	t1 := time.Now()
	if err := p.notify("initialized", nil); err != nil {
		fmt.Fprintln(os.Stderr, "bench: initialized 失败:", err)
		os.Exit(1)
	}
	first, firstDT, err := p.call("workspace/symbol", map[string]any{"query": "a"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "bench: 首个查询失败:", err)
		os.Exit(1)
	}
	scanDT := time.Since(t1)

	rssAfter := rssKB(p.cmd.Process.Pid)
	stop()

	firstPage := lenJSONArray(first)
	// 索引真实规模走只读诊断出口，不再拿 workspace/symbol 的返回长度冒充（它有 200 硬截断）。
	statsRaw, _, err := p.call("$/phpls/stats", map[string]any{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "bench: stats 失败:", err)
		os.Exit(1)
	}
	var stats map[string]any
	if err := json.Unmarshal(statsRaw, &stats); err != nil {
		fmt.Fprintln(os.Stderr, "bench: stats 解析失败:", err)
		os.Exit(1)
	}
	lat := make([]time.Duration, 0, *rounds)
	for _, q := range probeQueries(abs, *rounds) {
		if _, dt, err := p.call("workspace/symbol", map[string]any{"query": q}); err == nil {
			lat = append(lat, dt)
		}
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	notes, noteBytes, orphans, bads := p.drained()

	out := map[string]any{
		"root":     abs,
		"phpFiles": files,
		// 读侧记账（不参与任何数值计算，只证明"服务端主动帧确实被读干了"）：
		// 少了这两个键，哪天 server 停止推送就会让"卡死"静默退化成"看起来通过"。
		"notifications":     notes,
		"notificationBytes": noteBytes,
		"orphanResponses":   orphans,
		"malformedFrames":   bads,
		"coldScanSeconds":   round2(scanDT.Seconds()),
		"initializeMs":      initDT.Milliseconds(),
		"firstQueryMs":      firstDT.Milliseconds(),
		"firstPageLen":      firstPage,
		"indexFiles":        stats["files"],
		"symbolEntries":     stats["symbolEntries"],
		"wsSymbolMatches":   stats["wsSymbolMatches"],
		"wsSymbolTruncated": stats["wsSymbolTruncated"],
		"terms":             stats["terms"],
		"postings":          stats["postings"],
		"srcResidentMB":     round2(float64(jsonNum(stats["srcBytes"])) / 1024 / 1024),
		"openDocs":          stats["openDocs"],
		"heapAllocMB":       round2(jsonNum(stats["heapAllocKB"]) / 1024),
		"heapInuseMB":       round2(jsonNum(stats["heapInuseKB"]) / 1024),
		"heapSysMB":         round2(jsonNum(stats["heapSysKB"]) / 1024),
		"sysMB":             round2(jsonNum(stats["sysKB"]) / 1024),
		"byKind":            stats["byKind"],
		"peakRSSMB":         round2(float64(peak()) / 1024),
		"rssAfterScanMB":    round2(float64(rssAfter) / 1024),
		"queryCount":        len(lat),
		"queryP50Ms":        pctMs(lat, 0.50),
		"queryP95Ms":        pctMs(lat, 0.95),
		"queryMaxMs":        pctMs(lat, 1.00),
		"evictScanSrcEnv":   os.Getenv("PHPLS_EVICT_SCAN_SRC"),
		"goMemLimitEnv":     os.Getenv("GOMEMLIMIT"),
		"evictScanSrcNote":  "冷扫是否驱逐扫描期 src 常驻由 PHPLS_EVICT_SCAN_SRC 决定",
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}

// probeQueries 造若干真实前缀做查询负载：先取工作区里几个类名的首字母片段，取不到就退回常见片段。
func probeQueries(root string, n int) []string {
	seeds := []string{"a", "e", "i", "o", "u", "model", "controller", "service", "util", "test", "order", "task"}
	for _, frag := range fileFragments(root) {
		if len(seeds) >= n {
			break
		}
		seeds = append(seeds, frag)
	}
	if len(seeds) > n {
		seeds = seeds[:n]
	}
	return seeds
}

// fileFragments 从工作区文件名里抽几个长度 ≥4 的小写片段（不读文件内容，避免把 IO 计进查询）。
func fileFragments(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || len(out) >= 12 {
			return err
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".php") {
			return nil
		}
		stem := strings.TrimSuffix(filepath.Base(path), ".php")
		if len(stem) >= 4 {
			out = append(out, strings.ToLower(stem[:4]))
		}
		return nil
	})
	return out
}

// skipDirs 与 internal/lsp/scan.go 的 ignoreDirs 逐字对齐（含"保留 vendor"这条刻意的决定），
// 否则 bench 报的文件数与被扫到的文件数对不上。
var skipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true, ".idea": true, ".vscode": true,
	"node_modules": true, "dist": true, "build": true, "target": true,
	"cache": true, ".cache": true, "__pycache__": true, ".qoder": true,
}

func countPHP(root string) int {
	n := 0
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".php") {
			n++
		}
		return nil
	})
	return n
}

// jsonNum 把 stats 里的数字字段（int64 经 JSON 回来是 float64）统一成 float64。
func jsonNum(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return -1
}

func lenJSONArray(raw json.RawMessage) int {
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		return len(arr)
	}
	return 0
}

func pctMs(lat []time.Duration, p float64) int64 {
	if len(lat) == 0 {
		return 0
	}
	i := int(float64(len(lat)-1) * p)
	return lat[i].Milliseconds()
}

func round2(f float64) float64 { return float64(int64(f*100+0.5)) / 100 }

// --- query（批量：A/B 与金标打分都走这里） ---

type query struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	File   string `json:"file"` // 绝对路径
	Line   int    `json:"line"`
	Char   int    `json:"character"`
	Query  string `json:"query"`
	// Params 是 agent 可附在**标准位点方法**命令上的额外顶层键（context / _phpls / newName……），
	// 由 positionParams 浅合并进探针组装的请求体（docs/spec-probe-request-params.md §2）。
	// 值取 json.RawMessage：命令里写了什么字节就发什么字节，不经 float64 重编码。
	// 用在 workspace/symbol、didOpen、$/phpls/* 上 ⇒ 逐命令报错不发送——那些出口的通道各是单键或
	// query 字段整包，再开第二条就是"同一参数两处写"（spec §2.4）。
	Params map[string]json.RawMessage `json:"params"`
}

// positionParams 装配标准位点方法的请求体：探针定死的 textDocument+position，外加命令 params 的
// 顶层键浅合并（docs/spec-probe-request-params.md §2.2）。
//
// 与组装字段撞键 ⇒ 返回点名两侧的错误，调用方**不发送**：既不静默覆盖也不静默丢弃。
// 这条不对称相对线 harness 的 mergeParams（覆盖语义，internal/lsp/regress_test.go:59）是刻意的：
// harness 的用例文件由仓内作者审过，probe 的命令来自 agent——A/B 批量里一个拼错绝不能悄悄变成
// 另一种请求形状（spec §16.8 的原始缺陷正是"臂以为发了、实际没发"）。
func (q query) positionParams() (map[string]any, error) {
	body := map[string]any{
		"textDocument": map[string]any{"uri": "file://" + q.File},
		"position":     map[string]any{"line": q.Line, "character": q.Char},
	}
	if len(q.Params) == 0 {
		return body, nil
	}
	var clash []string
	for k := range q.Params {
		if _, taken := body[k]; taken {
			clash = append(clash, k)
		}
	}
	if len(clash) > 0 {
		sort.Strings(clash) // 全部撞键一次报完、排序保证同一命令文件重复跑报同一句话
		quoted := make([]string, len(clash))
		for i, k := range clash {
			quoted[i] = strconv.Quote(k)
		}
		return nil, fmt.Errorf("命令 %s 的 params 键 [%s] 与探针组装字段（\"position\"/\"textDocument\"，由命令的 line/character/file 定死）撞键：请求未发送，不覆盖也不丢弃（spec-probe-request-params §2.3）", q.ID, strings.Join(quoted, " "))
	}
	for k, v := range q.Params {
		body[k] = v
	}
	return body, nil
}

// paramsRejected 以逐命令错误的形态挡下"params 用在非标准位点方法上"：这些出口的参数要么只有
// 一个 query 键、要么整包由 query 字段/file 内容决定，合并通道在它们身上没有定义（spec §2.4）。
func paramsRejected(q query, why string) string {
	return fmt.Sprintf("命令 %s 的 %s 不接受 params：%s（spec-probe-request-params §2.4）", q.ID, q.Method, why)
}

func queryMain(argv []string) {
	fs := flag.NewFlagSet("query", flag.ExitOnError)
	root := fs.String("root", "", "工作区根目录（必填）")
	server := fs.String("server", "phpls-server", "phpls-server 可执行文件路径")
	cache := fs.String("cache", "", "索引缓存目录；留空=临时目录")
	file := fs.String("file", "", "命令文件；留空读 stdin")
	_ = fs.Parse(argv)
	if *root == "" {
		fmt.Fprintln(os.Stderr, "query: --root 必填")
		os.Exit(2)
	}
	abs, _ := filepath.Abs(*root)

	raw, err := os.ReadFile(*file)
	if err != nil {
		raw, err = readAllStdin()
		if err != nil {
			fmt.Fprintln(os.Stderr, "query: 读命令失败:", err)
			os.Exit(1)
		}
	}
	var qs []query
	if err := json.Unmarshal(raw, &qs); err != nil {
		fmt.Fprintln(os.Stderr, "query: 命令 JSON 解析失败:", err)
		os.Exit(1)
	}

	p, err := start(*server, abs, *cache)
	if err != nil {
		fmt.Fprintln(os.Stderr, "query: 起进程失败:", err)
		os.Exit(1)
	}
	defer p.close()
	if _, _, err := p.call("initialize", map[string]any{"rootUri": "file://" + abs}); err != nil {
		fmt.Fprintln(os.Stderr, "query:", err)
		os.Exit(1)
	}
	_ = p.notify("initialized", nil)
	// 栅栏：扫完才会回
	if _, _, err := p.call("workspace/symbol", map[string]any{"query": "a"}); err != nil {
		fmt.Fprintln(os.Stderr, "query: 预热失败:", err)
		os.Exit(1)
	}

	runQueries(p, qs, os.Stdout)
	// 读侧记账走 stderr：数据面（stdout 的 JSON 行）一个字节都不能被它污染。
	notes, noteBytes, orphans, bads := p.drained()
	fmt.Fprintf(os.Stderr, "# probe drain: %s bytes=%d orphanResponses=%d malformedFrames=%d\n",
		drainSummary(notes), noteBytes, orphans, bads)
}

// runQueries 在已完成 initialize/预热栅栏的线客户端上逐命令执行，每命令往 w 写一行 JSON。
//
// 从 queryMain 原样提出，唯一动机是可测：帧字节级的断言（逐字节不变性、浅合并、撞键不发送）
// 只能在假对端（os.Pipe）上抓原始帧，而数据面/记账面分离的纪律（stdout 一行一命令、
// drain 走 stderr）由本函数与 queryMain 的分工本身钉住。行为与提出前逐字相同。
func runQueries(p *probe, qs []query, w io.Writer) {
	enc := json.NewEncoder(w)
	for _, q := range qs {
		res := map[string]any{"id": q.ID, "method": q.Method}
		switch q.Method {
		case "workspace/symbol":
			if len(q.Params) > 0 {
				res["error"] = paramsRejected(q, "该方法只发 {query} 单键，无合并通道")
				break
			}
			r, dt, err := p.call(q.Method, map[string]any{"query": q.Query})
			res["ms"] = dt.Milliseconds()
			if err != nil {
				res["error"] = err.Error()
			} else {
				res["result"] = p.compactSymbol(r)
			}
		case "$/phpls/members", "$/phpls/stats", "$/phpls/table", "$/phpls/impact":
			// 非标准出口：参数不是位点，而是 query 字段里的 JSON 对象（空＝无过滤）。
			// 这里**不接 params**：query 字段本来就是整包裸 JSON 的通道，第二条通道只会造出
			// "同一参数两处写、谁优先"的新缺口（spec §2.4）。
			if len(q.Params) > 0 {
				res["error"] = paramsRejected(q, "该出口的入参整包来自 query 字段的裸 JSON")
				break
			}
			var params any = map[string]any{}
			if t := strings.TrimSpace(q.Query); t != "" && t != "{}" {
				if err := json.Unmarshal([]byte(t), &params); err != nil {
					res["error"] = "query 字段不是合法 JSON: " + err.Error()
					break
				}
			}
			r, dt, err := p.call(q.Method, params)
			res["ms"] = dt.Milliseconds()
			if err != nil {
				res["error"] = err.Error()
			} else {
				res["result"] = json.RawMessage(r)
			}
		default:
			uri := "file://" + q.File
			if q.Method == "textDocument/didOpen" {
				if len(q.Params) > 0 {
					res["error"] = paramsRejected(q, "该通知的入参整包由 file 内容决定")
					break
				}
				src, err := os.ReadFile(q.File)
				if err != nil {
					res["error"] = err.Error()
					break
				}
				if err := p.notify("textDocument/didOpen", map[string]any{
					"textDocument": map[string]any{"uri": uri, "languageId": "php", "version": 1, "text": string(src)},
				}); err != nil {
					res["error"] = err.Error()
				} else {
					res["ok"] = true
				}
				_ = enc.Encode(res)
				continue
			}
			params, perr := q.positionParams()
			if perr != nil {
				// 撞键：请求不发送（错误行留在数据面上，批量继续——见 spec §2.3）。
				res["error"] = perr.Error()
				break
			}
			r, dt, err := p.call(q.Method, params)
			res["ms"] = dt.Milliseconds()
			if err != nil {
				res["error"] = err.Error()
			} else {
				res["result"] = json.RawMessage(r)
			}
		}
		_ = enc.Encode(res)
	}
}

// drainSummary 把服务端主动帧计数收成 "k=v k=v"（按 method 排序，保证多次运行可比）。
func drainSummary(notes map[string]int) string {
	if len(notes) == 0 {
		return "notifications=none"
	}
	keys := make([]string, 0, len(notes))
	for k := range notes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+strconv.Itoa(notes[k]))
	}
	return strings.Join(out, " ")
}

func readAllStdin() ([]byte, error) {
	var b []byte
	buf := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(buf)
		b = append(b, buf[:n]...)
		if err != nil {
			if len(b) > 0 && err.Error() == "EOF" {
				return b, nil
			}
			return b, nil
		}
	}
}

// compactSymbol 把 workspace/symbol 结果收成 {name,kind,file} 便于人工核对与金标比对。
//
// 三处口径（docs/spec-probe-symbol-attrs.md §1–§2）：
//   - kind 出短标签而非裸整数：agent 拿到 5/14 还得查表，等于把一次往返换成一次幻觉。
//   - file 出仓库相对路径而非 basename：legacy-cms 里 Order.php 有 3 个同名，basename 不可直达。
//   - 不发 line。索引 Entry 只存字节偏移，未打开文件走 nil-content mapper 兜底，
//     range.start.line 是垃圾值——宁可不给，不给错的。
func (p *probe) compactSymbol(raw json.RawMessage) any {
	var arr []struct {
		Name string `json:"name"`
		Kind int    `json:"kind"`
		URI  string `json:"uri"`
		Loc  struct {
			URI string `json:"uri"`
		} `json:"location"`
	}
	if json.Unmarshal(raw, &arr) != nil {
		return json.RawMessage(raw)
	}
	out := make([]map[string]string, 0, len(arr))
	for _, e := range arr {
		uri := e.Loc.URI
		if uri == "" {
			uri = e.URI
		}
		out = append(out, map[string]string{
			"name": e.Name,
			"kind": symbolKindLabel(e.Kind),
			"file": p.repoRel(strings.TrimPrefix(uri, "file://")),
		})
	}
	return out
}

// symbolKindLabel 还原服务端 kindSymbol() 的输入域（internal/lsp/symbols.go 只用这几档）。
func symbolKindLabel(kind int) string {
	switch kind {
	case lsp.SymClass:
		return "class"
	case lsp.SymInterface:
		return "interface"
	case lsp.SymEnum:
		return "enum"
	case lsp.SymFunction:
		return "function"
	case lsp.SymMethod:
		return "method"
	case lsp.SymField:
		return "field"
	case lsp.SymProperty:
		return "property"
	case lsp.SymConstant:
		return "const"
	case lsp.SymNamespace:
		return "namespace"
	}
	return strconv.Itoa(kind)
}

// repoRel 把绝对路径收成相对 --root 的路径；root 外或无 root 时原样返回，不硬造 ../。
func (p *probe) repoRel(path string) string {
	if p == nil || p.root == "" || !filepath.IsAbs(path) {
		return filepath.ToSlash(path)
	}
	rel, err := filepath.Rel(p.root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}
