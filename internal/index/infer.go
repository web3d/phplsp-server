package index

import "strings"

// inferBodyReturn 扫描一个函数/方法体（源码字节 [start,end) 内首个 `{...}`），
// 若所有 `return` 只产出唯一 `new X`（或全为 `return $this`）→ 返回 "X" / "self"；否则 ""。
//
// 为什么在索引期做：跨文件的方法（尤其 P0 后目标文件多为轻态、AST 已释放）无法在查询期
// 拿到它自己的源码体去推断返回类型，导致 `$w->go()->` 这类裸 return 链断掉。把推断前移到
// BuildFile（此刻 src 尚在），固化进 Entry.Type，查询期即可跨文件续链，且不新增常驻内存。
//
// 保守口径（与 semantic.bodyReturn 一致，宁缺毋滥）：
//   - 抽象/interface 方法无体（首个 `{` 落在 end 之外）→ 直接跳过，不误吞后续成员。
//   - 仅按“行首 return”朴素扫描：多个不同 new、或无 new 且无 $this → 留空。
func inferBodyReturn(src []byte, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(src) {
		end = len(src)
	}
	open := -1
	for i := start; i < end; i++ {
		if src[i] == '{' {
			open = i
			break
		}
	}
	if open < 0 {
		return "" // 声明内无 { → 抽象/接口方法
	}
	depth := 0
	body := ""
	for i := open; i < end; i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				body = string(src[open+1 : i])
			}
		}
		if body != "" {
			break
		}
	}
	if body == "" {
		return ""
	}
	var classes []string
	hasThis := false
	for _, ln := range strings.Split(body, "\n") {
		t := strings.TrimSpace(ln)
		if !strings.HasPrefix(t, "return") {
			continue
		}
		if strings.Contains(t, "$this") {
			hasThis = true
		}
		if k := strings.Index(t, "new "); k >= 0 {
			if rest := strings.Fields(t[k+4:]); len(rest) > 0 {
				classes = append(classes, cutReturnCall(rest[0]))
			}
		}
	}
	if len(classes) == 1 {
		return classes[0]
	}
	if len(classes) == 0 && hasThis {
		return "self"
	}
	return ""
}

// cutReturnCall 取 `Foo(...)` / `Foo();` 片段里的裸名 Foo（切到首个 `(`/空格/`;`）。
func cutReturnCall(tok string) string {
	if p := strings.IndexAny(tok, "( ;"); p >= 0 {
		return tok[:p]
	}
	return tok
}
