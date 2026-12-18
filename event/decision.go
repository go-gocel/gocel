package event

// DecisionInfo describes a guard/approval decision made during tool
// interception: who decided, on what, with which outcome. It is the payload
// of a decision frame — the event stream is the single observation path for
// a decision, so the description travels with the event vocabulary.
//
// DecisionInfo 描述一次守卫/审批决策（批准、拒绝、硬阻断等）：谁、在哪一步、对哪个
// 工具、裁了什么、为什么。它是裁决帧的载荷——事件流是决策的唯一观测路径，故该
// 描述随事件词汇走。
type DecisionInfo struct {
	InvocationID string
	AgentName    string
	StepIndex    int
	// Tool is the intercepted tool name.
	// Tool 是被拦截的工具名。
	Tool string
	// Args is the intercepted input (command/path/raw arguments).
	// Args 是被拦截的输入（命令/路径/原始参数）。
	Args string
	// Decision is the outcome: approved / rejected / hard_blocked /
	// policy_deny / timeout_rejected / timeout_skip / timeout_approve.
	// Decision 是裁决结果。
	Decision string
	// Reason explains the decision.
	// Reason 解释裁决。
	Reason string
}
