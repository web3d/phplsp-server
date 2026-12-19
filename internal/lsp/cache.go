package lsp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/web3d/phplsp-server/internal/index"
)

// fileStat 是增量失效判据：磁盘文件的 size+mtime。warm 启动时据此跳过未变更文件的 AST 重建。
type fileStat struct {
	Size  int64 `json:"size"`
	Mtime int64 `json:"mtime"` // UnixNano
}

func (st fileStat) matches(size int64, mtimeNanos int64) bool {
	return st.Size == size && st.Mtime == mtimeNanos
}

// cacheDir 返回该工作区专属的索引缓存目录（不落项目内，免污染 git / 多机不一致）。
// 优先级：$PHPLS_USERDIR → os.UserCacheDir()/phpls-go → os.TempDir()/phpls-go，末级拼 root 路径哈希。
func (s *Server) cacheDir() string {
	base := ""
	if d := os.Getenv("PHPLS_USERDIR"); d != "" {
		base = d
	} else if cd, err := os.UserCacheDir(); err == nil && cd != "" {
		base = filepath.Join(cd, "phpls-go")
	} else {
		base = filepath.Join(os.TempDir(), "phpls-go")
	}
	return filepath.Join(base, cacheKey(s.root))
}

// cacheKey 用工作区根绝对路径的哈希隔离多项目缓存。
func cacheKey(root string) string {
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:])[:16]
}

// loadCache 尝试从磁盘恢复跨文件索引 + manifest。成功且可用返回 true 并替换 s.ws/s.manifest；
// 任何读盘或版本错误一律返回 false（调用方走冷扫，fail-safe，不阻断）。
func (s *Server) loadCache() bool {
	dir := s.cacheDir()
	w, err := index.Load(filepath.Join(dir, "index.json"))
	if err != nil {
		return false
	}
	m, err := loadManifestFrom(filepath.Join(dir, "manifest.json"))
	if err != nil || len(m) == 0 {
		// 索引在但 manifest 缺失/损坏：无法安全判增量，视为不可用 → 冷扫。
		return false
	}
	s.ws = w
	s.manifest = m
	return true
}

// saveCache 落盘当前索引 + manifest（原子替换在 index.Save 内）。dirty=false 时空操作。
func (s *Server) saveCache() {
	if !s.dirty || s.root == "" {
		return
	}
	dir := s.cacheDir()
	if err := s.ws.Save(filepath.Join(dir, "index.json")); err != nil {
		return
	}
	b, err := json.Marshal(s.manifest)
	if err != nil {
		return
	}
	tmp := filepath.Join(dir, "manifest.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, filepath.Join(dir, "manifest.json"))
	s.dirty = false
}

func loadManifestFrom(path string) (map[string]fileStat, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]fileStat
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}
