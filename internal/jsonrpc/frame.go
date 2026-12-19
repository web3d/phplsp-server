package jsonrpc

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Codec 是 LSP base-protocol 的帧编解码器。允许只读或只写模式（对端传 nil 即可）。
type Codec struct {
	r *bufio.Reader
	w io.Writer
}

func New(r io.Reader, w io.Writer) *Codec {
	c := &Codec{w: w}
	if r != nil {
		c.r = bufio.NewReader(r)
	}
	return c
}

func (c *Codec) Read() ([]byte, error) {
	if c.r == nil {
		return nil, errors.New("jsonrpc: reader not configured")
	}
	contentLen := -1
	for {
		line, err := c.r.ReadString('\n')
		if line != "" {
			trimmed := strings.TrimRight(line, "\r\n")
			if trimmed == "" {
				break // 空行 = header 结束
			}
			if i := strings.Index(trimmed, ":"); i > 0 {
				name := strings.ToLower(strings.TrimSpace(trimmed[:i]))
				val := strings.TrimSpace(trimmed[i+1:])
				if name == "content-length" {
					n, cerr := strconv.Atoi(val)
					if cerr != nil {
						return nil, fmt.Errorf("jsonrpc: bad content-length %q: %w", val, cerr)
					}
					contentLen = n
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				if contentLen == -1 && line == "" {
					return nil, io.EOF
				}
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	if contentLen < 0 {
		return nil, errors.New("jsonrpc: missing Content-Length header")
	}
	body := make([]byte, contentLen)
	if contentLen > 0 {
		if _, err := io.ReadFull(c.r, body); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	return body, nil
}

func (c *Codec) Write(body []byte) error {
	if c.w == nil {
		return errors.New("jsonrpc: writer not configured")
	}
	if _, err := fmt.Fprintf(c.w, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err := c.w.Write(body)
	return err
}
