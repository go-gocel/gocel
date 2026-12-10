package tools

// ToolKind classifies tools by how they are implemented and invoked — the
// single axis the kernel cares about. It is orthogonal to Host (where a tool
// comes from): a Host of any language (wasm/lua/js/rpc/…) all surface as
// ToolKindExternal, because the kernel only ever invokes them through the
// same minimal ExtInvoker contract.
//
// ToolKind 按「如何实现与调用」分类工具——内核唯一关心的轴。它与 Host（工具
// 从哪来）正交：任何语言的宿主（wasm/lua/js/rpc/…）都呈现为 ToolKindExternal，
// 因为内核永远只经同一个最小 ExtInvoker 契约调用它们。
type ToolKind string

const (
	// ToolKindFunction marks tools backed by plain Go functions.
	// ToolKindFunction 表示由普通 Go 函数实现的工具。
	ToolKindFunction ToolKind = "function"
	// ToolKindBuiltin marks tools built into a runtime subsystem. It is NOT
	// for external extensions — those are ToolKindExternal.
	// ToolKindBuiltin 表示运行时子系统内置的工具。它不用于外部扩展——外部扩展是
	// ToolKindExternal。
	ToolKindBuiltin ToolKind = "builtin"
	// ToolKindExternal marks tools backed by an external extension in any
	// language, invoked through the host-agnostic ExtInvoker contract. The
	// specific language/transport is carried by ToolMeta.Source (a Host), not
	// by this kind: adding a new language never changes the kernel.
	// ToolKindExternal 表示由任意语言的外部扩展实现的工具，经宿主无关的
	// ExtInvoker 契约调用。具体语言/传输由 ToolMeta.Source（一个 Host）承载，
	// 而非本 kind：新增语言永不改动内核。
	ToolKindExternal ToolKind = "external"
	// ToolKindAgent marks a tool that hands a task to another agent — the
	// host, not the framework, decides whether and how that agent runs.
	// ToolKindAgent 表示把任务交给另一个 agent 的工具——是否以及如何运行该
	// agent 由宿主而非框架决定。
	ToolKindAgent ToolKind = "agent"
)

// Host identifies the origin of a tool: which language or subsystem produced
// it. It is an OPEN set — any language can join by implementing the
// host-agnostic ExtInvoker contract and choosing its own Host tag. The kernel
// predefines only the anchors it must recognize semantically; external hosts
// (wasm/lua/js/rpc/…) are caller-chosen tags, never an enum the kernel grows.
//
// Host 标识工具的来源：哪个语言或子系统产生了它。它是开放集合——任何语言都
// 能通过实现宿主无关的 ExtInvoker 契约、自选一个 Host 标签加入。内核只预置
// 必须语义识别的锚点；外部宿主（wasm/lua/js/rpc/…）是调用方自选标签，而非
// 内核不断增长的枚举。
type Host string

const (
	// HostGo marks tools backed by Go functions (the tools/* builtins).
	// HostGo 表示由 Go 函数实现的工具（tools/* 内置）。
	HostGo Host = "go"
	// HostWasm marks tools compiled from a WASM module.
	// HostWasm 表示由 WASM 模块编译出的工具。
	HostWasm Host = "wasm"
	// HostLua marks tools compiled from a Lua script.
	// HostLua 表示由 Lua 脚本编译出的工具。
	HostLua Host = "lua"
	// HostJSONRPC marks tools served by a cross-process JSON-RPC host.
	// HostJSONRPC 表示由跨进程 JSON-RPC 宿主提供的工具。
	HostJSONRPC Host = "jsonrpc"
	// HostMCP marks tools bridged from an MCP server. The server is an
	// external capability reached through the ext host contract; the Go
	// adapter that presents it surface as ToolKindExternal.
	// HostMCP 表示从 MCP 服务器桥接的工具。服务器是经 ext 宿主契约抵达的外部
	// 能力；把它呈现出来的 Go 适配器呈现为 ToolKindExternal。
	HostMCP Host = "mcp"
	// HostSkill marks tools produced by a skill directory (authored
	// instructions, a self-evolution SOP); presented through the ext host
	// contract as ToolKindExternal.
	// HostSkill 表示由技能目录产出的工具（编写出的指引、自进化 SOP）；经 ext
	// 宿主契约呈现为 ToolKindExternal。
	HostSkill Host = "skill"
)

// ToolMeta carries metadata about a tool including its kind, source,
// effects and cooperative timeout.
//
// ToolMeta 携带工具的元数据，包括种类、来源、副作用和协作式超时。
type ToolMeta struct {
	Kind    ToolKind
	Source  Host
	Version string
	// Effects declares the side-effect classes of this tool. The permission
	// system judges one Request per declared effect; an empty slice means
	// "undeclared" and is treated conservatively.
	//
	// Effects 声明本工具的副作用类别。权限系统按每个已声明的作用各裁判一个
	// Request；空切片表示“未声明”，按保守档处理。
	Effects []Effect
	// Provided is the effect set the originating host physically provides
	// (sandbox capability), declared once at host registration. It is
	// meaningful only for external tools (Kind == ToolKindExternal);
	// in-process tools have no host boundary and report the full set via
	// runtime.ProvidedEffects. A zero value for an external tool means the
	// host provides nothing (fail-closed), not "everything".
	//
	// Provided 是来源宿主物理提供的副作用集合（沙箱能力），在宿主注册时声明一次。
	// 仅对外部工具（Kind == ToolKindExternal）有意义；进程内工具没有宿主边界，由
	// runtime.ProvidedEffects 报告全集。外部工具的零值表示宿主什么都不提供
	// （fail-closed），而非“全部”。
	Provided EffectSet
	// TimeoutMs declares the tool's cooperative execution budget in
	// milliseconds; 0 = no declared budget.
	//
	// TimeoutMs 声明工具的协作式执行预算（毫秒）；0 = 未声明。
	TimeoutMs int64
}

// ToolInfo provides a summary of a tool for LLM function-calling schemas.
//
// ToolInfo 提供工具摘要，用于 LLM 函数调用 schema。
type ToolInfo struct {
	Name        string
	Description string
	Parameters  map[string]any
	Kind        ToolKind
}
