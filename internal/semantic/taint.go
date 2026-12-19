package semantic

import "strings"

// TaintHit 是一次"列名进袋"的证据。行号一律 1 基。
type TaintHit struct {
	Var        string // 变量名，不含 $
	InjectLine int    // 列名被塞进该变量的那一行
	ConsumeVar bool   // 预留 false 语义，见 FindColumnTaint
	Via        string // "direct" | "array_merge"
}

// taintViaDirect / taintViaMerge 是 TaintHit.Via 的两个取值。
const (
	taintViaDirect = "direct"
	taintViaMerge  = "array_merge"
)

// taintStmtMaxLines 是 StmtSpan 的语句跨度上限（金标 completenessAudit 同口径，实测最大跨度 14）。
const taintStmtMaxLines = 15

// taintMaxAliasDepth 是同函数别名回溯的最大跳数（口径：只一跳，不建别名图）。
const taintMaxAliasDepth = 1

// FindColumnTaint 在 [fnStartLine, fnEndLine]（1 基，含端点）这段方法体内回溯：
// 名为 varName（不含 $）的变量，是否在 consumeLine 之前被塞入列名 col。
// src 是整个文件的原始字节（可能含 CRLF，必须容忍）。
//
// 认账的形态（进袋行严格早于 consumeLine）：
//  1. `$where['status'] = …` / `$where["status"] = …`                    → Via direct
//  2. `$where = ['status' => …]` / `$where = array("status" => …)`       → Via direct
//  3. `$where = array_merge($where, ['status' => …])`（两种参数序皆可）  → Via array_merge
//  4. 同函数内**单跳别名**：`$tempWhere = $where;` 之后对 `$where` 的进袋、
//     `$tempWhere = array_merge($where, $more)`（列名在 `$where` 里，本行无字面量，
//     金标 Order.php:769←:764←:684 即此形态）、以及反向 `$a = $varName;` 之后对 `$a`
//     的进袋。报告行取"列名随拷贝进入 varName 的那一行"，Via 取拷贝手段。
//     只回溯一跳，不做多跳或跨语句别名图。
//
// 列名比较**大小写不敏感**（PHP 数组键按业务口径处理），但**不做**驼峰/下划线归一；
// 变量名按 PHP 语义区分大小写（这里用整词匹配，不做 fold）。
//
// ConsumeVar 目前恒为 true，语义是"命中的变量就是 consumeLine 上被消费的那个变量"；
// false 预留给"证据来自别的变量/别的句柄"的后续形态，本函数不会返回 false。
//
// precision 优先，判定不了的一律不报：跨调用返回值（`$where = $m->build(['status'=>1])`）、
// 动态键（`$where[$k] = $v`）、未加引号的裸键（`[status => 1]`）、多跳别名、
// heredoc/nowdoc 正文、以及注释与字符串内部的伪键位（`'状态 status'`）都不算。
func FindColumnTaint(src []byte, fnStartLine, fnEndLine, consumeLine int, varName, col string) (TaintHit, bool) {
	varName = strings.TrimPrefix(varName, "$")
	if varName == "" || col == "" || strings.ContainsAny(col, "\"'\\[]=>") {
		return TaintHit{}, false
	}
	if fnStartLine < 1 {
		fnStartLine = 1
	}
	if fnEndLine < fnStartLine {
		return TaintHit{}, false
	}
	if consumeLine < fnStartLine || consumeLine > fnEndLine {
		return TaintHit{}, false // 落点不在给定区间内：区间不可信，不判
	}
	hi := consumeLine - 1 // 进袋必须严格早于消费行
	if hi < fnStartLine {
		return TaintHit{}, false
	}
	reg := newTaintRegion(taintScanLines(src), fnStartLine, hi)
	if reg == nil || len(reg.text) == 0 {
		return TaintHit{}, false
	}
	hit, ok := reg.varTaint(varName, col, hi, 0)
	if !ok {
		return TaintHit{}, false
	}
	hit.Var = varName // 金标 form 取的是"被消费的变量名"
	hit.ConsumeVar = true
	return hit, true
}

// StmtSpan 返回包含 line 的"语句块"起止行（1 基）：从上一条以 ';' 或 '{' 或 '}' 结尾的非空行之后开始，
// 到本行或后续以 ';' 结尾的行为止；**遇到 function / public function 声明行强制断句**，上限 15 行。
// 这是金标 stmt 字段的复算口径（gold-alpha.json completenessAudit 同法，实测最大跨度 14）。
//
// 两条实测校正（不这么做就对不上金标 87/87）：
//   - 行尾字符取"代码视图"（注释内容抹成空格），但**整行都是注释**时退回原文：
//     金标把 `// …;`、`// }` 这类注释行也算作断句点；
//   - 只由花括号构成的行（`}`、`}}`）不作为上界断句点：金标的语句起点会跨过连续闭括号
//     （OrderController.php:516 的起点是 512 而非 514）。
func StmtSpan(src []byte, line int) (start, end int) {
	if len(src) == 0 {
		return 0, 0
	}
	tls := taintScanLines(src)
	if line < 1 {
		line = 1
	}
	if line > len(tls) {
		line = len(tls)
	}
	// 起点：向上找上一条断句行，断句行之后的第一行即语句起点
	start = 1
	for i := line; i > 1; i-- {
		prev := tls[i-2]
		t := prev.stmtText()
		if t == "" {
			continue
		}
		if taintHasFuncDecl(t) {
			start = i
			break
		}
		switch t[len(t)-1] {
		case ';', '{':
			start = i
		case '}':
			if !taintBraceOnly(prev.stripped()) {
				start = i
			}
		}
		if start == i {
			break
		}
	}
	// 起点整行是注释时，金标从注释块之后起算
	for start < line && taintCommentOnly(tls[start-1].raw) {
		start++
	}
	if line-start+1 > taintStmtMaxLines {
		start = line - taintStmtMaxLines + 1
	}
	// 终点：本行或后续以 ';' 结尾的行；遇 function 声明强制断句
	end = line
	for end < len(tls) {
		t := tls[end-1].stmtText()
		if t == "" {
			end++
			continue
		}
		if end > line && taintHasFuncDecl(t) {
			end--
			break
		}
		if t[len(t)-1] == ';' {
			break
		}
		end++
	}
	if end < line {
		end = line
	}
	if end-start+1 > taintStmtMaxLines {
		end = start + taintStmtMaxLines - 1
		if end < line {
			end = line
		}
	}
	return start, end
}

// taintLine 是一行的三种视图：raw 原文（已去 \r）、code 代码视图（注释抹成空格）、
// mask 与 code 等长（'1'=可执行代码位，'0'=字符串内容 / heredoc 正文 / 注释）。
// 字符串内容保留在 code 里，因为列名键位本身就是字符串字面量；靠 mask 区分"真键位"与"串里的伪键位"。
type taintLine struct {
	raw  string
	code string
	mask string
}

// stripped 返回代码视图裁掉首尾空白的结果。
func (l taintLine) stripped() string { return strings.TrimSpace(l.code) }

// stmtText 返回断句判定用的行文本：代码视图为空（空行或整行注释）时退回原文。
func (l taintLine) stmtText() string {
	if t := strings.TrimSpace(l.code); t != "" {
		return t
	}
	return strings.TrimSpace(l.raw)
}

// taintSplitLines 按行切分，容忍 CRLF 与单 CR 行尾。
func taintSplitLines(src []byte) []string {
	s := string(src)
	if strings.IndexByte(s, '\r') >= 0 {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}
	return strings.Split(s, "\n")
}

// taintScanState 是跨行的注释 / 字符串 / heredoc 状态。
type taintScanState struct {
	block   bool   // 处于 /* */ 块注释内
	quote   byte   // 处于 ' " ` 字符串内（0 表示不在）
	heredoc string // 处于 heredoc/nowdoc 正文（空表示不在）
}

// taintScanLines 把整个文件切成带代码视图与掩码的行。
func taintScanLines(src []byte) []taintLine {
	raws := taintSplitLines(src)
	out := make([]taintLine, 0, len(raws))
	st := &taintScanState{}
	for _, raw := range raws {
		code, mask := taintScanLine(raw, st)
		out = append(out, taintLine{raw: raw, code: code, mask: mask})
	}
	return out
}

// taintScanLine 处理单行，就地把跨行状态推进 st。
func taintScanLine(ln string, st *taintScanState) (string, string) {
	n := len(ln)
	code := make([]byte, n)
	mask := make([]byte, n)
	for i := 0; i < n; i++ {
		code[i], mask[i] = ' ', '0'
	}
	if st.heredoc != "" {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, st.heredoc) && taintTailIsEnd(t[len(st.heredoc):]) {
			st.heredoc = ""
		}
		return string(code), string(mask) // heredoc 正文整体视为不可判定
	}
	i := 0
	if st.block {
		for i < n {
			if ln[i] == '*' && i+1 < n && ln[i+1] == '/' {
				st.block = false
				i += 2
				break
			}
			i++
		}
		if st.block {
			return string(code), string(mask)
		}
	}
	if st.quote != 0 { // 承接上一行未闭合的字符串
		i = taintScanQuoted(ln, code, mask, 0, &st.quote)
		if st.quote != 0 {
			return string(code), string(mask)
		}
		mask[i] = '1'
		i++
	}
	for i < n {
		c := ln[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			code[i], mask[i] = c, '1'
			q := c
			i = taintScanQuoted(ln, code, mask, i+1, &q)
			if q == 0 {
				i++ // 跳过闭合引号（taintScanQuoted 停在引号处）
			}
			st.quote = q
		case c == '/' && i+1 < n && ln[i+1] == '/':
			i = n // 行注释整段抹掉
		case c == '/' && i+1 < n && ln[i+1] == '*':
			// 块注释：本行内闭合就继续扫，未闭合则把状态带到下一行（注释内容整段抹掉）
			i += 2
			closed := false
			for i < n {
				if ln[i] == '*' && i+1 < n && ln[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				st.block = true
				return string(code), string(mask)
			}
		case c == '#' && !(i+1 < n && ln[i+1] == '['):
			i = n // `#` 行注释；`#[` 是 PHP 8 属性组，不是注释
		case c == '<' && i+2 < n && ln[i+1] == '<' && ln[i+2] == '<':
			label, next := taintHeredocLabel(ln, i+3)
			if label == "" {
				code[i], mask[i] = c, '1'
				i++
				break
			}
			for k := i; k < next && k < n; k++ { // `<<<EOT` 本身留在代码视图里
				code[k] = ln[k]
				if ln[k] != ' ' && ln[k] != '\t' {
					mask[k] = '1'
				}
			}
			st.heredoc = label
			i = next
		default:
			code[i], mask[i] = c, '1'
			i++
		}
	}
	return string(code), string(mask)
}

// taintScanQuoted 从 from 起扫描字符串内容，字符照抄进 code 但掩码为 '0'；
// 停在闭合引号处（*q 置 0）或行尾（*q 保留）。返回停下的下标。
func taintScanQuoted(ln string, code, mask []byte, from int, q *byte) int {
	quote := *q
	i := from
	for i < len(ln) {
		c := ln[i]
		if c == '\\' {
			code[i] = c
			i++
			if i < len(ln) {
				code[i] = ln[i]
				i++
			}
			continue
		}
		if c == quote {
			code[i] = c
			mask[i] = '1'
			*q = 0
			return i
		}
		code[i] = c
		i++
	}
	return i
}

// taintHeredocLabel 解析 `<<<EOT` / `<<<'EOT'` / `<<<"EOT"`，返回标签与消费到的下标；非法返回空标签。
func taintHeredocLabel(s string, i int) (string, int) {
	n := len(s)
	for i < n && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	q := byte(0)
	if i < n && (s[i] == '\'' || s[i] == '"') {
		q = s[i]
		i++
	}
	st := i
	for i < n && taintIdentByte(s[i]) {
		i++
	}
	if i == st {
		return "", st
	}
	label := s[st:i]
	if q != 0 {
		if i >= n || s[i] != q {
			return "", st
		}
		i++
	}
	return label, i
}

// taintTailIsEnd 判断 heredoc 结束标签之后的残余是否只是空白加 `;`。
func taintTailIsEnd(tail string) bool {
	for i := 0; i < len(tail); i++ {
		if c := tail[i]; c != ' ' && c != '\t' && c != ';' {
			return false
		}
	}
	return true
}

// taintCommentOnly 判断整行是否只有注释（含 docblock 的 `*` 续行）。
func taintCommentOnly(raw string) bool {
	t := strings.TrimSpace(raw)
	if t == "" {
		return false
	}
	return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") ||
		strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "*/")
}

// taintBraceOnly 判断文本是否只由花括号构成。
func taintBraceOnly(t string) bool {
	if t == "" {
		return false
	}
	for i := 0; i < len(t); i++ {
		if t[i] != '{' && t[i] != '}' {
			return false
		}
	}
	return true
}

// taintHasFuncDecl 判断文本里是否有 `function 名字(` 或匿名 `function (` 声明。
func taintHasFuncDecl(s string) bool {
	lower := strings.ToLower(s)
	for i := 0; i+8 <= len(lower); {
		j := strings.Index(lower[i:], "function")
		if j < 0 {
			return false
		}
		k := i + j
		end := k + 8
		if (k == 0 || !taintIdentByte(s[k-1])) && end < len(s) {
			p := end
			for p < len(s) && (s[p] == ' ' || s[p] == '\t' || s[p] == '&') {
				p++
			}
			for p < len(s) && taintIdentByte(s[p]) {
				p++
			}
			if p < len(s) && s[p] == '(' {
				return true
			}
		}
		i = end
	}
	return false
}

func taintIdentByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

// taintRegion 是方法体 [lo,hi] 拼出的可匹配文本，带偏移→行号映射。
type taintRegion struct {
	lo     int // 首行的文件行号（1 基）
	text   string
	mask   string
	lineAt []int // lineAt[k] 是区域内第 k 行的起始偏移
}

func newTaintRegion(tls []taintLine, lo, hi int) *taintRegion {
	if lo < 1 || lo > len(tls) || hi < lo {
		return nil
	}
	if hi > len(tls) {
		hi = len(tls)
	}
	r := &taintRegion{lo: lo}
	var b, m strings.Builder
	for i := lo; i <= hi; i++ {
		r.lineAt = append(r.lineAt, b.Len())
		b.WriteString(tls[i-1].code)
		m.WriteString(tls[i-1].mask)
		if i < hi {
			b.WriteByte('\n')
			m.WriteByte('1')
		}
	}
	r.text, r.mask = b.String(), m.String()
	return r
}

// line 把区域内偏移换算成 1 基文件行号（lineAt 单调递增，二分）。
func (r *taintRegion) line(off int) int {
	if off < 0 {
		off = 0
	}
	lo, hi := 0, len(r.lineAt)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if r.lineAt[mid] <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return r.lo + lo
}

// code 判断偏移是否落在可执行代码位上。
func (r *taintRegion) code(i int) bool {
	return i >= 0 && i < len(r.mask) && r.mask[i] == '1'
}

// sym 返回偏移处的**代码位**字符；落在字符串/注释里或越界时返回 0。
func (r *taintRegion) sym(i int) byte {
	if !r.code(i) {
		return 0
	}
	if i < 0 || i >= len(r.text) {
		return 0
	}
	return r.text[i]
}

// skipWS 跳过空白与换行。
func (r *taintRegion) skipWS(i int) int {
	for i < len(r.text) {
		switch r.text[i] {
		case ' ', '\t', '\n', '\r':
			i++
		default:
			return i
		}
	}
	return i
}

// backWS 反向跳过空白与换行。
func (r *taintRegion) backWS(i int) int {
	for i >= 0 {
		switch r.text[i] {
		case ' ', '\t', '\n', '\r':
			i--
		default:
			return i
		}
	}
	return i
}

// varRuns 返回 `$name` 作为整词出现在代码位上的所有起始偏移。
func (r *taintRegion) varRuns(name string) []int {
	tok := "$" + name
	var out []int
	for i := 0; i+len(tok) <= len(r.text); {
		j := strings.Index(r.text[i:], tok)
		if j < 0 {
			break
		}
		st, en := i+j, i+j+len(tok)
		head := st == 0 || (!taintIdentByte(r.text[st-1]) && r.text[st-1] != '$')
		tail := en >= len(r.text) || !taintIdentByte(r.text[en])
		if r.code(st) && head && tail {
			out = append(out, st)
		}
		i = st + 1
	}
	return out
}

// literal 读取 i 处的字符串字面量（引号必须落在代码位上），返回内容与闭合引号后的下标。
func (r *taintRegion) literal(i int) (string, int, bool) {
	q := r.sym(i)
	if q != '\'' && q != '"' {
		return "", i, false
	}
	for j := i + 1; j < len(r.text); j++ {
		c := r.text[j]
		if c == '\n' {
			break // 区域内跨行的字面量不在本形态里追
		}
		if c == '\\' {
			j++
			continue
		}
		if c == q {
			return r.text[i+1 : j], j + 1, true
		}
	}
	return "", i, false
}

// assignAt 判断 i 处是否是真正的赋值号（排除 `==`、`===`、`=>`、`<=`、`!=`、`>=`、`?:`）。
func (r *taintRegion) assignAt(i int) bool {
	if r.sym(i) != '=' {
		return false
	}
	switch r.sym(i + 1) {
	case '=', '>':
		return false
	}
	switch r.sym(i - 1) {
	case '=', '!', '<', '>', '?', ':':
		return false
	}
	return true
}

// keyAt 判断 i 处是否恰好是列名字符串（大小写不敏感），返回闭合后的下标。
func (r *taintRegion) keyAt(i int, col string) (int, bool) {
	content, next, ok := r.literal(i)
	if !ok || !strings.EqualFold(content, col) {
		return next, false
	}
	return next, true
}

// keyInside 在 [from,to) 里找是否存在代码位上的 `col =>` 键位。
func (r *taintRegion) keyInside(from, to int, col string) bool {
	for i := from; i < to && i < len(r.text); i++ {
		c := r.sym(i)
		if c != '\'' && c != '"' {
			continue
		}
		next, ok := r.keyAt(i, col)
		if !ok {
			if _, nxt, good := r.literal(i); good {
				i = nxt - 1
			}
			continue
		}
		if k := r.skipWS(next); k < to && r.sym(k) == '=' && r.sym(k+1) == '>' {
			return true
		}
		i = next - 1
	}
	return false
}

// matchClose 从 i（指向 `[` 或 `(`）起做括号配对，返回配对闭括号下标；失败返回 -1。
func (r *taintRegion) matchClose(i int) int {
	open := r.sym(i)
	if open != '[' && open != '(' {
		return -1
	}
	depth := 0
	for k := i; k < len(r.text); k++ {
		switch r.sym(k) {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
			if depth == 0 {
				return k
			}
			if depth < 0 {
				return -1
			}
		}
	}
	return -1
}

// identAt 读取 i 处的标识符（整词），返回文本与结束下标。
func (r *taintRegion) identAt(i int) (string, int) {
	j := i
	for j < len(r.text) && taintIdentByte(r.text[j]) {
		j++
	}
	return r.text[i:j], j
}

// endsStmt 判断 off 起（跳过空白）是否到了语句尾：区域末尾、`;` 或换行。
func (r *taintRegion) endsStmt(off int) bool {
	i := r.skipWS(off)
	if i >= len(r.text) {
		return true
	}
	switch r.text[i] {
	case ';', '\n', '\r':
		return true
	}
	return false
}

// varTaint 在本区域内找 name 的进袋证据：进袋行必须 ≤ maxLine；depth 是已用的别名跳数。
// 多个候选时取**最靠近消费行**的那条（与金标 inject:<var>@<line> 的实测口径一致）。
func (r *taintRegion) varTaint(name, col string, maxLine, depth int) (TaintHit, bool) {
	var best TaintHit
	found := false
	mark := func(h TaintHit) {
		if !found || h.InjectLine > best.InjectLine {
			best, found = h, true
		}
	}
	for _, off := range r.varRuns(name) {
		ln := r.line(off)
		if ln > maxLine {
			continue
		}
		after := r.skipWS(off + 1 + len(name))
		// 形态 1：$var['col'] = …
		if r.sym(after) == '[' {
			if k := r.skipWS(after + 1); k < len(r.text) {
				if next, ok := r.keyAt(k, col); ok {
					if m := r.skipWS(next); r.sym(m) == ']' {
						if r.assignAt(r.skipWS(m + 1)) {
							mark(TaintHit{Var: name, InjectLine: ln, Via: taintViaDirect})
						}
					}
				}
			}
		}
		// 反向别名：$alias = $varName; 之后对 $alias 的进袋
		if depth < taintMaxAliasDepth {
			if h, ok := r.copyFromAlias(off, ln, name, col, maxLine); ok {
				mark(h)
			}
		}
		// 形态 2/3/4：$var = …
		if !r.assignAt(after) {
			continue
		}
		rhs := r.skipWS(after + 1)
		if r.sym(rhs) == '&' {
			rhs = r.skipWS(rhs + 1)
		}
		switch {
		case r.sym(rhs) == '[': // $var = ['col' => …]
			if cl := r.matchClose(rhs); cl > 0 && r.keyInside(rhs+1, cl, col) {
				mark(TaintHit{Var: name, InjectLine: ln, Via: taintViaDirect})
			}
		case r.sym(rhs) == 'a': // array( / array_merge(
			word, next := r.identAt(rhs)
			if !r.code(rhs) || !strings.EqualFold(word, "array") && !strings.EqualFold(word, "array_merge") {
				continue
			}
			p := r.skipWS(next)
			if r.sym(p) != '(' {
				continue
			}
			cl := r.matchClose(p)
			if cl < 0 {
				continue
			}
			if strings.EqualFold(word, "array") {
				if r.keyInside(p+1, cl, col) {
					mark(TaintHit{Var: name, InjectLine: ln, Via: taintViaDirect})
				}
				continue
			}
			if r.keyInside(p+1, cl, col) {
				mark(TaintHit{Var: name, InjectLine: ln, Via: taintViaMerge})
				continue
			}
			if depth < taintMaxAliasDepth { // 列名在参数里的另一个变量中：一跳
				for _, src := range r.argVars(p+1, cl, name) {
					if _, ok := r.varTaint(src, col, ln-1, depth+1); ok {
						mark(TaintHit{Var: name, InjectLine: ln, Via: taintViaMerge})
						break
					}
				}
			}
		case r.sym(rhs) == '$': // 纯拷贝 $var = $src;
			if depth >= taintMaxAliasDepth {
				continue
			}
			src, next2 := r.identAt(rhs + 1)
			if src == "" || strings.EqualFold(src, name) || !r.endsStmt(next2) {
				continue
			}
			if _, ok := r.varTaint(src, col, ln-1, depth+1); ok {
				mark(TaintHit{Var: name, InjectLine: ln, Via: taintViaDirect})
			}
		}
	}
	return best, found
}

// argVars 列出函数调用的参数区间 [from,to) 里出现的其它变量名（不含 self）。
func (r *taintRegion) argVars(from, to int, self string) []string {
	var out []string
	for i := from; i < to && i < len(r.text); i++ {
		if r.sym(i) != '$' {
			continue
		}
		if i > 0 && taintIdentByte(r.text[i-1]) {
			continue
		}
		nm, next := r.identAt(i + 1)
		if nm != "" && !strings.EqualFold(nm, self) {
			out = append(out, nm)
		}
		i = next - 1
	}
	return out
}

// copyFromAlias 处理反向别名：`$alias = $varName;` 之后对 `$alias` 的进袋也算进了 `$varName`。
func (r *taintRegion) copyFromAlias(off, ln int, name, col string, maxLine int) (TaintHit, bool) {
	p := r.backWS(off - 1)
	if p < 0 || !r.assignAt(p) {
		return TaintHit{}, false
	}
	q := r.backWS(p - 1)
	if q < 0 || !taintIdentByte(r.text[q]) {
		return TaintHit{}, false
	}
	st := q
	for st > 0 && taintIdentByte(r.text[st-1]) {
		st--
	}
	if st == 0 || r.sym(st-1) != '$' || (st-2 >= 0 && taintIdentByte(r.text[st-2])) {
		return TaintHit{}, false // 不是 `$alias` 整词，或来自 `$$x`
	}
	alias := r.text[st : q+1]
	if alias == "" || alias == name {
		return TaintHit{}, false
	}
	if !r.endsStmt(off + 1 + len(name)) {
		return TaintHit{}, false
	}
	h, ok := r.varTaint(alias, col, maxLine, taintMaxAliasDepth)
	if !ok || h.InjectLine < ln {
		return TaintHit{}, false
	}
	return TaintHit{Var: name, InjectLine: h.InjectLine, Via: taintViaDirect}, true
}
