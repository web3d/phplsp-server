package doc

import (
	"reflect"
	"testing"
)

// 目标 API:
//   type Property struct{ Kind, Type, Name, Desc string } // Kind = "property" | "property-read" | "property-write"
//   type Method   struct{ Ret, Name, Args, Desc string }
//   type Var      struct{ Type, Name, Desc string }
//   type Return   struct{ Type, Desc string }
//   type Labels struct {
//       Properties []Property
//       Methods    []Method
//       Vars       []Var
//       Returns    []Return
//   }
//   func Extract(docblock string) Labels
//
// 输入是原始 "/** ... */" 字符串（可含前后 `*` 每行前缀、前后空白、跨行）。
// 每 tag 只识别在**同一逻辑行内**（跨行续写不算，保持简单）。
// 空/无 tag → 相应 slice 为 nil。

func TestExtractEmpty(t *testing.T) {
	got := Extract("")
	if got.Properties != nil || got.Methods != nil || got.Vars != nil || got.Returns != nil {
		t.Fatalf("want zero, got %+v", got)
	}
}

func TestExtractNoTags(t *testing.T) {
	got := Extract("/** Just prose here, no tags. */")
	if !reflect.DeepEqual(got, Labels{}) {
		t.Fatalf("want zero Labels got %+v", got)
	}
}

func TestExtractOneProperty(t *testing.T) {
	in := "/** @property string $name the name */"
	got := Extract(in)
	want := Labels{Properties: []Property{{Kind: "property", Type: "string", Name: "$name", Desc: "the name"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestExtractPropertyRead(t *testing.T) {
	in := "/** @property-read int $id */"
	got := Extract(in)
	want := Labels{Properties: []Property{{Kind: "property-read", Type: "int", Name: "$id", Desc: ""}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestExtractMethod(t *testing.T) {
	in := "/** @method Foo bar(string $x, int $y) does stuff */"
	got := Extract(in)
	want := Labels{Methods: []Method{{Ret: "Foo", Name: "bar", Args: "string $x, int $y", Desc: "does stuff"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestExtractVar(t *testing.T) {
	in := "/** @var Bar $baz some doc */"
	got := Extract(in)
	want := Labels{Vars: []Var{{Type: "Bar", Name: "$baz", Desc: "some doc"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestExtractReturn(t *testing.T) {
	in := "/** @return Baz the result */"
	got := Extract(in)
	want := Labels{Returns: []Return{{Type: "Baz", Desc: "the result"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestExtractReturnVoidNoDesc(t *testing.T) {
	in := "/** @return void */"
	got := Extract(in)
	want := Labels{Returns: []Return{{Type: "void", Desc: ""}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestExtractMultiLine(t *testing.T) {
	in := "/**\n * Some class.\n * @property int $a first\n * @property string $b second\n * @return void\n */"
	got := Extract(in)
	want := Labels{
		Properties: []Property{
			{Kind: "property", Type: "int", Name: "$a", Desc: "first"},
			{Kind: "property", Type: "string", Name: "$b", Desc: "second"},
		},
		Returns: []Return{{Type: "void", Desc: ""}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestExtractMalformedSkipped(t *testing.T) {
	// @property 但缺 name → 该 tag 被忽略（返回零 Labels，不能 panic）
	got := Extract("/** @property */")
	if got.Properties != nil {
		t.Fatalf("want nil properties got %+v", got.Properties)
	}
	// @return 缺 type → 忽略
	if got := Extract("/** @return */"); got.Returns != nil {
		t.Fatalf("want nil returns got %+v", got.Returns)
	}
}

func TestExtractBareDocblockNoSlashes(t *testing.T) {
	// 输入没写 /** ... */ 外层，只是内容行；也应识别 @property
	got := Extract("@property string $x desc")
	want := Labels{Properties: []Property{{Kind: "property", Type: "string", Name: "$x", Desc: "desc"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}
