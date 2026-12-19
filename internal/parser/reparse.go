package parser

import (
	"context"

	sitter "github.com/smacker/go-tree-sitter"
)

// Edit 描述一次字节级增量修改：[StartByte, OldEndByte) 被替换为 NewText。
type Edit struct {
	StartByte  int
	OldEndByte int
	NewText    string
}

// Reparse 依据编辑对旧树做增量重解析，返回新的 *File。
// newSrc 必须是应用该编辑之后的完整源码（Buffer 负责维护）。
// old 为 nil 时退化为全量解析。
func Reparse(old *File, edits []Edit, newSrc []byte) (*File, error) {
	var oldTree *sitter.Tree
	if old != nil && old.tree != nil {
		oldTree = old.tree.(*sitter.Tree)
	}
	if oldTree == nil {
		return Parse(newSrc)
	}
	p := newParser()
	for _, e := range edits {
		oldTree.Edit(sitter.EditInput{
			StartIndex:  uint32(e.StartByte),
			OldEndIndex: uint32(e.OldEndByte),
			NewEndIndex: uint32(e.StartByte + len(e.NewText)),
			StartPoint:  pointOf(old.src, e.StartByte),
			OldEndPoint: pointOf(old.src, e.OldEndByte),
			NewEndPoint: pointOf(newSrc, e.StartByte+len(e.NewText)),
		})
	}
	tree, err := p.ParseCtx(context.Background(), oldTree, newSrc)
	if err != nil {
		return nil, err
	}
	return buildFile(tree, newSrc), nil
}

// pointOf 计算字节偏对应的 tree-sitter Point（Row 0-based，Column 为字节列）。
func pointOf(src []byte, off int) sitter.Point {
	row := uint32(0)
	lineStart := 0
	for i := 0; i < off && i < len(src); i++ {
		if src[i] == '\n' {
			row++
			lineStart = i + 1
		}
	}
	return sitter.Point{Row: row, Column: uint32(off - lineStart)}
}
