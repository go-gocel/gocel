// Package event 回答一个问题：运行的事件流上说什么话。
//
// 它是帧词汇的唯一拥有者。循环把每一次产出、每一个边界都变成 Frame 发到
// channel；协议面、UI、模块桥从 channel 收到 Frame 后按本包的词汇解释。
// channel 只负责传，帧是什么由这里定义。
//
// # 在项目中的位置
//
// 叶子能力面：只依赖 admission（裁决帧携带 DecisionInfo）。loop/react、loop/runctx、
// loop/exec 生产帧；extension/abi、turn 消费帧。
//
// # 提供的功能
//
//	Frame          事件流上的一个 item。Kind 分两类：
//	                 - FrameOutput：可渲染的产出，Content 为内容，Style 为渲染提示
//	                 - FrameMark：语义边界，Mark 说明是哪种边界，载荷放在对应字段
//	OutputStyle   产出帧的渲染提示：StyleText（正文）、StyleReasoning（思考）、
//	              StyleToolOutput（工具输出）
//	MarkKind      边界的种类：
//	                 MarkToolCall / MarkToolResult   一次工具调用的开始与结束
//	                 MarkInterrupt                   人工介入请求（RequestID 关联应答）
//	                 MarkNotice                      后台工作落定的通知
//	                 MarkState                       状态通知
//	                 MarkDecision                    准入裁决（纯观测）
//	                 MarkAgentStart / MarkAgentEnd   一次运行的开始与结束
//	                 MarkStepStart / MarkStepEnd     一个步骤的开始与结束
//	Frame 的载荷字段：Content、Style、Mark、ToolName/ToolArgs/ToolCallID、RequestID、
//	                 Notice、Decision、Error、Invocation、RunPath、Meta
//	Notice / NoticeKind   结构化的异步通知
//	ParseResult   结构化输出的解析结果（经 Meta 携带）
//	构造器：OutputFrame、StyledOutputFrame、TokenFrame、ReasoningFrame、ToolCallFrame、
//	         ToolResultFrame、InterruptFrame、StateFrame、NoticeFrame、DecisionFrame、
//	         AgentStartFrame、AgentEndFrame、StepStartFrame、StepEndFrame
//
// # 怎么用
//
// 生产：用构造器造帧，交给 runCtx.Emit（它盖上运行身份并发布到 channel）。
// 消费：从 channel.Events 取出 Event，断言 Payload 为 *event.Frame，按 Kind/Mark
// 分派。帧是建议性的（可被 channel 淘汰），权威状态在运行结果与 session 里。
package event
