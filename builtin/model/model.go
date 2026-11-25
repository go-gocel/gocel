// Package model is the L3 implementation layer for protocol.ChatModel: it turns
// an LLM provider's wire protocol into the canonical message types the kernel
// speaks. The kernel never sees HTTP; a host never sees a wire format.
//
// Layer: L3 (implementation). Sits above protocol, below assembly.
//
// Open surface: New together with Spec and Kind — the single factory an
// assembly root calls to obtain a runnable model from three values. One
// dialect package per wire format supplies the rest.
//
// May depend on: protocol, standard library.
//
// Must not: import internal/* (L3 does not reach the kernel implementation);
// import assembly (a model is constructed by the assembly root, never the
// reverse); be imported by ext/* (an extension is a capability unit — a model
// is not one).
//
// It sits at the top level rather than under ext/ because it is not an
// extension: it publishes no callable position and registers no hook, so it
// never arrives at the session as a contract.Extension. The ext subtree splits
// by reader (people who write extensions); this package's reader is the person
// who assembles an agent. It is not under internal/ either, because a host and
// an example must be able to construct a model — internal/ is module-private
// mechanism only.
//
// 包 model 是 protocol.ChatModel 的 L3 实现层：把 LLM 提供方的线协议转成内核
// 所说的规范消息类型。内核看不到 HTTP，宿主看不到线格式。
//
// 层：L3（实现层），位于 protocol 之上、assembly 之下。
//
// 开放能力：New 与 Spec、Kind——组装根调用以获得可运行模型的唯一工厂，只需三个
// 值。每种线格式各由一个方言包提供其余部分。
//
// 允许依赖：protocol、标准库。
//
// 禁止：import internal/*（L3 不触达内核实现）；import assembly（模型由组装根
// 构造，绝不反向）；被 ext/* 导入（扩展是能力单元，模型不是）。
//
// 它位于顶层而非 ext/ 之下，因为它不是扩展：它不发布可调用位置、不注册钩子，
// 永不以 contract.Extension 的形态进入会话。ext 子树按读者切分（写扩展的人）；
// 本包的读者是组装 agent 的人。它也不在 internal/ 下，因为宿主与示例必须能构造
// 模型——internal/ 只放模块私有的机制。
package model

import (
	"errors"
	"fmt"

	"github.com/go-gocel/gocel/builtin/model/anthropic"
	"github.com/go-gocel/gocel/builtin/model/gemini"
	"github.com/go-gocel/gocel/builtin/model/openai"
	"github.com/go-gocel/gocel/protocol"
)

// Kind names one wire dialect. It is the single switch an assembly root uses
// to pick a provider; adding a dialect adds one constant and one case, never a
// change to the assembly root's call shape.
//
// Kind 命名一种线协议方言。它是组装根挑选提供方使用的唯一开关；新增方言即新增
// 一个常量与一个分支，绝不改变组装根的调用形态。
type Kind string

const (
	// OpenAI is the Chat Completions dialect (OpenAI, Azure OpenAI, and the
	// many services that speak it).
	// OpenAI 是 Chat Completions 方言（OpenAI、Azure OpenAI 以及众多兼容服务）。
	OpenAI Kind = "openai"

	// Anthropic is the Messages dialect.
	// Anthropic 是 Messages 方言。
	Anthropic Kind = "anthropic"

	// Gemini is the Google generateContent dialect.
	// Gemini 是 Google generateContent 方言。
	Gemini Kind = "gemini"
)

// Spec is the dialect-independent configuration surface: the three values every
// deployment needs, plus the transport knobs that are the same everywhere.
// Dialect-specific options stay on the dialect's own Config, because inventing
// a lowest common denominator would lose what the official API allows.
//
// It is constructed by the assembly root and handed to New; no mechanism is
// built here.
//
// Spec 是与方言无关的配置面：每个部署都需要的三个值，外加处处相同的传输参数。
// 方言专有选项留在方言自己的 Config 上，因为造一个最小公分母会丢掉官方 API 允许
// 的能力。
//
// 它由组装根构造并交给 New；此处不构建任何机制。
type Spec struct {
	// Kind selects the dialect. Empty means OpenAI.
	// Kind 选择方言。为空表示 OpenAI。
	Kind Kind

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
	// handed to dialects that expose protocol.ContextWindower.
	//
	// ContextWindow 是模型的 token 窗口，未知时为 0。它交给实现
	// protocol.ContextWindower 的方言。
	ContextWindow int
}

// ErrUnknownKind rejects a dialect the provider layer does not implement: an
// agent without a model can never answer, so this is caller input rejected at
// the entry rather than a run that fails later.
//
// ErrUnknownKind 拒绝提供方层未实现的方言：没有模型的 agent 永远无法作答，故这是
// 在入口拒绝的调用方输入，而非留到运行时才失败的运行。
var ErrUnknownKind = errors.New("provider: unknown kind")

// New builds a protocol.ChatModel for the requested dialect. It is the single
// assembly-point factory of the provider layer: a host names a Kind and three
// values, and receives a runnable model without naming a concrete type.
//
// The returned model also satisfies protocol.ContextWindower, so a session can
// derive its compaction budget without asking the dialect.
//
// New 为所请求的方言构建 protocol.ChatModel。它是提供方层唯一的组装点工厂：宿主
// 给出 Kind 与三个值，即得可运行的模型，无需命名具体类型。
//
// 返回的模型同时满足 protocol.ContextWindower，使会话能推导压缩预算而无需询问
// 方言。
func New(spec Spec) (protocol.ChatModel, error) {
	kind := spec.Kind
	if kind == "" {
		kind = OpenAI
	}
	switch kind {
	case OpenAI:
		return openai.New(openai.Config{
			BaseURL:       spec.BaseURL,
			Model:         spec.Model,
			APIKey:        spec.APIKey,
			Headers:       spec.Headers,
			ContextWindow: spec.ContextWindow,
		})
	case Anthropic:
		return anthropic.New(anthropic.Config{
			BaseURL:       spec.BaseURL,
			Model:         spec.Model,
			APIKey:        spec.APIKey,
			Headers:       spec.Headers,
			ContextWindow: spec.ContextWindow,
		})
	case Gemini:
		return gemini.New(gemini.Config{
			BaseURL:       spec.BaseURL,
			Model:         spec.Model,
			APIKey:        spec.APIKey,
			Headers:       spec.Headers,
			ContextWindow: spec.ContextWindow,
		})
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
}
