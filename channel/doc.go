// Package channel 负责承接传输：把发布方的事件送到订阅方，把注入方的输入送到运行。
// 它只做传输——编号、回放、扇出、淘汰、排队、关闭——不解释任何载荷。
//
// # 在项目中的位置
//
// 叶子模块：只依赖标准库。loop/runctx 把帧包成 Event 发布、把输入解包；
// extension/host 用 Inbound/AwaitReply 应答服务端的请求；turn 用 Events 把一轮的帧流
// 给协议面。事件本身（Frame）不在这里，在 event 包。
//
// # 提供的功能
//
// 一、输出方向（发布方 → 订阅方）
//
//	Event          输出流上的一个信封：Seq（通道分配的单调序号）、Droppable
//	               （发布方声明：慢消费者可否丢弃）、Payload（发布方自己的值，通道
//	               从不读取）
//	Channel.Publish   投递一个事件。分配 Seq、写入回放环、向全部订阅者非阻塞扇出；
//	               关闭后返回 false
//	Channel.Events    输出订阅端点：先回放缓冲里仍有的事件，再接实时。迭代只在 ctx
//	               取消或 Close 时结束
//	Channel.Seq       最近已发布的序号（订阅前读取，可作为水位跳过旧事件）
//
//	输出是建议性的：Publish 永不阻塞；订阅者缓冲满时淘汰最旧的 Droppable 事件，
//	非 Droppable 的事件永不淘汰（它们是订阅者必须观察到的边界）。消费方用 Seq 跳变
//	检测丢失。
//
// 二、输入方向（注入方 → 运行）
//
//	Inbound        输入流上的一个信封：ReplyTo（关联字段：回答哪个请求）、At（到达
//	               时间，Send 盖章）、Broadcast（注入方声明：是否控制输入）、
//	               Payload（注入方自己的值）
//	Channel.Send   注入一条输入，无损：转向队列满时阻塞并尊重 ctx；关闭后返回
//	               ErrChannelClosed
//	Channel.Drain  非阻塞取走全部排队的转向输入（运行在步骤边界消费）
//	Channel.Inbound 控制输入的实时订阅端点：每条控制输入在 Send 时即刻送达，不等
//	               步骤边界
//	Channel.AwaitReply 订阅控制输入，返回第一条 ReplyTo 等于 requestID 的输入；ctx
//	               结束或通道关闭时返回错误。无状态，纯按 ReplyTo 匹配
//
//	投递路径由注入方在 Inbound.Broadcast 上声明：控制输入（abort、审批裁决，或任何
//	带 ReplyTo 的输入）即刻扇出给 Inbound 订阅者；其余进入无损的转向队列，等 Drain。
//
// 三、生命周期与配置
//
//	New                 构建一个通道，返回 Channel 接口；实现类型不导出
//	ChannelOption      构造期选项
//	WithRingSize       回放环与每个订阅者缓冲的上界（默认 1024）
//	WithInputQueue     转向队列的容量（默认 64）
//	Channel.Close      关闭通道：迭代器排空后结束，等待者以 ErrChannelClosed 醒来；
//	                   幂等
//	ErrChannelClosed   关闭后 Send / AwaitReply 返回的错误
//
// # 怎么用
//
//	ch := channel.New()
//	go func() { for ev := range ch.Events(ctx) { render(ev.Payload) } }()
//	ch.Publish(&channel.Event{Droppable: true, Payload: token})
//	ch.Send(ctx, channel.Inbound{Broadcast: true, ReplyTo: id, Payload: verdict})
//
// 载荷约定由使用方自己负责：发布方放进去什么，订阅方就断言什么。通道不提供任何
// "事件是什么"的词汇——需要帧时用 event 包，通道只负责把它送到。
package channel
