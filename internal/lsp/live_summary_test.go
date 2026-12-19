package lsp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// liveLines 把 live 段摊成可断言文本（写法照 internal/lsp/impact_summary_test.go 的
// impactSummary：**每条事实一行**，坐标 1 基、file 仓库相对，于是 cases.json 的 notContains
// 能直接点名"class/ 那条不该是 declaredIn"，而不是靠总数碰运气）。
//
// live==nil 渲染单行 "live none"：让"没有 live 段"这条否定断言在同一份 hay 里有正向锚可钉
// （testdata/agent/AB-PROTOCOL.md 第 10 条：否定断言必须与非空前提同条）。
func liveLines(l *liveInfo) []string {
	if l == nil {
		return []string{"live none"}
	}
	head := fmt.Sprintf(
		"live class=%s declaredIn=%s line=%d basis=%s rule=%s conf=%s artifact=%s present=%v",
		l.Class, l.DeclaredIn, l.Line, l.Basis, l.Rule, l.Confidence, l.RuntimeArtifact, l.RuntimeArtifactPresent)
	if l.ExtensionLevel > 0 {
		head += fmt.Sprintf(" level=%d", l.ExtensionLevel)
	}
	if len(l.MergedFrom) > 0 {
		head += " merged=" + strings.Join(l.MergedFrom, ",")
	}
	out := []string{head}
	for _, e := range l.Excluded {
		out = append(out, fmt.Sprintf("  excl %s:%d %s", e.File, e.Line, e.Reason))
	}
	if l.NextHop != nil {
		out = append(out, fmt.Sprintf("  hop %s:%d via=%s", l.NextHop.File, l.NextHop.Line, l.NextHop.Via))
	}
	return out
}

// membersLiveSummary 是 $/phpls/members + withLive 的归一化视图：
// items 段沿用 membersSummary 的既有渲染（一字不改），live 段作为**追加行**并进来。
func membersLiveSummary(res membersResult, texts map[string][]byte) resultSummary {
	sm := membersSummary(res, texts)
	live := liveLines(res.Live)
	if sm.text == "" {
		sm.text = strings.Join(live, "\n")
	} else {
		sm.text += "\n" + strings.Join(live, "\n")
	}
	if res.Live != nil {
		sm.nonEmpty = true
		for _, f := range res.Live.Excluded {
			sm.basenames = append(sm.basenames, f.File)
			if txt := lineAt(texts, f.File, f.Line); txt != "" {
				sm.lines = append(sm.lines, txt)
			}
		}
		if res.Live.NextHop != nil {
			sm.basenames = append(sm.basenames, res.Live.NextHop.File)
		}
	}
	return sm
}

// TestLiveSummaryShape 是渲染自身的守卫：空集不许被打成 "null"，
// 且 declaredIn/excluded/nextHop 三块都要有稳定字面锚（cases 靠这些字串断言）。
func TestLiveSummaryShape(t *testing.T) {
	absent := liveLines(nil)
	if strings.Join(absent, "\n") != "live none" {
		t.Errorf("nil 段应渲染成 live none，实得 %v", absent)
	}
	empty := membersLiveSummary(membersResult{Live: &liveInfo{
		Class: "extlvimModel", Basis: basisFailOpen, Rule: liveRuleZentaoMerge,
		Confidence: "high", MergedFrom: []string{}, Excluded: []liveExcluded{},
		RuntimeArtifact: "tmp/model/lvim.php",
	}}, nil)
	if strings.Contains(empty.text, "null") {
		t.Errorf("空数组渲染出现 null 字样，违反 §3.1 空值口径：%q", empty.text)
	}
	for _, want := range []string{"live class=extlvimModel", "declaredIn= line=0", "artifact=tmp/model/lvim.php present=false"} {
		if !strings.Contains(empty.text, want) {
			t.Errorf("渲染缺片段 %q：\n%s", want, empty.text)
		}
	}
	full := liveLines(&liveInfo{
		Class: "extlvimModel", DeclaredIn: "module/lvim/ext/model/xuanxuan.php", Line: 2,
		Basis: basisFailOpen, Rule: liveRuleZentaoMerge, Confidence: "medium", ExtensionLevel: 1,
		MergedFrom:      []string{"module/lvim/ext/model/a.php", "module/lvim/ext/model/z.php"},
		Excluded:        []liveExcluded{{File: "module/lvim/ext/model/class/x.class.php", Line: 4, Reason: liveReasonNotMergedClass}},
		NextHop:         &liveNextHop{File: "module/lvim/ext/model/class/x.class.php", Line: 4, Via: "loadExtension('x')"},
		RuntimeArtifact: "tmp/model/lvim.php", RuntimeArtifactPresent: true,
	})
	joined := strings.Join(full, "\n")
	for _, want := range []string{"level=1", "merged=module/lvim/ext/model/a.php,module/lvim/ext/model/z.php",
		"excl module/lvim/ext/model/class/x.class.php:4 " + liveReasonNotMergedClass,
		"hop module/lvim/ext/model/class/x.class.php:4 via=loadExtension('x')"} {
		if !strings.Contains(joined, want) {
			t.Errorf("渲染缺片段 %q：\n%s", want, joined)
		}
	}
}

// TestLiveResponseEmptyArrays 钉响应层的空值口径：live 段一旦产出，两个数组字段序列化必须是 [] 不是 null。
func TestLiveResponseEmptyArrays(t *testing.T) {
	raw, err := json.Marshal(&liveInfo{Excluded: []liveExcluded{}, MergedFrom: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"mergedFrom":[]`, `"excluded":[]`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("序列化缺 %s：%s", want, raw)
		}
	}
	if strings.Contains(string(raw), "null") {
		t.Errorf("live 段序列化出现 null：%s", raw)
	}
	// nextHop 取不到时键省略（不是 "nextHop":null），live 段整体未产出时键也省略。
	type host struct {
		Live *liveInfo `json:"live,omitempty"`
	}
	b, err := json.Marshal(host{})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "{}" {
		t.Errorf("默认关时 live 键不该出现，实得 %s", b)
	}
}

// TestLiveWireRoundTripKeepsFields 钉 live 段的 JSON 标签：线面（wireSummary）只读 JSON 键名，
// 少写一个 tag 或拼错键名，内部流全绿而线上静默丢字段——这条是那个盲区的守卫。
func TestLiveWireRoundTripKeepsFields(t *testing.T) {
	in := membersResult{Query: "lvAlive", Total: 2, Members: []memberItem{{Name: "lvAlive", Kind: "method"}},
		Live: &liveInfo{
			Class: "extlvimModel", DeclaredIn: "module/lvim/ext/model/xuanxuan.php", Line: 2,
			Basis: basisFailOpen, Rule: liveRuleZentaoMerge, Confidence: "medium", ExtensionLevel: 1,
			MergedFrom:      []string{"module/lvim/ext/model/xuanxuan.php"},
			Excluded:        []liveExcluded{{File: "module/lvim/model.php", Line: 6, Reason: liveReasonOverridden}},
			NextHop:         &liveNextHop{File: "module/lvim/ext/model/class/xuanxuan.class.php", Line: 4, Via: "loadExtension('xuanxuan')"},
			RuntimeArtifact: "tmp/model/lvim.php", RuntimeArtifactPresent: true,
		}}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out membersResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Live == nil {
		t.Fatalf("live 段没过线：\n%s", raw)
	}
	if out.Live.DeclaredIn != in.Live.DeclaredIn || out.Live.Line != in.Live.Line ||
		out.Live.Class != in.Live.Class || out.Live.Basis != in.Live.Basis ||
		out.Live.Rule != in.Live.Rule || out.Live.Confidence != in.Live.Confidence ||
		out.Live.ExtensionLevel != in.Live.ExtensionLevel ||
		out.Live.RuntimeArtifact != in.Live.RuntimeArtifact ||
		out.Live.RuntimeArtifactPresent != in.Live.RuntimeArtifactPresent {
		t.Errorf("live 段标量字段过线漂移：\n%+v", out.Live)
	}
	if strings.Join(out.Live.MergedFrom, ",") != strings.Join(in.Live.MergedFrom, ",") {
		t.Errorf("mergedFrom 过线漂移：%v", out.Live.MergedFrom)
	}
	if len(out.Live.Excluded) != 1 || out.Live.Excluded[0].Reason != liveReasonOverridden ||
		out.Live.Excluded[0].File != "module/lvim/model.php" || out.Live.Excluded[0].Line != 6 {
		t.Errorf("excluded 过线漂移：%+v", out.Live.Excluded)
	}
	if out.Live.NextHop == nil || out.Live.NextHop.Via != "loadExtension('xuanxuan')" {
		t.Errorf("nextHop 过线漂移：%+v", out.Live.NextHop)
	}
	// 平级段：live 键必须与 members 键同级，不嵌进 items（§4.2 的平级段承诺）。
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatal(err)
	}
	if _, has := shape["live"]; !has {
		t.Errorf("响应顶层缺 live 键：%s", raw)
	}
	if strings.Contains(string(shape["members"]), `"live"`) {
		t.Errorf("live 被塞进 members 条目里：%s", shape["members"])
	}
}

// TestLiveHarnessDispatch 钉两套 harness 的接线：runRequest 的 membersLive 分支与
// 线面 wireMethod/wireParams/wireSummary 三处必须都能把 live 段渲染出来。
// 为什么要在单测里驱动它：cases.json 由主控注册（本片禁改），若只留分支不驱动，
// "接了线但没人走"就是 WIRE 静默跳过那一类盲区。
func TestLiveHarnessDispatch(t *testing.T) {
	s, dir, texts := fixtureServer(t)
	c := cCase{ID: "live-dispatch", Request: "membersLive", File: "livemerge.php",
		Params: json.RawMessage(`{"host":"ZtLvMergeModel","name":"ztLvTarget","withLive":true}`)}
	res, err := s.onMembers(c.Params)
	if err != nil {
		t.Fatal(err)
	}
	mres, _ := res.(membersResult)
	if len(mres.Members) == 0 {
		t.Fatalf("前提：fixture 声明面应命中")
	}
	sm, handled := runRequest(s, c, "file:///"+filepath.Join(dir, c.File), 0, dir, texts)
	if !handled {
		t.Fatalf("runRequest 未接管 request=membersLive")
	}
	if !strings.Contains(sm.text, "live none") {
		t.Errorf("扁平 fixture 树应渲染 live none，实得 %q", sm.text)
	}
	if !strings.Contains(sm.text, "member method ZtLvMergeModel::ztLvTarget") {
		t.Errorf("items 段应沿用 membersSummary 的既有行式，实得 %q", sm.text)
	}

	// 线面：方法名必须是 $/phpls/members（withLive 不是新方法名），params 原样透传。
	supp, method := wireMethod(c.Request)
	if !supp || method != "$/phpls/members" {
		t.Errorf("wireMethod(membersLive) = (%v,%q)，应为 ($/phpls/members)", supp, method)
	}
	if got := wireParams(c, "file:///x.php", 0, 0); len(mustJSON(t, got)) == 0 {
		t.Errorf("wireParams(membersLive) 丢了入参：%v", got)
	}
	raw, err := json.Marshal(mres)
	if err != nil {
		t.Fatal(err)
	}
	wsm, ok := wireSummary(c.Request, raw, "file:///x.php", texts)
	if !ok {
		t.Fatalf("wireSummary 未接管 membersLive")
	}
	if wsm.text != sm.text {
		t.Errorf("内部流与线流渲染不一致：\n内部=%q\n线=%q", sm.text, wsm.text)
	}
}

// TestLiveSuggestedCasesRender 把"建议进 cases.json 的那批用例"的渲染面就地钉住：
// 本片禁改 testdata/cases.json（注册时机由主控持锁），所以用例文本先在单测里跑一遍，
// 免得注册后才发现断言面写错（AB-PROTOCOL 第 10 条：否定断言必须与非空前提同条）。
func TestLiveSuggestedCasesRender(t *testing.T) {
	s, dir, texts := fixtureServer(t)
	type c struct {
		params   string
		file     string
		find     string
		contains []string
		absent   []string
	}
	cases := []c{
		// ① 扁平树：items 面照旧命中，live 面必须无结论（路径形状不符 loader 约定）。
		{params: `{"host":"ZtLvMergeModel","name":"ztLvTarget","withLive":true}`,
			file: "livemerge.php", find: "class ZtLvMergeModel",
			contains: []string{"member method ZtLvMergeModel::ztLvTarget", "live none"},
			absent:   []string{"declaredIn=", "excl ", "hop "}},
		// ② N8 形状件（liveclass.php 里 $this->ztlvassign = new stdClass()）：有声明、无 live。
		{params: `{"host":"ZtLvAssignModel","name":"ztLvAssignTarget","withLive":true}`,
			file: "liveclass.php", find: "class ZtLvAssignModel",
			contains: []string{"member method ZtLvAssignModel::ztLvAssignTarget", "live none"},
			absent:   []string{"declaredIn="}},
		// ③ class/ 件当宿主（ZtLvXuanZtLvMerge）：声明面命中，运行期结论仍须由路径背书。
		{params: `{"host":"ZtLvXuanZtLvMerge","name":"ztLvTarget","withLive":true}`,
			file: "liveclass.php", find: "class ZtLvXuanZtLvMerge",
			contains: []string{"member method ZtLvXuanZtLvMerge::ztLvTarget", "live none"},
			absent:   []string{"declaredIn="}},
		// ④ 属性查询不猜（片段里的属性声明不进索引）。
		{params: `{"host":"ZtLvMergeModel","name":"ztLvProp","kind":"property","withLive":true}`,
			file: "livemerge.php", find: "public \\$ztLvProp",
			contains: []string{"member property ZtLvMergeModel::$ztLvProp", "live none"},
			absent:   []string{"declaredIn="}},
		// ⑤ 无 host 的整词面：items 命中两条宿主声明，live 必须缺席（§4.2 的判定是逐宿主的）。
		{params: `{"name":"ztLvTarget","withLive":true}`,
			file: "livehook.php", find: "public function ztLvTarget",
			contains: []string{"member method ZtLvMergeModel::ztLvTarget",
				"member method ZtLvXuanZtLvMerge::ztLvTarget", "live none"},
			// 无 class 声明的片段件在 items 面上结构性读不到＝§2.2 缺口机理，live 不许偷偷补全。
			absent: []string{"class=ext", "member function", "member property"}},
	}
	for _, tc := range cases {
		cc := cCase{ID: "render", Request: "membersLive", File: tc.file, Find: tc.find,
			Params: json.RawMessage(tc.params)}
		// 锚点必须定位得了：主/线两套 harness 都是先按 find/at 算光标，定位失败即 notLocated 判红。
		if _, ok := cursorOffset(string(texts[tc.file]), tc.find, "", ""); !ok {
			t.Errorf("用例锚点 %q 在 %s 里找不到", tc.find, tc.file)
		}
		sm, handled := runRequest(s, cc, "file:///"+filepath.Join(dir, cc.File), 0, dir, texts)
		if !handled {
			t.Fatalf("runRequest 未接管：%s", tc.params)
		}
		for _, want := range tc.contains {
			if !strings.Contains(sm.text, want) {
				t.Errorf("params=%s 缺 contains %q；hay=%q", tc.params, want, trunc(sm.text))
			}
		}
		for _, bad := range tc.absent {
			if strings.Contains(sm.text, bad) {
				t.Errorf("params=%s 不应含 %q；hay=%q", tc.params, bad, trunc(sm.text))
			}
		}
	}
}
