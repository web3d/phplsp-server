package parser

// Src 返回文件原始字节，供索引层定位 docblock 注解行的偏移。
func (f *File) Src() []byte {
	if f == nil {
		return nil
	}
	return f.src
}

// EnclosingFunc 返回包含 off 的最内层可执行作用域（method 体或顶层 function）的字节区间。
// 用于变量 references/rename 的作用域裁剪。ok=false 表示不在任何函数内。
func (f *File) EnclosingFunc(off int) (start, end int, name string, ok bool) {
	if f == nil {
		return 0, 0, "", false
	}
	// 先查类内 method（更内层）
	for _, d := range f.Decls {
		for _, m := range d.Members {
			if m.Kind == "method" && off >= m.StartByte && off < m.EndByte {
				return m.StartByte, m.EndByte, m.Name, true
			}
		}
	}
	for _, d := range f.Decls {
		if d.Kind == "function" && off >= d.StartByte && off < d.EndByte {
			return d.StartByte, d.EndByte, d.Name, true
		}
	}
	return 0, 0, "", false
}

// EnclosingClass 返回包含 off 的类型声明（class/interface/trait/enum），未命中返回 nil。
func (f *File) EnclosingClass(off int) *Decl {
	if f == nil {
		return nil
	}
	for i := range f.Decls {
		d := &f.Decls[i]
		switch d.Kind {
		case "class", "interface", "trait", "enum":
			if off >= d.StartByte && off < d.EndByte {
				return d
			}
		}
	}
	return nil
}
