package anthropic

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-gocel/gocel/builtin/model/transport"
	"github.com/go-gocel/gocel/protocol"
)

// defaultPath is the Messages endpoint appended to BaseURL.
// defaultPath 是追加到 BaseURL 的 Messages 端点。
const defaultPath = "/messages"

// defaultVersion is the API version header value. It is required on every
// request; without it the endpoint rejects the call.
//
// defaultVersion 是 API 版本头的值。每个请求都必须带上它；缺失会被端点拒绝。
const defaultVersion = "2023-06-01"

// defaultMaxTokens is the output budget sent when the caller sets none.
// Anthropic requires max_tokens, so "unspecified" cannot be expressed by
// omitting it — a positive default is the only legal encoding.
//
// defaultMaxTokens 是调用方未设置时发送的输出预算。Anthropic 要求 max_tokens，
// 故「未指定」无法用省略表达——正值默认是唯一合法的编码。
const defaultMaxTokens = 4096

// Config is the Anthropic Messages API configuration.
// Config 是 Anthropic Messages API 配置。
type Config struct {
	// BaseURL is the API root, e.g. https://api.anthropic.com/v1. Required.
	// BaseURL 是 API 根，如 https://api.anthropic.com/v1。必填。
	BaseURL string

	// Model is the model identifier. Required.
	// Model 是模型标识。必填。
	Model string

	// APIKey is the x-api-key credential. Required.
	// APIKey 是 x-api-key 凭据。必填。
	APIKey string

	// Version overrides the anthropic-version header. Empty uses
	// DefaultVersion.
	//
	// Version 覆盖 anthropic-version 头。为空使用 DefaultVersion。
	Version string

	// Path overrides the endpoint path. Empty uses /messages.
	// Path 覆盖端点路径。为空使用 /messages。
	Path string

	// Query is appended to every request URL.
	// Query 追加到每个请求 URL。
	Query map[string]string

	// Headers are sent on every request (proxy requirements, beta flags).
	// Headers 随每个请求发送（代理要求、beta 标记）。
	Headers map[string]string

	// Timeout bounds one non-streaming request; zero uses the transport
	// default.
	//
	// Timeout 限定一次非流式请求；零值使用传输默认值。
	Timeout time.Duration

	// HTTPClient overrides the HTTP client.
	// HTTPClient 覆盖 HTTP 客户端。
	HTTPClient *http.Client

	// MaxRetries is the retry budget for retryable failures; zero uses the
	// transport default, negative disables retrying.
	//
	// MaxRetries 是可重试失败的重试预算；零值使用传输默认值，负值关闭重试。
	MaxRetries int

	// ContextWindow is the model's token window for this deployment, or 0 when
	// unknown.
	//
	// ContextWindow 是本部署模型的 token 窗口，未知时为 0。
	ContextWindow int
}

// DefaultVersion is the anthropic-version this adapter sends when Config does
// not override it.
//
// DefaultVersion 是本适配器在 Config 未覆盖时发送的 anthropic-version。
const DefaultVersion = defaultVersion

// Provider is an Anthropic protocol.ChatModel.
// Provider 是 Anthropic 的 protocol.ChatModel。
type Provider struct {
	cfg Config
	tr  *transport.Transport
}

var (
	_ protocol.ChatModel       = (*Provider)(nil)
	_ protocol.ContextWindower = (*Provider)(nil)
)

// New builds the provider, validating at the entry: everything downstream
// assumes a usable configuration.
//
// New 构建提供方，并在入口校验：下游一律假设配置可用。
func New(cfg Config) (*Provider, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, errors.New("anthropic: Config.BaseURL is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("anthropic: Config.Model is required")
	}
	if cfg.APIKey == "" {
		return nil, errors.New("anthropic: Config.APIKey is required")
	}
	headers := make(map[string]string, len(cfg.Headers)+1)
	for k, v := range cfg.Headers {
		headers[k] = v
	}
	version := cfg.Version
	if version == "" {
		version = defaultVersion
	}
	headers["anthropic-version"] = version
	path := cfg.Path
	if path == "" {
		path = defaultPath
	}
	return &Provider{
		cfg: cfg,
		tr: transport.NewTransport(transport.TransportConfig{
			BaseURL:    cfg.BaseURL,
			Path:       path,
			Query:      cfg.Query,
			Headers:    headers,
			Timeout:    cfg.Timeout,
			HTTPClient: cfg.HTTPClient,
			MaxRetries: cfg.MaxRetries,
			Model:      cfg.Model,
			// Anthropic authenticates with x-api-key, not a bearer token, so
			// the transport's APIKey slot stays empty and the header carries it.
			//
			// Anthropic 用 x-api-key 而非 bearer 令牌鉴权，故传输的 APIKey 槽位
			// 留空，由头携带。
			AuthHeader: "x-api-key",
			AuthValue:  cfg.APIKey,
		}),
	}, nil
}

// ContextWindow returns the configured token window, or 0 when unknown.
// ContextWindow 返回配置的 token 窗口，未知时为 0。
func (p *Provider) ContextWindow() int { return p.cfg.ContextWindow }

// CountTokens reports the count as unknown: the Messages API exposes no
// token-counting endpoint, so 0 means "this provider does not know" rather than
// a fabricated number.
//
// CountTokens 把计数报告为未知：Messages API 不提供 token 计数端点，故 0 表示
// 「本提供方不知道」，而非编造的数字。
// Name returns the provider's model identifier.
// Name 返回提供方的模型标识。
func (p *Provider) Name() string { return p.cfg.Model }

func (p *Provider) CountTokens(context.Context, []*protocol.Message, ...protocol.GenOption) (int, error) {
	return 0, nil
}

// Generate performs one Messages call.
// Generate 执行一次 Messages 调用。
func (p *Provider) Generate(ctx context.Context, msgs []*protocol.Message, opts ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	body, err := p.encode(msgs, opts, false)
	if err != nil {
		return nil, nil, err
	}
	raw, _, err := p.tr.Do(ctx, http.MethodPost, "", nil, body)
	if err != nil {
		return nil, nil, err
	}
	var out messagesResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, nil, fmt.Errorf("anthropic: decode response: %w", err)
	}
	return out.toProtocol(), out.Usage.toProtocol(), nil
}

// Stream performs one streaming Messages call.
// Stream 执行一次流式 Messages 调用。
func (p *Provider) Stream(ctx context.Context, msgs []*protocol.Message, opts ...protocol.GenOption) (protocol.StreamReader, error) {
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

// encode builds the request body. It lifts the system prompt out of the message
// list and applies the required max_tokens default.
//
// encode 构建请求体。它把 system 提示从消息列表中抽出，并施加必需的 max_tokens
// 默认值。
func (p *Provider) encode(msgs []*protocol.Message, opts []protocol.GenOption, stream bool) ([]byte, error) {
	var gen protocol.GenConfig
	gen.Apply(opts)

	system, wire := toWireMessages(msgs)
	req := messagesRequest{
		Model:    p.cfg.Model,
		System:   system,
		Messages: wire,
		Tools:    toWireTools(gen.Tools),
		Stream:   stream,
	}
	// max_tokens is mandatory: omit it and the request is rejected, so an
	// unset budget becomes the default rather than an absent field.
	//
	// max_tokens 是必填的：省略它请求即被拒，故未设置的预算变为默认值，而非
	// 缺席字段。
	req.MaxTokens = gen.MaxTokens
	if req.MaxTokens <= 0 {
		req.MaxTokens = defaultMaxTokens
	}
	if gen.Temperature != 0 {
		v := float64(gen.Temperature)
		req.Temperature = &v
	}
	if gen.TopP != 0 {
		v := float64(gen.TopP)
		req.TopP = &v
	}
	if len(gen.Stop) > 0 {
		req.StopSequences = gen.Stop
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("anthropic: encode request: %w", err)
	}
	return body, nil
}

// ── wire ────────────────────────────────────────────────────────────────

// messagesRequest is one POST /messages body.
// messagesRequest 是一个 POST /messages 请求体。
type messagesRequest struct {
	Model         string        `json:"model"`
	Messages      []wireMessage `json:"messages"`
	System        string        `json:"system,omitempty"`
	MaxTokens     int           `json:"max_tokens"`
	Temperature   *float64      `json:"temperature,omitempty"`
	TopP          *float64      `json:"top_p,omitempty"`
	StopSequences []string      `json:"stop_sequences,omitempty"`
	Tools         []wireTool    `json:"tools,omitempty"`
	Stream        bool          `json:"stream,omitempty"`
}

// wireMessage is one entry of the messages array. Content is always blocks:
// Anthropic has no plain-string content form on the request side.
//
// wireMessage 是 messages 数组的一项。Content 一律是块：Anthropic 的请求侧没有
// 纯字符串内容形态。
type wireMessage struct {
	Role    string     `json:"role"`
	Content []wirePart `json:"content"`
}

// wirePart is one content block, in either direction. A single struct covers
// every block type because the fields are disjoint and omitted when unused.
//
// wirePart 是一个内容块，双向通用。单一结构可覆盖所有块类型，因为字段互斥且
// 未用时省略。
type wirePart struct {
	Type string `json:"type"`

	// text
	Text string `json:"text,omitempty"`

	// image
	Source *wireSource `json:"source,omitempty"`

	// tool_use (assistant requesting a call)
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// tool_result (user returning a result)
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`

	// thinking (assistant reasoning)
	Thinking string `json:"thinking,omitempty"`
}

// wireSource is an image's source: a URL or base64 data.
// wireSource 是图片的来源：URL 或 base64 数据。
type wireSource struct {
	Type      string `json:"type"`
	URL       string `json:"url,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
}

// wireTool is one entry of the tools array. Anthropic declares tools flat:
// name, description and input_schema at the top level.
//
// wireTool 是 tools 数组的一项。Anthropic 平铺声明工具：name、description 与
// input_schema 都在顶层。
type wireTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"input_schema"`
}

// messagesResponse is one non-streaming reply.
// messagesResponse 是一次非流式回复。
type messagesResponse struct {
	Content    []wirePart `json:"content"`
	StopReason string     `json:"stop_reason"`
	Usage      wireUsage  `json:"usage"`
}

// wireUsage is the provider's token report. Anthropic reports input and output
// separately with no total, so the total is derived here — one place, not every
// caller.
//
// wireUsage 是提供方的 token 报告。Anthropic 分开报告输入与输出且不给总数，故
// 总数在此派生——一处，而非每个调用方。
type wireUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
}

// toProtocol maps the usage, or nil when nothing was reported.
//
// Anthropic's input_tokens excludes cached prompt tokens, which is exactly the
// convention protocol.TokenUsage documents, so the two cache counts pass
// through unchanged.
//
// toProtocol 映射用量；未报告任何内容时为 nil。
//
// Anthropic 的 input_tokens 不含缓存的提示 token，正合 protocol.TokenUsage 所声明的
// 口径，故两个缓存计数原样透传。
func (u *wireUsage) toProtocol() *protocol.TokenUsage {
	if u == nil || (u.InputTokens == 0 && u.OutputTokens == 0) {
		return nil
	}
	return &protocol.TokenUsage{
		PromptTokens:     u.InputTokens,
		CompletionTokens: u.OutputTokens,
		TotalTokens:      u.InputTokens + u.OutputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens,
		CacheReadTokens:  u.CacheReadInputTokens,
		CacheWriteTokens: u.CacheCreationInputTokens,
	}
}

// toProtocol maps a reply onto the canonical message: text accumulates, tool_use
// blocks become calls with object input re-encoded to the canonical JSON string.
//
// toProtocol 把回复映射为规范消息：文本累积，tool_use 块变为调用，其对象 input
// 重新编码为规范的 JSON 字符串。
func (r *messagesResponse) toProtocol() *protocol.Message {
	msg := &protocol.Message{Role: protocol.RoleAssistant}
	var text, thinking strings.Builder
	for _, part := range r.Content {
		switch part.Type {
		case "text":
			text.WriteString(part.Text)
		case "thinking":
			thinking.WriteString(part.Thinking)
		case "tool_use":
			msg.ToolCalls = append(msg.ToolCalls, protocol.Call{
				ID:   part.ID,
				Type: "function",
				Function: protocol.ToolCallFunction{
					Name:      part.Name,
					Arguments: rawToString(part.Input),
				},
			})
		}
	}
	msg.Content = text.String()
	msg.ReasoningContent = thinking.String()
	return msg
}

// rawToString renders an object as the canonical JSON-string arguments.
// rawToString 把对象渲染为规范的 JSON 字符串参数。
func rawToString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}

// toWireMessages splits the canonical transcript into the top-level system
// string and the messages array, translating roles and content blocks.
//
// Anthropic has three roles (user, assistant) plus a top-level system; the
// canonical tool role maps onto a user message carrying a tool_result block,
// because a tool result IS user-side input to the next assistant turn.
//
// toWireMessages 把规范轨迹拆成顶层 system 字符串与 messages 数组，翻译角色与
// 内容块。
//
// Anthropic 只有 user、assistant 两个消息角色，外加顶层 system；规范 tool 角色
// 映射为携带 tool_result 块的 user 消息，因为工具结果确实是下一轮 assistant 的
// 用户侧输入。
func toWireMessages(msgs []*protocol.Message) (system string, out []wireMessage) {
	var sys []string
	for _, m := range msgs {
		if m == nil {
			continue
		}
		if m.Role == protocol.RoleSystem {
			if m.Content != "" {
				sys = append(sys, m.Content)
			}
			continue
		}
		switch m.Role {
		case protocol.RoleTool:
			out = append(out, wireMessage{
				Role: "user",
				Content: []wirePart{{
					Type:      "tool_result",
					ToolUseID: m.ToolCallID,
					Content:   m.Content,
				}},
			})
		case protocol.RoleAssistant:
			out = append(out, wireMessage{Role: "assistant", Content: assistantParts(m)})
		default:
			out = append(out, wireMessage{Role: "user", Content: userParts(m)})
		}
	}
	return strings.Join(sys, "\n\n"), out
}

// assistantParts maps an assistant turn: reasoning, text, then tool_use blocks.
// assistantParts 映射 assistant 轮次：推理、文本，随后 tool_use 块。
func assistantParts(m *protocol.Message) []wirePart {
	parts := make([]wirePart, 0, len(m.ToolCalls)+2)
	if m.ReasoningContent != "" {
		parts = append(parts, wirePart{Type: "thinking", Thinking: m.ReasoningContent})
	}
	if m.Content != "" {
		parts = append(parts, wirePart{Type: "text", Text: m.Content})
	}
	for _, tc := range m.ToolCalls {
		parts = append(parts, wirePart{
			Type:  "tool_use",
			ID:    tc.ID,
			Name:  tc.Function.Name,
			Input: stringToRaw(tc.Function.Arguments),
		})
	}
	return parts
}

// userParts maps a user turn, including multimodal content parts.
// userParts 映射 user 轮次，含多模态内容片段。
func userParts(m *protocol.Message) []wirePart {
	if len(m.ContentParts) == 0 {
		return []wirePart{{Type: "text", Text: m.Content}}
	}
	parts := make([]wirePart, 0, len(m.ContentParts))
	for _, p := range m.ContentParts {
		switch p.Type {
		case protocol.ContentTypeText:
			parts = append(parts, wirePart{Type: "text", Text: p.Text})
		case protocol.ContentTypeImageURL:
			parts = append(parts, wirePart{Type: "image", Source: &wireSource{
				Type: "url", URL: p.ImageURL,
			}})
		case protocol.ContentTypeImageData:
			if p.ImageData == nil {
				continue
			}
			parts = append(parts, wirePart{Type: "image", Source: &wireSource{
				Type:      "base64",
				MediaType: p.ImageData.MIMEType,
				Data:      p.ImageData.Data,
			}})
		default:
			parts = append(parts, wirePart{
				Type: "text",
				Text: "[" + string(p.Type) + " content omitted by the anthropic provider]",
			})
		}
	}
	return parts
}

// stringToRaw turns the canonical JSON-string arguments into the object form
// Anthropic expects. Arguments that are not valid JSON are wrapped as a single
// field rather than sent as an invalid object, so the endpoint sees what the
// tool returned instead of rejecting the turn.
//
// stringToRaw 把规范的 JSON 字符串参数转为 Anthropic 期望的对象形态。不是合法
// JSON 的参数被包成单字段，而非作为非法对象发送，使端点看到工具实际返回的内容，
// 而不是拒绝整轮。
func stringToRaw(args string) json.RawMessage {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return json.RawMessage("{}")
	}
	if json.Valid([]byte(trimmed)) {
		return json.RawMessage(trimmed)
	}
	wrapped, err := json.Marshal(map[string]string{"input": args})
	if err != nil {
		return json.RawMessage("{}")
	}
	return wrapped
}

// toWireTools maps the turn's tool infos onto the flat wire form.
// toWireTools 把本轮的工具信息映射到平铺的线形态。
func toWireTools(tools []*protocol.ToolInfo) []wireTool {
	if len(tools) == 0 {
		return nil
	}
	out := make([]wireTool, 0, len(tools))
	for _, t := range tools {
		schema := t.Parameters
		if schema == nil {
			schema = map[string]any{"type": "object"}
		}
		out = append(out, wireTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: schema,
		})
	}
	return out
}

// ── stream ──────────────────────────────────────────────────────────────

// streamReader decodes Anthropic's named SSE events into canonical messages.
// Unlike OpenAI, every frame names its delta type, so the event name — not the
// payload alone — determines the mapping.
//
// streamReader 把 Anthropic 的具名 SSE 事件解码为规范消息。与 OpenAI 不同，每帧
// 都命名其增量类型，故由事件名（而非仅载荷）决定映射。
type streamReader struct {
	body  io.ReadCloser
	lines *bufio.Reader
	model string

	doneCh   chan struct{}
	doneOnce sync.Once
}

var _ protocol.StreamReader = (*streamReader)(nil)

// newStreamReader wraps an open body, creating every field a caller can observe.
// newStreamReader 包裹打开的响应体，创建调用方可观察的每个字段。
func newStreamReader(body io.ReadCloser, model string) *streamReader {
	return &streamReader{
		body:   body,
		lines:  bufio.NewReaderSize(body, 64*1024),
		model:  model,
		doneCh: make(chan struct{}),
	}
}

// Recv returns the next chunk, or io.EOF at message_stop or the body's end.
// Recv 返回下一个分片；在 message_stop 或响应体结束时返回 io.EOF。
func (r *streamReader) Recv() (*protocol.Message, error) {
	for {
		event, data, err := r.nextFrame()
		if err != nil {
			if errors.Is(err, io.EOF) {
				r.finish()
			}
			return nil, err
		}
		if data == "" {
			continue
		}
		msg, done, err := r.decode(event, data)
		if err != nil {
			r.finish()
			return nil, err
		}
		if done {
			r.finish()
			return nil, io.EOF
		}
		if msg != nil {
			return msg, nil
		}
	}
}

// decode maps one named event onto a canonical chunk. done reports the end of
// the generation; a nil message with done=false means the frame carried nothing
// the caller needs.
//
// decode 把一个具名事件映射为规范分片。done 报告生成结束；msg 为 nil 且
// done=false 表示该帧不携带调用方所需内容。
func (r *streamReader) decode(event, data string) (msg *protocol.Message, done bool, err error) {
	var frame streamEvent
	if err := json.Unmarshal([]byte(data), &frame); err != nil {
		return nil, false, fmt.Errorf("anthropic: decode stream frame: %w", err)
	}
	switch frame.Type {
	case "message_stop":
		return nil, true, nil

	case "error":
		return nil, false, &protocol.ModelError{
			Code:    protocol.CodeModelError,
			Model:   r.model,
			Message: frame.Error.Message,
			// An in-stream overload is transient; a mid-stream failure is not
			// replayed (the transport does not retry an open stream), so this
			// flag informs the caller's own policy rather than triggering a
			// retry here.
			//
			// 流内过载是瞬时的；流中途失败不会被重放（传输不重试已打开的流），
			// 故此标记服务于调用方自己的策略，而非在此触发重试。
			Retryable: frame.Error.Type == "overloaded_error",
		}

	case "message_start":
		if u := frame.Message.Usage.toProtocol(); u != nil {
			return &protocol.Message{
				Role: protocol.RoleAssistant,
				Meta: map[string]any{protocol.MetaUsage: u},
			}, false, nil
		}
		return nil, false, nil

	case "message_delta":
		// The closing usage carries only output tokens; input arrived on
		// message_start. Reporting it as an increment keeps the collector's
		// last-write-wins rule correct for both halves.
		//
		// 收尾用量只携带输出 token；输入在 message_start 到达。以增量报告它，使
		// 收集器的后写覆盖规则对两半都正确。
		if u := frame.Usage.toProtocol(); u != nil {
			return &protocol.Message{
				Role: protocol.RoleAssistant,
				Meta: map[string]any{protocol.MetaUsage: u},
			}, false, nil
		}
		return nil, false, nil

	case "content_block_start":
		block := frame.ContentBlock
		if block.Type == "tool_use" {
			return &protocol.Message{
				Role: protocol.RoleAssistant,
				ToolCalls: []protocol.Call{{
					ID:       block.ID,
					Type:     "function",
					Function: protocol.ToolCallFunction{Name: block.Name},
					Index:    intPtr(frame.Index),
				}},
			}, false, nil
		}
		return nil, false, nil

	case "content_block_delta":
		return deltaMessage(frame), false, nil
	}
	return nil, false, nil
}

// deltaMessage maps a content_block_delta onto a chunk.
// deltaMessage 把 content_block_delta 映射为分片。
func deltaMessage(frame streamEvent) *protocol.Message {
	d := frame.Delta
	switch d.Type {
	case "text_delta":
		if d.Text == "" {
			return nil
		}
		return &protocol.Message{Role: protocol.RoleAssistant, Content: d.Text}
	case "thinking_delta":
		if d.Thinking == "" {
			return nil
		}
		return &protocol.Message{Role: protocol.RoleAssistant, ReasoningContent: d.Thinking}
	case "input_json_delta":
		if d.PartialJSON == "" {
			return nil
		}
		// Argument fragments are delivered piecemeal; the engine concatenates
		// them by index, the same convention the OpenAI dialect follows.
		//
		// 参数片段逐块交付；引擎按索引拼接，与 OpenAI 方言遵循同一约定。
		return &protocol.Message{
			Role: protocol.RoleAssistant,
			ToolCalls: []protocol.Call{{
				Type:     "function",
				Function: protocol.ToolCallFunction{Arguments: d.PartialJSON},
				Index:    intPtr(frame.Index),
			}},
		}
	}
	return nil
}

// streamEvent is one SSE frame. Every event type shares one struct for the same
// reason the request blocks do: the fields are disjoint.
//
// streamEvent 是一个 SSE 帧。每种事件类型共用一个结构，理由与请求块相同：字段
// 互斥。
type streamEvent struct {
	Type         string                    `json:"type"`
	Index        int                       `json:"index"`
	Message      struct{ Usage wireUsage } `json:"message"`
	Usage        wireUsage                 `json:"usage"`
	ContentBlock wirePart                  `json:"content_block"`
	Delta        struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		PartialJSON string `json:"partial_json"`
	} `json:"delta"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// nextFrame returns the next (event, data) pair, io.EOF at the body's end.
// nextFrame 返回下一个 (event, data) 对，响应体结束时返回 io.EOF。
func (r *streamReader) nextFrame() (event, data string, err error) {
	var dataLines []string
	for {
		line, readErr := r.lines.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return "", "", readErr
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		case line == "":
			if len(dataLines) > 0 || event != "" {
				return event, strings.Join(dataLines, "\n"), nil
			}
		}
		if readErr == io.EOF {
			if len(dataLines) > 0 || event != "" {
				return event, strings.Join(dataLines, "\n"), nil
			}
			return "", "", io.EOF
		}
	}
}

// finish marks the stream complete and closes Done.
// finish 标记流完成并关闭 Done。
func (r *streamReader) finish() {
	r.doneOnce.Do(func() { close(r.doneCh) })
}

// Close releases the body and marks the stream complete.
// Close 释放响应体并标记流完成。
func (r *streamReader) Close() error {
	r.finish()
	return r.body.Close()
}

// Done returns a channel closed when the stream ends or is closed.
// Done 返回在流结束或被关闭时关闭的 channel。
func (r *streamReader) Done() <-chan struct{} { return r.doneCh }

// intPtr returns a pointer to v, used for the streaming chunk index.
// intPtr 返回 v 的指针，用于流式分片索引。
func intPtr(v int) *int { return &v }
