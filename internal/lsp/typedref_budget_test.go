package lsp

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// 本片（docs/spec-typedref-budget.md）的鉴别力所在：预算路径要么需要 >2,000 条候选，
// 要么需要把三个旋钮降下来。cases.json 面是子进程、注入不了包内变量，也造不出 2,000 条候选，
// 已按 spec §7 登记为"cases.json 未覆盖"的缺口，这里用包内白盒 + 降额度把每条分支钉成可翻红断言。

const (
	budgetName = "probeBudget"
	// TbmBase 是宿主、TbmChild 是后代、TbmForeign 与宿主族无关。
	// 锚点刻意落在 `$own = new TbmBase()`（宿主自身）上：classFamily 在**后代锚点**上拿不到祖先
	// （walkAncestors 的 seen 早退，已登记在交卷报告"未做的事"），本片不顺手改那条判定语义。
	budgetClasses = `<?php
class TbmBase { public function probeBudget($n) { return $this; } }
class TbmChild extends TbmBase {}
class TbmForeign {}
`
	// 非成员、非声明的整词位点：全局函数名与同名变量。字符串内容不进倒排（实测），
	// 用它造 whole-word 旁路才有效。
	budgetNoise = `<?php
function probeBudget() { return 1; }
$probeBudget = 2;
`
)

// budgetCallFile 一个调用文件：own→typed、kid→family、foreign→应被判掉，三者循环出现。
func budgetCallFile(idx, calls int) string {
	var b strings.Builder
	b.WriteString("<?php\n")
	fmt.Fprintf(&b, "class CbCaller%d {\n    function run() {\n", idx)
	b.WriteString("        $own = new TbmBase();\n")
	b.WriteString("        $kid = new TbmChild();\n")
	b.WriteString("        $out = new TbmForeign();\n")
	for i := 0; i < calls; i++ {
		recv := []string{"$own", "$kid", "$out"}[i%3]
		fmt.Fprintf(&b, "        %s->%s(%d);\n", recv, budgetName, i)
	}
	b.WriteString("    }\n}\n")
	return b.String()
}

// budgetServer 把源文件落到临时目录、走 initialize/initialized 做一次**扫描态**索引：
// 全程不 didOpen，所以每个文档都没有常驻 AST——候选侧的临时解析（额度的扣费对象）必然被走到。
func budgetServer(t *testing.T, srcs map[string]string) *Server {
	t.Helper()
	dir := t.TempDir()
	for name, src := range srcs {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PHPLS_USERDIR", t.TempDir())
	var in bytes.Buffer
	frameReq(&in, "1", "initialize", map[string]any{"rootUri": "file://" + dir})
	frameNotify(&in, "initialized", nil)
	frameNotify(&in, "exit", nil)
	var out bytes.Buffer
	s := NewServer()
	if err := s.Serve(bytes.NewReader(in.Bytes()), &out); err != nil {
		t.Fatal(err)
	}
	if len(s.docs) < len(srcs) {
		t.Fatalf("扫描后文档数 %d < 源文件数 %d，前提不成立", len(s.docs), len(srcs))
	}
	for u, d := range s.docs {
		if d == nil || d.f != nil {
			t.Fatalf("%s 不是干净的扫描态文档，临时解析路径不会被触发", filepath.Base(uriToPath(u)))
		}
	}
	return s
}

// budgetDocURI 直接取索引里的 URI 键（不自己拼 file:// 路径：拼出的形态未必与扫描侧一致）。
func budgetDocURI(t *testing.T, s *Server, base string) string {
	t.Helper()
	for u, d := range s.docs {
		if filepath.Base(uriToPath(u)) == base {
			if d == nil || len(d.src) == 0 {
				t.Fatalf("%s 的文档视图为空，锚点定位前提不成立", base)
			}
			return u
		}
	}
	t.Fatalf("索引里没有 %s", base)
	return ""
}

func basisOfLoc(l Location) string {
	if l.Phpls == nil {
		return "<none>"
	}
	return l.Phpls.Basis
}

func budgetHistogram(locs []Location) map[string]int {
	h := map[string]int{}
	for _, l := range locs {
		h[basisOfLoc(l)]++
	}
	return h
}

// budgetPerFile 逐文件的 basis 直方图：只盯总数会把"额度切在谁身上"这类结构问题掩盖掉。
func budgetPerFile(locs []Location) map[string]map[string]int {
	per := map[string]map[string]int{}
	for _, l := range locs {
		base := filepath.Base(uriToPath(l.URI))
		if per[base] == nil {
			per[base] = map[string]int{}
		}
		per[base][basisOfLoc(l)]++
	}
	return per
}

// budgetSignature 把逐落点 basis 摊成确定串，作为"处理顺序不随 map 遍历序抖动"的见证。
func budgetSignature(locs []Location) string {
	out := make([]string, 0, len(locs))
	for _, l := range locs {
		out = append(out, fmt.Sprintf("%s:%d:%d=%s", filepath.Base(uriToPath(l.URI)),
			l.Range.Start.Line, l.Range.Start.Character, basisOfLoc(l)))
	}
	sort.Strings(out)
	return strings.Join(out, "|")
}

func budgetStat(t *testing.T, s *Server) statsReport {
	t.Helper()
	v, err := s.onStats(nil)
	if err != nil {
		t.Fatal(err)
	}
	return v.(statsReport)
}

// withBudgets 降额度并在结束后还原（本包测试串行跑，无并发覆盖风险）。
func withBudgets(t *testing.T, candidates, files, classes int) {
	t.Helper()
	oc, of, om := maxTypedRefCandidates, maxTypedRefFiles, maxTypedRefClasses
	maxTypedRefCandidates, maxTypedRefFiles, maxTypedRefClasses = candidates, files, classes
	t.Cleanup(func() {
		maxTypedRefCandidates, maxTypedRefFiles, maxTypedRefClasses = oc, of, om
	})
}

func budgetWordFace(s *Server) int {
	n := 0
	for _, runs := range s.ws.RunsOf(budgetName) {
		n += len(runs)
	}
	return n
}

// TestTypedRefBudgetPartialNarrowing 钉 spec §6 的 V2/V3/V4 与只读铁律：
// 超预算不再整查询放弃，而是"判得动的判掉、判不动的带着 budget-unjudged 留在面上"。
func TestTypedRefBudgetPartialNarrowing(t *testing.T) {
	// 位点额度 7：锚点那条不扣费 ⇒ cb00 扣 3、cb01 扣 4 正好用尽，cb02~cb04 共 12 条全部未判定。
	withBudgets(t, 7, 400, 20000)
	srcs := map[string]string{"classes.php": budgetClasses, "noise.php": budgetNoise}
	for i := 0; i < 5; i++ {
		srcs[fmt.Sprintf("cb%02d.php", i)] = budgetCallFile(i, 4)
	}
	s := budgetServer(t, srcs)
	before := budgetStat(t, s)
	anchorURI := budgetDocURI(t, s, "cb00.php")
	off := mustCursor(t, s, anchorURI, `\$own->probeBudget\(0\)`, "probeBudget")
	wordFace := budgetWordFace(s)
	if wordFace <= 7 {
		t.Fatalf("整词面只有 %d 条，不高于位点额度 7，预算路径没被触发", wordFace)
	}
	if idle := budgetStat(t, s); idle.TypedRefQueries != before.TypedRefQueries ||
		idle.TypedRefSkipped != before.TypedRefSkipped {
		t.Fatalf("查询前就有了过滤计数，作差归因失效：%s", statsScaleLine(idle))
	}

	refs := s.references(anchorURI, off, nil)
	hist := budgetHistogram(refs)
	after := budgetStat(t, s)

	// ① 超候选/位点预算**不再**记成整查询放弃（口径收窄到只剩类规模上限）。
	if after.TypedRefSkipped != before.TypedRefSkipped {
		t.Errorf("typedRefSkipped %d→%d，超位点预算仍走整查询放弃",
			before.TypedRefSkipped, after.TypedRefSkipped)
	}
	if after.TypedRefQueries != before.TypedRefQueries+1 {
		t.Errorf("typedRefQueries %d→%d，查询没进过滤器", before.TypedRefQueries, after.TypedRefQueries)
	}
	// ② 部分收窄同时可见于逐落点 basis 与进程计数，且条数对得上。
	if hist[basisBudgetUnjudged] != 12 {
		t.Errorf("未判定条数 %d，应为 12（cb02~cb04 各 4 条）：%v", hist[basisBudgetUnjudged], hist)
	}
	if got := after.TypedRefUnjudged - before.TypedRefUnjudged; got != hist[basisBudgetUnjudged] {
		t.Errorf("stats.typedRefUnjudged 增量 %d 与响应里 budget-unjudged 条数 %d 不符",
			got, hist[basisBudgetUnjudged])
	}
	if after.TypedRefPartial != before.TypedRefPartial+1 {
		t.Errorf("typedRefPartial %d→%d，部分收窄没计账", before.TypedRefPartial, after.TypedRefPartial)
	}
	// ③ 额度内那批照常给出类型背书：anchor 恒 1、typed/family 都有、声明位点没丢。
	if hist[basisAnchor] != 1 {
		t.Errorf("锚点 basis 计数 %d，应为 1：%v", hist[basisAnchor], hist)
	}
	if hist[basisTyped] != 3 {
		t.Errorf("typed 条数 %d，应为 3：%v", hist[basisTyped], hist)
	}
	// family 两条来自后代调用位点、一条来自 classes.php 的**声明位点**（零解析那条通路）：
	// 声明侧收窄不吃解析额度，正是"预算花在信息量高的地方"的落地形式。
	if hist[basisFamily] != 3 {
		t.Errorf("family 条数 %d，应为 3（含声明位点）：%v", hist[basisFamily], hist)
	}
	if hist[basisWholeWord] == 0 {
		t.Errorf("非成员旁路（全局函数名/同名变量）丢了：%v", hist)
	}
	// ④ 铁律 2 的对账恒等式：命中 + 判掉 == 整词面，一条不多一条不少。
	dropped := after.TypedRefDropped - before.TypedRefDropped
	if len(refs)+dropped != wordFace {
		t.Errorf("恒等式破裂：hits %d + dropped %d != 整词面 %d（%v）", len(refs), dropped, wordFace, hist)
	}
	if dropped != 2 {
		t.Errorf("判掉的条数 %d，应为 2（额度内那两条族外 $out）：%v", dropped, hist)
	}
	// ⑤ 未判定的尾巴必须**留在**结果里：族外调用点在额度外也没被"判不了就删"。
	per := budgetPerFile(refs)
	for _, base := range []string{"cb02.php", "cb03.php", "cb04.php"} {
		if per[base][basisBudgetUnjudged] != 4 {
			t.Errorf("尾部文件 %s 未判定条数 %d，应为 4：%v", base, per[base][basisBudgetUnjudged], per[base])
		}
	}
	// ⑥ 只读铁律：懒解析不得回填 s.docs，请求结束 refSession 归零。
	for u, d := range s.docs {
		if d.f != nil {
			t.Errorf("查询后 %s 被回填了常驻 AST（违反 spec-typed-member-refs §4）",
				filepath.Base(uriToPath(u)))
		}
	}
	if after.RefSessionsOutstanding != 0 {
		t.Errorf("refSession 未释放：%d", after.RefSessionsOutstanding)
	}
	// ⑦ 确定性：额度切在谁身上不能随 map 遍历序抖动（否则 A/B 与回归都无法对账）。
	sig := budgetSignature(refs)
	for i := 0; i < 3; i++ {
		again := s.references(anchorURI, off, nil)
		if budgetHistogram(again)[basisBudgetUnjudged] != 12 {
			t.Fatalf("第 %d 次重跑未判定条数变了：%v", i+1, budgetHistogram(again))
		}
		if budgetSignature(again) != sig {
			t.Errorf("第 %d 次重跑的逐落点 basis 序列变了（处理顺序未定死）", i+1)
		}
	}
}

// TestTypedRefBudgetFileCap 钉文件额度与分档顺序：族内声明文件最先处理且不吃解析额度，
// 同档内候选更多的文件抢走唯一额度，其余整批 budget-unjudged。
func TestTypedRefBudgetFileCap(t *testing.T) {
	withBudgets(t, 100000, 1, 20000) // 只留 1 个文件的解析额度
	srcs := map[string]string{"classes.php": budgetClasses, "noise.php": budgetNoise}
	for i := 0; i < 3; i++ {
		srcs[fmt.Sprintf("cb%02d.php", i)] = budgetCallFile(i, 4)
	}
	srcs["cb90.php"] = budgetCallFile(90, 8) // 同档内候选更多，应抢走唯一额度
	s := budgetServer(t, srcs)
	before := budgetStat(t, s)
	anchorURI := budgetDocURI(t, s, "cb00.php")
	off := mustCursor(t, s, anchorURI, `\$own->probeBudget\(0\)`, "probeBudget")

	refs := s.references(anchorURI, off, nil)
	after := budgetStat(t, s)
	per := budgetPerFile(refs)

	if per["cb90.php"][basisBudgetUnjudged] != 0 || per["cb90.php"][basisTyped] == 0 {
		t.Errorf("候选最多的文件没抢到额度（typed %d / unjudged %d）：%v",
			per["cb90.php"][basisTyped], per["cb90.php"][basisBudgetUnjudged], per["cb90.php"])
	}
	if per["classes.php"][basisFamily] == 0 || per["classes.php"][basisBudgetUnjudged] != 0 {
		t.Errorf("族内声明文件应最先被处理且不吃解析额度：%v", per["classes.php"])
	}
	// 锚点文件的树由锚点侧借来（spec §3.2：不吃候选额度），所以它自己的其余位点免费判定；
	// 额度（1 个文件）给了候选更多的 cb90，其余文件整批未判定。
	if per["cb00.php"][basisBudgetUnjudged] != 0 || per["cb00.php"][basisTyped] != 1 ||
		per["cb00.php"][basisFamily] != 1 || per["cb00.php"][basisAnchor] != 1 {
		t.Errorf("锚点文件应因借到树而全量判定：%v", per["cb00.php"])
	}
	if per["cb01.php"][basisBudgetUnjudged] != 4 || per["cb02.php"][basisBudgetUnjudged] != 4 {
		t.Errorf("文件额度没咬住其余文件（cb01 %v / cb02 %v）", per["cb01.php"], per["cb02.php"])
	}
	if got := after.TypedRefUnjudged - before.TypedRefUnjudged; got != 8 {
		t.Errorf("typedRefUnjudged 增量 %d，应为 8", got)
	}
	if after.TypedRefSkipped != before.TypedRefSkipped {
		t.Errorf("文件额度耗尽被记成整查询放弃：%d→%d", before.TypedRefSkipped, after.TypedRefSkipped)
	}
	if len(refs)+after.TypedRefDropped-before.TypedRefDropped != budgetWordFace(s) {
		t.Errorf("恒等式破裂：hits %d + dropped %d != 整词面 %d",
			len(refs), after.TypedRefDropped-before.TypedRefDropped, budgetWordFace(s))
	}
}

// TestTypedRefClassGateStillAbandons 钉 spec §3.3：类规模超限仍是**整查询放弃**，
// 且放弃后回退的是 whole-word——绝不能写成 budget-unjudged（那意味着"进了过滤器"）。
func TestTypedRefClassGateStillAbandons(t *testing.T) {
	withBudgets(t, 2000, 400, 1)
	srcs := map[string]string{"classes.php": budgetClasses}
	for i := 0; i < 3; i++ {
		srcs[fmt.Sprintf("cb%02d.php", i)] = budgetCallFile(i, 4)
	}
	s := budgetServer(t, srcs)
	before := budgetStat(t, s)
	anchorURI := budgetDocURI(t, s, "cb00.php")
	off := mustCursor(t, s, anchorURI, `\$own->probeBudget\(0\)`, "probeBudget")
	wordFace := budgetWordFace(s)

	refs := s.references(anchorURI, off, nil)
	after := budgetStat(t, s)
	hist := budgetHistogram(refs)

	if after.TypedRefQueries != before.TypedRefQueries {
		t.Errorf("整查询放弃却进了过滤器计数：typedRefQueries %d→%d",
			before.TypedRefQueries, after.TypedRefQueries)
	}
	if after.TypedRefSkipped != before.TypedRefSkipped+1 {
		t.Errorf("类规模超限未记 typedRefSkipped（%d→%d）", before.TypedRefSkipped, after.TypedRefSkipped)
	}
	if hist[basisBudgetUnjudged] != 0 {
		t.Errorf("整查询放弃却出现 budget-unjudged（两种降级混了）：%v", hist)
	}
	if hist[basisWholeWord] != len(refs) || len(refs) != wordFace {
		t.Errorf("放弃后应逐字退回整词面：hits %d / whole-word %d / wordFace %d（%v）",
			len(refs), hist[basisWholeWord], wordFace, hist)
	}
	if after.TypedRefPartial != before.TypedRefPartial {
		t.Errorf("整查询放弃被记成部分收窄：typedRefPartial %d→%d",
			before.TypedRefPartial, after.TypedRefPartial)
	}
}
