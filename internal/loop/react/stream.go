package react

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/event"
	loopports "github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/internal/retry"
	"github.com/go-gocel/gocel/model"
	"io"
	"log/slog"
	"strings"
	"time"
)

func callModel(ctx context.Context, runCtx runctx.RunContext, ports loopports.Ports, msgs []*model.Message, genOpts []model.GenOption, stream bool, send func(*event.Frame)) (*model.Message, *model.TokenUsage, error) {
	return callModelWithPolicy(ctx, runCtx, ports, msgs, genOpts, stream, send, defaultModelRetryPolicy)
}

func callModelWithPolicy(ctx context.Context, runCtx runctx.RunContext, ports loopports.Ports, msgs []*model.Message, genOpts []model.GenOption, stream bool, send func(*event.Frame), policy modelRetryPolicy) (*model.Message, *model.TokenUsage, error) {
	start := time.Now()
	callCtx := retry.WithCallerOwner(ctx)
	logRun(runCtx, ctx, slog.LevelDebug, "kernel model call dispatch",
		slog.Any(obs.KeyMessageCount, len(msgs)),
		slog.Any("stream", stream))
	for attempt := 0; ; attempt++ {
		resp, usage, err := callModelAttempt(callCtx, runCtx, ports, msgs, genOpts, stream, send)
		if err == nil {
			logRun(runCtx, ctx, slog.LevelDebug, "kernel model call returned",
				obs.Duration(start),
				slog.Int("attempt", attempt),
				slog.Any(obs.KeyContentBytes, len(msgContent(resp))))
			return stampUsage(resp, usage), usage, nil
		}
		if attempt >= policy.maxRetries || ctx.Err() != nil || !retryableModelError(err) {
			logRunErr(runCtx, ctx, slog.LevelError, "kernel model call failed", err,
				obs.Duration(start), slog.Int("attempt", attempt))
			return nil, nil, err
		}
		emitModelRetry(runCtx, ctx, send, attempt+1, policy.maxRetries, err)
		if waitErr := waitModelRetry(ctx, attempt+1, policy.backoff); waitErr != nil {
			logRunErr(runCtx, ctx, slog.LevelInfo, "model retry wait canceled", waitErr)
			return nil, nil, waitErr
		}
	}
}

func callModelAttempt(ctx context.Context, runCtx runctx.RunContext, ports loopports.Ports, msgs []*model.Message, genOpts []model.GenOption, stream bool, send func(*event.Frame)) (*model.Message, *model.TokenUsage, error) {
	if !stream {
		return ports.CallModel(ctx, runCtx, msgs, genOpts...)
	}
	reader, err := ports.CallModelStream(ctx, runCtx, msgs, genOpts...)
	if err != nil {
		return nil, nil, err
	}
	return collectStream(ctx, runCtx, reader, send)
}

func msgContent(m *model.Message) string {
	if m == nil {
		return ""
	}
	return m.Content
}

// stampUsage attaches usage to resp, where a conversation.Conversation implementation can
// read it back after the loop appends the message.
//
// It lands in two places on purpose. Usage is the persisted field, so the report
// survives the process that measured it; Meta carries it for in-process readers
// that only follow the canonical message stream. Meta alone would have been lost
// on the first save.
//
// stampUsage 把用量挂到 resp 上，使 conversation.Conversation 实现在循环追加该消息后能读回它。
//
// 它刻意落在两处。Usage 是被持久化的字段，故该报告在测量它的进程结束后仍在；Meta 则
// 供只跟随规范消息流的进程内读者使用。仅有 Meta 会在首次保存时就丢失。
func stampUsage(resp *model.Message, usage *model.TokenUsage) *model.Message {
	if resp == nil || usage == nil {
		return resp
	}
	resp.Usage = usage
	if resp.Meta == nil {
		resp.Meta = map[string]any{}
	}
	resp.Meta[model.MetaUsage] = usage
	return resp
}

// collectStream drains a streaming response, forwarding token/reasoning events
// and merging tool-call deltas by index. It also surfaces the stream's token
// usage when the provider reports it via Message.Meta[model.MetaUsage]
// (OpenAI-style include_usage final chunk).
//
// It honors ctx between chunks: a stream does not end because the caller lost
// interest, so without this check a canceled run would keep pulling tokens
// until the provider finished generating. Ending here reports the cancellation
// the caller actually asked for, and the deferred Close releases the transport.
//
// collectStream 排空流式响应，转发 token/推理事件并按 index 合并工具调用增量。当
// 提供方经 Message.Meta[model.MetaUsage] 报告用量时（OpenAI 式 include_usage 末
// 块）也会给出。
//
// 它在 chunk 之间尊重 ctx：流不会因调用方失去兴趣而结束，故没有这项检查时，被取消
// 的运行会持续拉取 token 直至提供方生成完毕。在此结束才报告调用方真正要求的取消，
// 而延迟的 Close 释放传输。
func collectStream(ctx context.Context, runCtx runctx.RunContext, reader model.StreamReader, send func(*event.Frame)) (*model.Message, *model.TokenUsage, error) {
	start := time.Now()
	defer reader.Close()
	resp := &model.Message{Role: model.RoleAssistant}
	var (
		content   string
		reasoning string
		index     map[int]int
		usage     *model.TokenUsage
		chunks    int
	)
	for {
		if err := ctx.Err(); err != nil {
			logRun(runCtx, ctx, slog.LevelInfo, "stream collection canceled", obs.Err(err)...)
			return nil, nil, err
		}
		chunk, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			logRun(runCtx, ctx, slog.LevelError, "stream receive failed", obs.Err(err)...)
			return nil, nil, err
		}
		if chunk == nil {
			continue
		}
		chunks++
		chunkAttrs := []slog.Attr{
			slog.Any("chunk_index", chunks-1),
			slog.Any(obs.KeyContentBytes, len(chunk.Content)),
			slog.Any("content", chunk.Content),
			slog.Any("reasoning_bytes", len(chunk.ReasoningContent)),
			slog.Any("reasoning", chunk.ReasoningContent),
			slog.Any("tool_deltas", len(chunk.ToolCalls)),
			slog.Any("tool_calls", toolDeltaNames(chunk.ToolCalls)),
		}
		if chunk.Meta != nil {
			if u, ok := chunk.Meta[model.MetaUsage].(*model.TokenUsage); ok && u != nil {
				chunkAttrs = append(chunkAttrs, slog.Any(obs.KeyTokens, u.TotalTokens))
			}
		}
		logRun(runCtx, ctx, slog.LevelDebug, "stream chunk received", chunkAttrs...)
		if chunk.Meta != nil {
			if u, ok := chunk.Meta[model.MetaUsage].(*model.TokenUsage); ok && u != nil {
				usage = accumulateUsage(usage, u)
			}
		}
		if chunk.Content != "" {
			content += chunk.Content
			send(event.TokenFrame(chunk.Content))
		}
		if chunk.ReasoningContent != "" {
			reasoning += chunk.ReasoningContent
			send(event.ReasoningFrame(chunk.ReasoningContent))
		}
		for _, tc := range chunk.ToolCalls {
			mergeStreamToolCall(resp, tc, &index)
		}
	}
	resp.Content = content
	resp.ReasoningContent = reasoning
	attrs := []slog.Attr{
		slog.Any("chunks", chunks),
		slog.Any(obs.KeyContentBytes, len(content)),
		slog.Any("reasoning_bytes", len(reasoning)),
		slog.Any("tool_calls", len(resp.ToolCalls)),
		obs.Duration(start),
	}
	if usage != nil {
		attrs = append(attrs, slog.Any(obs.KeyTokens, usage.TotalTokens))
	}
	logRun(runCtx, ctx, slog.LevelInfo, "stream collection finished", attrs...)
	return resp, usage, nil
}

func toolDeltaNames(calls []model.Call) string {
	if len(calls) == 0 {
		return ""
	}
	out := make([]string, 0, len(calls))
	for _, c := range calls {
		out = append(out, c.Function.Name+c.Function.Arguments)
	}
	return strings.Join(out, " | ")
}

// mergeStreamToolCall merges one tool-call delta into resp, keyed by the
// delta's Index (nil deltas append whole).
func mergeStreamToolCall(resp *model.Message, tc model.Call, index *map[int]int) {
	if tc.Index == nil {
		resp.ToolCalls = append(resp.ToolCalls, tc)
		return
	}
	if *index == nil {
		*index = map[int]int{}
	}
	pos, ok := (*index)[*tc.Index]
	if !ok {
		pos = len(resp.ToolCalls)
		(*index)[*tc.Index] = pos
		resp.ToolCalls = append(resp.ToolCalls, model.Call{Index: tc.Index})
	}
	t := &resp.ToolCalls[pos]
	if t.ID == "" {
		t.ID = tc.ID
	}
	if t.Type == "" {
		t.Type = tc.Type
	}
	t.Function.Name += tc.Function.Name
	t.Function.Arguments += tc.Function.Arguments
}

// execToolPhase executes the model's tool calls and returns the tool messages,
// emitting tool-call/tool-result events when a sender is present. suspended is
// true when the phase parked at awaiting-input, in which case the returned
// messages are only those calls that completed before the suspension.
//
// execToolPhase 执行模型的工具调用并返回工具消息，有发送方时发出工具调用/结果
// 事件。当相位停驻于 awaiting-input 时 suspended 为真，此时返回的消息仅为挂起前
// 已完成的调用。
