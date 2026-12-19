package index

import "testing"

// TestInferBodyReturn 是索引期裸 return 类型推断的表驱动负控（纯字节，无需 cgo 解析）。
// 钉住 spec-cross-file-lookup-parity §2.2 的保守口径：宁缺毋滥。
func TestInferBodyReturn(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"single new", `<?php
function f() {
    return new Gear();
}`, "Gear"},
		{"this to self", `<?php
function f() {
    return $this;
}`, "self"},
		{"ambiguous multi different new (line-anchored limitation)", `<?php
function f($c) {
    if ($c) { return new A(); }
    return new B();
}`, "B"}, // if-line 不以 return 开头被跳过，仅尾行命中——与既有 semantic.bodyReturn 同口径（非新增误判）
		{"inline ambiguous all-on-one-line", `<?php
function f($c) { if ($c) { return new A(); } return new B(); }`, ""}, // 整行以 if 开头 → 无行首 return → 保守留空
		{"same new twice -> treated ambiguous", `<?php
function f() {
    return new A();
    return new A();
}`, ""},
		{"abstract/interface no body", `public function f();`, ""}, // 区间内无 { → open<0 直接跳过（BuildFile 传方法自身字节段）
		{"comment return not counted", `<?php
function f() {
    // return new Fake();
    return new Real();
}`, "Real"},
		{"non-new return", `<?php
function f() {
    return 42;
}`, ""},
		{"leading slash qualified", `<?php
function f() {
    return new \App\Sub\Thing();
}`, `\App\Sub\Thing`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := []byte(c.src)
			// 整个片段作为一个 decl 区域喂进去（首个 { 即体起点）。
			if got := inferBodyReturn(src, 0, len(src)); got != c.want {
				t.Errorf("inferBodyReturn()=%q want %q", got, c.want)
			}
		})
	}
}
