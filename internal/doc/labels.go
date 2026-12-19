package doc

import (
	"regexp"
	"strings"
)

type Property struct {
	Kind string // "property" | "property-read" | "property-write"
	Type string
	Name string // 含前导 `$`
	Desc string
}

type Method struct {
	Ret  string
	Name string
	Args string // 括号内原样串（trim 首尾空白）；无参 → ""
	Desc string
}

type Var struct {
	Type string
	Name string // 含前导 `$`
	Desc string
}

type Return struct {
	Type string
	Desc string
}

type Labels struct {
	Properties []Property
	Methods    []Method
	Vars       []Var
	Returns    []Return
}

// tagRe 匹配一行的 `@name rest...`；name 允许字母数字 `-`。
var tagRe = regexp.MustCompile(`^@([A-Za-z][A-Za-z0-9-]*)(?:[ \t]+(.*))?$`)

// Extract 解析 PHPDoc 块，抽取 @property/@method/@var/@return 标签。
// 输入可以是 `/** ... */` 完整块、`/* ... */` 简块、或裸内容串。
// 无匹配标签 → 返回零 Labels（各 slice 均为 nil）。
func Extract(docblock string) Labels {
	var L Labels
	body := stripDocblockFences(docblock)
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		line = strings.TrimPrefix(line, "*")
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "@") {
			continue
		}
		m := tagRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name := m[1]
		rest := m[2]
		switch name {
		case "property", "property-read", "property-write":
			if p, ok := parseProperty(rest); ok {
				p.Kind = name
				L.Properties = append(L.Properties, p)
			}
		case "method":
			if mm, ok := parseMethod(rest); ok {
				L.Methods = append(L.Methods, mm)
			}
		case "var":
			if v, ok := parseVar(rest); ok {
				L.Vars = append(L.Vars, v)
			}
		case "return":
			if r, ok := parseReturn(rest); ok {
				L.Returns = append(L.Returns, r)
			}
		}
	}
	return L
}

func stripDocblockFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "/**") {
		s = s[3:]
	} else if strings.HasPrefix(s, "/*") {
		s = s[2:]
	}
	if strings.HasSuffix(s, "*/") {
		s = s[:len(s)-2]
	}
	return s
}

func parseProperty(rest string) (Property, bool) {
	f := strings.Fields(rest)
	if len(f) < 2 {
		return Property{}, false
	}
	typ, name := f[0], f[1]
	if !strings.HasPrefix(name, "$") {
		return Property{}, false
	}
	return Property{Type: typ, Name: name, Desc: joinDesc(f[2:])}, true
}

func parseMethod(rest string) (Method, bool) {
	open := strings.IndexByte(rest, '(')
	close := strings.IndexByte(rest, ')')
	if open < 0 || close < 0 || close <= open {
		return Method{}, false
	}
	head := strings.TrimSpace(rest[:open])
	args := strings.TrimSpace(rest[open+1 : close])
	tail := strings.TrimSpace(rest[close+1:])
	hf := strings.Fields(head)
	if len(hf) != 2 {
		return Method{}, false
	}
	return Method{Ret: hf[0], Name: hf[1], Args: args, Desc: tail}, true
}

func parseVar(rest string) (Var, bool) {
	f := strings.Fields(rest)
	if len(f) < 2 {
		return Var{}, false
	}
	typ, name := f[0], f[1]
	if !strings.HasPrefix(name, "$") {
		return Var{}, false
	}
	return Var{Type: typ, Name: name, Desc: joinDesc(f[2:])}, true
}

func parseReturn(rest string) (Return, bool) {
	f := strings.Fields(rest)
	if len(f) < 1 {
		return Return{}, false
	}
	return Return{Type: f[0], Desc: joinDesc(f[1:])}, true
}

func joinDesc(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " ")
}
