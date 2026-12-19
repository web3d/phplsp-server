package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// A/B 汇总层：把多次独立运行的打分收成中位数与差分。
//
// 为什么中位数不是均值：同一道题同一个模型，三次运行的召回可以差 3 倍。
// 均值把一次发挥失常摊进结论里，中位数才是"这套提示词大致能做到什么"。
// 同时 min/max 必须一起报出去，否则读者无法判断这个差是效应还是噪声。

type abRun struct {
	Rep       int     `json:"rep"`
	Valid     bool    `json:"valid"`
	Reason    string  `json:"reason,omitempty"`
	Returned  int     `json:"returned"`
	Hit       int     `json:"hit"`
	GoldTotal int     `json:"goldTotal"`
	Recall    float64 `json:"recall"`
	Precision float64 `json:"precision"`
	ToolCalls int     `json:"toolCalls"`
	Tokens    int64   `json:"tokens,omitempty"`
	WallMs    int64   `json:"wallMs,omitempty"`
	Source    string  `json:"source,omitempty"` // toolCalls 取值口径：usage=会话回传 meta=自报 none=没拿到
}

type abArm struct {
	Arm          string  `json:"arm"`
	Runs         int     `json:"runs"`
	ValidRuns    int     `json:"validRuns"`
	CostSamples  int     `json:"costSamples"`
	CostSource   string  `json:"costSource,omitempty"` // usage=会话回传 meta=自报 mixed=两种混着 none=没数
	GoldTotal    int     `json:"goldTotal"`
	RecallMin    float64 `json:"recallMin"`
	RecallMed    float64 `json:"recallMed"`
	RecallMax    float64 `json:"recallMax"`
	PrecisionMed float64 `json:"precisionMed"`
	ReturnedMed  float64 `json:"returnedMed"`
	ToolCallsMed int     `json:"toolCallsMed"`
	TokensMed    int64   `json:"tokensMed"`
	WallMsMed    int64   `json:"wallMsMed"`
	RunDetails   []abRun `json:"perRun"`
}

type abDelta struct {
	Computable     bool    `json:"computable"`
	Reason         string  `json:"reason,omitempty"`
	RecallPP       float64 `json:"recallPP"`
	PrecisionDelta float64 `json:"precisionDelta"`
	ReturnedRatio  float64 `json:"returnedRatio"` // 带桥/裸跑的候选落点量比，<1 表示桥减少了工作量
	CostComparable bool    `json:"costComparable"`
	CostReason     string  `json:"costReason,omitempty"`
	Verdict        string  `json:"verdict"`
}

type abResult struct {
	Task      string  `json:"task"`
	Kinds     string  `json:"kinds,omitempty"`
	Tol       int     `json:"tol"`
	GoldTotal int     `json:"goldTotal"`
	Bare      abArm   `json:"bare"`
	Bridged   abArm   `json:"bridged"`
	Delta     abDelta `json:"delta"`
}

// usageRow 是会话回传的真实开销（比 agent 自报的工具次数可信）。
type usageRow struct {
	ToolCalls int
	Tokens    int64
	WallMs    int64
}

type usageKey struct {
	Arm string
	Rep int
}

// loadUsage 读 TSV：task<TAB>arm<TAB>rep<TAB>toolCalls<TAB>tokens<TAB>ms，# 开头为注释。
func loadUsage(path string) (map[string]map[usageKey]usageRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]map[usageKey]usageRow{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<16), 1<<16)
	line := 0
	for sc.Scan() {
		line++
		t := strings.TrimSpace(sc.Text())
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		fs := strings.Split(t, "\t")
		if len(fs) < 6 {
			return nil, fmt.Errorf("usage %s:%d 需要 6 列（task arm rep toolCalls tokens ms），实得 %d", path, line, len(fs))
		}
		rep, err := strconv.Atoi(strings.TrimSpace(fs[2]))
		if err != nil {
			return nil, fmt.Errorf("usage %s:%d rep 非整数: %v", path, line, err)
		}
		tc, _ := strconv.Atoi(strings.TrimSpace(fs[3]))
		tk, _ := strconv.ParseInt(strings.TrimSpace(fs[4]), 10, 64)
		ms, _ := strconv.ParseInt(strings.TrimSpace(fs[5]), 10, 64)
		if out[fs[0]] == nil {
			out[fs[0]] = map[usageKey]usageRow{}
		}
		out[fs[0]][usageKey{Arm: fs[1], Rep: rep}] = usageRow{ToolCalls: tc, Tokens: tk, WallMs: ms}
	}
	return out, sc.Err()
}

// loadAnswer 读一次运行的答案。
// 空数组是「什么都没找到」= 合法的 0 分，不能和"文件坏了"混为一谈：
// 前者说明工具没用上，后者说明尺子坏了，两者对结论的含义完全相反。
func loadAnswer(path string) ([]loc, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var plain []loc
	if json.Unmarshal(b, &plain) == nil {
		return plain, nil
	}
	return loadActual(path)
}

func selfReportedToolCalls(answerPath string) int {
	b, err := os.ReadFile(strings.TrimSuffix(answerPath, ".json") + ".meta.json")
	if err != nil {
		return 0
	}
	var m struct {
		ToolCalls int `json:"toolCalls"`
	}
	if json.Unmarshal(b, &m) != nil {
		return 0
	}
	return m.ToolCalls
}

// medianF 奇数取正中，偶数取中间两数均值；空集返回 false（不得把"没数"当成 0）。
func medianF(xs []float64) (float64, bool) {
	if len(xs) == 0 {
		return 0, false
	}
	v := append([]float64(nil), xs...)
	sort.Float64s(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2], true
	}
	return (v[n/2-1] + v[n/2]) / 2, true
}

func medianI(xs []int64) (int64, bool) {
	if len(xs) == 0 {
		return 0, false
	}
	v := append([]int64(nil), xs...)
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	n := len(v)
	if n%2 == 1 {
		return v[n/2], true
	}
	return (v[n/2-1] + v[n/2]) / 2, true
}

// runOne 打分一次运行；无效时把原因留在 Reason，让读者看得见是哪条腿断了。
func runOne(path string, gold []loc, tol, rep int) abRun {
	r := abRun{Rep: rep, Source: "none"}
	answer, err := loadAnswer(path)
	if err != nil {
		r.Reason = fmt.Sprintf("读答案失败: %v", err)
		return r
	}
	sc := scoreSet(gold, answer, tol)
	r.GoldTotal = sc.GoldTotal
	r.Returned = sc.ReturnedTotal
	r.Hit = sc.Hit
	if !sc.Valid {
		r.Reason = sc.Reason
		return r
	}
	r.Valid = true
	r.Recall = sc.Recall
	r.Precision = sc.Precision
	return r
}

func collectArm(task, arm, dir string, gold []loc, tol int, usage map[usageKey]usageRow) (abArm, error) {
	a := abArm{Arm: arm, GoldTotal: len(gold)}
	prefix := task + "_" + arm + "_"
	names, err := os.ReadDir(dir)
	if err != nil {
		return a, err
	}
	type found struct {
		rep  int
		path string
	}
	var hits []found
	for _, de := range names {
		n := de.Name()
		if de.IsDir() || !strings.HasPrefix(n, prefix) || !strings.HasSuffix(n, ".json") || strings.HasSuffix(n, ".meta.json") {
			continue
		}
		rep, cerr := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(n, prefix), ".json"))
		if cerr != nil {
			continue
		}
		hits = append(hits, found{rep, filepath.Join(dir, n)})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].rep < hits[j].rep })

	var recalls, precs, rets []float64
	var tcs, toks, wall []int64
	sources := map[string]bool{}
	for _, h := range hits {
		// 缺答案文件的 rep 不算一次运行；只有文件在但读不出落点才算无效。
		one := runOne(h.path, gold, tol, h.rep)
		if u, ok := usage[usageKey{Arm: arm, Rep: h.rep}]; ok {
			one.ToolCalls, one.Tokens, one.WallMs, one.Source = u.ToolCalls, u.Tokens, u.WallMs, "usage"
		} else if tc := selfReportedToolCalls(h.path); tc > 0 {
			one.ToolCalls, one.Source = tc, "meta"
		}
		a.Runs++
		a.RunDetails = append(a.RunDetails, one)
		if !one.Valid {
			continue
		}
		a.ValidRuns++
		recalls = append(recalls, one.Recall)
		precs = append(precs, one.Precision)
		rets = append(rets, float64(one.Returned))
		// 开销缺样本时跳过而非记 0：把"没记到"当成"没花"，会凭空造出"桥省一半 token"的假效应。
		if one.ToolCalls > 0 {
			tcs = append(tcs, int64(one.ToolCalls))
		}
		if one.Tokens > 0 {
			toks = append(toks, one.Tokens)
		}
		if one.WallMs > 0 {
			wall = append(wall, one.WallMs)
		}
		if one.Source != "none" {
			a.CostSamples++
			sources[one.Source] = true
		}
	}
	switch {
	case sources["usage"] && sources["meta"]:
		a.CostSource = "mixed"
	case sources["usage"]:
		a.CostSource = "usage"
	case sources["meta"]:
		a.CostSource = "meta"
	default:
		a.CostSource = "none"
	}
	if sorted, ok := medianF(recalls); ok {
		a.RecallMed = round4(sorted)
		min, max := recalls[0], recalls[0]
		for _, v := range recalls {
			if v < min {
				min = v
			}
			if v > max {
				max = v
			}
		}
		a.RecallMin, a.RecallMax = round4(min), round4(max)
	}
	if v, ok := medianF(precs); ok {
		a.PrecisionMed = round4(v)
	}
	if v, ok := medianF(rets); ok {
		a.ReturnedMed = round2(v)
	}
	if v, ok := medianI(tcs); ok {
		a.ToolCallsMed = int(v)
	}
	if v, ok := medianI(toks); ok {
		a.TokensMed = v
	}
	if v, ok := medianI(wall); ok {
		a.WallMsMed = v
	}
	return a, nil
}

func runAb(dir, goldDir, task, kinds, scope string, tol int) (abResult, error) {
	_, gold, err := loadGold(filepath.Join(goldDir, task+".json"), kinds, scope)
	if err != nil {
		return abResult{}, err
	}
	res := abResult{Task: task, Kinds: kinds, Tol: tol, GoldTotal: len(gold)}
	usage := map[usageKey]usageRow{}
	if u, uerr := loadUsage(filepath.Join(dir, "usage.tsv")); uerr == nil {
		usage = u[task]
	}
	if res.Bare, err = collectArm(task, "bare", dir, gold, tol, usage); err != nil {
		return res, err
	}
	if res.Bridged, err = collectArm(task, "bridged", dir, gold, tol, usage); err != nil {
		return res, err
	}
	res.Delta = abDiff(res.Bare, res.Bridged)
	return res, nil
}

func abDiff(bare, bridged abArm) abDelta {
	d := abDelta{}
	switch {
	case bare.GoldTotal == 0:
		d.Reason = "金标（按 kind 过滤后）为空：无法定义召回，本次不出数"
		return d
	case bare.ValidRuns == 0:
		d.Reason = fmt.Sprintf("裸跑组 %d 次运行无一有效：尺子或答题方坏了，不得给差分", bare.Runs)
		return d
	case bridged.ValidRuns == 0:
		d.Reason = fmt.Sprintf("带桥组 %d 次运行无一有效：尺子或答题方坏了，不得给差分", bridged.Runs)
		return d
	}
	d.Computable = true
	d.RecallPP = round2((bridged.RecallMed - bare.RecallMed) * 100)
	d.PrecisionDelta = round4(bridged.PrecisionMed - bare.PrecisionMed)
	if bare.ReturnedMed > 0 {
		d.ReturnedRatio = round2(bridged.ReturnedMed / bare.ReturnedMed)
	}
	// 成本差只在两组样本数一致且同口径（都用会话回传或都用自报）时才可比；
	// 混口径或漏记一律判不可比，宁可不出数。
	switch {
	case bare.CostSamples == 0 || bridged.CostSamples == 0:
		d.CostReason = "至少一组没有开销样本，成本差不出数"
	case bare.CostSamples != bridged.CostSamples:
		d.CostReason = fmt.Sprintf("开销样本数不等（裸 %d / 桥 %d），中位数不同基不可比", bare.CostSamples, bridged.CostSamples)
	case bare.CostSource != bridged.CostSource:
		d.CostReason = fmt.Sprintf("开销口径不同（裸 %s / 桥 %s），不可比", bare.CostSource, bridged.CostSource)
	case bare.CostSource == "mixed":
		d.CostReason = "组内混了自报与会话回传两种口径，不可比"
	default:
		d.CostComparable = true
	}
	switch {
	case d.RecallPP == 0 && d.PrecisionDelta == 0:
		d.Verdict = "no measurable difference"
	case d.RecallPP > 0:
		d.Verdict = "bridged recall higher"
	case d.RecallPP < 0:
		d.Verdict = "bare recall higher"
	default:
		d.Verdict = "tie"
	}
	return d
}

func abMain(argv []string) {
	fs := flag.NewFlagSet("ab", flag.ExitOnError)
	dir := fs.String("dir", "", "运行答案目录（必填，内含 <task>_<arm>_<rep>.json）")
	goldDir := fs.String("gold-dir", "", "金标目录（必填，内含 <task>.json）")
	task := fs.String("task", "", "任务号（必填）")
	kinds := fs.String("kinds", "", "只统计这些金标 kind（逗号分隔）；留空=全收")
	scope := fs.String("scope", "", "closed=只统计金标闭合集（剔除无边界枚举的 open 行）；留空=全收")
	tol := fs.Int("tol", 2, "行号容差")
	_ = fs.Parse(argv)
	if *dir == "" || *goldDir == "" || *task == "" {
		fmt.Fprintln(os.Stderr, "ab: --dir --gold-dir --task 必填")
		os.Exit(2)
	}
	res, err := runAb(*dir, *goldDir, *task, *kinds, *scope, *tol)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ab:", err)
		os.Exit(1)
	}
	b, _ := json.Marshal(res)
	fmt.Println(string(b))
	if !res.Delta.Computable {
		os.Exit(1) // 差分不可算必须非零退出，否则批量脚本会把"没数"当"过了"
	}
}
