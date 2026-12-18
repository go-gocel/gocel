package extension

import (
	"context"

	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/model"
)

// Callable is the model-callable payload the runtime executes — the concrete
// type an Extension exposes at its callable position. Its Run receives the
// per-turn Run explicitly — the capability's view of the run (see Run). There is
// no socket and no ambient process state.
//
// Callable 是 runtime 执行的可调用负载——扩展在其 callable 位置暴露的具体
// 类型。其 Run 显式接收 per-turn Run——能力视角的运行（见 Run）。没有插座，也没有
// ambient 进程状态。
type Callable interface {
	Name() string
	Description() string
	Schema() map[string]any
	Meta() ToolMeta
	Run(ctx context.Context, env Run, argsJSON string) (string, error)
}

// ResultCallable is an optional Callable capability that attaches multimodal
// parts to a textual result.
//
// ResultCallable 是 Callable 的可选能力：在文本结果之外附加多模态内容片段。
type ResultCallable interface {
	Callable
	RunResult(ctx context.Context, env Run, argsJSON string) (string, []model.ContentPart, error)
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
	ResolveResource(ctx context.Context, env Run, effect admission.Effect, argsJSON string) (admission.Resource, error)
}
