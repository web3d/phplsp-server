package index

import (
	"path/filepath"
	"sort"
	"strings"
)

// Workspace 是 S3 跨文件索引：类/函数/常量的全局视图 + 继承合并。
type Workspace struct {
	Files     map[string]*FileIndex   // uri -> 单文件索引
	byClass   map[string]*ClassInfo   // 限定名 -> 类
	byFunc    map[string][]Entry      // 限定名 -> 函数声明（可多处，取首个）
	byConst   map[string]Entry        // 限定名 -> 常量
	byShort   map[string][]*ClassInfo // 短名 -> 类（别名/命名空间解析用）
	byShortCI map[string][]*ClassInfo // 小写短名 -> 类（PHP 类名大小写不敏感）
	Version   int

	// 倒排词索引（切片 D）：全局词表 + fileID 双向映射。见 refs.go。
	terms   map[string][]posting // intern 后 term -> 升序 postings（跨全部文件）
	idByURI map[string]uint32    // uri -> fileID（0 保留为「未分配」）
	uriByID []string             // fileID -> uri（下标 0 空置）
	nextID  uint32
}

const IDXVersion = 6 // v2: Entry.Doc 摘要化；v3: per-file Refs；v4: Refs 上收为工作区级全局词表（见 docs/spec-resident-memory-slimming.md）；v5: ClassInfo.Table/TrueTable 表归属事实（见 docs/spec-table-ownership-index.md §5.1）；v6: FileIndex.TableSites 落表位点事实（见 docs/spec-table-usage-sites.md §1.5）

func New() *Workspace {
	return &Workspace{
		Files:     map[string]*FileIndex{},
		byClass:   map[string]*ClassInfo{},
		byFunc:    map[string][]Entry{},
		byConst:   map[string]Entry{},
		byShort:   map[string][]*ClassInfo{},
		byShortCI: map[string][]*ClassInfo{},
		terms:     map[string][]posting{},
		idByURI:   map[string]uint32{},
		uriByID:   []string{""},
		Version:   IDXVersion,
	}
}

// fileID 取（或分配）某 uri 的稳定 fileID，供倒排 postings 引用。
func (w *Workspace) fileID(uri string) uint32 {
	if id, ok := w.idByURI[uri]; ok {
		return id
	}
	w.nextID++
	id := w.nextID
	w.idByURI[uri] = id
	w.uriByID = append(w.uriByID, uri)
	return id
}

// AddFile 把一个单文件索引进工作区，并分配其 fileID。
// 倒排 postings 不在此建（需 src），由调用方随后 Workspace.IndexRefs 填充。
func (w *Workspace) AddFile(fi *FileIndex) {
	fi.ID = w.fileID(fi.URI)
	w.Files[fi.URI] = fi
	for _, ci := range fi.Classes {
		w.byClass[ci.Qualified] = ci
		w.byShort[ci.Name] = append(w.byShort[ci.Name], ci)
		lc := strings.ToLower(ci.Name)
		if !hasClass(w.byShortCI[lc], ci) {
			w.byShortCI[lc] = append(w.byShortCI[lc], ci)
		}
	}
	for _, e := range fi.Entries {
		switch e.Kind {
		case "function":
			w.byFunc[e.Qualified] = append(w.byFunc[e.Qualified], e)
		case "const":
			w.byConst[e.Qualified] = e
		}
	}
}

// RemoveFile 从工作区剔除某文件（增量重索引前置），含其倒排 postings。
func (w *Workspace) RemoveFile(uri string) {
	fi, ok := w.Files[uri]
	if !ok {
		return
	}
	w.purgeRefs(fi)
	if id, has := w.idByURI[uri]; has {
		delete(w.idByURI, uri)
		if int(id) < len(w.uriByID) {
			w.uriByID[id] = "" // 断开，防止陈旧 fileID 反查到已删 uri
		}
	}
	for _, ci := range fi.Classes {
		delete(w.byClass, ci.Qualified)
		w.byShort[ci.Name] = removeClass(w.byShort[ci.Name], ci)
		lc := strings.ToLower(ci.Name)
		w.byShortCI[lc] = removeClass(w.byShortCI[lc], ci)
		if len(w.byShortCI[lc]) == 0 {
			delete(w.byShortCI, lc)
		}
	}
	for _, e := range fi.Entries {
		switch e.Kind {
		case "function":
			w.byFunc[e.Qualified] = removeEntry(w.byFunc[e.Qualified], uri)
			if len(w.byFunc[e.Qualified]) == 0 {
				delete(w.byFunc, e.Qualified)
			}
		case "const":
			delete(w.byConst, e.Qualified)
		}
	}
	delete(w.Files, uri)
}

// ClassCount 返回已索引类数量（冒烟/断言用）。
func (w *Workspace) ClassCount() int { return len(w.byClass) }

// AllClasses 返回全部已索引类（implementation 反查用）。
func (w *Workspace) AllClasses() []*ClassInfo {
	out := make([]*ClassInfo, 0, len(w.byClass))
	for _, ci := range w.byClass {
		out = append(out, ci)
	}
	return out
}

// FuncNames 返回全部函数限定名（排序，便于快照/补全兜底）。
func (w *Workspace) FuncNames() []string {
	out := make([]string, 0, len(w.byFunc))
	for k := range w.byFunc {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// AllFuncs 返回每个函数限定名的首个声明 Entry（补全用短名 e.Name）。
func (w *Workspace) AllFuncs() []Entry {
	out := make([]Entry, 0, len(w.byFunc))
	for _, ents := range w.byFunc {
		if len(ents) > 0 {
			out = append(out, ents[0])
		}
	}
	return out
}

// scopeKeys 按 PHP 作用域规则为一个函数/常量名排出候选限定 key（高优先在前）：
//   - 前导 `\` 视为绝对名，去 `\` 后唯一命中，不回退。
//   - 否则（非限定或限定相对名）：当前命名空间 key 优先，miss 后回退全局裸名 key。
//
// 索引里的 key 由 qualify(ns,name) 生成（无前置 `\`），故此处 key 也不带前导 `\`。
func scopeKeys(fi *FileIndex, name string) []string {
	if name == "" {
		return nil
	}
	if strings.HasPrefix(name, "\\") {
		return []string{strings.TrimPrefix(name, "\\")}
	}
	ns := ""
	if fi != nil {
		ns = fi.Namespace
	}
	if ns == "" {
		return []string{name}
	}
	return []string{ns + "\\" + name, name}
}

// LookupFuncScoped 依 PHP 作用域顺序（当前 ns → 全局）查函数声明。
func (w *Workspace) LookupFuncScoped(fi *FileIndex, name string) ([]Entry, bool) {
	for _, k := range scopeKeys(fi, name) {
		if ents, ok := w.byFunc[k]; ok && len(ents) > 0 {
			return ents, true
		}
	}
	return nil, false
}

// LookupConstScoped 依 PHP 作用域顺序（当前 ns → 全局）查常量。
func (w *Workspace) LookupConstScoped(fi *FileIndex, name string) (Entry, bool) {
	for _, k := range scopeKeys(fi, name) {
		if e, ok := w.byConst[k]; ok {
			return e, true
		}
	}
	return Entry{}, false
}

// LookupClass 精确按限定名查类。
func (w *Workspace) LookupClass(qual string) *ClassInfo {
	if ci, ok := w.byClass[qual]; ok {
		return ci
	}
	// 全局回退（leading-`\` 归一后可能已带命名空间或为空）
	if ci, ok := w.byClass[strings.TrimPrefix(qual, "\\")]; ok {
		return ci
	}
	return nil
}

// ClassesByShortLower 按小写短名取候选类（PHP 类名大小写不敏感）。
// 供 `$/phpls/table` 的 D() 名字还原链（docs/spec-table-usage-sites.md §3.3）使用；
// 是否"唯一命中"由调用方判定，这里不猜。
func (w *Workspace) ClassesByShortLower(lower string) []*ClassInfo {
	return w.byShortCI[lower]
}

// ResolveTypeName 依据当前文件的命名空间 + use 导入，把一个可能为短名的类型解析为类。
func (w *Workspace) ResolveTypeName(fi *FileIndex, name string) *ClassInfo {
	if name == "" {
		return nil
	}
	name = strings.TrimPrefix(name, "\\")
	// 限定名直查
	if ci, ok := w.byClass[name]; ok {
		return ci
	}
	// use 别名映射
	if fi != nil {
		for _, u := range fi.Imports {
			if u.Kind != "normal" {
				continue
			}
			for _, full := range u.Names {
				alias := u.Alias
				if alias == "" {
					alias = ShortName(full)
				}
				if alias == name {
					if ci, ok := w.byClass[full]; ok {
						return ci
					}
				}
			}
		}
	}
	// 当前命名空间下同名
	if fi != nil {
		if ci, ok := w.byClass[qualify(fi.Namespace, name)]; ok {
			return ci
		}
	}
	// 短名唯一命中
	if list := w.byShort[ShortName(name)]; len(list) == 1 {
		return list[0]
	}
	// 大小写不敏感短名回退（PHP 类名不区分大小写，如小写 cookie:: 指向 class Cookie）
	if list := w.byShortCI[strings.ToLower(ShortName(name))]; len(list) == 1 {
		return list[0]
	}
	// 内置类（S10）尚未加载，返回 nil
	return nil
}

// ClassView 是继承合并后的成员视图（含祖先 @property/@method）。
type ClassView struct {
	Info       *ClassInfo
	Properties []Entry
	Methods    []Entry
	Consts     []Entry
}

// Merge 沿 extends/implements/trait 链合并成员，own-first，去重，环路保护。
func (w *Workspace) Merge(fi *FileIndex, root *ClassInfo) *ClassView {
	v := &ClassView{Info: root}
	seenClass := map[string]bool{}
	seenProp := map[string]bool{}
	seenMeth := map[string]bool{}
	seenConst := map[string]bool{}

	var walk func(ci *ClassInfo)
	walk = func(ci *ClassInfo) {
		if ci == nil || seenClass[ci.Qualified] {
			return
		}
		seenClass[ci.Qualified] = true
		for _, p := range ci.Properties {
			if !seenProp[p.Name] {
				seenProp[p.Name] = true
				v.Properties = append(v.Properties, p)
			}
		}
		for _, m := range ci.Methods {
			if !seenMeth[m.Name] {
				seenMeth[m.Name] = true
				v.Methods = append(v.Methods, m)
			}
		}
		for _, c := range ci.Consts {
			if !seenConst[c.Name] {
				seenConst[c.Name] = true
				v.Consts = append(v.Consts, c)
			}
		}
		// 父类优先合并（PHP 成员解析：自身 > 父类 > 接口/trait 的默认实现顺序在此简化为广度追加）
		parentFi := w.fileOf(ci)
		for _, ext := range ci.Extends {
			if pc := w.ResolveTypeName(parentFi, ext); pc != nil {
				walk(pc)
			}
		}
		for _, impl := range ci.Implements {
			if ic := w.ResolveTypeName(parentFi, impl); ic != nil {
				walk(ic)
			}
		}
		for _, tr := range ci.TraitNames {
			if tc := w.ResolveTypeName(parentFi, tr); tc != nil {
				walk(tc)
			}
		}
	}
	walk(root)
	return v
}

func (w *Workspace) fileOf(ci *ClassInfo) *FileIndex {
	if fi, ok := w.Files[ci.URI]; ok {
		return fi
	}
	return nil
}

func hasClass(xs []*ClassInfo, want *ClassInfo) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func removeClass(xs []*ClassInfo, drop *ClassInfo) []*ClassInfo {
	out := xs[:0]
	for _, x := range xs {
		if x != drop {
			out = append(out, x)
		}
	}
	return out
}

func removeEntry(xs []Entry, uri string) []Entry {
	out := xs[:0]
	for _, x := range xs {
		if x.URI != uri {
			out = append(out, x)
		}
	}
	return out
}

// BaseName 供索引脚本使用（去掉目录，仅文件名）。
func BaseName(uri string) string { return filepath.Base(uri) }

// TermStats 返回倒排的词桶数与 (term,file) 条目总数，供诊断出口归因内存。
// 只读，不加锁：调用方是单连接的 LSP 服务循环。
func (w *Workspace) TermStats() (terms, postings int) {
	for _, v := range w.terms {
		terms++
		postings += len(v)
	}
	return terms, postings
}
