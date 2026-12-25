package exec

import (
	"context"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/internal/toolkit"
	"github.com/go-gocel/gocel/model"
	"log/slog"
	"time"
)

func runToolCall(ctx context.Context, runCtx runctx.RunContext, tc *model.Call, registry extension.Registry, cfg *toolExecConfig) (res toolExecResult) {
	start := time.Now()
	name, id := toolIdentity(tc)
	args := ""
	if tc != nil {
		args = tc.Function.Arguments
	}
	logCall := func(level slog.Level, msg string, extra ...slog.Attr) {
		attrs := []slog.Attr{
			slog.Any(obs.KeyTool, name),
			slog.Any(obs.KeyToolCallID, id),
			slog.Any(obs.KeyArgs, args),
		}
		attrs = append(attrs, extra...)
		obs.LogRun(runCtx, ctx, level, msg, attrs...)
	}
	defer func() {
		attrs := []slog.Attr{elapsed(start)}
		if res.Message != nil {
			attrs = append(attrs,
				slog.Any(obs.KeyResultBytes, len(res.Message.Content)),
				slog.Any(obs.KeyResult, res.Message.Content))
		}
		attrs = append(attrs, obs.Err(res.Err)...)
		if res.Err != nil {
			logCall(slog.LevelWarn, "tool call failed", attrs...)
		} else {
			logCall(slog.LevelInfo, "tool call finished", attrs...)
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			res = failedResult(id, name, "tool panicked: "+fmt.Sprint(r),
				fmt.Errorf("tool %q panicked: %v", name, r))
			logCall(slog.LevelError, "tool call panicked", slog.Any("panic", fmt.Sprint(r)))
		}
	}()
	logCall(slog.LevelInfo, "tool call started")

	// Input guards: a nil call or a nil registry must degrade to an error
	// payload, never panic (C-series).
	//
	// 输入护栏：nil 调用或 nil 注册表必须降级为错误载荷，绝不 panic（C 系列）。
	selected, failure := resolveToolCall(ctx, tc, registry)
	if failure != nil {
		return *failure
	}

	callRes, timedOut, err := executeToolCall(ctx, runCtx, tc, selected, cfg)
	if timedOut {
		return failedResult(tc.ID, tc.Function.Name, "tool call timed out",
			fmt.Errorf("tool %s: %w", tc.Function.Name, context.DeadlineExceeded),
			map[string]any{"code": "TOOL_TIMEOUT", "tool": tc.Function.Name})
	}
	if err != nil {
		return foldToolCallError(err, tc)
	}
	if callRes == nil {
		callRes = &extension.CallResult{}
	}
	return toolExecResult{Message: newToolResultMessage(callRes.Content, callRes.Parts, tc.ID, tc.Function.Name)}
}

// resolveToolCall normalizes the call and resolves its registered tool. A nil
// call, a nil registry or a missing tool degrades to a structured failure
// result rather than a panic (C-series); the caller must return it verbatim.
//
// resolveToolCall 规范化调用并解析其已注册工具。nil 调用、nil 注册表或工具缺失
// 降级为结构化失败结果而非 panic（C 系列）；调用方须原样返回它。
func resolveToolCall(ctx context.Context, tc *model.Call, registry extension.Registry) (extension.Callable, *toolExecResult) {
	if tc == nil {
		r := failedResult("", "", "tool call is nil", errors.New("tool call is nil"))
		return nil, &r
	}
	toolkit.NormalizeToolCall(tc)
	if registry == nil {
		r := failedResult(tc.ID, tc.Function.Name, "no tool registry", errors.New("no tool registry"))
		return nil, &r
	}
	selected := registry.Get(ctx, tc.Function.Name)
	if selected == nil {
		r := failedResult(tc.ID, tc.Function.Name, "tool not found: "+tc.Function.Name,
			fmt.Errorf("tool not found: %s", tc.Function.Name))
		return nil, &r
	}
	return selected, nil
}

// executeToolCall builds the Call envelope, derives the per-call deadline from
// ctx, and runs the terminal through the interceptor chain. The chain wraps the
// WHOLE call lifecycle — admission and invocation — so a policy/approval
// interceptor sees every call before the Policy and may block it; it cannot
// bypass admission, because the only path to the tool is the terminal, which
// always asks the Policy first (the single decide point). It reports
// timedOut separately so the caller can surface a structured TOOL_TIMEOUT
// distinct from a real failure.
//
// executeToolCall 构建 Call 信封、从 ctx 派生每次调用的截止时间，并让终点穿过
// 拦截器链。链包裹整条调用生命周期——准入与调用——故策略拦截器在准入
// 之前看到每次调用并可阻断；它无法绕过准入，因为抵达工具的唯一路径是终点，而终点
// 总是先问 Policy（唯一裁决点）。它单独报告 timedOut，使调用方能把结构化
// TOOL_TIMEOUT 与真实失败区分开。
func executeToolCall(ctx context.Context, runCtx runctx.RunContext, tc *model.Call, selected extension.Callable, cfg *toolExecConfig) (*extension.CallResult, bool, error) {
	required := admission.NewEffectSet(toolkit.EffectiveEffects(selected)...)
	provided := toolkit.ProvidedEffects(selected)

	// Scope the run context to the call before dispatch so the tool's emitted
	// frames carry the call's identity (single source of output attribution
	// under parallel execution), then derive the per-call deadline from ctx.
	//
	// 派发前把运行上下文限定到本次调用，使工具发出的帧携带调用身份（并行执行
	// 下输出归属的单一来源）；随后从 ctx 派生每次调用的截止时间。
	callRctx := runctx.WithCall(runCtx, tc.ID, tc.Function.Name)
	callCtx := ctx
	if cfg.callTimeout != nil {
		if d := cfg.callTimeout(tc.Function.Name); d > 0 {
			var cancel context.CancelFunc
			callCtx, cancel = context.WithTimeout(callCtx, d)
			defer cancel()
		}
	}
	call := &extension.Call{
		Kind:    extension.CallKindTool,
		Name:    tc.Function.Name,
		Args:    tc.Function.Arguments,
		ID:      tc.ID,
		Effects: toolkit.EffectiveEffects(selected),
	}
	hooks.StampCall(callCtx, callRctx, call)
	cfg.logTool(callRctx, callCtx, slog.LevelInfo, "tool dispatch started",
		slog.Any(obs.KeyTool, tc.Function.Name),
		slog.Any(obs.KeyToolCallID, tc.ID),
		slog.Any(obs.KeyArgs, tc.Function.Arguments),
		slog.Any("effects", toolkit.EffectiveEffects(selected)))
	terminal := func(ctx context.Context, c *extension.Call) (*extension.CallResult, error) {
		var policy admission.Policy
		if callRctx != nil && callRctx.Policy() != nil {
			policy = callRctx.Policy()
		}
		of := requestOf(ctx, callRctx, selected, tc.Function.Name)
		args, modified, err := Admit(ctx, callRctx, policy, provided, required, c.Args, of)
		if err != nil {
			return nil, err
		}
		// Admit reports modified only when a human edited the arguments while
		// approving — an explicit edit to empty included — so the tool runs
		// with exactly what the human approved; otherwise the call's own
		// arguments run the tool.
		//
		// 仅当人批准时改过参数（显式改为空串亦算）Admit 才报告 modified，
		// 故工具以人所批准的参数原样运行；否则以调用自身的参数运行工具。
		if !modified {
			args = c.Args
		}
		t0 := time.Now()
		content, parts, err := runToolResult(ctx, callRctx, selected, args)
		attrs := []slog.Attr{
			slog.Any(obs.KeyTool, tc.Function.Name),
			slog.Any(obs.KeyToolCallID, tc.ID),
			slog.Any(obs.KeyArgs, args),
			slog.Any(obs.KeyResultBytes, len(content)),
			slog.Any(obs.KeyResult, content),
			slog.Any("parts", len(parts)),
			slog.Any("modified", modified),
			obs.Duration(t0),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			cfg.logTool(callRctx, ctx, slog.LevelError, "tool execution failed", attrs...)
			return nil, err
		}
		cfg.logTool(callRctx, ctx, slog.LevelInfo, "tool execution finished", attrs...)
		return &extension.CallResult{Content: content, Parts: parts}, nil
	}
	callRes, err := dispatchTool(callCtx, callRctx, call, cfg.interceptors, terminal)
	timedOut := callCtx.Err() == context.DeadlineExceeded
	if timedOut {
		cfg.logTool(callRctx, callCtx, slog.LevelWarn, "tool call timed out",
			slog.Any(obs.KeyTool, tc.Function.Name),
			slog.Any(obs.KeyToolCallID, tc.ID))
	}
	return callRes, timedOut, err
}

func (cfg *toolExecConfig) logTool(runCtx runctx.RunContext, ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	if cfg == nil {
		return
	}
	obs.LogRun(runCtx, ctx, level, msg, attrs...)
}

// foldToolCallError maps a dispatch error to its structured result. A suspension
// or an orderly stop is a control signal, not a tool failure, so it carries no
// message (the kernel handles it); an authorization denial renders the
// not-authorized payload; everything else is an ordinary failure payload.
//
// foldToolCallError 把派发错误映射为结构化结果。挂起或有序停止是控制信号而非工具
// 失败，故不携带消息（由内核处理）；授权拒绝渲染未授权载荷；其余为普通失败载荷。
