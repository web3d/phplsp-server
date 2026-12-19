package lsp

import (
	"sort"
	"strings"

	"github.com/web3d/phplsp-server/internal/index"
)

// 本文件实现 docs/spec-table-usage-sites.md §2–§3：`$/phpls/table` 的 sites 段。
// 索引期事实（FileIndex.TableSites，index/table_sites.go）在这里做查询期还原：
// 前缀按实测空串、驼峰按 TP3.2 parse_name、D() 走唯一短名模型类 + 祖先声明链。
// basis 分级（§3.4）：anchor=字面闭合（sql/declaration），family=跨类闭合（继承/模型链），
// fail-open=约定推定（M/D/->table 句柄绑定——句柄类名 ≠ 该行操作实际落表，不可当闭合集）。

const (
	siteBasisAnchor   = "anchor"
	siteBasisFamily   = "family"
	siteBasisFailOpen = "fail-open"
)

// collectTableSites 组装查询表 q 的全部静态落表位点：
// declaration 合成位点（含 withFamily 的继承后代）+ 索引位点（factory/table/sql）。
// 两阶段（§2）：阶段一收集+过滤+排序+截断，阶段二只为留下的继承位点定位后代 class 行号。
func (s *Server) collectTableSites(q string, withFamily bool, classes []tableClass, limit int) (int, bool, []tableSite) {
	qL := strings.ToLower(q)
	out := []tableSite{}

	// —— declaration 合成位点：classes 已按 (host,file,line) 定序，直接沿用 ——
	for i := range classes {
		c := &classes[i]
		name := c.Table
		if c.Via == "trueTableName" {
			name = c.TrueTable
		}
		out = append(out, tableSite{
			File: c.File, Line: c.Line, Kind: "declaration", Name: name,
			Resolved: q, Basis: siteBasisAnchor, Via: "literal", Host: c.Host, FirstParty: c.FirstParty,
		})
		if withFamily {
			for _, d := range c.DeclaredBy {
				if !d.Inherited {
					continue
				}
				out = append(out, tableSite{
					File: d.File, Kind: "declaration", Name: name, Resolved: q,
					Basis: siteBasisFamily, Via: "inherit", Host: d.Host, pending: d.Host,
				})
			}
		}
	}

	// —— 索引位点 ——
	for _, fi := range s.ws.Files {
		for i := range fi.TableSites {
			st := &fi.TableSites[i]
			site, ok := s.resolveSite(q, qL, st)
			if !ok {
				continue
			}
			site.File = s.relPath(fi.URI)
			site.FirstParty = !isDependencyURI(fi.URI)
			out = append(out, site)
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	total := len(out)
	truncated := false
	if total > limit {
		truncated = true
		out = out[:limit]
	}
	// 阶段二：仅对留下的继承位点做后代 class 声明行定位（要读 doc 字节，最贵的一段）。
	for i := range out {
		if out[i].pending == "" {
			continue
		}
		if ci := s.ws.LookupClass(out[i].pending); ci != nil {
			out[i].Line = s.bytePos(ci.URI, ci.NameStart).Line + 1
			out[i].FirstParty = !isDependencyURI(ci.URI)
		} else {
			out[i].Line = 0
		}
		out[i].pending = ""
	}
	return total, truncated, out
}

func (s *Server) resolveSite(q, qL string, st *index.TableSite) (tableSite, bool) {
	site := tableSite{
		Line: st.Line, Kind: st.Kind, Func: st.Func,
		Name: st.Name, Resolved: q, Host: st.Host,
	}
	switch st.Kind {
	case "sql":
		if strings.ToLower(strings.Trim(st.Name, "`")) != qL {
			return tableSite{}, false
		}
		site.Basis, site.Via = siteBasisAnchor, "literal"
		return site, true
	case "table":
		seg := index.TableFirstSegment(st.Name)
		if strings.ToLower(strings.Trim(seg, "`")) != qL {
			return tableSite{}, false
		}
		site.Basis, site.Via = siteBasisFailOpen, "explicit"
		return site, true
	case "factory":
		base := tpBaseName(st.Name)
		if st.Func == "D" && s.dSiteHasModelChain(base, qL) {
			site.Basis, site.Via = siteBasisFamily, "model"
			return site, true
		}
		if tpParseName(base) != qL {
			return tableSite{}, false
		}
		site.Basis, site.Via = siteBasisFailOpen, "normalize"
		return site, true
	}
	return tableSite{}, false
}

// dSiteHasModelChain：D('X/Y') 的 Y 恰有一个短名命中类（Y 或 YModel），
// 且其自身/祖先声明链里有 Table/TrueTable==q ⇒ family/model（spec §3.3，多候选不猜）。
func (s *Server) dSiteHasModelChain(base, qL string) bool {
	if base == "" {
		return false
	}
	bL := strings.ToLower(base)
	var uniq *index.ClassInfo
	count := 0
	seen := map[string]bool{}
	for _, list := range [2][]*index.ClassInfo{s.ws.ClassesByShortLower(bL), s.ws.ClassesByShortLower(bL + "model")} {
		for _, ci := range list {
			if seen[ci.Qualified] {
				continue
			}
			seen[ci.Qualified] = true
			uniq, count = ci, count+1
			if count > 1 {
				return false
			}
		}
	}
	if count != 1 {
		return false
	}
	anc := map[string]bool{}
	s.walkAncestors(uniq, anc, 0)
	for _, ci := range s.ws.AllClasses() {
		if !anc[ci.Qualified] {
			continue
		}
		if strings.ToLower(ci.Table) == qL || strings.ToLower(ci.TrueTable) == qL {
			return true
		}
	}
	return false
}

// tpBaseName：`\` 归一 `/` 后取最后一段；`.` 模块分隔（D('Blog.User') 旧形）同样截。
// 覆盖 `Addons://Attachment/Attachment` → `Attachment`（spec §3.3）。
func tpBaseName(name string) string {
	s := strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndexAny(s, "/."); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// tpParseName：TP3.2 functions.php:468-477 的 type=0 形——
// `strtolower(trim(preg_replace("/[A-Z]/","_\0",$name),"_"))`。
// 例：Order→order、ZtSiteEpsilon→zt_site_epsilon（spec §3.2，空前缀域见 §3.1）。
func tpParseName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'A' && c <= 'Z' {
			b.WriteByte('_')
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return strings.ToLower(strings.Trim(b.String(), "_"))
}

// tableFirstSegment 已上收为 index.TableFirstSegment（索引/查询两侧共用同一段切语义，
// 含反引号起头形：->join('`t` a ON …')）。
