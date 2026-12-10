package callable

import "errors"

// New defines a callable from a Go function whose signature is
// func(ctx context.Context, env contract.RunContext, args...) (...). The env
// parameter is mandatory and never enters the JSON schema.
//
// New 从签名为 func(ctx context.Context, env contract.RunContext, args...) (...) 的 Go
// 函数定义可调用。env 参数必选，且永不进入 JSON schema。
func New(name string, fn any, opts ...Option) (*Func, error) {
	if name == "" {
		return nil, errors.New("callable: name must not be empty")
	}
	all := make([]Option, 0, len(opts)+1)
	all = append(all, WithName(name))
	all = append(all, opts...)
	return FromFunc(fn, all...)
}

// MustNew is New but panics on failure.
//
// MustNew 类似 New，失败时 panic。
func MustNew(name string, fn any, opts ...Option) *Func {
	t, err := New(name, fn, opts...)
	if err != nil {
		panic(err)
	}
	return t
}
