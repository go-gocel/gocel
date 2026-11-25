package contract

import (
	"context"

	"github.com/go-gocel/gocel/protocol"
)

// ModelExecutor is the interface engines use to interact with models and
// tools. It is the subset of Ports that engine implementations consume.
//
// ModelExecutor 是引擎用于与模型和工具交互的接口，是 Ports 的子集。
type ModelExecutor interface {
	CallModel(ctx context.Context, runCtx RunContext, msgs []*protocol.Message, opts ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error)
	CallModelStream(ctx context.Context, runCtx RunContext, msgs []*protocol.Message, opts ...protocol.GenOption) (protocol.StreamReader, error)
	ExecTools(ctx context.Context, runCtx RunContext, toolCalls []*protocol.Call) ([]*protocol.Message, error)
	CountTokens(ctx context.Context, msgs []*protocol.Message, opts ...protocol.GenOption) (int, error)
	ListTools(ctx context.Context) []Callable
}

// Ports is the session-level mechanism set the Kernel drives for one run. It
// borrows the model, registry, hooks and state; it deliberately does NOT hold
// the per-run RunContext — identity and resources travel explicitly as a
// separate argument. There is no Register/Unregister: assembly belongs to the
// caller, not the ports.
//
// Ports 是 Kernel 为一次运行驱动的会话级机制集合。它借用
// model/registry/hooks/state；刻意不持有 per-run RunContext——身份与资源作为
// 独立参数显式传递。没有 Register/Unregister：装配属于
// 调用方，不属于端口。
type Ports interface {
	ModelExecutor

	// State returns the shared state manager of these ports — the single
	// source of truth for cross-module and cross-agent state.
	//
	// State 返回本端口的共享状态管理器——跨模块、跨 Agent 状态的单一来源。
	State() StateManager

	// RunStep runs one loop step inside its lifecycle: it injects the step
	// cursor, emits a step_start frame, runs body, then emits a step_end
	// frame. Lifecycle is published on the event stream, not delivered
	// through hooks.
	//
	// RunStep 在一次循环步骤的生命周期内运行它：注入步骤游标、发出 step_start 帧、
	// 运行 body、再发出 step_end 帧。生命周期发布在事件流上，不经钩子投递。
	RunStep(ctx context.Context, runCtx RunContext, info *protocol.StepInfo, body func(context.Context, *protocol.StepInfo) (context.Context, *protocol.StepInfo, error)) (context.Context, *protocol.StepInfo, error)
}
