package lsp

import (
	"encoding/json"
	"sort"
	"strings"
)

// 本文件实现 docs/spec-empty-answer-reasons.md §2/§5：`$/phpls/{table,members,impact}`
// 的**空答归因面**。
//
// 立项证据（跨仓实测 `testdata/agent/results/2026-12-18-crossrepo/README.md` §3）：
// 7 例坏输入里 **6 例静默空答**——`total=0` 同时表示"参数写错了 / 未知键被探针丢了 /
// 靶解析不出 / 确实没有位点"，agent 于是把"我没查对"读成"这仓里没有"。
//
// 三条实现纪律：
//  1. 取值是**封闭集**（下面四个常量 + `unknown-keys:[…]` 前缀），新增即改规格；
//     集外值 `writeEmptyReason` 一律拒写。
//  2. 三个出口**只经** `writeEmptyReason` 落键（§5"写入的唯一入口，防三处漂移"）。
//     出口负责算"诊断值"（与回答空不空无关），"有结果就不许出现 key"的裁决与
//     多诊断的优先级归并全部集中在本函数里——这样任何一处出口漏判都不会自己编出 `no-match`。
//  3. 只新增**可选**键，既有键的字节面一字不动（§2 规则 3 + spec-agent-protocol-extensions §2 红线）：
//     有结果时 `omitempty` 让 `emptyReason` 整个缺席，旧客户端拿到的响应逐字兼容。
//
// 标准 LSP 面（hover/definition/references/…）不接本文件——那是 NetBeans parity 基线（§1）。

// emptyReason 封闭集取值（§2 表）。
const (
	// reasonNoMatch 是唯一"真结论"：入参合法、靶已解析、扫完未触顶，确实没有位点。
	// §2 规则 4：读端引用它时必须连本字段一起引，不许写成"该仓没有引用"。
	reasonNoMatch = "no-match"
	// reasonEmptyParam＝关键入参缺失：table 空、column 空，或 name/host 都空。
	reasonEmptyParam = "empty-param"
	// reasonTargetNotResolved＝靶给了但解析不出：表名还原不出宿主家族。
	// 注意与 `$/phpls/impact` 的 host 查无此类**不同**——那条按既有行为直接报错（验收 A6），
	// 而 members 的 host 查无此类没有别的信号，只能落在这里（§2 表第四行）。
	reasonTargetNotResolved = "target-not-resolved"
	// reasonScanCapped＝候选文件触 impactScanCap 的**整次放弃**。
	// 只在整次为空时出现，不与 `truncated`/`budgetSkipped`/`unjudged` 叠加成第二套账（§4 non-goal 2）。
	reasonScanCapped = "scan-capped"
	// reasonOpenOnly＝闭集为空，但**有跨过程候选**（`openTotal>0` 或 `unjudged>0`）。
	// 立项后补的第六值：`impact {table:"story",column:"title"}` 在禅道实测里是
	// `total=0 / openTotal=78`——它既不是"没有位点"，也不是"扫不动了"，而是
	// **"这些位点本片刻意不判"**。把它压进 `no-match` 等于教 agent 把"未判"读成"不存在"，
	// 正是本文件要消灭的那类误读。规格见 §2 表第六行。
	reasonOpenOnly = "open-only"
	// reasonUnknownKeys 是**前缀**，完整值形如 `unknown-keys:[colunm]`（§2 表第三行）。
	// 探针会静默丢弃白名单外的顶层键（AB-PROTOCOL 第 18 条①），这是唯一能把"命令写错了"
	// 与"确实没有"分开的取值。
	reasonUnknownKeys = "unknown-keys:"
)

// emptyReasonRank 是多个诊断同时命中时的强弱序（数字越小越该被读端当回事）。
//
// 规格里没写死优先级，这里拍板（§2 只钉"有且仅有一个"）：
//   - `unknown-keys` 最先——它是关于**请求本身**的机械事实，而且常常正是 `empty-param` 的成因
//     （把 `table` 误写成 `tabel` 会同时触发两者，只报"参数缺失"等于让 agent 再猜一轮）；
//   - `empty-param` 次之——查询根本没跑；
//   - `target-not-resolved` 再次——跑了但靶没立起来；
//   - `scan-capped` 再次——扫到一半整次放弃，读端仍不许把空当结论；
//   - `open-only` 再次——闭集为空但有跨过程候选/未判条目，属"本片刻意不判"，不是"没有"；
//   - `no-match` 最后——它是唯一"真结论"，绝不能盖住上面任何一条缺陷信号。
func emptyReasonRank(reason string) int {
	switch {
	case reason == "":
		return 0 // 无诊断（含集外值）：不参与归并
	case strings.HasPrefix(reason, reasonUnknownKeys):
		return 1
	case reason == reasonEmptyParam:
		return 2
	case reason == reasonTargetNotResolved:
		return 3
	case reason == reasonScanCapped:
		return 4
	case reason == reasonOpenOnly:
		return 5
	case reason == reasonNoMatch:
		return 6
	default:
		return 0 // 封闭集外的值一律视为无效
	}
}

// writeEmptyReason 是 emptyReason 的**唯一**写入口（§5）。
//
// dst 是响应结构体的 `EmptyReason` 字段地址；answerSize 是"这次回答给出去的证据条数"——
// members/impact 就是 `total`，table 另有平级的 `sites` 段（classes=0 而 sitesTotal>0 时
// 回答并不空，写 reason 会把有位点的答案误标成空答）。reason 是出口算出的诊断值。
//
// 两条不变量（§2 规则 1）：
//   - answerSize>0 ⇒ 键**必须**缺席：这里显式清空，任何出口漏判都翻不出来（负控 N2 的靶）；
//   - answerSize==0 ⇒ 只落一个值，多个诊断按 `emptyReasonRank` 取最强，先到先得同级不覆盖。
//
// 返回最终落下的值，便于调用处与用例断言。
func writeEmptyReason(dst *string, answerSize int, reason string) string {
	if answerSize > 0 {
		*dst = ""
		return ""
	}
	rank := emptyReasonRank(reason)
	if rank == 0 {
		return *dst
	}
	if cur := emptyReasonRank(*dst); cur != 0 && cur <= rank {
		return *dst
	}
	*dst = reason
	return reason
}

// emptyUnknownKeysReason 二次解入参 map 取白名单外的键，回 §2 的 `unknown-keys:[a,b]` 值。
//
// 这份字符串同时是 `impact` 既有 `warn` 的文本（§2 规则 2：warn 与 emptyReason **不合并**，
// 只是同源——warn 管"这次调用形状异常"（可非空且有结果），emptyReason 只在整次为空时管"为什么空"）。
// 键名排序后输出，否则 map 序会让同一请求跨机给出不同的 warn 串。
func emptyUnknownKeysReason(p json.RawMessage, allowed ...string) string {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(p, &m); err != nil {
		return "" // 不是 object（或解析失败）：交给入参解析本身报错，这里不重复告警
	}
	ok := make(map[string]bool, len(allowed))
	for _, a := range allowed {
		ok[a] = true
	}
	var extra []string
	for k := range m {
		if !ok[k] {
			extra = append(extra, k)
		}
	}
	if len(extra) == 0 {
		return ""
	}
	sort.Strings(extra)
	return reasonUnknownKeys + "[" + strings.Join(extra, ",") + "]"
}

// 三出口的入参白名单。集中在这里是为了让"新增入参键"只有一处可改，
// 漏改会让新键被误报成 unknown-keys（impact 的 warn 与三出口的 reason 共用这份名单）。
var (
	tableParamKeys   = []string{"table", "withFamily", "limit"}
	membersParamKeys = []string{"name", "kind", "host", "scope", "limit", "withRefs", "withLive"}
	impactParamKeys  = []string{"table", "host", "column", "scope", "guard", "withHost", "limit"}
)
