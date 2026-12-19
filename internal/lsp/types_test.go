package lsp

import (
	"encoding/json"
	"strings"
	"testing"
)

// 目标 API: 最小 LSP 类型子集，字段名与 LSP 3.17 规范一致（camelCase JSON key）。
// 至少声明以下 struct，字段带 json tag（可选字段带 omitempty）：
//   Position { Line, Character }
//   Range    { Start, End Position }
//   Location { URI string; Range Range }
//   TextEdit { Range Range; NewText string }
//   MarkupContent { Kind, Value string }
//   Hover    { Contents MarkupContent; Range *Range }
//   Diagnostic { Range Range; Severity int; Message string; Source string }
//   ServerCapabilities { HoverProvider, DefinitionProvider, ReferencesProvider,
//                        DocumentSymbolProvider, WorkspaceSymbolProvider,
//                        CompletionProvider, SignatureHelpProvider, RenameProvider,
//                        ImplementationProvider, TypeDefinitionProvider bool }
//   InitializeResult { Capabilities ServerCapabilities }

func TestMarshalPositionCamelCase(t *testing.T) {
	b, err := json.Marshal(Position{Line: 3, Character: 7})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"line":3,"character":7}` {
		t.Fatalf("got %s", b)
	}
}

func TestMarshalRangeNested(t *testing.T) {
	r := Range{Start: Position{Line: 1, Character: 0}, End: Position{Line: 1, Character: 5}}
	b, _ := json.Marshal(r)
	if string(b) != `{"start":{"line":1,"character":0},"end":{"line":1,"character":5}}` {
		t.Fatalf("got %s", b)
	}
}

func TestUnmarshalHoverWithRange(t *testing.T) {
	in := `{"contents":{"kind":"markdown","value":"**Foo**"},"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":5}}}`
	var h Hover
	if err := json.Unmarshal([]byte(in), &h); err != nil {
		t.Fatal(err)
	}
	if h.Contents.Kind != "markdown" || h.Contents.Value != "**Foo**" {
		t.Fatalf("contents=%+v", h.Contents)
	}
	if h.Range == nil {
		t.Fatal("want non-nil range")
	}
	if h.Range.Start.Line != 1 || h.Range.End.Character != 5 {
		t.Fatalf("range=%+v", *h.Range)
	}
}

func TestUnmarshalHoverWithoutRange(t *testing.T) {
	in := `{"contents":{"kind":"plaintext","value":"x"}}`
	var h Hover
	if err := json.Unmarshal([]byte(in), &h); err != nil {
		t.Fatal(err)
	}
	if h.Range != nil {
		t.Fatalf("want nil range, got %+v", h.Range)
	}
}

func TestInitializeResultOmitsFalseCaps(t *testing.T) {
	ir := InitializeResult{Capabilities: ServerCapabilities{HoverProvider: true, DefinitionProvider: true}}
	b, err := json.Marshal(ir)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"hoverProvider":true`) {
		t.Fatalf("missing hoverProvider: %s", s)
	}
	if !strings.Contains(s, `"definitionProvider":true`) {
		t.Fatalf("missing definitionProvider: %s", s)
	}
	// 未开的 cap 应被 omitempty 掉
	if strings.Contains(s, `"referencesProvider"`) {
		t.Fatalf("false-capability should be omitted: %s", s)
	}
}

func TestTextEditUnmarshal(t *testing.T) {
	in := `{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":3}},"newText":"foo"}`
	var te TextEdit
	if err := json.Unmarshal([]byte(in), &te); err != nil {
		t.Fatal(err)
	}
	if te.NewText != "foo" {
		t.Fatalf("newText=%q", te.NewText)
	}
	if te.Range.Start.Line != 0 || te.Range.End.Character != 3 {
		t.Fatalf("range=%+v", te.Range)
	}
}

func TestLocationUnmarshal(t *testing.T) {
	in := `{"uri":"file:///tmp/a.php","range":{"start":{"line":10,"character":2},"end":{"line":10,"character":8}}}`
	var loc Location
	if err := json.Unmarshal([]byte(in), &loc); err != nil {
		t.Fatal(err)
	}
	if loc.URI != "file:///tmp/a.php" {
		t.Fatalf("uri=%q", loc.URI)
	}
	if loc.Range.Start.Line != 10 {
		t.Fatalf("range=%+v", loc.Range)
	}
}
