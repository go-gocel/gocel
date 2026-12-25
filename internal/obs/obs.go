// Package obs is the internal logging convenience layer over the standard
// library's log/slog. It gives the core one nil-safe emit path and one place
// for shared attribute keys; all public API uses *slog.Logger directly.
//
// Package obs 是标准库 log/slog 之上的内部日志便利层。它为核心提供统一的 nil
// 安全发出路径与共享属性键的单一来源；公开 API 直接使用 *slog.Logger。
package obs

import (
	"context"
	"log/slog"
	"time"
)

// Shared attribute keys used by core records.
//
// 核心记录使用的共享属性键。
const (
	KeySessionID    = "session_id"
	KeyInvocation   = "invocation"
	KeyRunPath      = "run_path"
	KeyStep         = "step"
	KeyAgent        = "agent"
	KeyModel        = "model"
	KeyPhase        = "phase"
	KeyDuration     = "duration"
	KeyError        = "error"
	KeyTool         = "tool"
	KeyToolCallID   = "tool_call_id"
	KeyArgs         = "args"
	KeyResult       = "result"
	KeyResultBytes  = "result_bytes"
	KeyMessageCount = "message_count"
	KeyContentBytes = "content_bytes"
	KeyTokens       = "tokens"
	KeyRole         = "role"
	KeyCount        = "count"
	KeyNames        = "names"
	KeyExtension    = "extension"
	KeyRequestID    = "request_id"
	KeyKind         = "kind"
	KeyReason       = "reason"
)

// Or returns l, or a logger that drops everything when l is nil.
//
// Or 返回 l；l 为 nil 时返回丢弃一切的 logger。
func Or(l *slog.Logger) *slog.Logger {
	if l == nil {
		return slog.New(discardHandler{})
	}
	return l
}

type discardHandler struct{}

func (discardHandler) Enabled(context.Context, slog.Level) bool  { return false }
func (discardHandler) Handle(context.Context, slog.Record) error { return nil }
func (h discardHandler) WithAttrs([]slog.Attr) slog.Handler      { return h }
func (h discardHandler) WithGroup(string) slog.Handler           { return h }

// loggerContextKey is the private key under which the assembly's run-scoped
// logger rides context.Context to internal collaborators (model transports,
// extension adapters, bundled tools). It is diagnostic propagation only — no
// capability travels this way; capabilities stay on RunContext.
//
// loggerContextKey 是组装层的运行期 logger 借 context.Context 传给内部协作者
// （模型传输、扩展适配器、内置工具）的私有键。它只传播诊断信息——没有任何
// 能力经此传递；能力仍留在 RunContext。
type loggerContextKey struct{}

// ContextWithLogger returns a child context carrying l. A nil logger leaves ctx
// unchanged, so callers without WithLogger produce no diagnostics.
//
// ContextWithLogger 返回携带 l 的子上下文。nil logger 原样返回 ctx，故未配置
// WithLogger 的调用不产生诊断输出。
func ContextWithLogger(ctx context.Context, l *slog.Logger) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if l == nil {
		return ctx
	}
	return context.WithValue(ctx, loggerContextKey{}, l)
}

// FromContext returns the diagnostic logger carried by ctx, or nil.
//
// FromContext 返回 ctx 携带的诊断 logger；没有时为 nil。
func FromContext(ctx context.Context) *slog.Logger {
	if ctx == nil {
		return nil
	}
	l, _ := ctx.Value(loggerContextKey{}).(*slog.Logger)
	return l
}

// Log emits one record when l is non-nil.
//
// Log 在 l 非 nil 时发出记录。
func Log(l *slog.Logger, ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	if l == nil {
		return
	}
	l.LogAttrs(ctx, level, msg, attrs...)
}

// runScope is the part of a run a log record needs: its logger.
type runScope interface {
	Logger() *slog.Logger
}

// LogRun emits one record through the run's logger, or through the context's
// logger when no run is present. Both absent is a no-op.
//
// LogRun 经运行的 logger 发出记录；运行缺失时经上下文的 logger 发出。两者皆无
// 时为空操作。
func LogRun(r runScope, ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	if r != nil {
		Log(r.Logger(), ctx, level, msg, attrs...)
		return
	}
	Log(FromContext(ctx), ctx, level, msg, attrs...)
}

// Err returns the error attribute for err, or nil when err is nil.
//
// Err 返回 err 的错误属性；err 为 nil 时返回 nil。
func Err(err error) []slog.Attr {
	if err == nil {
		return nil
	}
	return []slog.Attr{slog.String(KeyError, err.Error())}
}

// Duration returns the elapsed-time attribute for a recorded start time.
//
// Duration 返回记录起始时间对应的耗时属性。
func Duration(start time.Time) slog.Attr {
	return slog.String(KeyDuration, time.Since(start).String())
}
