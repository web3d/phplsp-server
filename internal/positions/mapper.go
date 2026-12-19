package positions

import (
	"unicode/utf8"
)

type Position struct {
	Line      int // 0-based
	Character int // 0-based, UTF-16 code unit column
}

type Mapper struct {
	src       []byte
	lineStart []int // byte offsets of each line start; trailing sentinel len(src)
}

func NewMapper(src []byte) *Mapper {
	m := &Mapper{src: src}
	m.lineStart = make([]int, 0, 64)
	m.lineStart = append(m.lineStart, 0)
	for i := 0; i < len(src); {
		c := src[i]
		switch c {
		case '\n':
			m.lineStart = append(m.lineStart, i+1)
			i++
		case '\r':
			if i+1 < len(src) && src[i+1] == '\n' {
				m.lineStart = append(m.lineStart, i+2)
				i += 2
			} else {
				m.lineStart = append(m.lineStart, i+1)
				i++
			}
		default:
			i++
		}
	}
	m.lineStart = append(m.lineStart, len(src))
	return m
}

func (m *Mapper) ByteToPos(b int) Position {
	if b < 0 {
		b = 0
	}
	if b > len(m.src) {
		b = len(m.src)
	}

	// binary search over real lines only: exclude the trailing sentinel
	lo, hi := 0, len(m.lineStart)-2
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if m.lineStart[mid] <= b {
			lo = mid
		} else {
			hi = mid - 1
		}
	}

	line := lo
	prefix := m.src[m.lineStart[line]:b]
	u := 0
	for _, r := range string(prefix) {
		if r > 0xFFFF {
			u += 2
		} else {
			u++
		}
	}
	return Position{Line: line, Character: u}
}

func (m *Mapper) PosToByte(line, character int) int {
	if line < 0 {
		line = 0
	}
	if line > len(m.lineStart)-2 {
		line = len(m.lineStart) - 2
	}
	if character < 0 {
		character = 0
	}

	start := m.lineStart[line]
	end := m.lineStart[line+1]

	if character == 0 {
		return start
	}

	b := start
	u := 0
	for b < end {
		r, size := utf8.DecodeRuneInString(string(m.src[b:]))
		b += size
		if r > 0xFFFF {
			u += 2
		} else {
			u++
		}
		if u >= character {
			return b
		}
	}

	return end
}

func (m *Mapper) ByteRange(start, end int) (Position, Position) {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	if start > len(m.src) {
		start = len(m.src)
	}
	if end > len(m.src) {
		end = len(m.src)
	}
	return m.ByteToPos(start), m.ByteToPos(end)
}
