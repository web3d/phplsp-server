package lsp

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/web3d/phplsp-server/internal/index"
)

// 本文件实现 docs/spec-table-ownership-index.md §2.4：非标准只读出口 `$/phpls/table`。
//
// 表归属是**索引期事实**（ClassInfo.Table/TrueTable，index/file.go），这里只做查询面：
// 线性扫 AllClasses() 比对两个字段——§2.1 方案 A，刻意不建 byTable 反向 map。
// 1:N（如 legacy-cms 的 auth_group_access）是正常返回不是错误；空串查询必须回空集，
// 否则"最热的表"是没声明的 ""。铁律同 members：只读，不 ensureDoc、不回填索引。

// tableParams 是 $/phpls/table 的入参。
type tableParams struct {
	Table string `json:"table"`
	// WithFamily 打开 §1.5 的家族展开：declaredBy 除声明者外带上其全部后代
	// （"哪些类实例出来的东西落这张表"）。继承不物化进索引，闭包在查询期算。
	WithFamily bool `json:"withFamily"`
	Limit      int  `json:"limit"`
}

// tableClass 是一个宿主表名声明。行号 **1 基**、路径仓库相对（与 members 同口径）。
// via 区分命中的是逻辑表（tableName）还是物理表（trueTableName）——§1.3 的
// AdModel（tableName='ad' / trueTableName='cmf_ad'）说明这是两个问题，不能并键。
// tableName/trueTableName 把宿主两个声明值都带上：§5.2 的 table-exit-declaring-class
// 靠这个在**一次**查询里同时钉住两条提取都跑了（一次请求只能查一个表名）。
type tableClass struct {
	Host       string `json:"host"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Via        string `json:"via"`
	Table      string `json:"tableName,omitempty"`
	TrueTable  string `json:"trueTableName,omitempty"`
	FirstParty bool   `json:"firstParty"`
	// DeclaredBy 继承面（§2.4）：声明者自身 inherited=false；withFamily=true 时追加后代 inherited=true。
	// 恒为非 nil（`[]` 不是 `null`，§3.1 空值口径）。
	DeclaredBy []tableDecl `json:"declaredBy"`
}

type tableDecl struct {
	Host      string `json:"host"`
	File      string `json:"file"`
	Inherited bool   `json:"inherited"`
}

type tableResult struct {
	Query     string       `json:"query"`
	LineBase  int          `json:"lineBase"`
	Total     int          `json:"total"`
	Truncated bool         `json:"truncated"`
	Classes   []tableClass `json:"classes"`
	// 落表位点面（docs/spec-table-usage-sites.md §2）：classes 语义一字不动，
	// sites 是新增平级段——空集必须是 [] 不是 null（§3.1 空值口径同 members）。
	SitesTotal     int         `json:"sitesTotal"`
	SitesTruncated bool        `json:"sitesTruncated"`
	Sites          []tableSite `json:"sites"`
	// consts 段（P6 框架规则层第一片的出口接进，`internal/index/const_tables.go`）：
	// 禅道式 `define('TABLE_STORY', 前缀拼接)` 的表归属，classes/sites 两条既有通道对它整轴失明。
	// 与 classes/sites **平级**，不改任何既有字段语义（docs/spec-table-usage-sites.md §2 红线）。
	// 两阶段计数+截断与 sites 同款；排序 name → file → line（docs/spec-impact-exit.md §8.3 同法）。
	ConstsTotal     int          `json:"constsTotal"`
	ConstsTruncated bool         `json:"constsTruncated"`
	Consts          []tableConst `json:"consts"`
	// EmptyReason 是空答归因（docs/spec-empty-answer-reasons.md §2）：**只新增的可选键**，
	// 有结果时一律缺席（既有响应的字节面不变，§2 规则 3）。取值封闭集，写入只经 `writeEmptyReason`。
	// 放在结构体末尾是为了不打乱既有键的序列化次序（encoding/json 按声明序输出）。
	EmptyReason string `json:"emptyReason,omitempty"`
}

// tableSite 是一个静态可判定的落表位点（响应面）。line **1 基**、file 仓库相对（同 classes）。
// kind ∈ declaration/factory/table/sql；basis ∈ anchor/family/fail-open（判据 §3.4，
// fail-open = 句柄/约定推定，聚合闭合集只取 anchor|family）；via 说明 resolved 来路
// （literal/normalize/model/explicit/inherit）。
type tableSite struct {
	File       string `json:"file"`
	Line       int    `json:"line"`
	Kind       string `json:"kind"`
	Func       string `json:"func,omitempty"`
	Name       string `json:"name"`
	Resolved   string `json:"resolved"`
	Basis      string `json:"basis"`
	Via        string `json:"via,omitempty"`
	Host       string `json:"host,omitempty"`
	FirstParty bool   `json:"firstParty"`
	// pending 是继承位点的后代限定名：行号/依赖标记留到截断后的阶段二再定位
	// （spec §2"计算上限不只输出上限"——被截掉的条目不付 doc 读取的成本）。
	pending string `json:"-"`
}

// tableConst 是一条"表名常量"归属命中（响应面）。line **1 基**、file 仓库相对（同 classes/sites）。
// state 只可能是 literal|prefixed——runtime/not_table 永不命中（见 tableConstMatches）。
// **前缀未知时 `table` 原样回显占位形 `{prefix}story`**：出口绝不凭空造 `zt_story`
// （index/const_tables.go 选 ASCII 花括号占位的理由就是"MySQL 表名字符集不含 `{`"，
// 读端可自行检测占位并决定退化成 LIKE '%story' 还是原样展示）。
type tableConst struct {
	Name      string `json:"name"`
	Table     string `json:"table"`
	Logical   string `json:"logical,omitempty"`
	File      string `json:"file"`
	Line      int    `json:"line"`
	State     string `json:"state"`
	PrefixSrc string `json:"prefixSrc,omitempty"`
	// ReferencedBy 是把该常量当表名引用的位点（恒为 []，不是 null——同 sites 空值口径）。
	ReferencedBy []tableConstRef `json:"referencedBy"`
}

// tableConstRef 是一处常量表名引用。via 记调用头：`from` / `update` / `insert`（全局函数形），
// 方法形带箭头 `->from`；接收者词恰为 `dao` 时回显完整 `dao->from`（禅道 DAO 的典型形状，
// 读端可据此区分 DAO 链与同名方法）。
type tableConstRef struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Via  string `json:"via"`
}

func (s *Server) onTable(p json.RawMessage) (any, error) {
	var tp tableParams
	if err := json.Unmarshal(p, &tp); err != nil {
		return nil, err
	}
	res := tableResult{Query: tp.Table, LineBase: 1, Classes: []tableClass{}, Sites: []tableSite{}, Consts: []tableConst{}}
	// 空答归因的**诊断**在入口就算好（与回答空不空无关）：探针会静默丢掉白名单外的顶层键
	// （AB-PROTOCOL 第 18 条①），跨仓实测 7 例坏输入里 6 例就是这么变成静默空答的。
	// 落不落键、多个诊断谁赢，全部交给 `writeEmptyReason`（§5 唯一入口）。
	unknownKeys := emptyUnknownKeysReason(p, tableParamKeys...)
	q := strings.TrimSpace(tp.Table)
	if q == "" {
		// §2.2 空串＝无归属。这条短路是"空串过滤"里**可断言**的那一半
		// （存储面 v != "" 守卫对零值字段是等价变异）；用例 table-exit-empty-returns-absent 钉它。
		// 归因：先记 unknown-keys，再记 empty-param（§2 表第二行，此前完全静默）。
		writeEmptyReason(&res.EmptyReason, 0, unknownKeys)
		writeEmptyReason(&res.EmptyReason, 0, reasonEmptyParam)
		return res, nil
	}
	limit := tp.Limit
	if limit <= 0 {
		limit = symbolResultCap
	}
	rs := s.newRefSession()
	defer rs.close()
	for _, ci := range s.ws.AllClasses() {
		via := ""
		switch {
		case ci.Table == q:
			via = "tableName"
		case ci.TrueTable == q:
			via = "trueTableName"
		default:
			continue
		}
		it := tableClass{
			Host: ci.Qualified, File: s.relPath(ci.URI), Via: via,
			Table: ci.Table, TrueTable: ci.TrueTable,
			FirstParty: !isDependencyURI(ci.URI),
			Line:       s.tableDeclLine(ci, via),
		}
		it.DeclaredBy = s.tableDeclaredBy(rs, ci, tp.WithFamily)
		res.Classes = append(res.Classes, it)
	}
	// 确定性排序（§3.5 同法）：宿主限定名大小写不敏感字典序，1:N 的 auth_group_access 双主靠这个稳定。
	sort.SliceStable(res.Classes, func(i, j int) bool {
		a, b := res.Classes[i], res.Classes[j]
		if ha, hb := strings.ToLower(a.Host), strings.ToLower(b.Host); ha != hb {
			return ha < hb
		}
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	res.Total = len(res.Classes)
	// sites 段在 classes 截断**之前**收集（declaration 合成要全量归属面），
	// 自身按同一 limit 计数+截断，sitesTotal 是截断前命中数（spec §2 两阶段）。
	res.SitesTotal, res.SitesTruncated, res.Sites = s.collectTableSites(q, tp.WithFamily, res.Classes, limit)
	// consts 段（禅道式表名常量通道，事实层 index/const_tables.go）：与 classes/sites **平级**的
	// 第三条归属通道，自身按同一 limit 两阶段计数+截断，排序 name → file → line。
	res.ConstsTotal, res.ConstsTruncated, res.Consts = s.collectTableConsts(q, limit)
	if res.Total > limit {
		res.Truncated = true
		res.Classes = res.Classes[:limit]
	}
	// 空答归因（验收 A1/A2/A3）：本出口的空只有一种成因——**两条归属通道**（宿主 `$tableName`/
	// `$trueTableName` 字面量 ∪ define 表名常量）都没把这张表还原出来，属**靶没还原出来**
	// （§2 表第四行），不是"没有引用"。
	// 诊断**无条件**交给唯一写入口（§5）：`sites`/`consts` 是与 `classes` 平级的证据段，
	// classes=0 而 sitesTotal/constsTotal>0 时回答并不空，由 `writeEmptyReason` 按住不落键（负控 N2 的靶）。
	// table 出口接了 consts 通道后**仍不产 `no-match`**：`no-match` 的前置是"靶已解析"
	// （§2 表第一行），而本出口的"靶解析"恰等于"归属通道命中"——两条通道都空只可能是"本仓没声明这张表"，
	// "扫完确认没有位点"那半句由 sites 面自己承担（有位点即回答非空、键缺席）。
	// 也不产 `scan-capped`：classes 线性扫索引、consts 是**不设文件上限**的线性扫源码
	// （collectTableConsts 触顶只体现在 constsTruncated，即"有结果"），都不会整次为空。
	answer := res.Total + res.SitesTotal + res.ConstsTotal
	writeEmptyReason(&res.EmptyReason, answer, unknownKeys)
	writeEmptyReason(&res.EmptyReason, answer, reasonTargetNotResolved)
	return res, nil
}

// —— consts 段：禅道式 `define('TABLE_X', 前缀拼接)` 的查询期通道 ——
//
// 事实层 `internal/index/const_tables.go`（commit f3b2e75）只提供**单文件纯函数**
// `ScanConstTables(src, f)`，索引格式与持久化一律没动 ⇒ 本段是查询期线性扫。
// 源码取值必须走 `s.docBytes(uri, s.docs[uri])`，与 impact 候选同一条坑（impact.go:229-233 取证）：
// evict 模式下扫描文件 `d.src==nil` 才现读磁盘，而**编辑器打开态的未保存改动只活在 d.src 里**，
// 直接读盘会拿旧字节静默算出"这张表不存在"。

// collectTableConsts 组装查询表 q 的表名常量命中。返回 (截断前命中数, 是否截断, 命中条目)。
// 两阶段沿用 sites 的纪律（spec-table-usage-sites §2"计算上限不只输出上限"）：
// 阶段一只做 O(1) 级的名字/形状比较并计数，排序截断到 limit 后**阶段二**才为留下的条目扫 referencedBy。
func (s *Server) collectTableConsts(q string, limit int) (int, bool, []tableConst) {
	out := []tableConst{}
	qL := strings.ToLower(strings.Trim(strings.TrimSpace(q), "`")) // 反引号查询形与 sql 位点同法（spec §3）
	if qL == "" {
		return 0, false, out
	}
	uris := s.sortedFileURIs()

	type constHit struct {
		e    index.ConstTable
		file string
	}
	var hits []constHit
	for _, uri := range uris {
		src := s.docBytes(uri, s.docs[uri])
		if len(src) == 0 || !tableConstHasDefine(src) {
			continue // 文件级快闸：没有 define 就不可能有本通道事实（形状/注释判定交给 Scan 的状态机）
		}
		for _, e := range index.ScanConstTables(src, nil) {
			if !tableConstMatches(qL, e) {
				continue
			}
			hits = append(hits, constHit{e: e, file: s.relPath(uri)})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { // 确定序（§8.3 同法）：name → file → line
		a, b := hits[i].e, hits[j].e
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if hits[i].file != hits[j].file {
			return hits[i].file < hits[j].file
		}
		return a.Line < b.Line
	})
	total := len(hits)
	truncated := false
	if total > limit {
		truncated = true
		hits = hits[:limit] // 被截掉的常量条目不付阶段二的引用扫描成本
	}

	names := make(map[string]bool, len(hits))
	for _, h := range hits {
		names[h.e.Name] = true
	}
	refs := s.tableConstRefs(names)
	for _, h := range hits {
		rb := refs[h.e.Name]
		if rb == nil {
			rb = []tableConstRef{} // 空值口径：referencedBy 恒为 []，不是 null
		}
		out = append(out, tableConst{
			Name: h.e.Name, Table: h.e.Table, Logical: h.e.Logical,
			File: h.file, Line: h.e.Line, State: string(h.e.State),
			PrefixSrc: h.e.PrefixSrc, ReferencedBy: rb,
		})
	}
	return total, truncated, out
}

// sortedFileURIs 把 workspace 的文件表摊成确定序：`range map` 是 Go 随机序，
// 一旦有条目触 limit，未排序的收集等于抽随机前缀（docs/spec-scan-caps.md §2 的实测教训）。
func (s *Server) sortedFileURIs() []string {
	uris := make([]string, 0, len(s.ws.Files))
	for uri := range s.ws.Files {
		uris = append(uris, uri)
	}
	sort.Strings(uris)
	return uris
}

// tableConstHasDefine 是文件级快闸：源码里出现过 define（大小写不敏感，PHP 函数名调用不敏感，
// 与 index/const_tables.go:strings.EqualFold 的口径对齐）。先走 bytes.Contains 快路，
// 不命中才逐字节慢扫（真实语料里 define 全小写，慢路只为极少数异形仓付费）。
func tableConstHasDefine(src []byte) bool {
	if bytes.Contains(src, []byte("define")) {
		return true
	}
	for i := 0; i+6 <= len(src); i++ {
		if src[i] != 'd' && src[i] != 'D' {
			continue
		}
		if strings.EqualFold(string(src[i:i+6]), "define") {
			return true
		}
	}
	return false
}

// tableConstMatches 判一条表名常量事实是否命中查询 qL（已 trim/strtolower/去反引号）。
// 三条命中通道，**一律不凭空造前缀名**：
//  1. 逻辑名精确：q=`story` 命中 `{prefix}story`（Logical=story）；
//  2. 物理名精确：q=`zt_const_user` 命中 literal；q=`{prefix}story` 也命中——
//     占位形**原样**可比（MySQL 表名字符集不含 `{`/`}`，占位串无歧义，见 index/const_tables.go:40-43）；
//  3. 后缀命中：q=`zt_story` 以 `_story` 结尾 ⇒ 逻辑名 story。前缀由查询方自带，
//     出口既不猜 `zt_`、也不把 `{prefix}` 展开成任何具体名（命中后回显仍是占位原样）。
//
// state 是硬闸：`runtime`（值依赖运行期）与 `not_table`（值不是表名）永不命中。
// 它们的 Table 本来就是 ""，但把"不可还原"写进判定式——将来事实层若给 runtime 填了候选名，
// 也不会漏进闭合集（宁欠不噪）。
func tableConstMatches(qL string, e index.ConstTable) bool {
	if e.State != index.ConstTableLiteral && e.State != index.ConstTablePrefixed {
		return false
	}
	tL := strings.ToLower(e.Table)
	if tL == "" {
		return false
	}
	if tL == qL {
		return true
	}
	if e.Logical == "" {
		return false
	}
	lL := strings.ToLower(e.Logical)
	return lL == qL || strings.HasSuffix(qL, "_"+lL)
}

// tableConstRefs 扫出 names 里每个常量作为表名的引用位点：name → 定序去重后的位点。
// 只对**含该名字面**的文件跑状态机（区分大小写：PHP define 常量名比较本身大小写敏感，
// 见 index.ResolveTableRef 注释），命中的文件才付扫描成本。
// 同名多处 define（`if(!defined(…)) define(…)` 条件加载）共享同一份引用清单——
// 运行期到底哪条生效是加载顺序问题，静态无从判定，位点按常量名归属比按声明文件归属诚实。
func (s *Server) tableConstRefs(names map[string]bool) map[string][]tableConstRef {
	refs := make(map[string][]tableConstRef, len(names))
	if len(names) == 0 {
		return refs
	}
	seen := make(map[string]bool, 64)
	for _, uri := range s.sortedFileURIs() {
		src := s.docBytes(uri, s.docs[uri])
		if len(src) == 0 {
			continue
		}
		need := false
		for n := range names {
			if bytes.Contains(src, []byte(n)) {
				need = true
				break
			}
		}
		if !need {
			continue
		}
		rel := s.relPath(uri)
		for _, h := range tableConstRefScan(src, names) {
			key := h.name + "\x00" + rel + "\x00" + strconv.Itoa(h.line) + "\x00" + h.via
			if seen[key] {
				continue // 同一行同一调用头重复出现不重复计（防噪；实测一行一次）
			}
			seen[key] = true
			refs[h.name] = append(refs[h.name], tableConstRef{File: rel, Line: h.line, Via: h.via})
		}
	}
	for _, list := range refs {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].File != list[j].File {
				return list[i].File < list[j].File
			}
			if list[i].Line != list[j].Line {
				return list[i].Line < list[j].Line
			}
			return list[i].Via < list[j].Via
		})
	}
	return refs
}

// tableConstHit 是引用扫描的一条原始命中（内部结构，不序列化）。
type tableConstHit struct {
	name string
	line int
	via  string
}

// tableConstRefScan 是 referencedBy 的查询期字节扫：单遍状态机 + 调用头回溯。
//
// 词法口径与同族 `index/const_tables.go` 刻意一致：PHP 行/块注释、`?>` 后的内联 HTML、
// 引号串、heredoc/nowdoc 体一律**不进认领**——`'$this->dao->from(TABLE_X)'` 是文本不是引用。
// 不重造 AST：AST 里没有字符串字面量节点（spec-table-ownership-index §1.1 同取证）。
//
// 已知的廉价扫描欠账：调用头回溯按括号计数、不吞字符串，故 `'a)'` 这类病态串可能让回溯找错 `(`；
// 找不到动词就自然不命中，方向上仍是宁欠不噪，不会造假位点。
func tableConstRefScan(src []byte, names map[string]bool) []tableConstHit {
	var out []tableConstHit
	n := len(src)
	i, line := 0, 1
	adv := func(to int) { // 不变式：游标停在第 line 行上；吞过 '\n' 才 +1（同 constScanner.advanceTo）
		if to > n {
			to = n
		}
		for p := i; p < to; p++ {
			if src[p] == '\n' {
				line++
			}
		}
		i = to
	}
	for i < n {
		c := src[i]
		switch {
		case c == '\n':
			adv(i + 1)
		case c == '?' && i+1 < n && src[i+1] == '>': // 出 PHP 态：内联 HTML 整段吞到下一个 `<?`
			adv(i + 2)
			for i < n {
				if src[i] == '<' && i+1 < n && src[i+1] == '?' {
					break
				}
				adv(i + 1)
			}
		case c == '/' && i+1 < n && src[i+1] == '/':
			j := i
			for j < n && src[j] != '\n' {
				j++
			}
			adv(j)
		case c == '#' && !(i+1 < n && src[i+1] == '['): // `#[` 是 PHP 8 属性组，不是注释
			j := i
			for j < n && src[j] != '\n' {
				j++
			}
			adv(j)
		case c == '/' && i+1 < n && src[i+1] == '*':
			j := i + 2
			for j+1 < n && !(src[j] == '*' && src[j+1] == '/') {
				j++
			}
			if j+1 < n {
				j += 2
			} else {
				j = n
			}
			adv(j)
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < n {
				if src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == c {
					j++
					break
				}
				j++
			}
			adv(j)
		case c == '<' && i+2 < n && src[i+1] == '<' && src[i+2] == '<':
			e := tableConstHeredocEnd(src, i)
			if e <= i {
				adv(i + 1)
				continue
			}
			adv(e)
		case isIdentStart(c) || c == '\\':
			w := i
			if c == '\\' {
				i++
			}
			for i < n && isIdentByte(src[i]) {
				i++
			}
			word := string(src[w:i])
			if names[word] {
				if via, ok := tableConstCallVerb(src, w); ok {
					out = append(out, tableConstHit{name: word, line: line, via: via})
				}
			}
		default:
			adv(i + 1)
		}
	}
	return out
}

// tableConstHeredocEnd 返回 heredoc/nowdoc 闭合标签行的行末（越过后交回主循环）；识别失败 -1。
// 与 index/const_tables.go:constHeredocEnd 同形（含 PHP 7.3 允许缩进结束标签）。
func tableConstHeredocEnd(src []byte, i int) int {
	n := len(src)
	j := i + 3
	for j < n && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	var quote byte
	if j < n && (src[j] == '\'' || src[j] == '"') {
		quote = src[j]
		j++
	}
	s := j
	for j < n && (isIdentByte(src[j]) || src[j] == '\\') {
		j++
	}
	id := string(src[s:j])
	if id == "" {
		return -1
	}
	if quote != 0 {
		if j >= n || src[j] != quote {
			return -1
		}
		j++
	}
	for j < n && src[j] != '\n' {
		j++
	}
	if j >= n {
		return -1
	}
	k := j + 1
	for k < n {
		ls := k
		for k < n && src[k] != '\n' {
			k++
		}
		trimmed := strings.TrimLeft(string(src[ls:k]), " \t")
		if strings.HasPrefix(trimmed, id) && (len(trimmed) == len(id) || !isIdentByte(trimmed[len(id)])) {
			return k
		}
		if k < n {
			k++
		}
	}
	return n
}

// tableConstCallVerb 从常量词首往回找**最近未配平的开括号**，再取该括号前的函数词：
// 词 ∈ {from, update, insert} 才算表名引用——`where(TABLE_X)`、`$a[TABLE_X]`、裸常量比较都不是落表。
func tableConstCallVerb(src []byte, at int) (string, bool) {
	depth := 0
	for j := at - 1; j >= 0; j-- {
		switch src[j] {
		case ')', ']', '}':
			depth++
		case '(', '[', '{':
			if depth > 0 {
				depth--
				continue
			}
			return tableConstVerbWord(src, j)
		}
	}
	return "", false
}

// tableConstVerbWord 取 `(` 之前的函数词并定 via：全局调用回动词本身，方法形回 `->from`，
// 接收者词恰为 dao 时回完整的 `dao->from`（禅道 DAO 的典型形状，读端可据此分 DAO 链与同名方法）。
func tableConstVerbWord(src []byte, paren int) (string, bool) {
	k := paren
	for k > 0 && tableConstSpace(src[k-1]) {
		k--
	}
	e := k
	for k > 0 && isIdentByte(src[k-1]) {
		k--
	}
	if k == e {
		return "", false
	}
	verb := strings.ToLower(string(src[k:e]))
	if verb != "from" && verb != "update" && verb != "insert" {
		return "", false
	}
	m := k
	for m > 0 && tableConstSpace(src[m-1]) {
		m--
	}
	if m >= 2 && ((src[m-1] == '>' && src[m-2] == '-') || (src[m-1] == ':' && src[m-2] == ':')) {
		q := m - 2
		for q > 0 && isIdentByte(src[q-1]) {
			q--
		}
		if recv := strings.ToLower(string(src[q : m-2])); recv == "dao" {
			return recv + "->" + verb, true
		}
		return "->" + verb, true
	}
	return verb, true
}

func tableConstSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// tableDeclLine 表名声明所在行（1 基）。取真实 property 条目；取不到退到类名行。
func (s *Server) tableDeclLine(ci *index.ClassInfo, via string) int {
	name := "$tableName"
	if via == "trueTableName" {
		name = "$trueTableName"
	}
	for _, p := range ci.Properties {
		if p.Name == name && !p.Synthetic {
			return s.bytePos(ci.URI, p.NameStart).Line + 1
		}
	}
	return s.bytePos(ci.URI, ci.NameStart).Line + 1
}

// tableDeclaredBy 继承面 = 声明者 ∪ 声明者的后代。家族遍历复用 refSession.family
// （classFamily：自身+全部祖先+全部后代，§2 红线 3"不新造第二套家族遍历"），
// 再减去祖先——祖先不继承子类声明的表，T4 要的恰是"Base\Order 的声明被 Model\Order 继承"方向。
func (s *Server) tableDeclaredBy(rs *refSession, owner *index.ClassInfo, withFamily bool) []tableDecl {
	out := []tableDecl{{Host: owner.Qualified, File: s.relPath(owner.URI)}}
	if !withFamily {
		return out
	}
	fam := rs.family(owner)
	anc := map[string]bool{}
	s.walkAncestors(owner, anc, 0) // 含 owner 自身
	for _, ci := range s.ws.AllClasses() {
		if anc[ci.Qualified] || !fam[ci.Qualified] {
			continue
		}
		out = append(out, tableDecl{Host: ci.Qualified, File: s.relPath(ci.URI), Inherited: true})
	}
	sort.SliceStable(out[1:], func(i, j int) bool {
		return strings.ToLower(out[i+1].Host) < strings.ToLower(out[j+1].Host)
	})
	return out
}
