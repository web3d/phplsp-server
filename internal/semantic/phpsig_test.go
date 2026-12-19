package semantic

import (
	"strings"
	"testing"
)

// TestBuiltinDB 校验 phpsigfiles 内建符号库的规模与查询语义：
// 函数/类大小写不敏感、常量大小写敏感、方法表按类归属，且加载永不 panic。
func TestBuiltinDB(t *testing.T) {
	b := Builtins()
	if b == nil {
		t.Fatal("Builtins() returned nil")
	}
	// 单例：二次调用必须是同一实例（sync.Once 生效）。
	if Builtins() != b {
		t.Error("Builtins() is not a singleton")
	}

	if n := len(b.FuncNames()); n < 3500 {
		t.Errorf("FuncNames() = %d, want >= 3500", n)
	}
	if n := len(b.ClassNames()); n < 500 {
		t.Errorf("ClassNames() = %d, want >= 500", n)
	}

	sig, ok := b.Func("array_map")
	if !ok {
		t.Fatal(`Func("array_map") not found`)
	}
	if !strings.Contains(sig.Params, "$callback") {
		t.Errorf(`array_map Params = %q, want it to contain "$callback"`, sig.Params)
	}
	if sig.Return != "array" {
		t.Errorf(`array_map Return = %q, want "array"`, sig.Return)
	}
	if !strings.Contains(sig.Doc, "callback") {
		t.Errorf("array_map Doc = %q, want the raw docblock", sig.Doc)
	}

	if _, ok := b.Func("STRLEN"); !ok {
		t.Error(`Func("STRLEN") = false, want case-insensitive hit`)
	}
	if _, ok := b.Func("definitely_not_a_php_func_zzz"); ok {
		t.Error(`Func("definitely_not_a_php_func_zzz") = true, want false`)
	}

	for _, cls := range []string{"Iterator", "Traversable"} {
		if _, ok := b.Class(cls); !ok {
			t.Errorf("Class(%q) = false, want true", cls)
		}
	}
	if _, ok := b.Class("iterator"); !ok {
		t.Error(`Class("iterator") = false, want case-insensitive hit`)
	}

	ms := b.MethodNames("Iterator")
	if !containsFold(ms, "current") || !containsFold(ms, "next") {
		t.Errorf(`MethodNames("Iterator") = %v, want current and next`, ms)
	}
	// 同名不同命名空间的类（class Swoole\Iterator）不得污染内建 Iterator 的方法表。
	for _, foreign := range []string{"offsetGet", "offsetSet", "count"} {
		if containsFold(ms, foreign) {
			t.Errorf(`MethodNames("Iterator") contains %q from a same-named namespaced class: %v`, foreign, ms)
		}
	}
	if len(b.MethodNames("definitely_not_a_php_class_zzz")) != 0 {
		t.Error("MethodNames(unknown) should be empty")
	}

	bs, bok := b.Method("Iterator", "current")
	if !bok {
		t.Fatal(`Method("Iterator","current") = false, want true`)
	}
	if bs.Return == "" {
		t.Error(`Iterator::current Return empty, want "mixed"`)
	}
	if _, ok := b.Method("iterator", "CURRENT"); !ok {
		t.Error(`Method("iterator","CURRENT") = false, want case-insensitive hit`)
	}

	for _, c := range []string{"PHP_EOL", "E_ALL"} {
		if _, ok := b.Const(c); !ok {
			t.Errorf("Const(%q) = false, want true", c)
		}
	}
	if _, ok := b.Const("nope_zzz"); ok {
		t.Error(`Const("nope_zzz") = true, want false`)
	}
	// 常量是限定名键（未进短名表），但不应进 Func/Class 查询。
	if _, ok := b.Class("E_ALL"); ok {
		t.Error(`Class("E_ALL") = true, want false`)
	}

	t.Logf("phpsigfiles loaded: funcs=%d classes=%d consts=%d methods=%d",
		len(b.FuncNames()), len(b.ClassNames()), len(b.consts), len(b.methods))
}

func containsFold(xs []string, want string) bool {
	for _, s := range xs {
		if strings.EqualFold(s, want) {
			return true
		}
	}
	return false
}
