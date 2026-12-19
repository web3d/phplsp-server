package doc

import (
	"strings"
	"testing"
)

// TestSummaryCollapsesToOneLine 钉住切片 A 的常驻契约：Entry.Doc 存的是单行摘要，
// 不再是整块多行 docblock（每个符号少拽一份原文）。围栏与空行必须剥净。
func TestSummaryCollapsesToOneLine(t *testing.T) {
	got := Summary("/**\n * 取一条记录的字段值\n * 第二行正文\n *\n * @access public\n * @param string $field 字段名\n * @return mixed\n */")
	want := "取一条记录的字段值 第二行正文 @access public @param string $field 字段名 @return mixed"
	if got != want {
		t.Fatalf("Summary = %q\nwant = %q", got, want)
	}
	if strings.ContainsAny(got, "\n") {
		t.Fatalf("摘要仍含换行：%q", got)
	}
	if strings.Contains(got, "/*") || strings.Contains(got, "*/") {
		t.Fatalf("摘要残留围栏：%q", got)
	}
	// 围栏与正文同行时（`/** 甲 */`）也要剥净 */，否则它会一路带进 hover。
	if same := Summary("/** 甲 @var int */"); same != "甲 @var int" {
		t.Fatalf("同行围栏未剥净：%q", same)
	}
}

// TestSummaryKeepsAnnotationTail 记录一个刻意的取舍（不是疏漏）：正文之后的 @tag 行会原样
// 保留进摘要。回归用例 hover-param-doc-type 断言 hover 里出现 "@param"，NB 对 ThinkPHP 风格
// docblock 的提示也带 param/return 尾巴（真实仓库 Model::getField 即如此）。
//
// 注意：summary.go 的函数注释写的是"丢弃 @tag 行"，与实现和该回归契约相反——
// 实现的 @description 分支对任意标签行都追加分支体再 continue，等价于"标签行也保留"。
// 若要真按注释收紧，须先与 NB 复核显示口径并同步改 hover-param-doc-type，勿顺手改。
func TestSummaryKeepsAnnotationTail(t *testing.T) {
	got := Summary("/**\n * 正文\n * @param int $a 入参\n * @return $this\n */")
	for _, want := range []string{"正文", "@param int $a 入参", "@return $this"} {
		if !strings.Contains(got, want) {
			t.Errorf("摘要缺 %q：%q", want, got)
		}
	}
}

func TestSummaryDescriptionTagKeepsBody(t *testing.T) {
	got := Summary("/**\n * @description 框架风格正文\n */")
	if got != "框架风格正文" {
		t.Fatalf("@description 未取正文：%q", got)
	}
}

func TestSummaryCRLF(t *testing.T) {
	got := Summary("/**\r\n * 甲\r\n */")
	if got != "甲" {
		t.Fatalf("CRLF 未归一：%q", got)
	}
}

// TestSummaryIdempotent 是最关键的一条：索引里存的已是摘要，warm 载入或显示层再归一
// 一次不能变样，否则冷扫与热载入的 hover 口径会漂。
func TestSummaryIdempotent(t *testing.T) {
	for _, block := range []string{
		"/**\n * 摘要\n * @param int $a\n */",
		"/** @var int 计数 */",
		"/**\n *\n */",
		"",
		"已是单行",
		"/**\n * @description 正文\n * @return $this\n */",
		"/**\r\n * 甲\r\n * @return int\r\n */",
		"正文\r第二行",
		// 以下四条是鉴别用例：分别针对"剥 */"、"以 @ 起始"、"标签尾巴"、"正文被标签隔断"
		// 这几处改动，去掉任一处理步骤本测试须转红。
		"甲 */",
		"@整块以标签开头的注释",
		"/**\n * 正文\n * @param int $a 说明\n * @return mixed\n */",
		"/** 甲\n * @var int\n * 乙 */",
	} {
		once := Summary(block)
		if strings.ContainsAny(once, "\n") {
			t.Errorf("首轮输出仍多行: in=%q once=%q", block, once)
		}
		if twice := Summary(once); twice != once {
			t.Errorf("非幂等: in=%q once=%q twice=%q", block, once, twice)
		}
	}
}
