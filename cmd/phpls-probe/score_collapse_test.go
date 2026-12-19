package main

import "testing"

// 落点塌缩（docs/spec-ab-gold-collapse.md §3）。这些断言的数值是**改前会失败**的注册预期，
// 跑绿即证明"多行金标指向同一物理落点"不再压死 recall，也不再把重复答案算成 extra。

// 验收 1：金标 3 行（同文件 10/11/40，tol=2）并成 2 簇；答案给 10 与 40 ⇒ recall 1.0。
func TestCollapseGoldClusters(t *testing.T) {
	gold := []loc{loc{File: "m/a.php", Line: 10}, loc{File: "m/a.php", Line: 11}, loc{File: "m/a.php", Line: 40}}
	r := scoreSet(gold, []loc{loc{File: "m/a.php", Line: 10}, loc{File: "m/a.php", Line: 40}}, 2)
	if !r.Valid {
		t.Fatalf("打分失效: %s", r.Reason)
	}
	if r.GoldRows != 3 || r.GoldClusters != 2 {
		t.Errorf("金标账目 rows=%d clusters=%d，应为 3/2", r.GoldRows, r.GoldClusters)
	}
	if !r.Collapsed {
		t.Error("collapsed 应为真（金标存在同落点多行）")
	}
	if r.Hit != 2 || r.Recall != 1.0 {
		t.Errorf("hit=%d recall=%v，应为 2/1.0（改前这里是 1/0.5）", r.Hit, r.Recall)
	}
}

// 验收 2：金标 1 行，答案给 20/21/22 ⇒ 答案侧同簇，precision 不再被重复惩罚。
func TestCollapseRepeatedAnswer(t *testing.T) {
	r := scoreSet([]loc{loc{File: "m/a.php", Line: 20}}, []loc{loc{File: "m/a.php", Line: 20}, loc{File: "m/a.php", Line: 21}, loc{File: "m/a.php", Line: 22}}, 2)
	if r.ReturnedRows != 3 || r.ReturnedClusters != 1 {
		t.Errorf("答案账目 rows=%d clusters=%d，应为 3/1", r.ReturnedRows, r.ReturnedClusters)
	}
	if r.Precision != 1.0 {
		t.Errorf("precision=%v，应为 1.0（改前 0.333）", r.Precision)
	}
	if len(r.Extra) != 0 {
		t.Errorf("extra=%v，应为空：同一落点的重复不该算错答", r.Extra)
	}
}

// 验收 3：传递闭包是刻意决定——1,3,5 在 tol=2 下是**一簇**，且答案落在簇尾 5 也必须算命中。
// 这条防的是"优化"成按簇首判定：那样答 5 会因 |5-1|>tol 假失分。
func TestCollapseChaining(t *testing.T) {
	r := scoreSet([]loc{loc{File: "m/a.php", Line: 1}, loc{File: "m/a.php", Line: 3}, loc{File: "m/a.php", Line: 5}}, []loc{loc{File: "m/a.php", Line: 5}}, 2)
	if r.GoldClusters != 1 {
		t.Fatalf("金标簇数 %d，应为 1（传递闭包）", r.GoldClusters)
	}
	if r.Hit != 1 || r.Recall != 1.0 {
		t.Errorf("答在簇尾 hit=%d recall=%v，应为 1/1.0", r.Hit, r.Recall)
	}
}

// 验收 4：跨目录不得并簇（本仓 8 个同名 Controller.php 是真实形态）；
// 同时相对路径金标 vs 绝对路径答案仍要能靠 sameFile 后缀分支对上并计入 LoosePaths。
func TestCollapseAcrossDirs(t *testing.T) {
	r := scoreSet([]loc{loc{File: "module/task/model.php", Line: 100}, loc{File: "module/action/model.php", Line: 100}},
		[]loc{loc{File: "/repo/module/task/model.php", Line: 100}}, 2)
	if r.GoldClusters != 2 {
		t.Fatalf("金标簇数 %d，应为 2：同名不同目录是两个落点", r.GoldClusters)
	}
	if r.Hit != 1 || len(r.Missing) != 1 {
		t.Fatalf("hit=%d missing=%v，应为 1 命中 1 缺失", r.Hit, r.Missing)
	}
	if r.LoosePaths != 1 {
		t.Errorf("loosePathMatches=%d，应为 1（相对 vs 绝对）", r.LoosePaths)
	}
}

// 验收 5：红线不动——空金标仍判失效，聚簇不许把非空金标并成空。
func TestCollapseEmptyGoldStillInvalid(t *testing.T) {
	if r := scoreSet(nil, []loc{loc{File: "m/a.php", Line: 1}}, 2); r.Valid {
		t.Error("空金标必须判失效，否则裸组什么都不答也能 recall=1.0")
	}
	if r := scoreSet([]loc{loc{File: "m/a.php", Line: 1}}, nil, 2); !r.Valid || r.Recall != 0 {
		t.Errorf("有金标无答案：valid=%v recall=%v，应为 true/0", r.Valid, r.Recall)
	}
}

// 残缺行（空文件/非正行号）不参与打分：宁可少一簇也不制造假命中。
func TestCollapseDropsMalformed(t *testing.T) {
	got := collapse([]loc{{File: "", Line: 5}, {File: "m/a.php", Line: 0}, {File: "m/a.php", Line: 7}}, 2)
	if len(got) != 1 {
		t.Errorf("簇数 %d，应为 1（只留 m/a.php:7）：%+v", len(got), got)
	}
}

// 验收 4b（**已反转**，理由见 docs/spec-ab-gold-collapse.md §2.1）：kind 不参与并簇也不参与匹配。
// 我起初认为"同一落点、行距 ≤tol、kind 不同"是两条主张该分开算；实测相反——
// 答案格式只有 file+line，分开算会让一条答案同时白拿 definition 与 read 两条命中（就是下面
// hit=1 而不是 2 的那个现场）。所以同落点 ±tol 内一律并成一簇，kind 只留作报告。
func TestCollapseMergesAcrossKinds(t *testing.T) {
	gold := []loc{{File: "m/a.php", Line: 10, Kind: "definition"}, {File: "m/a.php", Line: 11, Kind: "read"}}
	r := scoreSet(gold, []loc{{File: "m/a.php", Line: 10}}, 2)
	if r.GoldClusters != 1 || r.GoldRows != 2 {
		t.Fatalf("金标 rows=%d clusters=%d，应为 2/1：同落点跨 kind 必须并簇", r.GoldRows, r.GoldClusters)
	}
	if r.Hit != 1 || r.Recall != 1.0 {
		t.Errorf("hit=%d recall=%v，应为 1/1.0（并簇后一条答案只算一次主张）", r.Hit, r.Recall)
	}
}

// 验收 6（历史重打分暴露的回归钉）：一条答案簇可以服务多条金标簇，不被"占用"掐死。
// 金标 99 与 102 相距 3 > tol=2 ⇒ 两簇；答案 100 与 101 相距 1 ≤ tol ⇒ 一簇 [100,101]，
// 它对两条金标分别只差 1 ⇒ 必须算 2 命中。
// 若沿用"一条答案只能服务一条金标"，这里只剩 1 命中——就是 T1 每轮凭空少 4 命中的机制。
func TestCollapseAnswerClusterServesSeveralGolds(t *testing.T) {
	gold := []loc{{File: "m/a.php", Line: 99}, {File: "m/a.php", Line: 102}}
	ret := []loc{{File: "m/a.php", Line: 100}, {File: "m/a.php", Line: 101}}
	r := scoreSet(gold, ret, 2)
	if r.GoldClusters != 2 || r.ReturnedClusters != 1 {
		t.Fatalf("金标簇=%d 答案簇=%d，应为 2/1", r.GoldClusters, r.ReturnedClusters)
	}
	if r.Hit != 2 || r.Recall != 1.0 || r.Precision != 1.0 {
		t.Errorf("hit=%d recall=%v precision=%v，应为 2/1.0/1.0", r.Hit, r.Recall, r.Precision)
	}
}
