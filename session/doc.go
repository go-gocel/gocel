// Package session 回答一个问题：一段对话是谁、记了什么、存在哪里。
//
// 它是对话身份与记录词汇的唯一拥有者：会话 id、一次调用 id、会话内容（消息 +
// 压缩检查点）、一轮运行的结果，以及把这些落到磁盘的存储。
//
// # 在项目中的位置
//
// 叶子模块：只依赖 model。loop/react 产出 Result；window 读写 Compaction；
// agent 用 SessionID 为每次运行编号；宿主用 Store 把会话持久化。
//
// # 提供的功能
//
// 一、身份
//
//	SessionID()            新的会话 id（"sess_" 前缀）
//	NewInvocationID()      新的一次调用 id（"inv_" 前缀）
//	AgentNameFromRunPath() run path 以 "/" 分隔的末段 = agent 名（run path 不嵌套，
//	                       取末段只是让自行拼 path 的宿主得到同一答案）
//
// 二、记录
//
//	SessionContent        一段会话：ID、Messages、Compaction（压缩检查点）、
//	                       CreatedAt / UpdatedAt
//	  .Touch()             刷新 UpdatedAt
//	NewSessionContent()    新建带身份与时间戳的空会话
//	Compaction             压缩检查点：Summary（摘要）、FirstKept（从此轮起原样
//	                       保留）、TokensBefore（压缩前大小）。由 window 生成，
//	                       会话负责记录
//	SessionRecord          任何可存入 Store 的记录要满足的接口：
//	                       SessionID / SessionCreatedAt / SessionUpdatedAt
//
// 三、一轮运行的结果
//
//	Result                 一轮怎么结束的：Content（最终回答）、Messages（本轮轨迹）、
//	                       TokenUsage、Reason、Err
//	  .IsSuccess() / .IsFailure() / .LastMessage()
//	TerminateReason        结束原因：Finished / MaxSteps / Aborted / Canceled /
//	                       Error / AwaitingInput（Unknown 为零值）
//	AbortError             以给定原因中止运行的错误；DefaultAbortReason 是默认原因
//
// 四、持久化
//
//	SessionStore[T]        存储契约：Load / Save / Delete / List
//	Open[T](dir)           在 dir 上打开一个文件存储（每个会话一个 JSON 文件）
//	  .Dir() / .Load() / .Save() / .Delete() / .List()
//	ErrSessionNotFound     Load 一个不存在的会话时返回
//
// # 怎么用
//
//	内存会话由 loop 提供（loop/conversation），需要落盘时用 session.Open[SessionContent](dir)
//	并实现 SessionRecord 的自定义记录类型直接复用 Store。运行结果永远由循环产出，
//	调用方只读 Result。
package session
