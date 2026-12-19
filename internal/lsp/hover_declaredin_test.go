package lsp

import (
	"strings"
	"testing"

	"github.com/web3d/phplsp-server/internal/index"
	"github.com/web3d/phplsp-server/internal/semantic"
)

// TestDeclaredInSuffixOmitsMissingDecl 钉 spec-hover-nb-wording §2.3 第三条：
// Decl==nil 或 Decl.URI=="" ⇒ ", declared in" 整段不出现（不是空串、不是 `declared in `）。
//
// 为什么不进 cases.json（§5.2 原文）：现有 hover 用例里没有任何一条的形状是
// "成员命中但 Decl 为空"，硬造 notContains 会恒绿。这里手搓 Result 直喂 format()，
// 删掉 `r.Decl != nil && r.Decl.URI != ""` 守卫（§5.3 N2 的兜底变异同理）立刻红。
// 末段的正控让"不含 declared in"不至于退化成功能整体缺失的恒真——尾串本身坏掉时也红。
func TestDeclaredInSuffixOmitsMissingDecl(t *testing.T) {
	s := NewServer()
	for _, tc := range []struct {
		name string
		r    *semantic.Result
	}{
		{"Decl==nil", &semantic.Result{Kind: semantic.KindMethod, Name: "x", Class: "C", Decl: nil}},
		{"Decl.URI==空串", &semantic.Result{Kind: semantic.KindMethod, Name: "x", Class: "C", Decl: &index.Entry{Kind: "method", URI: ""}}},
	} {
		if md := s.format(tc.r); strings.Contains(md, "declared in") {
			t.Errorf("%s：hover 不应出现 declared in 段，got %q", tc.name, md)
		}
	}
	// 正控：Decl.URI 在手 ⇒ 尾串必须出现且取 basename（URI 原文不得漏进 markdown）。
	withURI := &semantic.Result{Kind: semantic.KindMethod, Name: "x", Class: "C",
		Decl: &index.Entry{Kind: "method", URI: "file:///var/www/app/lib/Order.php"}}
	md := s.format(withURI)
	if !strings.Contains(md, ", declared in Order.php") {
		t.Errorf("正控失败：有 URI 却没出尾串，上面的『不含』就是恒真。got %q", md)
	}
	if strings.Contains(md, "file://") || strings.Contains(md, "/var/www/") {
		t.Errorf("尾串漏了原始 URI 而非 basename：%q", md)
	}
}
