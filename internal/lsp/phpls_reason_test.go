package lsp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件钉 docs/spec-empty-answer-reasons.md §2 的契约与 §3 的三条负控（N1/N2/N3）。
//
// 断言一律打在 **marshal 之后的 JSON** 上，不读结构体字段：契约的内容就是"响应里有没有
// 这个键"（§2 规则 3 的兼容红线落在键本身），只读字段会漏掉"漏了 omitempty ⇒ 序列化出
// `emptyReason:""` 空壳"这类形状回归——同 trace_test.go V4 那次教训（去掉 omitempty 才逼出来）。
//
// 三条负控（§3"不可省"）分别由 TestEmptyReasonGuardN1/N2/N3 承担，各自在注释里写明
// "改哪一行会翻红"；本包的变异取证输出随片归档在 testdata/agent/results/（主控接线）。

// reasonProbe 跑一次非标准出口查询，回顶层键 map + 原始 JSON 文本。
// 入参走 `query` 裸 JSON 同义通道（AB-PROTOCOL 第 18 条①），与 harness 透传 c.Params 一致。
func reasonProbe(t *testing.T, s *Server, exit, params string) (map[string]json.RawMessage, string) {
	t.Helper()
	var (
		out any
		err error
	)
	switch exit {
	case "table":
		out, err = s.onTable(json.RawMessage(params))
	case "members":
		out, err = s.onMembers(json.RawMessage(params))
	case "impact":
		out, err = s.onImpact(json.RawMessage(params))
	default:
		t.Fatalf("未知出口 %q", exit)
	}
	if err != nil {
		t.Fatalf("%s %s 报错：%v", exit, params, err)
	}
	raw := rawJSON(out)
	var m map[string]json.RawMessage
	if e := json.Unmarshal(raw, &m); e != nil {
		t.Fatalf("%s %s 响应不是 JSON object：%v / %s", exit, params, e, trunc(string(raw)))
	}
	return m, string(raw)
}

// reasonField 取顶层 emptyReason：present 是**键是否存在**（不是值是否非空），
// 所以 `{"emptyReason":""}` 这种 omitempty 丢失的形状也会以 present=true/val="" 露出来。
func reasonField(m map[string]json.RawMessage) (val string, present bool) {
	raw, has := m["emptyReason"]
	if !has {
		return "", false
	}
	if e := json.Unmarshal(raw, &val); e != nil {
		return "<非字符串:" + string(raw) + ",>", true
	}
	return val, true
}

// reasonInt 取顶层计数字段（total / sitesTotal），用于给"键缺席"类断言配对前提。
func reasonInt(t *testing.T, m map[string]json.RawMessage, key string) int {
	t.Helper()
	raw, has := m[key]
	if !has {
		t.Fatalf("响应没有 %s 键，无法配对前提", key)
	}
	var n int
	if e := json.Unmarshal(raw, &n); e != nil {
		t.Fatalf("%s 不是数字：%s", key, string(raw))
	}
	return n
}

func reasonTotal(t *testing.T, m map[string]json.RawMessage) int {
	return reasonInt(t, m, "total")
}

// assertReason 是 §2 规则 1 的机器化：want=="" ⇒ 键缺席**且回答非空**（非空前提，缺了它就
// 是永绿装饰）；want!="" ⇒ 键在、值精确等于 want，且 `total==0`（空答才配归因）。
// 封闭集校验顺带在这里做——集外值任何一条用例都不该出现（§2"只有这五个，新增即改规格"）。
func assertReason(t *testing.T, s *Server, exit, params, want string) {
	t.Helper()
	m, raw := reasonProbe(t, s, exit, params)
	got, present := reasonField(m)
	total := reasonTotal(t, m)
	if want == "" {
		if present {
			t.Errorf("[%s %s] 有结果时不该出现 emptyReason（§2 规则 1），实得 %q｜total=%d", exit, params, got, total)
		}
		if total == 0 {
			t.Errorf("[%s %s] 非空前提不成立：total=0 ⇒ 这条断言恒真，测不到任何东西", exit, params)
		}
		return
	}
	if !present {
		t.Errorf("[%s %s] 空答缺 emptyReason（§2 规则 1：total=0 必须有且仅有一个）｜原始响应 %s", exit, params, trunc(raw))
		return
	}
	if got != want {
		t.Errorf("[%s %s] emptyReason=%q，期望 %q", exit, params, got, want)
	}
	if emptyReasonRank(got) == 0 {
		t.Errorf("[%s %s] emptyReason=%q 不在封闭集内（§2）", exit, params, got)
	}
	if total != 0 {
		t.Errorf("[%s %s] 落了 emptyReason 却 total=%d：自相矛盾（§2 规则 1）", exit, params, total)
	}
}

// reasonFixtureCase 是一条 §3 验收用例（exit + 入参 + 期望归因）。
type reasonFixtureCase struct {
	id     string
	exit   string
	params string
	want   string // ""＝键必须缺席（且自带非空前提）
	accept string // 对应 spec §3 的验收编号，写进失败信息便于对账
}

// TestEmptyReasonContractTable 把 §3 验收表 A1–A8 与三出口的其余分支一次跑完。
func TestEmptyReasonContractTable(t *testing.T) {
	s, _, _ := fixtureServer(t)
	// members 的 empty-param 要"什么都没填 ⇒ 整次为空"才有落键机会：fixture 仓里
	// 空 name + 空 host 会把全仓成员都回出来（total>0 ⇒ 键必须缺席，见下面 members-blank-all）。
	// 所以这条需要一个**空工作区**，同时钉住"empty-param 与 target-not-resolved 是两个值"。
	bare := NewServer()

	cases := []reasonFixtureCase{
		// ── $/phpls/table ──
		{"table-blank", "table", `{"table":""}`, reasonEmptyParam, "A1"},
		{"table-absent-param", "table", `{}`, reasonEmptyParam, "A1"},
		{"table-unknown-name", "table", `{"table":"zz_no_such_table"}`, reasonTargetNotResolved, "A2"},
		{"table-hit", "table", `{"table":"zt_own_base"}`, "", "A3"},
		{"table-typo-key", "table", `{"tabel":"zt_own_base"}`, "unknown-keys:[tabel]", "§2 第三行"},
		// 跨仓实测 §3 第 2 例：column 写在顶层键上＝白名单外键，此前 total=0 且无 warn。
		{"table-wrong-exit-key", "table", `{"column":"get.status"}`, "unknown-keys:[column]", "§2 第三行"},

		// ── $/phpls/impact ──
		{"impact-no-target", "impact", `{"column":"ic_stat"}`, reasonEmptyParam, "A4"},
		{"impact-no-column", "impact", `{"table":"zt_ic_order"}`, reasonEmptyParam, "A4"},
		{"impact-bogus-table", "impact", `{"table":"zz_no_such_table","column":"ic_stat"}`, reasonTargetNotResolved, "§2 第四行"},
		{"impact-resolved-no-site", "impact", `{"table":"zt_ic_order","column":"zz_nocol"}`, reasonNoMatch, "A5"},
		{"impact-hit", "impact", `{"table":"zt_ic_order","column":"ic_stat"}`, "", "A7 前半"},
		{"impact-unknown-key-with-hits", "impact", `{"table":"zt_ic_order","column":"ic_stat","colunm":"x"}`, "", "A7"},
		{"impact-small-limit", "impact", `{"table":"zt_ic_order","column":"ic_stat","limit":1}`, "", "A8"},
		{"impact-unknown-key-empty", "impact", `{"table":"zt_ic_order","column":"zz_nocol","colunm":"x"}`, "unknown-keys:[colunm]", "§2 第三行/规则 2"},

		// ── $/phpls/members ──
		{"members-blank-idx", "members", `{"name":"","host":""}`, reasonEmptyParam, "§2 第二行"},
		{"members-blank-all", "members", `{"name":"","host":""}`, "", "§2 规则 1（有结果不许落键）"},
		{"members-no-host", "members", `{"host":"ZtIcNoSuchKlass"}`, reasonTargetNotResolved, "§2 第四行"},
		{"members-no-decoy-name", "members", `{"name":"zz_no_such_member_zz","host":"ZtIcBaseModel"}`, reasonNoMatch, "§2 第一行"},
		{"members-unknown-key", "members", `{"name":"zz_no_such_member_zz","colunm":"x"}`, "unknown-keys:[colunm]", "§2 第三行"},
		{"members-hit", "members", `{"name":"buildWhere","host":"ZtIcBaseModel"}`, "", "§2 规则 1"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.id, func(t *testing.T) {
			srv := s
			if c.id == "members-blank-idx" {
				srv = bare
			}
			t.Logf("spec §3 %s｜%s %s → emptyReason=%q", c.accept, c.exit, c.params, c.want)
			assertReason(t, srv, c.exit, c.params, c.want)
		})
	}
}

// TestImpactUnknownKeyKeepsWarnAndReasonApart 钉 §2 规则 2：`warn` 与 `emptyReason` 不合并。
//
// A7 有结果 ⇒ warn 有值而 emptyReason **缺席**；把同一入参换成无位点的列 ⇒ 两者同时出现。
// 负控 N3 的一半靶点在这里：若实现"拿 warn 代替 emptyReason"，下面第二条断言立刻翻红。
func TestImpactUnknownKeyKeepsWarnAndReasonApart(t *testing.T) {
	s, _, _ := fixtureServer(t)
	withHits, rawHits := reasonProbe(t, s, "impact", `{"table":"zt_ic_order","column":"ic_stat","colunm":"x"}`)
	if got := string(withHits["warn"]); got != `"unknown-keys:[colunm]"` {
		t.Fatalf("A7 的 warn 面变了：%s｜%s", got, trunc(rawHits))
	}
	if _, present := reasonField(withHits); present {
		t.Errorf("A7 有结果却落了 emptyReason（§2 规则 1）：%s", trunc(rawHits))
	}
	if total := reasonTotal(t, withHits); total == 0 {
		t.Fatalf("A7 非空前提不成立：zt_ic_order/ic_stat 在 fixture 上回 0 条，下面的配对断言会恒真")
	}

	// 同一条畸形入参，把列换成没有位点的列：warn 与 emptyReason 必须**同时**在场（规则 2 合法形状）。
	empty, rawEmpty := reasonProbe(t, s, "impact", `{"table":"zt_ic_order","column":"zz_nocol","colunm":"x"}`)
	if got := string(empty["warn"]); got != `"unknown-keys:[colunm]"` {
		t.Errorf("空答侧 warn 丢了：%s｜%s", got, trunc(rawEmpty))
	}
	if got, present := reasonField(empty); !present || got != "unknown-keys:[colunm]" {
		t.Errorf("空答侧 emptyReason=%q present=%v，期望 unknown-keys:[colunm]", got, present)
	}
	if total := reasonTotal(t, empty); total != 0 {
		t.Errorf("期望 total=0 的空答，实得 %d", total)
	}
}

// TestEmptyReasonWireShape 钉 §2 规则 3 的字节面：新键一律**追加在末尾**，
// 既有键的次序与文本一字不动（客户端旧行为只可能"多认一个键"，不可能少认）。
// 同时把三出口的空答原文打出来，供片归档时人核对形状。
func TestEmptyReasonWireShape(t *testing.T) {
	s, _, _ := fixtureServer(t)
	for _, c := range []struct{ exit, params string }{
		{"table", `{"table":"zz_no_such_table"}`},
		{"members", `{"host":"ZtIcNoSuchKlass"}`},
		{"impact", `{"table":"zt_ic_order","column":"zz_nocol"}`},
		{"impact", `{"table":"zt_ic_order","column":"zz_nocol","colunm":"x"}`},
	} {
		m, raw := reasonProbe(t, s, c.exit, c.params)
		if _, present := reasonField(m); !present {
			t.Fatalf("[%s %s] 空答没落键：%s", c.exit, c.params, trunc(raw))
		}
		iReason, iTotal := strings.LastIndex(raw, `"emptyReason"`), strings.Index(raw, `"total"`)
		if iReason < 0 || iTotal < 0 || iReason < iTotal || !strings.HasSuffix(raw, `"}`) {
			t.Errorf("[%s %s] emptyReason 不是追加在最末的键（既有键序被动过？）：%s", c.exit, c.params, trunc(raw))
		}
		t.Logf("wire %s %s → …%s", c.exit, c.params, raw[iReason-1:])
		if strings.Contains(raw, `"emptyReason":""`) {
			t.Errorf("[%s %s] 落出了空壳值，omitempty 丢失：%s", c.exit, c.params, trunc(raw))
		}
		if !json.Valid([]byte(raw)) {
			t.Errorf("[%s %s] 响应不是合法 JSON", c.exit, c.params)
		}
	}
}

// TestImpactHostUnresolvedStillErrors 钉 A6：host 查无此类**继续报错**，不许退化成回空对象。
// 规格里 target-not-resolved 只给"没有别的信号"的分支；impact 这条已有显式错误，改动即回归。
func TestImpactHostUnresolvedStillErrors(t *testing.T) {
	s, _, _ := fixtureServer(t)
	out, err := s.onImpact(json.RawMessage(`{"host":"ZtIcNoSuch","column":"ic_stat"}`))
	if err == nil {
		t.Fatalf("A6 要求报错，实得响应 %v", out)
	}
	if out != nil {
		t.Errorf("A6 报错时不该同时回一个空对象：%v", out)
	}
	if !strings.Contains(err.Error(), "host") {
		t.Errorf("错误信息不再点名 host，读端定位不到成因：%v", err)
	}
}

// TestEmptyReasonGuardN1 是负控 N1 的守卫：实现若把 `emptyReason` **无条件写成 no-match**
// （最常见的"假修"：在写入口塞个默认值，或在出口开头先落 no-match 再指望后面覆盖），
// A1/A2/A4 三条当场翻红——因为它们期望的是 empty-param / target-not-resolved，不是 no-match。
//
// 变异位点（取证时临时改、跑完还原）：`internal/lsp/phpls_reason.go` 的
// `writeEmptyReason` 里把 `*dst = reason` 改成 `*dst = reasonNoMatch`。
func TestEmptyReasonGuardN1(t *testing.T) {
	s, _, _ := fixtureServer(t)
	bare := NewServer()
	// 这三条**必须各不相同**：恒写 no-match 的实现能同时骗过"有 reason 就行"的弱断言。
	assertReason(t, s, "table", `{"table":""}`, reasonEmptyParam)
	assertReason(t, s, "table", `{"table":"zz_no_such_table"}`, reasonTargetNotResolved)
	assertReason(t, s, "impact", `{"column":"ic_stat"}`, reasonEmptyParam)
	assertReason(t, bare, "members", `{"name":"","host":""}`, reasonEmptyParam)
	// 反向哨兵：A5 才是 no-match 的唯一合法归属，N1 的假修在这里会"碰巧对一条"，
	// 所以本条连同上面四条一起跑——弱断言只留这条就等于没断。
	assertReason(t, s, "impact", `{"table":"zt_ic_order","column":"zz_nocol"}`, reasonNoMatch)
}

// TestEmptyReasonGuardN2 是负控 N2 的守卫：实现若**忽略 total>0 分支**（写入口不再按
// 回答大小裁决），A3/A7 两条翻红——它们的前提是"响应非空**且**不含 emptyReason 键"。
//
// 变异位点：`writeEmptyReason` 里删掉 `if answerSize > 0 { *dst = ""; return "" }` 这一段。
// 之所以能在**出口不改**的前提下翻红，是因为三出口都把诊断**无条件**算出来交给写入口
// （见 table.go / members.go / impact.go 的调用处），裁决权只在公共件里（§5）。
func TestEmptyReasonGuardN2(t *testing.T) {
	s, _, _ := fixtureServer(t)
	assertReason(t, s, "table", `{"table":"zt_own_base"}`, "")
	assertReason(t, s, "impact", `{"table":"zt_ic_order","column":"ic_stat","colunm":"x"}`, "")
	assertReason(t, s, "impact", `{"table":"zt_ic_order","column":"ic_stat"}`, "")
	assertReason(t, s, "impact", `{"table":"zt_ic_order","column":"ic_stat","limit":1}`, "") // A8
	assertReason(t, s, "members", `{"name":"buildWhere","host":"ZtIcBaseModel"}`, "")
	// table 的 sites 与 classes 平级：classes=0 而 sitesTotal>0 时回答**并不空**，同样不许落键。
	// 这条不需要变异就有鉴别力——它专钉"answerSize 只数 total、漏算 sites 段"的写法。
	m, raw := reasonProbe(t, s, "table", `{"table":"zt_site_alpha"}`)
	if reasonTotal(t, m) != 0 {
		t.Fatalf("前提变了：zt_site_alpha 如今有了宿主声明类（total=%d），这条测不到 sites 段的语义", reasonTotal(t, m))
	}
	if reasonInt(t, m, "sitesTotal") == 0 {
		t.Fatal("前提不成立：sitesTotal=0 ⇒ \"不落键\"成了恒真空话（对齐 §5.2 M8 的教训）")
	}
	if got, present := reasonField(m); present {
		t.Errorf("classes=0 但 sitesTotal>0 的回答落了 emptyReason=%q：有位点的回答被标成空答｜%s", got, trunc(raw))
	}
}

// TestEmptyReasonGuardN3 是负控 N3 的守卫：实现若**拿 warn 代替 emptyReason**
// （A5 只在 warn 里写一句"没找到"，或干脆不新增键），本条翻红——
// A5 必须在**顶层键 emptyReason** 上给出 no-match。
//
// 变异位点：把 impact.go 末尾的 `writeEmptyReason(&res.EmptyReason, res.Total, diagnosis)`
// 换成 `res.Warn = impactWarn(res.Warn, diagnosis)`（即"只用既有 warn 表达归因"）。
func TestEmptyReasonGuardN3(t *testing.T) {
	s, _, _ := fixtureServer(t)
	m, raw := reasonProbe(t, s, "impact", `{"table":"zt_ic_order","column":"zz_nocol"}`)
	got, present := reasonField(m)
	if !present {
		t.Fatalf("A5 没有顶层 emptyReason 键（只有 warn 不算，§2 规则 2 明确不合并）｜原始响应 %s", trunc(raw))
	}
	if got != reasonNoMatch {
		t.Errorf("A5 emptyReason=%q，期望 %q", got, reasonNoMatch)
	}
	if w := string(m["warn"]); w != "" && w != `null` {
		t.Errorf("A5 的归因被塞进 warn 了（N3 的形状）：warn=%s", w)
	}
}

// TestWriteEmptyReasonInvariants 直接钉公共件的裁决表——三出口共用它，所以这里一次钉住：
// 封闭集、有结果压制、优先级归并、同级先到先得。
func TestWriteEmptyReasonInvariants(t *testing.T) {
	t.Run("closed-set", func(t *testing.T) {
		for _, bad := range []string{"", "no_such_reason", "unknown-keys", "MATCH", "empty-param "} {
			v := ""
			if got := writeEmptyReason(&v, 0, bad); got != "" || v != "" {
				t.Errorf("集外/空值 %q 竟被写入：%q（§2 封闭集）", bad, v)
			}
		}
		for _, good := range []string{reasonNoMatch, reasonEmptyParam, reasonTargetNotResolved, reasonScanCapped, "unknown-keys:[a,b]"} {
			v := ""
			if got := writeEmptyReason(&v, 0, good); got != good || v != good {
				t.Errorf("集内值 %q 落键失败：got=%q dst=%q", good, got, v)
			}
		}
	})
	t.Run("suppress-when-answered", func(t *testing.T) {
		v := reasonNoMatch
		if got := writeEmptyReason(&v, 3, reasonNoMatch); got != "" || v != "" {
			t.Errorf("answerSize=3 时键必须整个缺席，实得 got=%q dst=%q（§2 规则 1）", got, v)
		}
	})
	t.Run("precedence", func(t *testing.T) {
		// 归并结果由 emptyReasonRank 定，与写入先后无关（强诊断任何时候都盖过弱诊断）。
		// 序本身是拍板项（§2 只钉"有且仅有一个"），理由见 emptyReasonRank 的注释。
		type row struct {
			writes []string
			want   string
		}
		for _, r := range []row{
			{[]string{reasonNoMatch, reasonScanCapped, reasonTargetNotResolved, reasonEmptyParam, "unknown-keys:[x]"}, "unknown-keys:[x]"},
			{[]string{"unknown-keys:[x]", reasonNoMatch}, "unknown-keys:[x]"},
			{[]string{reasonScanCapped, reasonNoMatch}, reasonScanCapped},
			{[]string{reasonNoMatch, reasonScanCapped}, reasonScanCapped},
			{[]string{reasonTargetNotResolved, reasonEmptyParam}, reasonEmptyParam},
			{[]string{reasonNoMatch}, reasonNoMatch},
		} {
			v := ""
			for _, wr := range r.writes {
				writeEmptyReason(&v, 0, wr)
			}
			if v != r.want {
				t.Errorf("归并结果=%q，期望 %q（写入序 %v）", v, r.want, r.writes)
			}
		}
		// 同级先到先得：第二条不得改写第一条的文本（unknown-keys 的键列表不同也不覆盖）。
		v := ""
		writeEmptyReason(&v, 0, "unknown-keys:[b]")
		writeEmptyReason(&v, 0, "unknown-keys:[a]")
		if v != "unknown-keys:[b]" {
			t.Errorf("同级归并改了先落的价值：%q", v)
		}
	})
}

// TestImpactScanCappedReason 在**真实触顶路径**上钉 §2 表第五行：候选文件数越过
// `impactScanCap` ⇒ `budgetSkipped=true` 且整次为空 ⇒ `emptyReason=scan-capped`。
//
// 为什么不用小 `limit` 造：`limit` 触顶时回答有内容（A8），non-goal 2 明确 scan-capped
// 只表达"整次放弃"，拿它凑数会把两种语义又并回一个值。
// 造法：1501 个只带**注释**的诱饵文件——注释里有表名与列名 ⇒ 过词闸与文件闸，
// 但 `ScanColumnSites` 一条位点都收不到 ⇒ 扫到触顶、结果为空。
func TestImpactScanCappedReason(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPLS_USERDIR", t.TempDir()) // 索引缓存隔离，绝不在仓里落盘
	s := NewServer()
	host := []byte("<?php\nclass ZtCapBaseModel {\n  protected $tableName = 'zt_cap_order';\n}\n")
	if err := os.WriteFile(filepath.Join(dir, "caphost.php"), host, 0o644); err != nil {
		t.Fatal(err)
	}
	s.OpenDocument("file:///"+filepath.Join(dir, "caphost.php"), host)
	for i := 0; i <= impactScanCap; i++ {
		name := fmt.Sprintf("capdecoy%05d.php", i)
		src := []byte("<?php\n// zt_cap_order ic_capcol 只出现在注释里：过闸但不产位点\nclass ZtCapDecoy" +
			fmt.Sprintf("%05d", i) + " {}\n")
		if err := os.WriteFile(filepath.Join(dir, name), src, 0o644); err != nil {
			t.Fatal(err)
		}
		s.OpenDocument("file:///"+filepath.Join(dir, name), src)
	}
	m, raw := reasonProbe(t, s, "impact", `{"table":"zt_cap_order","column":"ic_capcol"}`)
	if total := reasonTotal(t, m); total != 0 {
		t.Fatalf("前提不成立：诱饵文件产出了位点（total=%d），scan-capped 断言会失真", total)
	}
	if bs := string(m["budgetSkipped"]); bs != "true" {
		t.Fatalf("没触到 impactScanCap=%d（budgetSkipped=%s）｜%s", impactScanCap, bs, trunc(raw))
	}
	assertReason(t, s, "impact", `{"table":"zt_cap_order","column":"ic_capcol"}`, reasonScanCapped)
}

// TestEmptyReasonAbsentOnStandardSurface 钉 §1 的范围红线：归因键只活在三出口上，
// 标准 LSP 面（NetBeans parity 基线）连键名都不该出现。写法对齐 trace_test.go 的 V4——
// **先自证该响应非空**，否则"不含某键"是恒真空话。
func TestEmptyReasonAbsentOnStandardSurface(t *testing.T) {
	s, dir, texts := fixtureServer(t)
	uri := "file:///" + filepath.Join(dir, "memberdisc.php")
	off := anchorOff(t, texts, "memberdisc.php",
		"return \\(\\$v\\)->mdProbeMember\\(1\\)", "mdProbeMember")
	def := rawJSON(s.definitionLocs(uri, off))
	if !strings.Contains(string(def), `"uri"`) {
		t.Fatalf("definition 在该锚点没产出 Location，泄漏断言恒真：%s", trunc(string(def)))
	}
	for name, raw := range map[string]string{"definition": string(def), "references": string(rawJSON(s.references(uri, off, nil)))} {
		if strings.Contains(raw, "emptyReason") {
			t.Errorf("标准面 %s 漏出 emptyReason，违反 §1：%s", name, trunc(raw))
		}
	}
	sym := rawJSON(mustSymbols(t, s))
	if !strings.Contains(string(sym), `"name"`) {
		t.Fatal("workspace/symbol 无返回条目，哨兵恒真")
	}
	if strings.Contains(string(sym), "emptyReason") {
		t.Errorf("workspace/symbol（NB parity 面）漏出 emptyReason：%s", trunc(string(sym)))
	}
}
