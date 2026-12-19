package lsp

import (
	"encoding/json"
	"strings"
	"testing"
)

// impactMissSummary 跑一次 $/phpls/impact（fixture 表 zt_ic_miss / 列 ic_miss_col），
// 只保留 impactmiss.php 的位点行，返回给断言用。
func impactMissSummary(t *testing.T, params string) (string, impactResult) {
	t.Helper()
	s, _, _ := fixtureServer(t)
	out, err := s.onImpact(json.RawMessage(params))
	if err != nil {
		t.Fatal(err)
	}
	res := out.(impactResult)
	var kept []string
	for _, st := range res.Sites {
		if st.File == "impactmiss.php" {
			kept = append(kept, "site "+st.Entry+" impactmiss.php:"+itoa(st.Line)+" form="+st.Form+" basis="+st.Basis)
		}
	}
	for _, o := range res.OpenSamples {
		if o.File == "impactmiss.php" {
			kept = append(kept, "open impactmiss.php:"+itoa(o.Line))
		}
	}
	return strings.Join(kept, "\n"), res
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [24]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// 四类 miss 的行号锚（testdata/fixtures/impactmiss.php，改文件必须同步改这里与 cases.json）：
//
//	:60  类 1 正向锚  (new \A\B\Order())->where(['ic_miss_col'=>11])
//	:68  类 1 主形    $pm = (new \A\B\Order);  $pm->field('id, sn, ic_miss_col')
//	:75  类 1 副形    $m = new \A\B\Order;     $m->where(['ic_miss_col'=>12])
//	:82  类 1 负控    FQN 指向别的表（ZtIcMissLog）⇒ 不收
//	:91  类 2 主形    子查询 rawsql 的串行（消费行 :95，句柄是形参）
//	:101 类 2 负控    列只在子查询里、外层 FROM 是别的表 ⇒ 不收（:102 是它的消费行）
//	:110 类 3 主形    串行与消费行相距 35 行（>32 旧窗），句柄赋值用对齐空格
//	:145 类 3 负控    同一条语句的动词行——落点必须是串行 :110，不得两行都发
//	:151 类 3 正向锚  距离 1 行的常规 rawsql 回溯（现行已绿）
//	:161 类 4 主形    链首行 field 的字面列名
//	:162 类 4 负控    同语句下一环 find($rows[0]['id'])：标量下标实参，不得成为位点
//	:170 类 4 负控    整条只有来源不明变量的语句 ⇒ 只进 openTotal，不进 sites
const impactMissParams = `{"table":"zt_ic_miss","column":"ic_miss_col"}`

// 类 1：FQN 直构。金标靶形 (new \Acme\Insurance\Model\Order())->where(['status'=>…])。
func TestImpactMissFqnDirectConstruct(t *testing.T) {
	got, res := impactMissSummary(t, impactMissParams)
	for _, want := range []string{
		"site predicate impactmiss.php:60 form=literal basis=anchor", // 正向锚
		"site projection impactmiss.php:68",                          // 主形：`(new \A\B\Order)` 外层括号
		"site predicate impactmiss.php:75",                           // 副形：`$m = new \A\B\Order;`
	} {
		if !strings.Contains(got, want) {
			t.Errorf("类 1 FQN 直构欠报，缺 %q\n实得：\n%s", want, got)
		}
	}
	// 负控与正向锚配对：FQN 指向别的表 ⇒ :82 不得出现
	if strings.Contains(got, "impactmiss.php:82") {
		t.Errorf("类 1 负控翻红：别表 FQN（ZtIcMissLog）被判成本表位点\n%s", got)
	}
	if res.Total == 0 {
		t.Fatal("空结果让 notContains 失去判别力")
	}
}

// 类 2：子查询 rawsql。列在串内，句柄是**形参**（函数内无赋值锚）⇒ 归属由 SQL 的 FROM 定。
func TestImpactMissSubQueryRawsql(t *testing.T) {
	got, _ := impactMissSummary(t, impactMissParams)
	if !strings.Contains(got, "site rawsql impactmiss.php:91") {
		t.Errorf("类 2 子查询 rawsql 欠报：落点应为串行 :91\n实得：\n%s", got)
	}
	// 配对负控：外层 FROM 是别的表 ⇒ :101/:102 都不得成为位点
	for _, bad := range []string{"impactmiss.php:101", "impactmiss.php:102"} {
		if strings.Contains(got, bad) {
			t.Errorf("类 2 负控翻红：列只在子查询里、主表是别的表，仍被判成本表位点 %s\n%s", bad, got)
		}
	}
	if !strings.Contains(got, "impactmiss.php:91") {
		t.Errorf("负控失去配对（正向锚 :91 不在）——AB-PROTOCOL 第 10 条")
	}
}

// 类 3：跨行窗口。串行距消费行 35 行（金标实测距离集 1/1/2/3/18/24，policy 卷更大），
// 且句柄赋值写成对齐空格形 `$h    = new …`。
func TestImpactMissCrossLineWindow(t *testing.T) {
	got, _ := impactMissSummary(t, impactMissParams)
	if !strings.Contains(got, "site rawsql impactmiss.php:110") {
		t.Errorf("类 3 跨行窗口欠报：落点应是串行 :110\n实得：\n%s", got)
	}
	// 同一条语句只出一行：动词行 :145 不得同时在场
	if strings.Contains(got, "impactmiss.php:145") {
		t.Errorf("类 3 负控翻红：串行与动词行双发（§3.2 同语句归并）\n%s", got)
	}
	// 3c 假函数起点：句柄赋值 :203 之后有 array_map 的闭包头 :204，
	// 旧 impactFuncStart 把窗口切在闭包行 ⇒ :207 静默丢失（金标 RiskManagementLogic.php:148→175 根因）
	if !strings.Contains(got, "site predicate impactmiss.php:207") {
		t.Errorf("类 3 跨行窗口欠报：闭包行把句柄回溯窗截断了，:207 应为位点\n%s", got)
	}
	// 正向锚配对：距离 1 行的旧形仍绿
	if !strings.Contains(got, "site rawsql impactmiss.php:151") {
		t.Errorf("类 3 正向锚丢失：:151（旧窗口内形）应仍在\n%s", got)
	}
}

// 类 4：链首行。链首行有字面列名，同语句更晚的一环消费了本函数查不到进袋源的变量。
func TestImpactMissChainHeadLine(t *testing.T) {
	got, res := impactMissSummary(t, impactMissParams)
	if !strings.Contains(got, "site projection impactmiss.php:161") {
		t.Errorf("类 4 链首行欠报：链首 :161 的字面列名必须成立\n实得：\n%s", got)
	}
	// 配对负控 1：find($rows[0]['id']) 的下标实参是标量，不得成为位点，但必须留在开放面
	if strings.Contains(got, "site projection impactmiss.php:162") || strings.Contains(got, "site predicate impactmiss.php:162") {
		t.Errorf("类 4 负控翻红：标量下标实参被当成位点\n%s", got)
	}
	if !strings.Contains(got, "open impactmiss.php:162") {
		t.Errorf(":162 必须以 open 形式在场（scalar-arg 归因），不得变成新盲点\n%s", got)
	}
	// 配对负控 2：整条语句只有来源不明变量 ⇒ 只进 openTotal，不进 sites（既有口径不得回退）
	if strings.Contains(got, "site predicate impactmiss.php:170") {
		t.Errorf("跨过程进袋被收进闭集（§9.1 违例）：:170 不该是位点\n%s", got)
	}
	if !strings.Contains(got, "open impactmiss.php:170") {
		t.Errorf(":170 必须计入 openTotal 样本，否则读端把闭集当全仓影响面\n%s", got)
	}
	if res.OpenTotal == 0 {
		t.Error("openTotal 为 0：类 4 的开放面计数失效")
	}
}
