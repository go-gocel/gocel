package channel

import (
	"time"

	"github.com/go-gocel/gocel/admission"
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


