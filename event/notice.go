package event

import "time"

// NoticeKind names the feature domain that produced a Notice. Feature
// packages own their kind's Meta payload schema; the base Notice carries
// enough for a consumer to render it without importing the feature.
//
// NoticeKind 命名产生 Notice 的特性域。各特性包拥有其 kind 的 Meta 载荷
// schema；基础 Notice 字段足以让消费方渲染，无需引入特性包。
type NoticeKind string

// NoticeCompaction is a notice about the context-window policy: a summary
// that could not be produced, with the context bounded without it.
//
// NoticeCompaction 是关于上下文窗口策略的通知：摘要无法生成，上下文在没有它的
// 情况下被限定。
const NoticeCompaction NoticeKind = "compaction"

// NoticeModelRetry is a notice about a retryable model call failure: a retry
// attempt is starting. Err carries the provider's failure message; Meta
// carries attempt, max_retries, and discard_partial_output (true means partial
// output from the failed attempt must be discarded/replaced by the consumer).
//
// NoticeModelRetry 是关于可重试模型调用失败的通知：一次重试即将开始。Err 携带
// 提供方错误消息；Meta 携带 attempt、max_retries 与 discard_partial_output
// （为 true 时消费方应丢弃/替换失败尝试的部分输出），供观测方展示与清理进度。
const NoticeModelRetry NoticeKind = "model_retry"

// Notice is a structured asynchronous completion notification. It travels as
// a FrameMark frame (MarkNotice) on the execution's Channel; strategies decide
// whether and how to surface it to the model (by default it stays out of the
// model context).
//
// Notice 是结构化的异步完成通知，以 FrameMark 帧（MarkNotice）发布到执行的
// Channel；是否及如何呈现给模型由策略决定（默认不进模型上下文）。
type Notice struct {
	// Kind is the feature domain that produced this notice.
	Kind NoticeKind `json:"kind"`
	// ID identifies the settled work (job id, goal id).
	ID string `json:"id"`
	// Status is the feature-defined terminal status, e.g. "complete",
	// "killed", "failed", "blocked".
	Status string `json:"status"`
	// Label is a short human-readable name of the settled work.
	Label string `json:"label,omitempty"`
	// At is the settlement time; consumers order and deduplicate on it.
	At time.Time `json:"at,omitempty"`
	// Err carries a failure message when the work did not complete.
	Err string `json:"error,omitempty"`
	// Meta carries feature-defined payload; never required for rendering.
	Meta map[string]any `json:"meta,omitempty"`
}
