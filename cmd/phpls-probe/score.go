package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// loc 是一个落点：仓库相对或绝对路径 + 1 基行号。
// Kind 只有金标侧填（definition/read/write/call 是"这行该被当成什么"的两种不同主张）；
// 答案侧一律为空，匹配时空值当通配，不参与判定。
type loc struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Kind string `json:"kind,omitempty"` // 只作报告用；并簇与匹配都不看它
}

// scoreReport 是一次打分的完整结论。Valid=false 时数字一律不可引用。
type scoreReport struct {
	Task          string  `json:"task,omitempty"`
	Valid         bool    `json:"valid"`
	Reason        string  `json:"reason,omitempty"`
	GoldTotal     int     `json:"goldTotal"`
	ReturnedTotal int     `json:"returnedTotal"`
	Hit           int     `json:"hit"`
	Missing       []loc   `json:"missing"`
	Extra         []loc   `json:"extra"`
	Recall        float64 `json:"recall"`
	Precision     float64 `json:"precision"`
	LoosePaths    int     `json:"loosePathMatches"` // 靠后缀而非全等对上的次数，供人工复核口径
	// 落点塌缩账目（docs/spec-ab-gold-collapse.md §2）：rows 是原始行数，clusters 是并簇后参与匹配的元素数。
	// 只加字段不改名，历史 JSON 消费方不破；GoldTotal/ReturnedTotal 继续等于分母（簇数）。
	GoldRows         int    `json:"goldRows"`
	ReturnedRows     int    `json:"returnedRows"`
	GoldClusters     int    `json:"goldClusters"`
	ReturnedClusters int    `json:"returnedClusters"`
	Collapsed        bool   `json:"collapsed,omitempty"`
	CollapseNote     string `json:"collapseNote,omitempty"`
}

// normPath 统一路径口径：去 file:// 前缀、去查询串、转斜杠。
func normPath(p string) string {
	p = strings.TrimPrefix(p, "file://")
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	return filepath.ToSlash(strings.TrimSpace(p))
}

// sameFile 先求全等，再允许「一侧是另一侧的目录边界后缀」。
// 后缀分支是为了让金标的仓库相对路径与线上返回的绝对路径对得上；
// 它可能把同名深层路径放宽，故计入 LoosePaths 供复核，不做静默通过。
func sameFile(a, b string) (ok bool, loose bool) {
	a, b = normPath(a), normPath(b)
	if a == "" || b == "" {
		return false, false
	}
	if a == b {
		return true, false
	}
	long, short := a, b
	if len(long) < len(short) {
		long, short = b, a
	}
	if strings.HasSuffix(long, "/"+short) {
		return true, true
	}
	return false, false
}

// locCluster 是同一文件内行距连续 ≤tol 的一簇落点（docs/spec-ab-gold-collapse.md §2）。
// 必须带 min/max 而不是"取最小行号当代表"：传递并簇（1,3,5）后若只留 1，
// 答在 5 的正确答案会因 |5-1|>tol 被判 miss，反而制造新的假失分。
// first 是该簇成员在原 slice 里的最小下标：簇报告顺序按它排，
// 使贪心次序与 Missing/Extra 输出跟金标自身书写顺序一致（score_selfcheck_test 依赖这条确定性）。
type locCluster struct {
	np    string // normPath(file)，仅用于同侧并簇（kind 不参与，见 collapse 注释）
	file  string // 原样路径，跨侧比对交给 sameFile
	kind  string // 分组用，匹配不用（答案侧无 kind）
	min   int
	max   int
	first int
}

// collapse 按「同文件 + 行距 ≤tol 的传递闭包」把落点并簇。
// 同侧分组用 normPath 全等（不用 sameFile）：同一侧内部路径写法本就一致，
// 跨侧的相对/绝对差异留给匹配阶段的 sameFile 宽松分支处理。
func collapse(xs []loc, tol int) []locCluster {
	type keyed struct {
		np string
		i  int
		l  loc
	}
	idx := make([]keyed, 0, len(xs))
	for i, x := range xs {
		if x.File == "" || x.Line <= 0 {
			continue // 残缺行不参与打分（宁可少一簇也不制造假命中）
		}
		// 分组键**不含 kind**：答案格式只有 file+line，表达不出 kind。
		// 若把"同一落点、行距 ≤tol、kind 不同"的两条金标分开（T1 实测 5 对），
		// 一条答案落点会同时把 definition 与 read 两条都判命中＝凭空送分（已实测复现）。
		idx = append(idx, keyed{np: normPath(x.File), i: i, l: x})
	}
	sort.SliceStable(idx, func(a, b int) bool {
		if idx[a].np != idx[b].np {
			return idx[a].np < idx[b].np
		}
		return idx[a].l.Line < idx[b].l.Line
	})
	var out []locCluster
	for _, k := range idx {
		if n := len(out); n > 0 {
			p := &out[n-1]
			// 与上一元素（而非簇首）比行距：这才叫传递闭包
			if p.np == k.np && k.l.Line-p.max <= tol {
				p.max = k.l.Line
				if k.i < p.first {
					p.first = k.i
				}
				continue
			}
		}
		out = append(out, locCluster{np: k.np, file: k.l.File, kind: k.l.Kind, min: k.l.Line, max: k.l.Line, first: k.i})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].first < out[j].first })
	return out
}

// clusterHit 判断两簇在 tol 下是否可能对上：同文件，且行区间间距 ≤tol（有重叠即视为 0）。
func clusterHit(g, a locCluster, tol int) bool {
	if ok, _ := sameFile(g.file, a.file); !ok {
		return false
	}
	gap := 0
	switch {
	case a.min > g.max:
		gap = a.min - g.max
	case g.min > a.max:
		gap = g.min - a.max
	}
	return gap <= tol
}

// asLocs 把簇还原成 loc 供 Missing/Extra 展示。
func asLocs(cs []locCluster) []loc {
	out := make([]loc, 0, len(cs))
	for _, c := range cs {
		out = append(out, loc{File: c.file, Line: c.min, Kind: c.kind})
	}
	return out
}

// scoreSet 按「行号 ±tol 且同文件」做 1-1 贪心匹配；匹配前先各自并簇（§2）。
// 金标为空即判失效：否则裸跑组只要什么都不返回也能拿到 recall=1.0，A/B 会全绿哑火。
func scoreSet(gold, returned []loc, tol int) scoreReport {
	golds, rets := collapse(gold, tol), collapse(returned, tol)
	r := scoreReport{
		GoldTotal:        len(golds),
		ReturnedTotal:    len(rets),
		GoldRows:         len(gold),
		ReturnedRows:     len(returned),
		GoldClusters:     len(golds),
		ReturnedClusters: len(rets),
	}
	if len(gold) > 0 && len(golds) < len(gold) {
		r.Collapsed = true
		r.CollapseNote = fmt.Sprintf("金标 %d 行并成 %d 簇（同一落点被多行金标指向）", len(gold), len(golds))
	}
	if len(gold) == 0 {
		r.Reason = "金标为空：无法定义召回，本次打分作废"
		return r
	}
	r.Valid = true
	// 贪心方向：金标簇逐个找"能覆盖它的答案簇"。
	// 答案簇**不做 1-1 占用**（docs/spec-ab-gold-collapse.md §2.1）：一条答案落点若同时贴住
	// 两条相距 >tol 的金标（例如答 100/101 并成一簇、金标在 100 与 102），它是真的两条都答对；
	// 旧的"一条答案只能服务一条金标"会凭空吃掉命中（T1 实测每轮少 4 命中 ≈0.045 recall）。
	matchedRet := make([]bool, len(rets))
	var missing []locCluster
	for _, g := range golds {
		hit := false
		for i, x := range rets {
			if clusterHit(g, x, tol) {
				if _, loose := sameFile(g.file, x.file); loose {
					r.LoosePaths++
				}
				matchedRet[i] = true
				r.Hit++
				hit = true
				break
			}
		}
		if !hit {
			missing = append(missing, g)
		}
	}
	var extra []locCluster
	useful := 0
	for i, x := range rets {
		if matchedRet[i] {
			useful++
		} else {
			extra = append(extra, x)
		}
	}
	r.Missing = asLocs(missing)
	r.Extra = asLocs(extra)
	r.Recall = round4(float64(r.Hit) / float64(r.GoldTotal))
	// precision 分母用**答案簇**（不是行数）：同一落点写 13 遍不该被当成 13 次主张。
	if len(rets) > 0 {
		r.Precision = round4(float64(useful) / float64(len(rets)))
	}

	return r
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func round4(f float64) float64 { return float64(int64(f*10000+0.5)) / 10000 }

// --- CLI: probe score --gold <golden.json> --actual <probe 输出或落点数组> ---

// goldFile 是金标 JSON 的最小读取面（其余字段由 README 承载，不参与打分）。
type goldFile struct {
	Task     string `json:"task"`
	RepoRoot string `json:"repoRoot"`
	Locs     []struct {
		File  string `json:"file"`
		Path  string `json:"path"`
		Line  int    `json:"line"`
		Kind  string `json:"kind"`
		Scope string `json:"scope"`
	} `json:"locations"`
}

// loadGold 读金标，两条独立过滤轴取交集：
// kinds 非空时只保留这些 kind——framework __get 这类 mechanism 行是"为什么断链"的证据，
// 不是引用落点，混进分母会把召回率算成假的低；
// scope="closed" 时剔除 open 行——"列出其它同类点"没有边界，
// 拿它算召回量到的是答题方与金标作者的枚举是否重合，不是理解能力。
func loadGold(path, kinds, scope string) (string, []loc, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	var g goldFile
	if err := json.Unmarshal(b, &g); err != nil {
		return "", nil, fmt.Errorf("金标 %s 解析失败: %w", path, err)
	}
	want := map[string]bool{}
	for _, k := range strings.Split(kinds, ",") {
		if k = strings.TrimSpace(k); k != "" {
			want[k] = true
		}
	}
	onlyClosed := scope == "closed"
	out := make([]loc, 0, len(g.Locs))
	for _, l := range g.Locs {
		if len(want) > 0 && !want[l.Kind] {
			continue
		}
		// 未标 scope 一律当 closed：老金标不因新字段静默缩小分母。
		if onlyClosed && l.Scope == "open" {
			continue
		}
		f := l.File
		if f == "" {
			f = l.Path
		}
		out = append(out, loc{File: f, Line: l.Line, Kind: l.Kind})
	}
	return g.Task, out, nil
}

// collectLocs 从任意 JSON 结构里递归收落点。
// LSP 的 range.start.line 是 0 基，金标是 1 基，这里统一抬到 1 基；
// 直接给的 line 字段按原样当作 1 基（自建工具输出即此形态）。
func collectLocs(v any, out *[]loc) {
	switch m := v.(type) {
	case map[string]any:
		var file string
		for _, k := range []string{"uri", "URI", "file", "path"} {
			if s, ok := m[k].(string); ok && s != "" {
				file = s
				break
			}
		}
		if file != "" {
			if line, ok := lspLine(m); ok {
				*out = append(*out, loc{File: file, Line: line})
				return
			}
		}
		for _, child := range m {
			collectLocs(child, out)
		}
	case []any:
		for _, child := range m {
			collectLocs(child, out)
		}
	}
}

// lspLine 取该对象上的行号，返回是否来自 LSP 0 基字段。
func lspLine(m map[string]any) (int, bool) {
	if rng, ok := m["range"].(map[string]any); ok {
		if st, ok := rng["start"].(map[string]any); ok {
			if f, ok := st["line"].(float64); ok {
				return int(f) + 1, true
			}
		}
	}
	if f, ok := m["line"].(float64); ok {
		return int(f), true
	}
	return 0, false
}

func loadActual(path string) ([]loc, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// 形态一：纯落点数组 [{file,line}]
	var plain []loc
	if json.Unmarshal(b, &plain) == nil && len(plain) > 0 {
		return plain, nil
	}
	// 形态二：probe query 的 JSONL（每行一个 {id,method,result}）
	var out []loc
	dec := json.NewDecoder(strings.NewReader(string(b)))
	for {
		var v any
		if err := dec.Decode(&v); err != nil {
			break
		}
		collectLocs(v, &out)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("从 %s 没收到任何落点", path)
	}
	return out, nil
}

func scoreMain(argv []string) {
	fs := flag.NewFlagSet("score", flag.ExitOnError)
	goldPath := fs.String("gold", "", "金标 JSON（必填）")
	actualPath := fs.String("actual", "", "实际落点：probe 输出或 [{file,line}]（必填）")
	tol := fs.Int("tol", 2, "行号容差")
	kinds := fs.String("kinds", "", "只统计这些金标 kind（逗号分隔）；留空=全收")
	scope := fs.String("scope", "", "closed=只统计金标闭合集（剔除无边界枚举的 open 行）；留空=全收")
	_ = fs.Parse(argv)
	if *goldPath == "" || *actualPath == "" {
		fmt.Fprintln(os.Stderr, "score: --gold 与 --actual 必填")
		os.Exit(2)
	}
	task, gold, err := loadGold(*goldPath, *kinds, *scope)
	if err != nil {
		fmt.Fprintln(os.Stderr, "score:", err)
		os.Exit(1)
	}
	actual, err := loadActual(*actualPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "score:", err)
		os.Exit(1)
	}
	r := scoreSet(gold, actual, *tol)
	r.Task = task
	_ = json.NewEncoder(os.Stdout).Encode(r)
	if !r.Valid {
		os.Exit(1) // 打分失效必须让调用方非零退出，不能静默给数
	}
}
