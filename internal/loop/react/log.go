package react

import (
	"context"
	"github.com/go-gocel/gocel/conversation"

	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/result"
	"log/slog"
)

func logRun(runCtx runctx.RunContext, ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	obs.LogRun(runCtx, ctx, level, msg, attrs...)
}

func logRunErr(runCtx runctx.RunContext, ctx context.Context, level slog.Level, msg string, err error, attrs ...slog.Attr) {
	if err != nil {
		attrs = append(attrs, slog.Any(obs.KeyError, err.Error()))
	}
	logRun(runCtx, ctx, level, msg, attrs...)
}

func logConversationAppend(runCtx runctx.RunContext, ctx context.Context, phase string, conv conversation.Conversation, count int) {
	if count == 0 {
		return
	}
	logRun(runCtx, ctx, slog.LevelDebug, "conversation append",
		slog.Any(obs.KeyPhase, phase),
		slog.Any(obs.KeyCount, count),
		slog.String("conversation_type", convType(conv)))
}

func resultAttrs(res *result.Result) []slog.Attr {
	if res == nil {
		return []slog.Attr{slog.Any("result_nil", true)}
	}
	attrs := []slog.Attr{
		slog.Any(obs.KeyReason, res.Reason.String()),
		slog.Any(obs.KeyContentBytes, len(res.Content)),
		slog.Any("trace_messages", len(res.Messages)),
	}
	if res.TokenUsage != nil {
		attrs = append(attrs,
			slog.Any(obs.KeyTokens, res.TokenUsage.TotalTokens),
			slog.Any("prompt_tokens", res.TokenUsage.PromptTokens),
			slog.Any("completion_tokens", res.TokenUsage.CompletionTokens))
	}
	attrs = append(attrs, obs.Err(res.Err)...)
	return attrs
}
