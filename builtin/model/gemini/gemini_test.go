package gemini_test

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

	"github.com/go-gocel/gocel/builtin/model/gemini"
	"github.com/go-gocel/gocel/protocol"
)

// capture is what a fake endpoint recorded about the request it served.
type capture struct {
	path   string
	header http.Header
	body   map[string]any
}

// newServer starts a fake generateContent endpoint that records the request and
// serves the given handler.
func newServer(t *testing.T, fn func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *capture) {
	t.Helper()
	c := &capture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.path = r.URL.Path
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

// sse writes one SSE data frame.
func sse(w io.Writer, data string) {
	fmt.Fprintf(w, "data: %s\n\n", data)
}

// TestNew_RequiresConfiguration pins entry validation.
// TestNew_RequiresConfiguration 锁定入口校验。
func TestNew_RequiresConfiguration(t *testing.T) {
	if _, err := gemini.New(gemini.Config{APIKey: "k", BaseURL: "http://x"}); err == nil {
		t.Fatal("want error when Model is empty")
	}
	if _, err := gemini.New(gemini.Config{Model: "m", BaseURL: "http://x"}); err == nil {
		t.Fatal("want error when APIKey is empty")
	}
	if _, err := gemini.New(gemini.Config{Model: "m", APIKey: "k"}); err == nil {
		t.Fatal("want error when BaseURL is empty")
	}
}

// TestGenerate_EmbedsModelInPathAndLiftsSystem pins the two structural
// differences: the model is part of the URL rather than the body, and the
// system prompt is a separate systemInstruction object. It also pins the role
// rename (assistant becomes model).
//
// TestGenerate_EmbedsModelInPathAndLiftsSystem 锁定两处结构差异：模型是 URL 的
// 一部分而非请求体字段，system 提示是独立的 systemInstruction 对象。同时锁定角色
// 改名（assistant 变为 model）。
func TestGenerate_EmbedsModelInPathAndLiftsSystem(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"candidates":[{"content":{"role":"model","parts":[
			  {"text":"hello"},
			  {"functionCall":{"name":"read","args":{"path":"a.go"}}}
			]},"finishReason":"STOP"}],
			"usageMetadata":{"promptTokenCount":11,"candidatesTokenCount":7,"totalTokenCount":18}
		}`))
	})
	m := mustNew(t, srv.URL)

	msg, usage, err := m.Generate(context.Background(), []*protocol.Message{
		protocol.NewSystemMessage("be terse"),
		{Role: protocol.RoleAssistant, Content: "earlier"},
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
	if len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Name != "read" {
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

	// The model is in the URL, not the body.
	if !strings.HasSuffix(cap.path, "/models/test-model:generateContent") {
		t.Fatalf("path = %q", cap.path)
	}
	if _, ok := cap.body["model"]; ok {
		t.Fatalf("body carries a model field: %v", cap.body["model"])
	}
	// The system prompt is lifted out of contents.
	sys, ok := cap.body["systemInstruction"].(map[string]any)
	if !ok {
		t.Fatalf("systemInstruction = %v", cap.body["systemInstruction"])
	}
	parts := sys["parts"].([]any)
	if parts[0].(map[string]any)["text"] != "be terse" {
		t.Fatalf("systemInstruction parts = %v", parts)
	}
	contents := cap.body["contents"].([]any)
	if len(contents) != 2 {
		t.Fatalf("contents = %v (system must not appear here)", contents)
	}
	if contents[0].(map[string]any)["role"] != "model" {
		t.Fatalf("assistant role = %v, want model", contents[0].(map[string]any)["role"])
	}
	if contents[1].(map[string]any)["role"] != "user" {
		t.Fatalf("user role = %v", contents[1].(map[string]any)["role"])
	}
	// Generation params are nested.
	gen, ok := cap.body["generationConfig"].(map[string]any)
	if !ok {
		t.Fatalf("generationConfig = %v", cap.body["generationConfig"])
	}
	if gen["maxOutputTokens"] != float64(256) {
		t.Fatalf("maxOutputTokens = %v", gen["maxOutputTokens"])
	}
	// Tools are declared under tools[].functionDeclarations[].
	tools := cap.body["tools"].([]any)
	decls := tools[0].(map[string]any)["functionDeclarations"].([]any)
	if decls[0].(map[string]any)["name"] != "read" {
		t.Fatalf("functionDeclarations = %v", decls)
	}
}

// TestGenerate_AuthHeader pins the Google auth shape: the key travels in a
// header, not in the query string, so it does not end up in logs and proxies.
//
// TestGenerate_AuthHeader 锁定 Google 鉴权形态：key 经头传递而非查询串，故不会
// 进入日志与代理。
func TestGenerate_AuthHeader(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	})
	if _, _, err := mustNew(t, srv.URL).Generate(context.Background(),
		[]*protocol.Message{protocol.NewUserMessage("hi")}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if got := cap.header.Get("x-goog-api-key"); got != "test-key" {
		t.Fatalf("x-goog-api-key = %q", got)
	}
}

// TestGenerate_ToolResultBecomesFunctionResponse pins the tool-result mapping:
// Gemini has no tool role, so a result becomes a functionResponse part that
// names the function and carries a structured response object.
//
// TestGenerate_ToolResultBecomesFunctionResponse 锁定工具结果映射：Gemini 没有
// tool 角色，故结果成为 functionResponse 片段，指出函数名并携带结构化响应对象。
func TestGenerate_ToolResultBecomesFunctionResponse(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	})
	_, _, err := mustNew(t, srv.URL).Generate(context.Background(), []*protocol.Message{
		{Role: protocol.RoleAssistant, ToolCalls: []protocol.Call{{
			ID: "call-1", Type: "function",
			Function: protocol.ToolCallFunction{Name: "read", Arguments: `{"path":"a.go"}`},
		}}},
		protocol.NewToolMessage("file contents", "call-1", "read"),
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	contents := cap.body["contents"].([]any)

	// The assistant turn carries a functionCall part.
	asst := contents[0].(map[string]any)
	if asst["role"] != "model" {
		t.Fatalf("assistant role = %v", asst["role"])
	}
	fc := asst["parts"].([]any)[0].(map[string]any)["functionCall"].(map[string]any)
	if fc["name"] != "read" {
		t.Fatalf("functionCall = %v", fc)
	}
	if _, ok := fc["args"].(map[string]any); !ok {
		t.Fatalf("functionCall args = %v, want an object", fc["args"])
	}

	// The result turn carries a functionResponse part on the user role.
	res := contents[1].(map[string]any)
	if res["role"] != "user" {
		t.Fatalf("tool result role = %v, want user", res["role"])
	}
	fr := res["parts"].([]any)[0].(map[string]any)["functionResponse"].(map[string]any)
	if fr["name"] != "read" {
		t.Fatalf("functionResponse = %v", fr)
	}
	resp, ok := fr["response"].(map[string]any)
	if !ok {
		t.Fatalf("functionResponse.response = %v, want an object", fr["response"])
	}
	if resp["content"] != "file contents" {
		t.Fatalf("response content = %v", resp["content"])
	}
}

// TestStream_DecodesSSEChunks pins the streaming contract when alt=sse is
// requested: text deltas accumulate, function calls arrive whole, and usage
// arrives on the final chunk.
//
// TestStream_DecodesSSEChunks 锁定请求 alt=sse 时的流式契约：文本增量累积、函数
// 调用整块到达、用量在最后分片到达。
func TestStream_DecodesSSEChunks(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"Hel"}]}}]}`)
		sse(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"lo"}]}}]}`)
		sse(w, `{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"read","args":{"path":"a.go"}}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":9}}`)
	})
	m := mustNew(t, srv.URL)

	reader, err := m.Stream(context.Background(), []*protocol.Message{protocol.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer reader.Close()

	var (
		content  strings.Builder
		calls    []protocol.Call
		gotUsage *protocol.TokenUsage
	)
	for {
		chunk, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		// A frame may carry usage and content at once (the final chunk does),
		// so both are read rather than treating usage as exclusive — the same
		// rule the engine's collector follows.
		//
		// 一个帧可能同时携带用量与内容（最后分片即是），故两者都读，而非把用量当作
		// 互斥——引擎收集器遵循同一规则。
		if chunk.Meta != nil {
			if u, ok := chunk.Meta[protocol.MetaUsage].(*protocol.TokenUsage); ok {
				gotUsage = u
			}
		}
		content.WriteString(chunk.Content)
		calls = append(calls, chunk.ToolCalls...)
	}
	if content.String() != "Hello" {
		t.Fatalf("content = %q", content.String())
	}
	if len(calls) != 1 || calls[0].Function.Name != "read" {
		t.Fatalf("tool calls = %+v", calls)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(calls[0].Function.Arguments), &args); err != nil {
		t.Fatalf("arguments are not JSON: %q", calls[0].Function.Arguments)
	}
	if args["path"] != "a.go" {
		t.Fatalf("arguments = %v", args)
	}
	if gotUsage == nil || gotUsage.PromptTokens != 5 || gotUsage.CompletionTokens != 9 {
		t.Fatalf("usage = %+v", gotUsage)
	}
	// alt=sse is what makes the endpoint emit SSE rather than a JSON array.
	if !strings.Contains(cap.path, ":streamGenerateContent") {
		t.Fatalf("path = %q", cap.path)
	}
}

// TestCountTokens_CallsEndpoint pins that this dialect reports a real count:
// unlike the other two, Gemini exposes :countTokens, so returning 0 would be a
// false statement about a knowable value.
//
// TestCountTokens_CallsEndpoint 锁定本方言报告真实计数：与前两者不同，Gemini 提供
// :countTokens，故返回 0 会对一个可知的值作出虚假陈述。
func TestCountTokens_CallsEndpoint(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, ":countTokens") {
			_, _ = w.Write([]byte(`{"totalTokens":42}`))
			return
		}
		t.Errorf("unexpected path %q", r.URL.Path)
	})
	n, err := mustNew(t, srv.URL).CountTokens(context.Background(),
		[]*protocol.Message{protocol.NewUserMessage("count me")})
	if err != nil {
		t.Fatalf("CountTokens: %v", err)
	}
	if n != 42 {
		t.Fatalf("CountTokens = %d, want 42", n)
	}
	if !strings.HasSuffix(cap.path, "/models/test-model:countTokens") {
		t.Fatalf("path = %q", cap.path)
	}
	contents := cap.body["contents"].([]any)
	if len(contents) != 1 {
		t.Fatalf("contents = %v", contents)
	}
}

// TestCountTokens_PropagatesEndpointError pins the error contract: a failing
// count endpoint surfaces rather than being reported as an unknown count,
// because "I could not count" and "it is zero" are different facts.
//
// TestCountTokens_PropagatesEndpointError 锁定错误契约：失败的计数端点上浮而非
// 报告为未知计数，因为「无法计数」与「计数为零」是不同的事实。
func TestCountTokens_PropagatesEndpointError(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"no permission"}}`))
	})
	_, err := mustNew(t, srv.URL).CountTokens(context.Background(),
		[]*protocol.Message{protocol.NewUserMessage("hi")})
	var me *protocol.ModelError
	if !errors.As(err, &me) {
		t.Fatalf("err = %v, want *protocol.ModelError", err)
	}
	if !strings.Contains(me.Message, "no permission") {
		t.Fatalf("Message = %q", me.Message)
	}
}

// TestGenerate_RejectionIsModelError pins the over-the-wire error contract.
// TestGenerate_RejectionIsModelError 锁定线上错误契约。
func TestGenerate_RejectionIsModelError(t *testing.T) {
	for _, tc := range []struct {
		status    int
		retryable bool
	}{
		{http.StatusUnauthorized, false},
		{http.StatusBadRequest, false},
		{http.StatusTooManyRequests, true},
		{http.StatusServiceUnavailable, true},
	} {
		srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"error":{"message":"denied"}}`))
		})
		m := mustNew(t, srv.URL, func(c *gemini.Config) { c.MaxRetries = -1 })
		_, _, err := m.Generate(context.Background(), []*protocol.Message{protocol.NewUserMessage("hi")})
		var me *protocol.ModelError
		if !errors.As(err, &me) {
			t.Fatalf("status %d: err = %v, want *protocol.ModelError", tc.status, err)
		}
		if me.Retryable != tc.retryable {
			t.Fatalf("status %d: Retryable = %v", tc.status, me.Retryable)
		}
	}
}

// TestGenerate_InlineImage pins base64 image mapping onto inlineData.
// TestGenerate_InlineImage 锁定 base64 图片到 inlineData 的映射。
func TestGenerate_InlineImage(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	})
	_, _, err := mustNew(t, srv.URL).Generate(context.Background(), []*protocol.Message{
		protocol.NewUserMultimodalMessage(
			protocol.NewTextPart("what is this?"),
			protocol.NewImageDataPart("AAAA", "image/png", ""),
		),
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	contents := cap.body["contents"].([]any)
	parts := contents[0].(map[string]any)["parts"].([]any)
	if len(parts) != 2 {
		t.Fatalf("parts = %v", parts)
	}
	inline := parts[1].(map[string]any)["inlineData"].(map[string]any)
	if inline["mimeType"] != "image/png" || inline["data"] != "AAAA" {
		t.Fatalf("inlineData = %v", inline)
	}
}

// TestGenerate_TemperaturePrecision guards the float conversion.
// TestGenerate_TemperaturePrecision 守护浮点转换。
func TestGenerate_TemperaturePrecision(t *testing.T) {
	srv, cap := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	})
	if _, _, err := mustNew(t, srv.URL).Generate(context.Background(),
		[]*protocol.Message{protocol.NewUserMessage("hi")}, protocol.WithTemperature(0.3)); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	gen := cap.body["generationConfig"].(map[string]any)
	if v, _ := gen["temperature"].(float64); math.Abs(v-0.3) > 1e-6 {
		t.Fatalf("temperature = %v", gen["temperature"])
	}
}

// TestContextWindow_ReportsConfiguredValue pins the optional capability.
// TestContextWindow_ReportsConfiguredValue 锁定可选能力。
func TestContextWindow_ReportsConfiguredValue(t *testing.T) {
	if got := mustNew(t, "http://x", func(c *gemini.Config) { c.ContextWindow = 1048576 }).ContextWindow(); got != 1048576 {
		t.Fatalf("ContextWindow = %d", got)
	}
}

// mustNew builds a provider against base with the test defaults applied.
// mustNew 用测试默认值针对 base 构建提供方。
func mustNew(t *testing.T, base string, opts ...func(*gemini.Config)) *gemini.Provider {
	t.Helper()
	cfg := gemini.Config{BaseURL: base, Model: "test-model", APIKey: "test-key"}
	for _, o := range opts {
		o(&cfg)
	}
	p, err := gemini.New(cfg)
	if err != nil {
		t.Fatalf("gemini.New: %v", err)
	}
	return p
}

// TestGenerate_ReportsCachedContentTokens proves Gemini's cachedContentTokenCount
// is reported separately and subtracted from promptTokenCount, because Gemini
// counts it inside promptTokenCount.
//
// TestGenerate_ReportsCachedContentTokens 证明 Gemini 的 cachedContentTokenCount 被
// 单独上报并从 promptTokenCount 中减去，因为 Gemini 把它计在 promptTokenCount 之内。
func TestGenerate_ReportsCachedContentTokens(t *testing.T) {
	srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}],
			"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":5,
			                 "totalTokenCount":105,"cachedContentTokenCount":60}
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
	if usage.CacheReadTokens != 60 {
		t.Fatalf("CacheReadTokens = %d, want 60", usage.CacheReadTokens)
	}
	if usage.PromptTokens != 40 {
		t.Fatalf("PromptTokens = %d, want 40 (100 reported minus 60 cached)", usage.PromptTokens)
	}
	if total := usage.PromptTotal(); total != 100 {
		t.Fatalf("PromptTotal = %d, want 100", total)
	}
	if rate, ok := usage.CacheHitRate(); !ok || math.Abs(rate-0.6) > 1e-9 {
		t.Fatalf("CacheHitRate = %v ok=%v, want 0.6 true", rate, ok)
	}
}
