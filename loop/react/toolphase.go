package react

import (
	"context"
	"github.com/go-gocel/gocel/event"
	inputpkg "github.com/go-gocel/gocel/input"
	loopports "github.com/go-gocel/gocel/loop/ports"
	"github.com/go-gocel/gocel/loop/runctx"
	"github.com/go-gocel/gocel/model"
)

func execToolPhase(ctx context.Context, runCtx runctx.RunContext, ports loopports.Ports, resp *model.Message, send func(*event.Frame)) ([]*model.Message, error) {
	calls := make([]*model.Call, len(resp.ToolCalls))
	for i := range resp.ToolCalls {
		calls[i] = &resp.ToolCalls[i]
	}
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
		return results, controlErr
	}
	if runCtx != nil && runCtx.Phase() == runctx.PhaseAwaitingInput {
		return results, inputpkg.ErrInputSuspended
	}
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
