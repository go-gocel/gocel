package channel

import (
	"time"

	"github.com/go-gocel/gocel/admission"
)

// OutputStyle is a pure rendering hint for a FrameOutput frame: how a client
// should render the content (thought vs message vs tool output). It is NOT a
// model-feedback boundary — the engine's internal message list is the
// authoritative feedback source. Consumers render Content verbatim; Style
// only picks a font/color/block kind.
//
// OutputStyle 是 FrameOutput 帧的纯渲染提示：客户端如何渲染内容（思考 vs 消息
// vs 工具输出）。它不是回喂模型的边界——引擎内部消息列表才是权威回喂源。消费
// 方原样渲染 Content；Style 只选择字体/颜色/块种类。
type OutputStyle string

const (
	// StyleText is plain assistant output (a normal message chunk).
	// StyleText 是普通 assistant 输出（普通消息块）。
	StyleText OutputStyle = "text"
	// StyleReasoning is model reasoning content (a thought chunk).
	// StyleReasoning 是模型思考内容（思考块）。
	StyleReasoning OutputStyle = "reasoning"
	// StyleToolOutput is tool stdout/stderr (a monospace block).
	// StyleToolOutput 是工具 stdout/stderr（等宽块）。
	StyleToolOutput OutputStyle = "tool_output"
)

// FrameKind classifies one item in a run's output stream: a renderable
// output increment, or a semantic marker that changes UI structure.
//
// FrameKind 分类运行输出流中的一个 item：可渲染的产出增量，或改变 UI 结构的
// 语义标记。
type FrameKind int

const (
	// FrameOutput is a renderable output increment (token, reasoning, tool
	// stdout/stderr). Consumers render it verbatim; there is no sub-typing —
	// the order of output frames IS the narrative.
	//
	// FrameOutput 是可渲染的产出增量（token、reasoning、工具 stdout/stderr）。
	// 消费方原样渲染；产出帧内部不分子类型——产出帧的顺序即叙事。
	FrameOutput FrameKind = iota
	// FrameMark is a semantic node marker (tool call start/end, approval
	// request, async notice). It is not renderable text; it changes UI
	// structure. Markers travel on the SAME stream as outputs, in time order.
	//
	// FrameMark 是语义节点标记（工具调用开始/结束、审批请求、异步通知）。
	// 它不是可渲染文本，而是改变 UI 结构。标记与产出在同一流上按时间序排列。
	FrameMark
)

// MarkKind names a semantic marker carried on a FrameMark frame.
//
// MarkKind 命名 FrameMark 帧携带的语义标记种类。
type MarkKind string

const (
	// MarkToolCall marks the start of a tool call (UI opens a panel).
	// MarkToolCall 标记工具调用开始（UI 弹出面板）。
	MarkToolCall MarkKind = "tool_call"
	// MarkToolResult marks the end of a tool call (UI closes the spinner).
	// MarkToolResult 标记工具调用结束（UI 关闭 spinner）。
	MarkToolResult MarkKind = "tool_result"
	// MarkInterrupt marks a human-intervention request (approval/question).
	// MarkInterrupt 标记人工介入请求（审批/提问）。
	MarkInterrupt MarkKind = "interrupt"
	// MarkNotice marks settled asynchronous work (a background job done, etc.).
	// MarkNotice 标记落定的异步工作（后台任务完成等）。
	MarkNotice MarkKind = "notice"
	// MarkState marks a state notification (not a model token).
	// MarkState 标记状态通知（非模型 token）。
	MarkState MarkKind = "state"
	// MarkDecision marks a guard/approval verdict — pure observation of what
	// the kernel's Policy and interceptors decided. It is the event-stream
	// home of decisions; there is no separate decision callback mechanism.
	// MarkDecision 标记守卫/审批裁决——对内核 Policy 与拦截器所作决定的纯观测。
	// 它是决策在事件流中的归属；不存在独立的决策回调机制。
	MarkDecision MarkKind = "decision"

	// MarkAgentStart / MarkAgentEnd mark the boundaries of an agent run. They
	// are pure observation: lifecycle is published on the event stream, not
	// delivered through a callback.
	//
	// MarkAgentStart / MarkAgentEnd 标记一次 Agent 运行的边界。它们是纯观测：
	// 生命周期发布在事件流上，不经回调投递。
	MarkAgentStart MarkKind = "agent_start"
	MarkAgentEnd   MarkKind = "agent_end"

	// MarkStepStart / MarkStepEnd mark the boundaries of one ReAct loop step.
	// They are pure observation carried on the same stream.
	//
	// MarkStepStart / MarkStepEnd 标记一次 ReAct 循环步骤的边界。它们是同一流上
	// 的纯观测。
	MarkStepStart MarkKind = "step_start"
	MarkStepEnd   MarkKind = "step_end"
)

// Frame is one item in a run's output stream. A run is a single stream:
// FrameOutput frames carry renderable content in order, FrameMark frames
// mark semantic boundaries in the same order. The stream ends naturally when
// the run is complete — there is no terminal frame type; Result() is the
// authoritative terminal value.
//
// Frame 是运行输出流中的一个 item。一次运行是一条流：FrameOutput 帧按序承载
// 可渲染内容，FrameMark 帧按同一顺序标记语义边界。流在运行完成时自然结束——
// 没有「终态帧」类型；Result() 才是权威终态值。
type Frame struct {
	// Kind discriminates output vs marker. Output frames have Content; marker
	// frames have Mark (and its payload fields).
	//
	// Kind 区分产出与标记。产出帧有 Content；标记帧有 Mark（及其载荷字段）。
	Kind FrameKind `json:"kind"`

	// Seq is the monotonic sequence number assigned by the channel at publish
	// time. Consumers use it to detect lossy gaps (the stream is advisory;
	// state — Pending()/Result/session log — is authoritative).
	//
	// Seq 是通道发布时分配的单调序号。消费方用它检测有损缺口
	// （事件流是建议性的；状态——Pending()/返回值/session log——才是权威）。
	Seq uint64 `json:"seq,omitempty"`

	// Invocation identifies the run this frame belongs to.
	// Invocation 标识本帧所属的运行。
	Invocation string `json:"invocation,omitempty"`

	// Content is the renderable payload of a FrameOutput frame.
	// Content 是 FrameOutput 帧的可渲染载荷。
	Content string `json:"content,omitempty"`

	// Style is a pure rendering hint for FrameOutput frames (text /
	// reasoning / tool_output). It does not carry a model-feedback boundary;
	// the zero value (empty) means StyleText.
	//
	// Style 是 FrameOutput 帧的纯渲染提示（text / reasoning / tool_output）。
	// 它不携带回喂模型边界；零值（空）即 StyleText。
	Style OutputStyle `json:"style,omitempty"`

	// Mark is the semantic marker kind of a FrameMark frame.
	// Mark 是 FrameMark 帧的语义标记种类。
	Mark MarkKind `json:"mark,omitempty"`

	// ToolName / ToolArgs / ToolCallID carry tool-call marker payload
	// (MarkToolCall / MarkToolResult).
	//
	// ToolName / ToolArgs / ToolCallID 携带工具调用标记载荷
	// （MarkToolCall / MarkToolResult）。
	ToolName   string `json:"tool_name,omitempty"`
	ToolArgs   string `json:"tool_args,omitempty"`
	ToolCallID string `json:"tool_call_id,omitempty"`

	// RequestID carries the pending-request ID on a MarkInterrupt frame.
	// RequestID 在 MarkInterrupt 帧上携带挂起请求 ID。
	RequestID string `json:"request_id,omitempty"`

	// Notice carries the structured notice payload on a MarkNotice frame.
	// Notice 在 MarkNotice 帧上携带结构化通知载荷。
	Notice *Notice `json:"notice,omitempty"`

	// Decision carries the verdict payload on a MarkDecision frame.
	// Decision 在 MarkDecision 帧上携带裁决载荷。
	Decision *admission.DecisionInfo `json:"decision,omitempty"`

	// Error carries an error on a marker frame (e.g. a failed tool result).
	// Error 在标记帧上携带错误（例如工具执行失败）。
	Error error `json:"-"`

	// Meta carries opaque extension payload.
	// Meta 携带不透明扩展载荷。
	Meta map[string]any `json:"meta,omitempty"`

	// RunPath carries the agent hierarchy path where this frame originated.
	// RunPath 携带本帧产生的 Agent 层级路径。
	RunPath string `json:"run_path,omitempty"`
}

// ── Output frame constructors ───────────────────────────────────────────

// OutputFrame creates a renderable output frame with the given style.
// OutputFrame 创建指定样式的可渲染产出帧。
func OutputFrame(content string) *Frame {
	return &Frame{Kind: FrameOutput, Content: content, Style: StyleText}
}

// StyledOutputFrame creates a renderable output frame with an explicit style.
// StyledOutputFrame 创建指定样式的可渲染产出帧。
func StyledOutputFrame(content string, style OutputStyle) *Frame {
	return &Frame{Kind: FrameOutput, Content: content, Style: style}
}

// TokenFrame creates a token output frame (StyleText).
// TokenFrame 创建 token 产出帧（StyleText）。
func TokenFrame(content string) *Frame {
	return OutputFrame(content)
}

// ReasoningFrame creates a reasoning-content output frame (StyleReasoning).
// ReasoningFrame 创建 reasoning 内容产出帧（StyleReasoning）。
func ReasoningFrame(content string) *Frame {
	return &Frame{Kind: FrameOutput, Content: content, Style: StyleReasoning}
}

// ── Marker frame constructors ───────────────────────────────────────────

// ToolCallFrame creates a tool-call start marker.
// ToolCallFrame 创建工具调用开始标记。
func ToolCallFrame(name, args, toolCallID string) *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkToolCall, ToolName: name, ToolArgs: args, ToolCallID: toolCallID}
}

// ToolResultFrame creates a tool-call end marker. content is the tool's
// terminal result text (renderable); it also closes the tool's spinner.
//
// ToolResultFrame 创建工具调用结束标记。content 是工具的终态结果文本
// （可渲染）；它也关闭工具的 spinner。
func ToolResultFrame(name, content, toolCallID string) *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkToolResult, ToolName: name, Content: content, ToolCallID: toolCallID}
}

// InterruptFrame creates a human-intervention marker carrying the pending
// request ID.
//
// InterruptFrame 创建携带挂起请求 ID 的人工介入标记。
func InterruptFrame(requestID string) *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkInterrupt, RequestID: requestID}
}

// PendingInputFrame creates the human-intervention marker for one pending
// request, carrying the correlation id and the question/args a UI renders. It
// is the single source of that frame's shape, shared by every HITL strategy.
//
// PendingInputFrame 为单个待决请求创建人工介入标记，携带关联 id 与 UI 渲染的
// 问题/参数。它是该帧形态的单一来源，供所有 HITL 策略共享。
func PendingInputFrame(req PendingInput) *Frame {
	return &Frame{
		Kind:      FrameMark,
		Mark:      MarkInterrupt,
		RequestID: req.RequestID,
		Content:   req.Prompt,
		ToolName:  req.Tool,
		ToolArgs:  req.Args,
	}
}

// StateFrame creates a state-notification marker.
// StateFrame 创建状态通知标记。
func StateFrame() *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkState}
}

// NoticeFrame creates a notice marker carrying a structured notice.
// NoticeFrame 创建携带结构化通知的标记。
func NoticeFrame(n *Notice) *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkNotice, Notice: n}
}

// DecisionFrame creates a guard/approval verdict marker. It is the single
// observation path for a decision: the event stream, not a callback.
//
// DecisionFrame 创建守卫/审批裁决标记。它是决策的唯一观测路径：事件流，而非回调。
func DecisionFrame(info *admission.DecisionInfo) *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkDecision, Decision: info}
}

// AgentStartFrame creates a run-start lifecycle marker. Run identity
// (invocation id / run path) is stamped by the emitter; the payload carries
// the agent name.
//
// AgentStartFrame 创建运行开始的生命周期标记。运行身份（invocation id /
// run path）由发出者盖章；载荷携带 agent 名。
func AgentStartFrame(agentName string) *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkAgentStart, Meta: map[string]any{"agent_name": agentName}}
}

// AgentEndFrame creates a run-end lifecycle marker.
// AgentEndFrame 创建运行结束的生命周期标记。
func AgentEndFrame(agentName string) *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkAgentEnd, Meta: map[string]any{"agent_name": agentName}}
}

// StepStartFrame creates a loop-step-start lifecycle marker carrying the step
// index and the run's step budget.
//
// StepStartFrame 创建循环步骤开始的生命周期标记，携带步骤序号与运行的步数预算。
func StepStartFrame(agentName string, stepIndex, maxSteps int) *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkStepStart, Meta: map[string]any{
		"agent_name": agentName,
		"step_index": stepIndex,
		"max_steps":  maxSteps,
	}}
}

// StepEndFrame creates a loop-step-end lifecycle marker.
// StepEndFrame 创建循环步骤结束的生命周期标记。
func StepEndFrame(agentName string, stepIndex int, hasToolCalls bool) *Frame {
	return &Frame{Kind: FrameMark, Mark: MarkStepEnd, Meta: map[string]any{
		"agent_name":     agentName,
		"step_index":     stepIndex,
		"has_tool_calls": hasToolCalls,
	}}
}

// ── Terminal and parse-result notes ─────────────────────────────────────
// Stream closure is the terminal signal, and Result() is the authoritative
// terminal value; there are no terminal frame kinds.
//
// ParseResult is carried via Meta when needed; there is no dedicated frame
// kind for it — structured-output parsing is an engine-internal concern, not
// a UI stream concern.

// ParseResult wraps parsed structured output with optional error.
// ParseResult 包装解析后的结构化输出及可能的错误。
type ParseResult struct {
	Raw   string
	Value any
	Error error
}

// NoticeKind names the feature domain that produced a Notice. Feature
// packages own their kind's Meta payload schema; the base Notice carries
// enough for a consumer to render it without importing the feature.
//
// NoticeKind 命名产生 Notice 的特性域。各特性包拥有其 kind 的 Meta 载荷
// schema；基础 Notice 字段足以让消费方渲染，无需引入特性包。
type NoticeKind string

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
