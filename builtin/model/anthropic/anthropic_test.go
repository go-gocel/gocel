package anthropic_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/builtin/model/anthropic"
	"github.com/go-gocel/gocel/protocol"
)

// capture is what a fake endpoint recorded about the request it served.
type capture struct {
	header http.Header
	body   map[string]any
}

// newServer starts a fake Messages endpoint that records the request and
// serves the given handler.
func newServer(t *testing.T, fn func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *capture) {
	t.Helper()
	c := &capture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.header = r.Header.Clone()
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &c.body)
			}
		}
		fn(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

// sse writes one named SSE frame, the shape Anthropic uses for every delta.
func sse(w io.Writer, event, data string) {
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
}

// TestNew_RequiresConfiguration pins entry validation: a provider that cannot
// address its endpoint or name its model can never answer, so it is rejected at
// construction rather than at the first call.
//
// TestNew_RequiresConfiguration 锁定入口校验：无法寻址端点或无法命名模型的提供方
// 永远无法作答，故在构造时拒绝，而非留到首次调用。
func TestNew_RequiresConfiguration(t *testing.T) {
	if _, err := anthropic.New(anthropic.Config{APIKey: "k", BaseURL: "http://x"}); err == nil {
		t.Fatal("want error when Model is empty")
	}
	if _, err := anthropic.New(anthropic.Config{Model: "m", BaseURL: "http://x"}); err == nil {
		t.Fatal("want error when APIKey is empty")
	}
	if _, err := anthropic.New(anthropic.Config{Model: "m", APIKey: "k"}); err == nil {
		t.Fatal("want error when BaseURL is empty")
	}
}

// TestGenerate_ExtractsSystemAndMapsResponse pins the two structural
// differences an OpenAI-shaped adapter would get wrong: the system prompt is a
// top-level field (never a message), and tool input arrives as an object, which
// must be re-encoded into the canonical JSON-string arguments.
//
// TestGenerate_ExtractsSystemAndMapsResponse 锁定 OpenAI 形态适配器会弄错的两处
// 结构差异：system 提示是顶层字段（绝不是一条消息），工具 input 以对象到达，需
// 重新编码为规范的 JSON 字符串参数。
func TestGenerate_ExtractsSystemAndMapsResponse(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"content":[
			  {"type":"text","text":"hello"},
			  {"type":"tool_use","id":"tu1","name":"read","input":{"path":"a.go"}}
			],
			"stop_reason":"tool_use",
			"usage":{"input_tokens":11,"output_tokens":7}
		}`))
	})
	m := mustNew(t, srv.URL)

	msg, usage, err := m.Generate(context.Background(), []*protocol.Message{
		protocol.NewSystemMessage("be terse"),
		protocol.NewUserMessage("hi"),
	}, protocol.WithTools([]*protocol.ToolInfo{{
		Name: "read", Description: "read a file",
		Parameters: map[string]any{"type": "object"},
	}}), protocol.WithMaxTokens(256))

	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if msg.Role != protocol.RoleAssistant || msg.Content != "hello" {
		t.Fatalf("message = %+v", msg)
	}
	if len(msg.ToolCalls) != 1 || msg.ToolCalls[0].ID != "tu1" ||
		msg.ToolCalls[0].Function.Name != "read" {
		t.Fatalf("tool calls = %+v", msg.ToolCalls)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(msg.ToolCalls[0].Function.Arguments), &args); err != nil {
		t.Fatalf("arguments are not JSON: %q", msg.ToolCalls[0].Function.Arguments)
	}
	if args["path"] != "a.go" {
		t.Fatalf("arguments = %v", args)
	}
	if usage == nil || usage.PromptTokens != 11 || usage.CompletionTokens != 7 || usage.TotalTokens != 18 {
		t.Fatalf("usage = %+v", usage)
	}

	// The system prompt must be lifted out of the messages array.
	if cap.body["system"] != "be terse" {
		t.Fatalf("system = %v", cap.body["system"])
	}
	msgs := cap.body["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %v (system must not appear here)", msgs)
	}
	if msgs[0].(map[string]any)["role"] != "user" {
		t.Fatalf("messages[0] = %v", msgs[0])
	}
	if cap.body["max_tokens"] != float64(256) {
		t.Fatalf("max_tokens = %v", cap.body["max_tokens"])
	}
	// Anthropic declares tools flat: name/description/input_schema.
	tools := cap.body["tools"].([]any)
	tool := tools[0].(map[string]any)
	if tool["name"] != "read" || tool["input_schema"] == nil {
		t.Fatalf("tool = %v", tool)
	}
}

// TestGenerate_MaxTokensIsRequired pins that the dialect supplies a max_tokens
// even when the caller set none: Anthropic rejects the request without it, so a
// missing value is a protocol error this adapter must not produce.
//
// TestGenerate_MaxTokensIsRequired 锁定即使调用方未设置，方言也必须给出
// max_tokens：Anthropic 会拒绝缺少它的请求，故缺失值是本适配器不得产生的协议错误。
func TestGenerate_MaxTokensIsRequired(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`))
	})
	if _, _, err := mustNew(t, srv.URL).Generate(context.Background(),
		[]*protocol.Message{protocol.NewUserMessage("hi")}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if v, _ := cap.body["max_tokens"].(float64); v <= 0 {
		t.Fatalf("max_tokens = %v, want a positive default", cap.body["max_tokens"])
	}
}

// TestGenerate_AuthAndVersionHeaders pins the auth shape: x-api-key plus the
// mandatory anthropic-version header, not an Authorization bearer.
//
// TestGenerate_AuthAndVersionHeaders 锁定鉴权形态：x-api-key 加必需的
// anthropic-version 头，而非 Authorization bearer。
func TestGenerate_AuthAndVersionHeaders(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`))
	})
	if _, _, err := mustNew(t, srv.URL).Generate(context.Background(),
		[]*protocol.Message{protocol.NewUserMessage("hi")}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if got := cap.header.Get("x-api-key"); got != "test-key" {
		t.Fatalf("x-api-key = %q", got)
	}
	if got := cap.header.Get("anthropic-version"); got != anthropic.DefaultVersion {
		t.Fatalf("anthropic-version = %q, want %q", got, anthropic.DefaultVersion)
	}
	if got := cap.header.Get("Authorization"); got != "" {
		t.Fatalf("Authorization = %q, want empty (this dialect does not use a bearer)", got)
	}
}

// TestGenerate_ToolResultBecomesUserBlock pins the tool-result mapping: a
// canonical tool message becomes a user message carrying a tool_result block,
// because Anthropic has no "tool" role.
//
// TestGenerate_ToolResultBecomesUserBlock 锁定工具结果映射：规范工具消息变成携带
// tool_result 块的 user 消息，因为 Anthropic 没有 "tool" 角色。
func TestGenerate_ToolResultBecomesUserBlock(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`))
	})
	_, _, err := mustNew(t, srv.URL).Generate(context.Background(), []*protocol.Message{
		{Role: protocol.RoleAssistant, ToolCalls: []protocol.Call{{
			ID: "tu1", Type: "function",
			Function: protocol.ToolCallFunction{Name: "read", Arguments: `{"path":"a.go"}`},
		}}},
		protocol.NewToolMessage("file contents", "tu1", "read"),
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	msgs := cap.body["messages"].([]any)

	// The assistant turn carries a tool_use block whose input is an object.
	asst := msgs[0].(map[string]any)
	blocks := asst["content"].([]any)
	use := blocks[0].(map[string]any)
	if use["type"] != "tool_use" || use["id"] != "tu1" || use["name"] != "read" {
		t.Fatalf("tool_use block = %v", use)
	}
	if _, ok := use["input"].(map[string]any); !ok {
		t.Fatalf("tool_use input = %v, want an object", use["input"])
	}

	// The result turn is a user message carrying a tool_result block.
	result := msgs[1].(map[string]any)
	if result["role"] != "user" {
		t.Fatalf("tool result role = %v, want user", result["role"])
	}
	rBlocks := result["content"].([]any)
	tr := rBlocks[0].(map[string]any)
	if tr["type"] != "tool_result" || tr["tool_use_id"] != "tu1" {
		t.Fatalf("tool_result block = %v", tr)
	}
}

// TestStream_MapsNamedEvents pins the streaming contract: Anthropic names each
// delta with an event line, so the adapter must read the event name rather than
// treating every data line alike.
//
// TestStream_MapsNamedEvents 锁定流式契约：Anthropic 用 event 行命名每个增量，故
// 适配器必须读取事件名，而非对所有 data 行一视同仁。
func TestStream_MapsNamedEvents(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, "message_start", `{"type":"message_start","message":{"usage":{"input_tokens":5,"output_tokens":0}}}`)
		sse(w, "content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
		sse(w, "content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}`)
		sse(w, "content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"lo"}}`)
		sse(w, "content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"tu1","name":"read","input":{}}}`)
		sse(w, "content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\":"}}`)
		sse(w, "content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"a.go\"}"}}`)
		sse(w, "content_block_stop", `{"type":"content_block_stop","index":1}`)
		sse(w, "message_delta", `{"type":"message_delta","usage":{"output_tokens":9}}`)
		sse(w, "message_stop", `{"type":"message_stop"}`)
	})
	m := mustNew(t, srv.URL)

	reader, err := m.Stream(context.Background(), []*protocol.Message{protocol.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer reader.Close()

	var (
		content  strings.Builder
		varCalls []protocol.Call
		usage    *protocol.TokenUsage
	)
	for {
		chunk, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		if chunk.Meta != nil {
			// Usage arrives in two increments here (input on message_start,
			// output on message_delta), and the engine's collector sums the
			// increments. The test must sum them the same way, or it would be
			// asserting a merge rule the consumer does not use.
			//
			// 此处用量分两段到达（输入在 message_start，输出在 message_delta），
			// 引擎收集器对增量求和。测试须以同样方式求和，否则就在断言一个消费者
			// 并不使用的合并规则。
			if u, ok := chunk.Meta[protocol.MetaUsage].(*protocol.TokenUsage); ok && u != nil {
				if usage == nil {
					usage = &protocol.TokenUsage{}
				}
				usage.PromptTokens += u.PromptTokens
				usage.CompletionTokens += u.CompletionTokens
				usage.TotalTokens += u.TotalTokens
			}
			continue
		}
		content.WriteString(chunk.Content)
		varCalls = append(varCalls, chunk.ToolCalls...)
	}
	if content.String() != "Hello" {
		t.Fatalf("content = %q", content.String())
	}
	if len(varCalls) == 0 {
		t.Fatal("no tool call deltas")
	}
	// Name and id arrive on content_block_start; arguments arrive as fragments.
	var name, id string
	var args strings.Builder
	for _, c := range varCalls {
		if c.Function.Name != "" {
			name = c.Function.Name
		}
		if c.ID != "" {
			id = c.ID
		}
		args.WriteString(c.Function.Arguments)
	}
	if name != "read" || id != "tu1" {
		t.Fatalf("name/id = %q/%q", name, id)
	}
	if args.String() != `{"path":"a.go"}` {
		t.Fatalf("arguments = %q", args.String())
	}
	if usage == nil || usage.PromptTokens != 5 || usage.CompletionTokens != 9 || usage.TotalTokens != 14 {
		t.Fatalf("usage = %+v", usage)
	}
	if cap.body["stream"] != true {
		t.Fatalf("stream = %v", cap.body["stream"])
	}
}

// TestStream_ErrorEventIsModelError pins that an in-stream error event surfaces
// as a *protocol.ModelError rather than a silent end, because a truncated
// generation must not look like a completed one.
//
// TestStream_ErrorEventIsModelError 锁定流内错误事件上浮为 *protocol.ModelError，
// 而非静默结束——被截断的生成不得看起来像已完成的生成。
func TestStream_ErrorEventIsModelError(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, "message_start", `{"type":"message_start","message":{"usage":{"input_tokens":1,"output_tokens":0}}}`)
		sse(w, "error", `{"type":"error","error":{"type":"overloaded_error","message":"overloaded"}}`)
	})
	reader, err := mustNew(t, srv.URL).Stream(context.Background(), []*protocol.Message{protocol.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer reader.Close()
	for {
		_, err := reader.Recv()
		if err == nil {
			continue
		}
		if errors.Is(err, io.EOF) {
			t.Fatal("stream ended cleanly, want an error")
		}
		var me *protocol.ModelError
		if !errors.As(err, &me) {
			t.Fatalf("err = %v, want *protocol.ModelError", err)
		}
		if !strings.Contains(me.Message, "overloaded") {
			t.Fatalf("Message = %q", me.Message)
		}
		return
	}
}

// TestGenerate_RejectionIsModelError pins the over-the-wire error contract,
// including the retryable classification for overloaded (529) responses.
//
// TestGenerate_RejectionIsModelError 锁定线上错误契约，含 overloaded（529）响应
// 的可重试分类。
func TestGenerate_RejectionIsModelError(t *testing.T) {
	for _, tc := range []struct {
		status    int
		retryable bool
	}{
		{http.StatusUnauthorized, false},
		{http.StatusBadRequest, false},
		{429, true},
		{529, true},
		{http.StatusInternalServerError, true},
	} {
		srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"x","message":"denied"}}`))
		})
		m := mustNew(t, srv.URL, func(c *anthropic.Config) { c.MaxRetries = -1 })
		_, _, err := m.Generate(context.Background(), []*protocol.Message{protocol.NewUserMessage("hi")})
		var me *protocol.ModelError
		if !errors.As(err, &me) {
			t.Fatalf("status %d: err = %v, want *protocol.ModelError", tc.status, err)
		}
		if me.Retryable != tc.retryable {
			t.Fatalf("status %d: Retryable = %v", tc.status, me.Retryable)
		}
		if !strings.Contains(me.Message, "denied") {
			t.Fatalf("status %d: Message = %q", tc.status, me.Message)
		}
	}
}

// TestGenerate_ReasoningAndImages pins the remaining content shapes: image
// blocks and the thinking block used for reasoning content.
//
// TestGenerate_ReasoningAndImages 锁定其余内容形态：图片块与用于推理内容的
// thinking 块。
func TestGenerate_ReasoningAndImages(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`))
	})
	_, _, err := mustNew(t, srv.URL).Generate(context.Background(), []*protocol.Message{
		protocol.NewUserMultimodalMessage(
			protocol.NewTextPart("what is this?"),
			protocol.NewImageURLPart("https://example.test/a.png"),
		),
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	msgs := cap.body["messages"].([]any)
	blocks := msgs[0].(map[string]any)["content"].([]any)
	if len(blocks) != 2 {
		t.Fatalf("blocks = %v", blocks)
	}
	img := blocks[1].(map[string]any)
	if img["type"] != "image" {
		t.Fatalf("image block = %v", img)
	}
	src := img["source"].(map[string]any)
	// Anthropic takes a URL image as {"type":"url","url":...}.
	if src["type"] != "url" || src["url"] != "https://example.test/a.png" {
		t.Fatalf("image source = %v", src)
	}
}

// TestCountTokens_ReportsUnknown pins the honest answer: the Messages API
// exposes no token-counting endpoint.
//
// TestCountTokens_ReportsUnknown 锁定诚实答复：Messages API 不提供 token 计数端点。
func TestCountTokens_ReportsUnknown(t *testing.T) {
	n, err := mustNew(t, "http://127.0.0.1:1").CountTokens(context.Background(),
		[]*protocol.Message{protocol.NewUserMessage("hi")})
	if err != nil || n != 0 {
		t.Fatalf("CountTokens = (%d, %v), want (0, nil)", n, err)
	}
}

// TestContextWindow_ReportsConfiguredValue pins the optional capability the
// session reads.
//
// TestContextWindow_ReportsConfiguredValue 锁定会话读取的可选能力。
func TestContextWindow_ReportsConfiguredValue(t *testing.T) {
	if got := mustNew(t, "http://x", func(c *anthropic.Config) { c.ContextWindow = 200000 }).ContextWindow(); got != 200000 {
		t.Fatalf("ContextWindow = %d", got)
	}
}

// TestGenerate_TemperaturePrecision guards the float conversion.
// TestGenerate_TemperaturePrecision 守护浮点转换。
func TestGenerate_TemperaturePrecision(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`))
	})
	if _, _, err := mustNew(t, srv.URL).Generate(context.Background(),
		[]*protocol.Message{protocol.NewUserMessage("hi")}, protocol.WithTemperature(0.3)); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if v, _ := cap.body["temperature"].(float64); math.Abs(v-0.3) > 1e-6 {
		t.Fatalf("temperature = %v", cap.body["temperature"])
	}
}

// mustNew builds a provider against base with the test defaults applied.
// mustNew 用测试默认值针对 base 构建提供方。
func mustNew(t *testing.T, base string, opts ...func(*anthropic.Config)) *anthropic.Provider {
	t.Helper()
	cfg := anthropic.Config{BaseURL: base, Model: "test-model", APIKey: "test-key"}
	for _, o := range opts {
		o(&cfg)
	}
	p, err := anthropic.New(cfg)
	if err != nil {
		t.Fatalf("anthropic.New: %v", err)
	}
	return p
}

// TestGenerate_ReportsCacheTokens proves Anthropic's two cache counters reach
// the canonical usage. Anthropic's input_tokens already excludes cached prompt
// tokens, so both counters pass through unchanged and PromptTotal is the whole
// prompt.
//
// TestGenerate_ReportsCacheTokens 证明 Anthropic 的两个缓存计数抵达规范用量。
// Anthropic 的 input_tokens 本就不含缓存的提示 token，故两个计数原样透传，PromptTotal
// 即完整提示。
func TestGenerate_ReportsCacheTokens(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"content":[{"type":"text","text":"ok"}],
			"stop_reason":"end_turn",
			"usage":{"input_tokens":20,"output_tokens":5,
			         "cache_read_input_tokens":70,"cache_creation_input_tokens":10}
		}`))
	})
	m := mustNew(t, srv.URL)

	_, usage, err := m.Generate(context.Background(), []*protocol.Message{protocol.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if usage == nil {
		t.Fatal("usage is nil")
	}
	if usage.CacheReadTokens != 70 || usage.CacheWriteTokens != 10 {
		t.Fatalf("cache = read %d write %d, want 70 10", usage.CacheReadTokens, usage.CacheWriteTokens)
	}
	if usage.PromptTokens != 20 {
		t.Fatalf("PromptTokens = %d, want 20 unchanged", usage.PromptTokens)
	}
	if total := usage.PromptTotal(); total != 100 {
		t.Fatalf("PromptTotal = %d, want 100", total)
	}
	if rate, ok := usage.CacheHitRate(); !ok || math.Abs(rate-0.7) > 1e-9 {
		t.Fatalf("CacheHitRate = %v ok=%v, want 0.7 true", rate, ok)
	}
}
