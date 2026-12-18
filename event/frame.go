package event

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
	// The channel writes it through SetSeq inside Publish, before fanout, so
	// every consumer that unwraps the frame reads a stable value.
	// 通道经 SetSeq 在 Publish 内、扇出前写入，故解包帧的每个消费者读到的都是
	// 稳定值。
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
	Decision *DecisionInfo `json:"decision,omitempty"`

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

// SetSeq receives the sequence number the channel assigned to the envelope
// carrying this frame. It satisfies channel.SequenceCarrier: the channel
// stamps the frame inside Publish, before fanout, so consumers that unwrap
// the payload never race the write. The event package does not import the
// channel package — the interface is satisfied structurally.
//
// SetSeq 接收通道分配给携带本帧信封的序号。它结构化满足 channel.SequenceCarrier：
// 通道在 Publish 内、扇出前给帧盖章，解包载荷的消费者不会与写入竞争。event 包
// 不 import channel 包——接口为结构化满足。
func (f *Frame) SetSeq(seq uint64) { f.Seq = seq }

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

// CompactionFailedFrame marks a context-window compaction that could not
// summarize what it dropped. The run continues on the bounded context; the
// model has lost what those rounds said, and this frame is where a UI or
// a log learns it.
//
// CompactionFailedFrame 标记一次未能摘要所丢弃内容的上下文压缩。运行在限定的上下文
// 上继续；模型失去了那些轮次说过的话，此帧是 UI 或日志得知此事的地方。
func CompactionFailedFrame(err error) *Frame {
	return &Frame{
		Kind:   FrameMark,
		Mark:   MarkNotice,
		Notice: &Notice{Kind: NoticeCompaction, Status: "failed", Err: err.Error()},
		Error:  err,
	}
}

// DecisionFrame creates a guard/approval verdict marker. It is the single
// observation path for a decision: the event stream, not a callback.
//
// DecisionFrame 创建守卫/审批裁决标记。它是决策的唯一观测路径：事件流，而非回调。
func DecisionFrame(info *DecisionInfo) *Frame {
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
