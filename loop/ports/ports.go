// Package ports is the contract between the loop and the execution layer:
// what the ReAct loop may ask of the machinery that calls models and runs
// tools. The loop (loop/react) consumes it; the executor (loop/exec)
// implements it; the assembler injects one into the other. It sits below both
// so neither has to import the other.
//
// Package ports 是循环与执行层之间的契约：ReAct 循环可以向"调模型、跑工具"的机制
// 索取什么。loop/react 消费它，loop/exec 实现它，装配者把后者注入前者。它位于二者
// 之下，使二者互不 import。
package ports

import (
	"context"

	"github.com/go-gocel/gocel/loop/runctx"
	"github.com/go-gocel/gocel/loop/state"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/tools"
)

// ModelExecutor is the model-and-tool face of the machinery: synchronous and
// streaming model calls, batch tool execution, token counting and the tool
// listing. Every method takes the run explicitly.
//
// ModelExecutor 是机制的模型与工具面：同步与流式模型调用、批量工具执行、token 计数
// 与工具清单。每个方法都显式接收运行环境。
type ModelExecutor interface {
	CallModel(ctx context.Context, runCtx runctx.RunContext, msgs []*model.Message, opts ...model.GenOption) (*model.Message, *model.TokenUsage, error)
	CallModelStream(ctx context.Context, runCtx runctx.RunContext, msgs []*model.Message, opts ...model.GenOption) (model.StreamReader, error)
	ExecTools(ctx context.Context, runCtx runctx.RunContext, toolCalls []*model.Call) ([]*model.Message, error)
	CountTokens(ctx context.Context, msgs []*model.Message, opts ...model.GenOption) (int, error)
	ListTools(ctx context.Context) []tools.Callable
}

// Ports is the session-level mechanism set the kernel drives for one run. It
// borrows the model, registry, hooks and state; it deliberately does NOT hold
// the per-run RunContext — identity and resources travel explicitly as a
// separate argument. There is no Register/Unregister: assembly belongs to the
// caller, not to the ports.
//
// Ports 是 Kernel 为一次运行驱动的会话级机制集合。它借用
// model/registry/hooks/state；刻意不持有 per-run RunContext——身份与资源作为独立参数
// 显式传递。没有 Register/Unregister：装配属于调用方，不属于端口。
type Ports interface {
	ModelExecutor

	// State returns the shared state manager of these ports — the single
	// source of truth for cross-module and cross-agent state.
	//
	// State 返回本端口的共享状态管理器——跨模块、跨 Agent 状态的单一来源。
	State() state.StateManager

	// RunStep runs one loop step inside its lifecycle: it injects the step
	// cursor, emits a step_start frame, runs body, then emits a step_end
	// frame. Lifecycle is published on the event stream, not delivered
	// through hooks.
	//
	// RunStep 在一次循环步骤的生命周期内运行它：注入步骤游标、发出 step_start 帧、
	// 运行 body、再发出 step_end 帧。生命周期发布在事件流上，不经钩子投递。
	RunStep(ctx context.Context, runCtx runctx.RunContext, info *StepInfo, body func(context.Context, *StepInfo) (context.Context, *StepInfo, error)) (context.Context, *StepInfo, error)
}

// StepInfo describes one loop step to its lifecycle: which agent, which step
// of how many, the messages the step produced, and whether it asked for
// tools. The loop fills it in before RunStep and may update it in the body.
//
// StepInfo 向步骤生命周期描述一个循环步骤：哪个 agent、第几步（共几步）、本步骤产出
// 的消息、是否请求了工具。循环在 RunStep 前填好，并可在 body 中更新。
type StepInfo struct {
	AgentName    string
	Messages     []*model.Message
	StepIndex    int
	MaxSteps     int
	HasToolCalls bool
}
