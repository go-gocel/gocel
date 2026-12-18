package window

// Compaction is a durable checkpoint standing in for dropped rounds: what
// was summarised, from which round the transcript is kept verbatim, and how
// large the context was before the compaction. It is what a session persists
// so a restart reopens the conversation with the same understanding.
//
// Compaction 是代表被丢弃轮次的持久检查点：摘要了什么、从哪一轮起原样保留轨迹、
// 压缩前上下文多大。它是会话持久化的内容，使重启后以同样的理解重开会话。
type Compaction struct {
	Summary      string `json:"summary"`
	FirstKept    int    `json:"first_kept"`
	TokensBefore int    `json:"tokens_before,omitempty"`
}
