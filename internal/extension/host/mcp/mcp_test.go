package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/model"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
	"github.com/go-gocel/gocel/workspace"
)

// fakeMCP speaks just enough MCP/JSON-RPC over an in-memory pipe to drive the
// host: initialize, tools/list, tools/call. It counts initialize requests and
// can emit a notifications/progress before answering a call.
//
// fakeMCP 在内存管道上讲最小可用的 MCP/JSON-RPC，驱动宿主：initialize、
// tools/list、tools/call。它统计 initialize 次数，并可在应答调用前发出
// notifications/progress。
type fakeMCP struct {
	mu            sync.Mutex
	tools         []remoteCallable
	calls         []string
	events        []abi.ExtEvent
	errReplies    []rpcError
	pings         []json.RawMessage
	inits         int
	initParams    []json.RawMessage
	emitProgress  bool
	emitMessage   bool
	messageOnInit bool
	requestOnList bool
	pingOnList    bool
	// rootsOnList makes the server ask roots/list right after tools/list; the
	// client's answer lands in roots (or rootsErrors when refused).
	//
	// rootsOnList 使服务端在 tools/list 后立即请求 roots/list；客户端答案落入
	// roots（被拒时落入 rootsErrors）。
	rootsOnList bool
	roots       []json.RawMessage
	rootsErrors []rpcError
	// samplingOnList / elicitationOnList make the server ask the corresponding
	// callback right after tools/list; replies land in sampling/elicitation (or
	// the *Errors slices when refused or failed).
	//
	// samplingOnList / elicitationOnList 使服务端在 tools/list 后立即请求相应回调；
	// 应答落入 sampling/elicitation（被拒或失败时落入 *Errors）。
	samplingOnList    bool
	sampling          []json.RawMessage
	samplingErrors    []rpcError
	elicitationOnList bool
	elicitation       []json.RawMessage
	elicitationErrors []rpcError

	// listChangedOnCall makes the server advertise extraTools and emit
	// notifications/tools/list_changed the first time a tool is called, so a
	// test can drive the catalog watcher.
	//
	// listChangedOnCall 使服务端在首次工具调用时声明 extraTools 并发出
	// notifications/tools/list_changed，使测试能驱动目录观察者。
	listChangedOnCall bool
	extraTools        []remoteCallable
}

func newFakeMCP(tools []remoteCallable) *fakeMCP { return &fakeMCP{tools: tools} }

func (f *fakeMCP) start(context.Context, ServerConfig) (transport, error) {
	client, server := net.Pipe()
	go f.serve(server)
	return newStdioTransport(client), nil
}

func (f *fakeMCP) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var req struct {
			Method string          `json:"method"`
			ID     float64         `json:"id"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			continue
		}
		if req.Method == "" {
			// A reply from the client to a server-initiated request.
			f.mu.Lock()
			switch {
			case int(req.ID) == serverRootsID && req.Error != nil:
				f.rootsErrors = append(f.rootsErrors, *req.Error)
			case int(req.ID) == serverRootsID && len(req.Result) > 0:
				f.roots = append(f.roots, append(json.RawMessage(nil), req.Result...))
			case int(req.ID) == serverSamplingID && req.Error != nil:
				f.samplingErrors = append(f.samplingErrors, *req.Error)
			case int(req.ID) == serverSamplingID && len(req.Result) > 0:
				f.sampling = append(f.sampling, append(json.RawMessage(nil), req.Result...))
			case int(req.ID) == serverElicitationID && req.Error != nil:
				f.elicitationErrors = append(f.elicitationErrors, *req.Error)
			case int(req.ID) == serverElicitationID && len(req.Result) > 0:
				f.elicitation = append(f.elicitation, append(json.RawMessage(nil), req.Result...))
			case req.Error != nil:
				f.errReplies = append(f.errReplies, *req.Error)
			case len(req.Result) > 0:
				f.pings = append(f.pings, append(json.RawMessage(nil), req.Result...))
			}
			f.mu.Unlock()
			continue
		}
		switch req.Method {
		case "initialize":
			f.mu.Lock()
			f.inits++
			f.initParams = append(f.initParams, append(json.RawMessage(nil), req.Params...))
			message := f.messageOnInit
			f.mu.Unlock()
			if message {
				f.notifyMessage(c)
			}
			f.reply(c, req.ID, map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]string{"name": "fake", "version": "test"},
			})
		case "tools/list":
			f.mu.Lock()
			tools := append([]remoteCallable(nil), f.tools...)
			request := f.requestOnList
			ping := f.pingOnList
			roots := f.rootsOnList
			sampling := f.samplingOnList
			elicitation := f.elicitationOnList
			f.mu.Unlock()
			f.reply(c, req.ID, map[string]any{"tools": tools})
			if request {
				f.serverRequest(c)
			}
			if ping {
				f.serverPing(c)
			}
			if roots {
				f.serverRootsList(c)
			}
			if sampling {
				f.serverSampling(c)
			}
			if elicitation {
				f.serverElicitation(c)
			}
		case "notifications/gocel/event":
			var evt abi.ExtEvent
			_ = json.Unmarshal(req.Params, &evt)
			f.mu.Lock()
			f.events = append(f.events, evt)
			f.mu.Unlock()
		case "tools/call":
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
				Meta      struct {
					ProgressToken string `json:"progressToken"`
				} `json:"_meta"`
			}
			_ = json.Unmarshal(req.Params, &p)
			f.mu.Lock()
			f.calls = append(f.calls, p.Name)
			emit := f.emitProgress && p.Meta.ProgressToken != ""
			message := f.emitMessage
			changed := f.listChangedOnCall
			if changed {
				f.tools = append(f.tools, f.extraTools...)
				f.listChangedOnCall = false // one-shot: avoid a reload storm
			}
			f.mu.Unlock()
			if emit {
				f.notifyProgress(c, p.Meta.ProgressToken)
			}
			if message {
				f.notifyMessage(c)
			}
			if changed {
				f.notifyToolsChanged(c)
			}
			text, _ := json.Marshal(p.Arguments)
			f.reply(c, req.ID, map[string]any{
				"content": []map[string]any{{"type": "text", "text": "echo:" + string(text)}},
				"isError": false,
			})
		}
	}
}

func (f *fakeMCP) reply(c net.Conn, id float64, result any) {
	msg, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	_, _ = c.Write(append(msg, '\n'))
}

func (f *fakeMCP) notifyProgress(c net.Conn, token string) {
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/progress",
		"params":  map[string]any{"progressToken": token, "progress": 0.5},
	})
	_, _ = c.Write(append(msg, '\n'))
}

// notifyMessage emits a server logging notification (no id).
//
// notifyMessage 发出服务端日志通知（无 id）。
func (f *fakeMCP) notifyMessage(c net.Conn) {
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/message",
		"params":  map[string]any{"level": "info", "logger": "fake", "data": "hello from server"},
	})
	_, _ = c.Write(append(msg, '\n'))
}

// serverPing emits a server-initiated ping request; the client must answer it
// with an empty result.
//
// serverPing 发出服务端主动 ping 请求；客户端必须以空结果应答。
func (f *fakeMCP) serverPing(c net.Conn) {
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      7001,
		"method":  "ping",
		"params":  map[string]any{},
	})
	_, _ = c.Write(append(msg, '\n'))
}

// serverRootsID is the id used for the fake server's roots/list request, so
// the test harness can tell its reply apart from a ping reply.
//
// serverRootsID 是假服务端 roots/list 请求使用的 id，使测试装置能把它的应答与
// ping 应答区分开。
const serverRootsID = 8001

// serverRootsList emits a server-initiated roots/list request; the client
// answers it only when the connection opted into roots, else method-not-found.
//
// serverRootsList 发出服务端主动 roots/list 请求；仅当连接选择 roots 时客户端
// 应答，否则 method-not-found。
func (f *fakeMCP) serverRootsList(c net.Conn) {
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      serverRootsID,
		"method":  "roots/list",
		"params":  map[string]any{},
	})
	_, _ = c.Write(append(msg, '\n'))
}

// serverSamplingID is the id of the fake server's sampling/createMessage
// request; serverElicitationID is that of its elicitation/create request.
//
// serverSamplingID 是假服务端 sampling/createMessage 请求的 id；
// serverElicitationID 是其 elicitation/create 请求的 id。
const (
	serverSamplingID    = 8002
	serverElicitationID = 8003
)

// serverSampling emits a server-initiated sampling/createMessage request with
// a system prompt and one user message.
//
// serverSampling 发出服务端主动 sampling/createMessage 请求，带一个系统提示与
// 一条用户消息。
func (f *fakeMCP) serverSampling(c net.Conn) {
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      serverSamplingID,
		"method":  "sampling/createMessage",
		"params": map[string]any{
			"systemPrompt": "be terse",
			"maxTokens":    64,
			"messages": []map[string]any{
				{"role": "user", "content": map[string]any{"type": "text", "text": "hello"}},
			},
		},
	})
	_, _ = c.Write(append(msg, '\n'))
}

// serverElicitation emits a server-initiated elicitation/create request.
//
// serverElicitation 发出服务端主动 elicitation/create 请求。
func (f *fakeMCP) serverElicitation(c net.Conn) {
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      serverElicitationID,
		"method":  "elicitation/create",
		"params": map[string]any{
			"message":         "pick a number",
			"requestedSchema": map[string]any{"type": "object", "properties": map[string]any{"answer": map[string]any{"type": "integer"}}},
		},
	})
	_, _ = c.Write(append(msg, '\n'))
}

// notifyToolsChanged emits the tools/list_changed notification.
//
// notifyToolsChanged 发出 tools/list_changed 通知。
func (f *fakeMCP) notifyToolsChanged(c net.Conn) {
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/tools/list_changed",
		"params":  map[string]any{},
	})
	_, _ = c.Write(append(msg, '\n'))
}

// serverRequest emits a server-initiated request (sampling) the client does
// not implement; the client must answer method-not-found so the server does
// not hang.
//
// serverRequest 发出一个客户端未实现的服务端主动请求（sampling）；客户端必须
// 以 method-not-found 应答，使服务端不挂起。
func (f *fakeMCP) serverRequest(c net.Conn) {
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      9001,
		"method":  "sampling/createMessage",
		"params":  map[string]any{},
	})
	_, _ = c.Write(append(msg, '\n'))
}

func useFake(t *testing.T, f *fakeMCP) {
	t.Helper()
	useStart(t, f.start)
}

func useStart(t *testing.T, fn func(context.Context, ServerConfig) (transport, error)) {
	t.Helper()
	old := startFunc
	startFunc = fn
	t.Cleanup(func() { startFunc = old })
}

func raw(schema string) json.RawMessage { return json.RawMessage(schema) }

func TestCompilerExpandsCatalog(t *testing.T) {
	f := newFakeMCP([]remoteCallable{
		{Name: "read_file", Description: "read a file", InputSchema: raw(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
		{Name: "weird/name", Description: "sanitized", InputSchema: raw(`{"type":"object"}`)},
	})
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"name":"fs","command":"ignored"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	if len(art.Callables) != 2 {
		t.Fatalf("Tools len = %d, want 2", len(art.Callables))
	}
	if art.Callables[0].Ext.Name != "read_file" {
		t.Fatalf("Tools[0].Name = %q, want read_file", art.Callables[0].Ext.Name)
	}
	if art.Callables[0].Ext.Description != "read a file" {
		t.Fatalf("Tools[0].Description = %q", art.Callables[0].Ext.Description)
	}
	if art.Callables[0].Ext.Schema["type"] != "object" {
		t.Fatalf("Tools[0].Schema = %v, want the remote input schema", art.Callables[0].Ext.Schema)
	}
	if art.Callables[0].Ext.Source != extension.HostMCP {
		t.Fatalf("Tools[0].Source = %q, want mcp", art.Callables[0].Ext.Source)
	}
	if art.Callables[1].Ext.Name != "weird_name" {
		t.Fatalf("Tools[1].Name = %q, want weird_name (sanitized)", art.Callables[1].Ext.Name)
	}
	A := art.Callables[0].Ext.Effects
	if len(A) != 2 {
		t.Fatalf("Effects = %v, want the default exec+network", A)
	}
	// The declared effects are also the host floor: an MCP tool with an
	// empty Provided would be refused before the policy is asked.
	//
	// 声明的作用同时是宿主底线：Provided 为空的 MCP 工具会在问到策略之前被拒绝。
	if !art.Callables[0].Ext.Provided.Has(admission.EffectExec) || !art.Callables[0].Ext.Provided.Has(admission.EffectNetwork) {
		t.Fatalf("Provided = %v, want the default exec+network", art.Callables[0].Ext.Provided)
	}
}

func TestCompilerHonorsEffectOverride(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "read", InputSchema: raw(`{}`)}})
	useFake(t, f)
	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x","effects":["read"]}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	if len(art.Callables[0].Ext.Effects) != 1 || art.Callables[0].Ext.Effects[0] != admission.EffectRead {
		t.Fatalf("Effects = %v, want [read]", art.Callables[0].Ext.Effects)
	}
	if !art.Callables[0].Ext.Provided.Has(admission.EffectRead) || art.Callables[0].Ext.Provided.Has(admission.EffectExec) {
		t.Fatalf("Provided = %v, want exactly [read]", art.Callables[0].Ext.Provided)
	}
}

func TestCompilerRejectsEmptyCatalog(t *testing.T) {
	useFake(t, newFakeMCP(nil))
	if _, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`)); err == nil {
		t.Fatal("a server with no tools must fail closed")
	}
}

func TestInvokeCallsRemoteToolWithOriginalName(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "weird/name", InputSchema: raw(`{}`)}})
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	out, err := art.Callables[0].Inv.Invoke(context.Background(), nil, `{"n":3}`)
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if !strings.Contains(out, `"n":3`) {
		t.Fatalf("Invoke result = %q", out)
	}
	f.mu.Lock()
	called := append([]string(nil), f.calls...)
	f.mu.Unlock()
	if len(called) != 1 || called[0] != "weird/name" {
		t.Fatalf("remote calls = %v, want the original wire name weird/name", called)
	}
}

// TestInvokeForwardsProgress proves the Go host keeps streaming: a server
// emitting notifications/progress yields an advisory tool-output frame while
// the result is unchanged.
func TestInvokeForwardsProgress(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "echo", InputSchema: raw(`{}`)}})
	f.emitProgress = true
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	ch := channel.New()
	env := newRunContext(ch, nil, nil)
	ctx := context.Background()

	collectCtx, stop := context.WithCancel(context.Background())
	frameCh := make(chan *event.Frame, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range ch.Events(collectCtx) {
			fr, ok := ev.Payload.(*event.Frame)
			if ok && fr.Kind == event.FrameOutput && fr.Style == event.StyleToolOutput {
				frameCh <- fr
			}
		}
	}()

	out, err := art.Callables[0].Inv.Invoke(ctx, env, `{"n":1}`)
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if !strings.Contains(out, `"n":1`) {
		t.Fatalf("result = %q", out)
	}
	stop()
	<-done
	close(frameCh)

	found := false
	for fr := range frameCh {
		if strings.Contains(fr.Content, "progress") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected a forwarded progress frame")
	}
}

// TestCloseReferenceCounts proves one tool's removal does not kill the shared
// connection while siblings remain, and the last close terminates it.
func TestCloseReferenceCounts(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}, {Name: "b", InputSchema: raw(`{}`)}})
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	invA := art.Callables[0].Inv.(*toolInvoker)
	invB := art.Callables[1].Inv.(*toolInvoker)

	if err := invA.Close(); err != nil {
		t.Fatalf("close a: %v", err)
	}
	// b still works after a is closed.
	if _, err := invB.Invoke(context.Background(), nil, `{}`); err != nil {
		t.Fatalf("b must keep working after a closes: %v", err)
	}
	if err := invB.Close(); err != nil {
		t.Fatalf("close b: %v", err)
	}
	// The shared connection is now gone.
	if _, err := invB.Invoke(context.Background(), nil, `{}`); err == nil {
		t.Fatal("after the last close the connection must be terminated")
	}
}

// TestCompilerHandshakeFailure proves a server that never completes the
// handshake fails at compile time (before any tool is exposed).
func TestCompilerHandshakeFailure(t *testing.T) {
	useStart(t, deadMCP{}.start)
	if _, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`)); err == nil {
		t.Fatal("a server that never handshakes must fail at compile time")
	}
}

// deadMCP writes a malformed line and closes, so the initialize response never
// arrives.
//
// deadMCP 写一行畸形内容后关闭，使 initialize 响应永不抵达。
type deadMCP struct{}

func (deadMCP) start(context.Context, ServerConfig) (transport, error) {
	client, server := net.Pipe()
	go func() {
		_, _ = server.Write([]byte("{}\n"))
		_ = server.Close()
	}()
	return newStdioTransport(client), nil
}

// waitFor polls cond for up to ~1s; used for asynchronous read-loop effects.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition not met within 1s")
}

// TestHooksPositionForwardsEvents proves the interceptor position delivers agent
// lifecycle events to the server as namespaced notifications, and that the
// hook handler is a pure observer (no rewrite).
func TestHooksPositionForwardsEvents(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x","events":true}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	if art.Interceptors == nil {
		t.Fatal("events:true must attach the interceptor position")
	}
	out, err := art.Interceptors.OnEvent(context.Background(), nil, abi.ExtEvent{
		Type:    abi.EventToolCall,
		Payload: map[string]any{"name": "a", "args": "{}"},
	})
	if err != nil {
		t.Fatalf("OnEvent err = %v", err)
	}
	if out.Type != "" || out.Payload != nil {
		t.Fatalf("observer must not rewrite, got %+v", out)
	}
	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.events) == 1
	})
	f.mu.Lock()
	got := f.events[0]
	f.mu.Unlock()
	if got.Type != abi.EventToolCall || got.Payload["name"] != "a" {
		t.Fatalf("forwarded event = %+v", got)
	}
	// clean up both positions
	_ = art.Interceptors.(*eventHooks).Close()
	_ = art.Callables[0].Inv.(*toolInvoker).Close()
}

// TestHooksHoldsConnectionReference proves the module keeps the shared
// connection alive: closing it does not kill a sibling tool, and the last
// release terminates the process.
func TestHooksHoldsConnectionReference(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x","events":true}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	mod := art.Interceptors.(*eventHooks)
	inv := art.Callables[0].Inv.(*toolInvoker)

	if err := mod.Close(); err != nil {
		t.Fatalf("close hook handler: %v", err)
	}
	if _, err := inv.Invoke(context.Background(), nil, `{}`); err != nil {
		t.Fatalf("callable must survive hooks detach: %v", err)
	}
	if err := inv.Close(); err != nil {
		t.Fatalf("close tool: %v", err)
	}
	if _, err := inv.Invoke(context.Background(), nil, `{}`); err == nil {
		t.Fatal("the last release must terminate the connection")
	}
}

// TestServerRequestAnsweredMethodNotFound proves a server-initiated request
// the client does not implement is answered (never left hanging).
func TestServerRequestAnsweredMethodNotFound(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.requestOnList = true
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.errReplies) > 0
	})
	f.mu.Lock()
	replied := f.errReplies[0]
	f.mu.Unlock()
	if replied.Code != -32601 {
		t.Fatalf("server request answered with %+v, want -32601", replied)
	}
}

// TestServerPingAnsweredEmptyResult proves a server-initiated ping is answered
// with the empty-object result MCP requires — not refused method-not-found. A
// client that refuses ping would fail a server's liveness check.
//
// TestServerPingAnsweredEmptyResult 证明服务端主动 ping 以 MCP 要求的空对象结果
// 应答——而非以 method-not-found 拒绝。拒绝 ping 的客户端会使服务端存活检查失败。
func TestServerPingAnsweredEmptyResult(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.pingOnList = true
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.pings) > 0
	})
	f.mu.Lock()
	got := string(f.pings[0])
	f.mu.Unlock()
	if got != "{}" {
		t.Fatalf("ping result = %q, want {} (empty object)", got)
	}
}

// advertisedCapability reports whether the client declared the named
// capability in its initialize request.
//
// advertisedCapability 报告客户端是否在 initialize 请求中声明了指定能力。
func (f *fakeMCP) advertisedCapability(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.initParams) == 0 {
		return false
	}
	var p struct {
		Capabilities map[string]json.RawMessage `json:"capabilities"`
	}
	if err := json.Unmarshal(f.initParams[0], &p); err != nil {
		return false
	}
	_, ok := p.Capabilities[name]
	return ok
}

// TestRootsListServedFromWorkspace proves the opt-in roots capability: a
// server that asks roots/list receives the session's workspace root as a
// file:// URI, and the capability is advertised during initialize so a
// conforming server knows it may ask. The root comes from the run's
// workspace, the one authority on where paths may go.
//
// TestRootsListServedFromWorkspace 证明选择后的 roots 能力：请求 roots/list 的
// 服务端收到会话的工作区根作为 file:// URI，且该能力在 initialize 时被声明，使合规
// 服务端知道可以请求。根来自运行的 workspace——路径能去哪里的唯一权威。
func TestRootsListServedFromWorkspace(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.rootsOnList = true
	useFake(t, f)

	ws, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	env := newRunContext(nil, ws, nil)
	ctx := context.Background()

	art, err := Compiler(ctx, env, []byte(`{"command":"x","roots":true}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	if !f.advertisedCapability("roots") {
		t.Fatal("the roots capability must be advertised in initialize when opted in")
	}

	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.roots) > 0
	})
	f.mu.Lock()
	got := append(json.RawMessage(nil), f.roots[0]...)
	f.mu.Unlock()

	var payload struct {
		Roots []mcpRoot `json:"roots"`
	}
	if err := json.Unmarshal(got, &payload); err != nil {
		t.Fatalf("decode roots reply %s: %v", got, err)
	}
	if len(payload.Roots) != 1 {
		t.Fatalf("roots = %+v, want the workspace root only", payload.Roots)
	}
	if payload.Roots[0].Name != "workspace" {
		t.Fatalf("root name = %q, want workspace", payload.Roots[0].Name)
	}
	if !strings.HasPrefix(payload.Roots[0].URI, "file://") || !strings.HasSuffix(payload.Roots[0].URI, "/workspace") {
		t.Fatalf("workspace root URI = %q, want a file URI for %s", payload.Roots[0].URI, root)
	}
}

// TestRootsListRefusedWithoutOptIn pins fail-closed: without "roots": true the
// client neither advertises the capability nor serves roots/list — a server
// asking anyway is refused method-not-found.
//
// TestRootsListRefusedWithoutOptIn 固定 fail-closed：未设 "roots": true 时客户端
// 既不声明该能力也不服务 roots/list——强行的服务端以 method-not-found 被拒。
func TestRootsListRefusedWithoutOptIn(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.rootsOnList = true
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	if f.advertisedCapability("roots") {
		t.Fatal("roots must not be advertised without opt-in")
	}
	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.rootsErrors) > 0
	})
	f.mu.Lock()
	replied := f.rootsErrors[0]
	f.mu.Unlock()
	if replied.Code != -32601 {
		t.Fatalf("roots/list answered with %+v, want -32601", replied)
	}
}

// fakeSamplingModel answers every Generate with a fixed assistant message and
// records the messages it saw, so a test can prove the server's prompt reached
// the model intact.
//
// fakeSamplingModel 对每次 Generate 回固定助手消息，并记录所见消息，使测试能证明
// 服务端的提示原样抵达模型。
type fakeSamplingModel struct {
	mu    sync.Mutex
	reply string
	seen  []*model.Message
}

func (m *fakeSamplingModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 1, nil
}

func (m *fakeSamplingModel) Generate(_ context.Context, msgs []*model.Message, _ ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	m.mu.Lock()
	m.seen = append(m.seen, msgs...)
	m.mu.Unlock()
	return model.NewAssistantMessage(m.reply), &model.TokenUsage{TotalTokens: 3}, nil
}

func (m *fakeSamplingModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, errors.New("fakeSamplingModel: Stream not used")
}

// answerElicitation plays the human: it answers the first raised interrupt
// with the given JSON text, and returns the frame it saw so the test can check
// its audit payload.
//
// answerElicitation 扮演人类：以给定 JSON 文本应答首个登记的中断，并返回它见到
// 的帧，使测试能检查其审计载荷。
func answerElicitation(ch channel.Channel, answer string) <-chan *event.Frame {
	saw := make(chan *event.Frame, 1)
	go func() {
		for ev := range ch.Events(context.Background()) {
			fr, ok := ev.Payload.(*event.Frame)
			if ok && fr.Kind == event.FrameMark && fr.Mark == event.MarkInterrupt && fr.RequestID != "" {
				select {
				case saw <- fr:
				default:
				}
				_ = ch.Send(context.Background(), channel.Inbound{ReplyTo: fr.RequestID, Payload: event.Inbound{ReplyTo: fr.RequestID, Kind: event.InboundApproval, Content: answer}})
				return
			}
		}
	}()
	return saw
}

// TestSamplingServedByRunModel proves the opt-in sampling callback: the server
// asks for a completion and receives one from the run's model, with the
// system prompt and user message preserved, and the capability advertised.
//
// TestSamplingServedByRunModel 证明选择后的 sampling 回调：服务端请求补全，
// 由本次运行的模型应答，系统提示与用户消息原样保留，且能力已声明。
func TestSamplingServedByRunModel(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.samplingOnList = true
	useFake(t, f)

	m := &fakeSamplingModel{reply: "sampled text"}
	// A Sampler is a model-call capability; the test model answers through it.
	sampler := samplerFunc(func(ctx context.Context, _ extension.Run, msgs []*model.Message, opts ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
		return m.Generate(ctx, msgs, opts...)
	})
	env := newRunContext(nil, nil, sampler)
	ctx := context.Background()

	art, err := Compiler(ctx, env, []byte(`{"command":"x","sampling":true}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	if !f.advertisedCapability("sampling") {
		t.Fatal("the sampling capability must be advertised when opted in")
	}
	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.sampling) > 0
	})
	f.mu.Lock()
	got := append(json.RawMessage(nil), f.sampling[0]...)
	f.mu.Unlock()

	var payload struct {
		Role    string `json:"role"`
		Content struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(got, &payload); err != nil {
		t.Fatalf("decode sampling reply %s: %v", got, err)
	}
	if payload.Role != "assistant" || payload.Content.Text != "sampled text" || payload.Content.Type != "text" {
		t.Fatalf("sampling reply = %+v", payload)
	}
	if payload.Model != "test" {
		t.Fatalf("sampling model = %q, want the sampler's model name", payload.Model)
	}

	m.mu.Lock()
	seen := append([]*model.Message(nil), m.seen...)
	m.mu.Unlock()
	if len(seen) != 2 || seen[0].Role != model.RoleSystem || seen[0].Content != "be terse" || seen[1].Role != model.RoleUser || seen[1].Content != "hello" {
		t.Fatalf("model saw %+v, want system 'be terse' then user 'hello'", seen)
	}
}

// TestElicitationAsksHumanAndAcceptsJSON proves the opt-in elicitation
// callback: the server's request reaches the human as an audited interrupt on
// the run's channel, and a JSON-object answer comes back as an accept with
// that content.
//
// TestElicitationAsksHumanAndAcceptsJSON 证明选择后的 elicitation 回调：服务端
// 请求以经审计的中断抵达运行通道上的人类，JSON 对象应答作为 accept 带内容返回。
func TestElicitationAsksHumanAndAcceptsJSON(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.elicitationOnList = true
	useFake(t, f)

	ch := channel.New()
	env := newRunContext(ch, nil, nil)
	ctx := context.Background()

	saw := answerElicitation(ch, `{"answer":42}`)

	art, err := Compiler(ctx, env, []byte(`{"command":"x","elicitation":true}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	if !f.advertisedCapability("elicitation") {
		t.Fatal("the elicitation capability must be advertised when opted in")
	}

	// The interrupt the human saw is the audit record of the extension
	// driving the human.
	select {
	case fr := <-saw:
		if fr.Meta["source"] != "mcp" {
			t.Fatalf("interrupt meta = %v, want source=mcp", fr.Meta)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no elicitation interrupt reached the human")
	}

	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.elicitation) > 0
	})
	f.mu.Lock()
	got := append(json.RawMessage(nil), f.elicitation[0]...)
	f.mu.Unlock()

	var payload struct {
		Action  string         `json:"action"`
		Content map[string]any `json:"content"`
	}
	if err := json.Unmarshal(got, &payload); err != nil {
		t.Fatalf("decode elicitation reply %s: %v", got, err)
	}
	if payload.Action != "accept" {
		t.Fatalf("elicitation action = %q, want accept", payload.Action)
	}
	if payload.Content["answer"] != float64(42) {
		t.Fatalf("elicitation content = %v, want answer=42", payload.Content)
	}
}

// TestSamplingRefusedWithoutOptIn pins fail-closed for sampling: without
// "sampling": true the client neither advertises the capability nor serves the
// request — a server asking anyway is refused method-not-found.
//
// TestSamplingRefusedWithoutOptIn 固定 sampling 的 fail-closed：未设
// "sampling": true 时客户端既不声明能力也不服务请求——强行的服务端以
// method-not-found 被拒。
func TestSamplingRefusedWithoutOptIn(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.samplingOnList = true
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	if f.advertisedCapability("sampling") {
		t.Fatal("sampling must not be advertised without opt-in")
	}
	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.samplingErrors) > 0
	})
	f.mu.Lock()
	replied := f.samplingErrors[0]
	f.mu.Unlock()
	if replied.Code != -32601 {
		t.Fatalf("sampling answered with %+v, want -32601", replied)
	}
}

// TestElicitationRefusedWithoutOptIn pins fail-closed for elicitation: without
// "elicitation": true the client neither advertises the capability nor serves
// the request — a server asking anyway is refused method-not-found.
//
// TestElicitationRefusedWithoutOptIn 固定 elicitation 的 fail-closed：未设
// "elicitation": true 时客户端既不声明能力也不服务请求——强行的服务端以
// method-not-found 被拒。
func TestElicitationRefusedWithoutOptIn(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.elicitationOnList = true
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	if f.advertisedCapability("elicitation") {
		t.Fatal("elicitation must not be advertised without opt-in")
	}
	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.elicitationErrors) > 0
	})
	f.mu.Lock()
	replied := f.elicitationErrors[0]
	f.mu.Unlock()
	if replied.Code != -32601 {
		t.Fatalf("elicitation answered with %+v, want -32601", replied)
	}
}

// TestBackToBackServerRequestsDoNotDeadlock reproduces the original bug: a
// server sends two requests before reading either reply, over an unbuffered
// pipe. When the read loop wrote replies inline, its first write blocked
// against the server's second write and both sides hung. With a single writer
// goroutine the read loop only enqueues, so it can keep reading and the
// writer drains in order.
//
// TestBackToBackServerRequestsDoNotDeadlock 重现原缺陷：服务端在读取任一应答
// 前先接连发出两个请求，且经无缓冲管道。读循环内联写应答时，它的首次写会与
// 服务端的第二次写相互阻塞，双方挂死。改为单一写协程后读循环只入队，故能继续
// 读取，写协程按序排空。
func TestBackToBackServerRequestsDoNotDeadlock(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.samplingOnList = true
	f.elicitationOnList = true
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.samplingErrors) > 0 && len(f.elicitationErrors) > 0
	})
}

// TestSamplingTextShapes covers the content shapes MCP allows and the
// fail-closed on non-text content.
//
// TestSamplingTextShapes 覆盖 MCP 允许的内容形状与非文本内容的 fail-closed。
func TestSamplingTextShapes(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"bare string", `"hi"`, "hi", false},
		{"object", `{"type":"text","text":"yo"}`, "yo", false},
		{"array", `[{"type":"text","text":"a"},{"type":"text","text":"b"}]`, "ab", false},
		{"empty", ``, "", false},
		{"image", `{"type":"image","data":"x"}`, "", true},
		{"number", `42`, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := samplingText(json.RawMessage(tc.in))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("samplingText(%s) = %q, want error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("samplingText(%s) err = %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("samplingText(%s) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestSamplingMessagesRejectsUnknownRole pins fail-closed on a role gocel
// cannot represent.
//
// TestSamplingMessagesRejectsUnknownRole 固定对 gocel 无法表示的 role 的
// fail-closed。
func TestSamplingMessagesRejectsUnknownRole(t *testing.T) {
	_, err := samplingMessages(samplingRequest{Messages: []samplingMessage{{Role: "system", Content: json.RawMessage(`"x"`)}}})
	if err == nil {
		t.Fatal("an unprepended system role must be rejected, not guessed")
	}
}

// TestElicitationDeclinesNonJSONAnswer proves a human answer that is not a
// JSON object is declined rather than guessed into content.
//
// TestElicitationDeclinesNonJSONAnswer 证明不是 JSON 对象的人类应答被拒绝，
// 而非被猜成内容。
func TestElicitationDeclinesNonJSONAnswer(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.elicitationOnList = true
	useFake(t, f)

	ch := channel.New()
	env := newRunContext(ch, nil, nil)
	ctx := context.Background()
	answerElicitation(ch, "yes")

	art, err := Compiler(ctx, env, []byte(`{"command":"x","elicitation":true}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.elicitation) > 0
	})
	f.mu.Lock()
	got := append(json.RawMessage(nil), f.elicitation[0]...)
	f.mu.Unlock()
	var payload struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal(got, &payload); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if payload.Action != "decline" {
		t.Fatalf("action = %q, want decline", payload.Action)
	}
}

// TestElicitationWithoutChannelErrors proves the request fails closed (a
// JSON-RPC error, not fabricated content) when the run has no human channel.
//
// TestElicitationWithoutChannelErrors 证明运行无人类通道时请求 fail-closed
// （JSON-RPC 错误，而非编造内容）。
func TestElicitationWithoutChannelErrors(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.elicitationOnList = true
	useFake(t, f)

	env := newRunContext(nil, nil, nil)
	ctx := context.Background()

	art, err := Compiler(ctx, env, []byte(`{"command":"x","elicitation":true}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.elicitationErrors) > 0
	})
	f.mu.Lock()
	replied := f.elicitationErrors[0]
	f.mu.Unlock()
	if replied.Code != -32603 {
		t.Fatalf("elicitation without channel answered %+v, want -32603", replied)
	}
}

// TestAsyncRequestLimitBoundsConcurrency pins the bounded callback pool: a
// full semaphore refuses rather than queues, and a hand-built conn (nil
// channel) is unbounded so it cannot nil-block.
//
// TestAsyncRequestLimitBoundsConcurrency 固定有界回调池：信号量满时拒绝而非排队，
// 手工构造的 conn（nil 通道）无界，故不会因 nil 阻塞。
func TestAsyncRequestLimitBoundsConcurrency(t *testing.T) {
	c := &conn{async: make(chan struct{}, 1)}
	if !c.acquireAsync() {
		t.Fatal("first acquire must succeed")
	}
	if c.acquireAsync() {
		t.Fatal("acquire past the limit must be refused")
	}
	c.releaseAsync()
	if !c.acquireAsync() {
		t.Fatal("acquire after release must succeed")
	}
	if !(&conn{}).acquireAsync() {
		t.Fatal("a conn without the semaphore must be unbounded")
	}
}

// TestInvokeForwardsServerMessage proves the observability path: server logging
// (notifications/message, which carries no call token) is attributed to the
// run and surfaced as an advisory tool-output frame while a call is in flight.
//
// TestInvokeForwardsServerMessage 证明观测路径：服务端日志
// （notifications/message，不带调用 token）在调用进行中被归属到运行，并作为
// 建议性工具输出帧呈现。
func TestInvokeForwardsServerMessage(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "echo", InputSchema: raw(`{}`)}})
	f.emitMessage = true
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()

	ch := channel.New()
	env := newRunContext(ch, nil, nil)
	ctx := context.Background()

	collectCtx, stop := context.WithCancel(context.Background())
	frameCh := make(chan *event.Frame, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range ch.Events(collectCtx) {
			fr, ok := ev.Payload.(*event.Frame)
			if ok && fr.Kind == event.FrameOutput && fr.Style == event.StyleToolOutput {
				frameCh <- fr
			}
		}
	}()

	out, err := art.Callables[0].Inv.Invoke(ctx, env, `{"n":1}`)
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if !strings.Contains(out, `"n":1`) {
		t.Fatalf("result = %q", out)
	}
	stop()
	<-done
	close(frameCh)

	found := false
	for fr := range frameCh {
		if strings.Contains(fr.Content, "hello from server") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected the server's notifications/message as a forwarded frame")
	}
}

// TestServerMessageDuringInitializeDoesNotDeadlock pins the locking
// discipline: the read loop handles notifications/message with its own mutex,
// never the conn mutex that ensureLive holds across the initialize RPC. A
// server that logs before answering initialize must not hang the client.
//
// TestServerMessageDuringInitializeDoesNotDeadlock 固定锁纪律：读循环用自有
// 互斥量处理 notifications/message，绝不用 ensureLive 跨 initialize RPC 持有的
// conn 互斥量。在应答 initialize 前先行日志的服务端不得挂起客户端。
func TestServerMessageDuringInitializeDoesNotDeadlock(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.messageOnInit = true
	useFake(t, f)

	done := make(chan error, 1)
	go func() {
		art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
		if err == nil {
			_ = art.Callables[0].Inv.(*toolInvoker).Close()
		}
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Compiler err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("client deadlocked on a server message during initialize")
	}
}

// TestReloadEmitsUpdatedCatalog drives the catalog watcher directly: when the
// server reports tools/list_changed, Reload re-reads the catalog and publishes
// a fresh artifact whose tool set matches it. The recompiled artifact must not
// resubscribe (Reload nil) or carry the interceptor position.
//
// TestReloadEmitsUpdatedCatalog 直接驱动目录观察者：服务端报告
// tools/list_changed 时，Reload 重读目录并发布与之一致的新产物。重新编译的产物
// 必须不重新订阅（Reload 为 nil），也不携带模块位置。
func TestReloadEmitsUpdatedCatalog(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "a", InputSchema: raw(`{}`)}})
	f.listChangedOnCall = true
	f.extraTools = []remoteCallable{{Name: "b", InputSchema: raw(`{}`)}}
	useFake(t, f)

	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	if art.Reload == nil {
		t.Fatal("an MCP artifact must subscribe the catalog watcher")
	}
	if len(art.Callables) != 1 {
		t.Fatalf("initial tools = %d, want 1", len(art.Callables))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reloaded := make(chan host.Artifact, 4)
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		art.Reload(ctx, func(a host.Artifact) { reloaded <- a })
	}()

	// Calling tool a makes the server advertise b and notify list_changed.
	if _, err := art.Callables[0].Inv.Invoke(context.Background(), nil, `{}`); err != nil {
		t.Fatalf("Invoke err = %v", err)
	}

	select {
	case a := <-reloaded:
		if len(a.Callables) != 2 {
			t.Fatalf("reloaded tools = %d, want 2", len(a.Callables))
		}
		if a.Callables[1].Ext.Name != "b" {
			t.Fatalf("reloaded tool = %q, want b", a.Callables[1].Ext.Name)
		}
		if a.Reload != nil {
			t.Fatal("a recompiled artifact must not resubscribe the watcher")
		}
		if a.Interceptors != nil {
			t.Fatal("a recompiled artifact must not carry the interceptor position")
		}
		for _, ts := range a.Callables {
			abi.CloseInvoker(ts.Inv)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no reloaded catalog was published")
	}
	cancel()
	<-watcherDone
	for _, ts := range art.Callables {
		abi.CloseInvoker(ts.Inv)
	}
}

// TestServerProcessOutlivesCallerContext pins process ownership: an MCP
// server's lifetime belongs to the connection (explicit Close), never to the
// context that happened to start it. Otherwise a server installed during one
// run would die the moment that run ended.
//
// TestServerProcessOutlivesCallerContext 固定进程归属：MCP 服务的生命周期属于
// 连接（显式 Close），绝不属于恰好启动它的 context。否则一次运行中安装的服务
// 会在该运行结束的瞬间死亡。
func TestServerProcessOutlivesCallerContext(t *testing.T) {
	if _, err := os.Stat("/proc"); err != nil {
		t.Skip("procfs not available")
	}
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep not available")
	}
	ctx, cancel := context.WithCancel(context.Background())
	rw, err := startStdio(ctx, ServerConfig{Name: "x", Command: "sleep", Args: []string{"30"}})
	if err != nil {
		t.Fatalf("startStdio err = %v", err)
	}
	defer func() { _ = rw.Close() }()

	sr, ok := rw.(*stdioRW)
	if !ok {
		t.Fatalf("expected *stdioRW, got %T", rw)
	}
	pid := sr.cmd.Process.Pid

	cancel() // the caller goes away
	time.Sleep(100 * time.Millisecond)

	if !processAlive(pid) {
		t.Fatal("the server process died with the caller's context")
	}
}

// processAlive reports whether a PID is a live process rather than a reaped-
// pending zombie. A killed-but-unwaited child shows as 'Z', which a signal
// probe (kill 0) cannot distinguish from alive.
//
// processAlive 报告 PID 是活动进程而非等待回收的僵尸。被杀但未 wait 的子进程
// 显示为 'Z'，这是信号探测（kill 0）无法与存活区分的。
func processAlive(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	i := strings.LastIndexByte(string(data), ')')
	if i < 0 || i+2 >= len(data) {
		return false
	}
	return data[i+2] != 'Z'
}

// samplerFunc adapts a plain function to extension.Sampler.
type samplerFunc func(context.Context, extension.Run, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error)

func (samplerFunc) Name() string { return "test" }

func (f samplerFunc) CallModel(ctx context.Context, runCtx extension.Run, msgs []*model.Message, opts ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	return f(ctx, runCtx, msgs, opts...)
}

func TestMCPInvokeLogsThroughContext(t *testing.T) {
	f := newFakeMCP([]remoteCallable{{Name: "echo", InputSchema: raw(`{}`)}})
	useFake(t, f)
	art, err := Compiler(context.Background(), nil, []byte(`{"command":"x"}`))
	if err != nil {
		t.Fatalf("Compiler: %v", err)
	}
	defer func() { _ = art.Callables[0].Inv.(*toolInvoker).Close() }()
	var buf bytes.Buffer
	ctx := obs.ContextWithLogger(context.Background(), slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if _, err := art.Callables[0].Inv.Invoke(ctx, nil, `{}`); err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if !strings.Contains(buf.String(), "mcp tool call finished") {
		t.Fatalf("mcp diagnostics missing: %q", buf.String())
	}
}
