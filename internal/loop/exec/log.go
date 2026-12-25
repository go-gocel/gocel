package exec

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/model"
	"log/slog"
)

// logRun emits one record through the run's logger with the run identity
// carried by runCtx, falling back to the context's logger. A nil logger is a
// no-op.
//
// logRun 经运行的 logger 发出带 runCtx 运行身份的记录；运行缺失时经上下文的
// logger 发出。nil logger 为空操作。
func (rt *Executor) logRun(runCtx runctx.RunContext, ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	obs.LogRun(runCtx, ctx, level, msg, attrs...)
}

// logMessages traces every message in msgs at debug level: role, content,
// reasoning, and tool-call metadata. It is the detailed prompt/response trace
// a sink can enable at LevelDebug without making info logs huge.
//
// logMessages 在 debug 级别追踪 msgs 中每条消息：角色、内容、推理与工具调用元数据。
// 它是细粒度提示/响应轨迹，落点可在 LevelDebug 启用而不使 info 日志膨胀。
func (rt *Executor) logMessages(runCtx runctx.RunContext, ctx context.Context, phase string, msgs []*model.Message) {
	for i, m := range msgs {
		if m == nil {
			rt.logRun(runCtx, ctx, slog.LevelDebug, "message",
				slog.Any(obs.KeyPhase, phase),
				slog.Any("index", i),
				slog.Any(obs.KeyRole, string(m.Role)),
				slog.Any("nil", true))
			continue
		}
		attrs := []slog.Attr{
			slog.Any(obs.KeyPhase, phase),
			slog.Any("index", i),
			slog.Any(obs.KeyRole, string(m.Role)),
			slog.Any(obs.KeyContentBytes, len(m.Content)),
			slog.Any("content", m.Content),
			slog.Any("reasoning_bytes", len(m.ReasoningContent)),
			slog.Any(obs.KeyToolCallID, m.ToolCallID),
			slog.Any(obs.KeyTool, m.ToolName),
			slog.Any("tool_calls", toolCallNames(m.ToolCalls)),
			slog.Any("parts", len(m.ContentParts)),
		}
		rt.logRun(runCtx, ctx, slog.LevelDebug, "message", attrs...)
	}
}

func modelName(m model.ChatModel) string {
	if m == nil {
		return ""
	}
	if named, ok := m.(model.NamedModel); ok {
		return named.Name()
	}
	return fmt.Sprintf("%T", m)
}

func toolCallNames(calls []model.Call) string {
	if len(calls) == 0 {
		return ""
	}
	parts := make([]string, 0, len(calls))
	for _, c := range calls {
		parts = append(parts, c.Function.Name+"("+c.Function.Arguments+")")
	}
	return strings.Join(parts, ", ")
}

func messageSummary(m *model.Message) []slog.Attr {
	if m == nil {
		return []slog.Attr{slog.Any("response_nil", true)}
	}
	return []slog.Attr{
		slog.Any(obs.KeyContentBytes, len(m.Content)),
		slog.Any("reasoning_bytes", len(m.ReasoningContent)),
		slog.Any("tool_calls", len(m.ToolCalls)),
		slog.Any("tool_call_names", toolCallNames(m.ToolCalls)),
		slog.Any("content", m.Content),
	}
}

func usageAttrs(usage *model.TokenUsage) []slog.Attr {
	if usage == nil {
		return nil
	}
	return []slog.Attr{
		slog.Any("prompt_tokens", usage.PromptTokens),
		slog.Any("completion_tokens", usage.CompletionTokens),
		slog.Any(obs.KeyTokens, usage.TotalTokens),
		slog.Any("cache_read_tokens", usage.CacheReadTokens),
		slog.Any("cache_write_tokens", usage.CacheWriteTokens),
	}
}

func elapsed(start time.Time) slog.Attr { return obs.Duration(start) }
