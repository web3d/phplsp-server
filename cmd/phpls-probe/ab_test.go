package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// 这组测试钉住 A/B 汇总层的三条硬要求：
//  1. 多次运行取中位数而不是均值——LLM 单轮方差极大，均值会被一次发挥失常拉走；
//  2. 某组全部运行无效（空答案/空金标）时必须拒绝出差分，而不是给个 0.0 vs 0.0 的"无差异"；
//  3. 差分方向与幅度要能证伪：中位数相同即判"无可测差异"，不得凭单次印象下结论。

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// makeABTree 造一棵最小目录树：dir/<task>_<arm>_<rep>.json + .meta.json，goldDir/<task>.json。
func makeABTree(t *testing.T, gold []loc, arms map[string][][]loc, toolCalls map[string][]int) (string, string) {
	t.Helper()
	dir := t.TempDir()
	goldDir := t.TempDir()
	writeJSON(t, filepath.Join(goldDir, "T9.json"), map[string]any{
		"task":      "T9",
		"locations": gold,
	})
	for arm, runs := range arms {
		for i, r := range runs {
			rep := i + 1
			writeJSON(t, filepath.Join(dir, "T9_"+arm+"_"+itoa(rep)+".json"), r)
			tc := 0
			if xs := toolCalls[arm]; i < len(xs) {
				tc = xs[i]
			}
			writeJSON(t, filepath.Join(dir, "T9_"+arm+"_"+itoa(rep)+".meta.json"), map[string]any{"toolCalls": tc})
		}
	}
	return dir, goldDir
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func TestAbMedianNotMean(t *testing.T) {
	gold := []loc{{File: "a.php", Line: 10}, {File: "b.php", Line: 20}, {File: "c.php", Line: 30}, {File: "d.php", Line: 40}}
	all := gold
	// bare 三次 recall = 1.0 / 0.25 / 0.5，若用均值是 0.583，中位数必须是 0.5。
	bare := [][]loc{all, gold[:1], gold[:2]}
	dir, goldDir := makeABTree(t, gold, map[string][][]loc{"bare": bare, "bridged": {all, all, all}},
		map[string][]int{"bare": {30, 40, 50}, "bridged": {10, 20, 30}})
	res, err := runAb(dir, goldDir, "T9", "", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if res.Bare.Runs != 3 || res.Bare.ValidRuns != 3 {
		t.Fatalf("bare runs=%d valid=%d want 3/3", res.Bare.Runs, res.Bare.ValidRuns)
	}
	if res.Bare.RecallMed != 0.5 {
		t.Fatalf("bare recallMed = %v want 0.5（必须取中位数，不是均值 0.5833）", res.Bare.RecallMed)
	}
	if res.Bare.RecallMin != 0.25 || res.Bare.RecallMax != 1 {
		t.Fatalf("bare recall range = %v..%v want 0.25..1（方差必须显式报出）", res.Bare.RecallMin, res.Bare.RecallMax)
	}
	if res.Bare.ToolCallsMed != 40 {
		t.Fatalf("bare toolCallsMed = %d want 40", res.Bare.ToolCallsMed)
	}
	if res.Bridged.RecallMed != 1 {
		t.Fatalf("bridged recallMed = %v want 1", res.Bridged.RecallMed)
	}
	// 差分：带桥组中位 recall 高 0.5 → 50pp，方向与幅度都要落进结论。
	if !res.Delta.Computable {
		t.Fatalf("两组均有有效运行却判不可算：%s", res.Delta.Reason)
	}
	if res.Delta.RecallPP < 49.9 || res.Delta.RecallPP > 50.1 {
		t.Fatalf("recallPP = %v want 50", res.Delta.RecallPP)
	}
	if res.Delta.Verdict == "" {
		t.Fatalf("缺 verdict 文案")
	}
}

func writeRaw(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// bare 组三次输出全是坏 JSON（schema 崩了）→ 三次都判无效 → 差分整体不可算。
// 这条是负控：尺子坏了不许给出"带桥组大幅领先"的结论。
func TestAbRefusesDeltaWhenAnArmHasNoValidRuns(t *testing.T) {
	gold := []loc{{File: "a.php", Line: 10}, {File: "b.php", Line: 20}}
	dir, goldDir := makeABTree(t, gold,
		map[string][][]loc{"bridged": {gold, gold, gold}},
		map[string][]int{"bridged": {5, 5, 5}})
	for rep := 1; rep <= 3; rep++ {
		writeRaw(t, filepath.Join(dir, "T9_bare_"+itoa(rep)+".json"), "{this is not json")
	}
	res, err := runAb(dir, goldDir, "T9", "", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if res.Bare.ValidRuns != 0 {
		t.Fatalf("bare validRuns = %d want 0（三次坏输出不得算有效）", res.Bare.ValidRuns)
	}
	// 全组无效仍给差分 = 哑火全绿，是最危险的失效形态。
	if res.Delta.Computable {
		t.Fatalf("一组全无效仍算出差分（verdict=%q）——harness 无效，本轮不得出数字", res.Delta.Verdict)
	}
	if res.Delta.Reason == "" {
		t.Fatalf("不可算但未给原因")
	}
}

// 开销列缺样本时必须跳过，不能当 0 进中位数：首轮 T1 就有一条 usage 漏记，
// 若按 0 计入，带桥组 token 中位数被从 1.64M 压成 0.89M——"桥省一半 token"是记账漏项造出来的假效应。
func TestAbMissingUsageSampleNotCountedAsZero(t *testing.T) {
	gold := []loc{{File: "a.php", Line: 10}, {File: "b.php", Line: 20}}
	dir, goldDir := makeABTree(t, gold,
		map[string][][]loc{"bare": {gold, gold, gold}, "bridged": {gold, gold, gold}},
		map[string][]int{"bare": {30, 0, 50}, "bridged": {10, 20, 30}})
	res, err := runAb(dir, goldDir, "T9", "", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if res.Bare.CostSamples != 2 {
		t.Fatalf("bare costSamples = %d want 2（缺样本的那次不得计入开销）", res.Bare.CostSamples)
	}
	if res.Bare.ToolCallsMed != 40 {
		t.Fatalf("bare toolCallsMed = %v want 40（{30,50} 的中位数，漏记那次不能当 0）", res.Bare.ToolCallsMed)
	}
	if res.Bridged.ToolCallsMed != 20 {
		t.Fatalf("bridged toolCallsMed = %v want 20", res.Bridged.ToolCallsMed)
	}
	// 两组开销样本数不等时，成本差不可引用；判据要显式说出来。
	if res.Delta.CostComparable {
		t.Fatalf("costSamples 不等却判可比：%d vs %d", res.Bare.CostSamples, res.Bridged.CostSamples)
	}
}

// 两者必须区分，否则 agent 老老实实承认没查到，会被误判成本轮作废。
func TestAbEmptyAnswerScoresZeroNotInvalid(t *testing.T) {
	gold := []loc{{File: "a.php", Line: 10}, {File: "b.php", Line: 20}}
	dir, goldDir := makeABTree(t, gold,
		map[string][][]loc{"bare": {nil, nil, nil}, "bridged": {gold, gold, gold}},
		map[string][]int{"bare": {5, 5, 5}, "bridged": {5, 5, 5}})
	res, err := runAb(dir, goldDir, "T9", "", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if res.Bare.ValidRuns != 3 {
		t.Fatalf("bare validRuns = %d want 3（空答案是有效成绩 0 分，不是无效）", res.Bare.ValidRuns)
	}
	if res.Bare.RecallMed != 0 {
		t.Fatalf("bare recallMed = %v want 0", res.Bare.RecallMed)
	}
	if !res.Delta.Computable || res.Delta.RecallPP < 99.9 {
		t.Fatalf("差分未算出：computable=%v pp=%v reason=%q", res.Delta.Computable, res.Delta.RecallPP, res.Delta.Reason)
	}
}

func TestAbTiesReportNoDifference(t *testing.T) {
	gold := []loc{{File: "a.php", Line: 10}, {File: "b.php", Line: 20}}
	dir, goldDir := makeABTree(t, gold,
		map[string][][]loc{"bare": {gold, gold[:1], gold}, "bridged": {gold, gold[:1], gold}},
		map[string][]int{"bare": {9, 9, 9}, "bridged": {9, 9, 9}})
	res, err := runAb(dir, goldDir, "T9", "", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if res.Delta.RecallPP != 0 {
		t.Fatalf("两组中位数相同却报 recallPP=%v", res.Delta.RecallPP)
	}
	if res.Delta.Verdict != "no measurable difference" {
		t.Fatalf("verdict = %q want \"no measurable difference\"", res.Delta.Verdict)
	}
}

func TestAbKindFilterDropsMechanismRows(t *testing.T) {
	// 金标里 mechanism 行是证据不是落点：不过滤会把分母算大、召回算成假的低。
	kinded := map[string]any{"task": "T9", "locations": []map[string]any{
		{"file": "a.php", "line": 10, "kind": "call"},
		{"file": "fw.php", "line": 127, "kind": "mechanism"},
		{"file": "rt.php", "line": 1343, "kind": "mechanism"},
	}}
	dir := t.TempDir()
	goldDir := t.TempDir()
	writeJSON(t, filepath.Join(goldDir, "T9.json"), kinded)
	// 答案只收了真正的调用落点，没报框架机制行——这才是真实答题形态。
	answer := []loc{{File: "a.php", Line: 10}}
	for _, arm := range []string{"bare", "bridged"} {
		for rep := 1; rep <= 3; rep++ {
			writeJSON(t, filepath.Join(dir, "T9_"+arm+"_"+itoa(rep)+".json"), answer)
		}
	}

	resAll, err := runAb(dir, goldDir, "T9", "", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if resAll.Bare.GoldTotal != 3 {
		t.Fatalf("不过滤时 goldTotal = %d want 3", resAll.Bare.GoldTotal)
	}
	if resAll.Bare.RecallMed >= 1 {
		t.Fatalf("不过滤却已满分（recall=%v）——mechanism 行本应拉低召回", resAll.Bare.RecallMed)
	}
	resFiltered, err := runAb(dir, goldDir, "T9", "call", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if resFiltered.Bare.GoldTotal != 1 {
		t.Fatalf("过滤后 goldTotal = %d want 1", resFiltered.Bare.GoldTotal)
	}
	if resFiltered.Bare.RecallMed != 1 {
		t.Fatalf("过滤后 recallMed = %v want 1", resFiltered.Bare.RecallMed)
	}
}

// scope 轴必须在 runAb 这条链上真正生效（T3 的"平局"就是 open 行灌进分母造出来的）。
func TestAbScopeFilterPassesThrough(t *testing.T) {
	kinded := map[string]any{"task": "T9", "locations": []map[string]any{
		{"file": "a.php", "line": 10, "kind": "call", "scope": "closed"},
		{"file": "b.php", "line": 20, "kind": "call", "scope": "open"},
		{"file": "c.php", "line": 30, "kind": "call"},
	}}
	dir := t.TempDir()
	goldDir := t.TempDir()
	writeJSON(t, filepath.Join(goldDir, "T9.json"), kinded)
	answer := []loc{{File: "a.php", Line: 10}}
	for _, arm := range []string{"bare", "bridged"} {
		for rep := 1; rep <= 3; rep++ {
			writeJSON(t, filepath.Join(dir, "T9_"+arm+"_"+itoa(rep)+".json"), answer)
		}
	}
	resAll, err := runAb(dir, goldDir, "T9", "", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if resAll.GoldTotal != 3 || resAll.Bare.GoldTotal != 3 {
		t.Fatalf("不过滤 goldTotal = %d/%d want 3/3", resAll.GoldTotal, resAll.Bare.GoldTotal)
	}
	if resAll.Bare.RecallMed >= 1 {
		t.Fatalf("不过滤却已满分（recall=%v）——open 行本应拉低召回", resAll.Bare.RecallMed)
	}
	resClosed, err := runAb(dir, goldDir, "T9", "", "closed", 2)
	if err != nil {
		t.Fatal(err)
	}
	// 未标 scope 的 c.php 按 closed 计，答案没给它就仍是漏。
	if resClosed.Bare.GoldTotal != 2 {
		t.Fatalf("closed goldTotal = %d want 2（剔 open 的 b.php，保留未标注的 c.php）", resClosed.Bare.GoldTotal)
	}
	if resClosed.Bare.RecallMed != 0.5 {
		t.Fatalf("closed recallMed = %v want 0.5", resClosed.Bare.RecallMed)
	}
}
