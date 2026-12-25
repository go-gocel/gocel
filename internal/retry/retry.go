// Package retry carries the internal marker that tells the HTTP transport a
// higher layer (the React loop) owns retry policy for the current model call.
// When present, transport performs one attempt per call so retry budgets are
// not multiplied across layers and every retry can be surfaced as a channel
// event by the owner.
//
// Package retry 携带内部标记，告知 HTTP 传输当前模型调用的重试策略由更高层
// （React 循环）拥有。标记存在时，传输每次调用只尝试一次，避免跨层重试预算
// 相乘，并使拥有者能把每次重试作为 channel 事件呈现给用户。
package retry

import "context"

type callerOwnsKey struct{}

// WithCallerOwner marks ctx as having a caller-owned retry policy. Transport
// reads this marker and disables its own request-phase retry loop.
//
// WithCallerOwner 把 ctx 标记为调用方拥有重试策略。传输读取该标记并关闭自身
// 请求阶段的重试循环。
func WithCallerOwner(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, callerOwnsKey{}, true)
}

// CallerOwns reports whether ctx was marked by WithCallerOwner.
//
// CallerOwns 报告 ctx 是否被 WithCallerOwner 标记。
func CallerOwns(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(callerOwnsKey{}).(bool)
	return v
}
