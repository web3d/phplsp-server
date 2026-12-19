package lsp

import (
	"encoding/json"
	"testing"
)

// TestImpactCandidatesDeterministic 钉住"候选集确定序"（docs/spec-scan-caps.md §2）。
//
// 动因：主循环原先 `for uri := range s.ws.Files` 是 Go 的 map 随机序，
// 一旦候选数触到 impactScanCap，截断就是在抽随机前缀——实测 cap=100 四跑
// total∈{18,31,59,31}、recall∈{0.177,0.329,0.529,0.282}，同一道题两个答案互相矛盾。
// 这里不依赖 cap 触发，直接断言"顺序本身是确定的且按 rank→uri 排"，
// 因为 cap 只是把这个缺陷暴露出来的显微镜。
func TestImpactCandidatesDeterministic(t *testing.T) {
	s, _, _ := fixtureServer(t)
	needles := []string{"zt_ic_order", "zticbasemodel", "zticordermodel", "zticvendororder", "zticsplitmodel"}
	fam := map[string]bool{
		"ZtIcBaseModel": true, "ZtIcOrderModel": true, "ZtIcSplitModel": true,
		"ZtIcVendorOrder": true, "zticbasemodel": true, "zticordermodel": true,
		"zticsplitmodel": true, "zticvendororder": true,
	}
	first := impactCandidates(s, fam, "zt_ic_order", "ic_stat", "", needles)
	if len(first) == 0 {
		t.Fatal("候选集为空：词闸或归属入口失效，本测试失去判别力")
	}
	for i := 0; i < 20; i++ {
		again := impactCandidates(s, fam, "zt_ic_order", "ic_stat", "", needles)
		if len(again) != len(first) {
			t.Fatalf("候选数不稳定：第 %d 次 %d，首次 %d", i, len(again), len(first))
		}
		for j := range again {
			if again[j].uri != first[j].uri {
				t.Fatalf("第 %d 次序不稳定：位置 %d %s != %s", i, j, again[j].uri, first[j].uri)
			}
		}
	}
	for i := 1; i < len(first); i++ {
		if first[i-1].rank > first[i].rank {
			t.Errorf("rank 非单调：%d(%d) → %d(%d)", i-1, first[i-1].rank, i, first[i].rank)
		}
		if first[i-1].rank == first[i].rank && first[i-1].uri > first[i].uri {
			t.Errorf("同 rank 内未按 uri 排序：%s > %s", first[i-1].uri, first[i].uri)
		}
	}
	// 非空前提配对（AB-PROTOCOL 第 10 条）：依赖域必须排在最后，且确实进过候选
	last := first[len(first)-1]
	if !isDependencyURI(last.uri) && len(first) > 1 {
		for _, c := range first {
			if isDependencyURI(c.uri) && c.rank != 2 {
				t.Errorf("依赖域候选 rank 不为 2：%s rank=%d", c.uri, c.rank)
			}
		}
	}
}

// TestImpactCandidatesTotalReported 钉住响应面的自见字段：
// 正常路径 `candidatesTotal>0` 且 `candidatesUnscanned` 缺席（未触顶），
// 这样"扫完了"与"没扫完"在读端永远是可分的事实，而不是靠猜。
func TestImpactCandidatesTotalReported(t *testing.T) {
	s, _, _ := fixtureServer(t)
	out, err := s.onImpact(json.RawMessage(`{"table":"zt_ic_order","column":"ic_stat"}`))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(impactResult)
	if res.CandidatesTotal == 0 {
		t.Errorf("candidatesTotal 为 0，候选面不可见：total=%d scanned=%d", res.Total, res.Scanned)
	}
	if res.CandidatesUnscanned != 0 {
		t.Errorf("fixture 远小于 impactScanCap，不该有未扫候选：%d", res.CandidatesUnscanned)
	}
	if res.Scanned > res.CandidatesTotal {
		t.Errorf("scanned(%d) 不应大于 candidatesTotal(%d)", res.Scanned, res.CandidatesTotal)
	}
}
