// Package conversation 是会话状态的契约：内核往实现里追加产出，从它读取有界上下文。
//
// # 它是什么
//
// 一个端口：Append、Context、SetSystemPrompt。它不拥有实现——实现方拥有持久化
// 与上下文窗口策略。默认实现是 window.Window，由 agent 装配时构建。
//
// # 在项目中的位置
//
// loop 的叶子子包。只依赖 model。被 loop/react 驱动；被 agent、window、turn 使用。
//
// # 开放的 API
//
//	Conversation          契约：Append、Context、SetSystemPrompt
//
// # 怎么用
//
//	a.NewConversation() 由 agent 提供，默认即 window 策略；需要自定义时实现本
//	契约并把实例传给 RunTurn。
package conversation
