package stepindex

import "context"

// key carries the current loop step index as a pure tracing value:
// it is not identity or configuration, only an execution cursor used to
// correlate model/tool hooks to the step that produced them.
//
// key 以纯追踪值承载当前循环步骤序号：它不是身份或配置，只是用于把
// 模型/工具钩子关联到产生它们的步骤的执行游标。
type key struct{}

func With(parent context.Context, n int) context.Context {
	return context.WithValue(parent, key{}, n)
}

func FromContext(ctx context.Context) (int, bool) {
	n, ok := ctx.Value(key{}).(int)
	return n, ok
}
