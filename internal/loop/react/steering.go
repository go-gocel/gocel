package react

import (
	"context"
	"fmt"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/model"
	"log/slog"
)

// applySteering consumes the steering inputs queued on the channel at the
// step boundary. An envelope that does not carry an event.Inbound is a
// programming error on the injector's side (it did not use event.WrapInbound): the
// run ends with that error rather than continuing with an input silently
// missing.
//
// applySteering 在步骤边界消费通道上排队的转向输入。不携带 event.Inbound 的信封是
// 注入方的编程错误（没有用 event.WrapInbound）：运行以该错误结束，而不是带着悄悄丢失的
// 输入继续。
func applySteering(ctx context.Context, runCtx runctx.RunContext, conv conversation.Conversation, produced *[]*model.Message) error {
	if runCtx == nil || runCtx.Channel() == nil {
		return nil
	}
	drained := runCtx.Channel().Drain()
	if len(drained) > 0 {
		logRun(runCtx, ctx, slog.LevelInfo, "steering inputs drained",
			slog.Any(obs.KeyCount, len(drained)))
	}
	for _, raw := range drained {
		in, ok := event.UnwrapInbound(raw)
		if !ok {
			err := fmt.Errorf("steering input %d: envelope carries %T, not event.Inbound (inject with event.WrapInbound)", raw.At.UnixNano(), raw.Payload)
			logRunErr(runCtx, ctx, slog.LevelError, "steering input malformed", err)
			return err
		}
		logRun(runCtx, ctx, slog.LevelInfo, "steering input applied",
			slog.Any(obs.KeyKind, string(in.Kind)),
			slog.Any(obs.KeyContentBytes, len(in.Content)),
			slog.Any("content", in.Content))
		msg := inboundMessage(in)
		logConversationAppend(runCtx, ctx, "steering", conv, 1)
		conv.Append(msg)
		*produced = append(*produced, msg)
	}
	return nil
}

// inboundMessage builds a user message from one steering input, carrying
// multimodal parts when present.
func inboundMessage(in event.Inbound) *model.Message {
	if len(in.Parts) > 0 {
		return model.NewUserMultimodalMessage(in.Parts...)
	}
	return model.NewUserMessage(in.Content)
}

// callModel performs one model call, streaming per-token events when stream
// mode is on and the execution carries an event publisher.
//
// Either path returns the call's token usage, and either path stamps it on the
// assistant message: a conversation.Conversation implementation sees messages only, so the
// usage must travel with the message for a context-window policy to measure the
// real context. Stamping here covers both providers without asking each one to
// duplicate it.
//
// callModel 执行一次模型调用：流模式下且有事件发布者时逐 token 发送事件。
//
// 两条路径都返回本次调用的 token 用量，也都把它挂在助手消息上：conversation.Conversation 实现
// 只见消息，故用量必须随消息同行，上下文窗口策略才测得到真实上下文。在此挂载使两个
// 提供方都覆盖到，而无需各自重复。

func pendingToolCalls(msgs []*model.Message) []model.Call {
	start := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m == nil || m.Role != model.RoleAssistant || len(m.ToolCalls) == 0 {
			continue
		}
		start = i
		break
	}
	if start < 0 {
		return nil
	}
	done := make(map[string]bool)
	for _, m := range msgs[start+1:] {
		if m != nil && m.ToolCallID != "" {
			done[m.ToolCallID] = true
		}
	}
	var pending []model.Call
	for _, tc := range msgs[start].ToolCalls {
		if !done[tc.ID] {
			pending = append(pending, tc)
		}
	}
	return pending
}

// stopResult maps an orderly-stop control signal to the run result it
// denotes, or returns nil when err is not a StopError. It is the single place
// a StopError becomes a TerminateAborted result, so every loop exit that can
// observe one maps it identically.
//
// stopResult 把有序停止控制信号映射为其表示的运行结果；err 非 StopError 时返回
// nil。它是 StopError 变为 TerminateAborted 结果的唯一处，使每个能观察到它的循环
// 出口映射一致。
