package lsp

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/positions"
)

// 本文件实现 docs/spec-agent-protocol-extensions.md §3.1：非标准出口 `$/phpls/members`。
//
// 为什么不走 workspace/symbol：那条是 NB parity 面（基线只回类与全局函数，
// PhpLspServer.java:2866），把成员塞进去会改标准语义。成员声明本来就在索引里
// （legacy-cms 实测 method 62202 / property 24705 条），这里只是给它一条可读的出口。
//
// 铁律同 typed_refs §4：只读。不 ensureDoc、不回填索引；
// 行号换算用临时 mapper 读盘即弃（与 docMapper 同法）。

// membersParams 是 $/phpls/members 的入参。所有字段可缺省，缺省＝宽松。
type membersParams struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`  // method / property；空＝两者
	Host     string `json:"host"`  // 宿主类（限定名或短名），按类家族匹配
	Scope    string `json:"scope"` // first＝只回一方代码；空/all＝全回
	Limit    int    `json:"limit"`
	WithRefs bool   `json:"withRefs"`
	// WithLive 打开 §4.2 的 B1 平级段（禅道 ext/model 合并的"运行期哪条声明活着"）。
	// **默认 false ⇒ 既有响应逐字不变**（spec §11.1-Q4 拍板；live 键带 omitempty）。
	// 只新增字段，不改上面任何字段的语义。
	WithLive bool `json:"withLive"`
}

// memberItem 是一条成员声明位点。行列一律 **1 基**（agent 口径，与 LSP 位点查询相反）。
type memberItem struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Host       string `json:"host"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Character  int    `json:"character"`
	FirstParty bool   `json:"firstParty"`
	Synthetic  bool   `json:"synthetic,omitempty"`
	// Table 宿主**自己声明**的 $tableName 字面量（切片 8 §2.4 末段）：
	// T4 那条"同名方法落在哪个宿主/哪张表"的链靠它在一次 members 调用里闭合。
	// 口径与索引一致：只存声明事实，继承不物化（§2.2 末条）；未声明则键省略。
	Table string        `json:"table,omitempty"`
	Refs  *memberRefSet `json:"refs,omitempty"`
}

type memberRefSet struct {
	Total    int `json:"total"`
	WordFace int `json:"wordFace"`
	Dropped  int `json:"dropped"`
	// BudgetSkipped 现在只表示**整查询放弃**（类规模超限或宿主类拿不到）：引用面不完整，
	// 且一条都没判。额度内的"部分收窄"改由 Unjudged 携带（docs/spec-typedref-budget.md §4）。
	BudgetSkipped bool `json:"budgetSkipped,omitempty"`
	// Unjudged 是进了过滤器但因解析额度用尽而**没判**的成员位点条数（basis=budget-unjudged）：
	// 它们已在 items 里，既不是族内也不是族外证据。0 时键省略，与旧响应逐字兼容。
	Unjudged int             `json:"unjudged,omitempty"`
	Items    []memberRefItem `json:"items"`
}

type memberRefItem struct {
	File        string `json:"file"`
	Line        int    `json:"line"`
	Character   int    `json:"character"`
	Declaration bool   `json:"declaration,omitempty"`
	// Basis/Receiver 与 textDocument/references 的 `_phpls` 同一套判据（§3.2.1）：
	// 这是自定义结构，不受标准 schema 约束，所以键直接平铺而不套 `_phpls`。
	Basis    string `json:"basis,omitempty"`
	Receiver string `json:"receiver,omitempty"`
}

type membersResult struct {
	Query         string       `json:"query"`
	LineBase      int          `json:"lineBase"`
	ColBase       int          `json:"colBase"`
	Total         int          `json:"total"`
	Truncated     bool         `json:"truncated"`
	BudgetSkipped bool         `json:"budgetSkipped"`
	Members       []memberItem `json:"members"`
	// Live 是 spec-impact-exit §4.2 的 B1 平级段：members 答"声明面"，live 答"运行期生效面"。
	// withLive=false（默认）时恒为 nil ⇒ 键不出现，既有响应逐字不变。
	Live *liveInfo `json:"live,omitempty"`
	// EmptyReason 是空答归因（docs/spec-empty-answer-reasons.md §2）：**只新增的可选键**，
	// 有结果时一律缺席（既有响应的字节面不变）。取值封闭集，写入只经 `writeEmptyReason`。
	// 键名与 §2 表第三列的对应关系：`host` 给了但查无此类＝`target-not-resolved`，
	// 与"什么都没填"（`empty-param`）是**两个不同的值**，不许并成一个"没查到"。
	EmptyReason string `json:"emptyReason,omitempty"`
}

// memberHit 是声明位点 + 它来自哪个文件索引：refs 要等截断后才算（§3.1 limit 口径），
// 所以这里得把 (条目, fi, entry) 一起带到第二阶段。
type memberHit struct {
	item memberItem
	fi   *index.FileIndex
	e    index.Entry
}

func (s *Server) onMembers(p json.RawMessage) (any, error) {
	var mp membersParams
	if err := json.Unmarshal(p, &mp); err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(mp.Name))
	limit := mp.Limit
	if limit <= 0 {
		limit = symbolResultCap
	}
	fam := s.hostFamily(mp.Host)
	rs := s.newRefSession()
	defer rs.close()
	if mp.WithRefs {
		rs.enableTrace() // refs.items[*].basis 与 textDocument/references 同源同判据（§3.2.1）
	}
	hits := []memberHit{}
	for _, fi := range s.ws.Files {
		for _, e := range fi.Entries {
			if !memberKindWanted(e.Kind, mp.Kind) {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(e.Name), needle) {
				continue
			}
			if fam != nil && !fam[hostKey(e)] {
				continue
			}
			fp := !isDependencyURI(e.URI)
			if mp.Scope == "first" && !fp {
				continue
			}
			it := memberItem{
				Name: e.Name, Kind: e.Kind, Host: hostKey(e), File: s.relPath(e.URI),
				FirstParty: fp, Synthetic: e.Synthetic,
			}
			// 表归属顺带带上（§2.4）：成员条目的 Qualified 就是声明宿主的限定名，
			// 一次 O(1) map 读，不在 hover/completion 热路径（members 本身是 agent 出口）。
			if ci := s.ws.LookupClass(e.Qualified); ci != nil {
				it.Table = ci.Table
			}
			it.setPos(s.bytePos(e.URI, e.NameStart))
			hits = append(hits, memberHit{item: it, fi: fi, e: e})
		}
	}
	s.membersQueries++
	// 排序只承诺确定性，不承诺相关性（§3.5）：宿主一律取**限定名**，按大小写不敏感字典序。
	// 曾试过的"宿主短名越短越靠前"在 legacy-cms 上被否：已知真主 `Acme\Insurance\Model\Policy` 排 6/55，
	// 而 `Common\Model\Tenant` 之类只因名字短就靠前——没有证据支持任何按名字的启发式， narrowing 交给 host 参数。
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i].item, hits[j].item
		if a.FirstParty != b.FirstParty {
			return a.FirstParty
		}
		if ha, hb := strings.ToLower(a.Host), strings.ToLower(b.Host); ha != hb {
			return ha < hb
		}
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	res := membersResult{Query: mp.Name, LineBase: 1, ColBase: 1, Total: len(hits)}
	kept := hits
	if len(hits) > limit {
		res.Truncated = true
		s.membersTruncated++
		kept = hits[:limit]
	}
	// 第二阶段：refs 只给真正返回的条目算——limit 因此是成本旋钮，不只是输出旋钮（§3.8 落地补）。
	res.Members = make([]memberItem, 0, len(kept))
	for i := range kept {
		if mp.WithRefs {
			kept[i].item.Refs = s.memberRefs(rs, kept[i].fi, kept[i].e)
			if kept[i].item.Refs.BudgetSkipped {
				res.BudgetSkipped = true
			}
		}
		res.Members = append(res.Members, kept[i].item)
	}
	// B1 平级段（docs/spec-impact-exit §4.2）：判定只看**截断前**的完整 hits——
	// 被 limit 挤掉的族内声明同样是"被合并覆盖"的候选，漏进 excluded 就是假闭合。
	// 默认关（§11.1-Q4），开启后是查询期线性扫，不 bump IDXVersion、不新增常驻结构（§11.1-Q5）。
	if mp.WithLive {
		res.Live = s.memberLive(mp.Host, needle, mp.Kind, hits)
	}
	// 空答归因（spec-empty-answer-reasons §2）：把三件以前都答成 `total=0` 的事分开——
	//   - `name`/`host` 都没给＝查询本身没有意义（`empty-param`，跨仓实测第 5 例的静默空答）；
	//   - `host` 给了但查无此类＝靶解析不出（`target-not-resolved`）：`hostFamily` 宁空不假
	//     返回空集（§3.8 R1），hits 恒 0，与"族里没有这个成员"完全不是一回事；
	//   - 其余＝入参合法、族闸扫完确实没有成员（`no-match`，唯一真结论）。
	// 诊断**无条件**算出来，"有结果就不许出现 key"的裁决在 `writeEmptyReason` 里（负控 N2 的靶）。
	// `limit` 触顶只产 `truncated`（有结果），不会整次为空 ⇒ members 不产 `scan-capped`。
	diagnosis := reasonNoMatch
	switch {
	case needle == "" && strings.TrimSpace(mp.Host) == "":
		diagnosis = reasonEmptyParam
	case fam != nil && len(fam) == 0:
		diagnosis = reasonTargetNotResolved
	}
	writeEmptyReason(&res.EmptyReason, res.Total, emptyUnknownKeysReason(p, membersParamKeys...))
	writeEmptyReason(&res.EmptyReason, res.Total, diagnosis)
	return res, nil
}

// setPos 填入 1 基行列（内部 LSP 位点是 0 基，回填响应时统一抬 1，见 spec §3.1）。
func (m *memberItem) setPos(pos positions.Position) {
	m.Line = pos.Line + 1
	m.Character = pos.Character + 1
}

func memberKindWanted(kind, want string) bool {
	if kind != "method" && kind != "property" {
		return false
	}
	return want == "" || want == kind
}

// hostKey 成员条目的宿主标识（限定名优先，退到短名），用于 host 家族匹配。
func hostKey(e index.Entry) string {
	if e.Qualified != "" {
		return e.Qualified
	}
	return e.Parent
}

// hostFamily 空 host → nil（不过滤）；否则**全部**匹配根类的家族并集，键含限定名与短名两种拼写。
//
// 口径来自 spec-agent-protocol-extensions §3.8 R1：
//   - 带命名空间分隔符的宿主只做精确限定名匹配（含去前导 `\`），不做短名兜底——
//     在 `AllClasses()`（Go map）上 first-match 会让同名类随机命中，同题不同答。
//   - 纯短名宿主取同名类的**全集**家族：PHP 里 `Order::m()` 的宿主本就是短名，只挑一个类是错的。
//   - 指名宿主查无此类：回空集（宁空不假），不退回全量。
func (s *Server) hostFamily(host string) map[string]bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return nil
	}
	var roots []*index.ClassInfo
	if ci := s.ws.LookupClass(h); ci != nil {
		roots = append(roots, ci)
	} else if !strings.Contains(h, `\`) && !strings.Contains(h, "/") {
		short := shortOf(h)
		for _, ci := range s.ws.AllClasses() {
			if shortOf(ci.Qualified) == short {
				roots = append(roots, ci)
			}
		}
	}
	if len(roots) == 0 {
		return map[string]bool{}
	}
	rs := s.newRefSession()
	defer rs.close()
	out := map[string]bool{}
	for _, root := range roots {
		for k := range rs.family(root) {
			out[k] = true
			out[shortOf(k)] = true
		}
	}
	return out
}

// entryHost 成员条目自己的宿主类，命名空间口径与 declaredMemberHost 一致（§3.8 第 2 条）。
func (s *Server) entryHost(fi *index.FileIndex, e index.Entry) *index.ClassInfo {
	if ci := s.ws.LookupClass(e.Qualified); ci != nil {
		return ci
	}
	return s.ws.ResolveTypeName(fi, e.Parent)
}

// memberRefs 复用 typedMemberRefs（同一套判定，不开第二条过滤路径），
// 并共享 rs 的候选文档/家族缓存，让 N 个声明只付一遍词面读盘解析。
func (s *Server) memberRefs(rs *refSession, fi *index.FileIndex, e index.Entry) *memberRefSet {
	host := s.entryHost(fi, e)
	wordFace := 0
	for _, runs := range s.ws.RunsOf(e.Name) {
		wordFace += len(runs)
	}
	set := &memberRefSet{WordFace: wordFace, Items: []memberRefItem{}}
	if host == nil {
		set.BudgetSkipped = true
		return set
	}
	droppedBefore := s.typedRefDropped
	unjudgedBefore := s.typedRefUnjudged
	refs := s.typedMemberRefsIn(rs, e.URI, e.NameStart, e.Name, host)
	set.Dropped = s.typedRefDropped - droppedBefore
	// 部分收窄与整查询放弃分开计账（同 typedRefSkipped/typedRefPartial 的口径）。
	set.Unjudged = s.typedRefUnjudged - unjudgedBefore
	if refs == nil {
		set.BudgetSkipped = true
		s.membersRefSkipped++
		return set
	}
	for u, runs := range refs {
		for _, r := range runs {
			pos := s.bytePos(u, r[0])
			it := memberRefItem{
				File: s.relPath(u), Line: pos.Line + 1, Character: pos.Character + 1,
				Declaration: u == e.URI && r[0] == e.NameStart,
			}
			if b, has := rs.basisOf(u, r); has {
				it.Basis = b
				it.Receiver = rs.receiverOf(u, r)
			}
			set.Items = append(set.Items, it)
		}
	}
	sort.SliceStable(set.Items, func(i, j int) bool {
		if set.Items[i].File != set.Items[j].File {
			return set.Items[i].File < set.Items[j].File
		}
		return set.Items[i].Line < set.Items[j].Line
	})
	set.Total = len(set.Items)
	return set
}

// bytePos 字节偏移 → 位置。临时读盘构造 mapper，不注册文档（只读出口的硬约束）。
func (s *Server) bytePos(uri string, off int) positions.Position {
	if off < 0 {
		return positions.Position{}
	}
	m := positions.NewMapper(s.docBytes(uri, s.docs[uri]))
	if m == nil {
		return positions.Position{}
	}
	return m.ByteToPos(off)
}

// relPath 相对工作区根的路径；无根或不在根下则退回 basename。
func (s *Server) relPath(uri string) string {
	p := uriToAbsPath(uri)
	if p == "" {
		return uri
	}
	if s.root != "" {
		if rel, err := filepath.Rel(s.root, p); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.Base(p)
}

// isDependencyURI 路径中出现 vendor/vendor2nd/node_modules 目录段 ⇒ 依赖，否则一方。
// 只影响标记与排序，不影响引用正确性（判定仍是 typed-member-refs §3.3 的类家族过滤）。
func isDependencyURI(uri string) bool {
	p := filepath.ToSlash(uriToAbsPath(uri))
	if p == "" {
		p = uri
	}
	for _, seg := range strings.Split(p, "/") {
		switch seg {
		case "vendor", "vendor2nd", "node_modules":
			return true
		}
	}
	return false
}
