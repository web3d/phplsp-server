package index

import (
	"strings"

	"github.com/web3d/phplsp-server/internal/parser"
)

// —— P6 框架规则层第一片：禅道式"表名常量"的查询期还原（纯函数，不 bump IDXVersion）。
//
// 背景（testdata/agent/results/2026-12-18-crossrepo/README.md §2）：禅道的表归属不走
// model 的 `$tableName` 字面量，而是 `define('TABLE_STORY', '`' . $config->db->prefix . 'story`')`
// + `$this->dao->from(TABLE_STORY)`。既有 `$/phpls/table` / `$/phpls/impact` 只认
// ClassInfo.Table/TrueTable，对这条通道整轴失明。本文件只提供**还原层事实**：
// 从单个源文件扫出 define 表名常量、把一处常量引用解析回表名。索引格式与持久化一律不动。
//
// 词法口径与同包 table_sites.go / col_sites.go 完全一致：单遍状态机，PHP 行/块注释、
// `?>` 后的内联 HTML、heredoc/nowdoc 体一律不进认领（切片 8 naiveTableScan 的教训）。
// 已知欠覆盖（本片刻意不做）：顶层 `const TABLE_X = '…'` 声明形、函数体内 define 的
// 作用域判定——通道接进出口后按语料实测再决定是否补。

// ConstTableState 是 define 值表达式的静态还原态。
type ConstTableState string

const (
	// ConstTableLiteral 值是纯字面量拼接且形状是表名：Table 即物理表名（原样，已含前缀不猜拆）。
	ConstTableLiteral ConstTableState = "literal"
	// ConstTablePrefixed 值 = 字面量 ∪ 恰好"前缀线索"形非常量项（`$config->db->prefix`、
	// `DB_PREFIX`、`$tablePrefix`）：前缀运行期才知道，Table 用 constPrefixPlaceholder
	// 占位表达，Logical 是占位之后的去前缀名，PrefixSrc 记前缀取值线索。绝不凭空造 `zt_story`。
	ConstTablePrefixed ConstTableState = "prefixed"
	// ConstTableRuntime 值依赖运行期（拼接里有非前缀变量/函数调用/他常量/插值 dstring）：
	// 不可还原，但区别于 not_table——它**可能**是表名，只是静态不可知。
	ConstTableRuntime ConstTableState = "runtime"
	// ConstTableNotTable 值可静态还原但形状不是表名（含空白/无字母的字面量、数字等）：
	// 它**不是**表名，不是"还没还原出来"。
	ConstTableNotTable ConstTableState = "not_table"
)

// constPrefixPlaceholder 是"前缀未定"在 Table 里的显式表达。选 ASCII 花括号形
// `{prefix}`：MySQL 表名字符集不含 `{`/`}`，调用方可无歧义检测并自行决定退化成
// LIKE '%story' 还是原样展示；不猜任何具体前缀（"zt_" 是禅道默认值，不是事实）。
const constPrefixPlaceholder = "{prefix}"

// ConstTable 是一个"表名常量"事实：常量名、还原出的物理表名、可选的逻辑名（去前缀）。
type ConstTable struct {
	Name      string // 如 TABLE_STORY
	Table     string // 还原后的物理表名（已含前缀时保留原样；前缀未定时含 "{prefix}" 占位）；不可还原为 ""
	Logical   string // 去前缀名（若能判定前缀），否则空
	File      string // Scan 不掌握路径、恒为 ""；由调用方回填（本包其它事实用 URI，建议同 FileIndex.URI）
	Line      int    // define 词首所在行，1 基
	PrefixSrc string // 前缀取值线索（如 "$config->db->prefix"），无法判定时空
	State     ConstTableState
	Value     string // 值表达式原文（诊断用：出口回显"为什么没还原"）
}

// ScanConstTables 扫单个源文件里的 define('TABLE_X', …) 形状，返回表名常量事实。
// 必须走状态机口径（注释/HTML/heredoc 内不算）；纯函数：不写索引、不持久化、不 bump IDXVersion。
// f 仅为签名稳定/后续宿主归属预留，本片未消费。
//
// 收录判据（宁欠不噪——ResolveTableRef 按名精确取用，多收无益）：
//   - 值静态还原成表名形状（literal/prefixed）→ 一律收录，不看常量名；
//   - 值不可还原（runtime/not_table）→ 仅当常量名含 TABLE 词段才收录，
//     供 Resolve 区分"未定义 / 值依赖运行期 / 值不是表名"三种未命中原因。
//
// 同名重复 define（`if(!defined(…)) define(…)` 条件加载）不去重、按文件序返回，
// 优先级由调用方决定。
func ScanConstTables(src []byte, f *parser.File) []ConstTable {
	cs := &constScanner{src: src}
	cs.run()
	return cs.out
}

// ResolveTableRef 判一处 `from TABLE_X` / `dao->from(TABLE_X)` / `update(TABLE_X)`
// 引用解析到哪个常量。PHP define 常量大小写敏感，这里做**精确**名匹配（引用方的前导
// `\` 全局分隔符会先剥掉）；同名多条时取列表中第一条可还原的。
//
// 未命中的三种原因由返回值自证：
//   - (ConstTable{}, false)        → 列表里没有该名 ⇒ 未定义；
//   - (entry, false) State=runtime → 已定义，值依赖运行期，静态不可还原；
//   - (entry, false) State=not_table → 已定义，值不是表名。
func ResolveTableRef(name string, tables []ConstTable) (ConstTable, bool) {
	name = strings.TrimPrefix(name, `\`)
	var firstUnrestorable *ConstTable
	for i := range tables {
		if tables[i].Name != name {
			continue
		}
		if tables[i].State == ConstTableLiteral || tables[i].State == ConstTablePrefixed {
			return tables[i], true
		}
		if firstUnrestorable == nil {
			firstUnrestorable = &tables[i]
		}
	}
	if firstUnrestorable != nil {
		return *firstUnrestorable, false
	}
	return ConstTable{}, false
}

// —— 扫描器（run 循环与 siteScanner / colScanner 同构）——

type constScanner struct {
	src  []byte
	i    int
	line int
	out  []ConstTable
}

func (cs *constScanner) run() {
	n := len(cs.src)
	cs.line = 1 // 不变式：游标停在第 cs.line 行上；advanceOne/advanceTo 吞过 '\n' 才 +1
	// 文件头若是纯 HTML（`<?php` 之前），先跳过。
	for cs.i < n {
		if cs.src[cs.i] == '<' && cs.i+1 < n && cs.src[cs.i+1] == '?' {
			if cs.enterTag() {
				break
			}
		}
		cs.advanceOne()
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
			cs.advanceTo(cs.i + 2)
			cs.skipHTML()
		case c == '/' && cs.i+1 < n && cs.src[cs.i+1] == '/':
			cs.skipLineComment()
		case c == '/' && cs.i+1 < n && cs.src[cs.i+1] == '*':
			cs.skipBlockComment()
		case c == '#' && cs.i+1 < n && cs.src[cs.i+1] != '[':
			// PHP 8 属性 `#[` 不是注释
			cs.skipLineComment()
		case c == '\'' || c == '"' || c == '`':
			cs.skipString(c)
		case c == '<' && cs.i+2 < n && cs.src[cs.i+1] == '<' && cs.src[cs.i+2] == '<':
			if !cs.skipHeredoc() {
				cs.advanceOne()
			}
		case isIdentStart(c):
			w := cs.i
			for cs.i < n && isIdentByte(cs.src[cs.i]) {
				cs.i++ // isIdentByte 排除 '\n'：整词同行，行号不变
			}
			if strings.EqualFold(string(cs.src[w:cs.i]), "define") && cs.defineCallOK(w) {
				cs.parseDefine(cs.i)
			}
		default:
			cs.advanceOne()
		}
	}
}

func (cs *constScanner) advanceOne() {
	if cs.src[cs.i] == '\n' {
		cs.line++
	}
	cs.i++
}

func (cs *constScanner) advanceTo(pos int) {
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

func (cs *constScanner) enterTag() bool {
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

func (cs *constScanner) skipHTML() {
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

func (cs *constScanner) skipLineComment() {
	n := len(cs.src)
	for cs.i < n && cs.src[cs.i] != '\n' {
		cs.i++
	}
}

func (cs *constScanner) skipBlockComment() {
	cs.advanceTo(cs.i + 2)
	n := len(cs.src)
	for cs.i < n {
		if cs.src[cs.i] == '*' && cs.i+1 < n && cs.src[cs.i+1] == '/' {
			cs.advanceTo(cs.i + 2)
			return
		}
		cs.advanceOne()
	}
}

// skipString 吞一个引号串（'/" 同 table_sites.go consumeString 的转义口径，
// "`" 为 shell-exec 串），内容不做任何认领。
func (cs *constScanner) skipString(q byte) {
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

// skipHeredoc 与 siteScanner.scanHeredoc 同形（PHP 7.3 允许缩进结束标签），体内容丢弃：
// nowdoc/heredoc 里的 `define(...)` 是文本不是 token（规则 4）。
func (cs *constScanner) skipHeredoc() bool {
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
	k := j + 1
	for k < n {
		ls := k
		for k < n && cs.src[k] != '\n' {
			k++
		}
		trimmed := strings.TrimLeft(string(cs.src[ls:k]), " \t")
		if strings.HasPrefix(trimmed, id) && !isIdentByte(firstOr(trimmed[len(id):], 0)) {
			cs.advanceTo(ls) // 停在结束标签行首，闭合行余部交回主循环（与 table_sites 同点）
			return true
		}
		if k < n {
			k++
		}
	}
	cs.advanceTo(n)
	return true
}

// defineCallOK 词法闸（argBacklink 同族纪律）：`define` 词首**直接相邻**的前一字节
// 不得是标识符字节/`$`（myDefine、$define 不是调用）；前一个非空白不得挂 `->`/`::`
// （方法调用）或构成 NS\define 限定形（全局转义形 `\define(` 收）——注意 `<?php` 的
// 尾字母是"非空白前邻"但不是词法粘连，只有紧邻字节与 ->/::/\ 三种形状参与判定；
// 词后首个非空白必须是 `(`。
func (cs *constScanner) defineCallOK(wordStart int) bool {
	if wordStart > 0 {
		if c := cs.src[wordStart-1]; isIdentByte(c) || c == '$' {
			return false
		}
	}
	if p := prevNonSpace(cs.src, wordStart-1); p >= 0 {
		c := cs.src[p]
		if c == '>' && p >= 1 && cs.src[p-1] == '-' {
			return false
		}
		if c == ':' && p >= 1 && cs.src[p-1] == ':' {
			return false
		}
		if c == '\\' && p >= 1 && (isIdentByte(cs.src[p-1]) || cs.src[p-1] == '$') {
			return false
		}
	}
	q := cs.nextNonSpace(cs.i)
	return q >= 0 && q < len(cs.src) && cs.src[q] == '('
}

func (cs *constScanner) nextNonSpace(from int) int {
	n := len(cs.src)
	for i := from; i < n; i++ {
		switch cs.src[i] {
		case ' ', '\t', '\n', '\r':
		default:
			return i
		}
	}
	return -1
}

// parseDefine 从 define 词尾（cs.i）吞整个调用：取头两个顶层实参——名字必须整段是
// 一个无插值引号串，值进 classifyConstValue——最后把游标停在闭括号之后。
func (cs *constScanner) parseDefine(afterWord int) {
	defLine := cs.line
	paren := cs.nextNonSpace(afterWord)
	segs, end := cs.defineArgs(paren)
	cs.advanceTo(end)
	if len(segs) < 2 {
		return
	}
	name, ok := constArgName(cs.src, segs[0])
	if !ok {
		return
	}
	e, include := classifyConstValue(cs.src, segs[1], name)
	if !include {
		return
	}
	e.Name = name
	e.Line = defLine
	cs.out = append(cs.out, e)
}

// defineArgs 从 define 的 `(` 起按词法吞到配对 `)`：深度跟踪 ()[]{}，引号串/注释/
// heredoc 整体跳过，只拆顶层逗号；返回前两个顶层实参区间与消费终点（未闭合 → 无实参）。
func (cs *constScanner) defineArgs(paren int) ([][2]int, int) {
	src := cs.src
	n := len(src)
	if paren < 0 || paren >= n || src[paren] != '(' {
		return nil, max(paren, cs.i)
	}
	var segs [][2]int
	depth := 1
	lo := paren + 1
	add := func(hi int) {
		if len(segs) < 2 {
			segs = append(segs, [2]int{lo, hi})
		}
	}
	i := paren + 1
	for i < n {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '/' && i+1 < n && (src[i+1] == '/' || src[i+1] == '*'):
			i = constCommentEnd(src, i)
		case c == '#' && i+1 < n && src[i+1] != '[':
			i = constLineEnd(src, i)
		case c == '\'' || c == '"' || c == '`':
			i = constStringEnd(src, i, c)
		case c == '<' && i+2 < n && src[i+1] == '<' && src[i+2] == '<':
			e := constHeredocEnd(src, i)
			if e <= i {
				i++
				continue
			}
			i = e
		case c == '(' || c == '[' || c == '{':
			depth++
			i++
		case c == ')' || c == ']' || c == '}':
			depth--
			if depth == 0 {
				add(i)
				return segs, i + 1
			}
			i++
		case c == ',' && depth == 1:
			add(i)
			lo = i + 1
			i++
		default:
			i++
		}
	}
	return nil, n // 未闭合：整条作废（宁欠）
}

// constArgName 认领 define 第一参：必须**整段**是一个引号串且无插值（名字都定不了的
// `define("T$x", …)` 形整条弃）。
func constArgName(src []byte, seg [2]int) (string, bool) {
	a, b := constTrimSpace(src, seg[0], seg[1])
	if b <= a || (src[a] != '\'' && src[a] != '"') {
		return "", false
	}
	q := src[a]
	if constStringEnd(src, a, q) != b {
		return "", false // 串外还有别的（拼接/注释残留）＝名字不是纯字面量
	}
	lit, interp := constStringBody(src, a, b, q)
	if interp || lit == "" {
		return "", false
	}
	return lit, true
}

// —— 值表达式词法与分类 ——

// constTerm 是值表达式按顶层 `.` 拆出的一项：lit＝可拼接字面量段；opa＝不可静态求值
// 的原文（变量链/他常量/函数调用/数字/heredoc…），prefix 标记"前缀取值线索"。
type constTerm struct {
	kind   byte // 'l' | 'o'
	lit    string
	raw    string
	prefix bool
	interp bool // 仅 kind=='l'：来自含插值的 dstring（按运行期项处理）
}

// classifyConstValue 分析 define 第二参并定态；第二返回值＝是否收录（判据见
// ScanConstTables 注释：可还原的表名形状一律收，不可还原的只收 TABLE 名形）。
func classifyConstValue(src []byte, seg [2]int, name string) (ConstTable, bool) {
	a, b := constTrimSpace(src, seg[0], seg[1])
	value := ""
	if b > a {
		value = string(src[a:b])
	}
	e := ConstTable{State: ConstTableNotTable, Value: value}
	terms := constLexJoin(src, a, b)
	if len(terms) == 0 {
		return e, constNameLooksTable(name) // 空值形：值不是表名
	}
	opas, prefixOpas, interpOpas := 0, 0, 0
	for _, t := range terms {
		switch {
		case t.kind == 'l' && !t.interp:
		case t.kind == 'l':
			opas++
			interpOpas++
		default:
			opas++
			if t.prefix {
				prefixOpas++
			}
		}
	}
	join := func(prefixToken string) string {
		var sb strings.Builder
		for _, t := range terms {
			if t.kind == 'l' && !t.interp {
				sb.WriteString(t.lit)
			} else {
				sb.WriteString(prefixToken)
			}
		}
		return sb.String()
	}
	switch {
	case opas == 0:
		// 全字面量拼接：先还原整串，再验表名形状
		if body, ok := constUnquoteTable(join("")); ok {
			e.State = ConstTableLiteral
			e.Table = body
			return e, true
		}
		e.State = ConstTableNotTable
		return e, constNameLooksTable(name)
	case prefixOpas+interpOpas == opas && prefixOpas >= 1:
		// 拼接项 = 字面量 ∪ 前缀线索（插值 dstring 也占位）：占位还原。
		// 多个不同前缀项会产出多个占位符，constStripPlaceholder 的形状闸兜住不收。
		body, ok := constUnquoteTable(join(constPrefixPlaceholder))
		if !ok {
			e.State = ConstTableNotTable
			return e, constNameLooksTable(name)
		}
		if logical, ok2 := constStripPlaceholder(body); ok2 {
			e.State = ConstTablePrefixed
			e.Table = constPrefixPlaceholder + logical
			e.Logical = logical
			for _, t := range terms {
				if t.kind == 'o' && t.prefix {
					e.PrefixSrc = t.raw
					break
				}
			}
			return e, true
		}
		e.State = ConstTableRuntime
		return e, constNameLooksTable(name)
	default:
		// 有非前缀运行期项（$config->db->name、DB_NAME、函数调用、插值 dstring…）：
		// 值依赖运行期。但若不可求值项全是数字/布尔这类**静态标量**，则整条值
		// 静态可判、只是形状不是表名 → not_table（规则 3 的分野）。
		e.State = ConstTableRuntime
		allStatic := true
		for _, term := range terms {
			if term.kind == 'l' {
				if term.interp {
					allStatic = false
					break
				}
				continue
			}
			if !constStaticScalar(term.raw) {
				allStatic = false
				break
			}
		}
		if allStatic {
			e.State = ConstTableNotTable
		}
		return e, constNameLooksTable(name)
	}
}

// constLexJoin 把值表达式 [a,b) 按顶层 `.` 拆成拼接项（引号串/注释/heredoc/嵌套括号
// 整体吞）。`1.5` 的小数点、`.=` 不拆。拆出的项整段是纯串才算字面量项。
func constLexJoin(src []byte, a, b int) []constTerm {
	var out []constTerm
	if a < 0 || b <= a {
		return out
	}
	if b > len(src) {
		b = len(src)
	}
	depth := 0
	start := a
	add := func(from, to int) {
		lo, hi := constTrimSpace(src, from, to)
		if hi > lo {
			out = append(out, constValueTerm(src, lo, hi))
		}
	}
	for i := a; i < b; {
		c := src[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			i = constStringEnd(src, i, c)
		case c == '/' && i+1 < b && (src[i+1] == '/' || src[i+1] == '*'):
			i = constCommentEnd(src, i)
		case c == '#' && i+1 < b && src[i+1] != '[':
			i = constLineEnd(src, i)
		case c == '<' && i+2 < b && src[i+1] == '<' && src[i+2] == '<':
			e := constHeredocEnd(src, i)
			if e <= i {
				i++
				continue
			}
			i = e
		case c == '(' || c == '[' || c == '{':
			depth++
			i++
		case c == ')' || c == ']' || c == '}':
			if depth > 0 {
				depth--
			}
			i++
		case c == '.' && depth == 0:
			if i+1 < b && src[i+1] == '=' {
				i += 2 // `.=` 是畸形值形，留给项原文
				continue
			}
			if i > start && isDigitByte(src[i-1]) && i+1 < b && isDigitByte(src[i+1]) {
				i++ // 小数点：1.5
				continue
			}
			add(start, i)
			start = i + 1
			i++
		default:
			i++
		}
	}
	add(start, b)
	return out
}

// constValueTerm 分类单个拼接项：整段是一个 '…'/"…" 串 → 字面量项（dstring 查插值）；
// 其余（含反引号 shell-exec 串、`implode(...)` 组、`$a->b->c` 链）→ 运行期项。
func constValueTerm(src []byte, a, b int) constTerm {
	q := src[a]
	if (q == '\'' || q == '"') && constStringEnd(src, a, q) == b {
		lit, interp := constStringBody(src, a, b, q)
		return constTerm{kind: 'l', lit: lit, interp: interp}
	}
	raw := string(src[a:b])
	return constTerm{kind: 'o', raw: raw, prefix: q != '`' && constLooksPrefixExpr(raw)}
}

// constStringBody 取引号串内容原文（不去转义——表名不该带转义，带了交给形状闸）。
// dstring 含 `$`/`{` 标记插值。
func constStringBody(src []byte, open, end int, q byte) (string, bool) {
	if end <= open+1 {
		return "", false
	}
	body := string(src[open+1 : end-1])
	if q == '"' {
		return body, strings.ContainsAny(body, "${")
	}
	return body, false
}

// constUnquoteTable 剥外层反引号并验表名形状：x、`x`、db.x、{prefix}x 通过；
// 含空白/内嵌反引号/无字母/超两段限定的不通过。第二返回值是剥掉引号后的 body。
func constUnquoteTable(s string) (string, bool) {
	t := s
	if len(t) >= 2 && t[0] == '`' && t[len(t)-1] == '`' && !strings.Contains(t[1:len(t)-1], "`") {
		t = t[1 : len(t)-1]
	}
	if t == "" || strings.ContainsAny(t, " \t\n\r`") {
		return "", false
	}
	probe := strings.ReplaceAll(t, constPrefixPlaceholder, "p") // 占位符以合法字符替身过闸
	segs := strings.Split(probe, ".")
	if len(segs) > 2 {
		return "", false
	}
	alpha := false
	for _, seg := range segs {
		if seg == "" || !isIdentStart(seg[0]) {
			return "", false
		}
		for j := 0; j < len(seg); j++ {
			if !isIdentByte(seg[j]) {
				return "", false
			}
			if (seg[j] >= 'a' && seg[j] <= 'z') || (seg[j] >= 'A' && seg[j] <= 'Z') {
				alpha = true
			}
		}
	}
	if !alpha {
		return "", false
	}
	return t, true
}

// constStripPlaceholder 要求占位符**只在最前且仅一次**，返回去前缀逻辑名。
// 表前缀按定义在词首；占位在中间/出现多次（如 'a'.$p1.'b'.$p2）不作还原。
func constStripPlaceholder(body string) (string, bool) {
	if !strings.HasPrefix(body, constPrefixPlaceholder) {
		return "", false
	}
	rest := body[len(constPrefixPlaceholder):]
	if rest == "" || strings.Contains(rest, constPrefixPlaceholder) || strings.ContainsAny(rest, "{}") {
		return "", false
	}
	for _, seg := range strings.Split(rest, ".") {
		if seg == "" || !isIdentStart(seg[0]) {
			return "", false
		}
		for j := 0; j < len(seg); j++ {
			if !isIdentByte(seg[j]) {
				return "", false
			}
		}
	}
	return rest, true
}

// constLooksPrefixExpr 判一个运行期项是否是"表前缀取值"形状：尾词段等于 prefix
// （下划线/驼峰分词边界）——`$config->db->prefix`、`$prefix`、`DB_PREFIX`、
// `$tablePrefix`、`$GLOBALS['table_prefix']` 都算；`$dbprefix`、`$config->db->name`、
// `DB_NAME` 不算。
func constLooksPrefixExpr(s string) bool {
	if s == "" {
		return false
	}
	t := strings.TrimPrefix(s, "$")
	t = strings.TrimRight(t, "'\"]}") // $GLOBALS['table_prefix'] 的收尾符
	if i := strings.LastIndexAny(t, ">:[]\"'"); i >= 0 {
		t = t[i+1:] // 取最后一个属性/下标段的词
	}
	if t == "" {
		return false
	}
	seg := t[strings.LastIndexByte(t, '_')+1:] // 蛇形尾段
	if strings.EqualFold(seg, "prefix") {
		return true
	}
	// 驼峰尾（tablePrefix）：'P' 处才是词段边界；小写连写（dbprefix）不收
	return strings.HasSuffix(t, "Prefix")
}

// constStaticScalar 判一个不可求值项是否其实是**静态标量**（数字/true/false/null）：
// 它不需要运行期就有定论——"值不是表名"，不是"值依赖运行期"（规则 3 的分野）。
func constStaticScalar(raw string) bool {
	switch strings.ToLower(raw) {
	case "true", "false", "null":
		return true
	}
	if raw == "" {
		return false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !isDigitByte(c) && c != '.' && c != 'e' && c != 'E' && c != '+' && c != '-' {
			return false
		}
	}
	return true
}

// constNameLooksTable 常量名含 TABLE/TABLES 词段（my_TABLE_STORY、TABLE_STORY2 都算
// "像表名"）——它只是**不可还原项的收录门槛**；引用匹配永远是 ResolveTableRef 的
// 精确名比较，词边界语义（规则 6）由精确匹配保证。
func constNameLooksTable(name string) bool {
	for _, seg := range strings.Split(strings.ToUpper(name), "_") {
		if seg == "TABLE" || seg == "TABLES" {
			return true
		}
	}
	return false
}

// —— 下标版小词法件（本文件私有，不与 table_sites.go / col_sites.go 争名）——

func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }

func constTrimSpace(src []byte, lo, hi int) (int, int) {
	for lo < hi && (src[lo] == ' ' || src[lo] == '\t' || src[lo] == '\n' || src[lo] == '\r') {
		lo++
	}
	for hi > lo && (src[hi-1] == ' ' || src[hi-1] == '\t' || src[hi-1] == '\n' || src[hi-1] == '\r') {
		hi--
	}
	return lo, hi
}

func constLineEnd(src []byte, from int) int {
	for i := from; i < len(src); i++ {
		if src[i] == '\n' {
			return i
		}
	}
	return len(src)
}

func constCommentEnd(src []byte, i int) int {
	if i+1 >= len(src) || src[i] != '/' {
		return i + 1
	}
	switch src[i+1] {
	case '/':
		return constLineEnd(src, i)
	case '*':
		for j := i + 2; j+1 < len(src); j++ {
			if src[j] == '*' && src[j+1] == '/' {
				return j + 2
			}
		}
		return len(src)
	}
	return i + 1
}

func constStringEnd(src []byte, i int, q byte) int {
	n := len(src)
	j := i + 1
	for j < n {
		c := src[j]
		if c == '\\' {
			j += 2
			continue
		}
		if c == q {
			return j + 1
		}
		j++
	}
	return n
}

// constHeredocEnd 返回 heredoc/nowdoc 闭合标签行末（越过后交给上层）；识别失败返回 -1。
func constHeredocEnd(src []byte, i int) int {
	n := len(src)
	j := i + 3
	for j < n && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	var quote byte
	if j < n && (src[j] == '\'' || src[j] == '"') {
		quote = src[j]
		j++
	}
	s := j
	for j < n && (isIdentByte(src[j]) || src[j] == '\\') {
		j++
	}
	id := string(src[s:j])
	if id == "" {
		return -1
	}
	if quote != 0 {
		if j >= n || src[j] != quote {
			return -1
		}
		j++
	}
	for j < n && src[j] != '\n' {
		j++
	}
	if j >= n {
		return -1
	}
	k := j + 1
	for k < n {
		ls := k
		for k < n && src[k] != '\n' {
			k++
		}
		trimmed := strings.TrimLeft(string(src[ls:k]), " \t")
		if strings.HasPrefix(trimmed, id) && !isIdentByte(firstOr(trimmed[len(id):], 0)) {
			return k // 含闭合标签及其后 `;` 的整行之后（分号归属交回语法层）
		}
		if k < n {
			k++
		}
	}
	return n
}
