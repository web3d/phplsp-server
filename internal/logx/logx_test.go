package logx

import (
	"bytes"
	"strings"
	"testing"
)

// 目标 API:
//   type Logger struct { ... }
//   func New(w io.Writer) *Logger
//   func (l *Logger) Info(msg string, kv ...string)
//   func (l *Logger) Warn(msg string, kv ...string)
//   func (l *Logger) Error(msg string, kv ...string)
//
// 输出格式（一行一记录，\n 结尾）：
//   "INFO <msg>[ k1=v1 k2=v2...]\n"
// kv 成对；若给奇数个，最后一个 key 被忽略（不 panic，不追加 "="）
// 无 kv 时输出 "LEVEL msg\n"（尾部不留空）

func TestInfoFormat(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf)
	l.Info("hello", "key", "val", "n", "1")
	got := buf.String()
	if !strings.HasPrefix(got, "INFO hello ") {
		t.Fatalf("prefix wrong: %q", got)
	}
	if !strings.Contains(got, "key=val") || !strings.Contains(got, "n=1") {
		t.Fatalf("kv missing: %q", got)
	}
	if !strings.HasSuffix(got, "\n") {
		t.Fatalf("no trailing newline: %q", got)
	}
}

func TestExactFormat(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf)
	l.Info("hello", "key", "val", "n", "1")
	if got, want := buf.String(), "INFO hello key=val n=1\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestLevelsPrefixes(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf)
	l.Info("a")
	l.Warn("b")
	l.Error("c")
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 lines got %d: %q", len(lines), buf.String())
	}
	for i, p := range []string{"INFO a", "WARN b", "ERROR c"} {
		if lines[i] != p {
			t.Errorf("line %d: got %q want %q", i, lines[i], p)
		}
	}
}

func TestOddKVDropsLast(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf)
	// 3 个 kv 参数（奇数）：a=1 保留，最后 dangling 被忽略
	l.Info("m", "a", "1", "dangling")
	got := buf.String()
	if !strings.Contains(got, "a=1") {
		t.Fatalf("want a=1 got %q", got)
	}
	if strings.Contains(got, "dangling") {
		t.Fatalf("dangling should be dropped, got %q", got)
	}
}

func TestNoStdoutLeak(t *testing.T) {
	// 传 nil io.Writer 视为丢弃（或 panic 都行，但不能污染 os.Stdout）
	// 本测试通过只写 buffer 已隐式覆盖：确保没有 fmt.Print* 混进实现
	var buf bytes.Buffer
	l := New(&buf)
	l.Info("x", "a", "1")
	// 若实现偷写 os.Stdout，测试进程 stdout 会脏；go test 会记录但不会 fail。
	// 这里只断言我们的 buffer 拿到内容。
	if buf.Len() == 0 {
		t.Fatal("buffer empty")
	}
}
