package contract

import (
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/tools"
)

// Capture wraps inner and records the detach closure every registration
// returns. It is the single mechanism that makes an arbitrary registrar's
// registrations detachable: extensions use it to turn a set of hook
// registrations into one detach closure.
//
// The returned detach function runs every recorded closure in LIFO order and
// is idempotent (it drains the list on first call).
//
// Capture 包装 inner，记录每次注册返回的摘除闭包。它是让任意注册器的注册可
// 摘除的唯一机制：扩展用它把一组钩子注册收敛为一个摘除闭包。
//
// 返回的摘除函数按 LIFO 运行全部闭包，且幂等（首次调用即清空列表）。
func Capture(inner extension.Registrar) (extension.Registrar, func()) {
	c := &capture{inner: inner}
	return c, c.detach
}

// capture is a recording Registrar.
// capture 是记录型 Registrar。
type capture struct {
	inner    extension.Registrar
	detaches []func()
}

func (c *capture) track(f func()) func() {
	c.detaches = append(c.detaches, f)
	return f
}

func (c *capture) detach() {
	ds := c.detaches
	c.detaches = nil
	for i := len(ds) - 1; i >= 0; i-- {
		ds[i]()
	}
}

func (c *capture) OnInterceptor(fn tools.Interceptor) func() {
	return c.track(c.inner.OnInterceptor(fn))
}
