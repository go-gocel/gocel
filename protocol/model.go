package protocol

import (
	"context"
)

// Model is the user-facing abstraction for a language model.
// It provides metadata and token counting without exposing Generate/Stream.
// Users pass Model to agent constructors and Runner — they never call Generate/Stream directly.
//
// Model 是用户可见的模型抽象，提供元数据和 token 计数，不暴露 Generate/Stream。
type Model interface {
	// CountTokens estimates the number of tokens in the given messages.
	// CountTokens 估算消息的 token 数量。
	CountTokens(ctx context.Context, messages []*Message, opts ...GenOption) (int, error)
}

// ContextWindower is implemented by models that know their maximum context
// window in tokens. The session uses it to derive a compaction budget when the
// template does not set one explicitly, so bounded context works out of the
// box instead of requiring every consumer to hardcode a number.
//
// ContextWindower 由知道自身最大上下文窗口（token 数）的模型实现。当模板未显式
// 设置预算时，会话用它推导压缩预算，使有界上下文开箱即用，无需每个消费方硬编码。
type ContextWindower interface {
	// ContextWindow returns the maximum number of tokens the model accepts,
	// or <= 0 if unknown.
	//
	// ContextWindow 返回模型接受的最大 token 数；未知时返回 <= 0。
	ContextWindow() int
}

// NamedModel is optionally implemented by a Model that knows its own
// identifier (the provider's model string), so a consumer can attribute a
// completion to the model that produced it.
//
// NamedModel 由知道自身标识（提供方的模型字符串）的 Model 可选实现，使消费方能
// 把一次补全归于产生它的模型。
type NamedModel interface {
	// Name returns the model identifier, or "" when unknown.
	// Name 返回模型标识；未知时返回 ""。
	Name() string
}

// ChatModel is the full provider contract for a language model.
// Implement this interface to integrate any LLM provider.
// Users should NOT call Generate/Stream directly — use Runtime.CallModel / Runtime.CallModelStream instead.
//
// ChatModel 是语言模型的完整提供者契约。实现此接口可接入任何 LLM 提供者。
// 用户不应直接调用 Generate/Stream，应使用 Runtime.CallModel / Runtime.CallModelStream。
type ChatModel interface {
	Model

	// Generate performs a synchronous chat completion.
	// Generate 执行同步聊天补全。
	Generate(ctx context.Context, messages []*Message, opts ...GenOption) (*Message, *TokenUsage, error)

	// Stream performs a streaming chat completion.
	// Stream 执行流式聊天补全。
	Stream(ctx context.Context, messages []*Message, opts ...GenOption) (StreamReader, error)
}
