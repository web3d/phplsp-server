package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadGoldScopeFilter 钉住金标的第二层口径：closed = 题目唯一决定的落点，
// open = "列出其它同类点" 这类没有边界的枚举。
// 把 open 混进召回分母，量到的是"答题方与金标作者想到一起没有"，不是理解能力：
// T3 六个运行全部 recall=0.4706 且漏的是同一批 open 行，就是这个假象。
func TestLoadGoldScopeFilter(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "G.json")
	body := `{"task":"G","locations":[
	 {"file":"a.php","line":10,"kind":"definition","scope":"closed"},
	 {"file":"b.php","line":20,"kind":"call","scope":"closed"},
	 {"file":"c.php","line":30,"kind":"call","scope":"open"},
	 {"file":"d.php","line":40,"kind":"call"}
	]}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, all, err := loadGold(p, "", ""); err != nil || len(all) != 4 {
		t.Fatalf("不过滤 = %d 条 want 4 (err=%v)", len(all), err)
	}
	// 未标 scope 的行按 closed 处理：老金标不因新字段而静默缩小分母。
	_, closed, err := loadGold(p, "", "closed")
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 3 {
		t.Fatalf("closed = %d 条 want 3（open 剔除，未标注按 closed）：%+v", len(closed), closed)
	}
	for _, l := range closed {
		if l.File == "c.php" {
			t.Fatalf("open 行漏进了 closed 分母：%+v", l)
		}
	}
	// scope 与 kind 是两条独立的过滤轴，叠加时取交集。
	_, both, err := loadGold(p, "definition", "closed")
	if err != nil {
		t.Fatal(err)
	}
	if len(both) != 1 || both[0].File != "a.php" {
		t.Fatalf("kind+scope 叠加 = %+v want 只剩 a.php", both)
	}
}

// TestScorerDetectsInjectedMisses 是 spec §7.3 要求的 harness 自检：
// 故意造一份"已知漏 3 点"的实际结果，打分器必须把这三点原样报出来。
// 报不出 → 打分器无效 → 本轮所有 A/B 数字作废，不得对外引用。
func TestScorerDetectsInjectedMisses(t *testing.T) {
	gold := []loc{
		{File: "module/task/model.php", Line: 1442},
		{File: "module/task/control.php", Line: 782},
		{File: "module/task/control.php", Line: 1075},
		{File: "module/repo/model.php", Line: 1625},
		{File: "module/docs/model.php", Line: 88},
		{File: "module/task/model.php", Line: 1500},
		{File: "module/main/control.php", Line: 210},
		{File: "module/front/control.php", Line: 33},
	}
	// 实际结果 = 金标去掉第 2、4、7 条（索引 1、3、6）。
	drop := map[int]bool{1: true, 3: true, 6: true}
	var returned []loc
	for i, g := range gold {
		if !drop[i] {
			returned = append(returned, g)
		}
	}
	r := scoreSet(gold, returned, 2)
	if r.GoldTotal != len(gold) {
		t.Fatalf("goldTotal = %d want %d", r.GoldTotal, len(gold))
	}
	if r.Hit != 5 {
		t.Fatalf("hit = %d want 5", r.Hit)
	}
	wantMissing := []loc{gold[1], gold[3], gold[6]}
	if len(r.Missing) != len(wantMissing) {
		t.Fatalf("missing = %+v，注入 3 处却报出 %d 处——打分器无效，本轮数字不得引用", r.Missing, len(r.Missing))
	}
	for i, w := range wantMissing {
		if r.Missing[i] != w {
			t.Fatalf("missing[%d] = %+v want %+v（顺序或内容不符，自检未通过）", i, r.Missing[i], w)
		}
	}
	if r.Recall < 0.62 || r.Recall > 0.63 {
		t.Fatalf("recall = %v want 5/8=0.625", r.Recall)
	}
}

// TestScorerCountsFalsePositives 自检误报侧：多给的落点必须进 Extra 并压低精度。
func TestScorerCountsFalsePositives(t *testing.T) {
	gold := []loc{{File: "a.php", Line: 10}, {File: "b.php", Line: 20}}
	returned := []loc{
		{File: "a.php", Line: 10},
		{File: "b.php", Line: 20},
		{File: "c.php", Line: 30},
		{File: "a.php", Line: 999},
	}
	r := scoreSet(gold, returned, 2)
	if r.Hit != 2 || len(r.Extra) != 2 {
		t.Fatalf("hit=%d extra=%+v want 2 与 2 条误报", r.Hit, r.Extra)
	}
	if r.Precision < 0.49 || r.Precision > 0.51 {
		t.Fatalf("precision = %v want 0.5", r.Precision)
	}
	if r.Recall != 1 {
		t.Fatalf("recall = %v want 1", r.Recall)
	}
}

// TestScorerRejectsEmptyGold 是坏尺子的最危险形态：金标为空时若给 recall=1.0，
// 裸跑组会与带桥组一起"满分"，A/B 差分永远显著为 0 却看起来全绿。
// 必须显式判为无效，而不是算出一个漂亮的 1.0。
func TestScorerRejectsEmptyGold(t *testing.T) {
	r := scoreSet(nil, []loc{{File: "a.php", Line: 1}}, 2)
	if r.Valid {
		t.Fatalf("金标为空却判为有效（recall=%v）——空金标必须让打分失效", r.Recall)
	}
	if r.Reason == "" {
		t.Fatalf("失效但无原因说明")
	}
}

// TestScorerNormalizesPathsAndLineTolerance 验证路径口径：绝对路径与仓库相对路径
// 必须能对上（否则 probe 走线返回 file:// 绝对路径，金标是相对路径，会全判 miss）。
func TestScorerNormalizesPathsAndLineTolerance(t *testing.T) {
	gold := []loc{{File: "module/task/model.php", Line: 1442}}
	returned := []loc{{File: "/example/corpora/pms-fork/module/task/model.php", Line: 1440}}
	r := scoreSet(gold, returned, 2)
	if !r.Valid || r.Hit != 1 {
		t.Fatalf("绝对/相对路径 + ±2 行容差未对齐：hit=%d valid=%v", r.Hit, r.Valid)
	}
	// 容差边界：3 行外算 miss。
	r2 := scoreSet(gold, []loc{{File: "/x/module/task/model.php", Line: 1446}}, 2)
	if r2.Hit != 0 || len(r2.Missing) != 1 {
		t.Fatalf("超出容差仍判命中：hit=%d missing=%+v", r2.Hit, r2.Missing)
	}
}
