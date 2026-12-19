package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// 本文件钉 docs/spec-probe-symbol-attrs.md 的验收面：workspace/symbol 出口在探针侧的压缩
// 不能把服务端已经算好的信息丢掉。丢 kind 让 agent 分不清拿到的是类还是常量（legacy-cms 里
// query=Order 前 200 条绝大多数是常量），basename 塌缩让 3 个同名 Order.php 无法直达。

func symbolRows(t *testing.T, p *probe, raw string) []map[string]string {
	t.Helper()
	got := p.compactSymbol(json.RawMessage(raw))
	rows, ok := got.([]map[string]string)
	if !ok {
		t.Fatalf("compactSymbol 未走压缩分支，返回 %T（说明 JSON 形状对不上真实响应）", got)
	}
	return rows
}

func TestCompactSymbolKindLabel(t *testing.T) {
	raw := `[{"name":"Order","kind":5,"location":{"uri":"file:///repo/Model/Order.php","range":{"start":{"line":43,"character":6},"end":{"line":43,"character":11}}}},` +
		`{"name":"STATUS_PAYED","kind":14,"location":{"uri":"file:///repo/Model/Order.php","range":{"start":{"line":51,"character":11},"end":{"line":51,"character":23}}}},` +
		`{"name":"makeOrder","kind":6,"location":{"uri":"file:///repo/Logic/Order.php","range":{"start":{"line":88,"character":9},"end":{"line":88,"character":18}}}},` +
		`{"name":"Weird","kind":99,"location":{"uri":"file:///repo/x.php"}}]`
	rows := symbolRows(t, &probe{root: "/repo"}, raw)
	if len(rows) != 4 {
		t.Fatalf("行数 %d， want 4", len(rows))
	}
	want := []string{"class", "const", "method"}
	for i, w := range want {
		if rows[i]["kind"] != w {
			t.Errorf("rows[%d].kind = %q, want %q", i, rows[i]["kind"], w)
		}
	}
	// 未知 kind 回退数字字符串：静默丢条目比给个数字更坏（agent 无从知道这里还有东西）。
	if rows[3]["kind"] != "99" {
		t.Errorf("未知 kind 应回退数字字符串，got %q", rows[3]["kind"])
	}
}

func TestCompactSymbolRepoRelativePath(t *testing.T) {
	raw := `[{"name":"A","kind":5,"location":{"uri":"file:///repo/app/insurance/Model/Order.php"}},` +
		`{"name":"Out","kind":5,"location":{"uri":"file:///other/place/Order.php"}}]`
	rows := symbolRows(t, &probe{root: "/repo"}, raw)
	if want := "app/insurance/Model/Order.php"; rows[0]["file"] != want {
		t.Errorf("root 内路径应仓库相对化: got %q want %q", rows[0]["file"], want)
	}
	// root 外不硬造 ../：agent 拿着 ../../.. 会去错误目录开文件。
	if want := "/other/place/Order.php"; rows[1]["file"] != want {
		t.Errorf("root 外应原样保留绝对路径: got %q want %q", rows[1]["file"], want)
	}
	// 同名 basename 必须靠相对路径可区分（这条是本次改动的原始动因）。
	if rows[0]["file"] == filepath.Base(rows[0]["file"]) {
		t.Errorf("file 又塌回 basename 了: %q", rows[0]["file"])
	}
}

// TestCompactSymbolNoRootKeepsAbsolute 负控：无 root（单测直接构造 probe）时不得凭空造相对路径。
func TestCompactSymbolNoRootKeepsAbsolute(t *testing.T) {
	raw := `[{"name":"A","kind":5,"location":{"uri":"file:///repo/app/Order.php"}}]`
	rows := symbolRows(t, &probe{}, raw)
	if want := "/repo/app/Order.php"; rows[0]["file"] != want {
		t.Errorf("无 root 时应原样给绝对路径: got %q want %q", rows[0]["file"], want)
	}
}

// TestCompactSymbolUriFallback 负控：真实响应把 uri 放在 location 里，但历史上也见过顶层 uri。
// 缺 location.uri 必须回退顶层 uri——否则 file 会是空串，比错路径更难查。
// 同时钉住"缺 range 不崩、且绝不产出 line 字段"：未打开文件的 range.line 是 nil-mapper 的垃圾值。
func TestCompactSymbolUriFallback(t *testing.T) {
	raw := `[{"name":"TopOnly","kind":12,"uri":"file:///repo/fn.php"},` +
		`{"name":"NoRange","kind":5,"location":{"uri":"file:///repo/norange.php"}}]`
	rows := symbolRows(t, &probe{root: "/repo"}, raw)
	if rows[0]["file"] != "fn.php" {
		t.Errorf("顶层 uri 回退失效: got %q", rows[0]["file"])
	}
	if rows[1]["file"] != "norange.php" {
		t.Errorf("无 range 不应影响 file: got %q", rows[1]["file"])
	}
	for i, r := range rows {
		if len(r) != 3 {
			t.Fatalf("rows[%d] 字段数 %d = %v, want 3（name/kind/file）", i, len(r), r)
		}
		if _, ok := r["line"]; ok {
			t.Errorf("rows[%d] 出现了 line 字段: %q —— 索引不存行号，宁可缺字段也不给垃圾值", i, r["line"])
		}
	}
}

// TestCompactSymbolPassthroughOnShapeMismatch 负控：响应不是符号数组（例如错误对象）时原样透出，
// 不得静默压成空数组——"空数组"和"没有结果"在 A/B 打分里是两回事。
func TestCompactSymbolPassthroughOnShapeMismatch(t *testing.T) {
	p := &probe{root: "/repo"}
	for _, raw := range []string{`{"error":"boom"}`, `[{"name":"A","kind":"not-an-int"}]`} {
		got := p.compactSymbol(json.RawMessage(raw))
		if _, ok := got.(json.RawMessage); !ok {
			t.Errorf("输入 %s 应原样透出, got %T", raw, got)
		}
	}
}
