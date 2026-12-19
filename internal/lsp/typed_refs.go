package lsp

import (
	"sort"
	"strings"
	"sync"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/parser"
	"github.com/web3d/phplsp-server/internal/semantic"
)

// 本文件实现 docs/spec-typed-member-refs.md 的查询侧三项：
// 惰性位点闸门（§3.1，见 semantic.InertPos）、关键字闸门（§3.2）、
// 成员引用的接收者类型过滤（§3.3）。
//
// 铁律（§4）：只读视图。不新建第二套索引、不调 ensureDoc、不临时写 postings——
// 需要某候选文件的 AST 时临时解析、用完即 Close，绝不回填 s.docs。

// 三个预算旋钮是包级 **var** 而非 const：fixture 规模造不出 2,000 条候选，
// 降额度才能把预算路径钉成可翻红的断言（docs/spec-typedref-budget.md §7 登记的口径）。
// 生产默认值就是下面这几个数，测试用 defer 还原。
var (
	// maxTypedRefCandidates 单次请求内"需要临时解析才判得了"的成员位点条数上限；
	// 超出的成员位点**保留**并标 basis=budget-unjudged（有界处理 + 逐条可见降级，
	// docs/spec-typedref-budget.md §2 方案 b）。旧口径是"候选总数超限即整查询放弃"，
	// 那恰恰让最高频的框架名（legacy-cms 上 `where` 3,585 条）拿到与裸 grep 同构的整词面。
	maxTypedRefCandidates = 2000
	// maxTypedRefFiles 单次请求内临时解析（candDoc 建 AST）的文件数上限：额度扣在
	// 真贵的那件事上，与整词面多大无关，故单查询延迟/峰值内存有上界。
	maxTypedRefFiles = 400
	// maxTypedRefClasses 类总数上限：超了连"后代闭包"都算不动，整体退回不过滤。
	// 这是**唯一**还能让 typedRefSkipped++ 的分支（口径见 spec-typedref-budget §4）。
	maxTypedRefClasses = 20000
)

const (
	// maxTypedRefDepth 祖先链遍历深度上限（环路另有 seen 保护）。
	maxTypedRefDepth = 12
)

// basis 取值（spec-agent-protocol-extensions §3.2.1）。这是判定过程的副产物，
// 不是稳定枚举承诺：客户端须按"未知取值＝无背书"保守处理（§7 风险 4）。
const (
	basisAnchor    = "anchor"     // 锚点自身恒保留，未经任何判定
	basisTyped     = "typed"      // 接收者类就是宿主类本身
	basisFamily    = "family"     // 接收者/声明宿主在宿主族内但是另一个类
	basisFailOpen  = "fail-open"  // 三条"保留但不判定"分支的合并口径（成因留在 $/phpls/stats）
	basisWholeWord = "whole-word" // 压根没进类型过滤：非成员位点旁路 / 变量与属性路径（预算用尽改标 budget-unjudged）
	// basisBudgetUnjudged 进了过滤器、是成员位点、但本次请求的解析额度已用尽 ⇒ 保留且**没判**。
	// 与 whole-word 的区别是口径诚实（spec-typedref-budget §3.1）：后者是"压根没进过滤"，
	// 前者是"进了过滤但没轮到"。两者都不是"族外"的证据。
	basisBudgetUnjudged = "budget-unjudged"
)

// refKeywordAt 判定某整词是否为 PHP 保留字（位置类查询在它上面无语义可答）。
// 只认全小写拼写：PHP 常量大小写敏感，`INT`/`List` 这类拼写可能是真符号。
// 词表取 semanticTokens 的 phpKeywords（NB 着色口径）再补 self/parent/标量类型词。
var (
	refKeywordOnce sync.Once
	refKeywordSet  map[string]bool
)

func refKeywordAt(word string) bool {
	if word != strings.ToLower(word) {
		return false
	}
	refKeywordOnce.Do(func() {
		refKeywordSet = make(map[string]bool, len(phpKeywords)+32)
		for k := range phpKeywords {
			refKeywordSet[k] = true
		}
		for _, k := range strings.Fields("self parent static true false null this " +
			"int float string bool void object iterable mixed never") {
			refKeywordSet[k] = true
		}
	})
	return refKeywordSet[word]
}

// memberHost 判定游标处的整词是否「成员位点」，是则给出宿主类。
// 两类入口（§3.3 第 2 条）：调用侧 `$x->m()` 走接收者链；声明侧 `function m()` 走宿主类。
//
// 调用侧需要 AST 才能解接收者链，而扫描态文档（didOpen 之外）按 loadLight 只留 FileIndex+src、
// f==nil（server.go:319）。docs/spec-anchor-ast-gate.md §2 实测：此前这里直接 `return nil,false`，
// 于是闭合文档的调用锚压根不进过滤器（205×whole-word、typedRefQueries=0），
// 而同一文件里候选侧早就在用 candDocFor 临时解析（见下方 candDocFor）。这里让锚点侧借用同一条通路：
// 视图挂 rs.cache，由 (*refSession).close() 的排空循环释放，绝不回填 d.f（§4 只读铁律）。
func (s *Server) memberHost(rs *refSession, uri string, d *docState, off, nameStart int, word string) (*index.ClassInfo, bool) {
	if _, _, ok := semantic.LeftSep(d.src, nameStart); ok {
		f := d.f
		if f == nil {
			cd := s.anchorDocFor(rs, uri)
			if cd == nil {
				return nil, false // 视图都没有（未载入）：与改前同形，不猜、也不退到声明侧（§3.1 第 2 条）
			}
			// 锚点侧的临时解析**不吃候选额度**：一次请求只有一处，且它是整条判定的入口。
			cd.ensureAST()
			if cd.pf == nil {
				return nil, false // 拿不到树就不判定
			}
			f = cd.pf
		}
		cls, ok := semantic.ReceiverClass(d.fi, s.ws, f, d.src, off)
		if !ok || cls == nil {
			return nil, false
		}
		return cls, true
	}
	return s.declaredMemberHost(d.fi, off, word)
}

// anchorDocFor 取锚点文档的请求内视图：命中 rs.cache 就复用（候选侧可能已建过同一条），
// 否则走 candDocFor —— 它对打开态文档直接借用常驻 AST（owned=false，永不 Close），
// 对扫描态文档临时解析并标 owned=true，释放责任完全交给 rs.close()。
// 不 ensureDoc、不写 s.docs：未载入的文档返回 nil（见 candDocFor 首行）。
func (s *Server) anchorDocFor(rs *refSession, uri string) *candDoc {
	if rs == nil {
		return nil
	}
	if cd, has := rs.cache[uri]; has {
		return cd
	}
	cd := s.candDocFor(uri)
	rs.cache[uri] = cd
	return cd
}

// declaredMemberHost 游标正落在某 method/const 成员名区间内 → 其宿主类。
// 用 FileIndex.Entries 判定（不依赖 AST），属性声明另有 PropRuns 分支先行处理。
func (s *Server) declaredMemberHost(fi *index.FileIndex, off int, word string) (*index.ClassInfo, bool) {
	if fi == nil {
		return nil, false
	}
	for _, e := range fi.Entries {
		if e.Name != word || off < e.NameStart || off >= e.NameEnd {
			continue
		}
		if e.Kind != "method" && e.Kind != "const" {
			continue
		}
		if ci := s.ws.LookupClass(e.Qualified); ci != nil {
			return ci, true
		}
		if ci := s.ws.ResolveTypeName(fi, e.Parent); ci != nil {
			return ci, true
		}
		return nil, false
	}
	return nil, false
}

// refSession 把一次请求内多次 typedMemberRefs 的候选文档视图与类家族结果捏在一起复用。
// 必要性（spec-agent-protocol-extensions §3.8 R2）：一个成员名有 55 个宿主类声明时，
// 逐声明各扫一遍词面＝同一批候选文件重复读盘解析 55 次，单查询能堆到十秒级。
// 生命周期严格等于一次请求：close 之后不常驻，也不写 s.docs（§4 只读铁律不变）。
type refSession struct {
	s      *Server
	cache  map[string]*candDoc
	fams   map[string]map[string]bool
	trace  map[string]map[[2]int]string // 落点 → basis；nil ⇒ 完全不记账（rename/highlight 路径）
	recvOf map[string]map[[2]int]string // 落点 → 判定所依据的类限定名，仅 typed/family 写
	closed bool                         // 幂等护栏：close 只允许扣一次 outstanding 水位
	// bd 是**请求级**（不是逐 typedMemberRefsIn 级）判定额度：members withRefs 会在同一请求里
	// 打几十次过滤，逐次给满额度等于把一次请求的解析量放大几十倍。生命周期同上，不外泄。
	bd typedRefBudget
}

// typedRefBudget 一次请求内"临时解析"的额度账（docs/spec-typedref-budget.md §3.2）。
// 扣费点只有一处：classifyCandidateRef 里"成员位点 + 该文件手上没有 AST"。
type typedRefBudget struct {
	parsed map[string]bool // 已扣过文件额度的候选文件（同文件后续位点只扣位点额度）
	files  int             // 已解析的扫描态文件数
	sites  int             // 已判定的需解析成员位点数
}

// allowSite 判断一个成员位点是否还在额度内，在则扣费。free 表示该文件的 AST 已在手上
// （打开态常驻、或本轮请求里已解析过）：那就不再吃文件额度，只吃位点额度。
// 位点额度**逐条**扣（不是逐文件扣一次）：一棵树上的 ReceiverClass 次数同样是有成本的判定量。
func (bd *typedRefBudget) allowSite(u string, free bool) bool {
	if bd.sites >= maxTypedRefCandidates {
		return false
	}
	if !free && !bd.parsed[u] {
		if bd.files >= maxTypedRefFiles {
			return false
		}
		bd.files++
		if bd.parsed == nil {
			bd.parsed = map[string]bool{}
		}
		bd.parsed[u] = true
	}
	bd.sites++
	return true
}

func (s *Server) newRefSession() *refSession {
	s.refSessionsOutstanding++
	return &refSession{s: s, cache: map[string]*candDoc{}, fams: map[string]map[string]bool{}}
}

func (rs *refSession) close() {
	if rs == nil || rs.closed {
		return
	}
	rs.closed = true
	rs.s.refSessionsOutstanding--
	for _, cd := range rs.cache {
		cd.release()
	}
	rs.cache = map[string]*candDoc{}
	rs.fams = map[string]map[string]bool{}
	rs.trace = nil // 溯源账本与请求同寿：绝不跨请求外泄（§3.2 只读铁律）
	rs.recvOf = nil
	rs.bd = typedRefBudget{} // 额度账同样随请求释放（spec-typedref-budget §4）
}

// family 宿主类家族（memo 版）：同一宿主在一次请求里只算一次。
func (rs *refSession) family(host *index.ClassInfo) map[string]bool {
	if host == nil {
		return nil
	}
	if f, ok := rs.fams[host.Qualified]; ok {
		return f
	}
	f := rs.s.classFamily(host)
	rs.fams[host.Qualified] = f
	return f
}

// enableTrace 打开逐落点溯源记账（spec §3.2.1）。只有真需要 `_phpls` 的两条出口调用它：
// textDocument/references 与带 withRefs 的 $/phpls/members。不开则 mark 一次 nil 检查即返回。
func (rs *refSession) enableTrace() {
	rs.trace = map[string]map[[2]int]string{}
	rs.recvOf = map[string]map[[2]int]string{}
}

// mark 记一个落点的 basis；recv 仅 typed/family 传（其余留空 ⇒ JSON 里省略 receiver 键，不放空串）。
func (rs *refSession) mark(u string, r [2]int, basis, recv string) {
	if rs.trace == nil {
		return
	}
	m := rs.trace[u]
	if m == nil {
		m = map[[2]int]string{}
		rs.trace[u] = m
	}
	m[r] = basis
	if recv == "" {
		return
	}
	n := rs.recvOf[u]
	if n == nil {
		n = map[[2]int]string{}
		rs.recvOf[u] = n
	}
	n[r] = recv
}

// markFile 给一条**没进类型过滤**的出口整批打标（属性声明 / 变量作用域 / 整词回退）。
// 漏了这批，references 里这些落点就缺 `_phpls`，agent 无从区分"未判定"与"判定过"。
func (rs *refSession) markFile(u string, runs [][2]int, basis string) {
	if rs.trace == nil {
		return
	}
	for _, r := range runs {
		rs.mark(u, r, basis, "")
	}
}

func (rs *refSession) basisOf(u string, r [2]int) (string, bool) {
	if rs.trace == nil {
		return "", false
	}
	b, ok := rs.trace[u][r]
	return b, ok
}

func (rs *refSession) receiverOf(u string, r [2]int) string {
	if rs.recvOf == nil {
		return ""
	}
	return rs.recvOf[u][r]
}

func (s *Server) typedMemberRefsIn(rs *refSession, anchorURI string, anchorOff int, name string, host *index.ClassInfo) map[string][][2]int {
	cands := s.ws.RunsOf(name)
	// 唯一保留的"整查询放弃"分支：类规模超限连族闭包都算不动（spec-typedref-budget §3.3）。
	// 候选条数/文件数不再让整条查询退回——那是 v216 上 `->where(` 拿到 100 % whole-word 的直接原因。
	if classes := s.ws.ClassCount(); classes > maxTypedRefClasses {
		s.typedRefSkipped++
		return nil
	}
	s.typedRefQueries++
	family := rs.family(host)
	out := map[string][][2]int{}
	var unjudged int
	for _, u := range s.candFileOrder(cands, family, name) {
		for _, r := range cands[u] {
			if u == anchorURI && anchorOff >= r[0] && anchorOff < r[1] {
				rs.mark(u, r, basisAnchor, "") // 锚点自身恒保留，未经判定
				out[u] = append(out[u], r)
				continue
			}
			keep2, basis, recv := s.classifyCandidateRef(rs, u, r, name, host, family)
			if !keep2 {
				s.typedRefDropped++
				continue
			}
			if basis == basisBudgetUnjudged {
				unjudged++
			}
			rs.mark(u, r, basis, recv)
			out[u] = append(out[u], r)
		}
	}
	if unjudged > 0 {
		// 部分收窄与整体放弃分开计账（对齐 members 侧 refsBudgetSkipped 的先例）。
		s.typedRefPartial++
		s.typedRefUnjudged += unjudged
	}
	return out
}

// candFileOrder 给出候选文件的**确定**处理顺序：额度有限，谁先被判定必须由只读索引事实决定，
// 而不是由 Go 的 map 随机序决定（否则"哪一半被收窄"逐次抖动，回归与 A/B 都无法对账）。
// 分档只用 FileIndex，零解析、零读盘（spec-typedref-budget §2 方案 c）：
//
//	档 0 该文件 AST 已常驻（didOpen）——判定边际成本≈0
//	档 1 该文件声明了 `name` 的族内成员（method/const）——定义面证据，且不吃额度就能定
//	档 2 其余（绝大多数调用点）
//
// 同档内按候选条数降序（单位解析能处置的落点最多）、再按 URI 升序定死。
func (s *Server) candFileOrder(cands map[string][][2]int, family map[string]bool, name string) []string {
	files := make([]string, 0, len(cands))
	for u := range cands {
		files = append(files, u)
	}
	tier := make(map[string]int, len(files))
	for _, u := range files {
		fi := s.ws.Files[u]
		switch {
		case s.docs[u] != nil && s.docs[u].f != nil:
			tier[u] = 0
		case s.fileDeclaresFamilyMember(fi, family, name):
			tier[u] = 1
		default:
			tier[u] = 2
		}
	}
	sort.SliceStable(files, func(i, j int) bool {
		t1, t2 := tier[files[i]], tier[files[j]]
		if t1 != t2 {
			return t1 < t2
		}
		if n1, n2 := len(cands[files[i]]), len(cands[files[j]]); n1 != n2 {
			return n1 > n2
		}
		return files[i] < files[j]
	})
	return files
}

// fileDeclaresFamilyMember FileIndex 里是否存在"族内类声明了这个成员名"。纯索引查找，不解析。
func (s *Server) fileDeclaresFamilyMember(fi *index.FileIndex, family map[string]bool, name string) bool {
	if fi == nil || len(family) == 0 {
		return false
	}
	for _, e := range fi.Entries {
		if e.Name != name || (e.Kind != "method" && e.Kind != "const") {
			continue
		}
		if family[e.Qualified] {
			return true
		}
		if ci := s.ws.ResolveTypeName(fi, e.Parent); ci != nil && family[ci.Qualified] {
			return true
		}
	}
	return false
}

// candDoc 是过滤期临时使用的某候选文件视图；pf 为临时解析时由本结构负责释放。
// tried 记录"已经试过一次临时解析"：失败的文件在同一次请求里不会被反复重解析（懒解析带来的新面）。
type candDoc struct {
	fi    *index.FileIndex
	src   []byte
	pf    *parser.File
	owned bool
	tried bool
}

func (cd *candDoc) release() {
	if cd != nil && cd.owned && cd.pf != nil {
		cd.pf.Close()
		cd.pf = nil
	}
}

// ensureAST 按需临时解析：打开态文档在 candDocFor 里已借到常驻 AST（owned=false，永不 Close），
// 扫描态文档在这里建 owned=true 的临时树，释放责任仍完全交给 (*refSession).close()（§4 只读铁律）。
// 调用方必须先过额度（refSession.bd.allowSite），否则"候选面多大"就会重新变成延迟上界的漏洞。
func (cd *candDoc) ensureAST() {
	if cd == nil || cd.pf != nil || cd.tried {
		return
	}
	cd.tried = true
	if len(cd.src) > 0 {
		if pf, err := parser.Parse(cd.src); err == nil {
			cd.pf, cd.owned = pf, true
		}
	}
}

// candDocFor 取某 uri 的候选视图。未载入的文档不读盘、不入索引（§4 无副作用），返回 nil 由调用方 fail-open。
// **只给视图不给树**（docs/spec-typedref-budget.md §3.2）：解析时机由额度把关，
// 于是"只有整词旁路/声明位点"的文件不再白付一次 AST——旧实现是拿到视图就无条件解析。
func (s *Server) candDocFor(uri string) *candDoc {
	d := s.docs[uri]
	if d == nil {
		return nil
	}
	cd := &candDoc{fi: d.fi, src: s.docBytes(uri, d)}
	if d.f != nil {
		cd.pf = d.f // 打开态文档自带 AST，绝不 Close
	}
	return cd
}

// classifyCandidateRef 判定一个同名候选落点是否保留，并带出"凭什么保留"。
// 过滤判定全程 fail-open：解不出类型就保留命中（§3.3 第 5 条），但 basis 会显式写成 fail-open，
// 让客户端知道这条没有类型背书（spec-agent-protocol-extensions §3.2.1 口径②）。
// 记账与取舍严格同一路：改这里不改判定结果，是 §4 基线逐字不动的前提。
func (s *Server) classifyCandidateRef(rs *refSession, uri string, r [2]int, name string,
	host *index.ClassInfo, family map[string]bool) (bool, string, string) {
	cd, has := rs.cache[uri]
	if !has {
		cd = s.candDocFor(uri)
		rs.cache[uri] = cd
	}
	if cd == nil || cd.fi == nil || len(cd.src) == 0 {
		return true, basisFailOpen, "" // 视图不可用：不判定
	}
	st := r[0]
	if _, _, member := semantic.LeftSep(cd.src, st); member {
		if !rs.bd.allowSite(uri, cd.pf != nil) {
			// 额度内没轮到：保留、不解析、标 budget-unjudged（铁律 2 + spec §3.1）。
			return true, basisBudgetUnjudged, ""
		}
		cd.ensureAST()
		if cd.pf == nil {
			return true, basisFailOpen, "" // 临时解析失败：不判定
		}
		recv, ok := semantic.ReceiverClass(cd.fi, s.ws, cd.pf, cd.src, st)
		if !ok || recv == nil {
			return true, basisFailOpen, "" // 接收者解不出：不判定
		}
		if !family[recv.Qualified] {
			return false, "", ""
		}
		if host != nil && recv.Qualified == host.Qualified {
			return true, basisTyped, recv.Qualified
		}
		return true, basisFamily, recv.Qualified
	}
	if ci, ok := s.declaredMemberHost(cd.fi, st, name); ok {
		if !family[ci.Qualified] {
			return false, "", ""
		}
		// 族内同名成员声明：归属依据是声明宿主类。
		// 该分支与上一条的 family 在现有 fixture 上不可分（子类都不重复声明同名成员），
		// 已按 §5.2 口径登记为"测不到"，不用弱断言冒充钉住。
		return true, basisFamily, ci.Qualified
	}
	return true, basisWholeWord, "" // 非成员位点旁路：整词面直收
}

// classFamily 宿主类的判定域：自身 + 全部祖先 + 全部后代（含 trait/interface 传递边）。
// 子类调用父类方法必须算命中，所以后代要反查全仓祖先闭包。
func (s *Server) classFamily(root *index.ClassInfo) map[string]bool {
	// 家族＝**祖先 ∪ 自身 ∪ 后代**，三段各自算清：
	//  1. walkAncestors 必须从**空图**起手——它的入口守卫是 `out[ci.Qualified] 已存在就返回`，
	//     预置 root 会让第一步就退出，祖先整条链静默丢失（实测 hostFamily("ZtIcOrderModel")
	//     只有 {ZtIcOrderModel}，而 $tableName 声明在父类上）。
	//  2. 后代判定只认 **root 自身**在不在祖先链里。早先的写法是"命中 f 里任意一个就算"，
	//     一旦 (1) 修好、f 里带进了公共基类，**所有表亲**都会被判成后代
	//     （legacy-cms 实测：`Acme\Insurance\Model\Base\Order` 的 declaredBy 从 1 涨到 329）。
	//     两个方向的错都不是崩溃，而是静默扩缩集合——正是本仓最难查的那一类。
	f := map[string]bool{}
	s.walkAncestors(root, f, 0)
	memo := map[string]map[string]bool{}
	for _, ci := range s.ws.AllClasses() {
		if f[ci.Qualified] {
			continue
		}
		a := memo[ci.Qualified]
		if a == nil {
			a = map[string]bool{}
			s.walkAncestors(ci, a, 0)
			memo[ci.Qualified] = a
		}
		if a[root.Qualified] {
			f[ci.Qualified] = true
		}
	}
	return f
}

func (s *Server) walkAncestors(ci *index.ClassInfo, out map[string]bool, depth int) {
	if ci == nil || depth > maxTypedRefDepth || out[ci.Qualified] {
		return
	}
	out[ci.Qualified] = true
	fi := s.ws.Files[ci.URI]
	for _, n := range ci.Extends {
		s.walkAncestors(s.ws.ResolveTypeName(fi, n), out, depth+1)
	}
	for _, n := range ci.Implements {
		s.walkAncestors(s.ws.ResolveTypeName(fi, n), out, depth+1)
	}
	for _, n := range ci.TraitNames {
		s.walkAncestors(s.ws.ResolveTypeName(fi, n), out, depth+1)
	}
}
