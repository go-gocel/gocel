// Package window 把一段对话压进模型的上下文窗口：按轮次与 token 预算裁剪，超出时把
// 最早的轮次压缩成一条摘要（Compaction），并把它持久化到会话。
//
// # 它是什么
//
// 上下文预算策略，同时是一段会话历史（实现 conversation.Conversation）。
//
// # 在项目中的位置
//
// 顶层能力面。依赖 model、session 与 loop/conversation 的契约。由宿主构造并作为
// agent.RunTurn 的会话传入，替代内存会话。
//
// # 开放的 API
//
//	Window / NewWindow(Settings) *Window   窗口及其构造
//	Settings                                RoundBudget（保留最近几轮）、TokenBudget（token 上限）、
//	                                        FixedOverhead、Summarizer（压缩摘要的生成方式）
//	Append / Context / SetSystemPrompt      conversation.Conversation 的实现
//	Compact(ctx) / Compaction() / Restore(cp)   立即压缩、读取检查点、从会话恢复
//	Elision() / Occupancy() / Transcript()  被裁掉的轮数、token 占用、完整转录
//	CompactionRequest / CompactionSystemPrompt   生成压缩请求文本
//
// # 怎么用
//
//	w := window.NewWindow(window.Settings{TokenBudget: 120000})
//	res, _ := a.RunTurn(ctx, w, input)
//	cp := w.Compaction()   // 存进 session，下次 Restore
package window
