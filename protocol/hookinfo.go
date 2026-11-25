package protocol

// ModelCallInfo carries the correlation and message context a model-call
// interceptor works with. It is the typed projection msgcheck scans;
// InvocationID/AgentName/StepIndex are filled from the Call envelope.
//
// ModelCallInfo 携带模型调用拦截器所用的关联与消息上下文。它是 msgcheck 扫描的
// 强类型投影；InvocationID/AgentName/StepIndex 取自 Call 信封。
type ModelCallInfo struct {
	InvocationID string
	AgentName    string
	StepIndex    int
	Messages     []*Message
}

// ToolCallInfo carries context for tool call guards and approval modules.
//
// InvocationID/AgentName/StepIndex come from the Call envelope. Effects is the
// tool's declared side-effect set (conservative default when undeclared),
// filled by the Runtime — guards/approval modules consume it directly instead
// of resolving the tool themselves.
//
// ToolCallInfo 携带工具调用守卫与审批模块的上下文。
//
// InvocationID/AgentName/StepIndex 取自 Call 信封。Effects 是工具声明的副作用
// 集合（未声明时按保守默认），由 Runtime 填充——守卫/审批模块直接消费，无需各自
// 解析工具。
type ToolCallInfo struct {
	InvocationID string
	AgentName    string
	StepIndex    int
	Name         string
	Args         string
	// Effects is the tool's declared side-effect set (conservative default
	// when undeclared), filled by the Runtime at decision time.
	//
	// Effects 是工具声明的副作用集合（未声明时按保守默认），由 Runtime 在裁决
	// 时填充。
	Effects []Effect
}

// StepInfo carries the context for one ReAct loop step. The engine builds it
// and the ports layer uses it to emit step_start/step_end lifecycle frames.
//
// StepInfo 携带一次 ReAct 循环步骤的上下文。引擎构建它，端口层用它发出
// step_start/step_end 生命周期帧。
type StepInfo struct {
	AgentName string
	Messages  []*Message
	StepIndex int
	// MaxSteps is the step budget of this run; checkpointing uses it to
	// compute the remaining steps on resume.
	//
	// MaxSteps 是本次运行的步数预算；检查点用它计算恢复后的剩余步数。
	MaxSteps     int
	HasToolCalls bool
}

// ── Retry ────────────────────────────────────────────────────────────────
// Retry is a module concern expressed as interceptor chain entries registered
// via OnInterceptor. The kernel owns no retry policy.
// 重试是模块关注点，经 OnInterceptor 注册的拦截器链条目表达。内核不拥有任何
// 重试策略。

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
