package index

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/web3d/phplsp-server/internal/parser"
)

// fileURI 把绝对路径转成 file:// URI。
func fileURI(path string) string {
	if strings.HasPrefix(path, "file://") {
		return path
	}
	return "file://" + filepath.ToSlash(path)
}

// BuildDir 递归索引目录下的 *.php，冷启动入口。
// 跳过 vendor/node_modules/.git 等常见噪声目录。返回索引的文件数。
func BuildDir(root string) (*Workspace, int, error) {
	w := New()
	count := 0
	skip := map[string]bool{"vendor": true, "node_modules": true, ".git": true, ".watch": true}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // 不因个别权限问题中断整仓索引
		}
		if d.IsDir() {
			if skip[d.Name()] && p != root {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".php") {
			return nil
		}
		src, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		f, perr := parser.Parse(src)
		if perr != nil {
			return nil
		}
		w.AddFile(BuildFile(fileURI(p), f))
		count++
		return nil
	})
	return w, count, err
}
