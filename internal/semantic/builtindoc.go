package semantic

import (
	"regexp"
	"strings"
)

// 内建符号库与 hover/completion/signatureHelp 的接线层。
// phpsig.go 负责装载原始 docblock；这里负责把它清洗成 NB 风格的纯文本摘要，
// 并把 tiny builtin.go 的兜底升级为权威全量表查询。

var (
	htmlTagRe = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
	htmlEntRe = regexp.MustCompile(`&[a-zA-Z]+;|&#\d+;`)
	multiSpRe = regexp.MustCompile(`[ \t]{2,}`)
	entityMap = map[string]string{"&lt;": "<", "&gt;": ">", "&amp;": "&", "&quot;": "\"", "&#39;": "'", "&apos;": "'", "&nbsp;": " ", "&mdash;": "—", "&ndash;": "–"}
)

// cleanBuiltinDoc 把 phpsig 原始 docblock 转成单段纯文本摘要：
// 先取 FirstLine（丢 @tag 行），再去 HTML 标签、解实体、压空白、按词界截断。
func cleanBuiltinDoc(raw string) string {
	if raw == "" {
		return ""
	}
	s := FirstLine(raw)
	s = htmlTagRe.ReplaceAllString(s, " ")
	s = htmlEntRe.ReplaceAllStringFunc(s, func(m string) string {
		if r, ok := entityMap[m]; ok {
			return r
		}
		return " "
	})
	s = multiSpRe.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	return truncateRunes(s, 400)
}

// truncateRunes 按 rune 截断并在词尾补省略号，避免切半个中/英文词。
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := r[:max]
	// 回退到最近空格
	for len(cut) > 0 && cut[len(cut)-1] != ' ' {
		cut = cut[:len(cut)-1]
	}
	if len(cut) == 0 {
		cut = r[:max]
	}
	return strings.TrimSpace(string(cut)) + " …"
}

// 内建库载入时（phpsig.absorb）已把 Doc 归一成 cleanBuiltinDoc 终态摘要，故这里直接取，
// 不再二次清洗。hover 显示层仍会过一遍 FirstLine（对单行摘要幂等）。
func builtinFuncResult(name string) (params, ret, doc string, ok bool) {
	sig, found := Builtins().Func(name)
	if !found {
		return "", "", "", false
	}
	return sig.Params, sig.Return, sig.Doc, true
}

// builtinConstResult 查内建常量表；未命中回落 tiny builtin.go。
func builtinConstResult(name string) (doc string, ok bool) {
	if d, found := Builtins().Const(name); found {
		return d, true
	}
	return builtinConst(name) // 兜底：手写极小子集
}

// builtinClassDoc 查内建类/接口/trait/enum 摘要。
func builtinClassDoc(name string) (doc string, ok bool) {
	if d, found := Builtins().Class(name); found {
		return d, true
	}
	return "", false
}

// builtinMethodResult 查内建类方法（$obj->m / Class::m 且 Class 是内建类）。
func builtinMethodResult(class, name string) (params, ret, doc string, ok bool) {
	sig, found := Builtins().Method(class, name)
	if !found {
		return "", "", "", false
	}
	return sig.Params, sig.Return, sig.Doc, true
}
