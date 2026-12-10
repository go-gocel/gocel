package bundle

import (
	"errors"
	"fmt"

	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/model/anthropic"
	"github.com/go-gocel/gocel/model/gemini"
	"github.com/go-gocel/gocel/model/openai"
)

// ModelKind names one wire dialect. It is the single switch an assembly root uses
// to pick a provider; adding a dialect adds one constant and one case, never a
// change to the assembly root's call shape.
//
// ModelKind 命名一种线协议方言。它是组装根挑选提供方使用的唯一开关；新增方言即新增
// 一个常量与一个分支，绝不改变组装根的调用形态。
type ModelKind string

const (
	// OpenAI is the Chat Completions dialect (OpenAI, Azure OpenAI, and the
	// many services that speak it).
	// OpenAI 是 Chat Completions 方言（OpenAI、Azure OpenAI 以及众多兼容服务）。
	ModelOpenAI = "openai"

	// Anthropic is the Messages dialect.
	// Anthropic 是 Messages 方言。
	ModelAnthropic = "anthropic"

	// Gemini is the Google generateContent dialect.
	// Gemini 是 Google generateContent 方言。
	ModelGemini = "gemini"
)

// ModelSpec is the dialect-independent configuration surface: the three values every
// deployment needs, plus the transport knobs that are the same everywhere.
// Dialect-specific options stay on the dialect's own Config, because inventing
// a lowest common denominator would lose what the official API allows.
//
// It is constructed by the assembly root and handed to New; no mechanism is
// built here.
//
// ModelSpec 是与方言无关的配置面：每个部署都需要的三个值，外加处处相同的传输参数。
// 方言专有选项留在方言自己的 Config 上，因为造一个最小公分母会丢掉官方 API 允许
// 的能力。
//
// 它由组装根构造并交给 New；此处不构建任何机制。
type ModelSpec struct {
	// ModelKind selects the dialect. Empty means OpenAI.
	// ModelKind 选择方言。为空表示 OpenAI。
	ModelKind ModelKind

	// BaseURL is the provider's API root. Required.
	// BaseURL 是提供方的 API 根。必填。
	BaseURL string

	// Model is the model identifier. Required.
	// Model 是模型标识。必填。
	Model string

	// APIKey is the credential. Required unless the dialect's extra headers
	// carry their own auth.
	//
	// APIKey 是凭据。除非方言的附加头自带鉴权，否则必填。
	APIKey string

	// Headers are sent on every request (organization/project headers, proxy
	// requirements, dialect auth overrides).
	//
	// Headers 随每个请求发送（组织/项目头、代理要求、方言鉴权覆盖）。
	Headers map[string]string

	// ContextWindow is the model's token window, or 0 when unknown. It is
	// handed to dialects that expose model.ContextWindower.
	//
	// ContextWindow 是模型的 token 窗口，未知时为 0。它交给实现
	// model.ContextWindower 的方言。
	ContextWindow int
}

// ErrUnknownModelKind rejects a dialect the provider layer does not implement: an
// agent without a model can never answer, so this is caller input rejected at
// the entry rather than a run that fails later.
//
// ErrUnknownModelKind 拒绝提供方层未实现的方言：没有模型的 agent 永远无法作答，故这是
// 在入口拒绝的调用方输入，而非留到运行时才失败的运行。
var ErrUnknownModelKind = errors.New("provider: unknown kind")

// New builds a model.ChatModel for the requested dialect. It is the single
// assembly-point factory of the provider layer: a host names a ModelKind and three
// values, and receives a runnable model without naming a concrete type.
//
// The returned model also satisfies model.ContextWindower, so a session can
// derive its compaction budget without asking the dialect.
//
// New 为所请求的方言构建 model.ChatModel。它是提供方层唯一的组装点工厂：宿主
// 给出 ModelKind 与三个值，即得可运行的模型，无需命名具体类型。
//
// 返回的模型同时满足 model.ContextWindower，使会话能推导压缩预算而无需询问
// 方言。
func NewModel(spec ModelSpec) (model.ChatModel, error) {
	kind := spec.ModelKind
	if kind == "" {
		kind = ModelOpenAI
	}
	switch kind {
	case ModelOpenAI:
		return openai.New(openai.Config{
			BaseURL:       spec.BaseURL,
			Model:         spec.Model,
			APIKey:        spec.APIKey,
			Headers:       spec.Headers,
			ContextWindow: spec.ContextWindow,
		})
	case ModelAnthropic:
		return anthropic.New(anthropic.Config{
			BaseURL:       spec.BaseURL,
			Model:         spec.Model,
			APIKey:        spec.APIKey,
			Headers:       spec.Headers,
			ContextWindow: spec.ContextWindow,
		})
	case ModelGemini:
		return gemini.New(gemini.Config{
			BaseURL:       spec.BaseURL,
			Model:         spec.Model,
			APIKey:        spec.APIKey,
			Headers:       spec.Headers,
			ContextWindow: spec.ContextWindow,
		})
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownModelKind, kind)
	}
}
