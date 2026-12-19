package lsp

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/web3d/phplsp-server/internal/positions"
)

func toPos(p positions.Position) Position {
	return Position{Line: p.Line, Character: p.Character}
}

func rng(m *positions.Mapper, start, end int) Range {
	a, b := m.ByteRange(start, end)
	return Range{Start: toPos(a), End: toPos(b)}
}

func kindSymbol(kind string) int {
	switch kind {
	case "class":
		return SymClass
	case "interface":
		return SymInterface
	case "enum":
		return SymEnum
	case "function":
		return SymFunction
	case "method":
		return SymMethod
	case "property":
		return SymProperty
	case "const":
		return SymConstant
	}
	return SymFile
}

// --- textDocument/documentSymbol ---

type docSymbolParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
}

func (s *Server) onDocumentSymbol(p json.RawMessage) (any, error) {
	var dp docSymbolParams
	if err := json.Unmarshal(p, &dp); err != nil {
		return nil, err
	}
	d := s.docs[dp.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	var out []DocumentSymbol
	for _, decl := range d.f.Decls {
		sel := rng(d.mapper, decl.NameStart, decl.NameEnd)
		if decl.NameStart == decl.NameEnd {
			sel = rng(d.mapper, decl.StartByte, decl.EndByte)
		}
		ds := DocumentSymbol{
			Name:           decl.Name,
			Kind:           kindSymbol(decl.Kind),
			Range:          rng(d.mapper, decl.StartByte, decl.EndByte),
			SelectionRange: sel,
		}
		if decl.Kind == "function" && decl.Return != "" {
			ds.Detail = decl.Return
		}
		for _, m := range decl.Members {
			msel := rng(d.mapper, m.NameStart, m.NameEnd)
			child := DocumentSymbol{
				Name:           m.Name,
				Kind:           kindSymbol(m.Kind),
				Range:          rng(d.mapper, m.StartByte, m.EndByte),
				SelectionRange: msel,
			}
			if m.Kind == "method" && m.Return != "" {
				child.Detail = m.Return
			} else if m.Kind == "property" && m.Type != "" {
				child.Detail = m.Type
			}
			ds.Children = append(ds.Children, child)
		}
		out = append(out, ds)
	}
	return out, nil
}

// --- workspace/symbol ---

type wsSymbolParams struct {
	Query string `json:"query"`
}

func (s *Server) onWorkspaceSymbol(p json.RawMessage) (any, error) {
	var wp wsSymbolParams
	if err := json.Unmarshal(p, &wp); err != nil {
		return nil, err
	}
	q := strings.ToLower(wp.Query)
	var out []WorkspaceSymbol
	for _, fi := range s.ws.Files {
		for _, e := range fi.Entries {
			if q != "" && !strings.Contains(strings.ToLower(shortOf(e.Name)), q) {
				continue
			}
			kind := kindSymbol(e.Kind)
			if e.Kind == "function" || e.Kind == "class" || e.Kind == "interface" ||
				e.Kind == "trait" || e.Kind == "enum" || e.Kind == "const" {
				out = append(out, WorkspaceSymbol{
					Name: shortOf(e.Name),
					Kind: kind,
					Location: Location{
						URI:   e.URI,
						Range: rng(s.mapperOr(e.URI, e.StartByte, e.EndByte), e.StartByte, e.NameEnd),
					},
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > symbolResultCap {
		out = out[:symbolResultCap]
	}
	return out, nil
}

func shortOf(name string) string {
	if i := strings.LastIndexByte(name, '\\'); i >= 0 {
		return name[i+1:]
	}
	return name
}

// mapperOr 返回某 uri 的 mapper；未打开则用临时 mapper（字节≈列近似，仅用于符号定位兜底）。
func (s *Server) mapperOr(uri string, start, end int) *positions.Mapper {
	if d, ok := s.docs[uri]; ok {
		return s.docMapper(uri, d)
	}
	return positions.NewMapper(nil)
}

// --- textDocument/foldingRange ---

func (s *Server) onFoldingRange(p json.RawMessage) (any, error) {
	var dp docSymbolParams
	if err := json.Unmarshal(p, &dp); err != nil {
		return nil, err
	}
	d := s.docs[dp.TextDocument.URI]
	if d == nil {
		return nil, nil
	}
	var out []FoldingRange
	add := func(start, end int, kind string) {
		a, b := d.mapper.ByteRange(start, end)
		if b.Line > a.Line {
			out = append(out, FoldingRange{StartLine: a.Line, EndLine: b.Line, Kind: kind})
		}
	}
	for _, decl := range d.f.Decls {
		add(decl.StartByte, decl.EndByte, "region")
		for _, m := range decl.Members {
			add(m.StartByte, m.EndByte, "region")
		}
	}
	return out, nil
}
