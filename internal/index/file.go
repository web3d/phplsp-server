// Package index 提供 S2 单文件符号表与 S3 跨文件索引。
package index

import (
	"strings"

	"github.com/web3d/phplsp-server/internal/doc"
	"github.com/web3d/phplsp-server/internal/parser"
)

// Entry 是索引中的一个符号（含 docblock 合成成员）。
type Entry struct {
	Kind      string // class/interface/trait/enum/function/method/property/const
	Name      string // property 含 `$`
	Parent    string // 成员所属类名
	Qualified string // 命名空间限定的类/函数全名（成员为 Parent 的限定名）
	Type      string // 声明类型原文或 @property/@return 类型
	Doc       string // 关联 docblock（可用于 hover 摘要）
	Params    string // 方法形参签名原文（供 signatureHelp），@method 取注解括号内容
	URI       string
	Synthetic bool // 来自 @property/@method 标签（非源码声明）
	StartByte int
	EndByte   int
	NameStart int
	NameEnd   int
}

// FileIndex 是单个文件的符号表。
type FileIndex struct {
	URI       string
	Namespace string
	Imports   []parser.Use
	Globals   []parser.GlobalConst
	Entries   []Entry
	// ID 是工作区为稳定标识本文件而分配的 fileID（AddFile 时写入；0=未挂载）。
	ID uint32 `json:"-"`
	// refTerms 是本文件出现过的 distinct term（intern 后的独立小串），供 RemoveFile/IndexRefs
	// 精确剔除全局词表里属于本文件的 postings。不持久化、不锚定 src。见 refs.go。
	refTerms []string
	// Classes 按限定名索引本文件里的类，便于同文件快速查。
	Classes map[string]*ClassInfo
	// TableSites 是本文件的静态落表位点原始事实（docs/spec-table-usage-sites.md §1.5）：
	// factory/`->table`/SQL 表位三类写法在索引期由状态机扫描收集（注释/HTML/插值不产位点），
	// 前缀与驼峰还原在查询期做（"索引存事实，查询算闭包"，沿袭切片 8 §2.2 口径）。
	TableSites []TableSite
}

// ClassInfo 聚合一个类的自有成员 + @property/@method 合成成员，供继承合并复用。
type ClassInfo struct {
	Name       string
	Qualified  string
	Extends    []string
	Implements []string
	Doc        string
	URI        string
	NameStart  int // 类名字符串在源中的起止（definition 跳转用）
	NameEnd    int
	Properties []Entry // 声明的 property + @property 合成
	Methods    []Entry // 声明的 method + @method 合成
	Consts     []Entry
	TraitNames []string // class 内 use TraitName（继承合并用）
	ByFile     bool     // 是否在本文件有真实声明
	// Table/TrueTable 是声明的 $tableName/$trueTableName **字符串字面量**
	// （docs/spec-table-ownership-index §2.1 方案 A）。空串＝未声明或声明为 ''；
	// 继承**不物化**到子类（§2.2 末条），家族展开在查询期做。
	// 不建 byTable 反向 map（§2.1 方案 B 被否）：查询是 AllClasses() 线性扫，
	// 内存治理两条线（spec-resident-memory-slimming / spec-index-persistence-memory）不受本片影响。
	Table     string
	TrueTable string
}

// NewFileIndex 建一个仅含 uri 的空单文件索引（无 AST），供 postings 与 AST 无关的按需/降级路径用。
func NewFileIndex(uri string) *FileIndex {
	return &FileIndex{URI: uri, Classes: map[string]*ClassInfo{}}
}

// BuildFile 把 parser.File 编成单文件索引，并把 docblock 的 @property/@method
// 合成为类成员（E6→E1 的输入）。
func BuildFile(uri string, f *parser.File) *FileIndex {
	src := f.Src()
	fi := &FileIndex{
		URI:       uri,
		Namespace: f.Namespace,
		Imports:   f.Imports,
		Globals:   f.Globals,
		Classes:   map[string]*ClassInfo{},
	}
	for _, d := range f.Decls {
		qual := qualify(f.Namespace, d.Name)
		retType := d.Return
		if d.Kind == "function" && retType == "" && d.Doc != "" {
			retType = returnFromDoc(d.Doc)
		}
		if d.Kind == "function" && retType == "" {
			retType = inferBodyReturn(src, d.StartByte, d.EndByte)
		}
		var funcParams string
		if d.Kind == "function" {
			funcParams = paramsSig(d.Params)
		}
		fi.Entries = append(fi.Entries, Entry{
			Kind: d.Kind, Name: d.Name, Qualified: qual,
			Type: retType, Params: funcParams, Doc: doc.Summary(d.Doc), URI: uri,
			StartByte: d.StartByte, EndByte: d.EndByte,
			NameStart: d.NameStart, NameEnd: d.NameEnd,
		})
		if isTypeKind(d.Kind) {
			ci := &ClassInfo{
				Name: d.Name, Qualified: qual, Extends: d.Extends,
				Implements: d.Implements, Doc: doc.Summary(d.Doc), URI: uri, ByFile: true,
				NameStart: d.NameStart, NameEnd: d.NameEnd,
				TraitNames: d.Traits,
			}
			// 真实成员
			for _, m := range d.Members {
				e := Entry{
					Kind: m.Kind, Name: m.Name, Parent: d.Name, Qualified: qual,
					Doc: doc.Summary(m.Doc), URI: uri,
					StartByte: m.StartByte, EndByte: m.EndByte,
					NameStart: m.NameStart, NameEnd: m.NameEnd,
				}
				switch m.Kind {
				case "property":
					e.Type = m.Type
					if e.Type == "" && m.Doc != "" {
						e.Type = typeFromVarDoc(m.Doc, m.Name)
					}
					// 表归属事实（spec-table-ownership-index §2.2）：只在真实成员循环里提，
					// synthFromDoc 的 @property 注解结构上走不到这里（注解没有值）。
					if naiveTableScan {
						scanTableDecls(src, d.StartByte, d.EndByte, ci)
					} else {
						extractTableDecl(src, m, ci)
					}
					ci.Properties = append(ci.Properties, e)
				case "method":
					e.Type = m.Return
					e.Params = paramsSig(m.Params)
					if e.Type == "" && m.Doc != "" {
						e.Type = returnFromDoc(m.Doc)
					}
					if e.Type == "" {
						e.Type = inferBodyReturn(src, m.StartByte, m.EndByte)
					}
					ci.Methods = append(ci.Methods, e)
				case "const":
					ci.Consts = append(ci.Consts, e)
				}
				fi.Entries = append(fi.Entries, e)
			}
			// docblock 合成成员
			fi.Entries = append(fi.Entries, synthFromDoc(uri, qual, d.Name, d.Doc, src, ci)...)
			fi.Classes[qual] = ci
		}
	}
	for _, g := range f.Globals {
		fi.Entries = append(fi.Entries, Entry{
			Kind: "const", Name: g.Name, Qualified: qualify(f.Namespace, g.Name),
			URI: uri, StartByte: g.StartByte, EndByte: g.EndByte,
			NameStart: g.StartByte, NameEnd: g.EndByte,
		})
	}
	fi.TableSites = scanTableSites(src, f)
	return fi
}

// naiveTableScan 恒 false。它不是开关位而是**负控锚**：
// testdata/agent/results/2026-12-18-table-index/negative-controls-table.py 把它翻真，
// 就得到"从源码正则扫 `$tableName = '...'`"的历史误实现（spec-table-ownership-index §5.2
// table-local-var-not-indexed 的靶：朴素扫描会把注释行与方法体局部赋值一并误收）。
const naiveTableScan = false

// extractTableDecl 索引期提取 `$tableName`/`$trueTableName` 的字面量声明值（§2.2 口径写死）：
//   - 只认这两个属性名（含前导 `$`），不做前缀/模糊匹配；`$name`/`$table`/`$tablePrefix` 一律不收
//     （§1.2 的 Agency 反例：驼峰化与表归属没有可逆关系）；
//   - 只认从属性名末尾直接跟 `= '...'` / `= "..."` 的单段字面量，拼接/常量/函数调用右值不存（§2.3 严度）；
//   - 空串等于没声明：存 ""（与"未声明"同值，无哨兵）——框架基类 `protected $tableName = ”;`
//     不得成为查询面上最热的键。注意这条 `v != ""` 守卫在**存储面是等价的**（零值本就是 ""），
//     可断言的半边在查询出口的空串短路（lsp/table.go），已由用例 table-exit-empty-returns-absent 钉住。
func extractTableDecl(src []byte, m parser.Member, ci *ClassInfo) {
	var dst *string
	switch m.Name {
	case "$tableName":
		dst = &ci.Table
	case "$trueTableName":
		dst = &ci.TrueTable
	default:
		return
	}
	if v, ok := stringPropValue(src, m.NameEnd, m.EndByte); ok && v != "" {
		*dst = v
	}
}

// stringPropValue 从属性名末尾向右取 `= '<lit>';` 的字面量内容（不含引号）。
// 与 hover 期 semantic.declDefault 同源不同口径：那边要展示原文（含引号、接受任意右值），
// 这里只认单段字符串字面量且要求右值后只剩空白/`;`——"索引里每个值都是字面量"是本片的不变量。
// 不 import semantic：index 是 semantic 的被依赖方，反向调用成环（§2.3 编译约束）。
func stringPropValue(src []byte, from, until int) (string, bool) {
	if from < 0 || until <= from {
		return "", false
	}
	if until > len(src) {
		until = len(src)
	}
	rest := src[from:until]
	i := 0
	skipWS := func() {
		for i < len(rest) && (rest[i] == ' ' || rest[i] == '\t' || rest[i] == '\n' || rest[i] == '\r') {
			i++
		}
	}
	skipWS()
	if i >= len(rest) || rest[i] != '=' {
		return "", false // 无默认值 / `==` 比较等形状从属性名起锚就不成立
	}
	if i+1 < len(rest) && (rest[i+1] == '=' || rest[i+1] == '>') {
		return "", false
	}
	i++
	skipWS()
	if i >= len(rest) || (rest[i] != '\'' && rest[i] != '"') {
		return "", false // 右值不是字符串字面量：null/数组/常量/self::X.'y' 拼接全在这被拒
	}
	q := rest[i]
	start := i + 1
	i = start
	for i < len(rest) && rest[i] != q {
		if rest[i] == '\n' {
			return "", false // 跨行＝不是单段字面量
		}
		if rest[i] == '\\' && i+1 < len(rest) {
			i += 2
			continue
		}
		i++
	}
	if i >= len(rest) {
		return "", false // 引号未闭合
	}
	v := string(rest[start:i])
	i++
	for i < len(rest) && rest[i] != ';' {
		if rest[i] == ' ' || rest[i] == '\t' || rest[i] == '\n' || rest[i] == '\r' {
			i++
			continue
		}
		return "", false // 闭引号与 `;` 之间还有别的（拼接 `.`, 逗号多声明等）⇒ 整条不存
	}
	return v, true
}

// scanTableDecls 是 naiveTableScan 的朴素替身：在**类体源码文本**上 indexOf `$x = '...'`，
// 不区分属性声明、方法体局部赋值、注释行，后写覆盖先写。正常路径永不执行（结构死支路），
// 仅负控脚本翻真后用来证明 table-local-var-not-indexed / table-exit-declaring-class 会红。
func scanTableDecls(src []byte, lo, hi int, ci *ClassInfo) {
	if lo < 0 {
		lo = 0
	}
	if hi > len(src) {
		hi = len(src)
	}
	seg := string(src[lo:hi])
	pick := func(name string, dst *string) {
		i := 0
		for {
			k := strings.Index(seg[i:], name+" = '")
			if k < 0 {
				return
			}
			k += i + len(name) + len(" = '")
			e := strings.IndexByte(seg[k:], '\'')
			if e < 0 {
				return
			}
			*dst = seg[k : k+e]
			i = k + e + 1
		}
	}
	pick("$tableName", &ci.Table)
	pick("$trueTableName", &ci.TrueTable)
}

// synthFromDoc 抽 docblock 里的 @property/@method，合成成员。
// 通过 block 在源中的位置定位每条注解行的字节偏移，使 definition 能跳到注解行本身。
func synthFromDoc(uri, qual, clsName, block string, src []byte, ci *ClassInfo) []Entry {
	if block == "" {
		return nil
	}
	blockStart := -1
	if len(src) > 0 {
		blockStart = strings.Index(string(src), block)
	}
	var out []Entry
	L := doc.Extract(block)
	for _, p := range L.Properties {
		e := Entry{
			Kind: "property", Name: p.Name, Parent: clsName, Qualified: qual,
			Type: p.Type, Doc: p.Desc, URI: uri, Synthetic: true,
		}
		if st, en, ok := annoLineOff(block, blockStart, "@"+p.Kind, p.Name); ok {
			e.StartByte, e.NameStart, e.EndByte, e.NameEnd = st, st, en, en
		}
		ci.Properties = append(ci.Properties, e)
		out = append(out, e)
	}
	for _, m := range L.Methods {
		e := Entry{
			Kind: "method", Name: m.Name, Parent: clsName, Qualified: qual,
			Type: m.Ret, Doc: m.Desc, URI: uri, Synthetic: true, Params: m.Args,
		}
		if st, en, ok := annoLineOff(block, blockStart, "@method", m.Name); ok {
			e.StartByte, e.NameStart, e.EndByte, e.NameEnd = st, st, en, en
		}
		ci.Methods = append(ci.Methods, e)
		out = append(out, e)
	}
	return out
}

// annoLineOff 在 block 中找同时含 tagPrefix 和 name 的注解行，返回该行在源中的 [start,end)。
// blockStart<0（block 不在 src 中）时放弃定位。
func annoLineOff(block string, blockStart int, tagPrefix, name string) (start, end int, ok bool) {
	if blockStart < 0 {
		return 0, 0, false
	}
	off := 0
	for _, ln := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "*") {
			trimmed = strings.TrimSpace(trimmed[1:])
		}
		if strings.HasPrefix(trimmed, tagPrefix) && strings.Contains(trimmed, name) {
			gs := blockStart + off
			for gs-blockStart < len(ln) && (block[gs-blockStart] == ' ' || block[gs-blockStart] == '\t' || block[gs-blockStart] == '*') {
				gs++
			}
			ge := blockStart + off + len(strings.TrimRight(ln, " \t\r"))
			return gs, ge, true
		}
		off += len(ln) + 1
	}
	return 0, 0, false
}

// paramsSig 拼方法形参签名（`$a, Type $b`），供 signatureHelp 展示。
func paramsSig(ps []parser.Param) string {
	if len(ps) == 0 {
		return ""
	}
	var parts []string
	for _, p := range ps {
		name := p.Name
		if name == "" {
			name = "$"
		}
		if p.Type != "" {
			parts = append(parts, p.Type+" "+name)
		} else {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, ", ")
}

func qualify(ns, name string) string {
	if ns == "" {
		return name
	}
	return ns + "\\" + name
}

func isTypeKind(k string) bool {
	switch k {
	case "class", "interface", "trait", "enum":
		return true
	}
	return false
}

// typeFromVarDoc 从 docblock 的 @var 里取匹配属性名的类型。
// 兼容两种写法：`@var int`（属性内联，无变量名）与 `@var int $count`。
func typeFromVarDoc(block, name string) string {
	for _, raw := range strings.Split(block, "\n") {
		t := strings.Trim(raw, " \t\r/*")
		if !strings.HasPrefix(t, "@var") {
			continue
		}
		f := strings.Fields(t)
		if len(f) < 2 {
			continue
		}
		// f[1] 一定是类型；若有 f[2] 且像变量名则需匹配
		if len(f) >= 3 && strings.HasPrefix(f[2], "$") {
			if f[2] == name || strings.TrimPrefix(f[2], "$") == strings.TrimPrefix(name, "$") {
				return f[1]
			}
			continue
		}
		return f[1]
	}
	// 退回首条 @property（类级）
	L := doc.Extract(block)
	if len(L.Vars) == 1 {
		return L.Vars[0].Type
	}
	return ""
}

// returnFromDoc 取 @return 的类型。
func returnFromDoc(block string) string {
	L := doc.Extract(block)
	if len(L.Returns) > 0 {
		return L.Returns[0].Type
	}
	return ""
}

// ShortName 取限定名的最后一段。
func ShortName(qual string) string {
	if i := strings.LastIndexByte(qual, '\\'); i >= 0 {
		return qual[i+1:]
	}
	return qual
}
