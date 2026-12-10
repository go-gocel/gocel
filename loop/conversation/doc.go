// Package conversation 是会话历史：循环往里追加产出，从它读取有界上下文。
//
// # 它是什么
//
// 内存中的活对话，以及"一段对话"的契约。window.Window 实现同一契约，装配时可互换。
//
// # 在项目中的位置
//
// loop 的叶子子包。只依赖 model。被 loop/react 驱动；被 agent、window、turn 使用。
//
// # 开放的 API
//
//	Conversation          契约：Append、Context、SetSystemPrompt
//	Memory                内存实现
//	NewConversation() *Memory
//
// # 怎么用
//
//	a.NewConversation() 由 agent 提供；需要压缩时改用 window.NewWindow。
package conversation
