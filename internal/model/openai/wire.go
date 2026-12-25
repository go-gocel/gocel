package openai

import (
	"encoding/json"
	"github.com/go-gocel/gocel/model"
)

// This file is the OpenAI Chat Completions wire format and its two-way mapping
// onto the framework's canonical protocol types. It owns every OpenAI-specific
// field name; nothing here leaks past the dialect boundary.
//
// 本文件是 OpenAI Chat Completions 的线格式及其与框架规范 protocol 类型的双向
// 映射。它持有全部 OpenAI 专有字段名；此处没有任何内容越过方言边界。

// ── request ─────────────────────────────────────────────────────────────

// chatRequest is one POST /chat/completions body. Fields are pointers/omitempty
// so an unset generation option is absent rather than sent as a zero value the
// endpoint would interpret as "temperature 0".
//
// chatRequest 是一个 POST /chat/completions 请求体。字段用指针/omitempty，使未
// 设置的生成参数缺席，而非以零值发送——后者会被端点解释为「temperature 0」。
type chatRequest struct {
	Model            string          `json:"model"`
	Messages         []wireMessage   `json:"messages"`
	Tools            []wireTool      `json:"tools,omitempty"`
	ToolChoice       string          `json:"tool_choice,omitempty"`
	Temperature      *float64        `json:"temperature,omitempty"`
	TopP             *float64        `json:"top_p,omitempty"`
	MaxTokens        int             `json:"max_tokens,omitempty"`
	Stop             []string        `json:"stop,omitempty"`
	Stream           bool            `json:"stream,omitempty"`
	StreamOptions    *streamOptions  `json:"stream_options,omitempty"`
	ResponseFormat   *wireRespFormat `json:"response_format,omitempty"`
	ParallelToolCall *bool           `json:"parallel_tool_calls,omitempty"`
	User             string          `json:"user,omitempty"`
}

// streamOptions asks the endpoint to deliver token usage in the final chunk.
// Without it an OpenAI stream reports no usage at all.
//
// streamOptions 请求端点在最后分片交付 token 用量。没有它，OpenAI 的流完全不报
// 用量。
type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// wireRespFormat is the response_format object.
// wireRespFormat 是 response_format 对象。
type wireRespFormat struct {
	Type       string          `json:"type"`
	JSONSchema json.RawMessage `json:"json_schema,omitempty"`
}

// wireMessage is one message on the wire. Content is `any` because OpenAI
// distinguishes a plain string from an array of content parts — the same
// struct serves both without a second type.
//
// wireMessage 是线上的一条消息。Content 用 `any`，因为 OpenAI 区分纯字符串与内容
// 片段数组——同一结构服务两者，无需第二个类型。
type wireMessage struct {
	Role             string     `json:"role"`
	Content          any        `json:"content"`
	ReasoningContent string     `json:"reasoning_content,omitempty"`
	Name             string     `json:"name,omitempty"`
	ToolCalls        []wireCall `json:"tool_calls,omitempty"`
	ToolCallID       string     `json:"tool_call_id,omitempty"`
}

// wireTextPart is a text content part.
// wireTextPart 是文本内容片段。
type wireTextPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// wireImagePart is an image_url content part.
// wireImagePart 是 image_url 内容片段。
type wireImagePart struct {
	Type     string      `json:"type"`
	ImageURL wireImgData `json:"image_url"`
}

// wireImgData is the image_url payload: a URL or a data: URI, plus the
// provider's detail hint.
// wireImgData 是 image_url 载荷：URL 或 data: URI，外加提供方的 detail 提示。
type wireImgData struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

// wireCall is one tool call requested by the model.
// wireCall 是模型请求的一次工具调用。
type wireCall struct {
	Index    *int         `json:"index,omitempty"`
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type,omitempty"`
	Function wireFunction `json:"function"`
}

// wireFunction carries the tool name and its JSON-string arguments. OpenAI
// sends arguments as a string even though they encode an object; the canonical
// Call keeps the same string shape so no re-encoding is needed.
//
// wireFunction 携带工具名与 JSON 字符串形式的参数。OpenAI 以字符串发送参数
// （尽管其编码的是对象）；规范 Call 保持同样的字符串形态，故无需再编码。
type wireFunction struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// wireTool is one entry of the tools array.
// wireTool 是 tools 数组的一项。
type wireTool struct {
	Type     string   `json:"type"`
	Function wireSpec `json:"function"`
}

// wireSpec is a tool's declared schema.
// wireSpec 是工具声明的模式。
type wireSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

// ── response ────────────────────────────────────────────────────────────

// chatResponse is one non-streaming completion.
// chatResponse 是一次非流式补全。
type chatResponse struct {
	Choices []struct {
		Message      wireMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
	Usage *wireUsage      `json:"usage,omitempty"`
	Error json.RawMessage `json:"error,omitempty"`
}

// wireError is an OpenAI-compatible error payload. Gateways often wrap an
// upstream HTTP failure (for example "HTTP 503") inside an HTTP 200 body or an
// SSE frame; message and type are the fields they reliably send, while code
// and status vary across compatible implementations.
//
// wireError 是 OpenAI 兼容错误载荷。网关常把上游 HTTP 失败（如 "HTTP 503"）
// 包在 HTTP 200 响应体或 SSE 帧里；message 与 type 是稳定字段，code/status 在
// 兼容实现间不统一。
type wireError struct {
	Message string          `json:"message"`
	Type    string          `json:"type"`
	Code    json.RawMessage `json:"code,omitempty"`
	Status  json.RawMessage `json:"status,omitempty"`
}

// streamChunk is one SSE frame of a streaming completion. A chunk may carry
// only content, only a tool-call delta, only a finish reason, or only usage —
// every field is independently optional.
//
// streamChunk 是流式补全的一个 SSE 帧。一个分片可能只携带内容、只携带工具调用
// 增量、只携带结束原因或只携带用量——每个字段都独立可选。
type streamChunk struct {
	Choices []struct {
		Delta        wireMessage `json:"delta"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
	Usage *wireUsage      `json:"usage,omitempty"`
	Error json.RawMessage `json:"error,omitempty"`
}

// wireUsage is the provider's token report.
//
// wireUsage 是提供方的 token 报告。
type wireUsage struct {
	PromptTokens        int              `json:"prompt_tokens"`
	CompletionTokens    int              `json:"completion_tokens"`
	TotalTokens         int              `json:"total_tokens"`
	PromptTokensDetails *wireTokenDetail `json:"prompt_tokens_details,omitempty"`
}

// wireTokenDetail carries the optional per-category breakdown. Only the cached
// count is consumed; the rest exists for the provider's own use and is ignored.
//
// wireTokenDetail 携带可选的分类明细。只消费缓存计数；其余字段供提供方自用，此处忽略。
type wireTokenDetail struct {
	CachedTokens int `json:"cached_tokens"`
}

// toProtocol maps the provider's usage, or nil when none was reported.
//
// OpenAI reports cached prompt tokens as a subset of prompt_tokens, so the
// uncached prompt is the difference. Handing PromptTokens through unchanged
// would double-count the cached part in PromptTotal and deflate the hit rate.
//
// toProtocol 映射提供方用量；未报告时为 nil。
//
// OpenAI 把缓存命中的提示 token 报为 prompt_tokens 的子集，故未缓存的提示为两者之差。
// 原样透传 PromptTokens 会让 PromptTotal 重复计入缓存部分，从而压低命中率。
func (u *wireUsage) toProtocol() *model.TokenUsage {
	if u == nil {
		return nil
	}
	cached := 0
	if u.PromptTokensDetails != nil {
		cached = u.PromptTokensDetails.CachedTokens
	}
	uncached := u.PromptTokens - cached
	if uncached < 0 {
		uncached = 0
	}
	return &model.TokenUsage{
		PromptTokens:     uncached,
		CompletionTokens: u.CompletionTokens,
		TotalTokens:      u.TotalTokens,
		CacheReadTokens:  cached,
	}
}

// toProtocol maps an assistant wire message onto the canonical message.
// toProtocol 把 assistant 线消息映射为规范消息。
func (m wireMessage) toProtocol() *model.Message {
	msg := &model.Message{
		Role:             model.RoleAssistant,
		ReasoningContent: m.ReasoningContent,
	}
	if s, ok := m.Content.(string); ok {
		msg.Content = s
	}
	for _, tc := range m.ToolCalls {
		call := model.Call{
			ID:   tc.ID,
			Type: tc.Type,
			Function: model.ToolCallFunction{
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
			},
			Index: tc.Index,
		}
		if tc.Type == "" {
			call.Type = callTypeFunction
		}
		msg.ToolCalls = append(msg.ToolCalls, call)
	}
	return msg
}

// callTypeFunction is the only wire call type the endpoint serves.
// callTypeFunction 是端点提供的唯一线调用类型。
const callTypeFunction = "function"

// toWire maps a canonical message onto the wire. A message carrying content
// parts becomes a parts array (multimodal); otherwise the text form is sent.
// Non-text parts the dialect cannot carry are announced as text markers rather
// than dropped silently, so the model sees that something was omitted.
//
// toWire 把规范消息映射到线上。携带内容片段的消息成为片段数组（多模态）；否则发送
// 文本形态。方言无法承载的非文本片段以文本标记声明，而非静默丢弃，使模型看到有
// 内容被省略。
func toWire(m *model.Message) wireMessage {
	w := wireMessage{
		Role:             string(m.Role),
		ReasoningContent: m.ReasoningContent,
		ToolCallID:       m.ToolCallID,
		Name:             m.ToolName,
	}
	if len(m.ContentParts) > 0 {
		w.Content = toWireParts(m.ContentParts)
	} else {
		w.Content = m.Content
	}
	for _, tc := range m.ToolCalls {
		w.ToolCalls = append(w.ToolCalls, wireCall{
			ID:       tc.ID,
			Type:     tc.Type,
			Function: wireFunction{Name: tc.Function.Name, Arguments: tc.Function.Arguments},
		})
	}
	return w
}

// toWireParts maps canonical content parts onto the wire array.
// toWireParts 把规范内容片段映射到线数组。
func toWireParts(parts []model.ContentPart) []any {
	out := make([]any, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case model.ContentTypeText:
			out = append(out, wireTextPart{Type: "text", Text: p.Text})
		case model.ContentTypeImageURL:
			out = append(out, wireImagePart{
				Type:     "image_url",
				ImageURL: wireImgData{URL: p.ImageURL},
			})
		case model.ContentTypeImageData:
			if p.ImageData == nil {
				continue
			}
			out = append(out, wireImagePart{
				Type: "image_url",
				ImageURL: wireImgData{
					URL:    dataURI(p.ImageData.MIMEType, p.ImageData.Data),
					Detail: p.ImageData.Detail,
				},
			})
		default:
			out = append(out, wireTextPart{
				Type: "text",
				Text: "[" + string(p.Type) + " content omitted by the openai provider]",
			})
		}
	}
	return out
}

// dataURI renders base64 data as a data: URI, the form OpenAI accepts for an
// inline image.
// dataURI 把 base64 数据渲染为 data: URI，即 OpenAI 接受的內联图片形态。
func dataURI(mimeType, data string) string {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + mimeType + ";base64," + data
}

// toWireTools maps the turn's tool infos onto the wire tools array.
// toWireTools 把本轮的工具信息映射到线 tools 数组。
func toWireTools(tools []*model.ToolInfo) []wireTool {
	if len(tools) == 0 {
		return nil
	}
	out := make([]wireTool, 0, len(tools))
	for _, t := range tools {
		out = append(out, wireTool{
			Type: callTypeFunction,
			Function: wireSpec{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		})
	}
	return out
}

// toWireResponseFormat maps the canonical response format onto the wire.
// toWireResponseFormat 把规范响应格式映射到线上。
func toWireResponseFormat(f *model.ResponseFormat) *wireRespFormat {
	if f == nil || f.Type == "" {
		return nil
	}
	if f.Type == "json_schema" && len(f.Schema) > 0 {
		// OpenAI nests the schema under json_schema.schema; the canonical form
		// carries the schema directly, so it is wrapped here.
		//
		// OpenAI 把 schema 嵌在 json_schema.schema 下；规范形态直接携带 schema，
		// 故在此包裹。
		wrapped, err := json.Marshal(map[string]any{
			"name":   "response",
			"schema": json.RawMessage(f.Schema),
		})
		if err != nil {
			return &wireRespFormat{Type: f.Type}
		}
		return &wireRespFormat{Type: f.Type, JSONSchema: wrapped}
	}
	return &wireRespFormat{Type: f.Type}
}
