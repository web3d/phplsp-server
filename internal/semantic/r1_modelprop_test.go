package semantic

// R1 框架模型 prop 注入的独立单测（docs/spec-r1-model-prop-injection.md §6，用例注册后不许改）。
// fixture 为内联 PHP，复刻 ZenTaoPHP 注入三要素：基类 `__get` + `loadModel` + `<prop>Model` 类。
// T4=负控(a) 让位删除靶；T7=负控(b) 类存在门删除靶；T8=负控(c) 宿主门删除靶；
// T11=负控(d) 链首重试删除靶；T12=负控(e) ext 候选删除靶。

import (
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
)

// R1 共享 fixture：框架基类（含 1 条 @property 注解 prop，验证注解优先）+ 模型类库。
const r1Framework = `<?php
/**
 * @property taskModel $task
 */
class baseObject
{
    public $post;
    public function __get($name) { return $this->app->modelByGuess($name); }
    protected function loadModel($moduleName = '', $appName = '') { return true; }
}
class baseControl extends baseObject {}
class control extends baseControl {}
class baseModel extends baseObject {}
class model extends baseModel {}
`

const r1Models = `<?php
class taskModel extends model { public function getUserTasks($a) { return array(); } }
class gitlabModel extends model { public function apiGetSinglePipeline($id) { return array(); } }
class personnelModel extends model { public function getList($a) { return array(); } }
class otherModel extends model { public function ping() { return true; } }
class PlainThing {}
`

const r1MainURI = "file:///ci.php"

// r1Host 标准宿主：class ciModel extends model（有 __get+loadModel 继承面，gitlab 未声明未注解）。
const r1Host = `<?php
class ciModel extends model
{
    public function pick()
    {
        $x = $this->gitlab->apiGetSinglePipeline(1);
        return $x;
    }
}
`

// r1Workspace 索引框架+模型文件，返回 workspace（不含主文档）。
func r1Workspace(t *testing.T, extra map[string]string) *index.Workspace {
	t.Helper()
	w := index.New()
	all := map[string]string{"file:///framework.php": r1Framework, "file:///models.php": r1Models}
	for u, s := range extra {
		all[u] = s
	}
	for u, s := range all {
		pf, err := parser.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		w.AddFile(index.BuildFile(u, pf))
	}
	return w
}

// r1Hover 把主文档入索引并按 needle 词尾 hover；scan=true 时模拟扫描态（f==nil，spec §10 口径）。
func r1Hover(t *testing.T, w *index.Workspace, main, needle string, scan bool) *Result {
	t.Helper()
	pf, err := parser.Parse([]byte(main))
	if err != nil {
		t.Fatal(err)
	}
	fi := index.BuildFile(r1MainURI, pf)
	w.AddFile(fi)
	idx := strings.LastIndex(main, needle)
	if idx < 0 {
		t.Fatalf("needle not found: %q", needle)
	}
	off := idx + len(needle)
	if scan {
		return HoverAt(nil, fi, w, []byte(main), off)
	}
	return HoverAt(pf, fi, w, []byte(main), off)
}

// r1HoverAt 同 r1Hover，但 needle 只在 anchor（行级唯一子串，方法声明名等）之后首次出现处取，
// 用于同 fixture 多场景钉准"读取位点"本身（docs/spec-prop-ambiguous-scope.md §4-3）。
func r1HoverAt(t *testing.T, w *index.Workspace, main, anchor, needle string, scan bool) *Result {
	t.Helper()
	pf, err := parser.Parse([]byte(main))
	if err != nil {
		t.Fatal(err)
	}
	fi := index.BuildFile(r1MainURI, pf)
	w.AddFile(fi)
	a := strings.Index(main, anchor)
	if a < 0 {
		t.Fatalf("anchor not found: %q", anchor)
	}
	idx := strings.Index(main[a:], needle)
	if idx < 0 {
		t.Fatalf("needle not found after anchor: %q %q", anchor, needle)
	}
	off := a + idx + len(needle)
	if scan {
		return HoverAt(nil, fi, w, []byte(main), off)
	}
	return HoverAt(pf, fi, w, []byte(main), off)
}

// r1RecvClass 同位点的接收者类（references/completion 入口）。
func r1RecvClass(t *testing.T, w *index.Workspace, main, needle string) (*index.ClassInfo, bool) {
	t.Helper()
	pf, err := parser.Parse([]byte(main))
	if err != nil {
		t.Fatal(err)
	}
	fi := index.BuildFile(r1MainURI, pf)
	w.AddFile(fi)
	idx := strings.LastIndex(main, needle)
	if idx < 0 {
		t.Fatalf("needle not found: %q", needle)
	}
	return ReceiverClass(fi, w, pf, []byte(main), idx)
}

// T1：未注解 prop 词面 hover 按约定补出模型类。
func TestR1PropHoverFires(t *testing.T) {
	w := r1Workspace(t, nil)
	r := r1Hover(t, w, r1Host, "gitlab", false)
	if r == nil {
		t.Fatal("T1: want R1 property result, got nil")
	}
	if r.Kind != KindProperty || r.Type != "gitlabModel" || r.Class != "ciModel" || r.Name != "$gitlab" {
		t.Fatalf("T1: result = %+v", r)
	}
	if !strings.Contains(r.Doc, "R1") {
		t.Fatalf("T1: doc must mark R1 provenance: %q", r.Doc)
	}
	if r.Decl == nil || r.Decl.URI != "file:///models.php" {
		t.Fatalf("T1: decl must jump to model file: %+v", r.Decl)
	}
}

// T2：hop 方法位点（链中段 prop 定型后走正常方法面）。
func TestR1HopMethodFires(t *testing.T) {
	w := r1Workspace(t, nil)
	r := r1Hover(t, w, r1Host, "apiGetSinglePipeline", false)
	if r == nil || r.Kind != KindMethod || r.Class != "gitlabModel" {
		t.Fatalf("T2: result = %+v", r)
	}
	if r.RecvQualified != "gitlabModel" {
		t.Fatalf("T2: recvQualified = %q", r.RecvQualified)
	}
	if r.Decl == nil || r.Decl.URI != "file:///models.php" {
		t.Fatalf("T2: decl = %+v", r.Decl)
	}
}

// T3：ReceiverClass 入口（typed refs / completion 同一条路）。
func TestR1ReceiverClassFires(t *testing.T) {
	w := r1Workspace(t, nil)
	ci, ok := r1RecvClass(t, w, r1Host, "apiGetSinglePipeline")
	if !ok || ci == nil || ci.Name != "gitlabModel" {
		t.Fatalf("T3: recv class = %+v ok=%v", ci, ok)
	}
}

// T4（负控(a)靶）：类体内文本赋值让位——运行期 property_exists 转真，__get 不再触发。
func TestR1YieldsToTextAssignment(t *testing.T) {
	w := r1Workspace(t, nil)
	main := `<?php
class ciModel extends model
{
    public function init()
    {
        $this->gitlab = new stdclass();
    }
    public function pick()
    {
        $x = $this->gitlab->apiGetSinglePipeline(1);
        return $x;
    }
}
`
	if r := r1Hover(t, w, main, "gitlab", false); r != nil {
		t.Fatalf("T4: prop hover must yield to assignment, got %+v", r)
	}
	if r := r1Hover(t, w, main, "apiGetSinglePipeline", false); r != nil {
		t.Fatalf("T4: hop method must yield to assignment, got %+v", r)
	}
}

// T5：显式声明的 prop 让位（既有声明路优先，R1 不覆盖）。
func TestR1YieldsToDeclaredProp(t *testing.T) {
	w := r1Workspace(t, nil)
	main := `<?php
class ciModel extends model
{
    /** @var int */
    public $gitlab;
    public function pick()
    {
        $x = $this->gitlab->apiGetSinglePipeline(1);
        return $x;
    }
}
`
	r := r1Hover(t, w, main, "gitlab", false)
	if r == nil || r.Kind != KindProperty || r.Type == "gitlabModel" {
		t.Fatalf("T5: declared prop must win, got %+v", r)
	}
	if r.Type != "int" {
		t.Fatalf("T5: declared type lost: %+v", r)
	}
}

// T6：@property 注解优先于约定（宿主本地 docblock 压过 R1）。
func TestR1YieldsToAnnotatedProp(t *testing.T) {
	w := r1Workspace(t, nil)
	main := `<?php
/**
 * @property string $gitlab
 */
class ciModel extends model
{
    public function pick()
    {
        $x = $this->gitlab->apiGetSinglePipeline(1);
        return $x;
    }
}
`
	r := r1Hover(t, w, main, "gitlab", false)
	if r == nil || r.Kind != KindProperty || r.Type != "string" {
		t.Fatalf("T6: annotation must win, got %+v", r)
	}
	// 注解 prop 的 hop 仍按注解类型（string 无类 ⇒ 链断），R1 不得越位补模型类
	if r2 := r1Hover(t, w, main, "apiGetSinglePipeline", false); r2 != nil && r2.Class == "gitlabModel" {
		t.Fatalf("T6: hop must not steal annotated prop: %+v", r2)
	}
}

// T7（负控(b)靶）：无 `<prop>Model` 类 ⇒ 类存在门翻回 null（16 个无模块 prop 的守卫）。
func TestR1NoClassNoFire(t *testing.T) {
	w := r1Workspace(t, nil)
	main := `<?php
class ciModel extends model
{
    public function pick()
    {
        $x = $this->weekly->doThing(1);
        return $x;
    }
}
`
	if r := r1Hover(t, w, main, "weekly", false); r != nil {
		t.Fatalf("T7: no-class prop must stay nil, got %+v", r)
	}
	if r := r1Hover(t, w, main, "doThing", false); r != nil {
		t.Fatalf("T7: no-class hop must stay nil, got %+v", r)
	}
}

// T8（负控(c)靶）：宿主无 `__get`+`loadModel` 形状 ⇒ 一律不触发（挡 Think\Model 与自建类）。
func TestR1NonFrameworkHostNoFire(t *testing.T) {
	w := r1Workspace(t, nil)
	main := `<?php
class PlainReport
{
    public function pick()
    {
        $x = $this->gitlab->apiGetSinglePipeline(1);
        return $x;
    }
}
`
	if r := r1Hover(t, w, main, "gitlab", false); r != nil {
		t.Fatalf("T8: non-framework host must not fire, got %+v", r)
	}
	if r := r1Hover(t, w, main, "apiGetSinglePipeline", false); r != nil {
		t.Fatalf("T8: non-framework hop must not fire, got %+v", r)
	}
}

// T9：链中段 cur 声明在另一文件 ⇒ 让位不可证，不猜（宁缺勿错，im 污染形态）。
func TestR1CrossFileCurNoFire(t *testing.T) {
	ann := `<?php
/**
 * @property otherModel $other
 */
class annBase extends baseObject {}
`
	// 宿主继承带 @property otherModel 的基类，链 `$this->other->personnel->getList()`
	// 第二段 cur=otherModel（类体在 models.php ≠ 主文档）⇒ personnel 段不得 R1 补 personnelModel。
	base := `<?php
class ciModel extends annBase
{
    public function pick()
    {
        $x = $this->other->personnel->getList(1);
        return $x;
    }
}
`
	if r := r1Hover(t, r1Workspace(t, map[string]string{"file:///ann.php": ann}), base, "personnel", false); r != nil {
		t.Fatalf("T9: cross-file cur must not fire, got %+v", r)
	}
	if r := r1Hover(t, r1Workspace(t, map[string]string{"file:///ann.php": ann}), base, "getList", false); r != nil {
		t.Fatalf("T9: cross-file hop must not fire, got %+v", r)
	}
}

// T10：扫描态（f==nil，真实 corpus 口径）答案与 AST 态逐字段一致，让位同样成立。
func TestR1ScanStateNoAST(t *testing.T) {
	w := r1Workspace(t, nil)
	r := r1Hover(t, w, r1Host, "apiGetSinglePipeline", true)
	if r == nil || r.Kind != KindMethod || r.Class != "gitlabModel" {
		t.Fatalf("T10: scan-state hop = %+v (want method of gitlabModel)", r)
	}
	r2 := r1Hover(t, w, r1Host, "gitlab", true)
	if r2 == nil || r2.Kind != KindProperty || r2.Type != "gitlabModel" {
		t.Fatalf("T10: scan-state prop = %+v", r2)
	}
	// 让位在扫描态同样成立（f==nil 时走临时解析取类体）
	w2 := r1Workspace(t, nil)
	main := `<?php
class ciModel extends model
{
    public function pick()
    {
        $this->gitlab = new stdclass();
        $x = $this->gitlab->apiGetSinglePipeline(1);
        return $x;
    }
}
`
	if r3 := r1Hover(t, w2, main, "apiGetSinglePipeline", true); r3 != nil {
		t.Fatalf("T10: scan-state assignment yield broken: %+v", r3)
	}
}

// T11（负控(d)靶）：链首污染 `if(cond) $this->…` 的尾段重试。
func TestChainHeadRetry(t *testing.T) {
	w := r1Workspace(t, nil)
	main := `<?php
class ciModel extends model
{
    public function fixParent($action)
    {
        if($action->objectType == 'task') $this->gitlab->apiGetSinglePipeline($action->objectID);
    }
}
`
	r := r1Hover(t, w, main, "apiGetSinglePipeline", false)
	if r == nil || r.Kind != KindMethod || r.Class != "gitlabModel" {
		t.Fatalf("T11: head-polluted chain must resolve via tail retry: %+v", r)
	}
	// 首段污染下的 prop 词面同样要有答
	if r2 := r1Hover(t, w, main, "gitlab", false); r2 == nil || r2.Type != "gitlabModel" {
		t.Fatalf("T11: prop hover on polluted head = %+v", r2)
	}
	// ReceiverClass 入口（references 收窄依赖）
	if ci, ok := r1RecvClass(t, w, main, "apiGetSinglePipeline"); !ok || ci == nil || ci.Name != "gitlabModel" {
		t.Fatalf("T11: ReceiverClass = %+v ok=%v", ci, ok)
	}
}

// T12（负控(e)靶）：候选链 ext 级——只存在 `ext<prop>Model` 时也要命中。
func TestR1ExtCandidateChain(t *testing.T) {
	w := index.New()
	for u, s := range map[string]string{"file:///framework.php": r1Framework} {
		pf, _ := parser.Parse([]byte(s))
		w.AddFile(index.BuildFile(u, pf))
	}
	models := `<?php
class extgitlabModel extends model { public function apiGetSinglePipeline($id) { return array(); } }
`
	pf, _ := parser.Parse([]byte(models))
	w.AddFile(index.BuildFile("file:///models.php", pf))
	r := r1Hover(t, w, r1Host, "apiGetSinglePipeline", false)
	if r == nil || r.Kind != KindMethod || r.Class != "extgitlabModel" {
		t.Fatalf("T12: ext candidate must resolve, got %+v", r)
	}
}

// T13：自指守卫——cur 即 `<prop>Model` 本身（在 gitlabModel 内写 `$this->gitlab->`）时
// 不得注入自身（去掉守卫后 hop 会经自指链答 method of gitlabModel ⇒ 本测试变红）。
func TestR1SelfRefGuard(t *testing.T) {
	w := index.New()
	pf, _ := parser.Parse([]byte(r1Framework))
	w.AddFile(index.BuildFile("file:///framework.php", pf))
	main := `<?php
class gitlabModel extends model
{
    public function m()
    {
        $x = $this->gitlab->apiGet(1);
        return $x;
    }
    public function apiGet($a) { return array(); }
}
`
	if r := r1Hover(t, w, main, "gitlab", false); r != nil {
		t.Fatalf("T13: self-ref prop must not be injected, got %+v", r)
	}
	if r := r1Hover(t, w, main, "apiGet", false); r != nil {
		t.Fatalf("T13: self-ref hop must not be injected, got %+v", r)
	}
}

// 附加守卫：框架对象超全局（baseObject 显式声明的 post）不被 R1 抢占。
func TestR1FrameworkObjectUntouched(t *testing.T) {
	w := r1Workspace(t, map[string]string{"file:///postmodel.php": `<?php
class postModel extends model {}
`})
	main := `<?php
class ciModel extends model
{
    public function pick()
    {
        $x = $this->post;
        return $x;
    }
}
`
	r := r1Hover(t, w, main, "post", false)
	if r == nil || r.Type == "postModel" {
		t.Fatalf("guard: declared framework object must not be R1'd: %+v", r)
	}
}

// 附加守卫：让位扫描不吞前缀名（`$this->gitlabSync =` 不得让 `gitlab` 让位）。
func TestR1PrefixAssignmentNotSwallowed(t *testing.T) {
	w := r1Workspace(t, nil)
	main := `<?php
class ciModel extends model
{
    public function pick()
    {
        $this->gitlabSync = 1;
        $x = $this->gitlab->apiGetSinglePipeline(1);
        return $x;
    }
}
`
	if r := r1Hover(t, w, main, "apiGetSinglePipeline", false); r == nil || r.Class != "gitlabModel" {
		t.Fatalf("prefix-guard: R1 must still fire: %+v", r)
	}
}

// ---------------------------------------------------------------------------
// 函数作用域收窄（docs/spec-prop-ambiguous-scope.md §2/§4-3，T14–T18）
// r1ScopeHost 一份 fixture 钉全五条规则：
//   - sameFn：同函数先赋值后读取 ⇒ 弃权（§2.1-1，负控核心）；
//   - siblingSet 普通赋值 + readSibling 读取 ⇒ 背书（§2.1-4，收窄增量；改前此类读取被连坐）；
//   - __construct 给 team 赋值 + readCtorInit 读取 ⇒ 仍弃权（§2.1-3 跨方法初始化）；
//   - refSet `=&` 给 flow 赋值 + readFlowRef 读取 ⇒ 仍弃权（§2.1-2 引用赋值）；
//   - closureScope 内闭包给 weekly 赋值 + 同方法读取 ⇒ 弃权（§2.2 闭包折叠进外层 F）。
// ---------------------------------------------------------------------------

const r1ScopeHost = `<?php
class scopeCase extends model
{
    public $post;
    public function sameFn()
    {
        $this->gitlab = new stdclass();
        $x = $this->gitlab->apiGetSinglePipeline(1);
        return $x;
    }
    public function siblingSet()
    {
        $this->gitlab = new stdclass();
    }
    public function readSibling()
    {
        $x = $this->gitlab->apiGetSinglePipeline(2);
        return $x;
    }
    public function __construct()
    {
        $this->team = new stdclass();
    }
    public function readCtorInit()
    {
        $x = $this->team->listTeams(3);
        return $x;
    }
    public function refSet($obj)
    {
        $this->flow =& $obj;
    }
    public function readFlowRef()
    {
        $x = $this->flow->trackFlow(4);
        return $x;
    }
    public function closureScope()
    {
        $fn = function () { $this->weekly = new stdclass(); };
        $fn();
        $x = $this->weekly->rollWeekly(5);
        return $x;
    }
}
`

// r1ScopeWorkspace 在共享 fixture 之上补 team/flow/weekly 三个模型类（r1Models 无）。
func r1ScopeWorkspace(t *testing.T) *index.Workspace {
	t.Helper()
	w := r1Workspace(t, map[string]string{"file:///scope_models.php": `<?php
class teamModel extends model { public function listTeams($a) { return array(); } }
class flowModel extends model { public function trackFlow($a) { return array(); } }
class weeklyModel extends model { public function rollWeekly($a) { return array(); } }
`})
	return w
}

func assertNilAt(t *testing.T, tag string, r *Result) {
	t.Helper()
	// 弃权面：不得给出 R1 背书（魔术兜底的 "__call 魔术分派" 弱答同样不许出现在本 fixture）。
	if r != nil && (r.Type == "gitlabModel" || r.Type == "teamModel" || r.Type == "flowModel" ||
		r.Type == "weeklyModel" || r.Class == "gitlabModel" || r.Class == "teamModel" ||
		r.Class == "flowModel" || r.Class == "weeklyModel" || r.Doc == "__call 魔术分派") {
		t.Fatalf("%s: must stay abstained, got %+v", tag, r)
	}
}

// T14（正控，§2.1-4）：兄弟普通方法的赋值不再连坐——readSibling 的 prop 与 hop 都须背书。
// 删除收窄（窗口回到类体级）后本测试变红。
func TestR1ScopeSiblingAssignEndorses(t *testing.T) {
	w := r1ScopeWorkspace(t)
	if r := r1HoverAt(t, w, r1ScopeHost, "readSibling", "gitlab", false); r == nil || r.Kind != KindProperty || r.Type != "gitlabModel" {
		t.Fatalf("T14: sibling-read prop must be endorsed after narrowing: %+v", r)
	}
	if r := r1HoverAt(t, w, r1ScopeHost, "readSibling", "apiGetSinglePipeline", false); r == nil || r.Kind != KindMethod || r.Class != "gitlabModel" {
		t.Fatalf("T14: sibling-read hop must be endorsed after narrowing: %+v", r)
	}
}

// T15（负控，§2.1-1）：同函数先赋值后读取 ⇒ 必须仍弃权。
// prop 锚取赋值句之后首个 `gitlab`＝同函数的读取位点本体（非赋值位点）。
func TestR1ScopeSameFuncAssignYields(t *testing.T) {
	w := r1ScopeWorkspace(t)
	assertNilAt(t, "T15 prop", r1HoverAt(t, w, r1ScopeHost, "new stdclass();", "gitlab", false))
	assertNilAt(t, "T15 hop", r1HoverAt(t, w, r1ScopeHost, "sameFn", "apiGetSinglePipeline", false))
}

// T16（负控，§2.1-3）：构造器赋值 = 跨方法初始化 ⇒ 其他方法读取仍全类弃权。
func TestR1ScopeCtorInitYields(t *testing.T) {
	w := r1ScopeWorkspace(t)
	assertNilAt(t, "T16 prop", r1HoverAt(t, w, r1ScopeHost, "readCtorInit", "team", false))
	assertNilAt(t, "T16 hop", r1HoverAt(t, w, r1ScopeHost, "readCtorInit", "listTeams", false))
}

// T17（负控，§2.1-2）：兄弟方法里的引用赋值 `=&` ⇒ 读取位点仍弃权（引用生命周期文本不可证）。
func TestR1ScopeRefAssignYields(t *testing.T) {
	w := r1ScopeWorkspace(t)
	assertNilAt(t, "T17 hop", r1HoverAt(t, w, r1ScopeHost, "readFlowRef", "trackFlow", false))
}

// T18（负控，§2.2）：闭包体内的赋值折叠进外层方法作用域 ⇒ 同方法读取弃权。
func TestR1ScopeClosureFoldedYields(t *testing.T) {
	w := r1ScopeWorkspace(t)
	assertNilAt(t, "T18 hop", r1HoverAt(t, w, r1ScopeHost, "closureScope", "rollWeekly", false))
}

// T19：扫描态（f==nil）与 AST 态逐判据一致（§2 规则在临时解析路径同样成立）。
func TestR1ScopeScanStateParity(t *testing.T) {
	w := r1ScopeWorkspace(t)
	if r := r1HoverAt(t, w, r1ScopeHost, "readSibling", "apiGetSinglePipeline", true); r == nil || r.Class != "gitlabModel" {
		t.Fatalf("T19: scan-state narrowing lost: %+v", r)
	}
	assertNilAt(t, "T19 sameFn", r1HoverAt(t, w, r1ScopeHost, "sameFn", "apiGetSinglePipeline", true))
	assertNilAt(t, "T19 ctor", r1HoverAt(t, w, r1ScopeHost, "readCtorInit", "listTeams", true))
	assertNilAt(t, "T19 ref", r1HoverAt(t, w, r1ScopeHost, "readFlowRef", "trackFlow", true))
}
