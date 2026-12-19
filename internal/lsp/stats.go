package lsp

import (
	"encoding/json"
	"runtime"
)

// symbolResultCap 是 workspace/symbol 单次响应的条目上限（见 symbols.go 的截断处）。
// 命名出来是为了让诊断出口能把"真实命中数 vs 客户端实收数"的差量出来：
// 超出即静默截断，agent 拿不到"还有更多"的信号。
const symbolResultCap = 200

// statsReport 是只读诊断快照，供 bench/A-B 归因内存与索引规模。
// 它不是产品能力：不进 capabilities、不承诺稳定性，字段可随时增删。
type statsReport struct {
	Files         int            `json:"files"`         // 已索引文件数
	SymbolEntries int            `json:"symbolEntries"` // 全量符号条目（含 method/property，未截断）
	ByKind        map[string]int `json:"byKind"`
	Terms         int            `json:"terms"`    // 倒排词桶数
	Postings      int            `json:"postings"` // 倒排 (term,file) 条目总数
	SrcBytes      int64          `json:"srcBytes"` // 常驻 src 总字节（含打开态）
	Docs          int            `json:"docs"`     // docs map 长度
	OpenDocs      int            `json:"openDocs"` // 编辑器打开（AST 常驻）的文档数

	WsSymbolMatches   int  `json:"wsSymbolMatches"`   // 空查询下 workspace/symbol 的真实命中数
	WsSymbolTruncated bool `json:"wsSymbolTruncated"` // 真实命中是否已被上限吞掉

	// 成员引用类型过滤（docs/spec-typed-member-refs.md §3.3）：降级要可见，不静默。
	TypedRefQueries   int `json:"typedRefQueries"`   // 执行过类型过滤的成员查询
	TypedRefSkipped   int `json:"typedRefSkipped"`   // 类规模超限**整查询放弃**的次数（不再是"超候选/文件预算"）
	TypedRefPartial   int `json:"typedRefPartial"`   // 部分收窄：有落点因解析额度未判定的查询次数
	TypedRefUnjudged  int `json:"typedRefUnjudged"`  // 累计因额度被保留、未判定的成员位点条数
	TypedRefDropped   int `json:"typedRefDropped"`   // 被过滤判掉的落点累计
	KeywordRefRejects int `json:"keywordRefRejects"` // 关键字位点直接判空

	// 成员声明出口（docs/spec-agent-protocol-extensions.md §3.5）：截断与降级同样要可见。
	MembersQueries    int `json:"membersQueries"`
	MembersTruncated  int `json:"membersTruncated"`
	MembersRefSkipped int `json:"membersRefSkipped"`
	// 列位点出口（docs/spec-impact-exit §8.2 第 5 条）：截断/放弃/实际扫了多少文件都要可见。
	ImpactQueries      int `json:"impactQueries"`
	ImpactTruncated    int `json:"impactTruncated"`
	ImpactBudgetSkip   int `json:"impactBudgetSkip"`
	ImpactFilesScanned int `json:"impactFilesScanned"`
	// 请求侧过滤位（docs/spec-request-side-filters.md §2.3/§2.4）：与上面同一口径——
	// 进程累计，非逐响应；串行分发（jsonrpc/server.go）使调用前后作差可精确归因到单次请求。
	RefsScopeFiltered int `json:"refsScopeFiltered"` // 累计因 scope=first 被丢弃的落点条数
	RefsScopeUnknown  int `json:"refsScopeUnknown"`  // 累计收到非 first 且非空的 scope 取值的次数
	// RefSessionsOutstanding 请求结束后应为 0；非 0 ⇒ 某条路径新建 refSession 后没 close（§3.8 第 3 条）。
	RefSessionsOutstanding int `json:"refSessionsOutstanding"`

	HeapAllocKB int64  `json:"heapAllocKB"`
	HeapSysKB   int64  `json:"heapSysKB"`
	HeapInuseKB int64  `json:"heapInuseKB"`
	SysKB       int64  `json:"sysKB"`
	NumGC       uint32 `json:"numGC"`
}

// workspaceSymbolKinds 与 symbols.go 的 kind 白名单逐字对齐，否则"真实命中数"与实际口径不符。
func workspaceSymbolKinds(kind string) bool {
	switch kind {
	case "function", "class", "interface", "trait", "enum", "const":
		return true
	}
	return false
}

func (s *Server) onStats(json.RawMessage) (any, error) {
	var r statsReport
	r.ByKind = map[string]int{}
	for _, fi := range s.ws.Files {
		for _, e := range fi.Entries {
			r.SymbolEntries++
			r.ByKind[e.Kind]++
			if workspaceSymbolKinds(e.Kind) {
				r.WsSymbolMatches++
			}
		}
	}
	r.Files = len(s.ws.Files)
	r.TypedRefQueries = s.typedRefQueries
	r.TypedRefSkipped = s.typedRefSkipped
	r.TypedRefPartial = s.typedRefPartial
	r.TypedRefUnjudged = s.typedRefUnjudged
	r.TypedRefDropped = s.typedRefDropped
	r.KeywordRefRejects = s.keywordRefRejects
	r.MembersQueries = s.membersQueries
	r.MembersTruncated = s.membersTruncated
	r.MembersRefSkipped = s.membersRefSkipped
	r.ImpactQueries = s.impactQueries
	r.ImpactTruncated = s.impactTruncated
	r.ImpactBudgetSkip = s.impactBudgetSkip
	r.ImpactFilesScanned = s.impactFilesScanned
	r.RefsScopeFiltered = s.refsScopeFiltered
	r.RefsScopeUnknown = s.refsScopeUnknown
	r.RefSessionsOutstanding = s.refSessionsOutstanding
	r.WsSymbolTruncated = r.WsSymbolMatches > symbolResultCap
	r.Terms, r.Postings = s.ws.TermStats()

	for _, d := range s.docs {
		r.SrcBytes += int64(len(d.src))
		if d != nil && d.open {
			r.OpenDocs++
		}
	}
	r.Docs = len(s.docs)

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	r.HeapAllocKB = int64(ms.HeapAlloc / 1024)
	r.HeapSysKB = int64(ms.HeapSys / 1024)
	r.HeapInuseKB = int64(ms.HeapInuse / 1024)
	r.SysKB = int64(ms.Sys / 1024)
	r.NumGC = ms.NumGC
	return r, nil
}
