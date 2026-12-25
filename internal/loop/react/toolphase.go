package react

import (
	"context"
	"github.com/go-gocel/gocel/event"
	loopports "github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/model"
	"log/slog"
)

func execToolPhase(ctx context.Context, runCtx runctx.RunContext, ports loopports.Ports, resp *model.Message, send func(*event.Frame)) ([]*model.Message, error) {
	calls := make([]*model.Call, len(resp.ToolCalls))
	names := make([]string, 0, len(resp.ToolCalls))
	for i := range resp.ToolCalls {
		calls[i] = &resp.ToolCalls[i]
		names = append(names, resp.ToolCalls[i].Function.Name)
	}
	logRun(runCtx, ctx, slog.LevelInfo, "executing tool calls",
		slog.Any(obs.KeyCount, len(calls)),
		slog.Any(obs.KeyNames, names))
	if send != nil {
		for _, tc := range calls {
			send(event.ToolCallFrame(tc.Function.Name, tc.Function.Arguments, tc.ID))
		}
	}
	results, controlErr := ports.ExecTools(ctx, runCtx, calls)
	if send != nil {
		for _, m := range results {
			send(event.ToolResultFrame(m.ToolName, m.Content, m.ToolCallID))
		}
	}
	if controlErr != nil {
		logRunErr(runCtx, ctx, slog.LevelWarn, "tool phase control signal", controlErr,
			slog.Any(obs.KeyCount, len(results)))
		return results, controlErr
	}
	if runCtx != nil && runCtx.Phase() == runctx.PhaseAwaitingInput {
		logRun(runCtx, ctx, slog.LevelInfo, "tool phase suspended awaiting input",
			slog.Any(obs.KeyCount, len(results)))
		return results, runctx.ErrInputSuspended
	}
	logRun(runCtx, ctx, slog.LevelInfo, "tool phase completed",
		slog.Any(obs.KeyCount, len(results)))
	return results, nil
}

// pendingToolCalls returns the tool calls of a bounded context that have no
// matching tool result, in order. The conversation is the single source of the
// resume position: a suspension leaves the assistant tool-call message without
// results, and a resume executes exactly those missing calls. It returns nil
// when the conversation has no unresolved tool call.
//
// pendingToolCalls 按序返回有界上下文中尚无对应工具结果的工具调用。会话是恢复
// 位置的单一来源：挂起使 assistant 工具调用消息缺少结果，恢复恰好执行这些缺失
// 调用。会话无未决工具调用时返回 nil。
