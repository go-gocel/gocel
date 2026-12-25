// Package transport is the dialect-agnostic HTTP seam every provider dialect
// shares: one POST/SSE path, one error contract (model.ModelError), one
// retry policy, one SSE frame splitter. It knows nothing about any particular
// provider's wire format — that stays in the dialect package.
//
// It is a lower layer than both the dialects and the factory, so both depend on
// it and it depends on neither. That direction is what keeps a dialect from
// importing the layer that assembles it.
//
// Layer: L3 (implementation). Module: model transport.
//
// May depend on: protocol, standard library.
//
// Must not: import a dialect package, import model (its parent), import
// loop, contain provider-specific field names.
//
// 包 transport 是每个提供方方言共享的、与方言无关的 HTTP 接缝：一条 POST/SSE
// 路径、一份错误契约（model.ModelError）、一套重试策略、一个 SSE 帧切分器。
// 它对任何特定提供方的线格式一无所知——那些留在方言包里。
//
// 它低于方言与工厂两者，故两者都依赖它，而它不依赖任何一方。正是这个方向使方言
// 无法 import 组装它的那一层。
//
// 层：L3（实现层）。模块：模型传输。
//
// 允许依赖：protocol、标准库。
//
// 禁止：import 方言包、import model（其父包）、import loop、出现提供方
// 专有字段名。
package transport

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/internal/retry"
	"github.com/go-gocel/gocel/model"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxLoggedBodyBytes bounds the request/response body preview carried on
// diagnostic records, so a large payload cannot produce an unbounded log line.
//
// maxLoggedBodyBytes 限定诊断记录携带的请求/响应体预览长度，使大载荷不会产生
// 无界日志行。
const maxLoggedBodyBytes = 8192

// defaultTimeout bounds one non-streaming request. Streaming requests are
// bounded by the caller's ctx instead: a long generation is normal, a hung
// connection is covered by the transport's response-header timeout.
//
// defaultTimeout 限定一次非流式请求。流式请求改由调用方的 ctx 限定：长生成是
// 正常情况，挂死的连接由传输的响应头超时覆盖。
const defaultTimeout = 2 * time.Minute

// defaultMaxRetries is the retry budget for retryable failures when a caller
// declares none.
//
// defaultMaxRetries 是调用方未声明时针对可重试失败的默认重试预算。
const defaultMaxRetries = 2

// TransportConfig is the dialect-independent HTTP configuration. Everything a
// dialect adds (auth header shape, endpoint path, body fields) sits on top of
// this; nothing here is OpenAI-specific.
//
// TransportConfig 是与方言无关的 HTTP 配置。方言追加的一切（鉴权头形态、端点
// 路径、请求体字段）都建立在它之上；这里没有任何 OpenAI 专有内容。
type TransportConfig struct {
	// BaseURL is the provider's API root, e.g. https://api.openai.com/v1.
	// It is required: without it there is no endpoint to call.
	//
	// BaseURL 是提供方的 API 根，如 https://api.openai.com/v1。必填：没有它
	// 就没有可调用的端点。
	BaseURL string

	// APIKey is the bearer token sent as Authorization. Empty means the
	// caller's per-request headers must carry whatever auth the endpoint
	// wants (an unauthenticated gateway, or a dialect with its own header).
	//
	// APIKey 是作为 Authorization 发送的 bearer 令牌。为空表示由逐请求头携带
	// 端点所需的鉴权（无鉴权网关，或自带头的方言）。
	APIKey string

	// AuthHeader and AuthValue carry a non-bearer credential: Anthropic uses
	// x-api-key, Google uses x-goog-api-key. They exist because "auth" is not
	// one wire shape, and a dialect must not reimplement the whole transport
	// just to change a header name. AuthHeader empty falls back to the bearer
	// form above.
	//
	// AuthHeader 与 AuthValue 携带非 bearer 凭据：Anthropic 用 x-api-key，
	// Google 用 x-goog-api-key。它们的理由是「鉴权」并非单一线形态，而方言不该
	// 仅为了改一个头名就重实现整个传输。AuthHeader 为空时回落到上面的 bearer
	// 形态。
	AuthHeader string
	AuthValue  string

	// Path overrides the endpoint path appended to BaseURL. Empty uses the
	// dialect's default. It exists because deployments vary: Azure OpenAI
	// serves /openai/deployments/{deployment}/chat/completions.
	//
	// Path 覆盖追加到 BaseURL 的端点路径。为空使用方言默认值。它的存在是因为
	// 部署形态不一：Azure OpenAI 服务的是
	// /openai/deployments/{deployment}/chat/completions。
	Path string

	// Query is appended to every request URL (Azure's api-version).
	// Query 追加到每个请求 URL（Azure 的 api-version）。
	Query map[string]string

	// Headers are sent on every request (organization/project headers,
	// proxy requirements).
	// Headers 随每个请求发送（组织/项目头、代理要求）。
	Headers map[string]string

	// Timeout bounds one non-streaming request. Zero uses defaultTimeout.
	// A streaming request is bounded by its ctx.
	//
	// Timeout 限定一次非流式请求。零值使用 defaultTimeout。流式请求由其 ctx
	// 限定。
	Timeout time.Duration

	// HTTPClient overrides the transport's client (proxies, instrumentation).
	// http.DefaultClient's timeout is not consulted; Timeout is.
	//
	// HTTPClient 覆盖传输使用的客户端（代理、埋点）。不参考
	// http.DefaultClient 的超时；使用 Timeout。
	HTTPClient *http.Client

	// MaxRetries is how many additional attempts a retryable failure gets.
	// Zero uses defaultMaxRetries; a negative value disables retrying.
	//
	// MaxRetries 是可重试失败获得的额外尝试次数。零值使用 defaultMaxRetries；
	// 负值关闭重试。
	MaxRetries int

	// backoff returns the wait before attempt n (1-based). It exists so tests
	// need not sleep; production uses exponential backoff.
	//
	// backoff 返回第 n 次尝试（从 1 起）前的等待。它的存在使测试无需睡眠；生产
	// 使用指数退避。
	backoff func(attempt int) time.Duration

	// Model names the model in error messages. It is the same identifier the
	// dialect sends on the wire, so model.ModelError carries the model that
	// actually failed rather than a provider label.
	//
	// Model 在错误消息中命名模型。它与方言线上发送的标识相同，使
	// model.ModelError 携带真正失败的模型，而非提供方标签。
	Model string
}

// Transport performs provider HTTP calls: one POST/SSE path, one error
// contract, one retry policy, shared by every dialect.
//
// Transport 执行提供方 HTTP 调用：一条 POST/SSE 路径、一份错误契约、一套重试
// 策略，由每个方言共享。
type Transport struct {
	cfg    TransportConfig
	client *http.Client
}

// NewTransport builds a transport and normalizes its defaults. It performs no
// I/O, so construction cannot fail; a missing BaseURL is rejected by the call
// that needs it (contract at the system entry).
//
// NewTransport 构建传输并归一化默认值。它不做 I/O，故构造不会失败；缺失的
// BaseURL 由需要它的调用拒绝（契约在系统入口）。
func NewTransport(cfg TransportConfig) *Transport {
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = defaultMaxRetries
	}
	if cfg.backoff == nil {
		cfg.backoff = exponentialBackoff
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	return &Transport{cfg: cfg, client: client}
}

// maxRetriesFor returns the transport retry budget for ctx. A caller-owned
// retry policy (set by the React loop) suppresses transport retries so the
// total attempt budget is not multiplied across layers.
//
// maxRetriesFor 返回 ctx 对应的传输重试预算。调用方拥有的重试策略（由 React
// 循环设置）会抑制传输重试，避免总尝试预算跨层相乘。
func (t *Transport) maxRetriesFor(ctx context.Context) int {
	if retry.CallerOwns(ctx) {
		return 0
	}
	return t.cfg.MaxRetries
}

// exponentialBackoff returns 250ms, 500ms, 1s, ... capped at 8s.
// exponentialBackoff 返回 250ms、500ms、1s……上限 8s。
func exponentialBackoff(attempt int) time.Duration {
	d := 250 * time.Millisecond << uint(attempt-1)
	if d > 8*time.Second {
		d = 8 * time.Second
	}
	return d
}

// Do performs one request and returns the raw body. Retryable failures (429,
// 5xx, transport errors, and ctx not yet done) are attempted up to
// MaxRetries extra times; a permanent failure returns immediately. A non-2xx
// status becomes *model.ModelError.
//
// Do 执行一次请求并返回原始响应体。可重试失败（429、5xx、传输错误，且 ctx 未
// 结束）最多额外尝试 MaxRetries 次；永久失败立即返回。非 2xx 状态变为
// *model.ModelError。
func (t *Transport) Do(ctx context.Context, method, path string, header http.Header, body []byte) ([]byte, int, error) {
	start := time.Now()
	maxRetries := t.maxRetriesFor(ctx)
	logTransport(ctx, slog.LevelDebug, "http request started",
		slog.Any(obs.KeyModel, t.cfg.Model),
		slog.Any("method", method),
		slog.Any("path", path),
		slog.Any("request_bytes", len(body)),
		slog.Any("request_body", preview(body, maxLoggedBodyBytes)))
	var lastErr error
	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			delay := t.cfg.backoff(attempt)
			logTransport(ctx, slog.LevelInfo, "http request retrying",
				slog.Any(obs.KeyModel, t.cfg.Model),
				slog.Any("attempt", attempt),
				slog.Any("backoff", delay.String()))
			if err := sleep(ctx, delay); err != nil {
				logTransport(ctx, slog.LevelWarn, "http request retry sleep canceled",
					slog.Any("attempt", attempt),
					slog.Any(obs.KeyError, err.Error()))
				return nil, 0, err
			}
		}
		raw, status, err := t.once(ctx, method, path, header, body, false)
		if err == nil {
			logTransport(ctx, slog.LevelInfo, "http request finished",
				slog.Any(obs.KeyModel, t.cfg.Model),
				slog.Any("attempt", attempt),
				slog.Any("status", status),
				slog.Any("response_bytes", len(raw)),
				slog.Any("response_body", preview(raw, maxLoggedBodyBytes)),
				slog.Any(obs.KeyDuration, time.Since(start).String()))
			return raw, status, nil
		}
		lastErr = err
		if !retryable(err) || attempt >= maxRetries || ctx.Err() != nil {
			logTransport(ctx, slog.LevelWarn, "http request failed",
				slog.Any(obs.KeyModel, t.cfg.Model),
				slog.Any("attempt", attempt),
				slog.Any("status", status),
				slog.Any(obs.KeyError, err.Error()),
				slog.Any(obs.KeyDuration, time.Since(start).String()))
			return nil, status, lastErr
		}
		logTransport(ctx, slog.LevelWarn, "http request attempt failed, retryable",
			slog.Any(obs.KeyModel, t.cfg.Model),
			slog.Any("attempt", attempt),
			slog.Any("status", status),
			slog.Any(obs.KeyError, err.Error()))
	}
}

// DoStream performs one request whose response is an event stream, returning
// the open body for the dialect to decode frame by frame. The caller closes
// it. Retrying applies only to the request phase: once the stream is open a
// mid-stream failure surfaces rather than replaying a partially consumed
// generation.
//
// DoStream 执行一次响应为事件流的请求，返回打开的响应体供方言逐帧解码。调用方
// 负责关闭。重试只作用于请求阶段：流一旦打开，中途失败直接上浮，而非重放一段
// 已部分消费的生成。
func (t *Transport) DoStream(ctx context.Context, path string, header http.Header, body []byte) (io.ReadCloser, error) {
	start := time.Now()
	maxRetries := t.maxRetriesFor(ctx)
	logTransport(ctx, slog.LevelDebug, "http stream request started",
		slog.Any(obs.KeyModel, t.cfg.Model),
		slog.Any("path", path),
		slog.Any("request_bytes", len(body)),
		slog.Any("request_body", preview(body, maxLoggedBodyBytes)))
	var lastErr error
	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			delay := t.cfg.backoff(attempt)
			logTransport(ctx, slog.LevelInfo, "http stream request retrying",
				slog.Any(obs.KeyModel, t.cfg.Model),
				slog.Any("attempt", attempt),
				slog.Any("backoff", delay.String()))
			if err := sleep(ctx, delay); err != nil {
				logTransport(ctx, slog.LevelWarn, "http stream retry sleep canceled",
					slog.Any("attempt", attempt),
					slog.Any(obs.KeyError, err.Error()))
				return nil, err
			}
		}
		rc, err := t.stream(ctx, path, header, body)
		if err == nil {
			logTransport(ctx, slog.LevelInfo, "http stream request opened",
				slog.Any(obs.KeyModel, t.cfg.Model),
				slog.Any("attempt", attempt),
				slog.Any(obs.KeyDuration, time.Since(start).String()))
			return rc, nil
		}
		lastErr = err
		if !retryable(err) || attempt >= maxRetries || ctx.Err() != nil {
			logTransport(ctx, slog.LevelWarn, "http stream request failed",
				slog.Any(obs.KeyModel, t.cfg.Model),
				slog.Any("attempt", attempt),
				slog.Any(obs.KeyError, err.Error()),
				slog.Any(obs.KeyDuration, time.Since(start).String()))
			return nil, lastErr
		}
		logTransport(ctx, slog.LevelWarn, "http stream attempt failed, retryable",
			slog.Any(obs.KeyModel, t.cfg.Model),
			slog.Any("attempt", attempt),
			slog.Any(obs.KeyError, err.Error()))
	}
}

// once performs a single non-streaming attempt.
// once 执行一次非流式尝试。
func (t *Transport) once(ctx context.Context, method, path string, header http.Header, body []byte, stream bool) ([]byte, int, error) {
	req, err := t.newRequest(ctx, method, path, header, body)
	if err != nil {
		return nil, 0, err
	}
	if !stream {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t.cfg.Timeout)
		defer cancel()
		req = req.WithContext(ctx)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		logTransport(ctx, slog.LevelWarn, "http transport error",
			slog.Any(obs.KeyModel, t.cfg.Model),
			slog.Any(obs.KeyError, err.Error()))
		return nil, 0, t.networkError(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		logTransport(ctx, slog.LevelWarn, "http response read error",
			slog.Any(obs.KeyModel, t.cfg.Model),
			slog.Any("status", resp.StatusCode),
			slog.Any(obs.KeyError, err.Error()))
		return nil, resp.StatusCode, t.networkError(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return raw, resp.StatusCode, t.statusError(resp.StatusCode, raw)
	}
	return raw, resp.StatusCode, nil
}

// stream performs a single streaming attempt and returns the open body. The
// timeout is not applied: a long generation is normal, and the caller's ctx is
// the real bound.
//
// stream 执行一次流式尝试并返回打开的响应体。不施加超时：长生成是正常情况，
// 调用方的 ctx 才是真正的边界。
func (t *Transport) stream(ctx context.Context, path string, header http.Header, body []byte) (io.ReadCloser, error) {
	req, err := t.newRequest(ctx, http.MethodPost, path, header, body)
	if err != nil {
		return nil, err
	}
	resp, err := t.client.Do(req)
	if err != nil {
		logTransport(ctx, slog.LevelWarn, "http stream transport error",
			slog.Any(obs.KeyModel, t.cfg.Model),
			slog.Any(obs.KeyError, err.Error()))
		return nil, t.networkError(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		logTransport(ctx, slog.LevelWarn, "http stream non-2xx status",
			slog.Any(obs.KeyModel, t.cfg.Model),
			slog.Any("status", resp.StatusCode),
			slog.Any("response_body", preview(raw, maxLoggedBodyBytes)))
		return nil, t.statusError(resp.StatusCode, raw)
	}
	return resp.Body, nil
}

// newRequest builds one request: URL from BaseURL/Path/Query, auth from
// APIKey, configured headers, then the caller's per-request headers (which
// win, so a dialect can set its own auth).
//
// newRequest 构建一个请求：URL 来自 BaseURL/Path/Query，鉴权来自 APIKey，随后
// 是配置头，最后是调用方的逐请求头（后者优先，使方言可设置自己的鉴权）。
func (t *Transport) newRequest(ctx context.Context, method, path string, header http.Header, body []byte) (*http.Request, error) {
	if strings.TrimSpace(t.cfg.BaseURL) == "" {
		return nil, fmt.Errorf("provider: BaseURL is required")
	}
	endpoint, err := t.endpoint(path)
	if err != nil {
		return nil, err
	}
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, rdr)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if t.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+t.cfg.APIKey)
	}
	if t.cfg.AuthHeader != "" {
		req.Header.Set(t.cfg.AuthHeader, t.cfg.AuthValue)
	}
	for k, v := range t.cfg.Headers {
		req.Header.Set(k, v)
	}
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Set(k, v)
		}
	}
	return req, nil
}

// endpoint joins BaseURL with the effective path and configured query.
// endpoint 把 BaseURL 与生效路径及配置的查询参数拼接起来。
func (t *Transport) endpoint(path string) (string, error) {
	base := strings.TrimRight(t.cfg.BaseURL, "/")
	if path == "" {
		path = t.cfg.Path
	}
	if path != "" {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		base += path
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("provider: parse base url %q: %w", t.cfg.BaseURL, err)
	}
	if len(t.cfg.Query) > 0 {
		q := u.Query()
		for k, v := range t.cfg.Query {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// statusError maps a non-2xx response onto the model error contract. The
// provider's own message is carried through so the endpoint's reason is
// visible rather than a bare status code.
//
// statusError 把非 2xx 响应映射到模型错误契约。提供方自己的消息被原样携带，
// 使端点的原因可见，而非一个裸状态码。
func (t *Transport) statusError(status int, raw []byte) *model.ModelError {
	return &model.ModelError{
		Code:      model.CodeModelError,
		Model:     t.cfg.Model,
		Message:   fmt.Sprintf("HTTP %d: %s", status, extractMessage(raw)),
		Retryable: RetryableStatus(status),
		Cause:     nil,
	}
}

// networkError maps a transport-level failure onto the model error contract.
// A cancellation is not retryable; everything else is.
//
// networkError 把传输层失败映射到模型错误契约。取消不可重试；其余均可重试。
func (t *Transport) networkError(err error) *model.ModelError {
	retryable := !isCancellation(err)
	return &model.ModelError{
		Code:      model.CodeModelError,
		Model:     t.cfg.Model,
		Message:   "request failed",
		Retryable: retryable,
		Cause:     err,
	}
}

// RetryableStatus reports whether a status deserves another attempt: rate
// limiting and server-side faults are transient, client errors are not.
// Dialects use the same classification for HTTP-200 payloads carrying an
// error status inside the stream.
//
// RetryableStatus 报告某状态是否值得再试：限流与服务端故障是瞬时的，客户端
// 错误不是。方言对 HTTP 200 流内部携带错误状态的情况复用同一分类。
func RetryableStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests:
		return true
	}
	return status >= 500
}

// retryable reports whether err declares itself retryable.
// retryable 报告 err 是否声明自身可重试。
func retryable(err error) bool {
	var me *model.ModelError
	if ok := asModelError(err, &me); ok {
		return me.Retryable
	}
	return false
}

// asModelError is errors.As specialized to *model.ModelError.
// asModelError 是特化到 *model.ModelError 的 errors.As。
func asModelError(err error, target **model.ModelError) bool {
	for err != nil {
		if me, ok := err.(*model.ModelError); ok {
			*target = me
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// isCancellation reports whether err is a context cancellation or deadline.
// isCancellation 报告 err 是否为上下文取消或超时。
func isCancellation(err error) bool {
	for err != nil {
		if err == context.Canceled || err == context.DeadlineExceeded {
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// extractMessage pulls the human-readable message out of a provider error body.
// Providers disagree on the shape (OpenAI nests under error.message,
// Anthropic under error.message too, but some gateways send plain text), so
// this reads both and falls back to the raw body, truncated.
//
// extractMessage 从提供方错误体中取出人类可读消息。提供方形态不一（OpenAI 与
// Anthropic 都嵌在 error.message 下，但网关可能发纯文本），故两者都读，并回落到
// 截断后的原始响应体。
func extractMessage(raw []byte) string {
	var envelope struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil {
		if envelope.Error.Message != "" {
			return envelope.Error.Message
		}
		if envelope.Message != "" {
			return envelope.Message
		}
	}
	text := strings.TrimSpace(string(raw))
	if r := []rune(text); len(r) > 400 {
		return string(r[:400]) + "…"
	}
	return text
}

// sleep waits for d or until ctx ends.
// sleep 等待 d 或直到 ctx 结束。
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// SSEScanner splits a Server-Sent Events stream into frames, pull-style: each
// Next returns the (event, data) pair of one frame, or io.EOF at the end of
// the stream. It is the one frame splitter all three dialects share: OpenAI
// sends bare data: lines terminated by [DONE], Anthropic names the delta type
// on event: lines, Gemini sends bare data: lines. Comment lines are skipped;
// multi-line data is joined with newlines per the SSE spec; a frame still
// pending at EOF is delivered before the EOF.
//
// SSEScanner 把 Server-Sent Events 流切分为帧，拉取式：每次 Next 返回一帧的
// (event, data) 对，流结束时返回 io.EOF。它是三个方言共享的唯一帧切分器：OpenAI
// 发以 [DONE] 终结的裸 data: 行，Anthropic 在 event: 行上命名增量类型，Gemini 发
// 裸 data: 行。注释行被跳过；按 SSE 规范多行 data 以换行连接；EOF 时仍挂起的帧
// 先于 EOF 投递。
type SSEScanner struct {
	sc    *bufio.Scanner
	event string
	data  []string
}

// NewSSEScanner wraps an open stream. The scanner owns the reader from here:
// read it only through Next.
//
// NewSSEScanner 包裹一个已打开的流。扫描器自此拥有该 reader：只能经 Next 读取。
func NewSSEScanner(r io.Reader) *SSEScanner {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	return &SSEScanner{sc: sc}
}

// Next returns the next frame. A read error is returned as-is; io.EOF marks
// the end of the stream.
//
// Next 返回下一帧。读错误原样返回；io.EOF 标记流结束。
func (s *SSEScanner) Next() (event, data string, err error) {
	for s.sc.Scan() {
		line := s.sc.Text()
		switch {
		case line == "":
			if s.event == "" && len(s.data) == 0 {
				continue
			}
			ev, payload := s.event, strings.Join(s.data, "\n")
			s.event, s.data = "", nil
			return ev, payload, nil
		case strings.HasPrefix(line, ":"):
			continue
		case strings.HasPrefix(line, "event:"):
			s.event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			v := strings.TrimPrefix(line, "data:")
			// A single leading space after the colon is part of the framing,
			// not the payload.
			s.data = append(s.data, strings.TrimPrefix(v, " "))
		}
	}
	if err := s.sc.Err(); err != nil {
		return "", "", err
	}
	// A frame pending at EOF is still delivered: the stream ended without a
	// blank separator, and dropping it would lose a real event.
	//
	// EOF 时仍挂起的帧照常投递：流在没有空行分隔的情况下结束，丢弃它会丢失一个
	// 真实事件。
	if s.event != "" || len(s.data) > 0 {
		ev, payload := s.event, strings.Join(s.data, "\n")
		s.event, s.data = "", nil
		return ev, payload, nil
	}
	return "", "", io.EOF
}

// logTransport emits one diagnostic record on the logger carried by ctx. A
// context without a logger (no WithLogger at the agent entry) is a no-op.
//
// logTransport 在 ctx 携带的 logger 上发出一条诊断记录。ctx 无 logger（agent
// 入口未配置 WithLogger）时为空操作。
func logTransport(ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	obs.Log(obs.FromContext(ctx), ctx, level, msg, attrs...)
}

// preview returns a bounded prefix of b for a diagnostic attribute, keeping
// enough to diagnose a payload without emitting an unbounded log line.
//
// preview 返回 b 的有界前缀用于诊断属性，保留足够诊断内容而不产生无界日志行。
func preview(b []byte, max int) string {
	if len(b) <= max {
		return string(b)
	}
	return string(b[:max]) + "…[truncated]"
}
