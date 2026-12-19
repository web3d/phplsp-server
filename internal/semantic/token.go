package semantic

import "strings"

// TokenAt 返回光标处的标识符。isVar=true 时含前导 `$`。
func TokenAt(src []byte, off int) (word string, isVar bool, start, end int, ok bool) {
	if off <= 0 || off > len(src) {
		return "", false, 0, 0, false
	}
	// 光标正好落在 `$` 上：变量名在其右侧。
	if off < len(src) && src[off] == '$' {
		j := off + 1
		for j < len(src) && identByte(src[j]) {
			j++
		}
		if j > off+1 {
			return string(src[off:j]), true, off, j, true
		}
	}
	i := off
	for i > 0 && identByte(src[i-1]) {
		i--
	}
	j := off
	for j < len(src) && identByte(src[j]) {
		j++
	}
	if i == j {
		return "", false, i, j, false
	}
	w := string(src[i:j])
	// 含 `$` 视作变量
	if strings.HasPrefix(w, "$") {
		return w, true, i, j, true
	}
	// 若紧邻左侧是 `$`（光标在名字上），也当变量
	if i > 0 && src[i-1] == '$' {
		return "$" + w, true, i - 1, j, true
	}
	return w, false, i, j, true
}

func identByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

// FindIdentRuns 在 [from,to) 字节窗口内找 word 的整词出现（跳过单/双引号字符串与注释）。
// word 含前导 `$` 时按变量匹配。返回各命中的 (start,end)。
func FindIdentRuns(src []byte, from, to int, word string) [][2]int {
	if to > len(src) {
		to = len(src)
	}
	if from < 0 {
		from = 0
	}
	var out [][2]int
	scan := string(src[from:to])
	for i := 0; i < len(scan); {
		c := scan[i]
		// 跳过字符串
		if c == '\'' || c == '"' {
			i = skipString(scan, i)
			continue
		}
		// 跳过 // 和 # 行注释（但 `#[` 是 PHP 8 属性组，非注释）
		if (c == '/' && i+1 < len(scan) && scan[i+1] == '/') || (c == '#' && !(i+1 < len(scan) && scan[i+1] == '[')) {
			for i < len(scan) && scan[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(scan) && scan[i+1] == '*' {
			i = skipBlockComment(scan, i)
			continue
		}
		if identByte(c) || c == '$' {
			st := i
			if c == '$' {
				i++
			}
			for i < len(scan) && identByte(scan[i]) {
				i++
			}
			tok := scan[st:i]
			if tok == word {
				out = append(out, [2]int{from + st, from + i})
			}
			continue
		}
		i++
	}
	return out
}

// FindPropRuns 收集属性名的两类引用：声明处的 `$name` token 与访问处 `->name`/`::name` 的裸 `name`。
// 按起始字节去重，返回 [start,end)。
func FindPropRuns(src []byte, name string) [][2]int {
	withDollar := FindIdentRuns(src, 0, len(src), "$"+name)
	bare := FindIdentRuns(src, 0, len(src), name)
	seen := map[int]bool{}
	var out [][2]int
	for _, r := range append(withDollar, bare...) {
		if !seen[r[0]] {
			seen[r[0]] = true
			out = append(out, r)
		}
	}
	return out
}

func skipString(s string, i int) int {
	quote := s[i]
	i++
	for i < len(s) {
		if s[i] == '\\' {
			i += 2
			continue
		}
		if s[i] == quote {
			return i + 1
		}
		i++
	}
	return i
}

func skipBlockComment(s string, i int) int {
	i += 2
	for i+1 < len(s) {
		if s[i] == '*' && s[i+1] == '/' {
			return i + 2
		}
		i++
	}
	return len(s)
}
