package transport

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/internal/retry"
	"github.com/go-gocel/gocel/model"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// readAll is a helper that drains a reader into a string.
func readAll(t *testing.T, r io.Reader) string {
	t.Helper()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(b)
}

// TestTransport_Non2xxBecomesModelError pins the error contract: a rejected
// request must arrive as *model.ModelError carrying the status and body, so
// a caller can classify it without parsing strings.
//
// TestTransport_Non2xxBecomesModelError 锁定错误契约：被拒请求必须作为
// *model.ModelError 抵达并携带状态与响应体，使调用方无需解析字符串即可分类。
func TestTransport_Non2xxBecomesModelError(t *testing.T) {
	cases := []struct {
		status    int
		retryable bool
	}{
		{http.StatusBadRequest, false},
		{http.StatusUnauthorized, false},
		{http.StatusForbidden, false},
		{http.StatusNotFound, false},
		{http.StatusTooManyRequests, true},
		{http.StatusInternalServerError, true},
		{http.StatusBadGateway, true},
		{http.StatusServiceUnavailable, true},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"error":{"message":"nope","type":"x"}}`))
		}))
		tr := NewTransport(TransportConfig{BaseURL: srv.URL, APIKey: "k"})
		_, _, err := tr.Do(context.Background(), http.MethodPost, "", nil, []byte(`{}`))
		srv.Close()

		var me *model.ModelError
		if !errors.As(err, &me) {
			t.Fatalf("status %d: err = %v, want *model.ModelError", tc.status, err)
		}
		if me.Retryable != tc.retryable {
			t.Fatalf("status %d: Retryable = %v, want %v", tc.status, me.Retryable, tc.retryable)
		}
		if !strings.Contains(me.Message, "nope") {
			t.Fatalf("status %d: Message = %q, want it to carry the body", tc.status, me.Message)
		}
		if me.Code != model.CodeModelError {
			t.Fatalf("status %d: Code = %q", tc.status, me.Code)
		}
	}
}

// TestTransport_RetriesRetryableStatus pins backoff: a retryable failure is
// attempted MaxRetries+1 times before the error surfaces.
//
// TestTransport_RetriesRetryableStatus 锁定重试：可重试失败在错误上浮前被尝试
// MaxRetries+1 次。
func TestTransport_RetriesRetryableStatus(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`ok`))
	}))
	defer srv.Close()

	tr := NewTransport(TransportConfig{
		BaseURL: srv.URL, APIKey: "k", MaxRetries: 2,
		backoff: func(int) time.Duration { return 0 }, // no sleep in tests
	})
	body, status, err := tr.Do(context.Background(), http.MethodPost, "", nil, []byte(`{}`))
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if status != http.StatusOK || string(body) != "ok" {
		t.Fatalf("status=%d body=%q", status, body)
	}
	if hits != 3 {
		t.Fatalf("hits = %d, want 3 (1 try + 2 retries)", hits)
	}
}

// TestTransport_PermanentErrorIsNotRetried pins the other half: a non-retryable
// status is attempted exactly once.
//
// TestTransport_PermanentErrorIsNotRetried 锁定另一半：不可重试状态只尝试一次。
func TestTransport_PermanentErrorIsNotRetried(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	tr := NewTransport(TransportConfig{
		BaseURL: srv.URL, APIKey: "k", MaxRetries: 3,
		backoff: func(int) time.Duration { return 0 },
	})
	if _, _, err := tr.Do(context.Background(), http.MethodPost, "", nil, []byte(`{}`)); err == nil {
		t.Fatal("want error for 401")
	}
	if hits != 1 {
		t.Fatalf("hits = %d, want 1 (no retry on a permanent failure)", hits)
	}
}

// TestTransport_RequestCarriesAuthAndHeaders pins that per-request headers and
// the bearer token both reach the wire, and that Path/Query override the
// endpoint — the configuration surface the dialects rely on.
//
// TestTransport_RequestCarriesAuthAndHeaders 锁定逐请求头与 bearer 令牌都到达线
// 上，且 Path/Query 可覆盖端点——各方言依赖的配置面。
func TestTransport_RequestCarriesAuthAndHeaders(t *testing.T) {
	var got http.Header
	var gotURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		gotURL = r.URL.String()
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	tr := NewTransport(TransportConfig{
		BaseURL: srv.URL,
		APIKey:  "secret",
		Path:    "/openai/deployments/d/chat/completions",
		Query:   map[string]string{"api-version": "2024-06-01"},
		Headers: map[string]string{"OpenAI-Organization": "org-1"},
	})
	if _, _, err := tr.Do(context.Background(), http.MethodPost, "",
		http.Header{"x-api-key": {"alt"}}, []byte(`{}`)); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if got.Get("Authorization") != "Bearer secret" {
		t.Fatalf("Authorization = %q", got.Get("Authorization"))
	}
	if got.Get("x-api-key") != "alt" {
		t.Fatalf("extra header lost: %q", got.Get("x-api-key"))
	}
	if got.Get("OpenAI-Organization") != "org-1" {
		t.Fatalf("configured header lost: %q", got.Get("OpenAI-Organization"))
	}
	if want := "/openai/deployments/d/chat/completions?api-version=2024-06-01"; gotURL != want {
		t.Fatalf("url = %q, want %q", gotURL, want)
	}
}

// TestTransport_SendsBodyAndContentType pins that the encoded body is delivered
// verbatim with a JSON content type.
//
// TestTransport_SendsBodyAndContentType 锁定编码后的请求体原样送达并带 JSON 类型。
func TestTransport_SendsBodyAndContentType(t *testing.T) {
	var body, ctype string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = readAll(t, r.Body)
		ctype = r.Header.Get("Content-Type")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	tr := NewTransport(TransportConfig{BaseURL: srv.URL, APIKey: "k"})
	if _, _, err := tr.Do(context.Background(), http.MethodPost, "", nil, []byte(`{"a":1}`)); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if body != `{"a":1}` {
		t.Fatalf("body = %q", body)
	}
	if ctype != "application/json" {
		t.Fatalf("Content-Type = %q", ctype)
	}
}

// TestTransport_StreamOpensSSE pins the SSE seam: DoStream returns an open body
// the dialect decodes frame by frame.
//
// TestTransport_StreamOpensSSE 锁定 SSE 接缝：DoStream 返回方言可逐帧解码的
// 打开响应体。
func TestTransport_StreamOpensSSE(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"a\":1}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()

	tr := NewTransport(TransportConfig{BaseURL: srv.URL, APIKey: "k"})
	rc, err := tr.DoStream(context.Background(), "", nil, []byte(`{}`))
	if err != nil {
		t.Fatalf("DoStream: %v", err)
	}
	defer rc.Close()
	got := readAll(t, rc)
	if !strings.Contains(got, "[DONE]") {
		t.Fatalf("stream body = %q", got)
	}
}

// TestTransport_StreamNon2xxIsModelError pins that a rejected stream request
// surfaces the same error contract as a unary one.
//
// TestTransport_StreamNon2xxIsModelError 锁定被拒的流式请求与一元请求暴露同一
// 错误契约。
func TestTransport_StreamNon2xxIsModelError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"bad tools"}}`))
	}))
	defer srv.Close()

	tr := NewTransport(TransportConfig{BaseURL: srv.URL, APIKey: "k"})
	_, err := tr.DoStream(context.Background(), "", nil, []byte(`{}`))
	var me *model.ModelError
	if !errors.As(err, &me) {
		t.Fatalf("err = %v, want *model.ModelError", err)
	}
	if !strings.Contains(me.Message, "bad tools") {
		t.Fatalf("Message = %q", me.Message)
	}
}

// TestNewTransport_RequiresBaseURL pins entry validation: BaseURL is caller
// input rejected here rather than a request that fails later.
//
// TestNewTransport_RequiresBaseURL 锁定入口校验：BaseURL 属调用方输入，在此拒绝，
// 而非留到请求时失败。
func TestNewTransport_RequiresBaseURL(t *testing.T) {
	tr := NewTransport(TransportConfig{})
	if _, _, err := tr.Do(context.Background(), http.MethodPost, "", nil, nil); err == nil {
		t.Fatal("want error when BaseURL is empty")
	}
}

// TestSSEScan_ReadsDataLines pins the SSE frame splitter both dialects share:
// it yields the payload of each data: line and stops at EOF.
//
// TestSSEScan_ReadsDataLines 锁定三方言共享的 SSE 帧切分：产出每帧的
// (event, data) 对并在 EOF 处停止。
func TestSSEScan_ReadsDataLines(t *testing.T) {
	src := "event: message_start\ndata: {\"a\":1}\n\n" +
		"data: {\"b\":2}\n\n" +
		": comment\n\n" +
		"data: [DONE]\n\n"
	sc := NewSSEScanner(strings.NewReader(src))
	var got []string
	for {
		event, data, err := sc.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		got = append(got, event+"|"+data)
	}
	want := []string{`message_start|{"a":1}`, `|{"b":2}`, `|[DONE]`}
	if len(got) != len(want) {
		t.Fatalf("frames = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("frame %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestTransport_CallerOwnedRetrySuppressesInternalRetries pins the single
// retry-owner contract: when the loop marks the call as caller-owned, transport
// performs one HTTP attempt so retry budgets do not multiply across layers.
//
// TestTransport_CallerOwnedRetrySuppressesInternalRetries 锁定单一重试拥有者契约：
// 循环把调用标记为调用方拥有时，传输只发起一次 HTTP 尝试，避免重试预算跨层相乘。
func TestTransport_CallerOwnedRetrySuppressesInternalRetries(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"upstream HTTP 503"}}`))
	}))
	defer srv.Close()

	tr := NewTransport(TransportConfig{
		BaseURL: srv.URL, APIKey: "k", MaxRetries: 2,
		backoff: func(int) time.Duration { return 0 },
	})
	ctx := retry.WithCallerOwner(context.Background())
	_, _, err := tr.Do(ctx, http.MethodPost, "", nil, []byte(`{}`))
	if err == nil {
		t.Fatal("Do = nil error, want 503 failure")
	}
	if hits != 1 {
		t.Fatalf("hits = %d, want 1 (transport retries suppressed under caller-owned policy)", hits)
	}
}
