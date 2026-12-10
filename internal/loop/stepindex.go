package loop

import "context"

// stepKey carries the current loop step index as a pure tracing value:
// it is not identity or configuration, only an execution cursor used to
// correlate model/tool hooks to the step that produced them.
//
// stepKey 以纯追踪值承载当前循环步骤序号：它不是身份或配置，只是用于把
// 模型/工具钩子关联到产生它们的步骤的执行游标。
type stepKey struct{}

func withStep(parent context.Context, n int) context.Context {
	return context.WithValue(parent, stepKey{}, n)
}

func stepFromContext(ctx context.Context) (int, bool) {
	n, ok := ctx.Value(stepKey{}).(int)
	return n, ok
}
