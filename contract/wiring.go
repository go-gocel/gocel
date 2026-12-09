package contract

import (
	"github.com/go-gocel/gocel/protocol"
)

// Wiring is the assembly port of the framework: the single seam through which
// an assembler materializes the concrete session-level mechanisms (channel,
// registry, shared state, hooks) and the per-run Ports and RunContext. An
// assembler therefore depends only on this L1 port and never imports an
// implementation package, so a test can inject a mock.
//
// Wiring 是框架的组装端口：组装方借此唯一缝隙物化具体会话级机制
// （channel/registry/state/hooks）与 per-run 的 Ports、RunContext。组装方由此
// 只依赖该 L1 端口，绝不 import 实现包，测试因此可注入 mock。
type Wiring interface {
	// NewChannel builds the session message channel.
	// NewChannel 构建会话消息通道。
	NewChannel() Channel

	// NewRegistry builds the mutable callable set.
	// NewRegistry 构建可变可调用集。
	NewRegistry() Registry

	// NewStateManager builds the shared state manager.
	// NewStateManager 构建共享状态管理器。
	NewStateManager() StateManager

	// NewHooks builds the session hook collection, returned as the
	// registration face handed to extensions. It also implements FrameSource
	// over ch, so a module registered on it observes the session's lifecycle
	// frames. ch may be nil (an isolated registrar; modules then receive no
	// frame observations).
	//
	// NewHooks 构建会话钩子集合，以交给扩展的注册面返回。它同时在 ch 之上实现
	// FrameSource，使在其上注册的模块能观测会话的生命周期帧。ch 可为 nil
	// （隔离注册器；模块此时收不到帧观测）。
	NewHooks(ch Channel) Registrar

	// NewPorts builds the per-run mechanism set over the given session-level
	// pieces.
	//
	// NewPorts 在给定会话级部件之上构建 per-run 机制集合。
	NewPorts(spec PortsSpec) Ports

	// NewRunContext builds the per-run explicit environment.
	// NewRunContext 构建 per-run 显式环境。
	NewRunContext(spec RunContextSpec) RunContext

	// NewConversation builds the session's live conversation.
	// NewConversation 构建会话的活会话历史。
	NewConversation() Conversation

	// NewKernel builds the agent loop the assembler drives.
	// NewKernel 构建组装方驱动的 Agent 循环。
	NewKernel() Kernel
}

// PortsSpec names the session-level pieces a per-run Ports borrows. It mirrors
// the assembly inputs so the Wiring implementation can wire concrete
// mechanisms without the assembler naming a concrete type.
//
// PortsSpec 命名 per-run Ports 借用的会话级部件。它镜像组装输入，
// 使 Wiring 实现能接线具体机制，而组装方无需命名任何具体类型。
type PortsSpec struct {
	Model     protocol.ChatModel
	Registry  Registry
	Hooks     Registrar
	AgentName string
	State     StateManager
}

// RunContextSpec names the inputs of a per-run RunContext. Facts is the
// authoritative facts reader given to the run; Sampler is the run's model-call
// capability (nil when the run has no model).
//
// RunContextSpec 命名 per-run RunContext 的输入。Facts 是交给运行权威事实读取器；
// Sampler 是本运行的模型调用能力（运行未接模型时为 nil）。
type RunContextSpec struct {
	SessionID  string
	Invocation string
	RunPath    string
	Workspace  Workspace
	State      StateManager
	Channel    Channel
	Facts      func() protocol.RuntimeFacts
	Sampler    Sampler

	// Policy is the run's declarative permission source, installed into the
	// run's RunContext and enforced by the kernel. nil means AllowAllEffects.
	//
	// Policy 是本运行声明式的权限来源，装入运行的 RunContext 并由内核强制。
	// nil 表示 AllowAllEffects。
	Policy Policy

	// InputResolver is the run's human-in-the-loop execution strategy. nil
	// means the in-process strategy (blocking on the channel).
	//
	// InputResolver 是本运行的人工介入执行策略。nil 表示进程内策略（在通道上
	// 阻塞）。
	InputResolver InputResolver
}
