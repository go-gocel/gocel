// The loop step cursor: a pure tracing value carried in the context so a
// model/tool call can be correlated to the step that produced it. It is not
// identity and not configuration.
//
// 循环的步骤游标：以纯追踪值放在 context 里，使模型/工具调用能关联到产生它的
// 步骤。它不是身份，也不是配置。

package hooks

import "context"

// stepKey carries the current loop step index as a pure tracing value:
// it is not identity or configuration, only an execution cursor used to
// correlate model/tool hooks to the step that produced them.
//
// stepKey 以纯追踪值承载当前循环步骤序号：它不是身份或配置，只是用于把
// 模型/工具钩子关联到产生它们的步骤的执行游标。
type stepKey struct{}

// WithStep returns a context carrying the current step index; exec writes it
// at the start of every step and the correlation reads it to tie a call to
// its step.
//
// WithStep 返回携带当前步骤序号的 context；exec 在每一步开始时写入，关联逻辑读取
// 它以把一次调用关联到它的步骤。
func WithStep(parent context.Context, n int) context.Context {
	return context.WithValue(parent, stepKey{}, n)
}

// StepFromContext reads the step index; false outside a step loop.
// StepFromContext 读取步骤序号；步骤循环之外为 false。
func StepFromContext(ctx context.Context) (int, bool) {
	n, ok := ctx.Value(stepKey{}).(int)
	return n, ok
}
