package semantic

import (
	"bytes"
	"testing"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
)

// 自指赋值（`$x = $x->m()`）与环形互指赋值曾让 chainOrigin ⇄ localTypeOf 无出口互递归，
// 实测烧出 430 万帧栈溢出直接打死 server 进程（Go 栈溢出是 fatal error，recover 拦不住）。
// 见 docs/spec-chain-recursion-guard.md。栈溢出会让整个 test 二进制崩掉，
// 所以"本文件跑完并且绿"本身就是崩溃消失的证据（负控 N1 即以此翻红）。

func guardFixture(t *testing.T, srcs map[string]string, main string) (*parser.File, *index.FileIndex, *index.Workspace, []byte) {
	t.Helper()
	w := index.New()
	for uri, s := range srcs {
		pf, err := parser.Parse([]byte(s))
		if err != nil {
			t.Fatalf("parse %s: %v", uri, err)
		}
		w.AddFile(index.BuildFile("file:///"+uri, pf))
	}
	f, err := parser.Parse([]byte(srcs[main]))
	if err != nil {
		t.Fatalf("parse main %s: %v", main, err)
	}
	return f, index.BuildFile("file:///"+main, f), w, []byte(srcs[main])
}

// at 返回 needle 首次出现处（按字节）的偏移，供 ReceiverClass 定位。
func recvOff(src []byte, needle string, last bool, member string) int {
	i := -1
	for {
		j := bytes.Index(src[i+1:], []byte(needle))
		if j < 0 {
			return -1
		}
		i += 1 + j
		if !last {
			break
		}
	}
	return i + len(member)
}

func TestSelfAssignmentRecursionTerminates(t *testing.T) {
	src := `<?php
class GBase { public function fetchAll($k) { return $this; } public function where($c) { return $this; } }
function g()
{
    $comments = new GBase();
    $comments = $comments->fetchAll('id');
    return $comments->where('t');
}
`
	f, fi, w, b := guardFixture(t, map[string]string{"g.php": src}, "g.php")
	off := recvOff(b, "$comments->where", false, "")
	if off < 0 {
		t.Fatal("fixture 里没有 $comments->where 锚点，断言会恒真")
	}
	cls, ok := ReceiverClass(fi, w, f, b, off+len("$comments->"))
	// 就近绑定选中的是自指那一行，右值给不出新类型 ⇒ 诚实答案是"推不出"，不是无限下探。
	if ok && cls != nil {
		t.Fatalf("自指赋值被推断成 %v：守卫可能没生效（或改走了更早的赋值）", cls.Qualified)
	}
}

func TestMutualAssignmentCycleTerminates(t *testing.T) {
	src := `<?php
class GBase { public function fetchAll($k) { return $this; } public function where($c) { return $this; } }
function g()
{
    $alpha = $beta->where('a');
    $beta = $alpha->fetchAll('b');
    return $alpha->where('z');
}
`
	f, fi, w, b := guardFixture(t, map[string]string{"g.php": src}, "g.php")
	off := recvOff(b, "$alpha->where", false, "")
	cls, ok := ReceiverClass(fi, w, f, b, off+len("$alpha->"))
	if ok && cls != nil {
		t.Fatalf("环形互指被推断成 %v：守卫没切断跨变量环", cls.Qualified)
	}
}

// 守卫只能砍环，不能顺手砍掉合法推断：同一次解析里被"访问过"的变量，
// 在另一条独立解析里仍须正常出类型（防止把记账做成全局黑名单）。
func TestGuardDoesNotOverblock(t *testing.T) {
	src := `<?php
class GBase { public function fetchAll($k) { return $this; } public function where($c) { return $this; } }
function g()
{
    $rows = new GBase();
    $left = $rows->where('l');
    return $rows->fetchAll('r');
}
`
	f, fi, w, b := guardFixture(t, map[string]string{"g.php": src}, "g.php")
	off := recvOff(b, "$rows->fetchAll", false, "")
	cls, ok := ReceiverClass(fi, w, f, b, off+len("$rows->"))
	if !ok || cls == nil || cls.Name != "GBase" {
		t.Fatalf("干净链 $rows->fetchAll 应定成 GBase，实际 ok=%v cls=%v", ok, cls)
	}
}

// 脏解析之后干净解析仍须出类型。名字里的"per-resolution 隔离"这一半**当前无鉴别力**：
// 负控 N2（删 defer delete）与 N3（键换成 len(g)>0）都全绿，因为调用图只有一条脊柱、无兄弟重入。
// 真正承重的是负控 N4：把裸 $var 分支整体停用后本例必须红，证明它不是在断恒真。
func TestGuardIsPerResolutionNotGlobal(t *testing.T) {
	src := `<?php
class GBase { public function fetchAll($k) { return $this; } public function where($c) { return $this; } }
function dirty()
{
    $comments = new GBase();
    $comments = $comments->fetchAll('id');
    return $comments->where('t');
}
function clean()
{
    $rows = new GBase();
    return $rows->fetchAll('r');
}
`
	f, fi, w, b := guardFixture(t, map[string]string{"g.php": src}, "g.php")
	dirty := recvOff(b, "$comments->where", false, "")
	if c, ok := ReceiverClass(fi, w, f, b, dirty+len("$comments->")); ok && c != nil {
		t.Fatalf("前提不成立：自指解析本应被挡，却推出 %v", c.Qualified)
	}
	clean := recvOff(b, "$rows->fetchAll", false, "")
	c, ok := ReceiverClass(fi, w, f, b, clean+len("$rows->"))
	if !ok || c == nil || c.Name != "GBase" {
		t.Fatalf("脏解析之后干净解析被污染：ok=%v cls=%v", ok, c)
	}
}
