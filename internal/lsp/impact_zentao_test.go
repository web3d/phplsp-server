package lsp

import (
	"encoding/json"
	"strings"
	"testing"
)

// impact_zentao_test.go —— `$/phpls/impact` 的禅道式表名常量回退通道（P6 第二片）。
// 靶 fixture：testdata/fixtures/impactzt.php（define 前缀拼接 + `$this->dao->from(TABLE_…)`，
// 背景 testdata/agent/results/2026-12-18-crossrepo/README.md §2）。
//
// 行号锚（改 fixture 必须同步这里与 cases.json；nl -ba 实测）：
//
//	:28  正控 A 单行链 where('impzt_title')->eq(…)　（禅道主形）
//	:34  正控 B 单行数组 where(array('impzt_title'=>…))
//	:40  正控 C 多行链（落点 select 行，from() 在 :41，靠语句窗覆盖）
//	:49  正控 D 写形 update(常量) 分行 data(array(...))，落点 :50
//	:57  负控 A 同语句点名**别表常量** TABLE_IMPZT_TASK ⇒ 拒
//	:63  负控 B 同语句点名 **runtime 态** TABLE_IMPZTSTORY_LIVE ⇒ 拒（mutation 靶）
//	:67  负控 C 注释行 ⇒ 列扫描与常量引用扫描都不产位点
//	:72  负控 D 引号串内同形文本 ⇒ 不是代码态
//	:79  负控 E 宿主类内无 from(常量) 的裸链 ⇒ 接收符归因不到常量
//	:85  负控 F nowdoc 体 ⇒ 整段是文本
//	:91  负控 G 类外顶层（变量句柄、cs.Host 不属宿主）⇒ 拒
const impactZtParams = `{"table":"impztstory","column":"impzt_title"}`

func impactZtSummary(t *testing.T, params string) (string, impactResult) {
	t.Helper()
	s, _, _ := fixtureServer(t)
	out, err := s.onImpact(json.RawMessage(params))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(impactResult)
	var kept []string
	for _, h := range res.HostResolved {
		if h.Via == "const-table" {
			kept = append(kept, "host "+h.Host+" via=const-table "+h.File+":"+itoa(h.Line))
		}
	}
	for _, st := range res.Sites {
		if st.File == "impactzt.php" {
			kept = append(kept, "site "+st.Entry+" impactzt.php:"+itoa(st.Line)+" form="+st.Form+
				" basis="+st.Basis+" via="+st.Via)
		}
	}
	for _, o := range res.OpenSamples {
		if o.File == "impactzt.php" {
			kept = append(kept, "open impactzt.php:"+itoa(o.Line))
		}
	}
	return strings.Join(kept, "\n"), res
}

// 主用例：`{"table":"impztstory"}` 必须还原到 TABLE_IMPZT_STORY（prefixed 态、前缀未知），
// 四条正控全部落判且 via 带常量名；七条负控一条不收。
func TestImpactZentaoConstChannel(t *testing.T) {
	got, res := impactZtSummary(t, impactZtParams)
	for _, want := range []string{
		"host impztStoryModel via=const-table impactzt.php:28",
		"site predicate impactzt.php:28 form=literal basis=anchor via=const-table:TABLE_IMPZT_STORY",
		"site predicate impactzt.php:34 form=literal basis=anchor via=const-table:TABLE_IMPZT_STORY",
		"site projection impactzt.php:40 form=proj basis=anchor via=const-table:TABLE_IMPZT_STORY",
		"site write impactzt.php:50 form=literal basis=anchor via=const-table:TABLE_IMPZT_STORY",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("常量通道正控欠报，缺 %q\n实得：\n%s", want, got)
		}
	}
	// 前缀未知：查询与回显都不许凭空造 zt_ 名（query 原样回显 impztstory）。
	if res.Query.Table != "impztstory" {
		t.Errorf("query.table 回显被改写：%q", res.Query.Table)
	}
	// 负控逐行钉死（AB-PROTOCOL 第 10 条：负控必须与正向锚配对在场）。
	for _, bad := range []string{":57", ":63", ":67", ":72", ":79", ":85", ":91"} {
		if strings.Contains(got, "impactzt.php"+bad) {
			t.Errorf("负控翻红：impactzt.php%s 被判成本表位点\n%s", bad, got)
		}
	}
	if res.Total != 4 {
		t.Errorf("期望 total=4（四条正控），实得 %d\n%s", res.Total, got)
	}
	if res.Counts.Predicate != 2 || res.Counts.Write != 1 || res.Counts.Projection != 1 {
		t.Errorf("counts 分桶异常：%+v", res.Counts)
	}
	// 有结果 ⇒ emptyReason 键必须缺席（spec-empty-answer-reasons §2 规则 1）。
	if res.EmptyReason != "" {
		t.Errorf("有结果时 emptyReason 不应出现：%q", res.EmptyReason)
	}
}

// 查询方自带前缀（物理名 zt_impztstory）走**后缀通道**命中 logical；出口自己绝不展开占位。
func TestImpactZentaoPrefixedQuerySide(t *testing.T) {
	got, _ := impactZtSummary(t, `{"table":"zt_impztstory","column":"impzt_title"}`)
	if !strings.Contains(got, "site predicate impactzt.php:28") {
		t.Errorf("带前缀查询未按 logical 后缀命中\n%s", got)
	}
	if strings.Contains(got, "via=const-table:TABLE_IMPZTSTORY_LIVE") {
		t.Errorf("runtime 态常量经后缀通道混进命中：%s", got)
	}
}

// runtime 守卫的显式面：TABLE_IMPZTSTORY_LIVE 名字直指被查表也不得成为宿主证据。
func TestImpactZentaoRuntimeGuard(t *testing.T) {
	got, res := impactZtSummary(t, impactZtParams)
	if strings.Contains(got, "impactzt.php:63") {
		t.Fatalf("runtime 态位点被收（mutation 靶）：\n%s", got)
	}
	// 通道激活的宿主只有 define 命中的文件里的类；liveTitle 与 :63 同文件，
	// 宿主在场但该行必须被语句窗复核拒掉。
	if !strings.Contains(got, "host impztStoryModel via=const-table") {
		t.Errorf("宿主通道未激活，runtime 拒收断言失去配对：%s", got)
	}
	if res.Total == 0 {
		t.Fatal("空结果让 notContains 失去判别力")
	}
}

// 回归面守卫：literal 通道命中的表（zt_ic_miss）不得出现任何 const-table 痕迹——
// ThinkPHP 形状的字节面与成本都不许被新通道扰动。
func TestImpactZentaoLiteralChannelUntouched(t *testing.T) {
	s, _, _ := fixtureServer(t)
	out, err := s.onImpact(json.RawMessage(impactMissParams))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(impactResult)
	if res.Total == 0 {
		t.Fatal("zt_ic_miss 正控本就应有位点，0 说明测试前提塌了")
	}
	for _, st := range res.Sites {
		if strings.HasPrefix(st.Via, "const-table") {
			t.Errorf("literal 通道查询冒出 const-table via：%+v", st)
		}
	}
	for _, h := range res.HostResolved {
		if h.Via == "const-table" {
			t.Errorf("literal 通道 hostResolved 被常量通道污染：%+v", h)
		}
	}
}

// 空靶不猜：本仓没有这张表的常量宿主 ⇒ total=0 且归因 target-not-resolved，
// 不许把 impzt 词面的别的表位点搬过来。
func TestImpactZentaoUnknownTableReason(t *testing.T) {
	got, res := impactZtSummary(t, `{"table":"impzt_nosuch","column":"impzt_title"}`)
	if res.Total != 0 {
		t.Fatalf("未知表不应有位点：%s", got)
	}
	if res.EmptyReason != reasonTargetNotResolved {
		t.Errorf("空答归因应为 %q，实得 %q", reasonTargetNotResolved, res.EmptyReason)
	}
}
