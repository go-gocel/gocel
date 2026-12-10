// Package input 回答一个问题：运行停下来等人时发生什么。
//
// 它是人工介入词汇的唯一拥有者：待决请求（PendingInput）、注入方送回的输入
// （Inbound）、取得答案的策略（InputResolver）与把策略串成升级链的组合子。
//
// # 在项目中的位置
//
// 叶子模块：依赖 channel、event、model，不依赖任何能力面。loop/runctx 在运行需要
// 输入时调用本包的策略；宿主实现 InputResolver 接入自己的审批通道（UI、工单、
// CLI……）；extension/host 用 Inbound 应答服务端的请求。
//
// # 提供的功能
//
// 一、待决请求
//
//	PendingInput         一次待决请求：RequestID（应答必须携带的关联 id）、Kind
//	                     （请求种类，如 approval）、Prompt（给人看的问题）、Tool /
//	                     Args（请求所涉的工具与参数）、RunPath、Timeout、CreatedAt
//	  .Frame()            把请求渲染成 UI 展示的中断帧（event.Frame）
//	PendingInputStateKey  待决请求在共享状态中的键（请求在等待期间是权威记录）
//	PendingInputStatePrefix 键的前缀
//
// 二、注入的输入
//
//	Inbound              注入方送进运行的一条输入：Kind（message / approval /
//	                     abort）、Content、Parts（多模态）、ReplyTo（回答哪个请求）、
//	                     Meta、At
//	InboundKind          InboundMessage（对话或转向内容）、InboundApproval（审批
//	                     裁决）、InboundAbort（请求终止）
//
// 三、策略
//
//	InputResolver        策略接口：ResolveInput(ctx, run, req) 返回人类的应答。
//	                     进程内策略阻塞到应答到达；持久策略记录请求并交还控制
//	InputResolverFunc    把函数适配成策略
//	InProcessResolver    默认策略：把请求作为帧发布，然后在运行的通道上阻塞等
//	                     待匹配的应答（受 req.Timeout 约束）；无通道时 fail-closed
//	Escalate             把若干策略组合成升级链：按序尝试，第一个成功即返回；
//	                     使运行停驻（ErrInputSuspended）的策略短路整条链
//	Run                  策略可以向等待中的运行索取的全部：发一帧（Emit）、接触
//	                     通道（Channel）。策略永远看不到内核完整的运行环境
//	ErrInputUnavailable  无法取得输入（无通道、载荷不是 Inbound）。fail-closed
//	ErrInputSuspended    运行被停驻而非失败：待决记录保持权威，等待日后恢复
//
// # 怎么用
//
//	宿主：实现 InputResolver，用 agent.WithInputResolver 注入；不注入则用进程内策略。
//	应答：把 Inbound{ReplyTo: req.RequestID, ...} 经 channel.Send 送回运行。
//	返回值永远 fail-closed：取不到答案就不放行。
package input
