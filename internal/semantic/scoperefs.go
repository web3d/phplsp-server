package semantic

import (
	"regexp"
	"strings"

	"github.com/web3d/phplsp-server/internal/parser"
)

// funcScopes 返回文件内所有函数/方法体的字节区间（顶层 function + 类 method）。
func funcScopes(f *parser.File) [][2]int {
	var out [][2]int
	if f == nil {
		return out
	}
	for _, d := range f.Decls {
		if d.Kind == "function" {
			out = append(out, [2]int{d.StartByte, d.EndByte})
		}
		for _, m := range d.Members {
			if m.Kind == "method" {
				out = append(out, [2]int{m.StartByte, m.EndByte})
			}
		}
	}
	return out
}

// containingScope 找包含 off 的最小函数区间；无则返回 ok=false（文件作用域）。
func containingScope(scopes [][2]int, off int) (int, int, bool) {
	s, e := -1, -1
	for _, r := range scopes {
		if off >= r[0] && off < r[1] {
			if s < 0 || r[0] > s { // 取最内层（起点最大者）
				s, e = r[0], r[1]
			}
		}
	}
	if s < 0 {
		return 0, 0, false
	}
	return s, e, true
}

// bodyHasGlobal 判断 [lo,hi) 体内是否有 `global ... $name ...;` 声明。
func bodyHasGlobal(src []byte, lo, hi int, name string) bool {
	if hi > len(src) {
		hi = len(src)
	}
	seg := string(src[lo:hi])
	re := regexp.MustCompile(`(?s)\bglobal\b[^;{]*`)
	for _, m := range re.FindAllString(seg, -1) {
		if identVarRe(name).MatchString(m) {
			return true
		}
	}
	return false
}

var globalVarCache = map[string]*regexp.Regexp{}

// identVarRe 匹配整词 `$name`（name 不含 `$`）。
func identVarRe(name string) *regexp.Regexp {
	if r, ok := globalVarCache[name]; ok {
		return r
	}
	r := regexp.MustCompile(`\$` + regexp.QuoteMeta(strings.TrimPrefix(name, "$")) + `\b`)
	globalVarCache[name] = r
	return r
}

// FileScopeVarRuns 计算文件作用域变量 `$name` 的引用：文件级出现 + 声明了 `global $name`
// 的函数内出现；排除自带同名局部（无 global）的函数体。
func FileScopeVarRuns(f *parser.File, src []byte, name string) [][2]int {
	scopes := funcScopes(f)
	cands := FindIdentRuns(src, 0, len(src), "$"+name)
	var out [][2]int
	for _, r := range cands {
		lo, hi, inFunc := containingScope(scopes, r[0])
		if !inFunc {
			out = append(out, r) // 文件级作用域
			continue
		}
		if bodyHasGlobal(src, lo, hi, name) {
			out = append(out, r) // 通过 global 别名共享
		}
	}
	return out
}
