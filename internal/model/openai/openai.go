// Package openai adapts the OpenAI Chat Completions API to the framework's
// model.ChatModel contract. It is one dialect of the provider layer: the
// shared HTTP/SSE/retry mechanism lives in model/transport, and everything
// OpenAI-specific (endpoint path, auth headers, wire fields) lives here.
//
// The three configuration values every deployment needs are BaseURL, Model and
// APIKey. Everything else the official API allows is configurable but optional
// — see Config, which follows the API rather than inventing a subset.
//
// Layer: L3 (implementation). Module: model dialect.
//
// May depend on: protocol, model/transport, standard library.
//
// Must not: import loop or the assembly root;
// reach into another dialect.
//
// 包 openai 把 OpenAI Chat Completions API 适配到框架的 model.ChatModel 契约。
// 它是模型层的一个方言：共享的 HTTP/SSE/重试机制在 model/transport，OpenAI
// 专有的一切（端点路径、鉴权头、线字段）在此。
//
// 每个部署都需要的三个配置值是 BaseURL、Model 与 APIKey。官方 API 允许的其他
// 一切可配置但非必需——见 Config，它跟随 API，而非自创子集。
//
// 层：L3（实现层）。模块：模型方言。
//
// 允许依赖：protocol、model/transport、标准库。
//
// 禁止：import loop 或装配根；触及另一个
// 方言。
package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/model"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-gocel/gocel/internal/model/transport"
)

// defaultPath is the Chat Completions endpoint appended to BaseURL. A
// deployment with a different shape (Azure OpenAI) overrides it through
// Config.Path.
//
// defaultPath 是追加到 BaseURL 的 Chat Completions 端点。形态不同的部署
// （Azure OpenAI）经 Config.Path 覆盖它。
const defaultPath = "/chat/completions"

// doneSentinel ends an OpenAI event stream.
// doneSentinel 结束 OpenAI 事件流。
const doneSentinel = "[DONE]"

// Config is the OpenAI Chat Completions configuration. The first three fields
// are the ones every caller must supply; the rest mirror the official API and
// its common deployment variants.
//
// Config 是 OpenAI Chat Completions 配置。前三个字段是每个调用方必须提供的；其余
// 镜像官方 API 及其常见部署变体。
type Config struct {
	// BaseURL is the API root, e.g. https://api.openai.com/v1. Required.
	// BaseURL 是 API 根，如 https://api.openai.com/v1。必填。
	BaseURL string

	// Model is the model identifier sent in every request. Required.
	// Model 是每次请求发送的模型标识。必填。
	Model string

	// APIKey is the bearer token. Required unless Headers carries the
	// deployment's own auth header (an Azure api-key, an authenticated
	// gateway).
	//
	// APIKey 是 bearer 令牌。除非 Headers 携带部署自己的鉴权头（Azure 的
	// api-key、需鉴权的网关），否则必填。
	APIKey string

	// OrgID is sent as OpenAI-Organization when set.
	// OrgID 在设置时作为 OpenAI-Organization 发送。
	OrgID string

	// ProjectID is sent as OpenAI-Project when set.
	// ProjectID 在设置时作为 OpenAI-Project 发送。
	ProjectID string

	// Path overrides the endpoint path. Empty uses /chat/completions; Azure
	// OpenAI serves /openai/deployments/{deployment}/chat/completions.
	//
	// Path 覆盖端点路径。为空使用 /chat/completions；Azure OpenAI 服务的是
	// /openai/deployments/{deployment}/chat/completions。
	Path string

	// Query is appended to every request URL (Azure's api-version).
	// Query 追加到每个请求 URL（Azure 的 api-version）。
	Query map[string]string

	// Headers are sent on every request (proxy requirements, extra auth).
	// Headers 随每个请求发送（代理要求、额外鉴权）。
	Headers map[string]string

	// Timeout bounds one non-streaming request; zero uses the transport
	// default. Streaming is bounded by the call's ctx.
	//
	// Timeout 限定一次非流式请求；零值使用传输默认值。流式由调用的 ctx 限定。
	Timeout time.Duration

	// HTTPClient overrides the HTTP client (proxies, instrumentation).
	// HTTPClient 覆盖 HTTP 客户端（代理、埋点）。
	HTTPClient *http.Client

	// MaxRetries is the retry budget for retryable failures (429, 5xx,
	// transport errors). Zero uses the transport default; negative disables
	// retrying.
	//
	// MaxRetries 是可重试失败（429、5xx、传输错误）的重试预算。零值使用传输默认
	// 值；负值关闭重试。
	MaxRetries int

	// User is optional end-user identification forwarded to the endpoint. It
	// lets the provider attribute abuse without the caller inventing a field.
	//
	// User 是可选转发给端点的终端用户标识。它让提供方归因滥用，而调用方无需自创
	// 字段。
	User string

	// ContextWindow is the model's token window for this deployment, used when
	// the session derives a compaction budget. Zero means unknown. It is
	// configuration rather than a table because deployments alias models and
	// change windows independently of this code.
	//
	// ContextWindow 是本部署模型的 token 窗口，供会话推导压缩预算时使用。零值
	// 表示未知。它是配置而非内置表，因为部署会别名模型，且窗口独立于本代码变化。
	ContextWindow int
}

// Provider is an OpenAI-compatible model.ChatModel. It holds the dialect's
// configuration and the shared transport; it is stateless per call, so one
// Provider serves a session's turns concurrently.
//
// Provider 是兼容 OpenAI 的 model.ChatModel。它持有方言配置与共享传输；它
// 逐调用无状态，故一个 Provider 可并发服务会话的多个轮次。
type Provider struct {
	cfg Config
	tr  *transport.Transport
}

var (
	_ model.ChatModel       = (*Provider)(nil)
	_ model.ContextWindower = (*Provider)(nil)
)

// New builds the provider. Validation lives here, at the dialect's entry:
// everything downstream assumes a usable configuration.
//
// New 构建提供方。校验位于方言入口：下游一律假设配置可用。
func New(cfg Config) (*Provider, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, errors.New("openai: Config.BaseURL is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("openai: Config.Model is required")
	}
	if cfg.APIKey == "" && !hasAuthHeader(cfg.Headers) {
		return nil, errors.New("openai: Config.APIKey is required unless Config.Headers carries an auth header")
	}
	headers := make(map[string]string, len(cfg.Headers)+2)
	for k, v := range cfg.Headers {
		headers[k] = v
	}
	if cfg.OrgID != "" {
		headers["OpenAI-Organization"] = cfg.OrgID
	}
	if cfg.ProjectID != "" {
		headers["OpenAI-Project"] = cfg.ProjectID
	}
	path := cfg.Path
	if path == "" {
		path = defaultPath
	}
	return &Provider{
		cfg: cfg,
		tr: transport.NewTransport(transport.TransportConfig{
			BaseURL:    cfg.BaseURL,
			APIKey:     cfg.APIKey,
			Path:       path,
			Query:      cfg.Query,
			Headers:    headers,
			Timeout:    cfg.Timeout,
			HTTPClient: cfg.HTTPClient,
			MaxRetries: cfg.MaxRetries,
			Model:      cfg.Model,
		}),
	}, nil
}

// hasAuthHeader reports whether the caller supplied an auth-bearing header, so
// an APIKey is not mandatory for a deployment that authenticates differently.
//
// hasAuthHeader 报告调用方是否提供了承载鉴权的头，使以不同方式鉴权的部署无需
// 强制 APIKey。
func hasAuthHeader(headers map[string]string) bool {
	for k := range headers {
		switch strings.ToLower(k) {
		case "authorization", "api-key", "x-api-key":
			return true
		}
	}
	return false
}

// ContextWindow returns the configured token window, or 0 when unknown.
// ContextWindow 返回配置的 token 窗口，未知时为 0。
func (p *Provider) ContextWindow() int { return p.cfg.ContextWindow }

// CountTokens reports the count as unknown. The Chat Completions API exposes no
// token-counting endpoint, so returning 0 is the honest answer: it means "this
// provider does not know", and callers that need a budget use ContextWindow
// instead of assuming 0 tokens were used.
//
// CountTokens 把计数报告为未知。Chat Completions API 不提供 token 计数端点，故
// 返回 0 是诚实的答复：它表示「本提供方不知道」，需要预算的调用方改用
// ContextWindow，而非假设用掉了 0 个 token。
// Name returns the provider's model identifier.
// Name 返回提供方的模型标识。
func (p *Provider) Name() string { return p.cfg.Model }

func (p *Provider) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}

// Generate performs one chat completion.
// Generate 执行一次聊天补全。
func (p *Provider) Generate(ctx context.Context, msgs []*model.Message, opts ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	body, err := p.encode(msgs, opts, false)
	if err != nil {
		return nil, nil, err
	}
	raw, _, err := p.tr.Do(ctx, http.MethodPost, "", nil, body)
	if err != nil {
		return nil, nil, err
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, nil, fmt.Errorf("openai: decode response: %w", err)
	}
	if werr := parseWireError(out.Error); werr != nil {
		return nil, nil, werr.toModelError(p.cfg.Model)
	}
	if len(out.Choices) == 0 {
		return nil, nil, errors.New("openai: response has no choices")
	}
	return out.Choices[0].Message.toProtocol(), out.Usage.toProtocol(), nil
}

// Stream performs one streaming chat completion. Failure to even open the
// stream is returned here; a mid-stream failure surfaces from Recv.
//
// Stream 执行一次流式聊天补全。连流都无法打开时的失败在此返回；流中途的失败由
// Recv 上浮。
func (p *Provider) Stream(ctx context.Context, msgs []*model.Message, opts ...model.GenOption) (model.StreamReader, error) {
	body, err := p.encode(msgs, opts, true)
	if err != nil {
		return nil, err
	}
	rc, err := p.tr.DoStream(ctx, "", nil, body)
	if err != nil {
		return nil, err
	}
	return newStreamReader(rc, p.cfg.Model), nil
}

// encode builds the request body for one call. Streaming always asks for usage
// in the final chunk, because an OpenAI stream otherwise reports none and the
// session's accounting would silently lose it.
//
// encode 构建一次调用的请求体。流式总是请求在最后分片交付用量，因为 OpenAI 的流
// 否则完全不报用量，会话的计量会静默丢失。
func (p *Provider) encode(msgs []*model.Message, opts []model.GenOption, stream bool) ([]byte, error) {
	var gen model.GenConfig
	gen.Apply(opts)

	wire := make([]wireMessage, 0, len(msgs))
	for _, m := range msgs {
		if m == nil {
			continue
		}
		wire = append(wire, toWire(m))
	}
	req := chatRequest{
		Model:          p.cfg.Model,
		Messages:       wire,
		Tools:          toWireTools(gen.Tools),
		MaxTokens:      gen.MaxTokens,
		Stop:           gen.Stop,
		ResponseFormat: toWireResponseFormat(gen.ResponseFormat),
		User:           p.cfg.User,
		Stream:         stream,
	}
	// Pointers keep an unset option absent: sending temperature=0 would mean
	// "deterministic", not "unspecified".
	//
	// 指针使未设置的参数缺席：发送 temperature=0 意味着「确定性」，而非「未指定」。
	if gen.Temperature != 0 {
		v := float64(gen.Temperature)
		req.Temperature = &v
	}
	if gen.TopP != 0 {
		v := float64(gen.TopP)
		req.TopP = &v
	}
	if stream {
		req.StreamOptions = &streamOptions{IncludeUsage: true}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("openai: encode request: %w", err)
	}
	return body, nil
}

// streamReader decodes the SSE frames of one generation into canonical
// messages. One Recv yields one chunk; io.EOF ends the stream at the [DONE]
// sentinel or at the body's end, whichever comes first. Reading is
// frame-at-a-time, so a caller that stops early leaves the rest of the body
// unread.
//
// streamReader 把一次生成的 SSE 帧解码为规范消息。一次 Recv 产出一个分片；io.EOF
// 在 [DONE] 哨兵或响应体结束时结束，取先到者。读取按帧进行，故提前停止的调用方
// 不会读完剩余响应体。
type streamReader struct {
	body  io.ReadCloser
	sc    *transport.SSEScanner
	model string

	// doneCh is created once and closed when the stream ends or is closed, so
	// a caller can select on completion instead of blocking in Recv.
	//
	// doneCh 只创建一次，在流结束或关闭时关闭，使调用方可 select 完成而非阻塞于
	// Recv。
	doneCh   chan struct{}
	doneOnce sync.Once
}

var _ model.StreamReader = (*streamReader)(nil)

// newStreamReader wraps an open response body. The reader and the done channel
// are created here, so every field a caller can observe is initialized before
// the first Recv.
//
// newStreamReader 包裹一个打开的响应体。读取器与完成 channel 在此创建，使调用方
// 能观察到的每个字段在首次 Recv 前都已初始化。
func newStreamReader(body io.ReadCloser, model string) *streamReader {
	return &streamReader{
		body:   body,
		sc:     transport.NewSSEScanner(body),
		model:  model,
		doneCh: make(chan struct{}),
	}
}

// Recv returns the next chunk, or io.EOF once the stream is complete.
// Recv 返回下一个分片；流完成时返回 io.EOF。
func (r *streamReader) Recv() (*model.Message, error) {
	for {
		_, data, err := r.sc.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				r.finish()
			}
			return nil, err
		}
		if data == "" {
			continue
		}
		if data == doneSentinel {
			r.finish()
			return nil, io.EOF
		}
		chunk, err := decodeChunk(data, r.model)
		if err != nil {
			r.finish()
			return nil, err
		}
		if chunk == nil {
			continue
		}
		return chunk, nil
	}
}

// decodeChunk maps one SSE payload onto a canonical chunk, or nil when the
// frame carries nothing the caller needs (an empty delta, a finish marker).
//
// decodeChunk 把一个 SSE 载荷映射为规范分片；帧不携带调用方所需内容时（空增量、
// 结束标记）返回 nil。
func decodeChunk(data, modelName string) (*model.Message, error) {
	var chunk streamChunk
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return nil, fmt.Errorf("openai: decode stream chunk: %w", err)
	}
	if werr := parseWireError(chunk.Error); werr != nil {
		return nil, werr.toModelError(modelName)
	}
	if chunk.Usage != nil {
		// A usage-only chunk carries the call's token report; it travels on
		// Meta[MetaUsage], the key the engine's collector reads.
		//
		// 仅含用量的分片携带本次调用的 token 报告；它经 Meta[MetaUsage] 传递，
		// 即引擎收集器读取的键。
		return &model.Message{
			Role: model.RoleAssistant,
			Meta: map[string]any{model.MetaUsage: chunk.Usage.toProtocol()},
		}, nil
	}
	if len(chunk.Choices) == 0 {
		return nil, nil
	}
	delta := chunk.Choices[0].Delta
	if delta.Content == nil && delta.ReasoningContent == "" && len(delta.ToolCalls) == 0 {
		return nil, nil
	}
	msg := delta.toProtocol()
	msg.Role = model.RoleAssistant
	return msg, nil
}

// parseWireError decodes the many shapes gateways use for an error value:
// a normal object, a bare string, or any other non-null payload (kept as its
// trimmed JSON text so the original detail is not lost).
//
// parseWireError 解码网关错误值的多种形态：常规对象、裸字符串，或其他非 null
// 载荷（保留去掉空白的 JSON 文本，避免丢失原始细节）。
func parseWireError(raw json.RawMessage) *wireError {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var e wireError
		if err := json.Unmarshal([]byte(trimmed), &e); err == nil {
			return &e
		}
	}
	var text string
	if err := json.Unmarshal([]byte(trimmed), &text); err == nil {
		return &wireError{Message: text}
	}
	return &wireError{Message: trimmed}
}

// httpStatusPattern extracts the upstream HTTP status a gateway embeds in an
// error message (for example "HTTP 503").
//
// httpStatusPattern 提取网关嵌在错误消息里的上游 HTTP 状态（如 "HTTP 503"）。
var httpStatusPattern = regexp.MustCompile(`(?i)HTTP\s+([0-9]{3})`)

// toModelError maps a wire error payload onto the shared model error contract.
// The provider's original message is preserved verbatim; retryability is
// classified from explicit status/code first, then error type, then a status
// embedded in the message.
//
// toModelError 把线错误载荷映射到共享模型错误契约。提供方原始消息原样保留；
// 可重试性先按显式 status/code，再按错误 type，最后按消息中内嵌的 HTTP 状态判断。
func (e *wireError) toModelError(modelName string) *model.ModelError {
	message := strings.TrimSpace(e.Message)
	if message == "" {
		message = strings.TrimSpace(e.Type)
	}
	if message == "" {
		message = "upstream stream error"
	}
	return &model.ModelError{
		Code:      model.CodeModelError,
		Model:     modelName,
		Message:   message,
		Retryable: e.retryable(),
	}
}

func (e *wireError) retryable() bool {
	if status, ok := e.status(); ok {
		return transport.RetryableStatus(status)
	}
	switch strings.ToLower(strings.TrimSpace(e.Type)) {
	case "api_error", "server_error", "overloaded_error", "rate_limit_error", "service_unavailable_error", "timeout_error":
		return true
	}
	return false
}

func (e *wireError) status() (int, bool) {
	if n, ok := parseStatusValue(e.Status); ok && n >= 400 && n < 600 {
		return n, true
	}
	if n, ok := parseStatusValue(e.Code); ok && n >= 400 && n < 600 {
		return n, true
	}
	if m := httpStatusPattern.FindStringSubmatch(e.Message); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n, true
		}
	}
	return 0, false
}

func parseStatusValue(raw json.RawMessage) (int, bool) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return 0, false
	}
	n, err := strconv.Atoi(strings.Trim(text, `"`))
	if err != nil {
		return 0, false
	}
	return n, true
}

// finish marks the stream complete and closes Done.
// finish 标记流完成并关闭 Done。
func (r *streamReader) finish() {
	r.doneOnce.Do(func() { close(r.doneCh) })
}

// Close releases the response body and marks the stream complete.
// Close 释放响应体并标记流完成。
func (r *streamReader) Close() error {
	r.finish()
	return r.body.Close()
}

// Done returns a channel closed when the stream ends or is closed.
// Done 返回在流结束或被关闭时关闭的 channel。
func (r *streamReader) Done() <-chan struct{} { return r.doneCh }
