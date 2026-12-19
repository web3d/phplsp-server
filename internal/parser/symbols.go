package parser

import "fmt"

// Symbols 把 typed-AST 扁平成符号切片，供单文件索引与快照消费。
// 顺序：命名空间/导入不入表；顶层 class/interface/trait/enum/function + 各自成员 + 全局常量。
func (f *File) Symbols() []Symbol {
	if f == nil {
		return nil
	}
	var out []Symbol
	for _, d := range f.Decls {
		out = append(out, Symbol{
			Kind:      d.Kind,
			Name:      d.Name,
			Namespace: d.Namespace,
			Type:      d.Return,
			Doc:       d.Doc,
			StartByte: d.StartByte,
			EndByte:   d.EndByte,
			NameStart: d.NameStart,
			NameEnd:   d.NameEnd,
		})
		for _, m := range d.Members {
			s := Symbol{
				Kind:      m.Kind,
				Name:      m.Name,
				Parent:    d.Name,
				Namespace: d.Namespace,
				Doc:       m.Doc,
				StartByte: m.StartByte,
				EndByte:   m.EndByte,
				NameStart: m.NameStart,
				NameEnd:   m.NameEnd,
			}
			switch m.Kind {
			case "property":
				s.Type = m.Type
			case "method":
				s.Type = m.Return
			}
			out = append(out, s)
		}
	}
	for _, g := range f.Globals {
		out = append(out, Symbol{
			Kind:      "const",
			Name:      g.Name,
			Namespace: f.Namespace,
			StartByte: g.StartByte,
			EndByte:   g.EndByte,
			NameStart: g.StartByte,
			NameEnd:   g.EndByte,
		})
	}
	return out
}

// qualified 是符号的全限定名（含命名空间）。
func (s Symbol) qualified() string {
	if s.Namespace == "" {
		return s.Name
	}
	return s.Namespace + "\\" + s.Name
}

// String 便于快照/日志阅读。
func (s Symbol) String() string {
	if s.Parent != "" {
		return fmt.Sprintf("%s:%s::%s", s.Kind, s.Parent, s.Name)
	}
	return fmt.Sprintf("%s:%s", s.Kind, s.Name)
}
