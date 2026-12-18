package agent

import (
	"time"

	"github.com/go-gocel/gocel/internal/model/anthropic"
	"github.com/go-gocel/gocel/internal/model/gemini"
	"github.com/go-gocel/gocel/internal/model/openai"
	"github.com/go-gocel/gocel/model"
)

// ── Model factories ───────────────────────────────────────────────────────
//
// The kernel knows only model.ChatModel. Which dialect to speak is chosen by
// import: these factories build the bundled providers and hand them back as
// the contract, so a consumer never sees a provider's concrete type. A model
// the framework does not bundle is integrated by implementing model.ChatModel
// and passing it to WithModel directly.
//
// 内核只认识 model.ChatModel。说哪种方言由 import 决定：这些工厂构建随库分发
// 的提供方，并以契约类型交回，消费者永远看不到提供方的具体类型。框架未内置的
// 模型通过实现 model.ChatModel 直接传给 WithModel 接入。

// OpenAIConfig configures the OpenAI chat-completions dialect (also served by
// many compatible gateways).
//
// OpenAIConfig 配置 OpenAI chat-completions 方言（许多兼容网关也提供它）。
type OpenAIConfig struct {
	// BaseURL is the API root, e.g. https://api.openai.com/v1. Required.
	// BaseURL 是 API 根，如 https://api.openai.com/v1。必填。
	BaseURL string
	// Model is the model identifier sent in every request. Required.
	// Model 是每次请求发送的模型标识。必填。
	Model string
	// APIKey is the bearer token. Required unless Headers carries the
	// deployment's own auth header.
	// APIKey 是 bearer 令牌。除非 Headers 携带部署自己的鉴权头，否则必填。
	APIKey string
	// OrgID is sent as OpenAI-Organization when set.
	// OrgID 在设置时作为 OpenAI-Organization 发送。
	OrgID string
	// ProjectID is sent as OpenAI-Project when set.
	// ProjectID 在设置时作为 OpenAI-Project 发送。
	ProjectID string
	// Path overrides the endpoint path. Empty uses /chat/completions.
	// Path 覆盖端点路径。为空时使用 /chat/completions。
	Path string
	// Query adds query parameters to every request.
	// Query 为每个请求追加查询参数。
	Query map[string]string
	// Headers adds headers to every request.
	// Headers 为每个请求追加头。
	Headers map[string]string
	// Timeout bounds one HTTP request. Zero uses the provider's default.
	// Timeout 限定单次 HTTP 请求。零值使用提供方默认。
	Timeout time.Duration
	// ContextWindow is the model's token window for this deployment, used to
	// derive the conversation's compaction budget. Zero means unknown: the
	// conversation then counts rounds instead of tokens.
	// ContextWindow 是本部署模型的 token 窗口，供会话推导压缩预算。零值表示未知：
	// 会话改为按轮数计数。
	ContextWindow int
}

// OpenAI builds the bundled OpenAI provider.
//
// OpenAI 构建内置的 OpenAI 提供方。
func OpenAI(cfg OpenAIConfig) (model.ChatModel, error) {
	return openai.New(openai.Config{
		BaseURL:   cfg.BaseURL,
		Model:     cfg.Model,
		APIKey:    cfg.APIKey,
		OrgID:     cfg.OrgID,
		ProjectID: cfg.ProjectID,
		Path:      cfg.Path,
		Query:     cfg.Query,
		Headers:   cfg.Headers,
		Timeout:   cfg.Timeout,

		ContextWindow: cfg.ContextWindow,
	})
}

// AnthropicConfig configures the Anthropic messages dialect.
//
// AnthropicConfig 配置 Anthropic messages 方言。
type AnthropicConfig struct {
	// BaseURL is the API root, e.g. https://api.anthropic.com. Required.
	// BaseURL 是 API 根，如 https://api.anthropic.com。必填。
	BaseURL string
	// Model is the model identifier sent in every request. Required.
	// Model 是每次请求发送的模型标识。必填。
	Model string
	// APIKey is the bearer token. Required unless Headers carries the
	// deployment's own auth header.
	// APIKey 是 bearer 令牌。除非 Headers 携带部署自己的鉴权头，否则必填。
	APIKey string
	// Version is sent as anthropic-version. Empty uses the provider's default.
	// Version 作为 anthropic-version 发送。为空时使用提供方默认。
	Version string
	// Path overrides the endpoint path. Empty uses /v1/messages.
	// Path 覆盖端点路径。为空时使用 /v1/messages。
	Path string
	// Query adds query parameters to every request.
	// Query 为每个请求追加查询参数。
	Query map[string]string
	// Headers adds headers to every request.
	// Headers 为每个请求追加头。
	Headers map[string]string
	// Timeout bounds one HTTP request. Zero uses the provider's default.
	// Timeout 限定单次 HTTP 请求。零值使用提供方默认。
	Timeout time.Duration
}

// Anthropic builds the bundled Anthropic provider.
//
// Anthropic 构建内置的 Anthropic 提供方。
func Anthropic(cfg AnthropicConfig) (model.ChatModel, error) {
	return anthropic.New(anthropic.Config{
		BaseURL: cfg.BaseURL,
		Model:   cfg.Model,
		APIKey:  cfg.APIKey,
		Version: cfg.Version,
		Path:    cfg.Path,
		Query:   cfg.Query,
		Headers: cfg.Headers,
		Timeout: cfg.Timeout,
	})
}

// GeminiConfig configures the Gemini generateContent dialect.
//
// GeminiConfig 配置 Gemini generateContent 方言。
type GeminiConfig struct {
	// BaseURL is the API root, e.g. https://generativelanguage.googleapis.com. Required.
	// BaseURL 是 API 根，如 https://generativelanguage.googleapis.com。必填。
	BaseURL string
	// Model is the model identifier sent in every request. Required.
	// Model 是每次请求发送的模型标识。必填。
	Model string
	// APIKey is the bearer token. Required unless Headers carries the
	// deployment's own auth header.
	// APIKey 是 bearer 令牌。除非 Headers 携带部署自己的鉴权头，否则必填。
	APIKey string
	// APIVersion is the path segment after the root. Empty uses v1beta.
	// APIVersion 是根后的路径段。为空时使用 v1beta。
	APIVersion string
	// Query adds query parameters to every request.
	// Query 为每个请求追加查询参数。
	Query map[string]string
	// Headers adds headers to every request.
	// Headers 为每个请求追加头。
	Headers map[string]string
	// Timeout bounds one HTTP request. Zero uses the provider's default.
	// Timeout 限定单次 HTTP 请求。零值使用提供方默认。
	Timeout time.Duration
}

// Gemini builds the bundled Gemini provider.
//
// Gemini 构建内置的 Gemini 提供方。
func Gemini(cfg GeminiConfig) (model.ChatModel, error) {
	return gemini.New(gemini.Config{
		BaseURL:    cfg.BaseURL,
		Model:      cfg.Model,
		APIKey:     cfg.APIKey,
		APIVersion: cfg.APIVersion,
		Query:      cfg.Query,
		Headers:    cfg.Headers,
		Timeout:    cfg.Timeout,
	})
}
