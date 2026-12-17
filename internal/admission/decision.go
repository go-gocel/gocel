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
type DecisionKind int

const (
	// Allow admits the request.
	// Allow 放行请求。
	Allow DecisionKind = iota
	// Ask admits the request once a human approves it.
	// Ask 在人工批准后放行请求。
	Ask
	// Deny refuses the request.
	// Deny 拒绝请求。
	Deny
)

// String returns the machine-readable name of the kind.
// String 返回裁决种类的机器可读名。
func (k DecisionKind) String() string {
	switch k {
	case Allow:
		return "allow"
	case Ask:
		return "ask"
	case Deny:
		return "deny"
	default:
		return "unknown"
	}
}

// Decision is a verdict and the reason it was reached. The reason is for
// people — the user reading why a call was blocked, the auditor tracing a
// decision — and is never parsed.
//
// Decision 是裁决及其理由。理由是给人看的——读为什么调用被拦的用户、追溯裁决的审计
// 者——绝不被程序解析。
type Decision struct {
	Kind   DecisionKind `json:"kind"`
	Reason string       `json:"reason,omitempty"`
}

// Rule is one line of a rule table: an effect over a scope, and what to do
// when a request matches. The first matching rule decides; a request no rule
// matches is denied.
//
// Rule 是规则表的一行：某 scope 内的某类作用，以及请求命中时怎么处理。首条命中的
// 规则决定裁决；无规则命中的请求被拒绝。
type Rule struct {
	Effect   Effect       `json:"effect"`
	Scope    Scope        `json:"scope"`
	Decision DecisionKind `json:"decision"`
	Reason   string       `json:"reason,omitempty"`
}

// MarshalJSON encodes the concrete resource type with a discriminator so a
// Request survives the round trip through the approval channel.
//
// MarshalJSON 用判别字段编码具体资源类型，使 Request 经审批通道往返后仍可还原。
