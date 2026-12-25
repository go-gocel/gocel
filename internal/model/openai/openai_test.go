package openai_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/model"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/internal/model/openai"
)

// capture is what a fake endpoint recorded about the request it served.
type capture struct {
	header http.Header
	query  string
	body   map[string]any
}

// newServer starts a fake chat-completions endpoint that records the request
// and serves the given handler.
func newServer(t *testing.T, fn func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *capture) {
	t.Helper()
	c := &capture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.header = r.Header.Clone()
		c.query = r.URL.RawQuery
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

// sse writes one SSE data frame.
func sse(w io.Writer, data string) {
	fmt.Fprintf(w, "data: %s\n\n", data)
}

// TestNew_RequiresModel pins entry validation: a provider with no model name
// can never answer, so it is rejected at construction rather than at the first
// call.
//
// TestNew_RequiresModel 锁定入口校验：没有模型名的提供方永远无法作答，故在构造
// 时拒绝，而非留到首次调用。
func TestNew_RequiresModel(t *testing.T) {
	if _, err := openai.New(openai.Config{APIKey: "k", BaseURL: "http://x"}); err == nil {
		t.Fatal("want error when Model is empty")
	}
	if _, err := openai.New(openai.Config{Model: "m", BaseURL: "http://x"}); err == nil {
		t.Fatal("want error when APIKey is empty and no auth header is set")
	}
	if _, err := openai.New(openai.Config{Model: "m"}); err == nil {
		t.Fatal("want error when BaseURL is empty")
	}
}

// TestNew_AllowsCustomAuthHeader pins the escape hatch: an unauthenticated
// gateway or a deployment with its own auth header is legal when the caller
// supplies it explicitly.
//
// TestNew_AllowsCustomAuthHeader 锁定逃生口：无鉴权网关或自带鉴权头的部署在调用方
// 显式给出时是合法的。
func TestNew_AllowsCustomAuthHeader(t *testing.T) {
	_, err := openai.New(openai.Config{
		Model:   "m",
		BaseURL: "http://x",
		Headers: map[string]string{"api-key": "azure-style"},
	})
	if err != nil {
		t.Fatalf("New with custom auth header: %v", err)
	}
}

// TestGenerate_MapsRequestAndResponse pins the request/response mapping an
// agent's turn depends on: messages, tools, generation options out; content,
// tool calls and usage in.
//
// TestGenerate_MapsRequestAndResponse 锁定 agent 轮次依赖的请求/响应映射：消息、
// 工具、生成参数出去；内容、工具调用与用量回来。
func TestGenerate_MapsRequestAndResponse(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices":[{"message":{"role":"assistant","content":"hello",
			  "tool_calls":[{"id":"c1","type":"function",
			    "function":{"name":"read","arguments":"{\"path\":\"a.go\"}"}}]}}],
			"usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18}
		}`))
	})
	m := mustNew(t, srv.URL)

	msg, usage, err := m.Generate(context.Background(), []*model.Message{
		model.NewSystemMessage("sys"),
		model.NewUserMessage("hi"),
	}, model.WithTools([]*model.ToolInfo{{
		Name: "read", Description: "read a file",
		Parameters: map[string]any{"type": "object"},
	}}), model.WithTemperature(0.3), model.WithMaxTokens(64))

	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if msg.Role != model.RoleAssistant || msg.Content != "hello" {
		t.Fatalf("message = %+v", msg)
	}
	if len(msg.ToolCalls) != 1 || msg.ToolCalls[0].ID != "c1" ||
		msg.ToolCalls[0].Function.Name != "read" ||
		msg.ToolCalls[0].Function.Arguments != `{"path":"a.go"}` {
		t.Fatalf("tool calls = %+v", msg.ToolCalls)
	}
	if usage == nil || usage.PromptTokens != 11 || usage.CompletionTokens != 7 || usage.TotalTokens != 18 {
		t.Fatalf("usage = %+v", usage)
	}

	// The wire body must carry what the turn asked for.
	if cap.body["model"] != "test-model" {
		t.Fatalf("model = %v", cap.body["model"])
	}
	if cap.body["max_tokens"] != float64(64) {
		t.Fatalf("max_tokens = %v", cap.body["max_tokens"])
	}
	if temp, _ := cap.body["temperature"].(float64); math.Abs(temp-0.3) > 1e-6 {
		t.Fatalf("temperature = %v", cap.body["temperature"])
	}
	tools, _ := cap.body["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %v", cap.body["tools"])
	}
	tool := tools[0].(map[string]any)
	fn := tool["function"].(map[string]any)
	if tool["type"] != "function" || fn["name"] != "read" || fn["description"] != "read a file" {
		t.Fatalf("tool = %v", tool)
	}
	msgs := cap.body["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages = %v", msgs)
	}
	first := msgs[0].(map[string]any)
	if first["role"] != "system" || first["content"] != "sys" {
		t.Fatalf("system message = %v", first)
	}
}

// TestGenerate_AuthAndHeaders pins the configuration surface that is not part
// of the three required values: organization/project headers, an overridden
// path (Azure deployments) and query parameters (api-version).
//
// TestGenerate_AuthAndHeaders 锁定三个必备值之外的配置面：组织/项目头、被覆盖的
// 路径（Azure 部署）与查询参数（api-version）。
func TestGenerate_AuthAndHeaders(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	})
	m := mustNew(t, srv.URL, func(c *openai.Config) {
		c.Path = "/openai/deployments/d/chat/completions"
		c.Query = map[string]string{"api-version": "2024-06-01"}
		c.OrgID = "org-42"
		c.ProjectID = "proj-7"
		c.Headers = map[string]string{"X-Proxy": "yes"}
	})
	if _, _, err := m.Generate(context.Background(), []*model.Message{model.NewUserMessage("hi")}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if got := cap.header.Get("Authorization"); got != "Bearer test-key" {
		t.Fatalf("Authorization = %q", got)
	}
	if got := cap.header.Get("OpenAI-Organization"); got != "org-42" {
		t.Fatalf("OpenAI-Organization = %q", got)
	}
	if got := cap.header.Get("OpenAI-Project"); got != "proj-7" {
		t.Fatalf("OpenAI-Project = %q", got)
	}
	if got := cap.header.Get("X-Proxy"); got != "yes" {
		t.Fatalf("X-Proxy = %q", got)
	}
	if cap.query != "api-version=2024-06-01" {
		t.Fatalf("query = %q", cap.query)
	}
}

// TestGenerate_RejectionIsModelError pins the error contract an agent's retry
// layer reads: a rejected call is a *model.ModelError, retryable only for
// transient statuses.
//
// TestGenerate_RejectionIsModelError 锁定 agent 重试层读取的错误契约：被拒调用是
// *model.ModelError，仅瞬时状态可重试。
func TestGenerate_RejectionIsModelError(t *testing.T) {
	for _, tc := range []struct {
		status    int
		retryable bool
	}{
		{http.StatusUnauthorized, false},
		{http.StatusBadRequest, false},
		{http.StatusTooManyRequests, true},
		{http.StatusBadGateway, true},
	} {
		srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"error":{"message":"denied","type":"invalid_request_error"}}`))
		})
		m := mustNew(t, srv.URL, func(c *openai.Config) { c.MaxRetries = -1 })
		_, _, err := m.Generate(context.Background(), []*model.Message{model.NewUserMessage("hi")})

		var me *model.ModelError
		if !errors.As(err, &me) {
			t.Fatalf("status %d: err = %v, want *model.ModelError", tc.status, err)
		}
		if me.Retryable != tc.retryable {
			t.Fatalf("status %d: Retryable = %v", tc.status, me.Retryable)
		}
		if !strings.Contains(me.Message, "denied") {
			t.Fatalf("status %d: Message = %q", tc.status, me.Message)
		}
	}
}

// TestStream_EmitsDeltasAndUsage pins the streaming contract
// internal/engine.collectStream consumes: content deltas, tool-call deltas
// merged by index, and the trailing usage chunk on Meta[MetaUsage].
//
// TestStream_EmitsDeltasAndUsage 锁定 internal/engine.collectStream 消费的流式
// 契约：内容增量、按索引合并的工具调用增量，以及尾部分片上
// Meta[MetaUsage] 的用量。
func TestStream_EmitsDeltasAndUsage(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, `{"choices":[{"delta":{"role":"assistant","content":"Hel"}}]}`)
		sse(w, `{"choices":[{"delta":{"content":"lo"}}]}`)
		sse(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"read","arguments":"{\"pa"}}]}}]}`)
		sse(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"th\":\"a.go\"}"}}]}}]}`)
		sse(w, `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`)
		sse(w, `{"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":9,"total_tokens":14}}`)
		sse(w, `[DONE]`)
	})
	m := mustNew(t, srv.URL)

	reader, err := m.Stream(context.Background(), []*model.Message{model.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer reader.Close()

	var (
		content  strings.Builder
		calls    []model.Call
		gotUsage *model.TokenUsage
	)
	for {
		chunk, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		content.WriteString(chunk.Content)
		calls = append(calls, chunk.ToolCalls...)
		if chunk.Meta != nil {
			if u, ok := chunk.Meta[model.MetaUsage].(*model.TokenUsage); ok {
				gotUsage = u
			}
		}
	}
	if content.String() != "Hello" {
		t.Fatalf("content = %q", content.String())
	}
	if len(calls) != 2 {
		t.Fatalf("tool call deltas = %d, want 2: %+v", len(calls), calls)
	}
	for i, c := range calls {
		if c.Index == nil || *c.Index != 0 {
			t.Fatalf("delta %d: Index = %v, want 0", i, c.Index)
		}
	}
	if calls[1].Function.Arguments != `th":"a.go"}` {
		t.Fatalf("delta 1 arguments = %q", calls[1].Function.Arguments)
	}
	if gotUsage == nil || gotUsage.PromptTokens != 5 || gotUsage.CompletionTokens != 9 || gotUsage.TotalTokens != 14 {
		t.Fatalf("usage = %+v", gotUsage)
	}
	// stream_options.include_usage is what makes the usage chunk arrive.
	opts, _ := cap.body["stream_options"].(map[string]any)
	if opts == nil || opts["include_usage"] != true {
		t.Fatalf("stream_options = %v, want include_usage=true", cap.body["stream_options"])
	}
	if cap.body["stream"] != true {
		t.Fatalf("stream = %v", cap.body["stream"])
	}
}

// TestStream_DoneEndsIteration pins that [DONE] ends the stream with io.EOF
// rather than a decode error on the sentinel.
//
// TestStream_DoneEndsIteration 锁定 [DONE] 以 io.EOF 结束流，而非在哨兵上产生
// 解码错误。
func TestStream_DoneEndsIteration(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, `{"choices":[{"delta":{"content":"x"}}]}`)
		sse(w, `[DONE]`)
	})
	reader, err := mustNew(t, srv.URL).Stream(context.Background(), []*model.Message{model.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer reader.Close()
	for {
		_, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
	}
}

// TestStream_RejectionIsModelError pins that a rejected stream request fails
// at Stream() — before any chunk — with the same contract as Generate.
//
// TestStream_RejectionIsModelError 锁定被拒的流式请求在 Stream() 处（任何分片之前）
// 失败，并与 Generate 使用同一契约。
func TestStream_RejectionIsModelError(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"model_not_found"}}`))
	})
	_, err := mustNew(t, srv.URL).Stream(context.Background(), []*model.Message{model.NewUserMessage("hi")})
	var me *model.ModelError
	if !errors.As(err, &me) {
		t.Fatalf("err = %v, want *model.ModelError", err)
	}
	if me.Retryable {
		t.Fatal("404 must not be retryable")
	}
	if !strings.Contains(me.Message, "model_not_found") {
		t.Fatalf("Message = %q", me.Message)
	}
}

// TestCountTokens_ReportsUnknown pins the honest answer: OpenAI exposes no
// token-counting endpoint, so the count is reported as unknown (0) rather than
// fabricated.
//
// TestCountTokens_ReportsUnknown 锁定诚实答复：OpenAI 没有公开的 token 计数端点，
// 故计数报告为未知（0）而非编造。
func TestCountTokens_ReportsUnknown(t *testing.T) {
	n, err := mustNew(t, "http://127.0.0.1:1").CountTokens(context.Background(),
		[]*model.Message{model.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("CountTokens: %v", err)
	}
	if n != 0 {
		t.Fatalf("CountTokens = %d, want 0 (unknown)", n)
	}
}

// TestContextWindow_ReportsConfiguredValue pins the optional capability the
// session uses to derive a compaction budget: the window is whatever the
// caller configured for this deployment, and 0 when unknown.
//
// TestContextWindow_ReportsConfiguredValue 锁定会话用于推导压缩预算的可选能力：
// 窗口即调用方为此部署配置的值，未知时为 0。
func TestContextWindow_ReportsConfiguredValue(t *testing.T) {
	if got := mustNew(t, "http://x", func(c *openai.Config) { c.ContextWindow = 128000 }).ContextWindow(); got != 128000 {
		t.Fatalf("ContextWindow = %d, want 128000", got)
	}
	if got := mustNew(t, "http://x").ContextWindow(); got != 0 {
		t.Fatalf("unconfigured ContextWindow = %d, want 0", got)
	}
}

// TestGenerate_MultimodalAndReasoning pins the two message shapes an agent
// transcript can carry: content parts (images) and reasoning content
// (assistant prefix), plus tool-result messages with their call id.
//
// TestGenerate_MultimodalAndReasoning 锁定 agent 轨迹可携带的两种消息形态：内容
// 片段（图片）与推理内容（assistant 前缀），以及带调用 id 的工具结果消息。
func TestGenerate_MultimodalAndReasoning(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	})
	m := mustNew(t, srv.URL)
	_, _, err := m.Generate(context.Background(), []*model.Message{
		model.NewUserMultimodalMessage(
			model.NewTextPart("what is this?"),
			model.NewImageURLPart("https://example.test/a.png"),
		),
		{Role: model.RoleAssistant, Content: "a file", ReasoningContent: "thinking"},
		model.NewToolMessage("file contents", "c1", "read"),
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	msgs := cap.body["messages"].([]any)

	parts, ok := msgs[0].(map[string]any)["content"].([]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("multimodal content = %v", msgs[0])
	}
	img := parts[1].(map[string]any)
	if img["type"] != "image_url" {
		t.Fatalf("image part = %v", img)
	}
	iu := img["image_url"].(map[string]any)
	if iu["url"] != "https://example.test/a.png" {
		t.Fatalf("image url = %v", iu)
	}

	assistant := msgs[1].(map[string]any)
	if assistant["reasoning_content"] != "thinking" {
		t.Fatalf("reasoning_content = %v", assistant["reasoning_content"])
	}

	toolMsg := msgs[2].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "c1" || toolMsg["content"] != "file contents" {
		t.Fatalf("tool message = %v", toolMsg)
	}
}

// mustNew builds a provider against base with the test defaults applied.
// mustNew 用测试默认值针对 base 构建提供方。
func mustNew(t *testing.T, base string, opts ...func(*openai.Config)) *openai.Provider {
	t.Helper()
	cfg := openai.Config{
		BaseURL: base,
		Model:   "test-model",
		APIKey:  "test-key",
	}
	for _, o := range opts {
		o(&cfg)
	}
	p, err := openai.New(cfg)
	if err != nil {
		t.Fatalf("openai.New: %v", err)
	}
	return p
}

// TestStream_ReportsCachedPromptTokens proves the cached part of the prompt is
// reported separately and subtracted from prompt_tokens, because OpenAI counts
// it inside prompt_tokens. Leaving it in place would double-count it in
// PromptTotal and understate the hit rate.
//
// TestStream_ReportsCachedPromptTokens 证明提示中的缓存部分被单独上报并从
// prompt_tokens 中减去，因为 OpenAI 把它计在 prompt_tokens 之内。若原样保留，会在
// PromptTotal 中重复计入并压低命中率。
func TestStream_ReportsCachedPromptTokens(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, `{"choices":[{"delta":{"role":"assistant","content":"ok"}}]}`)
		sse(w, `{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":10,"total_tokens":110,"prompt_tokens_details":{"cached_tokens":80}}}`)
		sse(w, `[DONE]`)
	})
	m := mustNew(t, srv.URL)

	reader, err := m.Stream(context.Background(), []*model.Message{model.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer reader.Close()

	got := drainUsage(t, reader)
	if got.CacheReadTokens != 80 {
		t.Fatalf("CacheReadTokens = %d, want 80", got.CacheReadTokens)
	}
	if got.PromptTokens != 20 {
		t.Fatalf("PromptTokens = %d, want 20 (100 reported minus 80 cached)", got.PromptTokens)
	}
	if total := got.PromptTotal(); total != 100 {
		t.Fatalf("PromptTotal = %d, want 100", total)
	}
	rate, ok := got.CacheHitRate()
	if !ok || math.Abs(rate-0.8) > 1e-9 {
		t.Fatalf("CacheHitRate = %v ok=%v, want 0.8 true", rate, ok)
	}
}

// drainUsage reads a stream to EOF and returns the usage it reported.
//
// drainUsage 读流至 EOF 并返回其上报的用量。
func drainUsage(t *testing.T, reader model.StreamReader) *model.TokenUsage {
	t.Helper()
	var got *model.TokenUsage
	for {
		chunk, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		if chunk.Meta == nil {
			continue
		}
		if u, ok := chunk.Meta[model.MetaUsage].(*model.TokenUsage); ok {
			got = u
		}
	}
	if got == nil {
		t.Fatal("stream reported no usage")
	}
	return got
}

// TestStream_ErrorFrameIsModelError pins issue #3: an OpenAI-compatible gateway
// can return HTTP 200 and carry the real upstream failure in an SSE error frame.
// The decoder must surface that frame as a retryable *model.ModelError with the
// provider's original message instead of ending the stream cleanly and letting
// the loop report an empty response.
//
// TestStream_ErrorFrameIsModelError 锁定 issue #3：兼容网关可以返回 HTTP 200，
// 却把真实上游故障放在 SSE error 帧里。解码器必须把它上浮为可重试的
// *model.ModelError 并保留提供方原始消息，而非正常结束流、让循环误报空响应。
func TestStream_ErrorFrameIsModelError(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, ": keepalive\n\n")
		sse(w, `{"choices":[{"delta":{"content":"","role":"assistant"},"finish_reason":null,"index":0}]}`)
		sse(w, `{"error":{"message":"书生端砚: HTTP 503\nmagpie: refused with no details","type":"api_error"}}`)
	})
	reader, err := mustNew(t, srv.URL).Stream(context.Background(), []*model.Message{model.NewUserMessage("hi")})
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
			t.Fatal("stream ended cleanly, want the in-stream error")
		}
		var me *model.ModelError
		if !errors.As(err, &me) {
			t.Fatalf("err = %v, want *model.ModelError", err)
		}
		if me.Code != model.CodeModelError || me.Model != "test-model" {
			t.Fatalf("ModelError = %+v", me)
		}
		if !strings.Contains(me.Message, "HTTP 503") || !strings.Contains(me.Message, "书生端砚") {
			t.Fatalf("Message lost provider detail: %q", me.Message)
		}
		if !me.Retryable {
			t.Fatal("HTTP 503 in-stream error must be retryable")
		}
		return
	}
}

// TestStream_ErrorFrameAfterContentSurfacesError pins that a partial stream
// followed by an error frame fails rather than looking like a complete answer.
//
// TestStream_ErrorFrameAfterContentSurfacesError 锁定：已有部分内容后出现错误帧
// 仍必须失败，不能看起来像完整答案。
func TestStream_ErrorFrameAfterContentSurfacesError(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, `{"choices":[{"delta":{"content":"partial"}}]}`)
		sse(w, `{"error":{"message":"upstream failed HTTP 502","type":"api_error"}}`)
	})
	reader, err := mustNew(t, srv.URL).Stream(context.Background(), []*model.Message{model.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer reader.Close()
	first, err := reader.Recv()
	if err != nil {
		t.Fatalf("first Recv: %v", err)
	}
	if first == nil || first.Content != "partial" {
		t.Fatalf("first chunk = %+v, want partial content", first)
	}
	_, err = reader.Recv()
	var me *model.ModelError
	if !errors.As(err, &me) {
		t.Fatalf("second Recv = %v, want *model.ModelError", err)
	}
	if !me.Retryable || !strings.Contains(me.Message, "HTTP 502") {
		t.Fatalf("ModelError = %+v", me)
	}
}

// TestStream_ErrorFrameNonRetryable pins that explicit 4xx statuses stay
// non-retryable even when a gateway labels the frame with api_error.
//
// TestStream_ErrorFrameNonRetryable 锁定：即使网关把帧标为 api_error，显式 4xx
// 状态仍不可重试。
func TestStream_ErrorFrameNonRetryable(t *testing.T) {
	for _, frame := range []string{
		`{"error":{"message":"bad request HTTP 400","type":"invalid_request_error"}}`,
		`{"error":{"message":"denied","type":"api_error","code":401}}`,
	} {
		srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			sse(w, frame)
		})
		reader, err := mustNew(t, srv.URL).Stream(context.Background(), []*model.Message{model.NewUserMessage("hi")})
		if err != nil {
			t.Fatalf("Stream: %v", err)
		}
		_, err = reader.Recv()
		_ = reader.Close()
		var me *model.ModelError
		if !errors.As(err, &me) {
			t.Fatalf("Recv = %v, want *model.ModelError", err)
		}
		if me.Retryable {
			t.Fatalf("frame %s classified retryable, want non-retryable (%+v)", frame, me)
		}
	}
}

// TestGenerate_HTTP200ErrorEnvelopeIsModelError pins the same error contract on
// the non-streaming path when a gateway returns HTTP 200 with an error body.
//
// TestGenerate_HTTP200ErrorEnvelopeIsModelError 锁定非流式路径同一错误契约：
// 网关返回 HTTP 200 但响应体携带 error 时也必须上浮模型错误。
func TestGenerate_HTTP200ErrorEnvelopeIsModelError(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"error":{"message":"upstream HTTP 503","type":"api_error"}}`))
	})
	_, _, err := mustNew(t, srv.URL).Generate(context.Background(), []*model.Message{model.NewUserMessage("hi")})
	var me *model.ModelError
	if !errors.As(err, &me) {
		t.Fatalf("err = %v, want *model.ModelError", err)
	}
	if !me.Retryable || !strings.Contains(me.Message, "HTTP 503") {
		t.Fatalf("ModelError = %+v", me)
	}
}

func TestStream_ErrorFrameFlexibleShapes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		frame     string
		retryable bool
		contains  string
	}{
		{"string status", `{"error":{"message":"upstream failed","type":"api_error","status":"503"}}`, true, "upstream failed"},
		{"string error", `{"error":"gateway HTTP 429 rate limited"}`, true, "HTTP 429"},
		{"string code", `{"error":{"message":"bad gateway","code":"502"}}`, true, "bad gateway"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				sse(w, tc.frame)
			})
			reader, err := mustNew(t, srv.URL).Stream(context.Background(), []*model.Message{model.NewUserMessage("hi")})
			if err != nil {
				t.Fatalf("Stream: %v", err)
			}
			_, err = reader.Recv()
			_ = reader.Close()
			var me *model.ModelError
			if !errors.As(err, &me) {
				t.Fatalf("Recv = %v, want *model.ModelError", err)
			}
			if me.Retryable != tc.retryable || !strings.Contains(me.Message, tc.contains) {
				t.Fatalf("ModelError = %+v, want retryable=%v contains %q", me, tc.retryable, tc.contains)
			}
		})
	}
}
