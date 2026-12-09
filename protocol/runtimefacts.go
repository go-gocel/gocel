package protocol

// RuntimeFacts is the authoritative snapshot of the runtime environment,
// rendered into the model context on every model call so the model reasons
// about its own situation (working directory, model, budget) without
// hallucinating. It states what is, never what is permitted: permission is
// contract.Policy, judged at the single admission point.
//
// The snapshot is read fresh on each call and the rendered block is per-call
// context, never stored in the conversation: the model context carries
// exactly one block, and a change the run itself made is what the next call
// sees.
//
// RuntimeFacts 是运行时环境的权威快照，每次模型调用都渲染进模型上下文，
// 让模型对自身处境（工作目录、模型、预算）的推理有据可依。它陈述「是什么」，绝不
// 陈述「允许什么」：权限是 contract.Policy，在唯一准入点裁判。
//
// 快照每次调用重新读取，渲染出的块是逐次上下文，绝不存入会话：模型上下文恰
// 携带一份块，运行自身造成的变化正是下一次调用所见。
type RuntimeFacts struct {
	// CWD is the working directory of the session.
	CWD string `json:"cwd,omitempty"`
	// WorkspaceRoot is the workspace root; tools resolve relative paths against it.
	// WorkspaceRoot 是工作区根；工具的相对路径以它为基准。
	WorkspaceRoot string `json:"workspace_root,omitempty"`
	// Model is the display name of the model serving this session.
	Model string `json:"model,omitempty"`
	// SessionID identifies the persisted session, when one exists.
	SessionID string `json:"session_id,omitempty"`
	// TokenBudget is the configured context budget in tokens; 0 = unknown.
	TokenBudget int `json:"token_budget,omitempty"`
	// TokensUsed is the estimated tokens consumed so far; 0 = unknown.
	TokensUsed int `json:"tokens_used,omitempty"`
	// GoalSummary is a one-line summary of the active session goal, if any.
	GoalSummary string `json:"goal_summary,omitempty"`
	// ActiveJobs counts currently running background jobs.
	ActiveJobs int `json:"active_jobs,omitempty"`
	// SessionLogSeq is the last-committed sequence number of the session's
	// event log (0 when the session has no log or none is mounted). It is
	// the replay/subscription watermark for consumers that read session
	// history incrementally — a GUI replay buffer, a projection store, or a
	// log export can resume from this position instead of rescanning.
	//
	// SessionLogSeq 是会话事件日志最近一次已提交的序号（无日志或未挂载
	// 时为 0）。它是消费方增量读取会话历史的回放/订阅水位——GUI 重放缓冲、
	// 投影存储或日志导出可从该位置续读而无需重扫。
	SessionLogSeq int64 `json:"session_log_seq,omitempty"`
	// Extra carries feature-specific facts without schema churn.
	Extra map[string]any `json:"extra,omitempty"`
}
