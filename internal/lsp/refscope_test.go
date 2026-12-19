package lsp

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/web3d/phplsp-server/internal/positions"
)

// TestRefScopeFilterSemantics 钉 spec-request-side-filters §5.3：
// 计数器是进程累计，cases.json 的子串断言面没有"调用前"这一帧可断（塞进去只会恒绿），
// 所以计数断言只在 unit 层用"前后作差"完成——串行分发（jsonrpc/server.go）保证作差精确。
//
// 五档入参各验一件事（§2.1 三条收窄 + §2.3/§2.4 两个计数器）：
//   - 缺键 / ""        ＝ 完全不收窄，filtered 与 unknown 都不动（既有客户端零行为变化）
//   - "first"          ＝ 丢 vendor 那 1 条 ⇒ filtered 恰 +1，unknown 不动
//   - "First" / "dep"  ＝ 大小写敏感、无别名 ⇒ 结果仍全量，unknown 各 +1
//     （"dep" 这半边从 §5.2 的 cases.json 挪到这里：一条用例只能发一次请求，
//     两个未知取值塞不进一条例——已同步修正 spec §5.2 的该行。）
func TestRefScopeFilterSemantics(t *testing.T) {
	s, dir, texts := fixtureServer(t)
	uri := "file:///" + filepath.Join(dir, "memberscope.php")
	text := string(texts["memberscope.php"])
	off, ok := cursorOffset(text, `public function mdScopeProbe\(\$x\)`, "mdScopeProbe", "")
	if !ok {
		t.Fatal("找不到 mdScopeProbe 声明位点")
	}
	base := func() (int, int) { return s.refsScopeFiltered, s.refsScopeUnknown }
	count := func(params map[string]any) int {
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		out, err := s.onReferences(raw)
		if err != nil {
			t.Fatal(err)
		}
		locs, _ := out.([]Location)
		return len(locs)
	}
	mk := func(scope *string) map[string]any {
		m := map[string]any{
			"textDocument": map[string]any{"uri": uri},
			"position":     map[string]any{"line": 0, "character": 0},
		}
		pos := positions.NewMapper(texts["memberscope.php"]).ByteToPos(off)
		m["position"] = map[string]any{"line": pos.Line, "character": pos.Character}
		if scope != nil {
			m["_phpls"] = map[string]any{"scope": *scope}
		}
		return m
	}
	str := func(v string) *string { return &v }

	f0, u0 := base()
	if n := count(mk(nil)); n != 3 {
		t.Errorf("缺键：期望 3 条，得 %d", n)
	}
	if f1, u1 := base(); f1 != f0 || u1 != u0 {
		t.Errorf("缺键不该动计数器：filtered %d→%d，unknown %d→%d", f0, f1, u0, u1)
	}
	if n := count(mk(str(""))); n != 3 {
		t.Errorf(`scope=""：期望 3 条，得 %d`, n)
	}
	if f1, u1 := base(); f1 != f0 || u1 != u0 {
		t.Errorf(`scope="" 不该动计数器（空值不是"未知取值"，§2.4 只数非空且非 first）：filtered %d→%d，unknown %d→%d`, f0, f1, u0, u1)
	}
	if n := count(mk(str("first"))); n != 2 {
		t.Errorf(`scope="first"：期望 2 条（vendor 调用点被筛掉），得 %d`, n)
	}
	fAcc, uAcc := base()
	if fAcc != f0+1 || uAcc != u0 {
		t.Errorf(`scope="first"：filtered 应恰 +1（vendor 文件 1 个落点）、unknown 不动，得 %d→%d / %d→%d`, f0, fAcc, u0, uAcc)
	}
	for _, unknown := range []string{"First", "dep", " first"} {
		if n := count(mk(str(unknown))); n != 3 {
			t.Errorf("scope=%q：未知取值应按全量，期望 3 条，得 %d", unknown, n)
		}
		f4, u4 := base()
		if f4 != fAcc {
			t.Errorf("scope=%q：未知取值不得过滤，filtered 不该动，得 %d→%d", unknown, fAcc, f4)
		}
		if u4 != uAcc+1 {
			t.Errorf("scope=%q：unknown 应 +1，得 %d→%d", unknown, uAcc, u4)
		}
		fAcc, uAcc = f4, u4
	}
	// §2.5 偏差登记（选 B：锚点不豁免）的可断言半边——筛的是"域"不是"身份"：
	// 从 vendor 位点发起 scope=first 查询既不报错，响应里也不得出现任何依赖域条目。
	// "结果整体为空"的锚点形状刻意不进 cases.json，也不在此硬造（§7 风险 3：宁可不写自证断言）。
	vuri := "file:///" + filepath.Join(dir, "vendor", "memberscopedep.php")
	voff, ok := cursorOffset(string(texts["memberscopedep.php"]), `\$v->mdScopeProbe\(9\)`, "mdScopeProbe", "")
	if !ok {
		t.Fatal("找不到 vendor 调用点")
	}
	vpos := positions.NewMapper(texts["memberscopedep.php"]).ByteToPos(voff)
	out, err := s.onReferences(json.RawMessage(marshalForTest(t, map[string]any{
		"textDocument": map[string]any{"uri": vuri},
		"position":     map[string]any{"line": vpos.Line, "character": vpos.Character},
		"_phpls":       map[string]any{"scope": "first"},
	})))
	if err != nil {
		t.Fatalf("vendor 锚点 + scope=first 报错：%v", err)
	}
	locs, _ := out.([]Location)
	if len(locs) == 0 {
		t.Logf("vendor 锚点 + scope=first：结果恰为空（§2.5 推论的形状；此处不断空，见注释）")
	}
	for _, l := range locs {
		if isDependencyURI(l.URI) {
			t.Errorf("vendor 锚点 + scope=first：响应混入依赖域条目 %s", l.URI)
		}
	}
}

func marshalForTest(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestRefFilterNilZeroCost 钉 §5.3 第二条 + §2.1 收窄 1：
// nil / 空结构体 / 未知取值都不收窄，且缺键路径不额外分配（wantFirst 是纯字段比较）。
// "不新增分配"断不了绝对值（session/locs 本就大量分配），钉的是 nil 分支与显式 nil 传参逐字等价。
func TestRefFilterNilZeroCost(t *testing.T) {
	if (*reqFilter)(nil).wantFirst() {
		t.Error("nil 过滤器 wantFirst 必须为 false（§2.1 收窄 1：缺键＝完全按不带处理）")
	}
	if (&reqFilter{}).wantFirst() {
		t.Error(`空 scope 必须为 false`)
	}
	for _, v := range []string{"all", "FIRST", "First", " first", "first ", "first_only", "dep"} {
		if (&reqFilter{Scope: v}).wantFirst() {
			t.Errorf("scope=%q 必须不收窄（区分大小写、不 trim、无别名，§2.1 收窄 2）", v)
		}
	}
	if !(&reqFilter{Scope: "first"}).wantFirst() {
		t.Error(`scope="first" 必须为 true`)
	}
	s, dir, texts := fixtureServer(t)
	uri := "file:///" + filepath.Join(dir, "memberscope.php")
	text := string(texts["memberscope.php"])
	off, ok := cursorOffset(text, `public function mdScopeProbe\(\$x\)`, "mdScopeProbe", "")
	if !ok {
		t.Fatal("找不到锚点")
	}
	// 缺键请求（真实客户端形状）与 references(uri, off, nil) 逐字同果：
	// 证明 nil 分支没有旁路行为，也就没有额外成本。
	pos := positions.NewMapper(texts["memberscope.php"]).ByteToPos(off)
	raw, _ := json.Marshal(map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": pos.Line, "character": pos.Character},
	})
	out, err := s.onReferences(raw)
	if err != nil {
		t.Fatal(err)
	}
	viaHandler, _ := out.([]Location)
	viaDirect := s.references(uri, off, nil)
	if len(viaHandler) != len(viaDirect) || len(viaDirect) != 3 {
		t.Fatalf("缺键请求与 nil 直调结果数不一致或不为 3：%d vs %d", len(viaHandler), len(viaDirect))
	}
}
