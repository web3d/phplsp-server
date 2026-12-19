package jsonrpc

import (
	"encoding/json"
	"errors"
	"io"
	"sync"
)

// Handler 处理一个请求/通知。返回 error 会以 JSON-RPC error 回给对端。
// 通知（无 id）时返回值被忽略。
type Handler func(params json.RawMessage) (result any, err error)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ErrMethodNotFound 由 dispatch 在未知 method 时返回。
var ErrMethodNotFound = errors.New("method not found")

// Server 持有 method→handler 表，在 stdio 上跑帧循环。
type Server struct {
	mu       sync.RWMutex
	handlers map[string]Handler
	onExit   func()
	// codec 在 Serve 期间设置，供 handler 主动推送通知（publishDiagnostics 等）。
	// dispatch 串行执行，writeMu 只是防御并发 Notify。
	codec   *Codec
	writeMu sync.Mutex
}

// notification 是无 id 的一元帧（服务端主动推送）。
type notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// Notify 向对端推送一条通知。未进入 Serve（codec 为 nil）时静默 no-op，
// 使单元测试可直接调用 handler 而不炸。
func (s *Server) Notify(method string, params any) error {
	s.mu.RLock()
	c := s.codec
	s.mu.RUnlock()
	if c == nil {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return c.writeJSON(notification{JSONRPC: "2.0", Method: method, Params: params})
}

func NewServer() *Server {
	return &Server{handlers: map[string]Handler{}}
}

// Register 注册一个方法处理器。
func (s *Server) Register(method string, h Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers[method] = h
}

// SetOnExit 注册收到 exit 通知时的回调（通常关闭流循环）。
func (s *Server) SetOnExit(f func()) { s.onExit = f }

// Serve 从 r 读帧、写响应到 w，直到 EOF 或 exit。
func (s *Server) Serve(r io.Reader, w io.Writer) error {
	codec := New(r, w)
	s.mu.Lock()
	s.codec = codec
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.codec = nil
		s.mu.Unlock()
	}()
	for {
		body, err := codec.Read()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var req request
		if err := json.Unmarshal(body, &req); err != nil {
			writeErr(codec, nil, -32700, "parse error")
			continue
		}
		res, herr := s.dispatch(req)
		if len(req.ID) == 0 {
			// 通知不回响应
			if req.Method == "exit" && s.onExit != nil {
				s.onExit()
				return nil
			}
			_ = res
			_ = herr
			continue
		}
		if herr != nil {
			writeErr(codec, req.ID, -32601, herr.Error())
			continue
		}
		if err := codec.writeJSON(response{JSONRPC: "2.0", ID: req.ID, Result: res}); err != nil {
			return err
		}
	}
}

func (s *Server) dispatch(req request) (any, error) {
	s.mu.RLock()
	h, ok := s.handlers[req.Method]
	s.mu.RUnlock()
	if !ok {
		return nil, ErrMethodNotFound
	}
	return h(req.Params)
}

func writeErr(codec *Codec, id json.RawMessage, code int, msg string) {
	_ = codec.writeJSON(response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg}})
}

func (c *Codec) writeJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.Write(b)
}
