package tools

import (
	"context"
	"fmt"
	"github.com/go-gocel/gocel/internal/admission"
	"github.com/go-gocel/gocel/internal/model"
)

// CallKind names what a Call invokes. Model generation and capability
// invocation are both Calls (D4: one Call envelope); Kind discriminates the
// payload the envelope carries.
//
// CallKind 命名一次 Call 调用的是什么。模型生成与能力调用都是 Call
// （D4：统一 Call 信封）；Kind 区分信封携带的载荷。
type CallKind string

const (
	// CallKindModel is a model generation call.
	// CallKindModel 是一次模型生成调用。
	CallKindModel CallKind = "model"
	// CallKindTool is a capability (tool) invocation.
	// CallKindTool 是一次能力（工具）调用。
	CallKindTool CallKind = "tool"
)

// Call is the unified envelope carried through the interceptor chain. A model
// Call carries Messages/Opts/Streaming; a tool Call carries Name/Args/ID/
// Effects. The runner stamps identity (InvocationID/AgentName/StepIndex)
// before firing the chain, so an interceptor never has to reconstruct it.
//
// Call 是穿过拦截器链的统一信封。模型 Call 携带 Messages/Opts/Streaming；工具
// Call 携带 Name/Args/ID/Effects。运行器在触发链前盖上身份
// （InvocationID/AgentName/StepIndex），拦截器无需重建。
type Call struct {
	// Kind discriminates the payload.
	// Kind 区分载荷。
	Kind CallKind

	// Model payload.
	// 模型载荷。
	Messages  []*model.Message
	Opts      []model.GenOption
	Streaming bool

	// Tool payload.
	// 工具载荷。
	Name    string
	Args    string
	ID      string
	Effects []admission.Effect

	// Identity, stamped by the runner.
	// 身份，由运行器盖上。
	InvocationID string
	AgentName    string
	StepIndex    int
}

// CallResult is what a Call produces. A model Call yields Message (+Usage, or
// a Reader when streaming); a tool Call yields Content (+Parts).
//
// CallResult 是一次 Call 的产出。模型 Call 产出 Message（+Usage，流式时为
// Reader）；工具 Call 产出 Content（+Parts）。
type CallResult struct {
	Message *model.Message
	Usage   *model.TokenUsage
	Reader  model.StreamReader

	Content string
	Parts   []model.ContentPart
}

// Next invokes the rest of the interceptor chain, or the terminal call when
// this is the innermost interceptor. An interceptor MUST call next for the
// call to proceed; returning without calling it aborts the call.
//
// Next 调用拦截器链的剩余部分；对最内层拦截器即终点调用。拦截器必须调用 next
// 才让调用继续；不调用即中止该调用。
type Next func(ctx context.Context, call *Call) (*CallResult, error)

// Interceptor is the single extension callback mechanism: it wraps one Call,
// may rewrite the Call before next and the CallResult after next, and may
// abort by returning an error without calling next. Pure observation is a
// pass-through interceptor; event observation belongs on the event stream.
//
// Interceptor 是唯一的扩展回调机制：包裹一次 Call，可在 next 前改写 Call、在
// next 后改写 CallResult，也可不调用 next 直接返回错误以中止。纯观察即透传
// 拦截器；事件观察走事件流。
type Interceptor func(ctx context.Context, runCtx Run, call *Call, next Next) (*CallResult, error)

// DispatchCall composes interceptors around a terminal in onion order: the
// first interceptor is outermost, so it sees the Call first and the result
// last. Nil interceptors are skipped. A panicking interceptor is contained and
// surfaces as an error, never crashing the host (C3).
//
// DispatchCall 按洋葱顺序把拦截器组合到终点的周围：第一个拦截器居最外层，
// 最先看到 Call、最后看到结果。nil 拦截器跳过。panic 的拦截器被拦截并作为错误
// 上抛，绝不使宿主崩溃（C3）。
func DispatchCall(runCtx Run, interceptors []Interceptor, terminal Next) Next {
	return func(ctx context.Context, call *Call) (*CallResult, error) {
		next := terminal
		for i := len(interceptors) - 1; i >= 0; i-- {
			it := interceptors[i]
			if it == nil {
				continue
			}
			inner := next
			next = func(ctx context.Context, c *Call) (res *CallResult, err error) {
				defer func() {
					if r := recover(); r != nil {
						res, err = nil, fmt.Errorf("interceptor panicked: %v", r)
					}
				}()
				return it(ctx, runCtx, c, inner)
			}
		}
		return next(ctx, call)
	}
}

// ErrPromptTooLarge is returned when the fixed overhead (system prompt, tool
// schemas, memory block) alone exceeds the model's context budget. The caller
// should surface an actionable message — typically listing the components and
// their estimated costs — rather than forwarding the raw provider error.
//
// ErrPromptTooLarge 在固定开销（系统提示词、工具 schema、记忆块）单就已超过模型
// 上下文预算时返回。调用方应呈现可操作的消息——通常列出各组件及其估算成本——而非
// 透传原始的提供方错误。
var ErrPromptTooLarge = fmt.Errorf("prompt budget exceeded: fixed overhead alone exceeds the model's context window")
