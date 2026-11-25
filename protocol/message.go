package protocol

// Role represents the role of a message participant (system/user/assistant/tool).
//
// Role 表示消息参与者的角色（系统/用户/助手/工具）。
type Role string

const (
	// RoleSystem is the role of system or instruction messages.
	// RoleSystem 系统或指令消息的角色。
	RoleSystem Role = "system"
	// RoleUser is the role of user messages.
	// RoleUser 用户消息的角色。
	RoleUser Role = "user"
	// RoleAssistant is the role of assistant messages.
	// RoleAssistant 助手消息的角色。
	RoleAssistant Role = "assistant"
	// RoleTool is the role of tool result messages.
	// RoleTool 工具结果消息的角色。
	RoleTool Role = "tool"
)

// ToolCallFunction represents a function call requested by the model.
//
// ToolCallFunction 表示模型请求的函数调用。
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON string
}

// Call represents a tool call requested by the model.
//
// Call 表示模型请求的工具调用。
type Call struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"` // "function"
	Function ToolCallFunction `json:"function"`
	Index    *int             `json:"index,omitempty"` // for streaming chunks
}

// Message is the fundamental communication unit in a conversation.
//
// Message 是对话中的基本通信单元。
type Message struct {
	Role             Role          `json:"role"`
	Content          string        `json:"content"`
	ContentParts     []ContentPart `json:"content_parts,omitempty"`
	ReasoningContent string        `json:"reasoning_content,omitempty"`
	ToolCalls        []Call        `json:"tool_calls,omitempty"`
	ToolCallID       string        `json:"tool_call_id,omitempty"`
	ToolName         string        `json:"tool_name,omitempty"`

	// Meta carries optional extension data (not serialized to LLM).
	//
	// It is deliberately not persisted either: Meta is a channel between
	// producers and consumers inside one process, so a value stored here is
	// gone once the message is written to disk and read back. Anything that
	// must survive a restart belongs in a real field.
	//
	// Meta 携带可选的扩展数据（不序列化给 LLM）。
	//
	// 它刻意也不持久化：Meta 是同一进程内生产者与消费者之间的通道，故存于此的值在消息
	// 写盘再读回后即消失。任何必须熬过重启的东西都该是真正的字段。
	Meta map[string]any `json:"-"`

	// Usage is the provider's measured token report for the call that produced
	// this message, nil for messages no provider generated. Unlike Meta it is
	// persisted, because the numbers explain the bill, the latency and the
	// cache behaviour of a session long after the process that measured them is
	// gone.
	//
	// Usage 是产生本条消息的那次调用的实测 token 报告；非提供方产生的消息为 nil。与
	// Meta 不同，它会被持久化，因为这些数字在测量它的进程早已结束时，仍要解释一个会话的
	// 账单、延迟与缓存行为。
	Usage *TokenUsage `json:"usage,omitempty"`
}

// NewSystemMessage creates a system message.
// NewSystemMessage 创建系统消息。
func NewSystemMessage(content string) *Message {
	return &Message{Role: RoleSystem, Content: content}
}

// NewUserMessage creates a user message.
// NewUserMessage 创建用户消息。
func NewUserMessage(content string) *Message {
	return &Message{Role: RoleUser, Content: content}
}

// NewAssistantMessage creates an assistant message.
// NewAssistantMessage 创建助手消息。
func NewAssistantMessage(content string) *Message {
	return &Message{Role: RoleAssistant, Content: content}
}

// NewToolMessage creates a tool result message.
// NewToolMessage 创建工具结果消息。
func NewToolMessage(content, toolCallID, toolName string) *Message {
	return &Message{
		Role:       RoleTool,
		Content:    content,
		ToolCallID: toolCallID,
		ToolName:   toolName,
	}
}

// TokenUsage tracks token consumption for an API call.
//
// Prompt cache reporting is optional: providers that do not cache leave both
// cache fields at zero, and a zero cache read is a real miss rather than an
// unknown value. CacheHitRate reports the hit rate over the prompt, which is
// the number a reader wants; deriving it in one place keeps every consumer
// from spelling the same division.
//
// TokenUsage 记录 API 调用的 token 用量。
//
// 提示缓存上报是可选的：不支持缓存的提供方把两个 cache 字段留为零，而零值即为真正的
// 未命中，不是未知。CacheHitRate 返回提示上的命中率，也就是读者真正想要的数字；在一个
// 地方推导它，可免得每个消费方各写一遍同样的除法。
type TokenUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	// CacheReadTokens is the prompt size served from the provider's cache.
	// 从提供方缓存读出的提示大小。
	CacheReadTokens int `json:"cache_read_tokens,omitempty"`
	// CacheWriteTokens is the prompt size written into the provider's cache.
	// 写入提供方缓存的提示大小。
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

// PromptTotal is the full prompt size: the uncached prompt plus the parts read
// from and written to the cache. Adapters MUST report PromptTokens exclusive of
// cache, as Anthropic and OpenAI both do; the sum is then the whole prompt and
// the hit rate below is well defined.
//
// PromptTotal 是完整提示大小：未缓存的提示加上从缓存读出与写入缓存的部分。各适配器
// 必须像 Anthropic 与 OpenAI 那样，报不含缓存的 PromptTokens；此时该和数即完整提示，
// 下面的命中率才有确切含义。
func (u *TokenUsage) PromptTotal() int {
	if u == nil {
		return 0
	}
	return u.PromptTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// CacheHitRate reports the share of the prompt served from cache, in the range
// 0..1. ok is false when the provider reported no cache activity at all, which
// is different from a measured zero: an absent report must not be drawn as a
// 0% hit rate.
//
// CacheHitRate 返回提示中由缓存服务的比例，范围 0..1。提供方完全未上报缓存活动时
// ok 为 false——这与实测为零不同：未上报不得画成 0% 命中率。
func (u *TokenUsage) CacheHitRate() (rate float64, ok bool) {
	if u == nil || (u.CacheReadTokens == 0 && u.CacheWriteTokens == 0) {
		return 0, false
	}
	total := u.PromptTotal()
	if total <= 0 {
		return 0, false
	}
	return float64(u.CacheReadTokens) / float64(total), true
}

// SessionIDKey is the metadata key identifying a session.
// SessionIDKey 是标识会话的元数据键。
const SessionIDKey = "session_id"

// MetaUsage is the Message.Meta key under which a streaming provider reports
// the call's token usage (OpenAI-style stream_options.include_usage delivers a
// final usage-only chunk). It is the single source for the key string; the
// producer (gocel-llms) and the consumer (internal/engine.collectStream) both
// refer to
// it rather than spelling "usage" inline. The value must be a
// *protocol.TokenUsage — anything else is ignored (contract, not defense).
//
// MetaUsage 是 Message.Meta 中流式 provider 上报本次调用 token 用量的键
// （OpenAI 风格 stream_options.include_usage 在最后一分片交付用量）。它是该
// 键字符串的单一来源；生产者（gocel-llms）与消费者（internal/engine.collectStream）
// 都引用它而非内联写 "usage"。值必须是 *protocol.TokenUsage——其余类型一律
// 忽略（契约，非兜底防御）。
const MetaUsage = "usage"
