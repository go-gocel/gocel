package contract

import (
	"context"

	"github.com/go-gocel/gocel/protocol"
)

// Callable is the model-callable payload the runtime executes — the concrete
// type an Extension exposes at its callable position. Its Run receives the
// per-turn RunContext explicitly — the single source of Workspace/State/Channel/
// Environment. There is no socket and no ambient process state.
//
// Callable 是 runtime 执行的可调用负载——扩展在其 callable 位置暴露的具体
// 类型。其 Run 显式接收 per-turn RunContext——Workspace/State/Channel/Environment 的单一
// 来源。没有插座，也没有 ambient 进程状态。
type Callable interface {
	Name() string
	Description() string
	Schema() map[string]any
	Meta() protocol.ToolMeta
	Run(ctx context.Context, env RunContext, argsJSON string) (string, error)
}

// ResultCallable is an optional Callable capability that attaches multimodal
// parts to a textual result.
//
// ResultCallable 是 Callable 的可选能力：在文本结果之外附加多模态内容片段。
type ResultCallable interface {
	Callable
	RunResult(ctx context.Context, env RunContext, argsJSON string) (string, []protocol.ContentPart, error)
}

// RegistryReader is the read-only face of the callable set. It is what
// consumers see; every write goes through the mutable Registry.
//
// RegistryReader 是可调用集的只读面。调用方看到的是它；一切写经可变
// Registry（单一写入口）。
type RegistryReader interface {
	List(ctx context.Context) []Callable
	Get(ctx context.Context, name string) Callable
	// SchemaTokens returns the estimated token cost of all registered tool
	// schemas, computed from the actual JSON serialisation of each
	// Callable.Schema(). The value is cached and only recomputed when the
	// tool set changes, so callers may use it in the hot path.
	//
	// SchemaTokens 返回全部已注册工具 schema 的预估 token 开销，由每个
	// Callable.Schema() 的实际 JSON 序列化精确计算得出。该值被缓存，仅在工具集
	// 变更时重算，故调用方可于热路径使用。
	SchemaTokens() int
}

// Registry is the mutable callable set the assembly writes through. It is an
// exported contract because the installing party takes it as its construction
// input; every other consumer reaches callables through RegistryReader instead.
//
// Registry 是组装写入的可变可调用集。它是导出契约，因为安装方把它作为构造输入；
// 其他消费者一律经 RegistryReader 触及可调用。
type Registry interface {
	RegistryReader
	Add(ctx context.Context, callable Callable) error
	Remove(ctx context.Context, name string) error

	// Apply atomically set-replaces the callable membership: upsert holds the
	// callables to add or replace, remove names those to drop. A reader
	// observes the old set or the new set, never a mix.
	//
	// Apply 原子地集合替换可调用成员：upsert 为要新增或替换的可调用，remove
	// 为要删除的名字。读者只会观察到旧集合或新集合，绝不会看到混合态。
	Apply(ctx context.Context, upsert []Callable, remove []string) error
}

var conservativeFallback = []protocol.Effect{protocol.EffectWrite, protocol.EffectExec}

// EffectiveEffects returns the callable's declared effects, or the
// conservative default when none are declared.
//
// EffectiveEffects 返回可调用声明的副作用；未声明时返回保守默认。
func EffectiveEffects(c Callable) []protocol.Effect {
	effects := c.Meta().Effects
	if len(effects) == 0 {
		return append([]protocol.Effect(nil), conservativeFallback...)
	}
	return append([]protocol.Effect(nil), effects...)
}

// ProvidedEffects returns the effects the callable's origin physically
// provides. The sandbox question only exists at an external host boundary:
// in-process callables (functions, builtins, agents) have none and report
// the full set; an external callable reports exactly what its host declared
// at registration (zero = nothing, fail-closed).
//
// ProvidedEffects 返回可调用来源物理提供的副作用。沙箱问题只存在于外部宿主边界：
// 进程内可调用（函数、内置、agent）没有该边界，报告全集；外部可调用报告宿主在
// 注册时声明的集合（零值 = 什么都不提供，fail-closed）。
func ProvidedEffects(c Callable) protocol.EffectSet {
	if c.Meta().Kind == protocol.ToolKindExternal {
		return c.Meta().Provided
	}
	return protocol.AllEffects()
}

// FromInfo converts a Callable to its ToolInfo representation.
//
// FromInfo 将 Callable 转换为 ToolInfo 表示。
func FromInfo(c Callable) *protocol.ToolInfo {
	return &protocol.ToolInfo{
		Name:        c.Name(),
		Description: c.Description(),
		Parameters:  c.Schema(),
		Kind:        c.Meta().Kind,
	}
}

// FromCallables converts a slice of Callables to a ToolInfo slice.
//
// FromCallables 将可调用切片转换为 ToolInfo 切片。
func FromCallables(callables []Callable) []*protocol.ToolInfo {
	infos := make([]*protocol.ToolInfo, len(callables))
	for i, c := range callables {
		infos[i] = FromInfo(c)
	}
	return infos
}

// NormalizeToolCall normalizes a tool call's ID, type, and arguments.
//
// NormalizeToolCall 标准化工具调用的 ID、类型和参数。
func NormalizeToolCall(tc *protocol.Call) {
	if tc == nil {
		return
	}
	if tc.Type == "" {
		tc.Type = "function"
	}
	if tc.ID == "" {
		tc.ID = "call_" + protocol.SessionID()
	}
	if tc.Function.Arguments == "" {
		tc.Function.Arguments = "{}"
	}
}

// ResourceResolver is an optional Callable capability: it names the resource
// each declared effect falls on, resolved from the call's arguments against
// the run's workspace. The permission system judges an effect together with
// its resource, so a tool that writes a file must say which file. An effect
// the tool does not resolve is judged on NoResource.
//
// ResourceResolver 是 Callable 的可选能力：按运行的 workspace 从调用参数解析出每个
// 已声明作用所落的资源。权限系统把作用与其资源一并裁判，故写文件的工具必须说明
// 写哪个文件。工具未解析的作用按 NoResource 裁判。
type ResourceResolver interface {
	Callable
	// ResolveResource returns the resource of effect for this call, or nil
	// when the effect has no addressable target.
	// ResolveResource 返回本次调用中 effect 所落的资源；作用无可寻址目标时返回 nil。
	ResolveResource(ctx context.Context, env RunContext, effect protocol.Effect, argsJSON string) (protocol.Resource, error)
}
