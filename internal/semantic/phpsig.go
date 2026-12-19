package semantic

// PHP 官方 phpsigfiles 桩文件的内建符号库：把 phpstan/PhpStorm 生态通用的
// phpsigfiles.zip 打进二进制，首次使用时解出全部内建函数/方法/类/常量签名，
// 供 hover、completion、signatureHelp 解析 array_map、strlen、Iterator、PHP_EOL 等。
//
// 与 builtin.go 的关系：builtin.go 是手写的极小子集（兜底），本文件是权威全量表；
// 接线时优先查本表，未命中再回落 builtin.go。

import (
	"archive/zip"
	"bytes"
	_ "embed" // 仅为下方 //go:embed 指令所需的包
	"io"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/web3d/phplsp-server/internal/parser"
)

// phpsigZipData 是官方 phpsigfiles.zip（214 个 .php 桩，位于 phpstubs/phpruntime/）。
//
//go:embed data/phpsigfiles.zip
var phpsigZipData []byte

// BuiltinSig 是一个内建函数/方法的签名摘要。
type BuiltinSig struct {
	Params string // 形参列表原文，如 "callable $callback, array $array, array ...$rest"；无括号，无参则空
	Return string // 返回类型词（原生返回类型优先，其次 @return）；未知则 ""
	Doc    string // docblock 原文（可能为 ""）
}

// BuiltinDB 是内建符号表；装载后只读，可并发查询。
type BuiltinDB struct {
	funcs   map[string]BuiltinSig // 小写函数名 -> 签名
	methods map[string]BuiltinSig // 小写类名 + sep + 小写方法名 -> 签名
	classes map[string]string     // 小写类名 -> 类 docblock
	consts  map[string]string     // 常量名（原样）-> docblock（多数为空）

	// classNS 短名键 -> 拥有该条目的限定名（小写）。桩里存在同名不同命名空间的类
	// （如 interface Iterator 与 class Swoole\Iterator），不加这层归属会把后者的方法
	// 污染进前者的方法表。
	classNS map[string]string

	funcNames  []string            // 展示用（原名），已排序
	classNames []string            // 展示用（原名），已排序
	methodList map[string][]string // 小写类名 -> 该类的 method 原名列表，已排序
}

const phpsigKeySep = "\x00"

var (
	phpsigOnce sync.Once
	phpsigDB   *BuiltinDB
)

// Builtins 返回内建符号库单例（sync.Once 懒加载，永不 panic）。
// 桩数据不可用时返回空库：所有查询 ok=false，而不是拖垮 server。
func Builtins() *BuiltinDB {
	phpsigOnce.Do(func() {
		phpsigDB = loadPhpSigSafe()
	})
	if phpsigDB == nil {
		phpsigDB = newPhpSigDB()
	}
	return phpsigDB
}

// Func 按大小写不敏感查内建函数（PHP 函数名不区分大小写）。
func (b *BuiltinDB) Func(name string) (BuiltinSig, bool) {
	if b == nil {
		return BuiltinSig{}, false
	}
	s, ok := b.funcs[phpsigKey(name)]
	return s, ok
}

// Method 按大小写不敏感查内建类的方法。
func (b *BuiltinDB) Method(class, name string) (BuiltinSig, bool) {
	if b == nil {
		return BuiltinSig{}, false
	}
	s, ok := b.methods[phpsigKey(class)+phpsigKeySep+phpsigKey(name)]
	return s, ok
}

// Class 按大小写不敏感查类/接口/trait/enum，返回其 docblock。
func (b *BuiltinDB) Class(name string) (string, bool) {
	if b == nil {
		return "", false
	}
	d, ok := b.classes[phpsigKey(name)]
	return d, ok
}

// Const 查全局常量（PHP 常量名大小写敏感），返回 doc（无则 ""）。
func (b *BuiltinDB) Const(name string) (string, bool) {
	if b == nil {
		return "", false
	}
	d, ok := b.consts[strings.TrimPrefix(name, "\\")]
	return d, ok
}

// FuncNames 返回全部内建函数短名（原名，大小写无关排序）。
func (b *BuiltinDB) FuncNames() []string {
	if b == nil {
		return nil
	}
	return b.funcNames
}

// ClassNames 返回全部内建类样声明短名（原名，大小写无关排序）。
func (b *BuiltinDB) ClassNames() []string {
	if b == nil {
		return nil
	}
	return b.classNames
}

// MethodNames 返回某内建类的方法名；类未知则空。
func (b *BuiltinDB) MethodNames(class string) []string {
	if b == nil {
		return nil
	}
	return b.methodList[phpsigKey(class)]
}

// phpsigKey 规范化大小写不敏感的键：去前导 `\`、转小写。
func phpsigKey(name string) string {
	return strings.ToLower(strings.TrimPrefix(name, "\\"))
}

func newPhpSigDB() *BuiltinDB {
	return &BuiltinDB{
		funcs:      map[string]BuiltinSig{},
		methods:    map[string]BuiltinSig{},
		classes:    map[string]string{},
		consts:     map[string]string{},
		classNS:    map[string]string{},
		methodList: map[string][]string{},
	}
}

// loadPhpSigSafe 兜住一切 panic：桩格式诡异时宁可返回空库。
func loadPhpSigSafe() (db *BuiltinDB) {
	defer func() {
		if r := recover(); r != nil {
			db = newPhpSigDB()
		}
	}()
	return loadPhpSig()
}

func loadPhpSig() *BuiltinDB {
	db := newPhpSigDB()
	r, err := zip.NewReader(bytes.NewReader(phpsigZipData), int64(len(phpsigZipData)))
	if err != nil {
		return db
	}
	for _, zf := range r.File {
		if zf.FileInfo().IsDir() || !strings.HasSuffix(zf.Name, ".php") {
			continue
		}
		src, err := phpsigRead(zf)
		if err != nil || len(src) == 0 {
			continue
		}
		// 单个桩解析失败就跳过，不影响其余。
		db.absorb(src)
	}
	db.finalize()
	return db
}

func phpsigRead(zf *zip.File) ([]byte, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// absorb 把一个桩文件的声明并入表中（首见为准，处理跨版本重复声明）。
func (db *BuiltinDB) absorb(src []byte) {
	// 桩文件普遍写成 `namespace { ... }` 全局块，而 tree-sitter 把块体放在
	// compound_statement 下（parser.buildFile 只认 declaration_list），
	// 于是块内声明与 define()/const 全都会丢。这里按偏移把包裹层原地抹成空格，
	// 让声明升到顶层，同时保持所有字节偏移不变。
	unwrapped, nss := phpsigUnwrapNamespace(src)
	f, err := parser.Parse(unwrapped)
	if err != nil || f == nil || (len(f.Decls) == 0 && len(f.Globals) == 0) {
		return
	}
	docs := phpsigConstDocs(src)

	for _, d := range f.Decls {
		switch d.Kind {
		case "function":
			k := phpsigKey(d.Name)
			if k == "" {
				continue
			}
			if _, seen := db.funcs[k]; seen {
				continue
			}
			db.funcs[k] = BuiltinSig{
				Params: phpsigFormatParams(unwrapped, d.Params),
				Return: phpsigReturnType(d.Return, d.Doc),
				Doc:    cleanBuiltinDoc(d.Doc), // 载入即归一成 hover 终态摘要，省 8MB 原文常驻
			}
			db.funcNames = append(db.funcNames, d.Name)
		case "class", "interface", "trait", "enum":
			ck := phpsigKey(d.Name)
			if ck == "" {
				continue
			}
			// 限定名：桩里多数是 `namespace { }` 全局块，少数是 `namespace X\Y { }`。
			q := phpsigQualified(nss, d)
			qk := phpsigKey(q)
			owner, seen := db.classNS[ck]
			if !seen {
				// 短名首次出现者胜（phpstan 桩在前），并登记归属以防同名命名空间污染。
				db.classNS[ck] = q
				db.classes[ck] = cleanBuiltinDoc(d.Doc)
				db.classNames = append(db.classNames, d.Name)
				owner = q
			}
			hosts := []string{}
			if owner == q {
				hosts = append(hosts, ck) // 同一个类：短名键归它
			}
			if qk != ck {
				hosts = append(hosts, qk) // 命名空间限定键始终登记，供全名查询
			}
			for _, host := range hosts {
				if host == qk {
					if _, ok := db.classes[host]; !ok {
						db.classes[host] = cleanBuiltinDoc(d.Doc)
					}
				}
				for _, m := range d.Members {
					if m.Kind != "method" || m.Name == "" {
						continue
					}
					mk := host + phpsigKeySep + phpsigKey(m.Name)
					if _, dup := db.methods[mk]; dup {
						continue
					}
					db.methods[mk] = BuiltinSig{
						Params: phpsigFormatParams(unwrapped, m.Params),
						Return: phpsigReturnType(m.Return, m.Doc),
						Doc:    cleanBuiltinDoc(m.Doc),
					}
					db.methodList[host] = append(db.methodList[host], m.Name)
				}
			}
		}
	}
	// 全局常量：顶层 const X = ..; 与 define('X', ..)。类常量不算。
	for _, g := range f.Globals {
		if g.Name == "" {
			continue
		}
		if _, seen := db.consts[g.Name]; seen {
			continue
		}
		db.consts[g.Name] = cleanBuiltinDoc(docs[g.Name])
	}
}

// finalize 排序展示用名字表（大小写无关）。
func (db *BuiltinDB) finalize() {
	byName := func(xs []string) []string {
		sort.Slice(xs, func(i, j int) bool {
			a, b := strings.ToLower(xs[i]), strings.ToLower(xs[j])
			if a != b {
				return a < b
			}
			return xs[i] < xs[j]
		})
		return xs
	}
	db.funcNames = byName(db.funcNames)
	db.classNames = byName(db.classNames)
	for k, v := range db.methodList {
		db.methodList[k] = byName(v)
	}
}

// phpsigReturnType 原生返回类型优先，其次 docblock 的 @return。
func phpsigReturnType(native, doc string) string {
	if s := strings.TrimSpace(native); s != "" {
		return s
	}
	return returnFromDoc(doc)
}

// phpsigFormatParams 拼出 signatureHelp 需要的形参列表（不含外层括号）。
// 优先用 tree-sitter 给出的参数节点原文（保留 `&` 引用、`?` 可空、`...` 变长、默认值），
// 偏移不可用时退回按 Type/Variadic/Name 拼装。
func phpsigFormatParams(src []byte, params []parser.Param) string {
	parts := make([]string, 0, len(params))
	for _, p := range params {
		if t := phpsigParamText(src, p); t != "" {
			parts = append(parts, t)
			continue
		}
		if p.Name == "" {
			continue
		}
		s := ""
		if p.Type != "" {
			s += p.Type + " "
		}
		if p.Variadic {
			s += "..."
		}
		s += p.Name
		if d := phpsigDefaultText(src, p); d != "" {
			s += " = " + d
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

func phpsigParamText(src []byte, p parser.Param) string {
	if p.StartByte < 0 || p.EndByte <= p.StartByte || p.EndByte > len(src) {
		return ""
	}
	return phpsigCollapseSpace(string(src[p.StartByte:p.EndByte]))
}

// phpsigDefaultText 从形参 `$name` 之后到节点末尾里取 `= <expr>` 的默认值原文。
func phpsigDefaultText(src []byte, p parser.Param) string {
	if !p.Default || p.NameEnd <= p.StartByte || p.EndByte > len(src) || p.NameEnd >= p.EndByte {
		return ""
	}
	rest := strings.TrimSpace(string(src[p.NameEnd:p.EndByte]))
	if !strings.HasPrefix(rest, "=") {
		return ""
	}
	return phpsigCollapseSpace(strings.TrimPrefix(rest, "="))
}

// phpsigCollapseSpace 把跨行/制表的原文压成单行单空格（不改动字符串内容语义）。
func phpsigCollapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// phpsigNS 是一次顶层 `namespace X { ... }` 包裹的信息：名字 + 块体字节范围。
type phpsigNS struct {
	name      string
	lo, hi    int // 块体（不含花括号）的字节范围
	qualified bool
}

// phpsigUnwrapNamespace 把顶层 `namespace X\Y { ... }` 的包裹关键字与花括号抹成空格。
// 逐字节等长替换，因此解析出的偏移仍指向原文件位置；同时返回各块的名字与范围，
// 因为抹掉后 parser.Decl.Namespace 会丢（tree-sitter 把块体挂在 compound_statement 下）。
func phpsigUnwrapNamespace(src []byte) ([]byte, []phpsigNS) {
	out := append([]byte(nil), src...)
	var nss []phpsigNS
	n := len(out)
	depth := 0
	for i := 0; i < n; {
		switch c := out[i]; {
		case c == '\'' || c == '"':
			i = phpsigSkipQuoted(out, i)
		case c == '/' && i+1 < n && (out[i+1] == '/' || out[i+1] == '*'):
			i = phpsigSkipComment(out, i)
		case c == '#':
			i = phpsigSkipLine(out, i)
		case c == '{':
			depth++
			i++
		case c == '}':
			if depth > 0 {
				depth--
			}
			i++
		case depth == 0 && phpsigHasWord(out, i, "namespace"):
			nameLo, nameHi, open, ok := phpsigBracedNS(out, i)
			if !ok {
				i++
				continue
			}
			closeAt := phpsigMatchBrace(out, open)
			if closeAt < 0 {
				i++
				continue
			}
			ns := phpsigNS{lo: open + 1, hi: closeAt}
			if nameHi > nameLo {
				ns.name = strings.Trim(string(out[nameLo:nameHi]), "\\")
				ns.qualified = true
			}
			phpsigBlank(out, i, nameHi) // namespace 关键字与其后的名字
			phpsigBlank(out, open, open+1)
			phpsigBlank(out, closeAt, closeAt+1)
			nss = append(nss, ns)
			i = closeAt + 1
		default:
			i++
		}
	}
	return out, nss
}

// phpsigQualified 还原 decl 的限定名（phpsigUnwrapNamespace 抹掉 namespace 后的补偿）。
func phpsigQualified(nss []phpsigNS, d parser.Decl) string {
	if d.Namespace != "" {
		return strings.TrimPrefix(d.Namespace, "\\") + "\\" + d.Name
	}
	for _, ns := range nss {
		if d.StartByte >= ns.lo && d.StartByte < ns.hi {
			if ns.qualified {
				return ns.name + "\\" + d.Name
			}
			break
		}
	}
	return d.Name
}

// phpsigBracedNS 判断 i 处是否 `namespace [名] {`，返回 `{` 下标与名字末。
func phpsigBracedNS(b []byte, i int) (nameLo, nameHi, open int, ok bool) {
	j := i + len("namespace")
	n := len(b)
	for j < n && phpsigSpace(b[j]) {
		j++
	}
	k := j
	for k < n && (identByte(b[k]) || b[k] == '\\') {
		k++
	}
	m := k
	for m < n && phpsigSpace(b[m]) {
		m++
	}
	if m < n && b[m] == '{' {
		return j, k, m, true
	}
	return 0, 0, 0, false
}

// phpsigMatchBrace 从 open 处的 `{` 找配对的 `}`（跳过字符串与注释）。
func phpsigMatchBrace(b []byte, open int) int {
	depth := 0
	n := len(b)
	for i := open; i < n; {
		switch c := b[i]; {
		case c == '\'' || c == '"':
			i = phpsigSkipQuoted(b, i)
		case c == '/' && i+1 < n && (b[i+1] == '/' || b[i+1] == '*'):
			i = phpsigSkipComment(b, i)
		case c == '#':
			i = phpsigSkipLine(b, i)
		case c == '{':
			depth++
			i++
		case c == '}':
			depth--
			if depth == 0 {
				return i
			}
			i++
		default:
			i++
		}
	}
	return -1
}

func phpsigBlank(b []byte, lo, hi int) {
	for i := lo; i < hi && i < len(b); i++ {
		if b[i] != '\n' && b[i] != '\t' {
			b[i] = ' '
		}
	}
}

func phpsigSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

// phpsigHasWord 报告 i 处是否为整词关键字（前面不能接标识符字符）。
func phpsigHasWord(b []byte, i int, kw string) bool {
	if i < 0 || !phpsigBoundary(b, i) {
		return false
	}
	end := i + len(kw)
	if end > len(b) || string(b[i:end]) != kw {
		return false
	}
	return end == len(b) || !identByte(b[end])
}

func phpsigBoundary(b []byte, i int) bool {
	return i == 0 || !identByte(b[i-1])
}

func phpsigSkipQuoted(b []byte, i int) int {
	q := b[i]
	for j := i + 1; j < len(b); j++ {
		if b[j] == '\\' && q == '"' {
			j++
			continue
		}
		if b[j] == q {
			return j + 1
		}
		if b[j] == '\n' && q == '\'' {
			return j // PHP 单引号串不跨行，容错收尾
		}
	}
	return len(b)
}

func phpsigSkipComment(b []byte, i int) int {
	if i+1 < len(b) && b[i+1] == '/' {
		return phpsigSkipLine(b, i)
	}
	if k := bytes.Index(b[min(i+2, len(b)):], []byte("*/")); k >= 0 {
		return i + 2 + k + 2
	}
	return len(b)
}

func phpsigSkipLine(b []byte, i int) int {
	if k := bytes.IndexByte(b[min(i, len(b)):], '\n'); k >= 0 {
		return i + k
	}
	return len(b)
}

// phpsigConstRe 抓 `const NAME` / `define('NAME'` 及其紧邻前置 docblock。
// docblock 用「不含 */ 的注释体」写法匹配，避免惰性 .*? 跨过自身结束符吞掉别人的注释。
var phpsigConstRe = regexp.MustCompile(`(/\*\*(?:[^*]|\*+[^*/])*\*+/\s*)?(?:const\s+|define\(\s*['"]\s*)([A-Za-z_][A-Za-z0-9_]*)`)

// phpsigConstDocs 从桩原文里抽 常量名 -> docblock。仅作补充说明用：
// 是否算“全局常量”由 parser 的 File.Globals 决定，避免把类常量误收进来。
func phpsigConstDocs(src []byte) map[string]string {
	out := map[string]string{}
	for _, m := range phpsigConstRe.FindAllSubmatch(src, -1) {
		name := string(m[2])
		if _, ok := out[name]; ok {
			continue
		}
		out[name] = strings.TrimSpace(string(m[1]))
	}
	return out
}
