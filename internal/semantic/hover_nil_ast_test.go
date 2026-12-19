package semantic

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
)

// docs/spec-hover-nil-ast.md §4 的回归载体（cases.json 写权在并行棒，本片只允许 internal/semantic 落点）。
// 扫描态文档 = loadLight 只留 FileIndex+src、f==nil：此前 `$this->` 位点在
// hover/definition/typeDefinition/completion/signatureHelp 五个入口统一 SIGSEGV（PANIC-FINDING）。
// 本文件不套任何 recover：panic 即测试红 —— 要崩在测试里，不许崩在用户光标下（spec §3 红线）。

const nilAstBaseSrc = `<?php
namespace App;
class Base {
    public function error($m) { return $m; }
    public static function helper() { return 1; }
    public function viaSelf() { return self::helper(); }
}
`

const nilAstJobSrc = `<?php
namespace App;
class Job extends Base {
    public function run() {
        return $this->error("x");
    }
    public function fail() {
        return parent::error("y");
    }
}
`

// classless 片段：文件级 `@var TYPE $this` 注解宿主（退化兜底通路，护栏后必须保留）。
const nilAstSnippetSrc = `<?php
/** @var \App\Base $this */
echo $this->error("z");
`

// nilAstFixture 复刻 loadLight 的扫描态：Parse→BuildFile→AddFile→Close（树立即归还，f 不外传）。
func nilAstFixture(t *testing.T) (w *index.Workspace, jobFi *index.FileIndex, baseFi *index.FileIndex) {
	t.Helper()
	w = index.New()
	for _, c := range []struct {
		uri string
		src string
		fi  **index.FileIndex
	}{
		{"file:///src/Base.php", nilAstBaseSrc, &baseFi},
		{"file:///src/Job.php", nilAstJobSrc, &jobFi},
	} {
		pf, err := parser.Parse([]byte(c.src))
		if err != nil {
			t.Fatalf("parse %s: %v", c.uri, err)
		}
		*c.fi = index.BuildFile(c.uri, pf)
		w.AddFile(*c.fi)
		pf.Close() // 扫描态铁律：建完索引即弃树，测试里刻意不再把那棵 f 传下去
	}
	return w, jobFi, baseFi
}

// nilAstSnap 把 *Result 快照成可比字符串（Decl 取内容非指针身份）。
func nilAstSnap(r *Result) string {
	if r == nil {
		return "<nil>"
	}
	decl := "<nil>"
	if r.Decl != nil {
		decl = fmt.Sprintf("%+v", *r.Decl)
	}
	c := *r
	c.Decl = nil
	return fmt.Sprintf("%+v|%s", c, decl)
}

// T1：f=nil × `$this->` 成员各位 × 四个 semantic 层入口（HoverAt/Resolve/Chain/ReceiverClass，
// 对应 hover、definition、typeDefinition、completion、signatureHelp 五个 wire 入口的必经收口）零 panic。
// 词首/词中/词尾三个位点还顺带钉住"扫描态必须答得出"（T2 前半）。
func TestScanModeThisZeroPanic(t *testing.T) {
	w, jobFi, _ := nilAstFixture(t)
	src := []byte(nilAstJobSrc)
	wordStart := bytes.Index(src, []byte("$this->error")) + len("$this->")
	// 答得出、位点必须命中成员词的偏移；只要求不崩的串内/括号后偏移另列。
	for _, off := range []int{wordStart, wordStart + 1, wordStart + len("error")/2, wordStart + len("error")} {
		r := HoverAt(nil, jobFi, w, src, off)
		if r == nil || r.Kind != KindMethod || r.Name != "error" {
			t.Fatalf("HoverAt(f=nil, off=%d) = %+v, want method error", off, r)
		}
		h := Analyze(src, off)
		if !h.RecvThis {
			t.Fatalf("off=%d Analyze 判不出 $this 接收者: %+v", off, h)
		}
		if rr := Resolve(jobFi, w, nil, src, h, off); nilAstSnap(rr) != nilAstSnap(r) {
			t.Fatalf("off=%d Resolve(f=nil) 与 HoverAt 不一致: %s vs %s", off, nilAstSnap(rr), nilAstSnap(r))
		}
		Chain(jobFi, w, nil, src, off)         // signatureHelp 直调通路：零 panic 即过
		ReceiverClass(jobFi, w, nil, src, off) // completion 通路：零 panic 即过
	}
	// 惰性位点（字符串字面量内、闭括号之后）：护栏后仍须零 panic（结果本就为空，不在此强判）。
	for _, off := range []int{
		bytes.Index(src, []byte(`"x"`)) + 1,
		bytes.Index(src, []byte(`"x")`)) + len(`"x")`),
	} {
		HoverAt(nil, jobFi, w, src, off)
		Chain(jobFi, w, nil, src, off)
	}
}

// T2a：跨文件继承在扫描态不得退化成答不出——definition 语义（Decl 落点）必须指回祖先文件。
func TestScanModeThisCrossFileDecl(t *testing.T) {
	w, jobFi, _ := nilAstFixture(t)
	src := []byte(nilAstJobSrc)
	off := bytes.Index(src, []byte("$this->error")) + len("$this->er")
	r := HoverAt(nil, jobFi, w, src, off)
	if r == nil || r.Kind != KindMethod || r.Name != "error" {
		t.Fatalf("扫描态 $this->error = %+v", r)
	}
	if r.Decl == nil || r.Decl.URI != "file:///src/Base.php" {
		t.Fatalf("跨文件继承退化：Decl = %+v, want URI file:///src/Base.php", r.Decl)
	}
}

// T2b：self::（Resolve 侧 hover.go:234 分支）与 parent::（Chain 侧 receiver.go:276 分支）
// 都经 enclosingClassInfo，扫描态同样必须答得出。
func TestScanModeSelfAndParent(t *testing.T) {
	w, jobFi, baseFi := nilAstFixture(t)
	base := []byte(nilAstBaseSrc)
	offSelf := bytes.Index(base, []byte("self::helper")) + len("self::hel")
	if r := HoverAt(nil, baseFi, w, base, offSelf); r == nil || r.Kind != KindMethod || r.Name != "helper" ||
		r.Decl == nil || r.Decl.URI != "file:///src/Base.php" {
		t.Fatalf("扫描态 self::helper = %s", nilAstSnap(r))
	}
	job := []byte(nilAstJobSrc)
	offParent := bytes.Index(job, []byte("parent::error")) + len("parent::err")
	if r := HoverAt(nil, jobFi, w, job, offParent); r == nil || r.Kind != KindMethod || r.Name != "error" ||
		r.Decl == nil || r.Decl.URI != "file:///src/Base.php" {
		t.Fatalf("扫描态 parent::error = %s", nilAstSnap(r))
	}
}

// T2c：classless 片段的文件级 `@var TYPE $this` 兜底通路在扫描态保留（退化护栏本体）。
func TestScanModeVarThisAnnotation(t *testing.T) {
	w, _, _ := nilAstFixture(t)
	src := []byte(nilAstSnippetSrc)
	pf, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	fi := index.BuildFile("file:///src/snippet.php", pf)
	w.AddFile(fi)
	pf.Close()
	off := bytes.Index(src, []byte("$this->error")) + len("$this->er")
	r := HoverAt(nil, fi, w, src, off) // 光标不在任何 class 内，enclosingClassInfo 落 thisHostType
	if r == nil || r.Kind != KindMethod || r.Name != "error" {
		t.Fatalf("classless @var $this 兜底(扫描态) = %s", nilAstSnap(r))
	}
}

// T3：f≠nil 行为逐字不变（硬断言钉住改前既有结果的口径），
// 且修复后"扫描态 == 打开态"逐字段一致（临时解析与 didOpen 树同源同 parser）。
func TestOpenModeUnchangedAndScanModeEqual(t *testing.T) {
	w, jobFi, _ := nilAstFixture(t)
	src := []byte(nilAstJobSrc)
	pf, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	defer pf.Close()
	wordStart := bytes.Index(src, []byte("$this->error")) + len("$this->")
	off := wordStart + 2
	open := HoverAt(pf, jobFi, w, src, off)
	// 硬断言（与 PANIC-FINDING 之前线上打开态行为一致，非改后新立口径）：
	if open == nil || open.Kind != KindMethod || open.Name != "error" ||
		open.Decl == nil || open.Decl.URI != "file:///src/Base.php" ||
		open.StartByte != wordStart || open.EndByte != wordStart+len("error") {
		t.Fatalf("打开态基线口径漂移: %s", nilAstSnap(open))
	}
	if scan := HoverAt(nil, jobFi, w, src, off); nilAstSnap(scan) != nilAstSnap(open) {
		t.Fatalf("扫描态与打开态结果不一致:\nscan=%s\nopen=%s", nilAstSnap(scan), nilAstSnap(open))
	}
	// parent:: 位点同样要求两态逐字段相等（类内场景复用同一 src，临时解析 == 保留树）。
	offParent := bytes.Index(src, []byte("parent::error")) + len("parent::err")
	if openR, scanR := HoverAt(pf, jobFi, w, src, offParent), HoverAt(nil, jobFi, w, src, offParent); nilAstSnap(scanR) != nilAstSnap(openR) {
		t.Fatalf("parent:: 位点两态不一致:\nscan=%s\nopen=%s", nilAstSnap(scanR), nilAstSnap(openR))
	}
	// classless 注解兜底位点：两态都无 class 命中，仍须逐字段相等。
	snip := []byte(nilAstSnippetSrc)
	sf, err := parser.Parse(snip)
	if err != nil {
		t.Fatal(err)
	}
	defer sf.Close()
	sfi := index.BuildFile("file:///src/snippet.php", sf)
	w.AddFile(sfi)
	offAnno := bytes.Index(snip, []byte("$this->error")) + len("$this->er")
	if openR, scanR := HoverAt(sf, sfi, w, snip, offAnno), HoverAt(nil, sfi, w, snip, offAnno); nilAstSnap(scanR) != nilAstSnap(openR) {
		t.Fatalf("@var $this 兜底位点两态不一致:\nscan=%s\nopen=%s", nilAstSnap(scanR), nilAstSnap(openR))
	}
}
