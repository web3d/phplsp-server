package index

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// snapshot 是落盘格式：仅存单文件索引，载入时重建全局映射。
type snapshot struct {
	Version int
	Files   []*FileIndex
}

// Save 把索引写入 path（原子替换）。
func (w *Workspace) Save(path string) error {
	s := snapshot{Version: w.Version}
	for _, fi := range w.Files {
		s.Files = append(s.Files, fi)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	b, err := json.Marshal(&s)
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load 从 path 读回索引。版本不符或文件缺失时返回 error（调用方应走冷启动重建）。
func Load(path string) (*Workspace, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Version != IDXVersion {
		return nil, fmt.Errorf("index version mismatch: got %d want %d", s.Version, IDXVersion)
	}
	w := New()
	for _, fi := range s.Files {
		w.AddFile(fi)
	}
	return w, nil
}
