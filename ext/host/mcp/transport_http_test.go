package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHTTPServer is a minimal MCP server speaking Streamable HTTP: it accepts
// one JSON-RPC message per POST and answers according to the spec, so the
// tests exercise the real framing rules instead of a client-side fiction.
//
// fakeHTTPServer 是一个说 Streamable HTTP 的最小 MCP 服务端：每次 POST 收一条
// JSON-RPC 消息并按规范应答，故测试检验的是真实分帧规则，而非客户端侧的虚构。
type fakeHTTPServer struct {
	mu       sync.Mutex
	session  string
	requests []string // methods seen, in order
	// sse selects the SSE reply shape; false answers application/json.
	//
	// sse 选择 SSE 应答形态；false 则应答 application/json。
	sse bool
	// sessionOnInit assigns a session id during initialize.
	//
	// sessionOnInit 在 initialize 期间分配会话 id。
	sessionOnInit bool
	catalog       []remoteCallable
	deleted       bool
	// acceptSeen records the Accept header of the last POST, so the test can
	// assert the dual content type the spec requires.
	//
	// acceptSeen 记录最近一次 POST 的 Accept 头，使测试能断言规范要求的双类型。
	acceptSeen string
	// initHeaders records headers on the initialize request.
	//
	// initHeaders 记录 initialize 请求上的头。
	initHeaders http.Header
}

func (f *fakeHTTPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		f.mu.Lock()
		f.deleted = true
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var msg inbound
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.acceptSeen = r.Header.Get("Accept")
	f.requests = append(f.requests, msg.Method)
	if msg.Method == "initialize" {
		f.initHeaders = r.Header.Clone()
	}
	session := f.session
	sse := f.sse
	f.mu.Unlock()

	// The spec: a client that has a session id must send it back.
	//
	// 规范：已持有会话 id 的客户端必须在后续请求中回带。
	if msg.Method != "initialize" && session != "" && r.Header.Get(sessionHeader) != session {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	if msg.Method == "" {
		w.WriteHeader(http.StatusAccepted) // a reply to a server request
		return
	}

	f.mu.Lock()
	assignSession := f.sessionOnInit && msg.Method == "initialize"
	f.mu.Unlock()
	if assignSession {
		w.Header().Set(sessionHeader, "sess-1234")
		f.mu.Lock()
		f.session = "sess-1234"
		f.mu.Unlock()
	}

	result := f.resultFor(msg.Method)
	reply := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, strings.TrimSpace(string(msg.ID)), result)

	if !sse {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, reply)
		return
	}
	// Interleave a notification before the response: the spec allows the
	// server to send related messages on the stream, and a client that only
	// reads a single JSON object would lose it.
	//
	// 在应答前穿插一条通知：规范允许服务端在该流上发送相关消息，而只读单个
	// JSON 对象的客户端会丢失它。
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, ": keepalive\n\n")
	fmt.Fprint(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\",\"params\":{\"level\":\"info\",\"data\":\"interleaved\"}}\n\n")
	fmt.Fprintf(w, "event: message\ndata: %s\n\n", reply)
}

func (f *fakeHTTPServer) resultFor(method string) string {
	switch method {
	case "initialize":
		return `{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"fake","version":"0"}}`
	case "tools/list":
		b, _ := json.Marshal(map[string]any{"tools": f.catalog})
		return string(b)
	case "tools/call":
		return `{"content":[{"type":"text","text":"pong"}]}`
	default:
		return `{}`
	}
}

func (f *fakeHTTPServer) sawMethod(m string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, got := range f.requests {
		if got == m {
			return true
		}
	}
	return false
}

// TestCompileOverStreamableHTTP proves the http transport completes the same
// handshake and catalog read as stdio, with the reply arriving as a single
// JSON object.
//
// TestCompileOverStreamableHTTP 证明 http 传输完成与 stdio 相同的握手与目录
// 读取，且应答以单个 JSON 对象抵达。
func TestCompileOverStreamableHTTP(t *testing.T) {
	f := &fakeHTTPServer{catalog: []remoteCallable{
		{Name: "remote_tool", Description: "remote", InputSchema: raw(`{"type":"object"}`)},
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()

	art, err := Compiler(context.Background(), nil, launchJSON(t, map[string]any{
		"name": "remote", "url": srv.URL,
	}))
	if err != nil {
		t.Fatalf("Compiler over http = %v", err)
	}
	if len(art.Callables) != 1 || art.Callables[0].Ext.Name != "remote_tool" {
		t.Fatalf("got %d callables, want the remote tool", len(art.Callables))
	}
	if !f.sawMethod("initialize") || !f.sawMethod("tools/list") {
		t.Fatalf("handshake methods seen = %v", f.requests)
	}
	// The spec requires both reply shapes be accepted.
	//
	// 规范要求两种应答形态都被接受。
	if !strings.Contains(f.acceptSeen, "application/json") || !strings.Contains(f.acceptSeen, "text/event-stream") {
		t.Fatalf("Accept = %q, want both application/json and text/event-stream", f.acceptSeen)
	}
}

// TestStreamableHTTPReadsSSEStream proves an SSE reply is parsed and that a
// message interleaved before the response is not lost.
//
// TestStreamableHTTPReadsSSEStream 证明 SSE 应答被解析，且应答前穿插的消息
// 没有丢失。
func TestStreamableHTTPReadsSSEStream(t *testing.T) {
	f := &fakeHTTPServer{
		sse:     true,
		catalog: []remoteCallable{{Name: "t", InputSchema: raw(`{}`)}},
	}
	srv := httptest.NewServer(f)
	defer srv.Close()

	art, err := Compiler(context.Background(), nil, launchJSON(t, map[string]any{"url": srv.URL}))
	if err != nil {
		t.Fatalf("Compiler over SSE = %v", err)
	}
	if len(art.Callables) != 1 {
		t.Fatalf("got %d callables, want 1", len(art.Callables))
	}
}

// TestStreamableHTTPEchoesSessionID proves the session id handed out at
// initialize is sent on every later request, which the spec makes mandatory.
//
// TestStreamableHTTPEchoesSessionID 证明 initialize 下发的会话 id 在其后每个
// 请求上都回带，这是规范的强制要求。
func TestStreamableHTTPEchoesSessionID(t *testing.T) {
	f := &fakeHTTPServer{
		sessionOnInit: true,
		catalog:       []remoteCallable{{Name: "t", InputSchema: raw(`{}`)}},
	}
	srv := httptest.NewServer(f)
	defer srv.Close()

	if _, err := Compiler(context.Background(), nil, launchJSON(t, map[string]any{"url": srv.URL})); err != nil {
		t.Fatalf("Compiler = %v", err)
	}
	// The fake answers 400 when the id is missing, so reaching tools/list at
	// all proves it was echoed.
	//
	// 缺 id 时假服务端回 400，故能走到 tools/list 即证明它被回带。
	if !f.sawMethod("tools/list") {
		t.Fatalf("requests = %v, want tools/list reached with the session id", f.requests)
	}
}

// TestStreamableHTTPSendsConfiguredHeaders proves an Authorization token
// configured by the operator reaches the initialize request, which is the one
// most servers gate on.
//
// TestStreamableHTTPSendsConfiguredHeaders 证明运维方配置的 Authorization 令牌
// 抵达 initialize 请求，而多数服务端正是在此设卡。
func TestStreamableHTTPSendsConfiguredHeaders(t *testing.T) {
	f := &fakeHTTPServer{catalog: []remoteCallable{{Name: "t", InputSchema: raw(`{}`)}}}
	srv := httptest.NewServer(f)
	defer srv.Close()

	if _, err := Compiler(context.Background(), nil, launchJSON(t, map[string]any{
		"url": srv.URL, "headers": map[string]string{"Authorization": "Bearer t0ken"},
	})); err != nil {
		t.Fatalf("Compiler = %v", err)
	}
	if got := f.initHeaders.Get("Authorization"); got != "Bearer t0ken" {
		t.Fatalf("initialize Authorization = %q, want the configured token", got)
	}
}

// TestStreamableHTTPCallsRemoteTool proves a tool call round-trips over http,
// so the transport is usable for more than the install handshake.
//
// TestStreamableHTTPCallsRemoteTool 证明工具调用经 http 往返成功，故该传输
// 不只在安装握手时可用。
func TestStreamableHTTPCallsRemoteTool(t *testing.T) {
	f := &fakeHTTPServer{catalog: []remoteCallable{{Name: "echo", InputSchema: raw(`{"type":"object"}`)}}}
	srv := httptest.NewServer(f)
	defer srv.Close()

	art, err := Compiler(context.Background(), nil, launchJSON(t, map[string]any{"url": srv.URL}))
	if err != nil {
		t.Fatalf("Compiler = %v", err)
	}
	out, err := art.Callables[0].Inv.Invoke(context.Background(), nil, `{"x":1}`)
	if err != nil {
		t.Fatalf("Invoke = %v", err)
	}
	if !strings.Contains(out, "pong") {
		t.Fatalf("Invoke result = %s, want the server's text content", out)
	}
	defer func() { _ = art.Callables[0].Inv.(interface{ Close() error }).Close() }()
}

// TestLaunchSpecTransportValidation pins the entry-point rules: exactly one of
// command/url, and an explicit transport must agree with the field given.
//
// TestLaunchSpecTransportValidation 钉住入口规则：command/url 恰给一个，且
// 显式 transport 必须与所给字段一致。
func TestLaunchSpecTransportValidation(t *testing.T) {
	cases := []struct {
		name string
		spec string
		ok   bool
	}{
		{"command only", `{"command":"x"}`, true},
		{"url only", `{"url":"http://x"}`, true},
		{"explicit stdio", `{"command":"x","transport":"stdio"}`, true},
		{"explicit http", `{"url":"http://x","transport":"http"}`, true},
		{"neither", `{}`, false},
		{"both", `{"command":"x","url":"http://x"}`, false},
		{"http on command", `{"command":"x","transport":"http"}`, false},
		{"stdio on url", `{"url":"http://x","transport":"stdio"}`, false},
		{"unknown", `{"command":"x","transport":"sse"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// resolveTransport is the entry-point validator; Compiler calls it
			// before any side effect, so testing it directly keeps the failure
			// from requiring a live server.
			//
			// resolveTransport 是入口校验器；Compiler 在任何副作用前调用它，
			// 故直接测试它可避免为失败用例起真实服务端。
			var spec launchSpec
			if err := json.Unmarshal([]byte(tc.spec), &spec); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			_, err := resolveTransport(spec)
			if tc.ok && err != nil {
				t.Fatalf("want accepted, got %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("want a validation error, got nil")
			}
		})
	}
}

// launchJSON builds the install blob the Compiler decodes.
//
// launchJSON 构造 Compiler 解码的安装描述。
func launchJSON(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal launch spec: %v", err)
	}
	return b
}

// TestStreamableHTTPDeleteOnClose proves Close terminates the session with
// DELETE, which is the protocol's way to say the client is done.
//
// TestStreamableHTTPDeleteOnClose 证明 Close 用 DELETE 终止会话，这是协议表达
// 「客户端已完成」的方式。
func TestStreamableHTTPDeleteOnClose(t *testing.T) {
	f := &fakeHTTPServer{sessionOnInit: true, catalog: []remoteCallable{{Name: "t", InputSchema: raw(`{}`)}}}
	srv := httptest.NewServer(f)
	defer srv.Close()

	tr := newHTTPTransport(srv.URL, nil, nil)
	rpc := newRPCClientTransport(tr)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// A real call forces the handshake and learns the session id.
	//
	// 一次真实调用促发握手并学到会话 id。
	if _, err := rpc.call(ctx, "initialize", map[string]any{}); err != nil {
		t.Fatalf("initialize over http = %v", err)
	}
	_ = rpc.Close()
	if !f.deleted {
		t.Fatal("want a DELETE on close")
	}
}
