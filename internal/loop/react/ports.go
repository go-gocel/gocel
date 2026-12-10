package react

import (
	"context"

	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/tools"
)

// Ports is the session-level mechanism set the Kernel drives for one run. It
// borrows the model, registry, hooks and state; it deliberately does NOT hold
// the per-run runctx.RunContext — identity and resources travel explicitly as a
// separate argument. There is no Register/Unregister: assembly belongs to the
// caller, not the ports.
//
// Ports 是 Kernel 为一次运行驱动的会话级机制集合。它借用
// model/registry/hooks/state；刻意不持有 per-run runctx.RunContext——身份与资源作为
// 独立参数显式传递。没有 Register/Unregister：装配属于
// 调用方，不属于端口。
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
