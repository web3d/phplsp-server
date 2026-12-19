package jsonrpc

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

// 目标 API:
//   type Codec struct { ... }
//   func New(r io.Reader, w io.Writer) *Codec
//   func (c *Codec) Read() ([]byte, error)   // 读一帧 LSP base 协议: Content-Length 头 + \r\n\r\n + N 字节 body
//   func (c *Codec) Write(body []byte) error // 写一帧: "Content-Length: <len>\r\n\r\n<body>"

func TestCodecRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w := New(nil, &buf)
	if err := w.Write([]byte("{}")); err != nil {
		t.Fatalf("write1: %v", err)
	}
	if err := w.Write([]byte("[1,2,3]")); err != nil {
		t.Fatalf("write2: %v", err)
	}
	r := New(bytes.NewReader(buf.Bytes()), nil)
	a, err := r.Read()
	if err != nil || string(a) != "{}" {
		t.Fatalf("a=%q err=%v", a, err)
	}
	b, err := r.Read()
	if err != nil || string(b) != "[1,2,3]" {
		t.Fatalf("b=%q err=%v", b, err)
	}
	if _, err := r.Read(); !errors.Is(err, io.EOF) {
		t.Fatalf("want io.EOF got %v", err)
	}
}

func TestWriteFormat(t *testing.T) {
	var buf bytes.Buffer
	c := New(nil, &buf)
	if err := c.Write([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "Content-Length: 2\r\n\r\nhi"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestReadCaseAndExtraHeader(t *testing.T) {
	// 头名大小写不敏感；额外 Content-Type 存在；冒号两侧空格
	in := "content-length:2\r\nContent-Type: application/vscode-jsonrpc; charset=utf-8\r\n\r\n{}"
	c := New(strings.NewReader(in), nil)
	b, err := c.Read()
	if err != nil || string(b) != "{}" {
		t.Fatalf("got %q err=%v", b, err)
	}
}

func TestReadEmptyBody(t *testing.T) {
	c := New(strings.NewReader("Content-Length: 0\r\n\r\n"), nil)
	b, err := c.Read()
	if err != nil || len(b) != 0 {
		t.Fatalf("got %q err=%v", b, err)
	}
}

func TestReadErrors(t *testing.T) {
	cases := []struct {
		name, in string
		wantErr  error
	}{
		{"eof-at-start", "", io.EOF},
		{"truncated-body", "Content-Length: 10\r\n\r\nabc", io.ErrUnexpectedEOF},
		{"no-content-length", "Garbage: yes\r\n\r\n{}", nil}, // 只要 err != nil 即可
		{"bad-length", "Content-Length: notanumber\r\n\r\n{}", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := New(strings.NewReader(tc.in), nil)
			_, err := c.Read()
			if err == nil {
				t.Fatalf("want err, got nil")
			}
			switch tc.wantErr {
			case io.EOF:
				if !errors.Is(err, io.EOF) {
					t.Fatalf("want io.EOF got %v", err)
				}
			case io.ErrUnexpectedEOF:
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("want io.ErrUnexpectedEOF got %v", err)
				}
			}
		})
	}
}
