package lsp

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestClassFamilySetSemantics 钉 classFamily 的集合口径（docs/spec-impact-exit.md §12.2）。
//
// 这条测试是**补出来的欠账**：祖先丢失与表亲误纳两个方向的错都不会崩溃，
// 只有出口级正控的数字会打脸（v1 因此吐 253 条位点、precision 0.1496）。
// 形状取自 fixture impactcol.php：
//
//	ZtIcBaseModel（$tableName='zt_ic_order'）
//	  ├─ ZtIcOrderModel
//	  └─ ZtIcSplitModel（自己 $tableName='zt_ic_split'＝覆盖）
//	Acme\TableOwn\ZtTableBase（无关的另一棵树，用来证明不跨树乱并）
func TestClassFamilySetSemantics(t *testing.T) {
	s, _, _ := fixtureServer(t)
	order := s.ws.LookupClass("ZtIcOrderModel")
	base := s.ws.LookupClass("ZtIcBaseModel")
	split := s.ws.LookupClass("ZtIcSplitModel")
	if order == nil || base == nil || split == nil {
		t.Fatal("fixture 类没进索引：家族测试失去判别力")
	}

	fam := s.classFamily(order)
	// ① 祖先必须在。旧实现先 seed root 再调 walkAncestors，被入口守卫第一步弹回，
	//    祖先整条链静默丢失——正是这次修复的动机。
	if !fam[base.Qualified] {
		t.Errorf("家族缺祖先：classFamily(ZtIcOrderModel)=%v", keys(fam))
	}
	if !fam[order.Qualified] {
		t.Errorf("家族缺自身：%v", keys(fam))
	}
	// ② 表亲必须不在。修①之后如果后代判定写成"命中家族里任意成员就算后代"，
	//    split（共享祖先 Base 的另一支）会被算进 order 的家族——v1 的 329 宿主事故即此形。
	if fam[split.Qualified] {
		t.Errorf("表亲被误纳为后代：classFamily(ZtIcOrderModel)=%v", keys(fam))
	}
	// ③ 反方向：祖先的家族要含后代，但不能含别的表树。
	up := s.classFamily(base)
	if !up[order.Qualified] {
		t.Errorf("Base 的家族缺后代：%v", keys(up))
	}
	if !up[split.Qualified] {
		t.Errorf("Base 的家族缺自己的后代 split：%v", keys(up))
	}
	if up["Acme\\TableOwn\\ZtTableBase"] {
		t.Errorf("跨树误并无关类：%v", keys(up))
	}
}

// TestImpactHostsSkipTableOverride 钉"子类覆盖表名后不算父表宿主"——
// 归属闸一旦放水，ZtIcSplitModel 体内的 ic_stat 位点就会挂到 zt_ic_order 的头上。
func TestImpactHostsSkipTableOverride(t *testing.T) {
	s, _, texts := fixtureServer(t)
	out, err := s.onImpact(json.RawMessage(`{"table":"zt_ic_order","column":"ic_stat","withHost":true}`))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(impactResult)
	for _, h := range res.HostResolved {
		if h.Host == "ZtIcSplitModel" {
			t.Errorf("覆盖表名的子类被当成本表宿主：%v", func() []string {
				out := []string{}
				for _, h := range res.HostResolved {
					out = append(out, h.Host)
				}
				return out
			}())
		}
	}
	sm := impactSummary(res, texts)
	if strings.Contains(sm.text, "ZtIcSplitModel") || strings.Contains(sm.text, ":132") {
		t.Errorf("覆盖子类的位点混进闭集：\n%s", sm.text)
	}
	// 非空前提：这条断言与上面的否定断言同条，避免"全空也通过"的恒真闲（AB-PROTOCOL 第 10 条）
	if !strings.Contains(sm.text, "impactcol.php:47") {
		t.Errorf("主靶没抓到宿主位点：\n%s", sm.text)
	}
}
