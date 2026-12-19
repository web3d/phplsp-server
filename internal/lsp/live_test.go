package lsp

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// 本文件是 docs/spec-impact-exit.md §4.2/§7.1-3/§7.2(N1/N2/N8) 的出口级验收。
// 语料纪律（spec §7.4）：/example/corpora/** 严格只读，禅道 loader 的形状一律用**内联 PHP 源码**
// 复刻在测试自有文件里，URI 构造成 module/<mod>/ext/model/… 的目录形状（s.root=/zt），
// 于是 relPath 给出仓库相对路径、判定走的是与线上同一条路径结构分支。

// liveFrame 是禅道基类形状（R1 §3.2 判据 2 的宿主门要 __get + loadModel 齐备）。
const liveFrame = `<?php
class baseModel
{
    public $app;
    public function __get($name) { return $this->app->modelByGuess($name, $this->appName); }
    public function loadModel($name) { return true; }
}
`

// liveCorpus 复刻 main-verification.md §2-C1 的那一簇（im/xuanxuan）：
// 深度 1 合并件、class/ 二跳件、hook/ 前插件、以及"只在基类活着"的对照方法。
func liveCorpus() map[string]string {
	return map[string]string{
		"framework/base/model.class.php": liveFrame,
		"module/lvim/model.php": `<?php
class lvimModel extends baseModel
{
    public $lvProp;

    public function lvAlive($backend = 'xxb')
    {
        return 'base';
    }

    public function lvBaseOnly()
    {
        return 'base-only';
    }
}
`,
		// 深度 1 合并片段：**无 class 声明**（§2.2 的缺口机理），lvAlive 在第 2 行。
		"module/lvim/ext/model/xuanxuan.php": `<?php
public function lvAlive($backend = 'xxb')
{
    return $this->loadExtension('xuanxuan')->lvAlive($backend);
}
`,
		// 深度 2 的 class/ 件：不参与合并，由 loadExtension 二跳到达（条 14）。
		"module/lvim/ext/model/class/xuanxuan.class.php": `<?php
class xuanxuanLvim extends lvimModel
{
    public function lvAlive($backend = 'xxb')
    {
        return 'real';
    }
}
`,
		// hook 件：方法体前插片段，按文件名取方法名，本身没有声明行（条 13）。
		"module/lvim/ext/model/hook/lvAlive.xuanxuan.php": `<?php
if($backend === 'xxb') return true;
`,
		// 该 hook 对应的方法在合并类里根本不存在 ⇒ method_exists 门不过 ⇒ 整件惰性。
		"module/lvim/ext/model/hook/lvGhost.xuanxuan.php": `<?php
return true;
`,
		// 同方法命中两个深度 1 件 ⇒ glob 序无承诺 ⇒ 不许选一条冒充闭合。
		"module/lvim/ext/model/aaa.php": `<?php
public function lvMulti()
{
    return 'aaa';
}
`,
		"module/lvim/ext/model/zzz.php": `<?php
public function lvMulti()
{
    return 'zzz';
}
`,
	}
}

// liveServer 按 root=/zt 载入给定文件集（打开顺序排序后固定：判定本身不许依赖 map 迭代序）。
func liveServer(t *testing.T, files map[string]string) *Server {
	t.Helper()
	s := NewServer()
	s.root = "/zt"
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		s.OpenDocument("file:///zt/"+p, []byte(files[p]))
	}
	return s
}

func liveQuery(t *testing.T, s *Server, params string) membersResult {
	t.Helper()
	out, err := s.onMembers(json.RawMessage(params))
	if err != nil {
		t.Fatalf("onMembers(%s): %v", params, err)
	}
	res, ok := out.(membersResult)
	if !ok {
		t.Fatalf("onMembers(%s) 返回类型 %T", params, out)
	}
	return res
}

// hasExcluded 在 live.excluded 里找 (file,line) 那条，返回其 reason（找不到回 ""）。
func hasExcluded(l *liveInfo, file string, line int) string {
	if l == nil {
		return ""
	}
	for _, e := range l.Excluded {
		if e.File == file && e.Line == line {
			return e.Reason
		}
	}
	return ""
}

// excludedCount 数某个 reason 的条数。
func excludedCount(l *liveInfo, reason string) int {
	n := 0
	if l != nil {
		for _, e := range l.Excluded {
			if e.Reason == reason {
				n++
			}
		}
	}
	return n
}

// TestLiveMergeOverridesBase 钉 §7.1-3 的正控形状：生效声明＝深度 1 合并件那一条，
// 基类声明进 excluded（overridden-by-ext），class/ 件只进 excluded + nextHop（N1）。
func TestLiveMergeOverridesBase(t *testing.T) {
	s := liveServer(t, liveCorpus())
	res := liveQuery(t, s, `{"host":"lvimModel","name":"lvAlive","withLive":true}`)
	// 同一次查询的非空前提（AB-PROTOCOL 第 10 条）：声明面照旧两条，live 是新增段而非替换。
	if len(res.Members) == 0 {
		t.Fatalf("items 段为空，前提不成立")
	}
	if res.Total != 2 {
		t.Errorf("声明面应仍是 2 条（lvimModel + xuanxuanLvim），实得 %d", res.Total)
	}
	l := res.Live
	if l == nil {
		t.Fatalf("withLive:true 应产出 live 段")
	}
	if l.DeclaredIn != "module/lvim/ext/model/xuanxuan.php" || l.Line != 2 {
		t.Errorf("生效声明应为 module/lvim/ext/model/xuanxuan.php:2，实得 %s:%d", l.DeclaredIn, l.Line)
	}
	if l.Class != "extlvimModel" {
		t.Errorf("运行期类名应为 extlvimModel（条 6/7 的第三级回退），实得 %q", l.Class)
	}
	if l.Rule != liveRuleZentaoMerge || l.Basis != basisFailOpen {
		t.Errorf("rule/basis 应为 %s/%s，实得 %s/%s", liveRuleZentaoMerge, basisFailOpen, l.Rule, l.Basis)
	}
	if l.Confidence != "high" {
		t.Errorf("单件闭合判定应 high，实得 %q", l.Confidence)
	}
	if strings.Join(l.MergedFrom, ",") != "module/lvim/ext/model/xuanxuan.php" {
		t.Errorf("mergedFrom 应只含生效件，实得 %v", l.MergedFrom)
	}
	if got := hasExcluded(l, "module/lvim/model.php", 6); got != liveReasonOverridden {
		t.Errorf("基类声明应记 overridden-by-ext，实得 %q（excluded=%v）", got, l.Excluded)
	}
	// N1：class/ 件不得成为 declaredIn，只能以 not-merged 进 excluded 并由 nextHop 说明可达。
	if got := hasExcluded(l, "module/lvim/ext/model/class/xuanxuan.class.php", 4); got != liveReasonNotMergedClass {
		t.Errorf("class/ 件应记 not-merged:ext/model/class，实得 %q（excluded=%v）", got, l.Excluded)
	}
	for _, e := range l.Excluded {
		if strings.Contains(e.File, "/ext/model/class/") && e.File == l.DeclaredIn {
			t.Errorf("class/ 件成了 declaredIn：%+v", e)
		}
	}
	if l.NextHop == nil || l.NextHop.File != "module/lvim/ext/model/class/xuanxuan.class.php" ||
		l.NextHop.Via != "loadExtension('xuanxuan')" {
		t.Errorf("nextHop 应为 loadExtension('xuanxuan') 那一跳，实得 %+v", l.NextHop)
	}
	// N2（存在方法的一侧）：hook 件既不产声明行也不当生效声明，只记 hook-only-body。
	if got := hasExcluded(l, "module/lvim/ext/model/hook/lvAlive.xuanxuan.php", 1); got != liveReasonHookBody {
		t.Errorf("hook 件应记 hook-only-body，实得 %q（excluded=%v）", got, l.Excluded)
	}
	if excludedCount(l, liveReasonHookInert) != 0 {
		t.Errorf("lvAlive 的 hook 不该被判惰性：%v", l.Excluded)
	}
	if l.RuntimeArtifact != "tmp/model/lvim.php" || l.RuntimeArtifactPresent {
		t.Errorf("运行期合并件应报缺失（本 fork 实测 im/user 无 tmp 件），实得 %s present=%v",
			l.RuntimeArtifact, l.RuntimeArtifactPresent)
	}
	raw, err := json.Marshal(l)
	if err != nil {
		t.Fatalf("live 段序列化失败: %v", err)
	}
	if strings.Contains(string(raw), "null") {
		t.Errorf("live 段出现 null，违反 §3.1 空值口径：%s", raw)
	}
}

// TestLiveHookInertAndBaseAlive 钉 §7.2 N2 的另一侧（method_exists 门不过 ⇒ hook-inert）
// 与"无合并件声明 ⇒ 活着的仍是族内声明"这条状态。
func TestLiveHookInertAndBaseAlive(t *testing.T) {
	s := liveServer(t, liveCorpus())
	// hook 针对的方法在合并类里不存在 ⇒ 整件惰性；同一次查询里非空前提＝excluded 有那一条 hook。
	ghost := liveQuery(t, s, `{"host":"lvimModel","name":"lvGhost","withLive":true}`)
	if ghost.Live == nil {
		t.Fatalf("有 hook 件形状事实在，应产出 live 段")
	}
	if got := hasExcluded(ghost.Live, "module/lvim/ext/model/hook/lvGhost.xuanxuan.php", 1); got != liveReasonHookInert {
		t.Errorf("不存在的方法的 hook 应记 hook-inert，实得 %q（excluded=%v）", got, ghost.Live.Excluded)
	}
	if ghost.Live.DeclaredIn != "" || ghost.Live.Line != 0 {
		t.Errorf("hook 件不得被当成声明行：实得 %s:%d", ghost.Live.DeclaredIn, ghost.Live.Line)
	}
	if len(ghost.Live.Excluded) != 1 {
		t.Errorf("该查询只应判掉那一个 hook 件，实得 %v", ghost.Live.Excluded)
	}
	if len(ghost.Live.MergedFrom) != 0 || ghost.Live.MergedFrom == nil {
		t.Errorf("mergedFrom 应为空数组不是 null，实得 %#v", ghost.Live.MergedFrom)
	}
	if ghost.Live.Excluded == nil {
		t.Errorf("excluded 应为空数组不是 null")
	}
	if len(ghost.Members) != 0 {
		t.Errorf("声明面应仍为 0 条（lvGhost 全仓无声明），实得 %d", len(ghost.Members))
	}

	// 无合并件声明 ⇒ declaredIn 落回宿主族那一条，mergedFrom 保持空数组。
	alone := liveQuery(t, s, `{"host":"lvimModel","name":"lvBaseOnly","withLive":true}`)
	if len(alone.Members) != 1 {
		t.Fatalf("前提：lvBaseOnly 应有 1 条族内声明，实得 %d", len(alone.Members))
	}
	if alone.Live == nil {
		t.Fatalf("withLive:true 且宿主在模块树里 ⇒ 应产出 live 段")
	}
	if alone.Live.DeclaredIn != "module/lvim/model.php" || alone.Live.Line != 11 {
		t.Errorf("无覆盖时生效声明仍是宿主自己的声明，实得 %s:%d", alone.Live.DeclaredIn, alone.Live.Line)
	}
	if len(alone.Live.MergedFrom) != 0 {
		t.Errorf("没有合并件贡献声明时 mergedFrom 应为空，实得 %v", alone.Live.MergedFrom)
	}
	if excludedCount(alone.Live, liveReasonOverridden) != 0 {
		t.Errorf("没有覆盖发生就不该出现 overridden-by-ext：%v", alone.Live.Excluded)
	}
}

// TestLiveOrderUnstable 钉 §4.1 末段：同方法命中多个深度 1 ext 件时不许挑一条冒充闭合。
func TestLiveOrderUnstable(t *testing.T) {
	s := liveServer(t, liveCorpus())
	res := liveQuery(t, s, `{"host":"lvimModel","name":"lvMulti","withLive":true}`)
	l := res.Live
	if l == nil {
		t.Fatalf("应产出 live 段")
	}
	// 非空前提：两个候选都在 mergedFrom 里（"应为空"的断言必须和它同条）。
	if strings.Join(l.MergedFrom, ",") != "module/lvim/ext/model/aaa.php,module/lvim/ext/model/zzz.php" {
		t.Errorf("多件命中要列出全部候选，实得 %v", l.MergedFrom)
	}
	if l.DeclaredIn != "" || l.Line != 0 {
		t.Errorf("glob 序无语言层承诺时 declaredIn 必须留空，实得 %s:%d", l.DeclaredIn, l.Line)
	}
	if l.Confidence != "medium" {
		t.Errorf("该态置信应为 medium，实得 %q", l.Confidence)
	}
	if excludedCount(l, liveReasonOrderUnstable) != 2 {
		t.Errorf("两个候选都该记 order-unstable，实得 %v", l.Excluded)
	}
}

// TestLiveYieldSuppression 钉 §7.2 N8：宿主类里有 `$this-><prop> = new …` 文本赋值 ⇒
// 运行期 property_exists 转真、__get 不触发 ⇒ withLive 不产出 live 段（判据沿用 R1 §3.2 判据 4/5）。
func TestLiveYieldSuppression(t *testing.T) {
	files := liveCorpus()
	// prop 名即模块目录名（条 4 小写化）：宿主类身体里出现 $this->lvim = ... 即让位。
	files["module/lvim/model.php"] = `<?php
class lvimModel extends baseModel
{
    public function lvAlive($backend = 'xxb')
    {
        $this->lvim = new stdClass();
        return 'base';
    }
}
`
	s := liveServer(t, files)
	res := liveQuery(t, s, `{"host":"lvimModel","name":"lvAlive","withLive":true}`)
	// 同条非空前提：声明面照旧命中，说明"没有 live"是判定结果而非查询失败。
	if len(res.Members) == 0 {
		t.Fatalf("前提：items 应非空（让位只撤 live 段，不改声明面）")
	}
	if res.Live != nil {
		t.Errorf("R1 让位面不应产出 live 段，实得 %+v", res.Live)
	}
	if res.Live != nil && len(res.Live.Excluded) != 0 {
		t.Errorf("让位时 excluded[] 也不该出现（§7.2 N8 右列）")
	}

	// 判据 5 的对应面：宿主类体取不到（宿主来自查无此文件的索引项）同样不产出 live。
	other := liveQuery(t, s, `{"host":"noSuchHost","name":"lvAlive","withLive":true}`)
	if other.Live != nil {
		t.Errorf("查无宿主时不应产出 live 段，实得 %+v", other.Live)
	}
}

// TestLiveNeedsModulePathShape 钉"结构判定不是词面猜"：类名/文件名里出现 Model 或 ext/model
// 字样但**路径形状**不是 module/<mod>/{model.php|ext/model/} 时，一律不给 live 结论。
func TestLiveNeedsModulePathShape(t *testing.T) {
	files := map[string]string{
		"framework/base/model.class.php": liveFrame,
		// 类名对了、目录形状不对（扁平 fixture 就是这个情形）。
		"ext/model/lvimModel.php": `<?php
class lvimModel extends baseModel
{
    public function lvAlive() { return 1; }
}
`,
	}
	s := liveServer(t, files)
	res := liveQuery(t, s, `{"host":"lvimModel","name":"lvAlive","withLive":true}`)
	if len(res.Members) != 1 {
		t.Fatalf("前提：声明面应命中 1 条，实得 %d", len(res.Members))
	}
	if res.Live != nil {
		t.Errorf("路径形状不符 loader 约定时不该给 live 结论，实得 %+v", res.Live)
	}
}

// TestLiveWithLiveDefaultOff 钉 §11.1-Q4 红线：不开开关时响应逐字节不变。
func TestLiveWithLiveDefaultOff(t *testing.T) {
	s := liveServer(t, liveCorpus())
	base := liveQuery(t, s, `{"host":"lvimModel","name":"lvAlive"}`)
	off := liveQuery(t, s, `{"host":"lvimModel","name":"lvAlive","withLive":false}`)
	b1, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := json.Marshal(off)
	if err != nil {
		t.Fatal(err)
	}
	if string(b1) != string(b2) {
		t.Errorf("withLive:false 与不带该键的响应应逐字相同：\n%s\n%s", b1, b2)
	}
	if strings.Contains(string(b1), `"live"`) {
		t.Errorf("默认关时 live 键不该出现：%s", b1)
	}
	// 开开关只增键，items 段一字节不改（平级段而非改写既有语义）。
	on := liveQuery(t, s, `{"host":"lvimModel","name":"lvAlive","withLive":true}`)
	on.Live = nil
	b3, err := json.Marshal(on)
	if err != nil {
		t.Fatal(err)
	}
	if string(b1) != string(b3) {
		t.Errorf("开 withLive 后 items 段发生漂移：\n%s\n%s", b1, b3)
	}
}

// TestLiveRuntimeArtifactAndExtensionLevel 钉 §4.2 的两个环境键：
// tmp/model/<mod>.php 实存 ⇒ present=true 且路径进响应；extensionLevel!=1 ⇒ 降置信。
func TestLiveRuntimeArtifactAndExtensionLevel(t *testing.T) {
	files := liveCorpus()
	files["tmp/model/lvim.php"] = `<?php
class extlvimModel extends lvimModel
{
    public function lvAlive($backend = 'xxb') { return 1; }
}
`
	files["config/config.php"] = `<?php
$config = array();
$config['extensionLevel'] = 2;
`
	s := liveServer(t, files)
	res := liveQuery(t, s, `{"host":"lvimModel","name":"lvAlive","withLive":true}`)
	l := res.Live
	if l == nil {
		t.Fatalf("应产出 live 段")
	}
	if !l.RuntimeArtifactPresent || l.RuntimeArtifact != "tmp/model/lvim.php" {
		t.Errorf("合并件实存时应报 present + 相对路径，实得 %s present=%v", l.RuntimeArtifact, l.RuntimeArtifactPresent)
	}
	if l.ExtensionLevel != 2 {
		t.Errorf("extensionLevel 应从 config 读出，实得 %d", l.ExtensionLevel)
	}
	if l.Confidence != "medium" {
		t.Errorf("extensionLevel!=1 时站点层未建模，置信须降 medium，实得 %q", l.Confidence)
	}
	// level==1（本 fork 实测值）不降置信，且键仍出现。
	files["config/config.php"] = `<?php
$config['extensionLevel'] = 1;
`
	one := liveQuery(t, liveServer(t, files), `{"host":"lvimModel","name":"lvAlive","withLive":true}`)
	if one.Live == nil || one.Live.ExtensionLevel != 1 || one.Live.Confidence != "high" {
		t.Errorf("level=1 应报 1 且不降置信，实得 %+v", one.Live)
	}
}

// TestLivePropertyKindNotClaimed 钉属性侧的诚实面：合并片段里的属性声明不进索引 ⇒ 不猜。
func TestLivePropertyKindNotClaimed(t *testing.T) {
	s := liveServer(t, liveCorpus())
	res := liveQuery(t, s, `{"host":"lvimModel","name":"lvProp","kind":"property","withLive":true}`)
	if len(res.Members) != 1 {
		t.Fatalf("前提：属性声明面应命中 1 条，实得 %d", len(res.Members))
	}
	if res.Live != nil {
		t.Errorf("属性查询不该产出 live（结构判定无从下手），实得 %+v", res.Live)
	}
}

// TestLiveDeterministicAndReadOnly 钉两件事：
//  1. 结果与 map 迭代序无关（同名宿主 + 多 ext 件下重复 20 次同字节）；
//  2. 只读出口不动索引规模（Q5：线性扫、不新增常驻结构）。
func TestLiveDeterministicAndReadOnly(t *testing.T) {
	s := liveServer(t, liveCorpus())
	st0, err := s.onStats(nil)
	if err != nil {
		t.Fatal(err)
	}
	before := st0.(statsReport)
	var want string
	for i := 0; i < 20; i++ {
		res := liveQuery(t, s, `{"host":"lvimModel","name":"lvAlive","withLive":true,"withRefs":true}`)
		raw, err := json.Marshal(res.Live)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			want = string(raw)
			continue
		}
		if string(raw) != want {
			t.Fatalf("第 %d 次 live 段漂移：\n%s\n%s", i+1, want, raw)
		}
	}
	st1, err := s.onStats(nil)
	if err != nil {
		t.Fatal(err)
	}
	after := st1.(statsReport)
	if after.Files != before.Files || after.Terms != before.Terms || after.Postings != before.Postings {
		t.Errorf("withLive 改动了索引规模：files %d→%d terms %d→%d postings %d→%d",
			before.Files, after.Files, before.Terms, after.Terms, before.Postings, after.Postings)
	}
	if len(s.docs) != len(liveCorpus()) {
		t.Errorf("withLive 新增了常驻文档：docs %d，语料 %d 件", len(s.docs), len(liveCorpus()))
	}
	if got := s.refSessionsOutstanding; got != 0 {
		t.Errorf("查询结束仍有 %d 个 refSession 未释放", got)
	}
}

// TestLiveArtifactNotSourceDecl 钉"派生物不算源码声明"：tmp/model/<mod>.php 是
// router::setModelFile 拼出来的合并产物（条 11/12），把它列进 excluded 的 overridden-by-ext
// 是自指；金标口径同样只取源码声明行（main-verification.md §3 弱点 2）。
func TestLiveArtifactNotSourceDecl(t *testing.T) {
	files := liveCorpus()
	files["tmp/model/lvim.php"] = `<?php
class extlvimModel extends lvimModel
{
    public function lvAlive($backend = 'xxb')
    {
        return 1;
    }

    public function lvArtifactOnly()
    {
        return 2;
    }
}
`
	s := liveServer(t, files)
	res := liveQuery(t, s, `{"host":"lvimModel","name":"lvAlive","withLive":true}`)
	if len(res.Members) < 3 {
		t.Fatalf("前提：声明面应看得到合并产物那条（实得 %d 条）", len(res.Members))
	}
	l := res.Live
	if l == nil {
		t.Fatalf("应产出 live 段")
	}
	if l.DeclaredIn != "module/lvim/ext/model/xuanxuan.php" || l.Line != 2 {
		t.Errorf("生效声明仍应是深度 1 合并件那条，实得 %s:%d", l.DeclaredIn, l.Line)
	}
	for _, e := range l.Excluded {
		if strings.Contains(e.File, "tmp/model/") {
			t.Errorf("合并产物不该作为源码声明进 excluded：%+v", e)
		}
	}
	if got := hasExcluded(l, "module/lvim/model.php", 6); got != liveReasonOverridden {
		t.Errorf("宿主类声明应记 overridden-by-ext，实得 %q", got)
	}
	if !l.RuntimeArtifactPresent || l.RuntimeArtifact != "tmp/model/lvim.php" {
		t.Errorf("合并产物实存要报 present=true，实得 %s present=%v", l.RuntimeArtifact, l.RuntimeArtifactPresent)
	}
	// 只在合并产物里出现的成员：源码侧没有任何可判定声明 ⇒ 宁缺勿错，不产出 live。
	only := liveQuery(t, s, `{"host":"lvimModel","name":"lvArtifactOnly","withLive":true}`)
	if len(only.Members) != 1 {
		t.Fatalf("前提：声明面应命中产物里那 1 条，实得 %d", len(only.Members))
	}
	if only.Live != nil {
		t.Errorf("派生物声明不该被当成运行期生效源码声明：%+v", only.Live)
	}
}

// TestLiveFlatFixtureTree 钉 fixture 面的实际边界：testdata/fixtures 是**扁平目录**
// （fixtureFiles 只 glob 顶层与 vendor/），复刻不出 module/<mod>/ext/model/ 的路径形状，
// 所以三个 live*.php fixture 在 cases 面只能钉"不产出 live + items 原样"，
// 正向命中全部住本文件上面的带形状 URI 里。这条断言同时是"以后有人放宽路径判据"的哨兵。
func TestLiveFlatFixtureTree(t *testing.T) {
	s, _, _ := fixtureServer(t)
	res := liveQuery(t, s, `{"host":"ZtLvMergeModel","name":"ztLvTarget","withLive":true}`)
	if len(res.Members) == 0 {
		t.Fatalf("前提：fixture 的宿主声明面应命中，实得 0 条")
	}
	if res.Live != nil {
		t.Errorf("扁平目录不该给出禅道合并结论：%+v", res.Live)
	}
	// N8 形状件（liveclass.php 里的 $this->ztlvassign = new …）同样不给 live。
	assign := liveQuery(t, s, `{"host":"ZtLvAssignModel","name":"ztLvAssignTarget","withLive":true}`)
	if len(assign.Members) == 0 {
		t.Fatalf("前提：让位件的声明面应命中，实得 0 条")
	}
	if assign.Live != nil {
		t.Errorf("让位面/扁平树都不该产出 live 段：%+v", assign.Live)
	}
	// 片段件（livehook.php：无 class 声明的顶层 public function）在 items 面上本就读不到，
	// 这正是 §2.2 的缺口——它只能由带模块形状的 live 段捞回，扁平树里必须保持"无结论"。
	frag := liveQuery(t, s, `{"name":"ztLvTarget","withLive":true}`)
	if frag.Live != nil {
		t.Errorf("无 host 的整词面查询不该给出运行期结论：%+v", frag.Live)
	}
	if frag.Total == 0 {
		t.Fatalf("前提：ztLvTarget 至少该有宿主声明面命中，实得 0")
	}
}
