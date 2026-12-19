package lsp

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/web3d/phplsp-server/internal/positions"
)

const (
	// scanCap 单次工作区扫描索引的文件上限，防止超大仓库把内存撑爆。
	scanCap = 30000
	// maxFileBytes 超过此大小的 PHP 文件跳过（生成的 stub/缓存等）。
	maxFileBytes = 1 << 20 // 1 MiB
)

// ignoreDirs 是扫描时跳过的目录名（非源码/版本控制/构建产物）。
// 注意：保留 vendor —— 第三方库的跨文件跳转有实际价值。
var ignoreDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true, ".idea": true, ".vscode": true,
	"node_modules": true, "dist": true, "build": true, "target": true,
	"cache": true, ".cache": true, "__pycache__": true, ".qoder": true,
}

// scanWorkspace 遍历工作区根目录，把所有未打开的 .php 文件解析并索引进 ws/docs，
// 使跨文件 definition/references/completion 无需客户端先打开目标即可命中。
// 幂等：只跑一次。initialize→initialized 触发，运行在串行帧循环里，无线程竞争。
//
// P1 增量：先尝试 loadCache 恢复上次索引 + manifest；命中且磁盘 size+mtime 未变的文件，
// 直接挂"轻态"docState（读 src 供 references，复用缓存 FileIndex），跳过 tree-sitter Parse。
// 变更/新增文件走 loadLight 重析并更新 manifest；磁盘已删的缓存项在完整扫描后剪除。
// 任何缓存读写失败都回退冷扫（fail-safe）。扫描结束落一次盘。
func (s *Server) scanWorkspace() {
	if s.indexed {
		return
	}
	s.indexed = true
	if s.root == "" {
		return
	}
	root := s.root
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return
	}
	warm := s.loadCache()
	s.warmScan = warm // 观测位：冷/热一致性哨兵用（spec-harness-consolidation §6），不改任何行为
	if !warm {
		s.manifest = map[string]fileStat{}
	}
	count := 0
	hitCap := false
	seen := map[string]bool{}
	_ = filepath.WalkDir(root, func(path string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil // 跳过不可读的目录项
		}
		if de.IsDir() {
			if path != root && ignoreDirs[de.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if count >= scanCap {
			hitCap = true
			return filepath.SkipAll
		}
		if !strings.HasSuffix(path, ".php") {
			return nil
		}
		uri := pathToURI(path)
		if d, ok := s.docs[uri]; ok && d.open {
			seen[uri] = true // 编辑器已打开，保留其内存内容与 AST
			return nil
		}
		st, serr := os.Stat(path)
		if serr != nil {
			return nil
		}
		size := st.Size()
		if size == 0 || size > maxFileBytes {
			return nil
		}
		// warm：磁盘未变更 → 复用缓存 FileIndex，跳过 tree-sitter Parse。
		// 但倒排 postings 不再持久化，需读 src 跑一次纯字节扫描重建（无 cgo、廉价）。
		if warm {
			if fi, has := s.ws.Files[uri]; has {
				if m, ok := s.manifest[uri]; ok && m.matches(size, st.ModTime().UnixNano()) {
					src, rerr := os.ReadFile(path)
					if rerr != nil || len(src) == 0 {
						return nil
					}
					s.ws.IndexRefs(fi, src)
					if s.evictScanSrc {
						// 低内存模式：postings 已建，src/mapper 不常驻，references 命中位置按需读盘。
						s.docs[uri] = &docState{fi: fi, open: false}
					} else {
						s.docs[uri] = &docState{src: src, fi: fi, mapper: positions.NewMapper(src), open: false}
					}
					seen[uri] = true
					count++
					return nil
				}
			}
		}
		// 冷扫 / 变更：读盘轻索引重建，刷新 manifest。
		src, rerr := os.ReadFile(path)
		if rerr != nil || len(src) == 0 {
			return nil
		}
		s.ws.RemoveFile(uri)
		s.loadLight(uri, src)
		s.manifest[uri] = fileStat{Size: size, Mtime: st.ModTime().UnixNano()}
		seen[uri] = true
		count++
		return nil
	})
	// 仅完整扫描（未触 cap）时才剪除磁盘已删除的缓存项，避免把 cap 外的有效缓存误删。
	if warm && !hitCap {
		for uri := range s.ws.Files {
			if seen[uri] {
				continue
			}
			if d, ok := s.docs[uri]; ok && d.open {
				continue // 编辑器打开的（本轮不在 seen）保留
			}
			s.ws.RemoveFile(uri)
			delete(s.docs, uri)
			delete(s.manifest, uri)
		}
		s.dirty = true
	}
	s.saveCache()
}

// ensureDoc 若某 file:// URI 尚未载入，则按需读盘解析并入索引。
// 成功返回 true。非 .php 或不可读则 false。
func (s *Server) ensureDoc(uri string) bool {
	if _, ok := s.docs[uri]; ok {
		return true
	}
	path := uriToAbsPath(uri)
	if path == "" || !strings.HasSuffix(path, ".php") {
		return false
	}
	src, err := os.ReadFile(path)
	if err != nil || len(src) == 0 || len(src) > maxFileBytes {
		return false
	}
	s.loadLight(uri, src)
	return true
}

// pathToURI 把绝对路径转成 file:// URI（对路径段做百分号编码）。
func pathToURI(path string) string {
	if !filepath.IsAbs(path) {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
	}
	// url.URL{Path: ...} 会对 "/" 保留、对空格等编码为 %20。
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	return u.String()
}

// uriToAbsPath 把 file:// URI 还原为本地绝对路径（百分号解码）。
func uriToAbsPath(uri string) string {
	if !strings.HasPrefix(uri, "file://") {
		return ""
	}
	rest := strings.TrimPrefix(uri, "file://")
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	if decoded, err := url.PathUnescape(rest); err == nil {
		rest = decoded
	}
	// Windows 形如 file:///C:/x → /C:/x，需去前导斜杠；本项目 Linux 下无需。
	return rest
}

// evictScanSrcFromEnv 读 PHPLS_EVICT_SCAN_SRC。缺省/空/"0"/"false"/"FALSE" → false（默认关）；
// 其它非空值 → true。沿用 config 包 PHPLS_COLD_START 的取值约定，保持配置风格一致。
func evictScanSrcFromEnv() bool {
	v := os.Getenv("PHPLS_EVICT_SCAN_SRC")
	if v == "" {
		return false
	}
	switch v {
	case "0", "false", "FALSE":
		return false
	}
	return true
}

// docBytes 返回某文档源码用于跨文件全文扫描。已常驻（keep 模式/已打开）直接用；
// evict 模式下扫描文件 src==nil → 按路径从磁盘现读，**不回填 d.src**（否则又变常驻、开关失效）。
func (s *Server) docBytes(uri string, d *docState) []byte {
	if d != nil && len(d.src) > 0 {
		return d.src
	}
	if p := uriToAbsPath(uri); p != "" && strings.HasSuffix(p, ".php") {
		if b, err := os.ReadFile(p); err == nil {
			return b
		}
	}
	return nil
}

// docMapper 返回某文档的字节↔位置换算器。已常驻直接用；否则用现读源码临时构造（用完即弃，不常驻）。
func (s *Server) docMapper(uri string, d *docState) *positions.Mapper {
	if d != nil && d.mapper != nil {
		return d.mapper
	}
	return positions.NewMapper(s.docBytes(uri, d))
}
