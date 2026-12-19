package lsp

import (
	"encoding/json"
	"strings"

	"github.com/web3d/phplsp-server/internal/semantic"
)

// --- typeDefinition ---

func (s *Server) onTypeDefinition(p json.RawMessage) (any, error) {
	var dp defParams
	if err := json.Unmarshal(p, &dp); err != nil {
		return nil, err
	}
	d := s.docs[dp.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(dp.Position.Line, dp.Position.Character)
	locs := s.typeDefinitionLocs(dp.TextDocument.URI, off)
	if len(locs) == 0 {
		return nil, nil
	}
	return locs, nil
}

// --- documentHighlight ---

type docPosParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Position Position `json:"position"`
}

func (s *Server) onDocumentHighlight(p json.RawMessage) (any, error) {
	var dp docPosParams
	if err := json.Unmarshal(p, &dp); err != nil {
		return nil, err
	}
	uri := dp.TextDocument.URI
	d := s.docs[uri]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(dp.Position.Line, dp.Position.Character)
	refs := s.collectRefs(uri, off)
	var out []DocumentHighlight
	for _, r := range refs[uri] { // 仅本文档
		a, b := d.mapper.ByteRange(r[0], r[1])
		kind := HiRead
		if isAssign(d.src, r[1]) {
			kind = HiWrite
		}
		out = append(out, DocumentHighlight{
			Range: Range{
				Start: Position{Line: a.Line, Character: a.Character},
				End:   Position{Line: b.Line, Character: b.Character},
			},
			Kind: kind,
		})
	}
	return out, nil
}

// --- prepareRename ---

// bareReserved 复刻 NetBeans BARE_RESERVED：prepareRename 对这些裸词拒绝（会误重命名语言构造）。
var bareReserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`
		function return echo print if else elseif for foreach while do switch case
		break continue class interface new extends implements public protected private
		static const global use namespace try catch finally throw as and or not true
		false null array list isset empty unset include require include_once require_once`) {
		bareReserved[w] = true
	}
}

func isBareReserved(lower string) bool { return bareReserved[lower] }

// prepareRenameAt 依据 NB 规则判定某点能否 prepareRename，返回词区间与占位名。
// NB 仅校验词形（去 `$` 后长度≥2 且非保留字），不要求引用集合非空。
func (s *Server) prepareRenameAt(uri string, off int) (start, end int, placeholder string, ok bool) {
	d := s.docs[uri]
	if d == nil {
		return 0, 0, "", false
	}
	word, _, ws, we, tok := semantic.TokenAt(d.src, off)
	if !tok {
		return 0, 0, "", false
	}
	name := strings.TrimPrefix(word, "$")
	if len(name) < 2 || isBareReserved(strings.ToLower(name)) {
		return 0, 0, "", false
	}
	return ws, we, name, true
}

func (s *Server) onPrepareRename(p json.RawMessage) (any, error) {
	var dp docPosParams
	if err := json.Unmarshal(p, &dp); err != nil {
		return nil, err
	}
	d := s.docs[dp.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	off := d.mapper.PosToByte(dp.Position.Line, dp.Position.Character)
	ws, we, placeholder, ok := s.prepareRenameAt(dp.TextDocument.URI, off)
	if !ok {
		return nil, nil
	}
	a, b := d.mapper.ByteRange(ws, we)
	return PrepareRenameResult{
		Range: Range{
			Start: Position{Line: a.Line, Character: a.Character},
			End:   Position{Line: b.Line, Character: b.Character},
		},
		Placeholder: placeholder,
	}, nil
}

// --- semanticTokens ---

// phpKeywords 是会被着色为 keyword 的 PHP 保留字（小写比较）。
// 对齐 NetBeans ASTPHP5Scanner 的 KEYWORD_TOKENS：可见性/abstract/final/static 等也归 keyword，
// 而 true/false/null/parent/this 是普通 T_STRING，NB 不着色，故不在此列。
var phpKeywords = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`
		abstract and array as break callable case catch class clone const continue
		declare default do echo else elseif empty enddeclare endfor endforeach
		endif endswitch endwhile enum eval exit extends final finally fn for foreach
		function global goto if implements include include_once instanceof insteadof
		interface isset list match namespace new print private protected
		public readonly require require_once return static switch throw
		trait try unset use var while yield`) {
		phpKeywords[k] = true
	}
}

// semanticLegend 返回 tokenType 顺序（与 Tok* 常量一致）及 modifiers。
// 对齐 NetBeans：标准 23 项图例，且本服务不发任何 modifier（tokenModifiers 为空）。
func semanticLegend() SemanticTokensLegend {
	return SemanticTokensLegend{
		TokenTypes: []string{
			"namespace", "type", "class", "enum", "interface", "struct", "typeParameter",
			"parameter", "variable", "property", "enumMember", "event", "function", "method",
			"macro", "keyword", "modifier", "comment", "string", "number", "regexp",
			"operator", "decorator",
		},
		TokenModifiers: []string{},
	}
}

func (s *Server) onSemanticTokens(p json.RawMessage) (any, error) {
	var dp struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	if err := json.Unmarshal(p, &dp); err != nil {
		return nil, err
	}
	d := s.docs[dp.TextDocument.URI]
	if d == nil {
		return SemanticTokens{Data: []int{}}, nil
	}
	toks := lexPHP(d.src)
	var out []tokPos
	for _, t := range toks {
		a, b := d.mapper.ByteRange(t.start, t.end)
		if a.Line != b.Line {
			continue // 只发单行 token，跨行块注释/heredoc 跳过
		}
		out = append(out, tokPos{line: a.Line, start: a.Character, length: b.Character - a.Character, typ: t.typ, mods: t.mods})
	}
	return SemanticTokens{Data: encodeTokens(out)}, nil
}

type phpTok struct {
	start, end, typ, mods int
}

type tokPos struct {
	line, start, length, typ, mods int
}

// encodeTokens 把绝对位置 token 列表转成 LSP 相对编码的五元组扁平数组。
func encodeTokens(toks []tokPos) []int {
	data := make([]int, 0, len(toks)*5)
	prevLine, prevStart := 0, 0
	for _, t := range toks {
		deltaLine := t.line - prevLine
		deltaStart := t.start
		if deltaLine == 0 {
			deltaStart = t.start - prevStart
		}
		data = append(data, deltaLine, deltaStart, t.length, t.typ, t.mods)
		prevLine, prevStart = t.line, t.start
	}
	return data
}

// rawKind 是 lexRaw 产出的原始词类。
type rawKind int

const (
	rIdent rawKind = iota // 裸标识符（关键字候选）
	rQual                 // 限定名（含 \），视作类型
	rVar
	rNum
	rStr
	rPunct
)

type rawTok struct {
	kind       rawKind
	start, end int
	text       string
}

// lexPHP 复刻 NetBeans semanticScan：先做一遍词法切分（跳过注释，不发 token），
// 再按 prev/next 上下文把标识符分类为 keyword/variable/number/string/class/function/method/property。
// 与 NB 一致：不发 comment/modifier；不给普通首字母大写裸标识符着色（仅限定名或 new/class/extends 等语境）。
func lexPHP(src []byte) []phpTok {
	raws := lexRaw(src)
	var toks []phpTok
	for i, r := range raws {
		typ := -1
		switch r.kind {
		case rVar:
			typ = TokVariable
		case rNum:
			typ = TokNumber
		case rStr:
			typ = TokString
		case rQual:
			typ = TokClass // 限定名即类型
		case rIdent:
			typ = classifyIdent(raws, i)
		}
		if typ < 0 {
			continue
		}
		toks = append(toks, phpTok{r.start, r.end, typ, 0})
	}
	return toks
}

// classifyIdent 依据前后相邻显著词判定裸标识符类型，复刻 NB classifyToken 的 T_STRING 分支。
func classifyIdent(raws []rawTok, i int) int {
	word := strings.ToLower(raws[i].text)
	if phpKeywords[word] {
		return TokKeyword
	}
	prev := prevCtx(raws, i)
	next := nextIsParen(raws, i)
	switch prev {
	case "function", "fn":
		return TokFunction
	case "class", "interface", "trait", "enum":
		return TokClass
	case "new", "extends", "implements", "instanceof":
		return TokClass
	case "->", "?->":
		if next {
			return TokMethod
		}
		return TokProperty
	case "::":
		if next {
			return TokMethod
		}
		return -1 // 类常量：NB 图例无对应，跳过
	}
	if next {
		return TokFunction // 裸调用
	}
	return -1
}

// prevCtx 取前一显著词：punct 返回其符号，keyword 返回小写词，否则空串。
func prevCtx(raws []rawTok, i int) string {
	if i == 0 {
		return ""
	}
	p := raws[i-1]
	switch p.kind {
	case rPunct:
		return p.text
	case rIdent:
		if w := strings.ToLower(p.text); phpKeywords[w] {
			return w
		}
	}
	return ""
}

// nextIsParen 判断下一显著词是否为 `(`。
func nextIsParen(raws []rawTok, i int) bool {
	return i+1 < len(raws) && raws[i+1].kind == rPunct && raws[i+1].text == "("
}

// lexRaw 把源码切分为显著词：标识符/限定名/变量/数字/字符串/标点；跳过空白与注释。
// 只在 <?php ... ?> 区间内切分；HTML 文本不产出。
func lexRaw(src []byte) []rawTok {
	var out []rawTok
	n := len(src)
	inside := false
	i := 0
	for i < n {
		if !inside {
			if src[i] == '<' && i+1 < n && src[i+1] == '?' {
				j := i + 2
				switch {
				case hasAt(src, j, []byte("php")):
					i = j + 3
				case j < n && src[j] == '=':
					i = j + 1
				default:
					i = j
				}
				inside = true
				continue
			}
			i++
			continue
		}
		c := src[i]
		if c == '?' && i+1 < n && src[i+1] == '>' {
			inside = false
			i += 2
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		// 块注释：跳过不发（对齐 NB：注释留在 TextMate 层）
		if c == '/' && i+1 < n && src[i+1] == '*' {
			end := n
			if k := indexBytes(src[i+2:], []byte("*/")); k >= 0 {
				end = i + 2 + k + 2
			}
			i = end
			continue
		}
		// 行注释 // 或 #（#[ 是属性组，非注释）
		if (c == '/' && i+1 < n && src[i+1] == '/') || (c == '#' && !(i+1 < n && src[i+1] == '[')) {
			end := n
			if k := indexByte(src[i:], '\n'); k >= 0 {
				end = i + k
			}
			i = end
			continue
		}
		if c == '\'' || c == '"' {
			end := skipStr(src, i)
			out = append(out, rawTok{rStr, i, end, string(src[i:end])})
			i = end
			continue
		}
		if isDigit(c) || (c == '.' && i+1 < n && isDigit(src[i+1])) {
			j := i
			for j < n && (isAlnumByte(src[j]) || src[j] == '.' || src[j] == '_') {
				j++
			}
			out = append(out, rawTok{rNum, i, j, string(src[i:j])})
			i = j
			continue
		}
		if c == '$' && i+1 < n && isIdentStart(src[i+1]) {
			j := i + 1
			for j < n && isIdentByte(src[j]) {
				j++
			}
			out = append(out, rawTok{rVar, i, j, string(src[i:j])})
			i = j
			continue
		}
		if c == '?' && i+2 < n && src[i+1] == '-' && src[i+2] == '>' {
			out = append(out, rawTok{rPunct, i, i + 3, "?->"})
			i += 3
			continue
		}
		if c == '-' && i+1 < n && src[i+1] == '>' {
			out = append(out, rawTok{rPunct, i, i + 2, "->"})
			i += 2
			continue
		}
		if c == '=' && i+1 < n && src[i+1] == '>' {
			out = append(out, rawTok{rPunct, i, i + 2, "=>"})
			i += 2
			continue
		}
		if c == ':' && i+1 < n && src[i+1] == ':' {
			out = append(out, rawTok{rPunct, i, i + 2, "::"})
			i += 2
			continue
		}
		// 名称：可选前导 \，随后 ident(\ident)*
		if (c == '\\' && i+1 < n && isIdentStart(src[i+1])) || isIdentStart(c) {
			start := i
			qualified := false
			if src[i] == '\\' {
				qualified = true
				i++
			}
			for i < n && isIdentByte(src[i]) {
				i++
			}
			for i+1 < n && src[i] == '\\' && isIdentStart(src[i+1]) {
				qualified = true
				i++
				for i < n && isIdentByte(src[i]) {
					i++
				}
			}
			word := string(src[start:i])
			if qualified {
				out = append(out, rawTok{rQual, start, i, word})
			} else {
				out = append(out, rawTok{rIdent, start, i, word})
			}
			continue
		}
		// 单字符标点
		out = append(out, rawTok{rPunct, i, i + 1, string([]byte{c})})
		i++
	}
	return out
}

func hasAt(src []byte, i int, pat []byte) bool {
	if i+len(pat) > len(src) {
		return false
	}
	return string(src[i:i+len(pat)]) == string(pat)
}

func skipStr(src []byte, i int) int {
	q := src[i]
	j := i + 1
	n := len(src)
	for j < n {
		if src[j] == '\\' {
			j += 2
			continue
		}
		if src[j] == q {
			return j + 1
		}
		if src[j] == '\n' {
			return j // 单引号串不跨行
		}
		j++
	}
	return j
}

func indexByte(b []byte, c byte) int {
	for i := range b {
		if b[i] == c {
			return i
		}
	}
	return -1
}

func indexBytes(b, pat []byte) int {
	return strings.Index(string(b), string(pat))
}

func isDigit(c byte) bool     { return c >= '0' && c <= '9' }
func isAlnumByte(c byte) bool { return isDigit(c) || isIdentStart(c) }
func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}
func isIdentByte(c byte) bool { return isIdentStart(c) || isDigit(c) }
