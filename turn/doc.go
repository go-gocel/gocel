// Package turn 驱动恰好一轮：把一句用户消息交给已装配的 agent，按序流出这一轮的帧，
// 报告这一轮如何结束。它不认识对话、会话或客户端，故每个协议面都能用它——包括完全不
// 持有会话的无状态面。
//
// # 它是什么
//
// 一轮的时序：读水位 → 跑一轮 → 回放新帧 → 归纳结果。
//
// # 在项目中的位置
//
// 门面件。依赖 event、model、session、loop/conversation、loop/react 的契约；不认识
// 内核实现。Driver 由 agent 实现（gocel 门面处有编译期断言）。
//
// # 开放的 API
//
//	Driver        一轮所需的 agent 形状：Events（帧流）、Seq（水位）、TurnInput
//	Runner        RunTurn(ctx, conv, input) (*session.Result, error)
//	Run(ctx, d, r, conv, text, start, sink) Outcome   驱动一轮；start 是调用前读的水位
//	Outcome       一轮怎么结束的（原因、内容、用量、错误），不含协议词汇
//	Sink          接收每一帧的函数
//
// # 怎么用
//
//	start := a.Seq()
//	out := turn.Run(ctx, a, a, conv, "你好", start, func(f *event.Frame) { render(f) })
package turn
