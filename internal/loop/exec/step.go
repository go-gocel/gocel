package exec

import (
	"context"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	"github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"time"
)

// RunStep runs one loop step inside its lifecycle: it injects the step cursor
// (read by stampCall for Call correlation), emits a step_start frame on the
// event stream, runs body, then emits a step_end frame. Lifecycle observation
// travels on the stream — nothing is delivered through a callback. The
// step_end frame is emitted even when body fails or panics (a deferred emit),
// so a consumer never loses the boundary.
//
// RunStep 在一次循环步骤的生命周期内运行它：注入步骤游标（stampCall 读取它做
// Call 关联）、在事件流上发出 step_start 帧、运行 body、再发出 step_end 帧。
// 生命周期观测走事件流——不经任何回调投递。即使 body 失败或 panic，step_end 帧
// 仍会发出（延迟发出），使消费方绝不丢失边界。
func (rt *Executor) RunStep(
	ctx context.Context,
	runCtx runctx.RunContext,
	info *ports.StepInfo,
	body func(context.Context, *ports.StepInfo) (context.Context, *ports.StepInfo, error),
) (outCtx context.Context, outInfo *ports.StepInfo, err error) {
	step := 0
	if info != nil {
		step = info.StepIndex
	}
	start := time.Now()
	ctx = hooks.WithStep(ctx, step)
	rt.logRun(runCtx, ctx, slog.LevelInfo, "step started",
		slog.Any(obs.KeyAgent, stepAgentName(info)),
		slog.Any(obs.KeyStep, step),
		slog.Any("max_steps", stepMaxSteps(info)),
		slog.Any(obs.KeyMessageCount, stepMessageCount(info)))
	if runCtx != nil {
		runCtx.Emit(ctx, event.StepStartFrame(stepAgentName(info), step, stepMaxSteps(info)))
	}
	defer func() {
		endInfo := outInfo
		if endInfo == nil {
			endInfo = info
		}
		if runCtx != nil {
			runCtx.Emit(ctx, event.StepEndFrame(stepAgentName(endInfo), step, stepHasToolCalls(endInfo)))
		}
		attrs := []slog.Attr{
			slog.Any(obs.KeyAgent, stepAgentName(endInfo)),
			slog.Any(obs.KeyStep, step),
			slog.Any("has_tool_calls", stepHasToolCalls(endInfo)),
			slog.Any(obs.KeyMessageCount, stepMessageCount(endInfo)),
			obs.Duration(start),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			rt.logRun(runCtx, ctx, slog.LevelWarn, "step finished with error", attrs...)
		} else {
			rt.logRun(runCtx, ctx, slog.LevelInfo, "step finished", attrs...)
		}
	}()

	outCtx, outInfo, err = body(ctx, info)
	if outInfo == nil {
		outInfo = info
	}
	return outCtx, outInfo, err
}

func stepAgentName(info *ports.StepInfo) string {
	if info == nil {
		return ""
	}
	return info.AgentName
}

func stepMaxSteps(info *ports.StepInfo) int {
	if info == nil {
		return 0
	}
	return info.MaxSteps
}

func stepHasToolCalls(info *ports.StepInfo) bool {
	if info == nil {
		return false
	}
	return info.HasToolCalls
}

func stepMessageCount(info *ports.StepInfo) int {
	if info == nil {
		return 0
	}
	return len(info.Messages)
}
