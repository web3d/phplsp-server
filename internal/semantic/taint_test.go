package semantic

import (
	"strings"
	"testing"
)

// taintWrap 把方法体行包成一个文件：第 3 行是 function 声明，第 4 行起是方法体，
// 之后依次是 `    }`、`}`、空行。返回原文与 [fnStart,fnEnd]（fnEnd = 方法体闭括号行）。
func taintWrap(body []string) (src []byte, fnStart, fnEnd int) {
	lines := make([]string, 0, len(body)+6)
	lines = append(lines, "<?php", "class C {", "    public function f($status, $type) {")
	lines = append(lines, body...)
	lines = append(lines, "    }", "}", "")
	return []byte(strings.Join(lines, "\n")), 3, len(body) + 4
}

// taintBodyLine 把方法体内的 1 基行号换算成文件行号。
func taintBodyLine(i int) int { return 3 + i }

type taintCase struct {
	name    string
	body    []string // 方法体（1 基行号）；raw 非空时忽略
	raw     string   // 完整文件原文（自带行号）
	start   int      // 覆盖 fnStartLine
	end     int      // 覆盖 fnEndLine
	consume int      // 消费行（body 模式下是体内行号，raw 模式下是文件行号）
	varName string
	col     string
	crlf    bool
	wantOK  bool
	wantLin int    // 期望进袋行（文件行号，1 基）
	wantVia string // 期望 Via
}

func TestFindColumnTaint(t *testing.T) {
	cases := []taintCase{
		// ---- 形态 1：$var['col'] = ----
		{
			name:    "单引号下标进袋",
			body:    []string{`        $where['status'] = 1;`, `        $rows = $m->where($where)->select();`},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "direct",
		},
		{
			name:    "双引号下标进袋",
			body:    []string{`        $where["status"] = $status;`, `        $rows = $m->where($where)->select();`},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "direct",
		},
		{
			name:    "列名大小写不敏感",
			body:    []string{`        $where['STATUS'] = 1;`, `        $rows = $m->where($where)->select();`},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "direct",
		},
		{
			name:    "行尾注释不影响判定",
			body:    []string{`        if ($st) { $where['status'] = $st; } // 状态条件`, `        $rows = $m->where($where)->select();`},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "direct",
		},
		{
			name: "引用赋值也算进袋",
			body: []string{
				`        $where['status'] =& $st;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "direct",
		},
		// ---- 形态 2：$var = [ 'col' => ... ] / array('col' => ...) ----
		{
			name: "数组字面量进袋",
			body: []string{
				`        $where = ['shop_id' => $a, 'status' => 2, 'is_del' => 'N'];`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "direct",
		},
		{
			name: "array() 写法进袋",
			body: []string{
				`        $where = array("status" => self::STATUS_CREATED);`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "direct",
		},
		{
			name: "跨行数组字面量进袋",
			body: []string{
				`        $where = [`,
				`            'deleted' => 'N',`,
				`            'status' => self::STATUS_CREATED,`,
				`        ];`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 5, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "direct",
		},
		// ---- 形态 3：array_merge ----
		{
			name: "array_merge 尾参带列",
			body: []string{
				`        $where = array_merge($where, ['status' => self::STATUS_CREATED]);`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "array_merge",
		},
		{
			name: "array_merge 首参带列",
			body: []string{
				`        $where = array_merge(['status' => self::STATUS_CREATED], $where);`,
				`        $m->where($where)->update($data);`,
			},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "array_merge",
		},
		// ---- 形态 4：同函数单跳别名 ----
		{
			name: "别名后对别名进袋",
			body: []string{
				`        $tempWhere = $where;`,
				`        $tempWhere['status'] = self::STATUS_CREATED;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 3, varName: "where", col: "status", wantOK: true, wantLin: 5, wantVia: "direct",
		},
		{
			name: "进袋后拷贝给消费变量",
			body: []string{
				`        $where['status'] = self::STATUS_CREATED;`,
				`        $tempWhere = $where;`,
				`        $rows = $m->where($tempWhere)->select();`,
			},
			consume: 3, varName: "tempWhere", col: "status", wantOK: true, wantLin: 5, wantVia: "direct",
		},
		{
			name: "array_merge 拷贝已带列的来源变量",
			body: []string{
				`        $where['status'] = self::STATUS_CREATED;`,
				`        $tempWhere = array_merge($where, $extra);`,
				`        $rows = $m->where($tempWhere)->select();`,
			},
			consume: 3, varName: "tempWhere", col: "status", wantOK: true, wantLin: 5, wantVia: "array_merge",
		},
		// ---- 其它正例口径 ----
		{
			name:    "CRLF 语料同样可判",
			crlf:    true,
			body:    []string{`        $where['status'] = 1;`, `        $rows = $m->where($where)->select();`},
			consume: 2, varName: "where", col: "status", wantOK: true, wantLin: 4, wantVia: "direct",
		},
		{
			name: "取最靠近消费行的那次进袋",
			body: []string{
				`        $order['status'] = self::STATUS_CREATED;`,
				`        $order['status'] = self::STATUS_PAID;`,
				`        $m->where(['id' => $id])->save($order);`,
			},
			consume: 3, varName: "order", col: "status", wantOK: true, wantLin: 5, wantVia: "direct",
		},
		{
			name: "变量名区分大小写不误伤同前缀变量",
			body: []string{
				`        $orderWhere['status'] = 1;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		// ---- 必备反例 ----
		{
			name: "进袋行晚于消费行",
			body: []string{
				`        $rows = $m->where($where)->select();`,
				`        $where['status'] = 1;`,
			},
			consume: 1, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "进袋发生在另一个函数体",
			raw: strings.Join([]string{
				`<?php`,
				`class C {`,
				`    public function other() {`,
				`        $where['status'] = 1;`,
				`    }`,
				`    public function f() {`,
				`        $rows = $m->where($where)->select();`,
				`    }`,
				`}`,
			}, "\n"),
			start: 6, end: 8, consume: 7, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "变量名不同",
			body: []string{
				`        $order['status'] = 1;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "列名不同",
			body: []string{
				`        $where['type'] = 1;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "整行被行注释掉",
			body: []string{
				`        // $where['status'] = 1;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "消费行落在区间外",
			body: []string{
				`        $where['status'] = 1;`,
				`        $rows = $m->where($where)->select();`,
			},
			start: 3, end: 4, consume: 2, varName: "where", col: "status", wantOK: false,
		},
		// ---- precision：判不定就不报 ----
		{
			name: "块注释里的伪进袋",
			body: []string{
				`        /* $where['status'] = 1; */`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "跨行块注释里的伪进袋",
			body: []string{
				`        /**`,
				`         * $where['status'] = 1;`,
				`         */`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 4, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "井号行注释里的伪进袋",
			body: []string{
				`        # $where['status'] = 1;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "描述串里的列名不算键位",
			body: []string{
				`        $label = '状态 status';`,
				`        $where = [$label => 1];`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 3, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "字符串内部的伪键位",
			body: []string{
				`        $log = "array_merge(\$where, ['status' => 1])";`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "heredoc 正文不算进袋",
			body: []string{
				`        $sql = <<<SQL`,
				`            $where['status'] = 1;`,
				`        SQL;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 4, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "比较而非赋值",
			body: []string{
				`        if ($where['status'] == self::STATUS_CREATED) { $x = 1; }`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "裸常量键名不认",
			body: []string{
				`        $where = [status => 1];`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "动态键不认",
			body: []string{
				`        foreach ($cols as $k) { $where[$k] = 1; }`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "跨调用返回值不认",
			body: []string{
				`        $where = $logic->buildWhere(['status' => 1]);`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "别名不做多跳",
			body: []string{
				`        $a = $b;`,
				`        $b = $where;`,
				`        $a['status'] = 1;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 4, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "列名不做驼峰下划线归一",
			body: []string{
				`        $where['order_status'] = 1;`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "下标读法不误判为进袋",
			body: []string{
				`        $v = $where['status'];`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
		{
			name: "三元与不等号不误判为赋值",
			body: []string{
				`        $v = $where['status'] !== 1 ? 'a' : 'b';`,
				`        $rows = $m->where($where)->select();`,
			},
			consume: 2, varName: "where", col: "status", wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var src []byte
			var fnStart, fnEnd int
			consume := tc.consume
			if tc.raw != "" {
				src = []byte(tc.raw)
				fnStart, fnEnd = tc.start, tc.end
			} else {
				src, fnStart, fnEnd = taintWrap(tc.body)
				consume = taintBodyLine(tc.consume)
				if tc.start > 0 {
					fnStart, fnEnd = tc.start, tc.end
				}
			}
			if tc.crlf {
				src = []byte(strings.ReplaceAll(string(src), "\n", "\r\n"))
			}
			hit, ok := FindColumnTaint(src, fnStart, fnEnd, consume, tc.varName, tc.col)
			if ok != tc.wantOK {
				t.Fatalf("FindColumnTaint ok = %v (hit %+v), want %v", ok, hit, tc.wantOK)
			}
			if !ok {
				if hit != (TaintHit{}) {
					t.Fatalf("ok=false 时不应带证据：%+v", hit)
				}
				return
			}
			if hit.InjectLine != tc.wantLin {
				t.Errorf("InjectLine = %d, want %d", hit.InjectLine, tc.wantLin)
			}
			if hit.Via != tc.wantVia {
				t.Errorf("Via = %q, want %q", hit.Via, tc.wantVia)
			}
			if hit.Var != tc.varName {
				t.Errorf("Var = %q, want %q（金标 form 用被消费的变量名）", hit.Var, tc.varName)
			}
			if !hit.ConsumeVar {
				t.Errorf("ConsumeVar = false, want true（当前口径下恒为 true）")
			}
		})
	}
}

// TestFindColumnTaintGoldShape 转录一条真实金标 inject 形态（本文件唯一的语料原文引用，
// 见 gold-alpha.json 里 inject:where@499 那一族）：
//
//	if ($status && $status != 'null') $where['status'] = $status;
//
// 落点是同函数内消费 $where 的动词行，形参/局部混写也要能回溯到进袋行。
func TestFindColumnTaintGoldShape(t *testing.T) {
	body := []string{
		`            $where['is_del'] = 'N'; // 未删除`,
		`            if ($status && $status != 'null') $where['status'] = $status;`,
		`            if ($keyword) {`,
		`                $kw = ['sn' => $keyword];`,
		`            }`,
		`            $count = $model->where($where)->getField('id', true);`,
	}
	src, fnStart, fnEnd := taintWrap(body)
	hit, ok := FindColumnTaint(src, fnStart, fnEnd, taintBodyLine(6), "where", "status")
	if !ok {
		t.Fatalf("金标 inject 形态未复原：%+v", hit)
	}
	if hit.InjectLine != taintBodyLine(2) || hit.Via != "direct" || !hit.ConsumeVar || hit.Var != "where" {
		t.Fatalf("证据不符：%+v", hit)
	}
}

func TestFindColumnTaintBadArgs(t *testing.T) {
	src, fnStart, fnEnd := taintWrap([]string{`        $where['status'] = 1;`, `        $m->where($where);`})
	bad := []struct {
		name    string
		start   int
		end     int
		consume int
		v, col  string
	}{
		{"空变量名", fnStart, fnEnd, 5, "", "status"},
		{"裸 $ 变量名", fnStart, fnEnd, 5, "$", "status"},
		{"空列名", fnStart, fnEnd, 5, "where", ""},
		{"列名带引号", fnStart, fnEnd, 5, "where", "'status'"},
		{"区间倒挂", fnEnd, fnStart, 5, "where", "status"},
		{"消费行早于区间", fnStart, fnEnd, 1, "where", "status"},
		{"消费行晚于区间", fnStart, fnEnd, 99, "where", "status"},
		{"进袋即消费行", fnStart, fnEnd, 4, "where", "status"},
	}
	for _, b := range bad {
		t.Run(b.name, func(t *testing.T) {
			if h, ok := FindColumnTaint(src, b.start, b.end, b.consume, b.v, b.col); ok {
				t.Fatalf("应为 false，实得 %+v", h)
			}
		})
	}
}

func TestFindColumnTaintNoPanic(t *testing.T) {
	odd := []string{
		"", "\n\n\n", "\r\r\r", "<?php", `$where['status'`, `$where = [`, `$where = array_merge(`,
		`<<<EOT`, `$where = 'unterminated`, "/* 未闭合", `#[Attr] $where['status']=1;`,
		`$where = array_merge($where,`, `        $where['status'] =`,
	}
	lines := []int{-1, 0, 1, 2, 3, 9, 1 << 20}
	for _, src := range odd {
		b := []byte(src)
		for _, ln := range lines {
			if h, ok := FindColumnTaint(b, 1, 3, ln, "where", "status"); ok && h.InjectLine <= 0 {
				t.Fatalf("命中却没有行号：%+v (src=%q)", h, src)
			}
			if h, ok := FindColumnTaint(b, 1, ln, ln, "where", "status"); ok && h.InjectLine <= 0 {
				t.Fatalf("命中却没有行号：%+v (src=%q)", h, src)
			}
			if s0, e0 := StmtSpan(b, ln); s0 > e0 {
				t.Fatalf("StmtSpan 起止倒挂 [%d,%d] (src=%q, line=%d)", s0, e0, src, ln)
			}
		}
	}
}

func TestStmtSpan(t *testing.T) {
	cases := []struct {
		name               string
		src                string
		line               int
		wantStart, wantEnd int
	}{
		{
			name:      "单行语句",
			src:       "<?php\n$a = 1;\n$b = $m->where($w)->select();\n$c = 3;\n",
			line:      3,
			wantStart: 3, wantEnd: 3,
		},
		{
			name: "链式调用向下并到分号行",
			src: strings.Join([]string{
				`<?php`,
				`$cols = 'sum(x) as y';`,
				`// 注释行不算断句`,
				`$lists = $model`,
				`    ->field($cols)`,
				`    ->where($where)`,
				`    ->select();`,
			}, "\n"),
			line: 6, wantStart: 4, wantEnd: 7,
		},
		{
			name: "上一条以 '{ 结尾即断句",
			src: strings.Join([]string{
				`<?php`,
				`if ($x) {`,
				`    $where['status'] = 1;`,
				`}`,
			}, "\n"),
			line: 3, wantStart: 3, wantEnd: 3,
		},
		{
			name: "连续裸闭括号不作为上界",
			src: strings.Join([]string{
				`<?php`,
				`    if ($a) {`,
				`        $where['x'] = 1;`,
				`    }`,
				`}`,
				``,
				`// 查询数据`,
				`$rows = $model->where($where)->select();`,
			}, "\n"),
			line: 8, wantStart: 4, wantEnd: 8,
		},
		{
			name: "function 声明行强制断句",
			src: strings.Join([]string{
				`<?php`,
				`class C {`,
				`    public function f($a,`,
				`        $b)`,
				`    {`,
				`        $rows = $m->where($w)->select();`,
				`    }`,
				`}`,
			}, "\n"),
			line: 4, wantStart: 4, wantEnd: 6,
		},
		{
			name: "整行注释在起点之前被跳过",
			src: strings.Join([]string{
				`<?php`,
				`$a = 1;`,
				`// 说明一`,
				`// 说明二`,
				`$rows = $model->where($where)->select();`,
			}, "\n"),
			line: 5, wantStart: 5, wantEnd: 5,
		},
		{
			name:      "上限 15 行",
			src:       "<?php\n" + strings.Repeat("$y = 0\n", 30) + "$z = 1;\n",
			line:      32,
			wantStart: 18, wantEnd: 32,
		},
		{
			name:      "CRLF 下同样成立",
			src:       "<?php\r\n$a = 1;\r\n$b = $m->where($w)\r\n    ->select();\r\n",
			line:      3,
			wantStart: 3, wantEnd: 4,
		},
		{
			name:      "行号越界被夹到有效范围",
			src:       "<?php\n$a = 1;\n$b = 2;",
			line:      99,
			wantStart: 3, wantEnd: 3,
		},
		{
			name:      "行尾注释里的分号不干扰",
			src:       "<?php\n$b = 2; // $c = 3;\n$a = 1;\n",
			line:      3,
			wantStart: 3, wantEnd: 3,
		},
		{
			name:      "空输入",
			src:       "",
			line:      5,
			wantStart: 0, wantEnd: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, e := StmtSpan([]byte(tc.src), tc.line)
			if s != tc.wantStart || e != tc.wantEnd {
				t.Fatalf("StmtSpan(line=%d) = [%d,%d], want [%d,%d]", tc.line, s, e, tc.wantStart, tc.wantEnd)
			}
			if tc.src == "" {
				return
			}
			cl := tc.line
			if n := len(strings.Split(strings.ReplaceAll(tc.src, "\r\n", "\n"), "\n")); cl > n {
				cl = n
			}
			if s > cl || e < cl {
				t.Fatalf("区间 [%d,%d] 未包含目标行 %d", s, e, cl)
			}
			if e-s+1 > taintStmtMaxLines {
				t.Fatalf("跨度 %d 超过上限 %d", e-s+1, taintStmtMaxLines)
			}
		})
	}
}

// TestStmtSpanWithColumnTaint 钉住两者配合的口径：语句块必须覆盖落点行，
// 且回溯只认同一个变量，不把同函数里另一个条件数组算进来。
func TestStmtSpanWithColumnTaint(t *testing.T) {
	src := []byte(strings.Join([]string{
		`<?php`,
		`class C {`,
		`    public function f($params) {`,
		`        $where = [`,
		`            'status' => 1,`,
		`        ];`,
		`        $sum = $repo->where($params)`,
		`            ->field('sum(amount) amount')`,
		`            ->find();`,
		`    }`,
		`}`,
	}, "\n"))
	if s, e := StmtSpan(src, 8); s != 7 || e != 9 {
		t.Fatalf("StmtSpan(8) = [%d,%d], want [7,9]", s, e)
	}
	if h, ok := FindColumnTaint(src, 3, 10, 8, "params", "status"); ok {
		t.Fatalf("$params 与 $where 是两个变量，不该判为进袋：%+v", h)
	}
	if h, ok := FindColumnTaint(src, 3, 10, 7, "where", "status"); !ok || h.InjectLine != 4 || h.Via != "direct" {
		t.Fatalf("跨行数组字面量回溯失败：%+v ok=%v", h, ok)
	}
}
