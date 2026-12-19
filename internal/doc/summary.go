package doc

import "strings"

// Summary 把 PHPDoc 块归一成单行摘要：去掉块注释围栏（/**、每行的 *、*/）与空行，
// 把剩余各行以空格拼接。
//
// 保留 @tag 行是刻意的（勿"照注释修好"）：NB 对 ThinkPHP 风格 docblock 的 hover 本就带
// param/return 尾巴，回归用例 hover-param-doc-type 也断言其存在。@description 例外取正文。
// 下沉到本包供 index 索引期预先归一 Doc，避免 index→semantic 反向依赖。
//
// 幂等：对已归一的单行摘要再调用一次，返回同一串（无围栏可再剥）。
func Summary(block string) string {
	if block == "" {
		return ""
	}
	block = strings.ReplaceAll(block, "\r\n", "\n")
	block = strings.ReplaceAll(block, "\r", "\n")
	lines := strings.Split(block, "\n")
	var out []string
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		t = strings.TrimSpace(strings.TrimSuffix(t, "*/"))
		t = strings.TrimSpace(strings.TrimPrefix(t, "/**"))
		t = strings.TrimSpace(strings.TrimPrefix(t, "*"))
		if t == "" || t == "/" {
			continue
		}
		if strings.HasPrefix(t, "@") {
			// @description 承载正文（ThinkPHP 风格）
			if rest := strings.TrimSpace(strings.TrimPrefix(t, "@description")); rest != "" && !strings.HasPrefix(t, "@description\n") {
				out = append(out, rest)
			}
			continue
		}
		out = append(out, t)
	}
	return strings.Join(out, " ")
}
