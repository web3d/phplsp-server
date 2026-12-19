package main

import (
	"bytes"
	"testing"

	"github.com/web3d/phplsp-server/internal/jsonrpc"
)

// TestReadReplySkipsServerInitiatedFrames 钉住 probe 线客户端的一条硬要求：
// 服务端会在响应之间主动推通知（didOpen → textDocument/publishDiagnostics），
// 读响应必须按 id 匹配、跳过非响应帧，否则每个结果都错位一格。
//
// 这条不是假想：P1 首轮就用错位后的读数编造了一个"位置敏感性缺陷"
// （相邻列 refs 在 0/7078/203 跳变），并已写进 spec。真相是 refs 从没跳过格，
// 是尺子把 publishDiagnostics 当成了第一条响应。测量工具的错比被测物的错更危险。
func TestReadReplySkipsServerInitiatedFrames(t *testing.T) {
	var wire bytes.Buffer
	w := jsonrpc.New(nil, &wire)
	// 服务端主动推的诊断通知：无 id、无 result 语义。
	_ = w.Write([]byte(`{"jsonrpc":"2.0","method":"textDocument/publishDiagnostics","params":{"uri":"file:///a.php","diagnostics":[]}}`))
	// 另一条窗口/showMessage 式通知，模拟多条混杂。
	_ = w.Write([]byte(`{"jsonrpc":"2.0","method":"window/logMessage","params":{"type":3,"message":"scanned"}}`))
	// 真正的响应。
	_ = w.Write([]byte(`{"jsonrpc":"2.0","id":"7","result":[{"uri":"file:///a.php"}]}`))

	r := jsonrpc.New(bytes.NewReader(wire.Bytes()), nil)
	frame, err := readReply(r, "7")
	if err != nil {
		t.Fatalf("readReply 失败: %v", err)
	}
	if !bytes.Contains(frame, []byte(`"id":"7"`)) {
		t.Fatalf("拿到的不是 id=7 的响应帧，而是错位帧: %s", frame)
	}
	if bytes.Contains(frame, []byte("publishDiagnostics")) || bytes.Contains(frame, []byte("window/logMessage")) {
		t.Fatalf("把通知帧当成了响应: %s", frame)
	}
}

// TestReadReplyNotifiesOnServerRequest 服务端反向请求（如 client/registerCapability）
// 带 id 但不是我方请求的响应，同样必须跳过。
func TestReadReplyNotifiesOnServerRequest(t *testing.T) {
	var wire bytes.Buffer
	w := jsonrpc.New(nil, &wire)
	_ = w.Write([]byte(`{"jsonrpc":"2.0","id":"srv-1","method":"client/registerCapability","params":{}}`))
	_ = w.Write([]byte(`{"jsonrpc":"2.0","id":"9","result":null}`))
	r := jsonrpc.New(bytes.NewReader(wire.Bytes()), nil)
	frame, err := readReply(r, "9")
	if err != nil {
		t.Fatalf("readReply 失败: %v", err)
	}
	if !bytes.Contains(frame, []byte(`"id":"9"`)) {
		t.Fatalf("反向请求帧未被跳过: %s", frame)
	}
}

// TestReadReplyIgnoresIdCollidingServerRequest 把错位判据真正承重的那一半钉住。
//
// 上一条用的是 "srv-1" 这种不撞号的 id，**只比 id 也照样过**——它其实没在测「method 必须为空」
// 这条判据。会咬人的场景是撞号：probe 的 id 从 "1" 起数，server 若反向请求用整数 id 1，
// 帧体里的 id 归一后就是 "1"，只看 id 的读法会把 server 的请求当成我方响应，全线错位一格。
// 负控 N2b 正是靠这条把 readReply 侧的判据证伪（spec-probe-stdio-drain §5.1）。
func TestReadReplyIgnoresIdCollidingServerRequest(t *testing.T) {
	var wire bytes.Buffer
	w := jsonrpc.New(nil, &wire)
	_ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","method":"client/registerCapability","params":{}}`))
	_ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{"contents":"real"}}`))
	r := jsonrpc.New(bytes.NewReader(wire.Bytes()), nil)
	frame, err := readReply(r, "1")
	if err != nil {
		t.Fatalf("readReply 失败: %v", err)
	}
	if bytes.Contains(frame, []byte("registerCapability")) {
		t.Fatalf("把撞号的反向请求当成了响应（method 判据失效）: %s", frame)
	}
	if !bytes.Contains(frame, []byte(`"contents":"real"`)) {
		t.Fatalf("没拿到真正的响应帧: %s", frame)
	}
}
