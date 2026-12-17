package react

import "github.com/go-gocel/gocel/internal/model"

// AgentInput is the input to an Agent's Run method: the messages to run, the
// system prompt, and options.
//
// Messages is the one entry point for conversation input, and its contract is
// single and explicit: they are *appended* to the conversation the run drives,
// never a replacement for it. A run whose conversation already exists (a root
// turn over a session's durable conversation) therefore carries only the new
// turn; a run whose conversation starts empty (a spawned child) carries the
// child's complete context in the same field. Callers must not replay existing
// conversation content — a prior transcript or a previous result's trace — into
// Messages: the conversation is the single source of truth, and replayed
// content would be committed a second time.
//
// AgentInput 是 Agent Run 方法的输入：要运行的消息、系统提示词与选项。
//
// Messages 是对话输入的唯一入口，其契约单一且明确：它们被**追加**到本次运行所
// 驱动的 conversation，绝非替换。目标 conversation 已存在（对会话持久 conversation
// 的 root turn）时，故只承载新的一轮；目标 conversation 新建为空（派生子运行）
// 时，同一字段承载子运行的完整上下文。调用方不得把既有会话内容——先前记录或上
// 一结果的轨迹——回放进 Messages：会话是单一来源，回放内容会被再提交一次。
type AgentInput struct {
	// Messages are appended to the run's conversation; see the type doc for the
	// single rule and its two cases.
	//
	// Messages 被追加到本次运行的 conversation；单一规则与两种情形见类型文档。
	Messages     []*model.Message
	SystemPrompt string
	// StreamMode requests per-token streaming generation from the engine.
	// It is a generation-mode setting, not a transport concern: whether a
	// consumer watches events is decided by its channel subscription.
	//
	// StreamMode 请求引擎逐 token 流式生成。它是生成模式设置而非通道面；
	// 消费方是否看事件由其通道订阅决定。
	StreamMode bool
	MaxSteps   int
	Meta       map[string]any
}
