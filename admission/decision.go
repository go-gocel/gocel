package admission

// DecisionInfo describes a guard/approval decision made during tool
// interception: who decided, on what, with which outcome.
//
// DecisionInfo 描述一次守卫/审批决策（批准、拒绝、硬阻断等），
// 供审计与观测模块统一消费。
type DecisionInfo struct {
	InvocationID string
	AgentName    string
	StepIndex    int
	// Tool is the intercepted tool name.
	Tool string
	// Args is the intercepted input (command/path/raw arguments).
	Args string
	// Decision is the outcome: approved / rejected / hard_blocked /
	// policy_deny / timeout_rejected / timeout_skip / timeout_approve。
	Decision string
	// Reason explains the decision.
	Reason string
}
