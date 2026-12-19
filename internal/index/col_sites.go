package index

import (
	"sort"
	"strings"

	"github.com/web3d/phplsp-server/internal/parser"
)

// —— $/phpls/impact 的词法事实层（docs/spec-impact-exit.md §3.2/§3.3）——
//
// 表绑定与变量污染（taint）由调用方完成；本文件只回答一个问题：
// "在这一份 PHP 文件里，列名 col 在哪些行被 ThinkPHP ORM 动词或原生 SQL 字符串消费"，
// 并把每处的接收符（handle）原样带回，供调用方判断它是否属于被查的表。
// 纯函数：不写索引、不持久化，本切片刻意不 bump IDXVersion。

// ColumnSite 是一处"列名可能被送进 SQL"的词法事实。行号一律 1 基，偏移 0 基。
type ColumnSite struct {
	Line       int    // 消费行（动词所在行）
	Verb       string // 归一小写的动词名：where/having/order/field/getField/find/select/update/save/delete/inc/data/exp/query/execute/...
	Entry      string // predicate | write | projection | rawsql | unknown
	Var        string // 消费的是变量时给变量名（不含 $）；形参是字面量数组/字符串时为 ""
	VarIndexed bool   // 首参是**下标形**（`$rows[0]['id']`）：取的是标量元素而非整袋数组
	Literal    bool   // 列名就在本行可见（含本行的字符串字面量里出现 col）
	Handle     string // 接收符原文："$this" / "$order" / "D('Order')" / "M('order')" / "new \\Acme\\...\\Order" / "X::getModel()" 之类，取不到为 ""
	HandleKind string // this | var | factory | new | static | chain | unknown
	Host       string // 所在类限定名；类外代码为 ""
	ColOff     int    // col 在该行内的字节偏移（未出现则 -1）
	// InArg：列名是否落在**本动词环自己的实参括号区间**内（ArgAbs>=0 时成立）。
	// 同一行多环链式 `select('id,title')->from(T)->where('id')` 只有靠它才分得清
	// 是哪一环把列送进了 SQL；否则归并时 entry 会被链上第一个环抢走。
	InArg bool
	// ArgAbs：本环实参区间内首个命中的绝对字节偏移（-1＝区间内没有）。
	// 多行数组实参（`->where([` 换行）的落点由它收敛，比逐行试探更准。
	ArgAbs int
}

// colVerbSpec 是 §3.3 四态归一表在动词上的投影。键是小写动词名（比较大小写不敏感）；
// 值里的 verb 是规范书写形（与 §3.3/任务书用词逐字一致）。
type colVerbSpec struct{ verb, entry string }

var colVerbs = map[string]colVerbSpec{
	// predicate
	"where":        {"where", "predicate"},
	"having":       {"having", "predicate"},
	"order":        {"order", "predicate"},
	"exp":          {"exp", "predicate"},
	"whereor":      {"whereOr", "predicate"},
	"wherein":      {"whereIn", "predicate"},
	"wherebetween": {"whereBetween", "predicate"},
	// write
	"save":     {"save", "write"},
	"update":   {"update", "write"},
	"delete":   {"delete", "write"},
	"inc":      {"inc", "write"},
	"data":     {"data", "write"},
	"setfield": {"setField", "write"},
	// projection
	"field":       {"field", "projection"},
	"fieldraw":    {"fieldRaw", "projection"},
	"getfield":    {"getField", "projection"},
	"getfieldset": {"getFieldSet", "projection"},
	"select":      {"select", "projection"},
	"find":        {"find", "projection"},
	"findone":     {"findOne", "projection"},
	"count":       {"count", "projection"},
	"max":         {"max", "projection"},
	"min":         {"min", "projection"},
	"sum":         {"sum", "projection"},
	"avg":         {"avg", "projection"},
	// rawsql
	"query":   {"query", "rawsql"},
	"execute": {"execute", "rawsql"},
	// 已知会吃列名、但不在 §3.3 四态表里的形状 → unknown 桶。
	// 纪律（§3.3 末段）：unknown 必须计入分母，不许并进四态、不许静默丢弃。
	"group":     {"group", "unknown"},
	"dec":       {"dec", "unknown"},
	"join":      {"join", "unknown"},
	"whereraw":  {"whereRaw", "unknown"},
	"havingraw": {"havingRaw", "unknown"},
	"orderraw":  {"orderRaw", "unknown"},
}

// colFactoryFuncs：ThinkPHP 3.x 的全局工厂函数。只有"函数形"（前邻不是标识符/
// 变量/命名空间符、且不挂 ->/::）才认 factory，与 table_sites.go 的 argBacklink 同闸。
var colFactoryFuncs = map[string]bool{"m": true, "d": true, "i": true, "a": true, "c": true}

// ScanColumnSites 对 src（已解析为 f）做单遍扫描，返回消费了列名 col 的全部位点。
// col 比较大小写不敏感；不做驼峰/下划线归一。纯函数：不写索引、不持久化（本切片刻意不 bump IDXVersion）。
//
// 发射判据（精度优先，见文末"欠报清单"）：动词调用点上，
// ① col 就在本行可见（Literal），或 ② 首实参是裸变量（Var，交给调用方跑 taint）。
// 两者都不满足的动词调用（如 `$order->select()`）不进 sites——
// 全量吐 select/find 会把噪声灌给调用方，而金标里"串在更早行"的 rawsql 形态
// 其消费点首参同样是字符串/变量，不会因此漏掉"动词行不含 col"的注入形。
func ScanColumnSites(src []byte, f *parser.File, col string) []ColumnSite {
	colL := strings.ToLower(col)
	if !colValidIdent(colL) {
		// col 含非标识符字节（"get.status"、空串、带空白）时词边界闸无从谈起，整趟作废。
		return nil
	}
	cs := &colScanner{src: src, colL: colL}
	for _, d := range f.Decls {
		if isTypeKind(d.Kind) {
			cs.ranges = append(cs.ranges, typeRange{lo: d.StartByte, hi: d.EndByte, qual: qualify(f.Namespace, d.Name)})
		}
	}
	cs.run()
	if len(cs.events) == 0 {
		return nil
	}
	starts := colLineStarts(src)
	hits := cs.lineHits(starts)
	out := make([]ColumnSite, 0, len(cs.events))
	for _, ev := range cs.events {
		line := colLineOf(starts, ev.off)
		colOff := -1
		if hs := hits[line]; len(hs) > 0 {
			colOff = hs[0]
		}
		// 成本闸（实测教训）：这段早先对**每个事件**都扫最多 4 KB 并小写化副本，
		// 全仓一次查询有上百万事件 ⇒ 200 s 不返回（HEAD 基线是秒级）。
		// 收敛为两条：只在"本行有命中"或"要靠区间收敛落点"时算；且不复制小写副本。
		inArg, argAbs := false, -1
		if colOff >= 0 || ev.varName == "" {
			if close := colCallClose(src, ev.callOff); close > ev.callOff {
				if off, ok := colInSpan(src, ev.callOff, close, cs.colL); ok {
					inArg, argAbs = true, ev.callOff+off
				}
			}
		}
		literal := colOff >= 0
		if !literal && ev.varName == "" {
			// **规则 A**（建片实测，救回 6 条金标 literal 行）：`->where([` / `->save([` 换行、
			// 键落在后续行时，金标的落点是**该语句括号内首个出现列名的行**，不是动词行
			// （SalesmanController.php:331→332、Model/Order.php:2311→2313 形）。
			// 判据必须是"语句内"而非"附近几行"：金标把函数内独立构造的
			// `$where['status']=…` 判成 excluded（AgencyBillLogic:102 落点在 108/112/181），
			// 所以只在越过语句终点（';'）之前找。
			if argAbs >= 0 {
				if l2, o2, ok := colLandingFromAbs(starts, argAbs); ok {
					line, colOff, literal = l2, o2, true
				}
			}
			if !literal {
				if l2, o2, ok := colFirstInStatement(src, starts, hits, line); ok {
					line, colOff, literal = l2, o2, true
				} else {
					continue
				}
			}
		}
		handle, kind := "", ev.recvKind
		end := ev.opIdx
		if ev.recvEnd >= 0 && ev.recvEnd > ev.recvStart && ev.recvEnd < ev.opIdx {
			end = ev.recvEnd // `(new …())` 形：外层括号不算接收符原文
		}
		if ev.recvStart >= 0 && ev.recvStart < end {
			handle = strings.TrimRight(string(src[ev.recvStart:end]), " \t\r\n")
		} else {
			handle, kind = "", "unknown"
		}
		out = append(out, ColumnSite{
			Line: line, Verb: ev.verb, Entry: ev.entry, Var: ev.varName, VarIndexed: ev.varIndexed,
			Literal: literal, Handle: handle, HandleKind: kind,
			Host: cs.hostAt(ev.off), ColOff: colOff,
			InArg: inArg, ArgAbs: argAbs,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return out
}

// colEvent 是扫描期收集的一次动词调用（下标全部是 src 的绝对字节偏移）。
type colEvent struct {
	varIndexed bool // 首参是下标形（`$x[...]`）：标量元素，不是整袋
	off        int  // 动词词首
	callOff    int  // 动词后的 '('
	opIdx      int  // 接收运算符 '->' / '::' 的首字节
	recvStart  int  // 接收符表达式起点；取不到 -1
	recvEnd    int  // 接收符原文的排他终点；-1 = 取到 opIdx（`new` 形裁掉外层括号）
	recvKind   string
	verb       string
	entry      string
	varName    string
}

// colScanner 与 siteScanner 同一套词法约定：单遍状态机，字符串态
// （sstring/dstring/heredoc/nowdoc）与 PHP 行/块注释统一识别，`?>` 后整段内联 HTML
// 不参与；动词/接收符只在 PHP 代码态认领。注释、HTML、heredoc/nowdoc 体记进 masked，
// 行可见性（Literal/ColOff）扫描时把这些区段扣掉。
type colScanner struct {
	src    []byte
	i      int
	line   int
	colL   string
	events []colEvent
	masked [][2]int // 不参与"本行可见"判定的区段 [lo,hi)：注释、内联 HTML、heredoc/nowdoc 体
	ranges []typeRange
}

func (cs *colScanner) run() {
	n := len(cs.src)
	cs.line = 1 // 不变式同 siteScanner.run：游标停在第 cs.line 行上
	// 文件头若是纯 HTML（`<?php` 之前），整段跳过并记掩码。
	head := 0
	for cs.i < n {
		if cs.src[cs.i] == '<' && cs.i+1 < n && cs.src[cs.i+1] == '?' {
			if cs.enterTag() {
				break
			}
		}
		cs.advanceOne()
	}
	if cs.i > head {
		cs.masked = append(cs.masked, [2]int{head, cs.i})
	}
	for cs.i < n {
		c := cs.src[cs.i]
		switch {
		case c == '\n':
			cs.advanceOne()
		case c == '<' && cs.i+1 < n && cs.src[cs.i+1] == '?':
			// 已在 PHP 态再遇 `<?` 是畸形/内嵌；照规则 `?>` 才会出态，这里跳过两字节
			cs.advanceTo(cs.i + 2)
		case c == '?' && cs.i+1 < n && cs.src[cs.i+1] == '>':
			start := cs.i
			cs.advanceTo(cs.i + 2)
			cs.skipHTML()
			cs.masked = append(cs.masked, [2]int{start, cs.i})
		case c == '/' && cs.i+1 < n && cs.src[cs.i+1] == '/':
			cs.skipLineComment()
		case c == '/' && cs.i+1 < n && cs.src[cs.i+1] == '*':
			cs.skipBlockComment()
		case c == '#' && cs.i+1 < n && cs.src[cs.i+1] != '[':
			// PHP 8 属性 `#[` 不是注释
			cs.skipLineComment()
		case c == '\'' || c == '"':
			cs.consumeString(c)
		case c == '<' && cs.i+2 < n && cs.src[cs.i+1] == '<' && cs.src[cs.i+2] == '<':
			if !cs.scanHeredoc() {
				cs.advanceOne()
			}
		case isIdentStart(c) && (cs.i == 0 || !isIdentByte(cs.src[cs.i-1])):
			cs.handleWord(cs.i)
		default:
			cs.advanceOne()
		}
	}
}

func (cs *colScanner) advanceOne() {
	if cs.src[cs.i] == '\n' {
		cs.line++
	}
	cs.i++
}

func (cs *colScanner) advanceTo(pos int) {
	if pos > len(cs.src) {
		pos = len(cs.src)
	}
	for p := cs.i; p < pos; p++ {
		if cs.src[p] == '\n' {
			cs.line++
		}
	}
	cs.i = pos
}

func (cs *colScanner) enterTag() bool {
	n := len(cs.src)
	rest := strings.ToLower(string(cs.src[cs.i:min(cs.i+5, n)]))
	switch {
	case strings.HasPrefix(rest, "<?php"):
		cs.advanceTo(cs.i + 5)
		return true
	case cs.i+2 < n && cs.src[cs.i+2] == '=':
		cs.advanceTo(cs.i + 2)
		return true
	case strings.HasPrefix(rest, "<?xml"):
		return false
	default:
		cs.advanceTo(cs.i + 2) // 短标签
		return true
	}
}

func (cs *colScanner) skipHTML() {
	n := len(cs.src)
	for cs.i < n {
		if cs.src[cs.i] == '<' && cs.i+1 < n && cs.src[cs.i+1] == '?' {
			if cs.enterTag() {
				return
			}
		}
		cs.advanceOne()
	}
}

func (cs *colScanner) skipLineComment() {
	start := cs.i
	n := len(cs.src)
	for cs.i < n && cs.src[cs.i] != '\n' {
		cs.i++
	}
	cs.masked = append(cs.masked, [2]int{start, cs.i})
}

func (cs *colScanner) skipBlockComment() {
	start := cs.i
	cs.advanceTo(cs.i + 2)
	n := len(cs.src)
	for cs.i < n {
		if cs.src[cs.i] == '*' && cs.i+1 < n && cs.src[cs.i+1] == '/' {
			cs.advanceTo(cs.i + 2)
			cs.masked = append(cs.masked, [2]int{start, cs.i})
			return
		}
		cs.advanceOne()
	}
	cs.masked = append(cs.masked, [2]int{start, cs.i})
}

// consumeString 从开引号吞到闭引号（含转义），只推进游标：
// 串内容里的 `status` 由 lineHits 按行认领（本行可见性），串里的动词不成事件。
func (cs *colScanner) consumeString(q byte) {
	cs.i++
	n := len(cs.src)
	for cs.i < n {
		c := cs.src[cs.i]
		if c == '\\' {
			cs.advanceTo(cs.i + 2)
			continue
		}
		if c == q {
			cs.advanceTo(cs.i + 1)
			return
		}
		cs.advanceOne()
	}
}

// scanHeredoc：<<<[']IDENT['] 到 trim 后以 IDENT 起头的结束行（与 scanHeredoc 同形）。
// 本片刻意不进 heredoc/nowdoc 体找列名（§3.2 的 rawsql 多行串口径由 taint 侧处理）：
// 体内容整段记掩码，动词行若只靠 heredoc 里的 col 支撑可见性，会得到 Literal=false——
// 宁可欠报，不把跨行串文本谎成本行事实。
func (cs *colScanner) scanHeredoc() bool {
	n := len(cs.src)
	j := cs.i + 3
	for j < n && (cs.src[j] == ' ' || cs.src[j] == '\t') {
		j++
	}
	var quote byte
	if j < n && (cs.src[j] == '\'' || cs.src[j] == '"') {
		quote = cs.src[j]
		j++
	}
	s := j
	for j < n && (isIdentByte(cs.src[j]) || cs.src[j] == '\\') {
		j++
	}
	id := string(cs.src[s:j])
	if id == "" {
		return false
	}
	if quote != 0 {
		if j >= n || cs.src[j] != quote {
			return false
		}
		j++
	}
	for j < n && cs.src[j] != '\n' {
		j++
	}
	if j >= n {
		return false
	}
	contentStart := j + 1
	k := contentStart
	for k < n {
		ls := k
		for k < n && cs.src[k] != '\n' {
			k++
		}
		trimmed := strings.TrimLeft(string(cs.src[ls:k]), " \t")
		if strings.HasPrefix(trimmed, id) && !isIdentByte(firstOr(trimmed[len(id):], 0)) {
			cs.masked = append(cs.masked, [2]int{contentStart, ls})
			cs.advanceTo(ls)
			return true
		}
		if k < n {
			k++
		}
	}
	cs.masked = append(cs.masked, [2]int{contentStart, n})
	cs.advanceTo(n)
	return true
}

// handleWord 在代码态读一个标识符词：是动词表里的词、且挂 `->`/`::` 并后随 `(`，
// 就收一次调用事件（一行多次动词出多个事件——任务书关键行为 3）。
// 词法边界天然由整词比较保证：getStatus/order_status/status_text 永不等于 col，
// 也不会在动词面误命中（关键行为 8 的同族陷阱）。
func (cs *colScanner) handleWord(s int) {
	n := len(cs.src)
	e := s
	for e < n && isIdentByte(cs.src[e]) {
		e++
	}
	spec, ok := colVerbs[strings.ToLower(string(cs.src[s:e]))]
	if !ok {
		cs.advanceTo(e)
		return
	}
	p := prevNonSpace(cs.src, s-1)
	if p < 1 {
		cs.advanceTo(e)
		return
	}
	var opIdx int
	var isStatic bool
	switch {
	case cs.src[p] == '>' && cs.src[p-1] == '-':
		opIdx = p - 1
	case cs.src[p] == ':' && cs.src[p-1] == ':':
		opIdx = p - 1
		isStatic = true
	default:
		cs.advanceTo(e)
		return
	}
	q := colNextNonSpace(cs.src, e)
	if q < 0 || cs.src[q] != '(' {
		cs.advanceTo(e) // 属性访问 `->where` 不是调用
		return
	}
	v, idx := colFirstArgVar(cs.src, q)
	start, end, kind := cs.resolveReceiver(opIdx, isStatic)
	cs.events = append(cs.events, colEvent{
		off: s, callOff: q, opIdx: opIdx, recvStart: start, recvEnd: end, recvKind: kind,
		verb: spec.verb, entry: spec.entry, varName: v, varIndexed: idx,
	})
	cs.advanceTo(e)
}

// resolveReceiver 从运算符首字节 opIdx 向左还原接收符表达式（起点、原文排他终点、形状）。
// 终点除 `(new …)` 形（裁掉外层括号）外一律 -1，由调用方截到 opIdx。形状面：
//   - `$this` → this；`$x` / `$x['k']` → var
//   - `D('Order')`/`M('order')`/`I('get.status')` 全局工厂形 → factory（Handle 保留引号原文）
//   - `(new \A\B\Order())` → new
//   - `X::getModel()` / `X::find()` → static
//   - `$order->where($w)->where(...)` 的第二环 → chain（起点回到链头，Handle=链前段原文）
//
// 括号回配是带引号跳过的近似扫描（不跑注释态——同一条语句回越过注释的概率极低，
// 越不过时以 ';'/'{'/'}' 语句边界收口返回 unknown，宁缺勿错）。
func (cs *colScanner) resolveReceiver(opIdx int, isStatic bool) (int, int, string) {
	src := cs.src
	e := prevNonSpace(src, opIdx-1)
	for e >= 0 {
		switch {
		case src[e] == ')':
			o := colMatchOpenBack(src, e)
			if o < 0 {
				return -1, -1, "unknown"
			}
			k := o + 1
			for k < e && colIsSpace(src[k]) {
				k++
			}
			if colWordAt(src, k, "new") {
				return k, e, "new" // 外层 `(` 在 k 之前、外层 `)` 恰在 e：src[k:e] 即 new 表达式原文
			}
			wEnd := prevNonSpace(src, o-1)
			if wEnd < 0 {
				return -1, -1, "unknown"
			}
			if src[wEnd] == ')' {
				e = wEnd // 嵌套调用形 `foo(bar())->verb`：继续外剥
				continue
			}
			wStart := prevWordStart(src, wEnd)
			word := strings.ToLower(string(src[wStart : wEnd+1]))
			p := prevNonSpace(src, wStart-1)
			// p 是函数名左侧紧邻字节：方法链时它是 '>' 或第二个 ':'（op 起点在 p-1）。
			// 注意不内传子层的 recvEnd：外层接收符文本一直取到本层 opIdx。
			if p >= 1 && src[p] == '>' && src[p-1] == '-' {
				st, _, _ := cs.resolveReceiver(p-1, false)
				return st, -1, "chain"
			}
			if p >= 1 && src[p] == ':' && src[p-1] == ':' {
				st, _, _ := cs.resolveReceiver(p-1, true)
				return st, -1, "static"
			}
			if colFactoryFuncs[word] && !colWordEmbedded(src, p) {
				return wStart, -1, "factory"
			}
			return wStart, -1, "unknown" // 全局函数调用形 `foo()->verb`：原文带回，形状不猜
		case src[e] == ']' || src[e] == '}':
			o := colMatchCloseBack(src, e)
			if o < 0 {
				return -1, -1, "unknown"
			}
			wEnd := prevNonSpace(src, o-1)
			if wEnd < 0 || !(isIdentByte(src[wEnd]) || src[wEnd] == '$') {
				return -1, -1, "unknown"
			}
			st, kind := cs.identBack(wEnd, isStatic)
			return st, -1, kind
		default:
			if isIdentByte(src[e]) {
				st, kind := cs.identBack(e, isStatic)
				return st, -1, kind
			}
			return -1, -1, "unknown" // `$m = ;` 之类畸形/取不到：Handle 空、kind unknown
		}
	}
	return -1, -1, "unknown"
}

// identBack 从标识符（或 $var）末字节向左取整词起点：`$this`→this、`$x`→var、
// 裸词在 `::` 语境是类名（含 `\A\B` 限定形，向前吞命名空间段）→static，
// 裸词挂 `->` 是常量属性链一类畸形 →chain。
func (cs *colScanner) identBack(end int, isStatic bool) (int, string) {
	src := cs.src
	if end < 0 || src[end] == '$' {
		return -1, "unknown"
	}
	k := end
	for k >= 0 && isIdentByte(src[k]) {
		k--
	}
	wStart := k + 1
	if wStart == 0 {
		if isStatic {
			return 0, "static"
		}
		return -1, "unknown"
	}
	if src[wStart-1] == '$' {
		name := string(src[wStart : end+1])
		wStart--
		if name == "this" {
			return wStart, "this"
		}
		return wStart, "var"
	}
	// 裸标识符：向前吞 `\` 限定段（`\Acme\Mod\_cls` 全词起于首个 `\`）。
	for wStart > 0 && src[wStart-1] == '\\' {
		j := wStart - 2
		for j >= 0 && isIdentByte(src[j]) {
			j--
		}
		wStart = j + 1
	}
	if isStatic {
		return wStart, "static"
	}
	return wStart, "chain"
}

func (cs *colScanner) hostAt(off int) string {
	for _, r := range cs.ranges {
		if off >= r.lo && off < r.hi {
			return r.qual
		}
	}
	return ""
}

// lineHits 逐行找 col 的词边界命中（大小写不敏感），扣掉 masked（注释/内联 HTML/
// heredoc 体不算"本行可见"——关键行为 9/10 的负控面都压在这里）。
// 边界判定即关键行为 8：order_status / status_text / getStatus / `col` 之外的
// 任何"粘着标识符字节"的出现都不算命中；反引号、引号、`$`、`.` 都是合法边界。
func (cs *colScanner) lineHits(starts []int) map[int][]int {
	n := len(cs.src)
	out := map[int][]int{}
	for li, lo := range starts {
		hi := n
		if li+1 < len(starts) {
			hi = starts[li+1] - 1 // 行尾换行符之前
			if hi < lo {
				hi = lo
			}
		}
		seg := strings.ToLower(string(cs.src[lo:hi]))
		p := 0
		for {
			i := strings.Index(seg[p:], cs.colL)
			if i < 0 {
				break
			}
			i += p
			abs := lo + i
			okL := i == 0 || !isIdentByte(cs.src[abs-1])
			e := abs + len(cs.colL)
			okR := e >= hi || !isIdentByte(cs.src[e])
			// **下标读不算列位点**：`$order['status'] != X` 只是 PHP 侧分支条件，
			// 发往 DB 的谓词里没有它（金标 Auser/OrderLogic.php:1117、OrderLogic.php:1254 两条
			// excluded 的形状）。判据是"**出现在 $var[…] 里且右括号后不是赋值**"；
			// `$w['status'] = 3` 这种进袋写必须保留，否则 inject 形态全线塌掉。
			if okL && okR && !colOverlaps(cs.masked, abs, len(cs.colL)) && !colSubscriptRead(cs.src, abs, hi, len(cs.colL)) {
				out[li+1] = append(out[li+1], i)
			}
			p = i + 1
		}
	}
	return out
}

// colSubscriptRead 判一次列名出现是否落在 `$var[ … ]` 下标里、且该下标整体是被**读**而非被写。
func colSubscriptRead(src []byte, abs, hi, colLen int) bool {
	q := abs
	for q > 0 && (src[q-1] == '\'' || src[q-1] == '"' || src[q-1] == ' ' || src[q-1] == '\t') {
		q--
	}
	if q == 0 || src[q-1] != '[' {
		return false
	}
	k := q - 1 // '['
	for k > 0 && (src[k-1] == ' ' || src[k-1] == '\t') {
		k--
	}
	if k == 0 {
		return false
	}
	// 左邻必须是一个标识符（可带 `$`），否则是数组字面量的键位而非下标读
	j := k - 1
	for j >= 0 && isIdentByte(src[j]) {
		j--
	}
	if j == k-1 || (j >= 0 && src[j] == '$') {
		if j < k-1 && (j == 0 || (src[j-1] != '>' && !isIdentByte(src[j-1]) && src[j-1] != '\\')) {
			// $var[ 或 var[ 形状都算下标语境
		} else if j >= 0 {
			return false
		}
	} else if !(src[k-1] == ']' || src[k-1] == ')') {
		return false
	}
	// 找右括号，再看它后面是不是赋值
	depth := 0
	e := k
	for ; e < hi; e++ {
		switch src[e] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				goto after
			}
		}
	}
	return false
after:
	m := e + 1
	for m < hi && (src[m] == ' ' || src[m] == '\t') {
		m++
	}
	if m >= hi || src[m] != '=' {
		return true // 读
	}
	if m+1 < hi && src[m+1] == '=' {
		return true // == 比较
	}
	if m+1 < hi && src[m+1] == '>' {
		return true // => 是数组键位，不是下标写；但这里已确认处在 $var[ 语境，保守按读处理
	}
	return false // $var['col'] = … 进袋写
}

// —— 小工具（词法层私有；table_sites 的 prevNonSpace/prevWordStart/isIdentByte 等直接复用）——

func colValidIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isIdentByte(s[i]) {
			return false
		}
	}
	return true
}

func colIsSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func colNextNonSpace(src []byte, i int) int {
	for i < len(src) && colIsSpace(src[i]) {
		i++
	}
	if i >= len(src) {
		return -1
	}
	return i
}

// colWordAt 判断 src[k:] 是否为独立单词 word（前后非标识符字节）。
func colWordAt(src []byte, k int, word string) bool {
	if k+len(word) > len(src) || !strings.EqualFold(string(src[k:k+len(word)]), word) {
		return false
	}
	if k > 0 && (isIdentByte(src[k-1]) || src[k-1] == '\\') {
		return false
	}
	e := k + len(word)
	return e >= len(src) || !isIdentByte(src[e])
}

// colWordEmbedded：词前的非空白字节是标识符/`$`/`\`/`:`/`>` ⇒ 该词粘在别人身上
// （命名空间段、变量尾巴、方法链），不是全局工厂调用形。
func colWordEmbedded(src []byte, p int) bool {
	if p < 0 {
		return false
	}
	c := src[p]
	return isIdentByte(c) || c == '$' || c == '\\' || c == ':' || c == '>'
}

// colMatchOpenBack 从闭括号下标回配到开括号；跨引号段整体跳过（近似），
// 触到 ';' '{' '}' 语句边界即弃。
func colMatchOpenBack(src []byte, close int) int {
	depth := 0
	k := close
	for k >= 0 {
		c := src[k]
		switch {
		case c == ')':
			depth++
			k--
		case c == '(':
			depth--
			if depth == 0 {
				return k
			}
			k--
		case c == '\'' || c == '"':
			if k > 0 && src[k-1] == '\\' {
				k--
				continue
			}
			m := -1
			for j := k - 1; j >= 0; j-- {
				if src[j] == c && (j == 0 || src[j-1] != '\\') {
					m = j
					break
				}
			}
			if m < 0 {
				return -1
			}
			k = m - 1
		case c == ';' || c == '{' || c == '}':
			return -1
		default:
			k--
		}
	}
	return -1
}

// colMatchCloseBack 同 colMatchOpenBack，方向为 `]}`→`[`/`{`（数组下标接收符 `$a['x']->verb`）。
func colMatchCloseBack(src []byte, close int) int {
	depth := 0
	k := close
	for k >= 0 {
		c := src[k]
		switch {
		case c == ']' || c == '}':
			depth++
			k--
		case c == '[' || c == '{':
			depth--
			if depth == 0 {
				return k
			}
			k--
		case c == '\'' || c == '"':
			if k > 0 && src[k-1] == '\\' {
				k--
				continue
			}
			m := -1
			for j := k - 1; j >= 0; j-- {
				if src[j] == c && (j == 0 || src[j-1] != '\\') {
					m = j
					break
				}
			}
			if m < 0 {
				return -1
			}
			k = m - 1
		case c == ';':
			return -1
		default:
			k--
		}
	}
	return -1
}

// colFirstArgVar 取调用首实参的"裸变量形"：`$x` → ("x",false)、`$x[...]` → ("x",true)；
// 字面量数组/字符串/三元/成员链一律 ("",false)（任务书关键行为 1/2 的分水岭）。
// 第二返回值"下标形"是 miss 类 4 的判据：`->find($rows[0]['id'])` 取的是**一个标量元素**，
// 不是"整袋来源不明的数组进 SQL"，既不该判位点、也不该把同语句的链首字面量位点一起抹掉。
func colFirstArgVar(src []byte, open int) (string, bool) {
	n := len(src)
	j := open + 1
	for j < n && colIsSpace(src[j]) {
		j++
	}
	if j >= n || src[j] != '$' {
		return "", false
	}
	s := j + 1
	e := s
	for e < n && isIdentByte(src[e]) {
		e++
	}
	if e == s {
		return "", false
	}
	indexed := false
	if e < n {
		switch src[e] {
		case ',', ')', ']', ';', ' ':
		case '[':
			indexed = true
		default:
			return "", false // `$a->b`、`$x ? …`、`$xx` 粘连形不当变量消费
		}
	}
	return string(src[s:e]), indexed
}

// colFirstInStatement 从 verbLine 起在本语句内找首个"列名可见"的行。
// 语句终点判定用行尾 `;`（含 `)];` 形），最多下探 8 行——金标里最远的一例是 2311→2313。
// hits 已按掩码剔掉注释/HTML/heredoc 体，所以这里不重复判词法。
func colFirstInStatement(src []byte, starts []int, hits map[int][]int, verbLine int) (int, int, bool) {
	for l := verbLine; l <= verbLine+8 && l <= len(starts); l++ {
		if hs := hits[l]; len(hs) > 0 {
			return l, hs[0], true
		}
		lo := starts[l-1]
		hi := len(src)
		if l < len(starts) {
			hi = len(src)
			if nxt := colLineStartOf(starts, l+1); nxt > 0 && nxt < hi {
				hi = nxt
			}
		}
		_ = lo
		if colLineEndsStmt(src, lo, min(hi, len(src))) {
			return 0, -1, false
		}
	}
	return 0, -1, false
}

func colClamp(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func colLineStartOf(starts []int, line int) int {
	if line < 1 || line > len(starts) {
		return -1
	}
	return starts[line-1]
}

// colLineEndsStmt 判一行代码文本（去行尾注释后）是否以语句终止符收尾。
func colLineEndsStmt(src []byte, lo, hi int) bool {
	if lo < 0 || hi > len(src) || lo >= hi {
		return false
	}
	t := strings.TrimRight(string(src[lo:hi]), " \t\r\n")
	if i := strings.Index(t, "//"); i >= 0 {
		t = strings.TrimRight(t[:i], " \t")
	}
	if t == "" {
		return false
	}
	last := t[len(t)-1]
	return last == ';' || last == '{' || last == '}'
}

func colLineStarts(src []byte) []int {
	starts := []int{0}
	for i, c := range src {
		if c == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// colLineOf 返回 off（绝对字节）所在的 1 基行号。
func colLineOf(starts []int, off int) int {
	lo, hi := 0, len(starts)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if starts[mid-1] <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo < 1 {
		lo = 1
	}
	return lo
}

// colOverlaps 判 [pos,pos+len) 是否落进任一掩码段（masked 按扫描序天然升序，可早退）。
func colOverlaps(masked [][2]int, pos, ln int) bool {
	for _, r := range masked {
		if r[0] >= pos+ln {
			return false
		}
		if r[1] > pos {
			return true
		}
	}
	return false
}

// 欠报清单（精度优先，均为刻意决定）：
//  1. heredoc/nowdoc 体不检 col（见 scanHeredoc 注释）：`->query($sql)` 得到
//     Var="sql"、Literal=false、ColOff=-1，跨行串文本由调用方 taint 层补判。
//  2. 动词行不含 col 且首参非裸变量的调用不进 sites（如 `$order->select()`）：
//     全量吐投影动词会把整文件灌成噪声，而注入形的落点（§3.4）首参恒为变量，不因此漏。
//  3. col 带非标识符字节（含 "get.status" 点形）整趟返回 nil：词边界闸是本项目
//     点名过的静默失败类，宁可整趟不出，不做部分匹配。

// colCallClose 返回 open 处 '(' 的匹配 ')' 下标，取不到返回 -1。
// 必须带跨度上限：未闭合的 '('（真实代码里有半截串、截断文件）若扫到 EOF，
// 复杂度退化成"事件数 × 文件大小"——实测一次全仓查询挂死 12 分钟。
// 超上限返回 -1，调用方退回行级判定（保守：宁可少判语义，不可丢位点）。
func colCallClose(src []byte, open int) int {
	if open < 0 || open >= len(src) || src[open] != '(' {
		return -1
	}
	const maxArgSpan = 4096
	limit := open + maxArgSpan
	if limit > len(src) {
		limit = len(src)
	}
	depth := 0
	for i := open; i < limit; i++ {
		switch src[i] {
		case '\'', '"':
			q := src[i]
			for i++; i < limit; i++ {
				if src[i] == '\\' {
					i++
					continue
				}
				if src[i] == q {
					break
				}
			}
		case '/':
			if i+1 < limit && src[i+1] == '/' {
				for i < limit && src[i] != '\n' {
					i++
				}
				i--
			} else if i+1 < limit && src[i+1] == '*' {
				if j := colBlockCommentEnd(src, i+2, limit); j > 0 {
					i = j
				}
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func colBlockCommentEnd(src []byte, from, limit int) int {
	for i := from; i+1 < limit; i++ {
		if src[i] == '*' && src[i+1] == '/' {
			return i + 1
		}
	}
	return -1
}

// colInSpan 在 [from,to) 内找首个带标识符边界的列名，返回相对 from 的偏移。
// 逐字节折叠比较、零分配：这个函数在一次全仓查询里要被调用上百万次，
// 早先 `strings.ToLower(string(src[from:to]))` 的写法就是它把查询拖死的。
func colInSpan(src []byte, from, to int, colL string) (int, bool) {
	if from < 0 || to <= from || to > len(src) || colL == "" {
		return 0, false
	}
	n := len(colL)
	for i := from; i+n <= to; i++ {
		ok := true
		for k := 0; k < n; k++ {
			b := src[i+k]
			if b >= 'A' && b <= 'Z' {
				b += 32
			}
			if b != colL[k] {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		leftOK := i == from || !isIdentByte(src[i-1])
		right := i + n
		rightOK := right >= to || !isIdentByte(src[right])
		if leftOK && rightOK {
			return i - from, true
		}
		i += n - 1
	}
	return 0, false
}

// colLandingFromAbs 把"区间内命中的绝对偏移"换算成 (行, 行内偏移)——规则 A 的精确落点。
func colLandingFromAbs(starts []int, abs int) (int, int, bool) {
	if abs < 0 {
		return 0, -1, false
	}
	line := colLineOf(starts, abs)
	if line < 1 || line > len(starts) {
		return 0, -1, false
	}
	return line, abs - starts[line-1], true
}
