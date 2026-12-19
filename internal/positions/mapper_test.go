package positions

import "testing"

// 固定验收向量。字节位置以实际 UTF-8 编码为准（见每条注释的字节拆解）。
func TestByteToPos(t *testing.T) {
	cases := []struct {
		name string
		src  string
		b    int
		want Position
	}{
		// A. ASCII  src="abc\ndef": a0 b1 c2 \n3 d4 e5 f6
		{"ascii-l1c0", "abc\ndef", 4, Position{1, 0}},
		{"ascii-l1c2", "abc\ndef", 6, Position{1, 2}},
		{"ascii-l0c2", "abc\ndef", 2, Position{0, 2}},

		// B. 中文  src="// 定义组件\n": '/'0 '/'1 ' '2 定3-5 义6-8 组9-11 件12-14 \n15
		// 每个汉字 = 3 bytes = 1 UTF-16 unit
		{"cjk-start", "// 定义组件\n", 3, Position{0, 3}},  // "// " 之后
		{"cjk-after1", "// 定义组件\n", 6, Position{0, 4}}, // 过了 '定'
		{"cjk-after2", "// 定义组件\n", 9, Position{0, 5}}, // 过了 '定义'

		// C. astral src="a😀b": a0 😀[1,2,3,4] b5  (😀=U+1F600, 4bytes, 2units)
		{"astral-a", "a😀b", 0, Position{0, 0}},
		{"astral-before-emoji", "a😀b", 1, Position{0, 1}},
		{"astral-at-b", "a😀b", 5, Position{0, 3}}, // a(1)+😀(2)=3 units
		{"astral-end", "a😀b", 6, Position{0, 4}},

		// D. CRLF src="ab\r\ncd": a0 b1 \r2 \n3 c4 d5 ; \r 不计入字符
		{"crlf-c", "ab\r\ncd", 4, Position{1, 0}},
		{"crlf-b", "ab\r\ncd", 1, Position{0, 1}},

		// E. tab src="x\ty": x0 \t1 y2 ; tab 按 1 unit（不视觉展开）
		{"tab", "x\ty", 2, Position{0, 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := NewMapper([]byte(tc.src))
			if got := m.ByteToPos(tc.b); got != tc.want {
				t.Fatalf("ByteToPos(%d)=%+v want %+v", tc.b, got, tc.want)
			}
		})
	}
}

func TestPosToByte(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		line, col int
		want      int
	}{
		{"ascii", "abc\ndef", 1, 2, 6},
		{"cjk-boundary", "// 定义组件\n", 0, 3, 3},   // 行首3个ascii
		{"cjk-after-ding", "// 定义组件\n", 0, 4, 6}, // 过了 '定'
		{"astral-at-b", "a😀b", 0, 3, 5},          // 过了 a+😀
		{"crlf", "ab\r\ncd", 1, 0, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := NewMapper([]byte(tc.src))
			if got := m.PosToByte(tc.line, tc.col); got != tc.want {
				t.Fatalf("PosToByte(%d,%d)=%d want %d", tc.line, tc.col, got, tc.want)
			}
		})
	}
}

// 往返一致性：ByteToPos 的结果再 PosToByte 应回到同一 rune 起始字节。
func TestRoundTrip(t *testing.T) {
	src := "// 定义组件\nx\ty\r\na😀b\n"
	m := NewMapper([]byte(src))
	// 只在合法 rune 边界取样：遍历 src，跳过续字节(0b10xxxxxx)
	for b := 0; b <= len(src); b++ {
		if b > 0 && b < len(src) && src[b]&0xC0 == 0x80 {
			continue // UTF-8 续字节，非 rune 边界
		}
		p := m.ByteToPos(b)
		if back := m.PosToByte(p.Line, p.Character); back != b {
			t.Fatalf("roundtrip b=%d pos=%+v back=%d", b, p, back)
		}
	}
}
