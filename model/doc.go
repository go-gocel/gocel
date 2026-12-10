// Package model 回答一个问题：对模型说什么、模型回了什么。
//
// 它是消息词汇的唯一拥有者：一次模型调用的输入（Message、GenOption）、输出
// （Message、TokenUsage、StreamReader）、以及对提供方的统一要求（ChatModel）。
// 具体 HTTP/SSE 传输在 model/transport，各提供方的线协议在 model/openai、
// model/anthropic、model/gemini。挑选哪家提供方是装配的事（bundle.NewModel），
// 本包不认识任何一家。
//
// # 在项目中的位置
//
// 叶子模块：只依赖标准库。loop/exec 用 ChatModel 发起调用、用 StreamReader 收流；
// tools 的结果要变成 Message；window 按消息算预算；session 存 Message。
// 子包（transport、各家适配器）依赖本包，本包不依赖它们。
//
// # 提供的功能
//
// 一、消息
//
//	Message        一次对话中的一条：Role、Content（文本）、ContentParts（多模态）、
//	               ReasoningContent（推理内容）、ToolCalls / ToolCallID / ToolName
//	               （工具调用与结果）、Usage（本次调用用量）、Meta（不序列化的附注）
//	Role           System / User / Assistant / Tool
//	Call           模型发出的一次工具调用（ID、名称、参数 JSON）；ToolCallFunction 是其
//	               线协议形态
//	New*Message    构造 system / user / assistant / tool 消息；*Multimodal 变体带内容块
//	CloneMessage(s) 深拷贝：消息在会话、窗口、调用方之间共享时互不影响
//	TokenUsage     用量：PromptTokens / CompletionTokens / TotalTokens / CacheReadTokens /
//	               CacheWriteTokens
//	MetaUsage      Message.Meta 中流式提供方上报用量的键
//
// 二、内容
//
//	ContentPart   多模态内容的一块：文本、图片 URL、图片/音频/视频/文件数据
//	ContentType   块的类型；New*Part 构造各类块
//	ImageContent / MediaContent / FileContent   各类块的载荷
//
// 三、调用的配置
//
//	GenOption     一次调用的选项：WithTools、WithTemperature、WithMaxTokens、WithTopP、
//	              WithStop、WithResponseFormat
//	GenConfig     选项落到的配置结构（提供方适配器读它）
//	ResponseFormat / ResponseFormatJSON / ResponseFormatJSONSchema   结构化输出
//	ToolInfo      告诉模型"有这么个工具"：名称、描述、参数 schema、种类
//
// 四、对提供方的要求
//
//	ChatModel       提供方契约：Generate（同步补全）、Stream（流式补全）、CountTokens
//	ContextWindower 可选能力：模型知道自己的上下文窗口大小（token 数）
//	NamedModel      可选能力：模型有自己的名字
//	StreamReader    Stream 的返回值：Recv 逐块读到 EOF，Done 报告流结束，Close 释放
//	EstimateTokens  没有提供方时的 token 估算（按字符加权）
//
// 五、错误
//
//	ModelError   提供方失败的统一形态：Code、Model、Message、Retryable、Cause
//	            （可 Unwrap）
//	ErrorCode   CodeModelError
//
// # 怎么用
//
// 实现一个提供方：实现 ChatModel，用 transport 发请求，把线协议翻译成本包的
// Message。装配一个 agent：把 ChatModel 交给 agent.WithModel，默认工具箱里的
// 提供方用 bundle.NewModel 选。调用模型永远经循环（loop/exec），不直接调
// Generate/Stream。
package model
