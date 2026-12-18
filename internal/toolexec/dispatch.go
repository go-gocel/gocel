package toolexec

import (
	"context"
	"fmt"

	"github.com/go-gocel/gocel/extension"
)

// DispatchCall composes interceptors around a terminal in onion order: the
// first interceptor is outermost, so it sees the Call first and the result
// last. Nil interceptors are skipped. A panicking interceptor is contained and
// surfaces as an error, never crashing the host (C3).
//
// DispatchCall 按洋葱顺序把拦截器组合到终点的周围：第一个拦截器居最外层，
// 最先看到 Call、最后看到结果。nil 拦截器跳过。panic 的拦截器被拦截并作为错误
// 上抛，绝不使宿主崩溃（C3）。
func DispatchCall(runCtx extension.Run, interceptors []extension.Interceptor, terminal extension.Next) extension.Next {
	return func(ctx context.Context, call *extension.Call) (*extension.CallResult, error) {
		next := terminal
		for i := len(interceptors) - 1; i >= 0; i-- {
			it := interceptors[i]
			if it == nil {
				continue
			}
			inner := next
			next = func(ctx context.Context, c *extension.Call) (res *extension.CallResult, err error) {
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

var ErrPromptTooLarge = fmt.Errorf("prompt budget exceeded: fixed overhead alone exceeds the model's context window")
