package loop

import (
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/channel"
	extensioncontract "github.com/go-gocel/gocel/extension/contract"
	"github.com/go-gocel/gocel/input"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/tools"
	"github.com/go-gocel/gocel/workspace"
)

// PortsSpec names the session-level pieces a per-run react.Ports borrows.
// It mirrors the assembly inputs so Assemble can wire the concrete mechanisms
// without the caller naming a concrete type.
//
// PortsSpec 命名 per-run react.Ports 借用的会话级部件。它镜像装配输入，使 Assemble
// 能接线具体机制，而调用方无需命名任何具体类型。
type PortsSpec struct {
	Model     model.ChatModel
	Registry  tools.Registry
	Hooks     extensioncontract.Registrar
	AgentName string
	State     state.StateManager
}

// RunContextSpec names the inputs of a per-run runctx.RunContext.
//
// RunContextSpec 命名 per-run runctx.RunContext 的输入。
type RunContextSpec struct {
	SessionID     string
	Invocation    string
	RunPath       string
	Workspace     workspace.Workspace
	State         state.StateManager
	Channel       channel.Channel
	Environment   func() map[string]any
	Sampler       model.Sampler
	Policy        admission.Policy
	InputResolver input.InputResolver
}
