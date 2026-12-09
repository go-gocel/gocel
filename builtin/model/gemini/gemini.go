package gemini

import (
	"bufio"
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

// This file is the Google Gemini generateContent wire format and its two-way
// mapping onto the framework's canonical protocol types. Gemini differs from
// both other dialects in ways that cannot be patched over: the model is part of
// the URL, roles are user/model (no assistant), content is always a flat parts
// array, generation parameters are nested under generationConfig, and tool
// results are functionResponse parts rather than a role of their own.
//
// 本文件是 Google Gemini generateContent 的线格式及其与框架规范 protocol 类型的
// 双向映射。Gemini 与另外两个方言的差异无法打补丁掩盖：模型是 URL 的一部分，
// 角色是 user/model（没有 assistant），内容一律是平铺的 parts 数组，生成参数嵌在
// generationConfig 下，工具结果是 functionResponse 片段而非独立角色。

// roleModel is Gemini's name for the assistant role.
// roleModel 是 Gemini 对 assistant 角色的称呼。
const roleModel = "model"

// roleUser is the only other role Gemini defines.
// roleUser 是 Gemini 定义的另一个角色。
const roleUser = "user"

// Config is the Gemini generateContent configuration.
// Config 是 Gemini generateContent 配置。
type Config struct {
	// BaseURL is the API root, e.g. https://generativelanguage.googleapis.com/v1beta.
	// Required.
	//
	// BaseURL 是 API 根，如
	// https://generativelanguage.googleapis.com/v1beta。必填。
	BaseURL string

	// Model is the model identifier embedded in the request path. Required.
	// Model 是嵌入请求路径的模型标识。必填。
	Model string

	// APIKey is the x-goog-api-key credential. Required.
	// APIKey 是 x-goog-api-key 凭据。必填。
	APIKey string

	// APIVersion overrides the API version segment appended to BaseURL (v1,
	// v1beta). Empty means BaseURL already carries it.
	//
	// APIVersion 覆盖追加到 BaseURL 的 API 版本段（v1、v1beta）。为空表示
	// BaseURL 已包含它。
	APIVersion string

	// Query is appended to every request URL.
	// Query 追加到每个请求 URL。
	Query map[string]string

	// Headers are sent on every request.
	// Headers 随每个请求发送。
	Headers map[string]string

	// Timeout bounds one non-streaming request; zero uses the transport default.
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

// Provider is a Gemini protocol.ChatModel.
// Provider 是 Gemini 的 protocol.ChatModel。
type Provider struct {
	cfg Config
	tr  *transport.Transport
}

var (
	_ protocol.ChatModel       = (*Provider)(nil)
	_ protocol.ContextWindower = (*Provider)(nil)
)

// New builds the provider, validating at the entry.
// New 构建提供方，并在入口校验。
func New(cfg Config) (*Provider, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, errors.New("gemini: Config.BaseURL is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("gemini: Config.Model is required")
	}
	if cfg.APIKey == "" {
		return nil, errors.New("gemini: Config.APIKey is required")
	}
	return &Provider{
		cfg: cfg,
		tr: transport.NewTransport(transport.TransportConfig{
			BaseURL:    cfg.BaseURL,
			Headers:    cfg.Headers,
			Query:      cfg.Query,
			Timeout:    cfg.Timeout,
			HTTPClient: cfg.HTTPClient,
			MaxRetries: cfg.MaxRetries,
			Model:      cfg.Model,
			// The key travels in a header, not the query string, so it does not
			// land in access logs and proxy traces.
			//
			// key 经头传递而非查询串，故不会落入访问日志与代理追踪。
			AuthHeader: "x-goog-api-key",
			AuthValue:  cfg.APIKey,
		}),
	}, nil
}

// ContextWindow returns the configured token window, or 0 when unknown.
// ContextWindow 返回配置的 token 窗口，未知时为 0。
func (p *Provider) ContextWindow() int { return p.cfg.ContextWindow }

// modelPath is the per-model method path. Gemini addresses methods as
// /models/{model}:{method}, so the model is a path segment rather than a body
// field.
//
// modelPath 是逐模型方法的路径。Gemini 以 /models/{model}:{method} 寻址方法，
// 故模型是路径段而非请求体字段。
func (p *Provider) modelPath(method string) string {
	base := "/models/" + p.cfg.Model + ":" + method
	if p.cfg.APIVersion != "" {
		return "/" + strings.Trim(p.cfg.APIVersion, "/") + base
	}
	return base
}

// Generate performs one generateContent call.
// Generate 执行一次 generateContent 调用。
func (p *Provider) Generate(ctx context.Context, msgs []*protocol.Message, opts ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	body, err := p.encode(msgs, opts)
	if err != nil {
		return nil, nil, err
	}
	raw, _, err := p.tr.Do(ctx, http.MethodPost, p.modelPath("generateContent"), nil, body)
	if err != nil {
		return nil, nil, err
	}
	var out generateResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, nil, fmt.Errorf("gemini: decode response: %w", err)
	}
	if len(out.Candidates) == 0 {
		return nil, nil, errors.New("gemini: response has no candidates")
	}
	return out.Candidates[0].Content.toProtocol(), out.UsageMetadata.toProtocol(), nil
}

// Stream performs one streamGenerateContent call. Streaming requires the SSE
// form, so the request asks for it explicitly; without it the endpoint returns
// a single JSON array, which cannot be read incrementally.
//
// Stream 执行一次 streamGenerateContent 调用。流式要求 SSE 形态，故请求显式索取；
// 否则端点返回单个 JSON 数组，无法增量读取。
func (p *Provider) Stream(ctx context.Context, msgs []*protocol.Message, opts ...protocol.GenOption) (protocol.StreamReader, error) {
	body, err := p.encode(msgs, opts)
	if err != nil {
		return nil, err
	}
	rc, err := p.tr.DoStream(ctx, p.modelPath("streamGenerateContent")+"?alt=sse", nil, body)
	if err != nil {
		return nil, err
	}
	return newStreamReader(rc, p.cfg.Model), nil
}

// CountTokens reports a real count by calling :countTokens. Unlike the other
// two dialects this endpoint exists, so returning 0 would be a false statement
// about a knowable value; a failed call surfaces rather than being flattened to
// "unknown".
//
// CountTokens 通过调用 :countTokens 报告真实计数。与前两个方言不同，本端点存在，
// 故返回 0 会对一个可知的值作出虚假陈述；调用失败上浮，而非被压平成「未知」。
// Name returns the provider's model identifier.
// Name 返回提供方的模型标识。
func (p *Provider) Name() string { return p.cfg.Model }

func (p *Provider) CountTokens(ctx context.Context, msgs []*protocol.Message, opts ...protocol.GenOption) (int, error) {
	var gen protocol.GenConfig
	gen.Apply(opts)

	req := countRequest{}
	if system, contents := toWireContents(msgs); system != nil {
		req.SystemInstruction = system
		req.Contents = contents
	} else {
		req.Contents = contents
	}
	body, err := json.Marshal(req)
	if err != nil {
		return 0, fmt.Errorf("gemini: encode count request: %w", err)
	}
	raw, _, err := p.tr.Do(ctx, http.MethodPost, p.modelPath("countTokens"), nil, body)
	if err != nil {
		return 0, err
	}
	var out countResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return 0, fmt.Errorf("gemini: decode count response: %w", err)
	}
	return out.TotalTokens, nil
}

// encode builds the generateContent body.
// encode 构建 generateContent 请求体。
func (p *Provider) encode(msgs []*protocol.Message, opts []protocol.GenOption) ([]byte, error) {
	var gen protocol.GenConfig
	gen.Apply(opts)

	system, contents := toWireContents(msgs)
	req := generateRequest{
		Contents: contents,
		Tools:    toWireTools(gen.Tools),
	}
	if system != nil {
		req.SystemInstruction = system
	}

	cfg := &generationConfig{}
	used := false
	if gen.MaxTokens > 0 {
		cfg.MaxOutputTokens = gen.MaxTokens
		used = true
	}
	if gen.Temperature != 0 {
		v := float64(gen.Temperature)
		cfg.Temperature = &v
		used = true
	}
	if gen.TopP != 0 {
		v := float64(gen.TopP)
		cfg.TopP = &v
		used = true
	}
	if len(gen.Stop) > 0 {
		cfg.StopSequences = gen.Stop
		used = true
	}
	if fr := toWireResponseFormat(gen.ResponseFormat); fr != nil {
		cfg.ResponseMimeType = fr.mimeType
		cfg.ResponseSchema = fr.schema
		used = true
	}
	if used {
		req.GenerationConfig = cfg
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("gemini: encode request: %w", err)
	}
	return body, nil
}

// ── wire ────────────────────────────────────────────────────────────────

// generateRequest is one :generateContent body. Note there is no model field:
// the model lives in the URL.
//
// generateRequest 是一个 :generateContent 请求体。注意没有 model 字段：模型在
// URL 中。
type generateRequest struct {
	Contents          []wireContent     `json:"contents"`
	SystemInstruction *wireContent      `json:"systemInstruction,omitempty"`
	Tools             []wireToolGroup   `json:"tools,omitempty"`
	GenerationConfig  *generationConfig `json:"generationConfig,omitempty"`
}

// countRequest is the :countTokens body: the same content, no generation
// configuration, because counting does not depend on output settings.
//
// countRequest 是 :countTokens 请求体：相同内容，无生成配置，因为计数不依赖输出
// 设置。
type countRequest struct {
	Contents          []wireContent `json:"contents"`
	SystemInstruction *wireContent  `json:"systemInstruction,omitempty"`
}

// wireContent is one turn: a role plus its parts.
// wireContent 是一个轮次：角色加其片段。
type wireContent struct {
	Role  string     `json:"role,omitempty"`
	Parts []wirePart `json:"parts"`
}

// wirePart is one part. Exactly one of the payload fields is set; Gemini names
// them by camelCase keys in the same object.
//
// wirePart 是一个片段。载荷字段恰有一个被设置；Gemini 在同一对象中以驼峰键命名
// 它们。
type wirePart struct {
	Text             string            `json:"text,omitempty"`
	InlineData       *inlineData       `json:"inlineData,omitempty"`
	FileData         *fileData         `json:"fileData,omitempty"`
	FunctionCall     *functionCall     `json:"functionCall,omitempty"`
	FunctionResponse *functionResponse `json:"functionResponse,omitempty"`
}

// inlineData is base64 media.
// inlineData 是 base64 媒体。
type inlineData struct {
	MIMEType string `json:"mimeType"`
	Data     string `json:"data"`
}

// fileData is media referenced by URI.
// fileData 是按 URI 引用的媒体。
type fileData struct {
	MIMEType string `json:"mimeType,omitempty"`
	FileURI  string `json:"fileUri"`
}

// functionCall is a model-requested call. Gemini carries args as an object and
// provides no call id, so the canonical ID is synthesized deterministically from
// the name and position.
//
// functionCall 是模型请求的调用。Gemini 以对象携带参数且不提供调用 id，故规范 ID
// 由名称与位置确定性合成。
type functionCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args,omitempty"`
}

// functionResponse is a tool result. It names the function (not a call id) and
// carries a structured response object.
//
// functionResponse 是工具结果。它指出函数名（而非调用 id）并携带结构化响应对象。
type functionResponse struct {
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

// wireToolGroup is one entry of the tools array; Gemini groups declarations.
// wireToolGroup 是 tools 数组的一项；Gemini 对声明分组。
type wireToolGroup struct {
	FunctionDeclarations []wireFunctionDecl `json:"functionDeclarations"`
}

// wireFunctionDecl is one declared tool.
// wireFunctionDecl 是一个声明的工具。
type wireFunctionDecl struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

// generationConfig is the nested generation parameter object.
// generationConfig 是嵌套的生成参数对象。
type generationConfig struct {
	Temperature      *float64 `json:"temperature,omitempty"`
	TopP             *float64 `json:"topP,omitempty"`
	MaxOutputTokens  int      `json:"maxOutputTokens,omitempty"`
	StopSequences    []string `json:"stopSequences,omitempty"`
	ResponseMimeType string   `json:"responseMimeType,omitempty"`
	ResponseSchema   any      `json:"responseSchema,omitempty"`
}

// generateResponse is one non-streaming reply.
// generateResponse 是一次非流式回复。
type generateResponse struct {
	Candidates    []wireCandidate `json:"candidates"`
	UsageMetadata wireUsage       `json:"usageMetadata"`
}

// wireCandidate is one completion.
// wireCandidate 是一次补全。
type wireCandidate struct {
	Content      wireContent `json:"content"`
	FinishReason string      `json:"finishReason"`
}

// wireUsage is the provider's token report.
// wireUsage 是提供方的 token 报告。
type wireUsage struct {
	PromptTokenCount        int `json:"promptTokenCount"`
	CandidatesTokenCount    int `json:"candidatesTokenCount"`
	TotalTokenCount         int `json:"totalTokenCount"`
	CachedContentTokenCount int `json:"cachedContentTokenCount"`
}

// toProtocol maps the usage, or nil when nothing was reported.
//
// Gemini reports cached content as a subset of promptTokenCount, so the uncached
// prompt is the difference; passing the total through would double-count the
// cached part in PromptTotal.
//
// toProtocol 映射用量；未报告任何内容时为 nil。
//
// Gemini 把缓存内容报为 promptTokenCount 的子集，故未缓存的提示为两者之差；直接透传
// 总数会让 PromptTotal 重复计入缓存部分。
func (u *wireUsage) toProtocol() *protocol.TokenUsage {
	if u == nil || (u.PromptTokenCount == 0 && u.CandidatesTokenCount == 0) {
		return nil
	}
	total := u.TotalTokenCount
	if total == 0 {
		total = u.PromptTokenCount + u.CandidatesTokenCount
	}
	uncached := u.PromptTokenCount - u.CachedContentTokenCount
	if uncached < 0 {
		uncached = 0
	}
	return &protocol.TokenUsage{
		PromptTokens:     uncached,
		CompletionTokens: u.CandidatesTokenCount,
		TotalTokens:      total,
		CacheReadTokens:  u.CachedContentTokenCount,
	}
}

// countResponse is the :countTokens reply.
// countResponse 是 :countTokens 回复。
type countResponse struct {
	TotalTokens int `json:"totalTokens"`
}

// toProtocol maps a reply onto the canonical message: text accumulates, and
// each functionCall becomes a call with its args encoded to the canonical JSON
// string.
//
// toProtocol 把回复映射为规范消息：文本累积，每个 functionCall 变为调用，其 args
// 编码为规范的 JSON 字符串。
func (c wireContent) toProtocol() *protocol.Message {
	msg := &protocol.Message{Role: protocol.RoleAssistant}
	var text strings.Builder
	for i, part := range c.Parts {
		if part.Text != "" {
			text.WriteString(part.Text)
		}
		if part.FunctionCall != nil {
			msg.ToolCalls = append(msg.ToolCalls, protocol.Call{
				// Gemini supplies no call id; a stable per-turn id lets the
				// transcript correlate the result with its call.
				//
				// Gemini 不提供调用 id；每轮稳定的 id 使轨迹能把结果与其调用关联。
				ID:   synthesizeCallID(part.FunctionCall.Name, i),
				Type: "function",
				Function: protocol.ToolCallFunction{
					Name:      part.FunctionCall.Name,
					Arguments: marshalArgs(part.FunctionCall.Args),
				},
			})
		}
	}
	msg.Content = text.String()
	return msg
}

// synthesizeCallID builds the id Gemini does not provide.
// synthesizeCallID 构建 Gemini 未提供的 id。
func synthesizeCallID(name string, index int) string {
	return fmt.Sprintf("%s-%d", name, index)
}

// marshalArgs renders args as the canonical JSON-string arguments. An empty
// object still renders as "{}", because an absent argument set and an empty one
// are the same thing to a tool.
//
// marshalArgs 把 args 渲染为规范的 JSON 字符串参数。空对象仍渲染为 "{}"，因为对
// 工具而言「无参数」与「空参数」是同一回事。
func marshalArgs(args map[string]any) string {
	if args == nil {
		return "{}"
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// toWireContents splits the canonical transcript into the system instruction and
// the contents array. Gemini has no system role: the instruction is a separate
// object, and tool results become functionResponse parts on the user role.
//
// toWireContents 把规范轨迹拆成 system 指令与 contents 数组。Gemini 没有 system
// 角色：指令是独立对象，工具结果成为 user 角色上的 functionResponse 片段。
func toWireContents(msgs []*protocol.Message) (system *wireContent, out []wireContent) {
	var sys []wirePart
	for _, m := range msgs {
		if m == nil {
			continue
		}
		if m.Role == protocol.RoleSystem {
			if m.Content != "" {
				sys = append(sys, wirePart{Text: m.Content})
			}
			continue
		}
		switch m.Role {
		case protocol.RoleTool:
			out = append(out, wireContent{
				Role: roleUser,
				Parts: []wirePart{{
					FunctionResponse: &functionResponse{
						Name:     m.ToolName,
						Response: map[string]any{"content": m.Content},
					},
				}},
			})
		case protocol.RoleAssistant:
			out = append(out, wireContent{Role: roleModel, Parts: assistantParts(m)})
		default:
			out = append(out, wireContent{Role: roleUser, Parts: userParts(m)})
		}
	}
	if len(sys) > 0 {
		system = &wireContent{Parts: sys}
	}
	return system, out
}

// assistantParts maps an assistant turn: text, then functionCall parts. Gemini
// has no reasoning channel, so reasoning content is not forwarded.
//
// assistantParts 映射 assistant 轮次：文本，随后 functionCall 片段。Gemini 没有
// 推理通道，故推理内容不转发。
func assistantParts(m *protocol.Message) []wirePart {
	parts := make([]wirePart, 0, len(m.ToolCalls)+1)
	if m.Content != "" {
		parts = append(parts, wirePart{Text: m.Content})
	}
	for _, tc := range m.ToolCalls {
		parts = append(parts, wirePart{FunctionCall: &functionCall{
			Name: tc.Function.Name,
			Args: parseArgs(tc.Function.Arguments),
		}})
	}
	return parts
}

// userParts maps a user turn, including multimodal content parts.
// userParts 映射 user 轮次，含多模态内容片段。
func userParts(m *protocol.Message) []wirePart {
	if len(m.ContentParts) == 0 {
		return []wirePart{{Text: m.Content}}
	}
	parts := make([]wirePart, 0, len(m.ContentParts))
	for _, p := range m.ContentParts {
		switch p.Type {
		case protocol.ContentTypeText:
			parts = append(parts, wirePart{Text: p.Text})
		case protocol.ContentTypeImageData:
			if p.ImageData == nil {
				continue
			}
			parts = append(parts, wirePart{InlineData: &inlineData{
				MIMEType: p.ImageData.MIMEType,
				Data:     p.ImageData.Data,
			}})
		case protocol.ContentTypeImageURL:
			// Gemini fetches media by URI rather than rendering a URL itself.
			//
			// Gemini 按 URI 获取媒体，而非自行渲染 URL。
			parts = append(parts, wirePart{FileData: &fileData{FileURI: p.ImageURL}})
		default:
			parts = append(parts, wirePart{
				Text: "[" + string(p.Type) + " content omitted by the gemini provider]",
			})
		}
	}
	return parts
}

// parseArgs turns the canonical JSON-string arguments into Gemini's object form.
// Args that are not a JSON object are wrapped, so a tool returning plain text
// does not make the whole turn unencodable.
//
// parseArgs 把规范的 JSON 字符串参数转为 Gemini 的对象形态。不是 JSON 对象的
// 参数被包裹，使返回纯文本的工具不会让整轮无法编码。
func parseArgs(args string) map[string]any {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err == nil {
		return obj
	}
	return map[string]any{"input": args}
}

// toWireTools maps the turn's tool infos onto the grouped declaration form.
// toWireTools 把本轮的工具信息映射到分组声明形态。
func toWireTools(tools []*protocol.ToolInfo) []wireToolGroup {
	if len(tools) == 0 {
		return nil
	}
	decls := make([]wireFunctionDecl, 0, len(tools))
	for _, t := range tools {
		decls = append(decls, wireFunctionDecl{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  t.Parameters,
		})
	}
	return []wireToolGroup{{FunctionDeclarations: decls}}
}

// wireFormat is the Gemini encoding of a canonical response format.
// wireFormat 是规范响应格式的 Gemini 编码。
type wireFormat struct {
	mimeType string
	schema   any
}

// toWireResponseFormat maps JSON response formats onto mimeType plus schema.
// Gemini expresses them as fields of generationConfig rather than a mode object.
//
// toWireResponseFormat 把 JSON 响应格式映射到 mimeType 加 schema。Gemini 把它们
// 表达为 generationConfig 的字段，而非一个模式对象。
func toWireResponseFormat(f *protocol.ResponseFormat) *wireFormat {
	if f == nil || f.Type == "" {
		return nil
	}
	switch f.Type {
	case "json_object":
		return &wireFormat{mimeType: "application/json"}
	case "json_schema":
		return &wireFormat{mimeType: "application/json", schema: json.RawMessage(f.Schema)}
	}
	return nil
}

// ── stream ──────────────────────────────────────────────────────────────

// streamReader decodes Gemini's SSE chunks. Unlike Anthropic there are no event
// names: every frame is a bare data: line carrying a partial generateResponse.
// Function calls arrive whole rather than in fragments, so no per-index merge is
// needed.
//
// streamReader 解码 Gemini 的 SSE 分片。与 Anthropic 不同没有事件名：每帧都是
// 裸 data: 行，携带部分 generateResponse。函数调用整块到达而非分片，故无需按索引
// 合并。
type streamReader struct {
	body  io.ReadCloser
	lines *bufio.Reader
	model string

	doneCh   chan struct{}
	doneOnce sync.Once
}

var _ protocol.StreamReader = (*streamReader)(nil)

// newStreamReader wraps an open body, creating every observable field.
// newStreamReader 包裹打开的响应体，创建每个可观察字段。
func newStreamReader(body io.ReadCloser, model string) *streamReader {
	return &streamReader{
		body:   body,
		lines:  bufio.NewReaderSize(body, 64*1024),
		model:  model,
		doneCh: make(chan struct{}),
	}
}

// Recv returns the next chunk, or io.EOF at the body's end.
// Recv 返回下一个分片；响应体结束时返回 io.EOF。
func (r *streamReader) Recv() (*protocol.Message, error) {
	for {
		data, err := r.nextFrame()
		if err != nil {
			if errors.Is(err, io.EOF) {
				r.finish()
			}
			return nil, err
		}
		if data == "" {
			continue
		}
		msg, err := r.decode(data)
		if err != nil {
			r.finish()
			return nil, err
		}
		if msg != nil {
			return msg, nil
		}
	}
}

// decode maps one SSE payload onto a canonical chunk. Usage travels on
// Meta[MetaUsage]; content and calls travel as ordinary message fields.
//
// decode 把一个 SSE 载荷映射为规范分片。用量经 Meta[MetaUsage] 传递；内容与调用
// 作为普通消息字段传递。
func (r *streamReader) decode(data string) (*protocol.Message, error) {
	var chunk generateResponse
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return nil, fmt.Errorf("gemini: decode stream chunk: %w", err)
	}
	if len(chunk.Candidates) == 0 {
		// A usage-only frame: the endpoint sends usageMetadata on the final
		// chunk, sometimes with no candidate.
		//
		// 仅含用量的帧：端点在最后分片上发送 usageMetadata，有时不带 candidate。
		if u := chunk.UsageMetadata.toProtocol(); u != nil {
			return &protocol.Message{
				Role: protocol.RoleAssistant,
				Meta: map[string]any{protocol.MetaUsage: u},
			}, nil
		}
		return nil, nil
	}
	msg := chunk.Candidates[0].Content.toProtocol()
	if u := chunk.UsageMetadata.toProtocol(); u != nil {
		// Usage rides on Meta without displacing the content of the same frame:
		// Gemini sends the final chunk's usage together with the last parts, so
		// a usage-first branch would drop a function call that arrives with it.
		//
		// 用量经 Meta 传递而不挤掉同帧的内容：Gemini 把最后分片的用量与最后的片段
		// 一起发送，故以用量优先的分支会丢掉同时到达的函数调用。
		if msg.Meta == nil {
			msg.Meta = map[string]any{}
		}
		msg.Meta[protocol.MetaUsage] = u
	}
	if msg.Content == "" && len(msg.ToolCalls) == 0 && msg.Meta == nil {
		return nil, nil
	}
	return msg, nil
}

// nextFrame returns the next SSE data payload, io.EOF at the body's end.
// nextFrame 返回下一个 SSE 数据载荷，响应体结束时返回 io.EOF。
func (r *streamReader) nextFrame() (string, error) {
	var data []string
	for {
		line, readErr := r.lines.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return "", readErr
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		case line == "":
			if len(data) > 0 {
				return strings.Join(data, "\n"), nil
			}
		}
		if readErr == io.EOF {
			if len(data) > 0 {
				return strings.Join(data, "\n"), nil
			}
			return "", io.EOF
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
