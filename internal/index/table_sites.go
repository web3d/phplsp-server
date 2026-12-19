package index

import (
	"strings"

	"github.com/web3d/phplsp-server/internal/parser"
)

// TableSite 是索引期收集的一个"静态落表位点"原始事实（docs/spec-table-usage-sites.md §1.5）。
// 只存字面量与位置，不做驼峰还原/宿主类回溯（"索引存事实，查询算闭包"）。
// Line 是 **1 基**（$/phpls/* 出口口径），扫描器随行计数直接落定，
// 使 warm 载入后不重开源码也能出全量位点。
type TableSite struct {
	Line int    // 1 基
	Kind string // factory | table | sql
	Func string // factory 时 M/D；其余 ""
	Name string // 字面量原文（未归一；sql 位点为表名 token，反引号已剥）
	Host string // 所在类限定名；类外代码为 ""
}

// sqlStopWords：表名 token 位置上的 SQL 关键字/保留字——`from order by`、`into outfile`
// 这类形状里关键字误当表名，靠词法闸门挡不住，必须点名。
var sqlStopWords = map[string]bool{
	"where": true, "order": true, "group": true, "by": true, "having": true,
	"limit": true, "offset": true, "set": true, "values": true, "value": true,
	"on": true, "using": true, "as": true, "and": true, "or": true, "not": true,
	"in": true, "is": true, "null": true, "like": true, "between": true,
	"exists": true, "case": true, "when": true, "then": true, "else": true,
	"end": true, "desc": true, "asc": true, "distinct": true, "into": true,
	"from": true, "join": true, "inner": true, "left": true, "right": true,
	"cross": true, "outer": true, "straight_join": true, "force": true,
	"ignore": true, "use": true, "key": true, "keys": true, "index": true,
	"table": true, "alter": true, "create": true, "drop": true, "truncate": true,
	"delete": true, "insert": true, "update": true, "replace": true, "select": true,
	"if": true, "unsigned": true, "outfile": true, "dumpfile": true,
	"primary": true, "unique": true, "default": true, "auto_increment": true,
	"charset": true, "engine": true, "comment": true, "column": true, "add": true,
	"all": true, "union": true, "duplicate": true, "interval": true,
}

// scanTableSites 对文件源码做一次 O(len) 单遍状态机扫描（spec §1.1–§1.4）。
// 必须走状态机的原因见切片 8 的 naiveTableScan 教训：注释行、`?>` 后的内联 HTML、
// docblock 散文都不是位点。字符串状态（sstring/dstring/heredoc/nowdoc）与 PHP
// 行/块注释统一在此识别；SQL 表位只在**字面量内容**里匹配；
// factory/table 参数只认**单引号**字面量（双引号可含插值，静态不等于表名）。
func scanTableSites(src []byte, f *parser.File) []TableSite {
	sc := &siteScanner{src: src}
	for _, d := range f.Decls {
		if isTypeKind(d.Kind) {
			sc.ranges = append(sc.ranges, typeRange{lo: d.StartByte, hi: d.EndByte, qual: qualify(f.Namespace, d.Name)})
		}
	}
	sc.run()
	return sc.sites
}

type typeRange struct {
	lo, hi int
	qual   string
}

type siteScanner struct {
	src    []byte
	i      int
	line   int
	sites  []TableSite
	ranges []typeRange
}

func (sc *siteScanner) run() {
	n := len(sc.src)
	sc.line = 1 // 不变式：游标停在第 sc.line 行上；advanceOne/advanceTo 吞过 '\n' 才 +1
	// 文件头若是纯 HTML（`<?php` 之前），先跳过。
	for sc.i < n {
		if sc.src[sc.i] == '<' && sc.i+1 < n && sc.src[sc.i+1] == '?' {
			if sc.enterTag() {
				break
			}
		}
		sc.advanceOne()
	}
	for sc.i < n {
		c := sc.src[sc.i]
		switch {
		case c == '\n':
			// advanceOne 统一计数
			sc.advanceOne()
		case c == '<' && sc.i+1 < n && sc.src[sc.i+1] == '?':
			// 已在 PHP 态再遇 `<?` 是畸形/内嵌；照规则 `?>` 才会出态，这里跳过两字节
			sc.advanceTo(sc.i + 2)
		case c == '?' && sc.i+1 < n && sc.src[sc.i+1] == '>':
			sc.advanceTo(sc.i + 2)
			sc.skipHTML()
		case c == '/' && sc.i+1 < n && sc.src[sc.i+1] == '/':
			sc.skipLineComment()
		case c == '/' && sc.i+1 < n && sc.src[sc.i+1] == '*':
			sc.skipBlockComment()
		case c == '#' && sc.i+1 < n && sc.src[sc.i+1] != '[':
			// PHP 8 属性 `#[` 不是注释
			sc.skipLineComment()
		case c == '\'' || c == '"':
			sc.scanQuoted(c)
		case c == '<' && sc.i+2 < n && sc.src[sc.i+1] == '<' && sc.src[sc.i+2] == '<':
			if !sc.scanHeredoc() {
				sc.advanceOne()
			}
		default:
			sc.advanceOne()
		}
	}
}

func (sc *siteScanner) advanceOne() {
	if sc.src[sc.i] == '\n' {
		sc.line++
	}
	sc.i++
}

func (sc *siteScanner) advanceTo(pos int) {
	if pos > len(sc.src) {
		pos = len(sc.src)
	}
	for p := sc.i; p < pos; p++ {
		if sc.src[p] == '\n' {
			sc.line++
		}
	}
	sc.i = pos
}

// enterTag 在 `<?` 处进入 PHP 模式；XML 声明返回 false。
func (sc *siteScanner) enterTag() bool {
	n := len(sc.src)
	rest := strings.ToLower(string(sc.src[sc.i:min(sc.i+5, n)]))
	switch {
	case strings.HasPrefix(rest, "<?php"):
		sc.advanceTo(sc.i + 5)
		return true
	case sc.i+2 < n && sc.src[sc.i+2] == '=':
		sc.advanceTo(sc.i + 2)
		return true
	case strings.HasPrefix(rest, "<?xml"):
		return false
	default:
		sc.advanceTo(sc.i + 2) // 短标签
		return true
	}
}

// skipHTML：`?>` 之后到下一个 `<?` 之前是内联 HTML/JS，整段不参与匹配，
// 也不让裸引号污染字符串状态（tabsites.php 尾部的 <script> 靶）。
func (sc *siteScanner) skipHTML() {
	n := len(sc.src)
	for sc.i < n {
		if sc.src[sc.i] == '<' && sc.i+1 < n && sc.src[sc.i+1] == '?' {
			if sc.enterTag() {
				return
			}
		}
		sc.advanceOne()
	}
}

func (sc *siteScanner) skipLineComment() {
	n := len(sc.src)
	for sc.i < n && sc.src[sc.i] != '\n' {
		sc.i++
	}
}

func (sc *siteScanner) skipBlockComment() {
	sc.advanceTo(sc.i + 2)
	n := len(sc.src)
	for sc.i < n {
		if sc.src[sc.i] == '*' && sc.i+1 < n && sc.src[sc.i+1] == '/' {
			sc.advanceTo(sc.i + 2)
			return
		}
		sc.advanceOne()
	}
}

// scanQuoted 吞一个 sstring/dstring：记录起始行 → 取内容 →
// 先做 factory/table 首参认领（仅单引号），再做 SQL 内容匹配。
func (sc *siteScanner) scanQuoted(q byte) {
	open := sc.i
	openLine := sc.line
	close := sc.consumeString(q)
	content := sc.src[open+1 : close]
	if q == '\'' && close < len(sc.src) {
		if kind, fn, ok := sc.argBacklink(open); ok {
			v := strings.TrimSpace(string(content))
			// M('t','pfx') 二参前缀形不建模；join 的第二、三参（类型/条件）是签名常态，不受这条闸。
			if kind == "factory" && sc.multiArg(close) {
				ok = false
			}
			// join 的条件形（'on a=b'）与连接类型前导形（'right join t on 1'）首段是结构词不是表名。
			if ok && kind == "join" && !strings.HasPrefix(v, "`") && sqlStopWords[strings.ToLower(TableFirstSegment(v))] {
				ok = false
			}
			if ok && v != "" {
				if kind == "join" {
					kind = "table" // 存储面统一 kind=table（->table 同族），Func 保持空
				}
				sc.add(kind, fn, v, openLine, open)
			}
		}
	}
	sc.matchSQL(content, openLine, open)
}

// consumeString 从开引号吞到闭引号（含转义），返回闭引号下标（未闭合返回 n）。
// dstring 仅 `\"` 转义引号；sstring 仅 `\'`/`\\`。
func (sc *siteScanner) consumeString(q byte) int {
	sc.i++
	n := len(sc.src)
	for sc.i < n {
		c := sc.src[sc.i]
		if c == '\\' {
			sc.advanceTo(sc.i + 2)
			continue
		}
		if c == q {
			sc.advanceTo(sc.i + 1)
			return sc.i - 1
		}
		sc.advanceOne()
	}
	return n
}

// multiArg：闭引号后首个非空白是 `,` ⇒ `M('t','pfx')` 二参前缀形（legacy-cms 实测 0 例），
// 本片不建模，位点作废（spec §1.2、§7.1）。
func (sc *siteScanner) multiArg(close int) bool {
	j := close + 1
	for j < len(sc.src) && (sc.src[j] == ' ' || sc.src[j] == '\t' || sc.src[j] == '\n' || sc.src[j] == '\r') {
		j++
	}
	return j < len(sc.src) && sc.src[j] == ','
}

// argBacklink 从开引号向左认 `M(`/`D(`/`->table(`/`->join(`（spec §1.2/§1.3）：
// 函数名不得是方法调用（前邻 `->`/`::`）、不得嵌在标识符/变量/全限定前缀里；
// table/join 两词必须挂 `->`（全局函数表名 API 不存在）。
func (sc *siteScanner) argBacklink(quoteOff int) (kind, fn string, ok bool) {
	j := prevNonSpace(sc.src, quoteOff-1)
	if j < 0 || sc.src[j] != '(' {
		return "", "", false
	}
	ws := prevWordStart(sc.src, j-1)
	word := string(sc.src[ws:j])
	switch word {
	case "M", "D":
		if ws > 0 {
			p := ws - 1
			if isIdentByte(sc.src[p]) || sc.src[p] == '$' || sc.src[p] == '\\' {
				return "", "", false
			}
			if p >= 1 && (sc.src[p] == '>' && sc.src[p-1] == '-' || sc.src[p] == ':' && sc.src[p-1] == ':') {
				return "", "", false
			}
		}
		return "factory", word, true
	case "table", "join":
		p := prevNonSpace(sc.src, ws-1)
		if p < 1 || sc.src[p] != '>' || sc.src[p-1] != '-' {
			return "", "", false
		}
		return word, "", true
	}
	return "", "", false
}

// scanHeredoc：<<<[']IDENT['] 到 trim 后以 IDENT 起头的结束行（PHP 7.3 允许缩进标签；
// 结束词后只允许空白与收尾符，防止 IDENT 前缀误闭合）。内容整体进 SQL 匹配。
func (sc *siteScanner) scanHeredoc() bool {
	n := len(sc.src)
	j := sc.i + 3
	for j < n && (sc.src[j] == ' ' || sc.src[j] == '\t') {
		j++
	}
	var quote byte
	if j < n && (sc.src[j] == '\'' || sc.src[j] == '"') {
		quote = sc.src[j]
		j++
	}
	s := j
	for j < n && (isIdentByte(sc.src[j]) || sc.src[j] == '\\') {
		j++
	}
	id := string(sc.src[s:j])
	if id == "" {
		return false
	}
	if quote != 0 {
		if j >= n || sc.src[j] != quote {
			return false
		}
		j++
	}
	for j < n && sc.src[j] != '\n' {
		j++
	}
	if j >= n {
		return false
	}
	contentStart := j + 1
	contentBaseLine := sc.line + 1 // `<<<` 行之后第一行
	k := contentStart
	for k < n {
		ls := k
		for k < n && sc.src[k] != '\n' {
			k++
		}
		trimmed := strings.TrimLeft(string(sc.src[ls:k]), " \t")
		if strings.HasPrefix(trimmed, id) && !isIdentByte(firstOr(trimmed[len(id):], 0)) {
			sc.matchSQL(sc.src[contentStart:ls], contentBaseLine, contentStart)
			sc.advanceTo(ls)
			return true
		}
		if k < n {
			k++ // 换行符；行号统一由后面的 advanceTo 记
		}
	}
	// 未闭合：内容吞到 EOF
	sc.matchSQL(sc.src[contentStart:n], contentBaseLine, contentStart)
	sc.advanceTo(n)
	return true
}

func firstOr(s string, def byte) byte {
	if s == "" {
		return def
	}
	return s[0]
}

// matchSQL：字面量内容里的表位匹配（spec §1.4）。
// 每行先按 MySQL 语义截掉 `#` 与 `-- `（后随空白/行尾）注释，再找
// from|join|into|update|alter table 关键字后的表名 token；
// 反引号形无条件收，裸形要求同串含语句关键字（select|insert|update|delete|replace）
// 且 update 裸形须接 set；同字面量同表（小写）去重，别名/AS 不二次捕获。
func (sc *siteScanner) matchSQL(content []byte, baseLine, baseOff int) {
	seen := map[string]bool{}
	line := baseLine
	for _, ln := range splitKeepNewlines(content) {
		sc.matchSQLLine(stripSQLComments(ln), line, seen, baseOff)
		line += strings.Count(string(ln), "\n")
	}
}

func (sc *siteScanner) matchSQLLine(s []byte, line int, seen map[string]bool, baseOff int) {
	n := len(s)
	lower := strings.ToLower(string(s))
	hasStmtKw := containsWordAny(lower, "select", "insert", "update", "delete", "replace")
	for p := 0; p < n; {
		kw, kwEnd := nextKeyword(lower, p)
		if kw == "" {
			return
		}
		j := kwEnd
		for j < n && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		name, consume := "", kwEnd
		if j < n && s[j] == '`' {
			e := indexByteFrom(s, '`', j+1)
			if e < 0 {
				p = j + 1
				continue
			}
			// 反引号形不做保留字闸：MySQL 引用即标识符（legacy-cms 实测 `from \`order\`` 是金标
			// 位点主体形状），保留字表只闸裸形（§1.4）。
			if cand := string(s[j+1 : e]); isBacktickIdent(cand) {
				name = cand
			}
			consume = e + 1
		} else if j < n && isIdentStart(s[j]) {
			e := j
			for e < n && isIdentByte(s[e]) {
				e++
			}
			if hasStmtKw && isTableName(string(s[j:e])) && !(kw == "update" && !followsWord(s, e, "set")) {
				name = string(s[j:e])
			}
			consume = e
		}
		if name != "" {
			key := strings.ToLower(name)
			if !seen[key] {
				seen[key] = true
				sc.add("sql", "", name, line, baseOff)
			}
		}
		if consume <= kwEnd {
			consume = kwEnd + 1
		}
		p = consume
	}
}

// nextKeyword：词边界敏感的 from/join/into/update/alter-table 最左命中。
func nextKeyword(lower string, p int) (string, int) {
	best, bestIdx, bestEnd := "", 0, 0
	for _, kw := range [...]string{"from", "join", "into", "update", "alter table"} {
		idx := indexOfWord(lower, kw, p)
		if idx >= 0 && (best == "" || idx < bestIdx) {
			best, bestIdx, bestEnd = kw, idx, idx+len(kw)
		}
	}
	if best == "" {
		return "", 0
	}
	return best, bestEnd
}

func (sc *siteScanner) add(kind, fn, name string, line, off int) {
	if line < 1 {
		line = 1
	}
	host := ""
	if off >= 0 {
		host = sc.hostAt(off)
	} else {
		host = sc.hostAt(sc.i)
	}
	sc.sites = append(sc.sites, TableSite{Line: line, Kind: kind, Func: fn, Name: name, Host: host})
}

func (sc *siteScanner) hostAt(off int) string {
	for _, r := range sc.ranges {
		if off >= r.lo && off < r.hi {
			return r.qual
		}
	}
	return ""
}

// —— 小工具 ——

func prevNonSpace(src []byte, i int) int {
	for i >= 0 {
		if src[i] != ' ' && src[i] != '\t' && src[i] != '\n' && src[i] != '\r' {
			return i
		}
		i--
	}
	return -1
}

func prevWordStart(src []byte, i int) int {
	for i >= 0 && isIdentByte(src[i]) {
		i--
	}
	return i + 1
}

func isIdentByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isTableName(s string) bool {
	if s == "" || sqlStopWords[strings.ToLower(s)] {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isIdentByte(s[i]) && s[i] != '.' {
			return false
		}
	}
	return true
}

// isBacktickIdent：反引号内只要求合法标识符字符——引用形已被 §1.4 的表位关键字
// 闸门约束在 from/join/into/update/alter-table 之后，保留字（order/group…）引用即表名。
// 含 `.`/空格的引内段整段弃（`db`.`tbl` 限定形登记 §7 已知漏）。
func isBacktickIdent(s string) bool {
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

// TableFirstSegment：`->table('x')`/`->join('`t` a ON …')` 的原文首段取表名，别名/条件丢弃。
// 反引号起头取引内段；否则取到首个空白/反引号。查询层（lsp/table_sites.go）共用，
// 故导出——索引期只存原文，段切只在消费侧做一次。
func TableFirstSegment(s string) string {
	s = strings.TrimLeft(s, " \t")
	if strings.HasPrefix(s, "`") {
		if e := strings.IndexByte(s[1:], '`'); e >= 0 {
			return s[:e+2]
		}
		return s
	}
	if i := strings.IndexAny(s, " \t`"); i >= 0 {
		return s[:i]
	}
	return s
}

func indexByteFrom(b []byte, c byte, from int) int {
	for i := from; i < len(b); i++ {
		if b[i] == c {
			return i
		}
	}
	return -1
}

// indexOfWord：lower 中 [p:] 起、带标识符边界的 word 首次命中下标。
// `alter table` 视为整体；`delete from x` 的 from 正常命中（delete 不是 from 的边界词）。
func indexOfWord(lower, word string, p int) int {
	for {
		i := strings.Index(lower[p:], word)
		if i < 0 {
			return -1
		}
		i += p
		e := i + len(word)
		okL := i == 0 || !isIdentByte(lower[i-1])
		okR := e >= len(lower) || !isIdentByte(lower[e])
		if okL && okR {
			return i
		}
		p = i + 1
		if p >= len(lower) {
			return -1
		}
	}
}

func containsWordAny(lower string, words ...string) bool {
	for _, w := range words {
		if indexOfWord(lower, w, 0) >= 0 {
			return true
		}
	}
	return false
}

func followsWord(s []byte, from int, word string) bool {
	i := from
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i+len(word) > len(s) {
		return false
	}
	return strings.EqualFold(string(s[i:i+len(word)]), word)
}

func splitKeepNewlines(b []byte) [][]byte {
	var out [][]byte
	for len(b) > 0 {
		i := indexByteFrom(b, '\n', 0)
		if i < 0 {
			return append(out, b)
		}
		out = append(out, b[:i+1])
		b = b[i+1:]
	}
	return out
}

// stripSQLComments：MySQL 行注释——`#` 到行尾；`--` 仅当后随空白或行尾。
// 截断以空格回填，保持字节偏移单调。`//` 在 MySQL 里**不是**注释，不截断
// （与 T6 金标的排除口径存在已知差异，spec §7.4 登记）。
func stripSQLComments(ln []byte) []byte {
	out := append([]byte(nil), ln...)
	for i := 0; i < len(out); i++ {
		if out[i] == '#' {
			for j := i; j < len(out); j++ {
				if out[j] == '\n' {
					break
				}
				out[j] = ' '
			}
			return out
		}
		if out[i] == '-' && i+1 < len(out) && out[i+1] == '-' {
			if i+2 >= len(out) || out[i+2] == ' ' || out[i+2] == '\t' || out[i+2] == '\n' {
				for j := i; j < len(out); j++ {
					if out[j] == '\n' {
						break
					}
					out[j] = ' '
				}
				return out
			}
		}
	}
	return out
}
