package extension

import (
	"context"

	"github.com/go-gocel/gocel/contract"
	extcallable "github.com/go-gocel/gocel/tools/callable"
)

// ── Extension construction ──────────────────────────────────────────────

// ExtOption configures a call to Ext.
type ExtOption func(*extConfig)

type extConfig struct {
	callables []contract.Callable
	hooks     []func(contract.Registrar) func()
}

// Ext creates an Extension — the single constructor for every agent
// capability. Callables (tools) and hooks (interceptors) go through the
// same slot, exactly as the framework's own evolve extension does.
//
//	ext := gocel.Ext("my-ext",
//	    gocel.Define("greet", greetFn, gocel.Desc("Say hello")),
//	    gocel.Use(read.Tool),
//	    gocel.Hook(myHook),
//	)
func Ext(name string, opts ...ExtOption) contract.Extension {
	cfg := &extConfig{}
	for _, o := range opts {
		o(cfg)
	}
	return contract.NewExtension(name, cfg.callables, func(rt contract.Registrar) func() {
		var detach []func()
		for _, h := range cfg.hooks {
			if d := h(rt); d != nil {
				detach = append(detach, d)
			}
		}
		if len(detach) == 0 {
			return nil
		}
		return func() {
			for _, d := range detach {
				d()
			}
		}
	})
}

// ── ExtOption constructors ──────────────────────────────────────────────

// Define creates a contract.Callable from a Go function and wraps it as an
// ExtOption. The function's parameter and return types are reflected into a
// JSON Schema the model sees.
//
// Define 从 Go 函数创建 contract.Callable 并包装为 ExtOption。函数的参数与返回类型
// 被反射为模型可见的 JSON Schema。
func Define(name string, fn any, opts ...DefineOption) ExtOption {
	c := extcallable.MustNew(name, fn, opts...)
	return func(cfg *extConfig) { cfg.callables = append(cfg.callables, c) }
}

// Use wraps an existing contract.Callable as an ExtOption. It is for
// pre-built tools (e.g. read.Tool) that were not created through Define.
//
// Use 将已有的 contract.Callable 包装为 ExtOption。用于并非经 Define 创建的
// 预置工具（如 read.Tool）。
func Use(c contract.Callable) ExtOption {
	return func(cfg *extConfig) { cfg.callables = append(cfg.callables, c) }
}

// Hook registers an interceptor that runs fn before every model call.
// Return a non-nil error to abort the call.
//
// Hook 注册一个拦截器，在每次模型调用前运行 fn。返回非 nil 错误将中止调用。
func Hook(fn HookFunc) ExtOption {
	return func(cfg *extConfig) {
		cfg.hooks = append(cfg.hooks, func(rt contract.Registrar) func() {
			return rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
				if call.Kind != contract.CallKindModel {
					return next(ctx, call)
				}
				if err := fn(ctx, &CallView{
					AgentName: call.AgentName,
					StepIndex: call.StepIndex,
					Messages:  len(call.Messages),
				}); err != nil {
					return nil, err
				}
				return next(ctx, call)
			})
		})
	}
}

// ── Types ───────────────────────────────────────────────────────────────

// HookFunc is the callback a hook runs on each model call.
// HookFunc 是钩子在每次模型调用时运行的回调。
type HookFunc func(ctx context.Context, call *CallView) error

// CallView is a read-only snapshot of a model call, exposed to hooks. It
// deliberately hides the interceptor chain — hooks observe, they don't
// control the call flow. For that, use contract.Interceptor directly.
//
// CallView 是模型调用的只读快照，暴露给钩子。它刻意隐藏拦截器链——钩子观察，
// 不控制调用流。控制调用流请直接使用 contract.Interceptor。
type CallView struct {
	AgentName string
	StepIndex int
	Messages  int
}

// ── Define options ──────────────────────────────────────────────────────

// DefineOption configures a Define call. It is a type alias for the
// framework's callable.Option so the user never imports ext/callable.
//
// DefineOption 配置 Define 调用。它是框架 callable.Option 的类型别名，
// 使用户无需导入 ext/callable。
type DefineOption = extcallable.Option

// Desc sets the tool's description sent to the model.
// Desc 设置发给模型的工具描述。
func Desc(desc string) DefineOption { return extcallable.WithDescription(desc) }
