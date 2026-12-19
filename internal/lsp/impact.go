package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
	"github.com/web3d/phplsp-server/internal/semantic"
)

// 本文件实现 docs/spec-impact-exit.md §3：非标准只读出口 `$/phpls/impact`。
//
// 定位是"某表的某列在哪些行进入 SQL"的**闭集定位**，补的是 §2.1 实测的缺口：
// `$/phpls/table` 只给表归属与落表位点，`$/phpls/members` 只给声明面，
// 两者都不回答"列被消费在哪一行"。第七轮 α 六臂 missing 并集里最大单一形态类是
// `inject:*`（19/41，且 19 条全部行内不可见），本出口把这类位点的复原
// 从"通读文件 + 派子代理"降为一次查询（§6.5-③4 的收窄表述，不许写成"答出别人答不出的题"）。
//
// 三条红线（§0 / §9 / §11.1）：
//   - 只读：不 ensureDoc、不回填索引、不 bump IDXVersion——列位点是**查询期线性扫**（Q5）；
//   - 跨过程注入只计数不判定（§9.1），`openTotal`/`openSamples` 必须报数，
//     否则读端会把返回的闭集当"全仓影响面"；
//   - 字段名与 gold-alpha.json `locations[]` 逐字对齐（§3.5），改名即断复算。
//
// 入参通道继承 §8.1 的坑：`$/phpls/*` 只认 `query` 字段裸 JSON，未知顶层键被探针静默丢弃
// ⇒ 这里二次解 map 做**未知键告警**，把"HTTP 200 式的成功空答"变成可见错误。

// impactParams 是 $/phpls/impact 的入参（§3.1）。
type impactParams struct {
	Table    string `json:"table"`
	Host     string `json:"host"`
	Column   string `json:"column"`
	Scope    string `json:"scope"` // first＝只回一方代码；空/all＝全回（Q3 复用 members 口径）
	Guard    string `json:"guard"` // all（默认）/ unconditional
	WithHost bool   `json:"withHost"`
	Limit    int    `json:"limit"`
}

type impactQuery struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	Host   string `json:"host,omitempty"`
}

type impactHost struct {
	Host      string `json:"host"`
	Via       string `json:"via"`
	File      string `json:"file"`
	Line      int    `json:"line"`
	Inherited bool   `json:"inherited"`
}

// impactCounts 是四态 + unknown 的分桶（§3.3 归一表）。unknown 金标里恒 0，
// 但必须计入分母——不许静默并进四态，否则读端把不完整集当闭合集（§3.3 末段）。
type impactCounts struct {
	Predicate  int `json:"predicate"`
	Write      int `json:"write"`
	Projection int `json:"projection"`
	Rawsql     int `json:"rawsql"`
	Unknown    int `json:"unknown"`
}

type impactOpen struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// impactSite 是一条列位点。行号 1 基、file 仓库相对（§8.3 口径三件套）。
type impactSite struct {
	File       string `json:"file"`
	Line       int    `json:"line"`
	Entry      string `json:"entry"`
	Form       string `json:"form"`
	Var        string `json:"var,omitempty"`
	InjectLine int    `json:"injectLine,omitempty"`
	Verb       string `json:"verb,omitempty"`
	Stmt       [2]int `json:"stmt"`
	Guard      string `json:"guard"`
	Via        string `json:"via,omitempty"`
	Kind       string `json:"kind"`
	Confidence string `json:"confidence"`
	Basis      string `json:"basis"`
	Host       string `json:"host,omitempty"`
	Func       string `json:"func,omitempty"`
	FirstParty bool   `json:"firstParty"`
	// inArg 不是响应字段：列名是否就在本动词环的实参区间内（扫描层判定）。
	inArg bool
}

type impactResult struct {
	Query         impactQuery  `json:"query"`
	LineBase      int          `json:"lineBase"`
	ColBase       int          `json:"colBase"`
	Total         int          `json:"total"`
	Returned      int          `json:"returned"`
	Truncated     bool         `json:"truncated"`
	HostResolved  []impactHost `json:"hostResolved"`
	Counts        impactCounts `json:"counts"`
	BudgetSkipped bool         `json:"budgetSkipped,omitempty"`
	Unjudged      int          `json:"unjudged,omitempty"`
	OpenTotal     int          `json:"openTotal"`
	// Scanned 是线性扫的自见面：**扫到 0 个文件**与"该表确实没位点"是两件事，
	// 前者是环境问题（读不到源码），后者才是结论。
	Scanned int `json:"scanned"`
	// CandidatesTotal／CandidatesUnscanned 是触顶自见面（docs/spec-scan-caps.md §3 第 3 条）：
	// 只补两个计数键，不另造第三套"不完整"语义。
	CandidatesTotal     int          `json:"candidatesTotal"`
	CandidatesUnscanned int          `json:"candidatesUnscanned,omitempty"`
	OpenSamples         []impactOpen `json:"openSamples"`
	Warn                string       `json:"warn,omitempty"`
	Sites               []impactSite `json:"sites"`
	// EmptyReason 是空答归因（docs/spec-empty-answer-reasons.md §2）：**只新增的可选键**，
	// 有结果时一律缺席（既有响应的字节面不变）。取值封闭集，写入只经 `writeEmptyReason`。
	// 与上面的 `warn` **不合并**（§2 规则 2）：warn 管"这次调用形状异常"（可非空且有结果），
	// emptyReason 专管"为什么是空"，两者同时出现是合法的（验收 A7 正是 warn 有值、键缺席）。
	EmptyReason string `json:"emptyReason,omitempty"`
}

// impactScanCap 是单次查询最多解析的候选文件数。触顶不等于"没有更多位点"，
// 所以必须立 budgetSkipped（§3.2 三件套语义：整次放弃 vs 额度内没轮到，不得混用）。
const impactScanCap = 1500

var impactPredVerbs = map[string]bool{
	"where": true, "wheroraw": true, "whereor": true, "wherein": true,
	"wherenotin": true, "wherebetween": true, "wherelike": true,
	"having": true, "havingraw": true, "order": true, "orderby": true, "exp": true,
}

var impactWriteVerbs = map[string]bool{
	"save": true, "update": true, "delete": true, "create": true,
	"insert": true, "setfield": true, "inc": true, "dec": true, "data": true,
}

var impactProjVerbs = map[string]bool{
	"field": true, "fieldraw": true, "getfield": true, "getfieldset": true,
	"select": true, "find": true, "findorfail": true, "value": true,
	"column": true, "count": true, "max": true, "min": true, "sum": true, "avg": true,
}

var impactRawVerbs = map[string]bool{"query": true, "execute": true, "exec": true}

// impactOpenVerbs 是"消费了变量但本函数内看不到列名"的动词面——这类位点
// 要么是同方法进袋（可判），要么来自别的函数（§9.1 不判，只计数）。
var impactOpenVerbs = map[string]bool{"where": true, "select": true, "save": true, "update": true, "find": true, "data": true, "order": true}

func (s *Server) onImpact(p json.RawMessage) (any, error) {
	var ip impactParams
	if err := json.Unmarshal(p, &ip); err != nil {
		return nil, err
	}
	res := impactResult{
		Query:        impactQuery{Table: strings.TrimSpace(ip.Table), Column: strings.TrimSpace(ip.Column), Host: strings.TrimSpace(ip.Host)},
		LineBase:     1,
		ColBase:      1,
		HostResolved: []impactHost{},
		OpenSamples:  []impactOpen{},
		Sites:        []impactSite{},
	}
	unknownKeys := impactUnknownKeys(p, impactParamKeys...)
	if unknownKeys != "" {
		res.Warn = unknownKeys
	}
	// 负控 N7：空参不猜。缺列或缺靶直接回空对象，绝不退化成"全仓所有 <col>"。
	// 归因（spec-empty-answer-reasons 验收 A4）：这条早退此前完全静默。
	// 落键的唯一入口是 `writeEmptyReason`，"有结果不许有 key"的裁决也在那里（§5）。
	if res.Query.Column == "" || (res.Query.Table == "" && res.Query.Host == "") {
		writeEmptyReason(&res.EmptyReason, 0, unknownKeys)
		writeEmptyReason(&res.EmptyReason, 0, reasonEmptyParam)
		return res, nil
	}
	// §3.1：table 与 host 同时给＝via 二义会污染读端，报错不猜。
	if res.Query.Table != "" && res.Query.Host != "" {
		return nil, fmt.Errorf("$/phpls/impact: table 与 host 只能给一个")
	}
	s.impactQueries++
	limit := ip.Limit
	if limit <= 0 {
		limit = symbolResultCap
	}

	fam, hosts, table, err := s.impactTarget(res.Query.Table, res.Query.Host)
	if err != nil {
		return nil, err
	}
	// 禅道式表名常量通道（P6 第二片，事实层 internal/index/const_tables.go）：
	// **只在 literal 通道（$tableName/$trueTableName）空手时触发**——ThinkPHP 形状永不进入，
	// 既有正控字节面不动。查询期线性扫，不 bump IDXVersion、不落索引事实（spec-impact-exit §11.1-Q5）。
	var cc *impactConstChan
	if ip.Table != "" && table != "" && len(fam) == 0 {
		cc = s.impactConstChannel(table)
		if len(cc.matching) > 0 {
			for qual := range cc.hostQ {
				fam[qual] = true
				fam[shortOf(qual)] = true
			}
			hosts = append(hosts, cc.hostRows(s)...)
		} else {
			cc = nil
		}
	}
	res.HostResolved = hosts
	if table == "" && res.Query.Host != "" {
		// 宿主类没声明 $tableName：按"句柄/约定推定"继续扫而不是静默空答，但要显式告警
		//（§3.4 fail-open 纪律；表串退回宿主短名，与 $/phpls/table 的 D() 还原同法）。
		table = strings.ToLower(shortOf(res.Query.Host))
		res.Warn = impactWarn(res.Warn, "table-unresolved:binding=fail-open")
	}
	res.Query.Table = table
	res.Query.Host = ""
	if len(fam) == 0 && table == "" {
		// 靶彻底立不起来（家族空且表串还原不出）：与"扫完确实没位点"必须分家（§2 表第四行）。
		writeEmptyReason(&res.EmptyReason, 0, unknownKeys)
		writeEmptyReason(&res.EmptyReason, 0, reasonTargetNotResolved)
		return res, nil
	}

	colL := strings.ToLower(res.Query.Column)
	// 候选文件词闸（建片实测更正）：**"类属宿主家族 ∪ TableSites 提到表名"不够**——
	// P1/P3 形状是 `$m = new \Acme\Insurance\Model\Order()` 或 `D('Order')` 之后再消费，
	// 这类文件既没有宿主类声明、也可能没有任何落表位点，整文件被闸掉
	// （实测 OrderLogic.php 单文件吃掉 10 条 gold 缺口）。
	// 取证口径（r8binding）：文本含 `\bOrder\b` 或表串且含列名的文件＝170/1106，金标 27 宿主文件全保留。
	needles := []string{}
	if table != "" {
		needles = append(needles, strings.ToLower(table))
	}
	for name := range fam {
		if sh := strings.ToLower(shortOf(name)); sh != "" && len(sh) >= 4 {
			needles = append(needles, sh)
		}
	}
	out := []impactSite{}
	open := []impactOpen{}
	// 候选必须**确定性排序**后再扫：`range map` 是 Go 随机序，一旦候选数触到 impactScanCap，
	// 截断等于抽随机前缀——实测 cap=100 四跑 total∈{18,31,59,31}、recall∈{0.177,0.329,0.529,0.282}，
	// 同一道题两个答案互相矛盾（docs/spec-scan-caps.md §2）。序＝一方含宿主 → 一方 → 依赖域 → URI 字典序。
	cands := impactCandidates(s, fam, table, colL, ip.Scope, needles)
	res.CandidatesTotal = len(cands)
	scanned, unjudged := 0, 0
	for _, cand := range cands {
		uri := cand.uri
		// 打开态优先用内存 src：harness/扫描态两路都要能取到源码（传 nil 会只走读盘分支，
		// 测试工作区的 URI 未必是真实路径 ⇒ 静默 0 位点，这个坑由 unjudged 字段暴露）。
		src := s.docBytes(uri, s.docs[uri])
		if len(src) == 0 {
			unjudged++
			continue
		}
		if scanned >= impactScanCap {
			res.BudgetSkipped = true
			res.CandidatesUnscanned = len(cands) - scanned
			break
		}
		scanned++
		f, perr := parser.Parse(src)
		if perr != nil {
			unjudged++
			continue
		}
		rel, fp := s.relPath(uri), !isDependencyURI(uri)
		lines := impactSplitLines(src)
		for _, cs := range index.ScanColumnSites(src, f, res.Query.Column) {
			site, ok, openReason := s.impactSiteFor(rel, fp, lines, src, fam, table, res.Query.Column, ip, cs, cc)
			switch {
			case ok:
				out = append(out, site)
			case openReason != "":
				open = append(open, impactOpen{File: rel, Line: cs.Line, Reason: openReason})
			}
		}
	}

	out = impactCollapseStatements(out, open)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Entry != b.Entry {
			return a.Entry < b.Entry
		}
		return a.Form < b.Form
	})
	for _, st := range out {
		switch st.Entry {
		case "predicate":
			res.Counts.Predicate++
		case "write":
			res.Counts.Write++
		case "projection":
			res.Counts.Projection++
		case "rawsql":
			res.Counts.Rawsql++
		default:
			res.Counts.Unknown++
		}
	}
	sort.SliceStable(open, func(i, j int) bool {
		if open[i].File != open[j].File {
			return open[i].File < open[j].File
		}
		return open[i].Line < open[j].Line
	})
	res.Total = len(out)
	res.OpenTotal = len(open)
	if len(open) > 5 {
		open = open[:5]
	}
	res.OpenSamples = open
	if res.Total > limit {
		res.Truncated = true
		res.Sites = out[:limit]
	} else {
		res.Sites = out
	}
	res.Returned = len(res.Sites)
	res.Unjudged = unjudged
	res.Scanned = scanned
	s.impactFilesScanned += scanned
	if res.Truncated {
		s.impactTruncated++
	}
	if res.BudgetSkipped {
		s.impactBudgetSkip++
	}
	// 空答归因（spec-empty-answer-reasons §2）：impact 的空有三种，此前都长成同一个 `total=0`——
	//   - `scan-capped`＝候选文件触 `impactScanCap` 的**整次放弃**（§4 non-goal 2：只在整次为空时
	//     落这个键，`truncated`/`budgetSkipped`/`unjudged` 的部分信号沿用既有字段，不另起一套账）；
	//   - `target-not-resolved`＝`hostResolved` 空，即表名在本仓还原不出宿主家族（跨仓实测的禅道形状：
	//     `impact {table:"story"}` 只认 `$tableName` 字面量，常量拼接的 DAO 表归属静态判不出）；
	//   - `open-only`＝闭集为空但 `openTotal>0`/`unjudged>0`（跨过程候选存在，本片刻意不判）；
	//   - `no-match`＝靶已解析、扫完未触顶、确实没有位点（验收 A5）——唯一可以当结论读的值。
	// 有结果时（含 A8 的小 `limit` 触顶）这些诊断一概被 `writeEmptyReason` 按住不落键。
	diagnosis := reasonNoMatch
	switch {
	case res.BudgetSkipped:
		diagnosis = reasonScanCapped
	case len(res.HostResolved) == 0:
		diagnosis = reasonTargetNotResolved
	case res.OpenTotal > 0 || res.Unjudged > 0:
		// "没判"不等于"没有"：本片刻意不追跨过程位点（§9.1），候选数就在 openTotal 里。
		diagnosis = reasonOpenOnly
	}
	writeEmptyReason(&res.EmptyReason, res.Total, unknownKeys)
	writeEmptyReason(&res.EmptyReason, res.Total, diagnosis)
	return res, nil
}

// impactTarget 还原查询靶：表名 → 宿主家族；或宿主类 → 表名 → 宿主家族。
// fam 同时含限定名与短名（hostFamily 口径），供位点判定做 O(1) 归属比对。
func (s *Server) impactTarget(table, host string) (map[string]bool, []impactHost, string, error) {
	rs := s.newRefSession()
	defer rs.close()
	if host == "" {
		fam, hosts := s.impactHostsFor(strings.TrimSpace(table), rs)
		return fam, hosts, strings.TrimSpace(table), nil
	}
	fam := s.hostFamily(host)
	if len(fam) == 0 {
		return nil, nil, "", fmt.Errorf("$/phpls/impact: host 未解析到类 %q", host)
	}
	q := s.impactTableOfHost(fam)
	fam2, hosts := s.impactHostsFor(q, rs)
	for k := range fam {
		fam2[k] = true
	}
	if len(hosts) == 0 {
		// host 给了但表还原不出来：家族面仍可用（宿主类自身就是位点归属依据）。
		hosts = append(hosts, impactHost{Host: strings.TrimSpace(host)})
	}
	return fam2, hosts, q, nil
}

// impactTableOfHost 在宿主家族里找第一条 $tableName/$trueTableName 声明。
// 遍历按限定名排序——map 序会让"1:N 表族挑哪张表"跨机漂移。
func (s *Server) impactTableOfHost(fam map[string]bool) string {
	names := make([]string, 0, len(fam))
	for _, ci := range s.ws.AllClasses() {
		if fam[ci.Qualified] && (ci.Table != "" || ci.TrueTable != "") {
			names = append(names, ci.Qualified)
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	if ci := s.ws.LookupClass(names[0]); ci != nil {
		return impactFirst(ci.Table, ci.TrueTable)
	}
	return ""
}

// impactHostsFor 按表名取宿主与家族（声明者 + 全部后代），复用 $/phpls/table 的
// via=tableName/trueTableName 两分支与 tableDeclaredBy 继承面（§3.1 同判据，不另起一套）。
func (s *Server) impactHostsFor(q string, rs *refSession) (map[string]bool, []impactHost) {
	fam := map[string]bool{}
	hosts := []impactHost{}
	if q == "" {
		return fam, hosts
	}
	for _, ci := range s.ws.AllClasses() {
		via := ""
		switch {
		case ci.Table == q:
			via = "tableName"
		case ci.TrueTable == q:
			via = "trueTableName"
		default:
			continue
		}
		hosts = append(hosts, impactHost{
			Host: ci.Qualified, Via: via, File: s.relPath(ci.URI), Line: s.tableDeclLine(ci, via),
		})
		fam[ci.Qualified] = true
		fam[shortOf(ci.Qualified)] = true
		for _, d := range s.tableDeclaredBy(rs, ci, true) {
			if !d.Inherited {
				continue
			}
			// 子类**自己声明了别的表**（ThinkPHP 常见的 $tableName 覆盖）＝它不再是本表宿主。
			// tableDeclaredBy 只按继承树展开、不看覆盖，这里补一刀：否则 `$this->where([...])`
			// 会被算到父表的头上（fixture impactcol.php:132 的 ZtIcSplitModel 形）。
			if dc := s.ws.LookupClass(d.Host); dc != nil && !s.impactOwnsTable(dc, q) {
				continue
			}
			fam[d.Host] = true
			fam[shortOf(d.Host)] = true
			hosts = append(hosts, impactHost{Host: d.Host, Via: via, File: d.File, Inherited: true})
		}
	}
	sort.SliceStable(hosts, func(i, j int) bool {
		a, b := hosts[i], hosts[j]
		if la, lb := strings.ToLower(a.Host), strings.ToLower(b.Host); la != lb {
			return la < lb
		}
		return a.Line < b.Line
	})
	return fam, hosts
}

// impactOwnsTable 判一个类是否仍属表 q 的宿主：自身没声明表名＝沿用父表（收），
// 声明了但等于 q＝收，声明成别的表＝覆盖，不算本表宿主。
func (s *Server) impactOwnsTable(ci *index.ClassInfo, q string) bool {
	if ci.Table == "" && ci.TrueTable == "" {
		return true
	}
	return ci.Table == q || ci.TrueTable == q
}

// impactCandidate 是一个已过词闸的候选文件。
type impactCandidate struct {
	uri  string
	rank int // 0＝一方代码且含宿主类；1＝一方代码但只命中表串；2＝依赖域
}

// impactCandidates 收候选并给确定序（一方含宿主 → 一方 → 依赖域 → URI 字典序）。
// 词面预筛在此做一次（含列名 + 三个归属入口之一），主循环只解析与判定——
// 这样 cap 截掉的是"最不可能有位点的尾部"，而不是随机前缀。
func impactCandidates(s *Server, fam map[string]bool, table, colL, scope string, needles []string) []impactCandidate {
	out := make([]impactCandidate, 0, 64)
	for uri, fi := range s.ws.Files {
		if scope == "first" && isDependencyURI(uri) {
			continue
		}
		src := s.docBytes(uri, s.docs[uri])
		if len(src) == 0 {
			continue
		}
		sl := strings.ToLower(string(src))
		if !strings.Contains(sl, colL) {
			continue
		}
		if !impactFileRelevant(fi, fam, table, sl, needles) {
			continue
		}
		rank := 2
		if !isDependencyURI(uri) {
			rank = 1
			for qual := range fi.Classes {
				if fam[qual] {
					rank = 0
					break
				}
			}
		}
		out = append(out, impactCandidate{uri: uri, rank: rank})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].rank != out[j].rank {
			return out[i].rank < out[j].rank
		}
		return out[i].uri < out[j].uri
	})
	return out
}

// impactFileRelevant 是文件级前置闸：本文件要么含宿主家族的类声明，
// 要么其落表位点里出现过目标表串。两者都没有＝该文件的 <col> 属别的表。
// 这一闸把第七轮取证里"binding-only precision 0.490"的那部分漏报挡住（inject-feasibility.md §3）。
func impactFileRelevant(fi *index.FileIndex, fam map[string]bool, table, srcLower string, needles []string) bool {
	for qual := range fi.Classes {
		if fam[qual] {
			return true
		}
	}
	if table != "" {
		tL := strings.ToLower(table)
		for i := range fi.TableSites {
			if n := strings.ToLower(fi.TableSites[i].Name); n == tL || strings.Contains(n, tL) {
				return true
			}
		}
	}
	for _, w := range needles {
		if impactHasWord(srcLower, w) {
			return true
		}
	}
	return false
}

// impactHasWord 做带标识符边界的子串命中：`order` 要能命中 `Order`/`D('Order')`，
// 但不能把 `reorder`、`order_status` 之外的东西当句柄——边界字符集与列名闸同一口径。
// impactSQLNamesTable 判一条原生 SQL 位点涉及的表里有没有被查表。
// 取"动词行 ±（语句窗）"的文本，扫 `from` / `join` / `update` / `into` 后面那个标识符
// （剥反引号、剥 `${prefix}` 之类的插值前缀），任一命中目标表或宿主家族即算。
// 保守面：串取不到（heredoc 体、跨行拼接超窗）时**放行**——判不准就不剪，
// 免得把金标里 6 条 rawsql 一起剪掉（precision 换 recall 的负收益我们刚在 barrier 上吃过一次）。
func impactSQLNamesTable(lines []string, src []byte, cs index.ColumnSite, table string, fam map[string]bool) bool {
	lo := cs.Line - 1
	hi := cs.Line - 1
	if st := impactFuncStart(lines, cs.Line); st > 0 && cs.Line-st <= 30 {
		lo = st - 1
	}
	if cs.Line+15 < len(lines) {
		hi = cs.Line + 14
	}
	seen := false
	for i := lo; i <= hi && i < len(lines); i++ {
		low := strings.ToLower(impactStripLine(lines[i]))
		for _, kw := range []string{" from ", " join ", " update ", " into "} {
			for from := 0; ; {
				j := strings.Index(low[from:], kw)
				if j < 0 {
					break
				}
				j += from
				tok := strings.TrimSpace(low[j+len(kw):])
				from = j + len(kw)
				// e>=0：反引号开头的 `` `order` `` 也要截得下来（写成 e>0 会把整行尾巴当表名，
				// 实测吞掉金标 Model/Order.php:1033 一条真位点）
				if e := strings.IndexAny(tok, " \t\r\n('"); e >= 0 {
					tok = tok[:e]
				}
				tok = strings.Trim(tok, "`')\"")
				if tok == "" {
					continue
				}
				seen = true
				tok = strings.TrimSuffix(strings.TrimPrefix(tok, "$"), "}")
				if table != "" && (tok == strings.ToLower(table) || strings.HasSuffix(tok, "_"+strings.ToLower(table))) {
					return true
				}
				for name := range fam {
					if sh := strings.ToLower(shortOf(name)); sh != "" && (tok == sh || strings.HasSuffix(tok, "_"+sh)) {
						return true
					}
				}
			}
		}
	}
	return !seen
}

func impactHasWord(srcLower, word string) bool {
	if word == "" {
		return false
	}
	for i := 0; i+len(word) <= len(srcLower); {
		j := strings.Index(srcLower[i:], word)
		if j < 0 {
			return false
		}
		j += i
		beforeOK := j == 0 || !isWordByte(srcLower[j-1])
		after := j + len(word)
		afterOK := after >= len(srcLower) || !isWordByte(srcLower[after])
		if beforeOK && afterOK {
			return true
		}
		i = j + 1
	}
	return false
}

func isWordByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// impactSiteFor 把一条词法位点判成表绑定后的响应位点。
// 返回 (site, ok)＝收下；(zero, false, true)＝列进了 SQL 但注入源在本函数外（进 open 面）；
// (zero, false, "")＝与本表无关，不收。第三返回值是开放面归因：
// "interprocedural"＝跨过程进袋（会否决同语句其它位点），"scalar-arg"＝首参是下标标量
// （只计数、不否决），""＝不开放。
func (s *Server) impactSiteFor(rel string, fp bool, lines []string, src []byte, fam map[string]bool,
	table, col string, ip impactParams, cs index.ColumnSite, cc *impactConstChan) (impactSite, bool, string) {
	entry := impactEntry(cs)
	fnStart := impactFuncStart(lines, cs.Line)
	bind := s.impactBind(lines, fam, table, cs, fnStart)
	// **miss 类 2（子查询 rawsql）**：句柄是**形参**（`getAbnormalIds($model,$params)`）时
	// 函数内根本没有赋值锚，但原生 SQL 串自己写了 `from <被查表>`——这比句柄字面量更强。
	// 只认**外层**第一个 from/update/into：子查询里的 `from policy` 不得替主表背书
	//（金标 Auser/Order.php:918、Model/Order.php:1033 两条 missing 即此形；
	//  fixture impactmiss.php:91 正控 / :101 负控）。
	sqlSelfNamed := false
	if bind == bindNone && entry == "rawsql" && impactSQLSelfNames(lines, table, col, fam, cs, fnStart) {
		bind = bindHandle
		sqlSelfNamed = true
	}
	// 常量通道宿主（禅道形）的**语句窗复核**：禅道链的接收符被扫描层截成属性词 `dao`
	// （col_sites.go resolveReceiver：`$this->dao->select(…)` 的 Handle="dao"、kind=chain），
	// 永远走不到 `$this` 归属分支。真正的表证据是**语句自身点名了还原到被查表的常量**：
	// 命中 ⇒ 把 bindNone 抬成 anchor（via 回显常量名）；同语句点名别表常量（含 runtime 态）
	// 或压根没点名 ⇒ 不抬——"同文件里另一张表的 DAO"就在这条被拒（inject-feasibility.md §3
	// 句柄级归属在常量通道的等价物）。原生 SQL 自身点名主表的位点豁免——SQL 文本更强。
	viaConst := ""
	if cc != nil && !sqlSelfNamed && cc.hostQ[cs.Host] {
		lo, hi := semantic.StmtSpan(src, cs.Line)
		name, okc := cc.bindSite(rel, lo, hi)
		if okc {
			viaConst = "const-table:" + name
			if bind == bindNone {
				bind = bindAnchor
			}
		} else {
			// 语句窗没点名本表常量 ⇒ **一律降级**（含 literal 通道给的 bind）。漏形实测：
			// `api/v1/entries/bug.php` 与 `module/bug/model.php` 都声明限定名 `bug`，
			// hostQ 按类名全局 keyed，`$control = $this->loadController('bug',…)` 的句柄
			// 字面量在查 story 时也被 fam 短名放行（bindHandle）。禅道形里唯一可信的表证据
			// 就是语句自点的表名常量——"接收符归因不到常量"正是本闸要拒的东西。
			bind = bindNone
		}
	} else if cc != nil && !sqlSelfNamed && bind == bindHandle {
		// 类名不撞、但句柄只靠"fam 短名字面量"过闸的位点，在常量通道激活的仓里同样付费：
		// 语句窗拿不出常量证据就降级（ThinkPHP 仓 cc==nil，此分支不触发，字节面不动）。
		lo, hi := semantic.StmtSpan(src, cs.Line)
		if _, okc := cc.bindSite(rel, lo, hi); !okc {
			bind = bindNone
		}
	}
	if bind == bindNone {
		// 拒收是本出口 precision 的主闸（N3/N4）：**"文件属宿主"不足以收下操作别表句柄的行**，
		// 第七轮实测文件级过滤只把 precision 从 0.2157 抬到 0.490，剩下的全靠句柄归属。
		// 例外只有一种：变量在本函数内由**本类自身的调用**产出（$w = $this->helper()），
		// 注入源在函数外 ⇒ 属 §9.1 的跨过程面，不收但计入 openTotal。
		if cs.Var != "" && !cs.Literal && impactVarFromSelf(lines, cs) {
			return impactSite{}, false, impactOpenInterprocedural
		}
		return impactSite{}, false, ""
	}
	nameOnLine := cs.Literal
	st := impactSite{
		File: rel, Line: cs.Line, Entry: entry, Verb: cs.Verb,
		Kind: impactKind(entry), Guard: impactGuard(lines, cs, nameOnLine), inArg: cs.InArg,
		FirstParty: fp, Basis: impactBasis(bind), Confidence: impactConfidence(bind, nameOnLine, cs),
	}
	if ip.WithHost {
		st.Host, st.Func = cs.Host, impactFuncOf(lines, cs.Line)
	}
	lo, hi := semantic.StmtSpan(src, cs.Line)
	st.Stmt = [2]int{lo, hi}
	// **rawsql 的表名以 SQL 自身的 FROM/UPDATE/JOIN 为准**，不沿用宿主句柄。
	// 实测误报形状：`AgencyBillLogic.php:656/676` 的串里 `status` 滤的是 `from policy`，
	// 而调用方是 order 宿主类的方法——句柄归属对原生 SQL 不成立（金标 openQuestion#2 同判）。
	if entry == "rawsql" && !impactSQLNamesTable(lines, src, cs, table, fam) {
		return impactSite{}, false, ""
	}
	switch {
	case entry == "rawsql":
		st.Form = "rawsql"
		// **规则 B**（救回金标 3 条 rawsql）：`$sql = "select `status` …"` 与 `->query($sql)`
		// 常常相隔十几到几十行（实测距离集合 {1,1,2,3,18,24}），金标的落点是**串那一行**。
		// 回溯窗口取 30（必须 ≥24，否则漏 18/24 两例）；同时要求该串里带表标识，
		// 否则 `AgencyBill` 那种"串里有 status 但主表是 agency"会被误收。
		if !cs.Literal && cs.Var != "" {
			if l2, ok := impactRawSQLLine(lines, fam, table, col, cs, impactFuncStart(lines, cs.Line)); ok {
				st.Line = l2
				st.Guard = "literal"
				lo, hi := semantic.StmtSpan(src, l2)
				st.Stmt = [2]int{lo, hi}
			}
		}
	case nameOnLine && entry == "projection":
		st.Form = "proj"
	case nameOnLine:
		st.Form = "literal"
	case cs.Var != "" && impactOpenVerbs[strings.ToLower(cs.Verb)]:
		hit, found := semantic.FindColumnTaint(src, fnStart,
			impactFuncEnd(lines, cs.Line), cs.Line, cs.Var, col)
		if !found {
			// **miss 类 4（链首行）**：首参是 `$rows[0]['id']` 这类**下标标量**时，
			// 本环并没有把"来源不明的整袋数组"送进 SQL。它仍计入 openTotal
			// （不制造新盲点），但**不得**回头否决同一语句里链首的字面量位点
			//（金标 ClaimController.php:156 的 field 行被 :157 的 find 拖下水即此形）。
			if cs.VarIndexed || impactVarIsStringExpr(lines, cs, fnStart) {
				return impactSite{}, false, impactOpenScalarArg
			}
			return impactSite{}, false, impactOpenInterprocedural
		}
		st.Form = "inject:" + hit.Var + "@" + strconv.Itoa(hit.InjectLine)
		st.Var, st.InjectLine, st.Via = hit.Var, hit.InjectLine, hit.Via
		// §3.3：`inject:order` 这类"整行数组进 SET"的形态是 write，不看动词表。
		if bind == bindAnchor || bind == bindFamily {
			st.Entry, st.Kind = impactWriteIfRowArray(st.Entry, cs.Verb)
		}
	default:
		st.Form = "literal"
	}
	// 常量通道命中的来路要可见（AB-PROTOCOL 第 19 条的"可审计"要求）：inject 进袋已有 via 时保留之。
	if viaConst != "" && st.Via == "" {
		st.Via = viaConst
	}
	if ip.Guard == "unconditional" && st.Guard != "unconditional" {
		return st, false, ""
	}
	return st, true, ""
}

type impactBindKind int

const (
	bindNone impactBindKind = iota
	bindAnchor
	bindFamily
	bindHandle
)

// impactEntry 归一四态。扫描层已给 Entry 时以其为准（它在字符串/heredoc 状态里判得比我细）。
// impactCollapseStatements 实现 §3.2 的"多行链式只出一行"：同文件内 **stmt 区间重叠**的位点属同一条语句。
//
// 取舍优先级＝谓词 > 写 > 投影 > 原生 SQL > 未知，同级取更早的行。
// 另有一条直接来自金标判据的硬规则（实测 31 条 field 形 extras 里 29 条的理由都是它）：
// **语句里只要有一个动词消费了"本函数内查不到进袋源"的变量，整条语句都不收**、转 open——
// 金标把这类语句整体判为"status 来源不明"，链上另一行 `field('id,status')` 的字面列名不能替它背书。
func impactCollapseStatements(in []impactSite, open []impactOpen) []impactSite {
	byFile := map[string][]impactSite{}
	for _, st := range in {
		byFile[st.File] = append(byFile[st.File], st)
	}
	openLines := map[string][]int{}
	for _, o := range open {
		if o.Reason != impactOpenInterprocedural {
			continue // scalar-arg 一类的"非列袋"开放只计数，不否决同语句其它位点
		}
		openLines[o.File] = append(openLines[o.File], o.Line)
	}
	rank := map[string]int{"predicate": 0, "write": 1, "projection": 2, "rawsql": 3, "unknown": 4}
	files := make([]string, 0, len(byFile))
	for f := range byFile {
		files = append(files, f)
	}
	sort.Strings(files)
	out := []impactSite{}
	for _, f := range files {
		items := byFile[f]
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Stmt[0] != items[j].Stmt[0] {
				return items[i].Stmt[0] < items[j].Stmt[0]
			}
			return items[i].Line < items[j].Line
		})
		for i := 0; i < len(items); {
			hi, j := items[i].Stmt[1], i+1
			for j < len(items) && items[j].Stmt[0] <= hi {
				if items[j].Stmt[1] > hi {
					hi = items[j].Stmt[1]
				}
				j++
			}
			grp := items[i:j]
			blocked := false
			for _, ln := range openLines[f] {
				if ln >= grp[0].Stmt[0]-1 && ln <= hi+1 {
					blocked = true
					break
				}
			}
			if !blocked {
				best := 0
				// 取舍序：**谁真的拿到列（inArg）> 更早的落点行 > 谓词优先**。
				// inArg 必须排最前：`select('id,title')->from(T)->where('id')` 三环同一行，
				// 只按"最早行＋谓词优先"会把投影误标成 predicate/where（禅道实测 18/22 条如此）。
				better := func(x, y int) bool {
					p, q := grp[x], grp[y]
					if p.inArg != q.inArg {
						return p.inArg
					}
					if p.Line != q.Line {
						return p.Line < q.Line
					}
					return rank[p.Entry] < rank[q.Entry]
				}
				for n := 1; n < len(grp); n++ {
					if better(n, best) {
						best = n
					}
				}
				out = append(out, grp[best])
			}
			i = j
		}
	}
	return out
}

func impactEntry(cs index.ColumnSite) string {
	if cs.Entry != "" {
		return cs.Entry
	}
	v := strings.ToLower(cs.Verb)
	switch {
	case impactPredVerbs[v]:
		return "predicate"
	case impactWriteVerbs[v]:
		return "write"
	case impactProjVerbs[v]:
		return "projection"
	case impactRawVerbs[v]:
		return "rawsql"
	}
	return "unknown"
}

// impactWriteIfRowArray：save/update/delete 三个动词消费整行数组时是 write，
// 其余（where/select/…）保持原态。判据取自 §3.3 的 `inject:order` 行。
func impactWriteIfRowArray(entry, verb string) (string, string) {
	switch strings.ToLower(verb) {
	case "save", "update", "delete":
		return "write", "write"
	}
	return entry, impactKind(entry)
}

func impactKind(entry string) string {
	if entry == "write" {
		return "write"
	}
	return "read"
}

func impactBasis(k impactBindKind) string {
	switch k {
	case bindAnchor:
		return siteBasisAnchor
	case bindFamily:
		return siteBasisFamily
	}
	return siteBasisFailOpen
}

func impactConfidence(k impactBindKind, nameOnLine bool, cs index.ColumnSite) string {
	switch k {
	case bindAnchor:
		if nameOnLine || cs.Var == "" {
			return "high"
		}
		return "medium"
	case bindFamily:
		return "medium"
	}
	return "low"
}

// impactBind 判定接收符是否属被查表的宿主。优先级：
// 本类属宿主家族（this→anchor，其余→family）＞ 句柄字面量含宿主短名或表串（anchor）
// ＞ 同函数内变量由宿主工厂/new/static 赋来（handle，按 §3.2 归 fail-open）。
// 都不满足＝不收——第七轮实测说得很直白：朴素全量发射 precision 只有 0.2157，
// 代价全在"别的表的同名列"，这一闸就是买回来的那部分（inject-feasibility.md §3）。
func (s *Server) impactBind(lines []string, fam map[string]bool, table string, cs index.ColumnSite, fnStart int) impactBindKind {
	// 类归属只按**限定名**比：fam 里同时存了短名（给句柄字面量用），
	// 若拿短名当类归属，`Order`/`Model` 这类公共短名会把别的命名空间整个放进来。
	hostInFam := cs.Host != "" && fam[cs.Host]
	head, kind := impactHandleHead(cs.Handle, cs.HandleKind)
	if kind == "this" || (kind == "" && head == "") {
		// 裸 `$this->` 与取不到句柄的行：归属只能由所在类决定；类不属宿主＝不收。
		if !hostInFam {
			return bindNone
		}
		if kind == "this" {
			return bindAnchor
		}
		return bindFamily
	}
	// 显式句柄（var/factory/new/static/chain）：**所在类属宿主不足以放行**——
	// 宿主类的方法完全可以操作别的表的句柄（fixture impactcol.php:108 的 $cart 形）。
	// 裸变量名（`$order`）**不参与归属判定**：它可能是任何表的一行数据。
	// 只有句柄自身带类型/表字面量时才算锚——`new \A\B\Order`、`D('Order')`、`Order::class`。
	if !strings.HasPrefix(head, "$") && impactHandleNamesTable(head, fam, table) {
		return bindAnchor
	}
	// 句柄是变量时（`$model = D('Order'); $model->where($w)`）：**回溯的是句柄变量 $model**，
	// 不是列变量 $w——第七轮普查里这个形状占金标 44.8%（P3 var←new/D/M），
	// 早先误用了 cs.Var，于是 OrderLogic/StatisticsLogic 一整批位点静默丢失。
	if kind == "var" {
		hv := strings.TrimPrefix(head, "$")
		if hv == "" || strings.EqualFold(hv, "this") {
			return bindNone
		}
		vL := "$" + strings.ToLower(hv)
		for i := cs.Line - 2; i >= fnStart-1 && i >= 0; i-- {
			raw := impactStripLine(lines[i])
			eq, ok := impactAssignAt(raw, vL, false)
			if !ok {
				continue
			}
			// 只看等号**右边**：左边写 `$order =` 不构成"这行操作 order 表"的证据。
			if impactHandleNamesTable(strings.TrimSpace(raw[eq+1:]), fam, table) {
				return bindHandle
			}
		}
	}
	return bindNone
}

// impactHandleNamesTable 判一段句柄文本或赋值右值是否**以类型/表字面量的形式**点名目标表：
//
//	单引号串等于表名或以宿主短名结尾（'order'、'zt_order'、D('Order')）
//	`new \A\B\Order` 取命名空间末段
//	`Order::getModel()` / `Order::class` 取 `::` 左侧
//
// 刻意不做"整行子串包含"：那会把 `$orderRow`、`order_status`、`reorder()` 全放进来
// （第一版正子串匹配把 extras 从 0 抬到 79 条，这是实测换来的口径）。
func impactHandleNamesTable(text string, fam map[string]bool, table string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		if text[i] != '\'' {
			continue
		}
		j := strings.IndexByte(text[i+1:], '\'')
		if j < 0 {
			break
		}
		lit := strings.ToLower(text[i+1 : i+1+j])
		if table != "" && lit == strings.ToLower(table) {
			return true
		}
		for name := range fam {
			sh := strings.ToLower(shortOf(name))
			if sh != "" && (lit == sh || strings.HasSuffix(lit, "_"+sh)) {
				return true
			}
		}
		i += j + 1
	}
	if k := strings.Index(strings.ToLower(text), "new "); k >= 0 {
		if impactClassToken(text[k+4:], fam, table) {
			return true
		}
	}
	if idx := strings.Index(text, "::"); idx > 0 {
		if impactClassToken(text[:idx], fam, table) {
			return true
		}
	}
	return false
}

// impactClassToken 取一段以类名开头的文本（允许前导反斜杠），按命名空间末段比对宿主短名/表名。
func impactClassToken(text string, fam map[string]bool, table string) bool {
	t := strings.TrimLeft(strings.TrimSpace(text), "\\")
	// 终止符集必须含 `)`：`(new \A\B\Order);` 这类**外层括号包住的直构**右值，
	// 漏掉 `)` 会让末段变成 "Order)" ⇒ 命名空间末段比对静默失配（miss 类 1 的主形）。
	if end := strings.IndexAny(t, "( \t\r\n;:)"); end > 0 {
		t = t[:end]
	}
	t = strings.TrimRight(t, ")")
	if t == "" {
		return false
	}
	last := t
	if i := strings.LastIndex(t, "\\"); i >= 0 {
		last = t[i+1:]
	}
	if table != "" && strings.EqualFold(last, table) {
		return true
	}
	for name := range fam {
		if strings.EqualFold(shortOf(name), last) {
			return true
		}
	}
	return false
}

// impactHandleHead 把链式句柄还原到**链首**再判归属：`$cart->where([...])` 的归属在 `$cart`，
// 不是整串；`(new X())->m()` 的链首要剥掉包裹括号。kind 缺省时按链首形状回推。
func impactHandleHead(handle, kind string) (string, string) {
	h := strings.TrimSpace(handle)
	if i := strings.Index(h, "->"); i >= 0 {
		h = strings.TrimSpace(h[:i])
	}
	h = strings.TrimSuffix(strings.TrimPrefix(h, "("), ")")
	if kind != "" && kind != "chain" {
		return h, kind
	}
	l := strings.ToLower(h)
	switch {
	case l == "$this":
		return h, "this"
	case strings.HasPrefix(l, "new "):
		return h, "new"
	case strings.HasPrefix(l, "d("), strings.HasPrefix(l, "m("), strings.HasPrefix(l, "i("):
		return h, "factory"
	case strings.HasPrefix(l, "$"):
		return h, "var"
	case strings.Contains(l, "::"):
		return h, "static"
	}
	return h, "chain"
}

// impactGuard 结构判定（§5.2 + Q2）：列名在落点行＝literal；
// 落点行处在本函数内某个 if/while/for/switch 开出的块里＝conditional；否则 unconditional。
func impactGuard(lines []string, cs index.ColumnSite, nameOnLine bool) string {
	if nameOnLine {
		return "literal"
	}
	depth, siteDepth := 0, 0
	start := impactFuncStart(lines, cs.Line)
	var condDepths []int
	for i := start - 1; i < cs.Line-1 && i < len(lines); i++ {
		line := impactStripLine(lines[i])
		cond := false
		l := strings.ToLower(line)
		for _, kw := range []string{"if (", "if(", "elseif (", "elseif(", "while (", "while(", "for (", "for(", "switch (", "switch("} {
			if strings.Contains(l, kw) {
				cond = true
				break
			}
		}
		before := depth
		for _, r := range line {
			switch r {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		if cond && depth > before {
			condDepths = append(condDepths, before+1)
		}
		if i == cs.Line-2 {
			siteDepth = depth
		}
	}
	for _, d := range condDepths {
		if siteDepth >= d {
			return "conditional"
		}
	}
	return "unconditional"
}

// impactSQLSelfNames 判一条原生 SQL 位点是否**由 SQL 文本自身**点名了被查表。
// 与 impactSQLNamesTable 的分工：那条是"已归属句柄后的剪枝"（宽松、取不到即放行），
// 这条是"句柄无归属时的唯一收单证据"（严格：必须真的看到外层主表才算）。
func impactSQLSelfNames(lines []string, table, col string, fam map[string]bool, cs index.ColumnSite, fnStart int) bool {
	line := 0
	switch {
	case cs.Literal:
		line = cs.Line
	case cs.Var != "":
		if l2, ok := impactRawSQLLine(lines, fam, table, col, cs, fnStart); ok {
			line = l2
		}
	}
	if line <= 0 {
		return false
	}
	// 串可能跨行拼接：从串行往下看到消费行（含）为止，第一个外层主表就是答案。
	hi := cs.Line
	if hi < line {
		hi = line
	}
	for i := line - 1; i <= hi && i < len(lines); i++ {
		tok := impactSQLMainTable(impactStripLine(lines[i]))
		if tok == "" {
			continue
		}
		if table != "" && (tok == strings.ToLower(table) || strings.HasSuffix(tok, "_"+strings.ToLower(table))) {
			return true
		}
		for name := range fam {
			if sh := strings.ToLower(shortOf(name)); sh != "" && (tok == sh || strings.HasSuffix(tok, "_"+sh)) {
				return true
			}
		}
		return false // 外层主表点名了别的表（子查询里的本表不算）
	}
	return false
}

// impactSQLMainTable 取一段 SQL 文本里**外层**（括号深度 0）第一个
// from / update / into / join 后面的表标识符；取不到返回 ""。
// 深度判定是 miss 类 2 的全部要点：`… from `order` where x>(select … from policy …)` 的
// 主表是 order，子查询里的 policy 只是被 join 进来的另一张表。
func impactSQLMainTable(text string) string {
	low := strings.ToLower(text)
	depth, i := 0, 0
	for i < len(low) {
		c := low[i]
		switch {
		case c == '(':
			depth++
			i++
		case c == ')':
			if depth > 0 {
				depth--
			}
			i++
		case c == ' ' || c == '\t':
			i++
		default:
			w := i
			for i < len(low) && (isWordByte(low[i]) || low[i] == '.') {
				i++
			}
			if i == w {
				i++
				continue
			}
			word := low[w:i]
			if depth != 0 || (word != "from" && word != "update" && word != "into" && word != "join") {
				continue
			}
			k := i
			for k < len(low) && (low[k] == ' ' || low[k] == '\t') {
				k++
			}
			m := k
			for m < len(low) && (isWordByte(low[m]) || low[m] == '`' || low[m] == '.') {
				m++
			}
			tok := strings.Trim(low[k:m], "`")
			if dot := strings.LastIndex(tok, "."); dot >= 0 { // `db`.`tbl` / alias.tbl 取表段
				tok = strings.Trim(tok[dot+1:], "`")
			}
			return tok
		}
	}
	return ""
}

// impactVarFromSelf 判"变量来自本类自身的调用"（`$w = $this->helper()` 形），
// 这是 §9.1 跨过程位点的唯一可机械识别形状。别表工厂（`D('X')`）不算——它是拒收，不是开放集。
// impactRawSQLLine 向上回溯原生 SQL 串的落点行：找 `var =` 且行内可见列名的那一行，
// 并要求"从该行到消费行"的窗口里出现表标识（表名或宿主短名）——没有表标识就宁可不改落点。
func impactRawSQLLine(lines []string, fam map[string]bool, table, col string, cs index.ColumnSite, fnStart int) (int, bool) {
	vL := "$" + strings.ToLower(cs.Var)
	for i := cs.Line - 2; i >= fnStart-1 && i >= cs.Line-impactRawBacktrack && i >= 0; i-- {
		raw := impactStripLine(lines[i])
		if _, ok := impactAssignAt(raw, vL, true); !ok {
			continue
		}
		lt := strings.ToLower(strings.TrimSpace(raw))
		if !impactHasWord(lt, strings.ToLower(col)) {
			continue
		}
		// 表标识窗口：从这一行到消费行（含 .= 续行）
		lo := i
		hi := cs.Line - 1
		if hi-lo > impactRawBacktrack {
			hi = lo + impactRawBacktrack
		}
		for k := lo; k <= hi && k < len(lines); k++ {
			low := strings.ToLower(impactStripLine(lines[k]))
			if table != "" && impactHasWord(low, strings.ToLower(table)) {
				return i + 1, true
			}
			for name := range fam {
				if sh := strings.ToLower(shortOf(name)); sh != "" && impactHasWord(low, sh) {
					return i + 1, true
				}
			}
		}
		return 0, false
	}
	return 0, false
}
func impactVarFromSelf(lines []string, cs index.ColumnSite) bool {
	if cs.Var == "" {
		return false
	}
	vL := "$" + strings.ToLower(cs.Var)
	for i := cs.Line - 2; i >= 0 && i >= cs.Line-60; i-- {
		raw := impactStripLine(lines[i])
		if _, ok := impactAssignAt(raw, vL, true); !ok {
			continue
		}
		t := strings.ToLower(strings.TrimSpace(raw))
		return strings.Contains(t, "$this->") || strings.Contains(t, "self::") || strings.Contains(t, "static::")
	}
	return false
}

func impactFuncOf(lines []string, line int) string {
	for i := line - 1; i >= 0; i-- {
		line := impactStripLine(lines[i])
		k := strings.Index(strings.ToLower(line), "function ")
		if k < 0 {
			continue
		}
		rest := strings.TrimSpace(line[k+len("function "):])
		if j := strings.IndexAny(rest, "( \t"); j > 0 {
			return rest[:j]
		}
	}
	return ""
}

func impactFuncStart(lines []string, line int) int {
	for i := line - 1; i >= 0; i-- {
		if impactIsFuncHead(impactStripLine(lines[i])) {
			return i + 1
		}
	}
	return 1
}

// impactIsFuncHead 判一行是不是"函数/方法声明头"。
// **匿名闭包不算**：`$syncedQuoted = array_map(function ($val) use ($orderModel) {`
// 这类行把窗口切成"假函数起点"，于是闭包之后的位点回溯不到外层方法里的句柄赋值
// （金标 RiskManagementLogic.php:148 的 `$orderModel    = new Order();` 被 :166 的
//
//	array_map 闭包头截断，:175 的位点整条静默丢失＝miss 类 3 的跨行形）。
//
// 判据：`function` 之后（可有空白与 `&`）紧跟 `(` ⇒ 匿名闭包；有名字 ⇒ 声明头。
func impactIsFuncHead(line string) bool {
	l := strings.ToLower(line)
	for k := 0; ; {
		j := strings.Index(l[k:], "function")
		if j < 0 {
			return false
		}
		j += k
		if (j == 0 || !isWordByte(l[j-1])) && j+8 <= len(l) && !isWordByte(l[j+8]) {
			m := j + 8
			for m < len(l) && (l[m] == ' ' || l[m] == '\t') {
				m++
			}
			if m < len(l) && l[m] == '&' {
				m++
				for m < len(l) && (l[m] == ' ' || l[m] == '\t') {
					m++
				}
			}
			return m >= len(l) || l[m] != '('
		}
		k = j + 8
	}
}

func impactFuncEnd(lines []string, line int) int {
	start := impactFuncStart(lines, line)
	depth := 0
	for i := start - 1; i < len(lines); i++ {
		for _, r := range impactStripLine(lines[i]) {
			switch r {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		if depth <= 0 && i > start-1 {
			return i + 1
		}
	}
	return len(lines)
}

// impactStripLine 剥掉行注释片段。跨行块注释不在这里处理——
// 位点由 index 层的真状态机筛过，注释内不产 ColumnSite，所以这里只需防行尾 `//`。
func impactStripLine(line string) string {
	if i := strings.Index(line, "//"); i >= 0 {
		line = line[:i]
	}
	if i := strings.Index(line, "/*"); i >= 0 {
		if j := strings.Index(line[i:], "*/"); j < 0 {
			return line[:i]
		} else {
			return line[:i] + line[i+j+2:]
		}
	}
	return line
}

// impactRawBacktrack 是 rawsql 的"串行→消费行"回溯窗（miss 类 3）。
// 建片时取 32 的依据是金标 order/status 的实测距离集 {1,1,2,3,18,24}；
// policy 卷（docs/spec-round8-axis.md §5 ③）与冻结金标的 Auser/Order.php:918→942、
// Model/Order.php:1033→1052 同形位点里出现过 >32 的跨距 ⇒ 窗口抬到 80。
// 判据没有放宽：**同一函数内、同一变量、串行可见列名、窗口内点名表**四条同时成立才改落点。
const impactRawBacktrack = 80

// 开放面归因（§9.1 计数与语句否决分离；cases.json 的 open 断言靠它）。
const (
	impactOpenInterprocedural = "interprocedural"
	impactOpenScalarArg       = "scalar-arg"
)

// impactVarIsStringExpr 判被消费的变量在本函数内是否为**字符串形**赋值
// （`$w = 'a=1 and b=2'`、`$w = 'x' . $y`、`$w = implode(…)`），而不是"来源不明的数组袋"。
// 字符串里的列名一定会以字面文本出现在串上——行可见性那条判据已经覆盖它；
// 既然本函数内的串里没有该列名，这一环就没有"藏着"该列，不该回头否决同语句的其它位点
// （金标 RiskManagementLogic.php:175 的 field 行被 :185 的 where($notSyncedWhereSql) 抹掉即此形）。
// 袋形（`$w = []`、`array_merge(…)`、`$w['k']=…`）不在此列：它的键位可以来自任何地方。
func impactVarIsStringExpr(lines []string, cs index.ColumnSite, fnStart int) bool {
	if cs.Var == "" {
		return false
	}
	vL := "$" + strings.ToLower(cs.Var)
	for i := cs.Line - 2; i >= fnStart-1 && i >= 0; i-- {
		raw := impactStripLine(lines[i])
		eq, ok := impactAssignAt(raw, vL, true)
		if !ok {
			continue
		}
		rhs := strings.TrimSpace(raw[eq+1:])
		if rhs == "" {
			return false
		}
		lr := strings.ToLower(rhs)
		switch {
		case lr[0] == '[', strings.HasPrefix(lr, "array"), strings.HasPrefix(lr, "array_merge"),
			strings.HasPrefix(lr, "explode"), strings.HasPrefix(lr, "filter"):
			return false // 袋形：键位来源不可判，照旧否决
		}
		return lr[0] == '\'' || lr[0] == '"' || strings.HasPrefix(lr, "implode") ||
			strings.HasPrefix(lr, "join") || strings.Contains(lr, " . ")
	}
	return false
}

// impactAssignAt 认"这一行是给 vL 赋值"，返回原文里等号的字节下标。
// 收 `$v =`、`$v=`（allowAppend 时再收 `$v .=`）；`==`、`=>`、`!=`、`<=`、`>=` 一律不算。
// 变量名与等号之间允许**任意个空格/制表符**——对齐写法的赋值
// （`$orderModel    = new Order();`，金标 RiskManagementLogic.php:148→175 的句柄锚）
// 此前按"至多一个空格"匹配，整条句柄回溯静默失效（miss 类 3 的 3b 形）。
func impactAssignAt(raw, vL string, allowAppend bool) (int, bool) {
	lead := 0
	for lead < len(raw) && (raw[lead] == ' ' || raw[lead] == '\t') {
		lead++
	}
	t := strings.ToLower(raw[lead:])
	if !strings.HasPrefix(t, vL) || len(t) == len(vL) {
		return 0, false
	}
	i := len(vL)
	for i < len(t) && (t[i] == ' ' || t[i] == '\t') {
		i++
	}
	if i >= len(t) || t[i] != '=' {
		return 0, false
	}
	if allowAppend && i > 0 && t[i-1] == '.' {
		return lead + i - 1, true // `.=`：等号下标回退到 '.'，右值从 '=' 之后取
	}
	if t[i-1] == '!' || t[i-1] == '<' || t[i-1] == '>' || t[i-1] == '=' {
		return 0, false
	}
	if i+1 < len(t) && (t[i+1] == '=' || t[i+1] == '>') {
		return 0, false
	}
	return lead + i, true
}

func impactSplitLines(src []byte) []string {
	return strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
}

func impactFirst(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func impactWarn(cur, add string) string {
	if cur == "" {
		return add
	}
	return cur + ";" + add
}

// impactUnknownKeys 把 §8.1 的静默坑变成可见错误：探针会丢掉未知顶层键，
// 这里二次解 map 取差集回 `warn:"unknown-keys:[…]"`。
// 实现已上收到公共件（docs/spec-empty-answer-reasons.md §5）：`warn` 与 `emptyReason`
// 的 `unknown-keys:[a,b]` 必须**同源同格式**，否则同一件事在两个键里拼出两种写法。
func impactUnknownKeys(p json.RawMessage, allowed ...string) string {
	return emptyUnknownKeysReason(p, allowed...)
}

// —— 禅道式"表名常量"回退通道（查询期，P6 第二片）——
//
// literal 通道 impactHostsFor 只认 `$tableName`/`$trueTableName` 字面量；禅道把表归属写成
// `define('TABLE_STORY', '`' . $config->db->prefix . 'story`')` + `$this->dao->from(TABLE_STORY)`，
// 实测 `impact {table:"story",column:"title"}` total=0/openTotal=78（crossrepo README §2）。
// 本通道复用 table.go 已落地的同包词法件（tableConstHasDefine / tableConstMatches /
// tableConstRefScan）+ 事实层 index/const_tables.go，做**查询期线性两遍扫**：
// 一遍收 define 常量事实、二遍扫代码态 `from/update/insert(常量)` 引用并把引用文件里的
// 类并进宿主家族。**刻意不进索引**：不 bump IDXVersion、不落持久事实
// （docs/spec-impact-exit.md §11.1-Q5 同纪律；table.go consts 通道同款）。
// 触发条件在 onImpact：`ip.Table` 查询且 literal 通道空手 ⇒ ThinkPHP 形状一条字节都不变。

type impactConstChan struct {
	matching     map[string]bool            // 常量名 → 静态可还原到被查表（state ∈ literal|prefixed）
	other        map[string]bool            // 其余表名常量名（含 runtime|not_table）：同语句窗的拒收信号
	hostQ        map[string]bool            // 常量通道带出的宿主类限定名（语句窗复核只对它们开）
	hostFile     map[string]string          // 宿主类限定名 → 首个引用它的仓库相对路径（hostResolved 回显用）
	matchingHits map[string][]tableConstHit // rel 文件 → matching 常量的代码态引用位点
	otherLines   map[string][]int           // rel 文件 → 别表常量的代码态引用行
}

// impactConstChannel 线性扫全仓源码，组装查询表 q 的常量通道。空 matching ⇒ 通道不激活
// （调用方把返回值当 nil 语义用）。同名常量多处 define（条件加载）：任一条可还原命中即
// matching——与 index.ResolveTableRef "第一条可还原"同口径。
func (s *Server) impactConstChannel(q string) *impactConstChan {
	cc := &impactConstChan{
		matching:     map[string]bool{},
		other:        map[string]bool{},
		hostQ:        map[string]bool{},
		hostFile:     map[string]string{},
		matchingHits: map[string][]tableConstHit{},
		otherLines:   map[string][]int{},
	}
	qL := strings.ToLower(strings.Trim(strings.TrimSpace(q), "`"))
	if qL == "" {
		return cc
	}
	uris := s.sortedFileURIs() // 确定序：两阶段收集任何一处依赖遍历序都会让截断前缀跨机漂移（spec-scan-caps §2）

	// 一遍：define 事实。源码必须走 docBytes(uri, s.docs[uri])（table.go:209-211 取证：
	// 编辑器打开态的未保存改动只活在 d.src 里，读盘会拿旧字节）。
	for _, uri := range uris {
		src := s.docBytes(uri, s.docs[uri])
		if len(src) == 0 || !tableConstHasDefine(src) {
			continue
		}
		for _, e := range index.ScanConstTables(src, nil) {
			if e.Name == "" {
				continue
			}
			// 命中判据与 $/phpls/table consts 通道**同一函数**（tableConstMatches）：
			// state 是硬闸——runtime（值依赖运行期）永不命中，哪怕名字直指被查表；
			// 前缀未知只按 logical==q 或 `_*_logical` 后缀命中，绝不凭空造 `zt_story`。
			if tableConstMatches(qL, e) {
				cc.matching[e.Name] = true
			} else if !cc.matching[e.Name] {
				cc.other[e.Name] = true
			}
		}
	}
	if len(cc.matching) == 0 {
		return cc
	}

	// 二遍：代码态引用（from/update/insert 动词闸，注释/字符串/heredoc 不产引用）。
	all := make(map[string]bool, len(cc.matching)+len(cc.other))
	for n := range cc.matching {
		all[n] = true
	}
	for n := range cc.other {
		if !cc.matching[n] {
			all[n] = true
		}
	}
	for _, uri := range uris {
		src := s.docBytes(uri, s.docs[uri])
		if len(src) == 0 {
			continue
		}
		need := false
		for n := range all { // 常量名区分大小写（PHP define 精确匹配，ResolveTableRef 同口径）
			if bytes.Contains(src, []byte(n)) {
				need = true
				break
			}
		}
		if !need {
			continue
		}
		hits := tableConstRefScan(src, all)
		if len(hits) == 0 {
			continue
		}
		rel := s.relPath(uri)
		host := false
		for _, h := range hits {
			if cc.matching[h.name] {
				cc.matchingHits[rel] = append(cc.matchingHits[rel], h)
				host = true
			} else {
				cc.otherLines[rel] = append(cc.otherLines[rel], h.line)
			}
		}
		if !host {
			continue // 只引用别表常量的文件不是本表宿主
		}
		if fi := s.ws.Files[uri]; fi != nil {
			for qual := range fi.Classes {
				cc.hostQ[qual] = true
				if _, ok := cc.hostFile[qual]; !ok {
					cc.hostFile[qual] = rel
				}
			}
		}
	}
	return cc
}

// bindSite 是语句窗复核：位点语句 [lo,hi] 必须点名一个 matching 常量，且**不得**同时点名
// 别表常量（含 runtime 态）——"同文件里另一张表的 DAO"就在这条被拒（precision 主闸的
// 常量通道等价物，inject-feasibility.md §3 的句柄级归属同法）。多名字命中取字典序最小名，
// 保证 via 回显确定。
func (cc *impactConstChan) bindSite(rel string, lo, hi int) (string, bool) {
	if lo <= 0 || hi < lo {
		return "", false
	}
	name := ""
	for _, h := range cc.matchingHits[rel] {
		if h.line >= lo && h.line <= hi && (name == "" || h.name < name) {
			name = h.name
		}
	}
	if name == "" {
		return "", false
	}
	for _, ln := range cc.otherLines[rel] {
		if ln >= lo && ln <= hi {
			return "", false
		}
	}
	return name, true
}

// hostRows 把常量通道宿主回显进 hostResolved（via=const-table，line=该文件首个命中引用行），
// 读端由此区分"literal 通道宿主"与"常量通道宿主"，空答归因也不再误报 target-not-resolved。
func (cc *impactConstChan) hostRows(s *Server) []impactHost {
	quals := make([]string, 0, len(cc.hostQ))
	for q := range cc.hostQ {
		quals = append(quals, q)
	}
	sort.Strings(quals)
	out := make([]impactHost, 0, len(quals))
	for _, qual := range quals {
		it := impactHost{Host: qual, Via: "const-table"}
		if rel, ok := cc.hostFile[qual]; ok {
			it.File = rel
			for _, h := range cc.matchingHits[rel] {
				if it.Line == 0 || h.line < it.Line {
					it.Line = h.line
				}
			}
		}
		out = append(out, it)
	}
	return out
}
