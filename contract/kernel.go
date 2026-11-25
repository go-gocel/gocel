package contract

import (
	"context"

	"github.com/go-gocel/gocel/protocol"
)

// Kernel executes the agent loop. It is the Kernel port: it receives the
// per-run RunContext explicitly — identity and resources never travel
// through context.Context — plus the session-level Ports it drives and the
// run input.
//
// Kernel 执行 Agent 循环。它是 Kernel 端口：显式接收 per-run
// RunContext——身份与资源绝不经 context.Context 传递——外加它驱动的会话级
// Ports 与本轮输入。
type Kernel interface {
	Run(ctx context.Context, runCtx RunContext, ports Ports, input *KernelInput) *protocol.Result
}

// KernelInput is the input for one Kernel run.
//
// KernelInput 是 Kernel 单次循环的输入。
type KernelInput struct {
	// AgentName identifies the agent for step hooks and events.
	// AgentName 标识 Agent，用于步骤钩子与事件。
	AgentName string

	// Conversation is the live state the loop drives. The loop appends the
	// produced messages to it and reads the bounded context from it.
	//
	// Conversation 是循环驱动的活状态。循环向其追加产出消息，并从其读取有界
	// 上下文。
	Conversation Conversation

	// Input is this run's new user messages. The loop appends them to the
	// conversation before the first model call; they are not yet part of it.
	//
	// Input 是本轮新用户消息。循环在首次模型调用前把它们追加进会话；它们此前
	// 不属于会话。
	Input []*protocol.Message

	// InitialGenOpts configures model calls made by the loop.
	// InitialGenOpts 是循环中模型调用的生成选项。
	InitialGenOpts []protocol.GenOption

	// MaxSteps is the step budget; <= 0 falls back to the engine's own
	// budget (the WithMaxSteps option, or the built-in default). A positive
	// value wins over WithMaxSteps.
	//
	// MaxSteps 是步数预算；<= 0 时使用引擎自身的预算（WithMaxSteps 选项或
	// 内置默认值）。正值优先于 WithMaxSteps。
	MaxSteps int

	// StreamMode requests per-token streaming generation.
	// StreamMode 请求逐 token 流式生成。
	StreamMode bool
}

// KernelFunc adapts a plain function to Kernel.
//
// KernelFunc 把普通函数适配为 Kernel。
type KernelFunc func(ctx context.Context, runCtx RunContext, ports Ports, input *KernelInput) *protocol.Result

// Run implements Kernel.
// Run 实现 Kernel。
func (f KernelFunc) Run(ctx context.Context, runCtx RunContext, ports Ports, input *KernelInput) *protocol.Result {
	return f(ctx, runCtx, ports, input)
}

var _ Kernel = KernelFunc(nil)
