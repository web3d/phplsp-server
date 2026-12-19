package index

import (
	"sort"
	"strings"
)

// refs.go 提供 references/rename 的工作区级倒排词索引（全局词表）。
//
// 口径与 semantic.FindIdentRuns 严格一致（跳单/双引号串、// 与 # 行注释、/* */ 块注释；
// `#[` 当属性组非注释；token = 可选 `$` 前缀 + identByte 串）。
//
// 切片 D 把 postings 从「每文件一张 map」上收为「工作区一张全局 map」：
//   - term 全局去重后分桶（桶条目从 16 万降到数万），避免 per-file map 的桶/对象开销；
//   - key 仅对新词 strings.Clone 一次，绝不持有 string(src) 子串 → 不再锚定 src 副本，
//     evict 模式得以下调后释放 src；
//   - 不进持久化，warm 载入后由 server 读 src 跑一次纯字节扫描重建（无 tree-sitter）。

// posting 是某 term 在 (fileID, startByte) 的一次出现；end = start + len(term)。
type posting struct {
	File  uint32
	Start uint32
}

// IndexRefs 扫描 src 把该文件的 token 出现写入全局词表 w.terms。
// 幂等：先按 fi.refTerms 精确剔除旧 postings 再重建，供 didChange/didSave 复用。
// 前置：fi 须经 AddFile 分配好 ID。src 仅在此扫描期使用，不持有。
func (w *Workspace) IndexRefs(fi *FileIndex, src []byte) {
	if fi == nil || fi.ID == 0 {
		return
	}
	w.purgeRefs(fi)
	if len(src) == 0 {
		return
	}
	s := string(src)
	var terms []string
	seen := map[string]bool{}
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\'' || c == '"' {
			i = skipStr(s, i)
			continue
		}
		if (c == '/' && i+1 < len(s) && s[i+1] == '/') || (c == '#' && !(i+1 < len(s) && s[i+1] == '[')) {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			i = skipBlock(s, i)
			continue
		}
		if identByte(c) || c == '$' {
			st := i
			if c == '$' {
				i++
			}
			for i < len(s) && identByte(s[i]) {
				i++
			}
			tok := s[st:i]
			w.addPosting(tok, fi.ID, uint32(st))
			if !seen[tok] {
				seen[tok] = true
				terms = append(terms, strings.Clone(tok)) // 独立小串，不锚定 s/src
			}
			continue
		}
		i++
	}
	fi.refTerms = terms
}

// addPosting 把 (fileID,start) 追加到 term 桶；新词 clone key，已有词复用既有桶（不锚定 src）。
func (w *Workspace) addPosting(tok string, file uint32, start uint32) {
	if ps, ok := w.terms[tok]; ok {
		w.terms[tok] = append(ps, posting{File: file, Start: start})
		return
	}
	w.terms[strings.Clone(tok)] = []posting{{File: file, Start: start}}
}

// purgeRefs 精确剔除某文件贡献的全部 postings（依赖 fi.refTerms）。
func (w *Workspace) purgeRefs(fi *FileIndex) {
	if len(fi.refTerms) == 0 {
		return
	}
	id := fi.ID
	for _, t := range fi.refTerms {
		ps, ok := w.terms[t]
		if !ok {
			continue
		}
		out := ps[:0]
		for _, p := range ps {
			if p.File != id {
				out = append(out, p)
			}
		}
		if len(out) == 0 {
			delete(w.terms, t)
		} else {
			w.terms[t] = out
		}
	}
	fi.refTerms = nil
}

// RunsOf 返回 word 在整个工作区的精确整词出现，按 uri 分组（各文件内 start 升序）。
func (w *Workspace) RunsOf(word string) map[string][][2]int {
	ps := w.terms[word]
	if len(ps) == 0 {
		return nil
	}
	n := len(word)
	out := make(map[string][][2]int, 4)
	for _, p := range ps {
		uri := w.uriByID[p.File]
		if uri == "" {
			continue
		}
		out[uri] = append(out[uri], [2]int{int(p.Start), int(p.Start) + n})
	}
	return out
}

// PropRuns 复刻 FindPropRuns 的工作区级版本：声明处 `$name` + 访问处裸 `name`，
// 按 uri 分组、文件内 (start) 去重升序。
func (w *Workspace) PropRuns(name string) map[string][][2]int {
	out := map[string][][2]int{}
	seen := map[[2]uint32]bool{}
	add := func(term string) {
		n := len(term)
		for _, p := range w.terms[term] {
			k := [2]uint32{p.File, p.Start}
			if seen[k] {
				continue
			}
			seen[k] = true
			uri := w.uriByID[p.File]
			if uri == "" {
				continue
			}
			out[uri] = append(out[uri], [2]int{int(p.Start), int(p.Start) + n})
		}
	}
	add("$" + name)
	add(name)
	for _, rs := range out {
		sort.Slice(rs, func(i, j int) bool { return rs[i][0] < rs[j][0] })
	}
	return out
}

func identByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func skipStr(s string, i int) int {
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

func skipBlock(s string, i int) int {
	i += 2
	for i+1 < len(s) {
		if s[i] == '*' && s[i+1] == '/' {
			return i + 2
		}
		i++
	}
	return len(s)
}
