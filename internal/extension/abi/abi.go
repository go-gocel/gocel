package abi

import (
	"context"
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"time"
)

// ExtCallable describes an external tool independently of its host. It is pure
// data: name, schema, side effects, and budget. The executable part lives in
// a separate ExtInvoker so the two can be built, shipped, and versioned
// independently.
//
// ExtCallable 以宿主无关的方式描述外部工具。它是纯数据：名称、schema、副作用
// 与预算。可执行部分放在单独的 ExtInvoker，使二者可独立构建、分发与版本化。
type ExtCallable struct {
	// Name is the tool name the LLM sees and the Registry keys on.
	// Name 是 LLM 所见、Registry 用于索引的工具名。
	Name string

	// Description is the human/LLM-facing description.
	// Description 是面向人/LLM 的描述。
	Description string

	// Schema is the JSON Schema for the tool arguments.
	// Schema 是工具参数的 JSON Schema。
	Schema map[string]any

	// Effects declares side-effect classes for the permission stack. Empty
	// means "undeclared" and falls back to the kernel's conservative default.
	// Effects 声明权限栈的副作用类别；空表示「未声明」，回退到内核保守默认。
	Effects []admission.Effect

	// TimeoutMs declares the cooperative execution budget; 0 = none.
	// TimeoutMs 声明协作式执行预算（毫秒）；0 = 无。
	TimeoutMs int64

	// Source identifies the origin host — the caller-chosen tag for any
	// language ("wasm", "lua", "js", "jsonrpc", …). It is an open set:
	// the kernel never branches on it; it is carried through to ToolMeta
	// for observability and namespace isolation only.
	//
	// Source 标识来源宿主——调用方为任意语言自选的标签（"wasm"、"lua"、
	// "js"、"jsonrpc"、…）。它是开放集合：内核从不据此分支；仅透传到
	// ToolMeta 用于可观测性与命名空间隔离。
	Source extension.Host

	// Provided is the effect set the host physically provides (sandbox
	// capability). The host registry stamps it from the registration-time
	// declaration so it travels with the callable into ToolMeta.Provided,
	// where the kernel's single admission rule consumes it. Zero means the
	// host provides nothing (fail-closed).
	//
	// Provided 是宿主物理提供的副作用集合（沙箱能力）。宿主注册表在注册时
	// 声明处盖上它，使其随可调用进入 ToolMeta.Provided，供内核唯一准入规则
	// 消费。零值表示宿主什么都不提供（fail-closed）。
	Provided admission.EffectSet
}

// ExtInvoker is the single executable contract every host adapter implements:
// a call takes JSON arguments and returns a JSON string result. It is the
// least common denominator across wasm exported functions, Lua functions, JS
// functions, and remote RPC methods — all can be expressed as this shape.
//
// ExtInvoker 是每个宿主适配器实现的唯一可执行契约：一次调用接收 JSON
// 参数、返回 JSON 字符串结果。它是 wasm 导出函数、Lua 函数、JS 函数与
// 远程 RPC 方法的最小公分母——都能表达为这一形态。
type ExtInvoker interface {
	// Invoke runs the external extension with JSON arguments and returns the
	// JSON result. The error distinguishes an execution failure from a
	// tool that returned an error payload (the latter is a normal result).
	//
	// Invoke 以 JSON 参数运行外部扩展，返回 JSON 结果。error 区分「执行失败」
	// 与「工具返回了错误内容」（后者是正常结果）。
	Invoke(ctx context.Context, runCtx extension.Run, argsJSON string) (string, error)
}

// CloseableInvoker is an optional capability: a host that owns a resource
// needing release (a child process for jsonrpc, a wasm runtime, a Lua state
// machine) implements it so the lifecycle manager can free the resource on
// hot-swap or removal. Pure in-memory hosts may omit it.
//
// CloseableInvoker 是可选能力：拥有需释放资源的宿主（jsonrpc 的子进程、wasm
// 运行时、Lua 状态机）实现它，使 lifecycle 管理器能在热替换或卸载时释放资源。
// 纯内存宿主可省略。
type CloseableInvoker interface {
	ExtInvoker
	Close() error
}

// CloseInvoker releases an invoker's resource if it declares the optional
// CloseableInvoker capability, and is a no-op for pure in-memory hosts. It is
// the single source of the close-dispatch, shared by the lifecycle manager and
// any caller that drops an invoker.
//
// CloseInvoker 若 invoker 声明了可选 CloseableInvoker 能力则释放其资源，纯内存
// 宿主为 no-op。它是关闭分发的单一来源，被 lifecycle 管理器与任何丢弃 invoker
// 的调用方共享。
func CloseInvoker(inv ExtInvoker) {
	if c, ok := inv.(CloseableInvoker); ok {
		_ = c.Close()
	}
}

// ParseEffects maps effect names onto admission.Effect bits via the canonical
// vocabulary in admission.ParseEffect. "userdata" is accepted as an input alias
// of the canonical "user_data". An unknown name is rejected at this boundary
// (contract-first): a module declaring a capability the framework cannot name
// is a configuration error, and silently dropping it would let a tool's
// declared effects diverge from what it does.
//
// ParseEffects 经 protocol 的规范词表（admission.ParseEffect）把副作用名映射到
// admission.Effect 位。"userdata" 作为规范名 "user_data" 的输入别名被接受。未知名字
// 在本边界被拒绝（契约优先）：模块声明了框架无法命名的能力即为配置错误，静默丢弃
// 会使工具声明的效应与其行为脱节。
func ParseEffects(names []string) ([]admission.Effect, error) {
	if len(names) == 0 {
		return nil, nil
	}
	out := make([]admission.Effect, 0, len(names))
	for _, n := range names {
		if n == "userdata" {
			n = "user_data"
		}
		e, ok := admission.ParseEffect(n)
		if !ok {
			return nil, fmt.Errorf("abi: unknown effect %q", n)
		}
		out = append(out, e)
	}
	return out, nil
}

// CloseableHooks is the module-position analogue of CloseableInvoker: a host
// that owns a resource needing release implements it so the lifecycle manager
// can free the resource when an external module is hot-swapped or removed.
// Pure in-memory modules may omit it.
//
// CloseableHooks 是 CloseableInvoker 的模块位置对应物：拥有需释放资源的宿主
// 实现它，使 lifecycle 管理器能在外部模块热替换或卸载时释放资源。纯内存
// 模块可省略。
type CloseableHooks interface {
	ExtHooks
	Close() error
}

// CloseHooks releases a module's resource if it declares the optional
// CloseableHooks capability, and is a no-op for pure in-memory modules. It
// is the single source of the close-dispatch, shared by the lifecycle manager
// and any caller that drops a module.
//
// CloseHooks 若模块声明了可选 CloseableHooks 能力则释放其资源，纯内存模块为
// no-op。它是关闭分发的单一来源，被 lifecycle 管理器与任何丢弃模块的调用方共享。
func CloseHooks(mod ExtHooks) {
	if c, ok := mod.(CloseableHooks); ok {
		_ = c.Close()
	}
}

// AdaptCallable folds an ExtCallable description and an ExtInvoker into a kernel
// extension.Callable. This is the single point where an external extension becomes
// visible to the engine — every host routes through it.
//
// AdaptCallable 把 ExtCallable 描述与 ExtInvoker 折叠为内核 extension.Callable。这是外部
// 扩展对引擎可见的唯一入口——所有宿主都经此路由。
func AdaptCallable(ext ExtCallable, inv ExtInvoker) extension.Callable {
	return &extCallableAdapter{ext: ext, inv: inv}
}

// extCallableAdapter implements extension.Callable from an ExtCallable + ExtInvoker.
// extCallableAdapter 由 ExtCallable + ExtInvoker 实现 extension.Callable。
type extCallableAdapter struct {
	ext ExtCallable
	inv ExtInvoker
}

func (a *extCallableAdapter) Name() string { return a.ext.Name }

func (a *extCallableAdapter) Description() string { return a.ext.Description }

func (a *extCallableAdapter) Schema() map[string]any { return a.ext.Schema }

func (a *extCallableAdapter) Run(ctx context.Context, env extension.Run, argsJSON string) (out string, err error) {
	start := time.Now()
	l := obs.FromContext(ctx)
	obs.Log(l, ctx, slog.LevelDebug, "extension host invoke started",
		slog.Any(obs.KeyTool, a.ext.Name),
		slog.Any("source", string(a.ext.Source)),
		slog.Int("args_bytes", len(argsJSON)))
	defer func() {
		attrs := []slog.Attr{
			slog.Any(obs.KeyTool, a.ext.Name),
			slog.Any("source", string(a.ext.Source)),
			slog.Int(obs.KeyResultBytes, len(out)),
			obs.Duration(start),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			obs.Log(l, ctx, slog.LevelWarn, "extension host invoke failed", attrs...)
		} else {
			obs.Log(l, ctx, slog.LevelDebug, "extension host invoke finished", attrs...)
		}
	}()
	return a.inv.Invoke(ctx, env, argsJSON)
}

func (a *extCallableAdapter) Meta() extension.ToolMeta {
	return extension.ToolMeta{
		Kind:      extension.ToolKindExternal, // any external host, whatever the language
		Source:    a.ext.Source,
		Effects:   a.ext.Effects,
		Provided:  a.ext.Provided,
		TimeoutMs: a.ext.TimeoutMs,
	}
}

// compile-time assertion: extCallableAdapter satisfies extension.Callable.
// 编译期断言：extCallableAdapter 满足 extension.Callable。
var _ extension.Callable = (*extCallableAdapter)(nil)
