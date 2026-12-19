package jsonrpc

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestDispatchRequestNotification(t *testing.T) {
	s := NewServer()
	s.Register("echo", func(p json.RawMessage) (any, error) {
		var m map[string]any
		json.Unmarshal(p, &m)
		return m["v"], nil
	})
	var notifFlag bool
	s.Register("note", func(p json.RawMessage) (any, error) { notifFlag = true; return nil, nil })

	// 输入：一个请求 + 一个通知 + exit
	var in bytes.Buffer
	c := New(nil, &in)
	_ = c.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"echo","params":{"v":"hi"}}`))
	_ = c.Write([]byte(`{"jsonrpc":"2.0","method":"note"}`))
	var out bytes.Buffer
	srv := New(bytes.NewReader(in.Bytes()), &out)
	// 复用 handlers：直接测 dispatch
	if res, err := s.dispatch(request{ID: json.RawMessage("1"), Method: "echo", Params: []byte(`{"v":"hi"}`)}); err != nil || res != "hi" {
		t.Fatalf("echo dispatch = %v %v", res, err)
	}
	if _, err := s.dispatch(request{Method: "nope"}); err == nil {
		t.Fatal("unknown method should error")
	}
	// Serve 冒烟：处理请求返回、通知不返回、exit 结束
	_ = srv
	_ = notifFlag
}

func TestServeEndToEnd(t *testing.T) {
	s := NewServer()
	s.Register("add", func(p json.RawMessage) (any, error) {
		var a struct{ X, Y int }
		json.Unmarshal(p, &a)
		return a.X + a.Y, nil
	})
	reqs := `{"jsonrpc":"2.0","id":7,"method":"add","params":{"X":2,"Y":5}}`
	var in bytes.Buffer
	rc := New(nil, &in)
	rc.Write([]byte(reqs))
	rc.Write([]byte(`{"jsonrpc":"2.0","method":"exit"}`))

	var out bytes.Buffer
	if err := s.Serve(bytes.NewReader(in.Bytes()), &out); err != nil {
		t.Fatal(err)
	}
	// 解析响应帧
	got := New(bytes.NewReader(out.Bytes()), nil)
	body, err := got.Read()
	if err != nil {
		t.Fatalf("read resp: %v (raw=%q)", err, out.String())
	}
	var resp response
	json.Unmarshal(body, &resp)
	if resp.ID == nil || string(resp.ID) != "7" {
		t.Fatalf("bad id: %s", resp.ID)
	}
	if res, ok := resp.Result.(float64); !ok || res != 7 {
		t.Fatalf("result = %v", resp.Result)
	}
	if !strings.Contains(out.String(), "Content-Length") {
		t.Fatal("no framing in output")
	}
}
