// Package extension names the one capability concept: a named, releasable
// bundle of callables and interceptors. Tools and hooks are not two things —
// they are the two positions one Extension may occupy.
//
// 扩展是框架唯一的能力概念：命名的、可释放的可调用与拦截器的捆。工具与钩子不是
// 两个东西——它们是同一个扩展可占据的两个位置。
//
// # 在项目中的位置
//
// 词汇层之上：只依赖 tools。agent 用它装配（WithExtension），内核的扩展集实现
// 安装与释放。两边都向下依赖这里，互不相识。
package extension

import (
	"context"

	"github.com/go-gocel/gocel/tools"
)

// Position names one orthogonal facet an Extension can occupy. A single
// extension may occupy either, both, or (in a degenerate case) neither.
//
// Position 命名扩展可占据的一个正交位置。单个扩展可占据其一、两者，或
// （退化情况下）都不占据。
type Position string

const (
	// PositionCallable is the callable-function facet: the extension exposes
	// one or more runtime.Callable values to the engine.
	//
	// PositionCallable 是可调用函数位置：扩展向引擎暴露一个或多个
	// runtime.Callable。
	PositionCallable Position = "callable"
	// PositionInterceptor is the extension-callback facet: the extension
	// registers interceptors on the session through Attach's registrar facet.
	// It is the one callback mechanism; observation goes to the event stream.
	//
	// PositionInterceptor 是扩展回调位置：扩展经 Attach 的注册器面向会话注册
	// 拦截器。它是唯一回调机制；观察走事件流。
	PositionInterceptor Position = "interceptor"
)

// ExtensionKind classifies how an extension was produced — the single axis
// that distinguishes a Go-authored extension from one compiled out of an
// external host blob. It is orthogonal to tools.Host (where the code came
// from).
//
// ExtensionKind 按扩展如何被生产分类——区分 Go 编写的扩展与从外部宿主
// 代码块编译出的扩展的唯一轴。它与 tools.Host（代码来自哪）正交。
type ExtensionKind string

const (
	// ExtensionKindNative marks an extension built directly in Go and shipped
	// in the binary.
	//
	// ExtensionKindNative 表示直接用 Go 构建、随二进制分发的扩展。
	ExtensionKindNative ExtensionKind = "native"
	// ExtensionKindExternal marks an extension compiled at runtime from a
	// host code blob (wasm/lua/mcp/…).
	//
	// ExtensionKindExternal 表示运行期从宿主代码块编译出的扩展
	// （wasm/lua/mcp/…）。
	ExtensionKindExternal ExtensionKind = "external"
)

// ExtensionInfo is the immutable, host-agnostic description of an installed
// extension. It is the single value callers read to enumerate what is
// installed without re-deriving identity from tool names.
//
// ExtensionInfo 是已安装扩展的不可变、宿主无关描述。调用方读取它即可枚举
// 已装内容，无需再从工具名反推身份。
type ExtensionInfo struct {
	// Name is the canonical extension identity (session-level registry key).
	// Name 是规范的扩展标识（会话级注册表键）。
	Name string
	// Kind says whether the extension is Go-authored or host-compiled.
	// Kind 表明扩展是 Go 编写还是宿主编译。
	Kind ExtensionKind
	// Source is the origin host tag ("go", "wasm", …), empty when unknown.
	// Source 是来源宿主标签（"go"、"wasm"…），未知时为空。
	Source tools.Host
	// Positions lists the facets the extension occupies.
	// Positions 列出扩展占据的位置。
	Positions []Position
	// Callables is the callable-position membership (names), possibly empty.
	// Callables 是 callable 位置的成员（名字），可为空。
	Callables []string
}

// ExtensionInfoer is an optional capability an Extension implements to
// describe itself precisely (source host, declared positions). When absent,
// Describe derives a default ExtensionInfo from Callables().
//
// ExtensionInfoer 是 Extension 可实现的可选能力，用于精确描述自身（来源
// 宿主、声明的位置）。缺失时，Describe 从 Callables() 推导默认 ExtensionInfo。
type ExtensionInfoer interface {
	Info() ExtensionInfo
}

// Extension is a hot-installable, releasable session-level capability unit —
// the single capability concept of the framework. Host adapters
// (mcp/wasm/lua/…) compile their own artifact into this contract; a native
// extension is simply one built in Go; the installing party owns installation
// and lifecycle.
//
// Extension 是可热装、可释放的会话级能力单元——框架唯一的能力概念。宿主
// 适配器（mcp/wasm/lua/…）把各自的 artifact 编译成本契约；原生扩展即直接用
// Go 构建的那一类。装载与生命周期由安装方负责。
type Extension interface {
	// Name is the extension's identity (namespace-qualified for external
	// hosts).
	// Name 是扩展标识（外部宿主为命名空间限定名）。
	Name() string

	// Callables returns the callable positions, possibly empty.
	// Callables 返回可调用位置，可为空。
	Callables() []tools.Callable

	// Attach binds the extension to its home at install time and returns the
	// closure that detaches whatever it bound, or nil when it binds nothing.
	// Home is handed over exactly here, never earlier: an extension learns
	// which set it lives in at install, not at assembly. The extension owns
	// what it binds; the session owns the detach lifetime. Observation is
	// not bound here — lifecycle frames travel on the event stream.
	//
	// Attach 在安装时把扩展绑定到它的家，返回摘除所绑一切的闭包；未绑定任
	// 何东西时返回 nil。家恰好在此、且仅在此移交：扩展在安装时而非装配时
	// 才知道自己栖身于哪个集合。绑定归扩展，摘除生命周期归安装方。观察不
	// 在此绑定——生命周期帧走事件流。
	Attach(h Home) (detach func())

	// Release frees the extension's resources (child process / wasm runtime /
	// connection). It is irreversible.
	// Release 释放扩展资源（子进程 / wasm 运行时 / 连接）。不可逆。
	Release() error
}

// Home is the extension's runtime home, handed over once at install time.
// It carries the two facets an extension may legitimately need from the set
// it lives in — the registrar for its interceptors, and the sink through
// which a host-compiled extension hot-swaps its callable catalog. Nothing
// about the home is asked for at assembly time; WithExtension stays the
// single assembly path.
//
// Home 是扩展的运行时的家，在安装时一次性移交。它携带扩展对其栖身集合可
// 合理需要的两个面——注册拦截器的注册器面，与宿主编译的扩展借以热替换自身可
// 调用目录的汇。家的任何部分都不在装配时索要；WithExtension 保持唯一装配路径。
type Home struct {
	// Registrar is the hooks facet: where interceptors are registered.
	// Registrar 是钩子面：拦截器注册之处。
	Registrar Registrar

	// Sink is the membership facet: a host-compiled extension replaces its
	// own callables through it when its source changes.
	// Sink 是成员面：宿主编译的扩展在源变化时经它替换自身可调用。
	Sink CallableSink
}

// Describe returns the authoritative ExtensionInfo for ext: the extension's
// own Info() when it implements ExtensionInfoer, otherwise a callables-derived
// default. It is the single derivation of an extension's info.
//
// Describe 返回 ext 的权威 ExtensionInfo：实现 ExtensionInfoer 时用扩展自身的
// Info()，否则用可调用推导的默认值。它是扩展信息的唯一推导。
func Describe(ext Extension) ExtensionInfo {
	if ie, ok := ext.(ExtensionInfoer); ok {
		info := ie.Info()
		if info.Name == "" {
			info.Name = ext.Name()
		}
		return info
	}
	return deriveInfo(ext.Name(), ext.Callables(), false)
}

// deriveInfo is the default ExtensionInfo derivation from a name, callables
// and whether hooks are registered. Kind is external when the callables
// declare a non-Go source.
//
// deriveInfo 是从名字、可调用工具与是否注册钩子推导默认 ExtensionInfo 的
// 实现。当可调用声明的来源非 Go 时 Kind 为 external。
func deriveInfo(name string, callables []tools.Callable, hasInterceptor bool) ExtensionInfo {
	names := make([]string, 0, len(callables))
	var source tools.Host
	for _, c := range callables {
		if c == nil {
			continue
		}
		names = append(names, c.Name())
		if source == "" {
			source = c.Meta().Source
		}
	}
	positions := make([]Position, 0, 2)
	if len(names) > 0 {
		positions = append(positions, PositionCallable)
	}
	if hasInterceptor {
		positions = append(positions, PositionInterceptor)
	}
	kind := ExtensionKindNative
	if source != "" && source != tools.HostGo {
		kind = ExtensionKindExternal
	}
	return ExtensionInfo{
		Name:      name,
		Kind:      kind,
		Source:    source,
		Positions: positions,
		Callables: names,
	}
}

// staticExtension is the default in-memory Extension built from existing
// values: a name, a set of callable tools, and a hook-registration function.
// It is the native-extension primitive.
//
// staticExtension 是从既有值（名字、一组可调用工具、一个钩子注册函数）构建的
// 默认内存扩展。它是原生扩展原语。
type staticExtension struct {
	name      string
	callables []tools.Callable
	attach    func(Home) func()
}

// NewExtension builds a minimal native Extension from a name, callables and
// an attach function. The name must be non-empty; attach may be nil for a
// callable-only (or degenerate) extension, and must return the closure that
// detaches whatever it bound.
//
// NewExtension 从名字、可调用与绑定函数构建最小原生扩展。名字必须非空；
// attach 可为 nil（仅可调用或退化扩展），且须返回摘除其所绑之物的闭包。
func NewExtension(name string, callables []tools.Callable, attach func(Home) func()) Extension {
	return &staticExtension{name: name, callables: callables, attach: attach}
}

func (e *staticExtension) Name() string { return e.name }
func (e *staticExtension) Callables() []tools.Callable {
	return e.callables
}
func (e *staticExtension) Release() error {
	return nil
}

// Attach delegates to the extension's attach function, or returns nil when
// it binds nothing.
//
// Attach 委托给扩展的绑定函数；未绑定任何东西时返回 nil。
func (e *staticExtension) Attach(h Home) func() {
	if e.attach == nil {
		return nil
	}
	return e.attach(h)
}

// Info implements ExtensionInfoer with a native description derived from the
// held callables and whether hooks are registered.
//
// Info 以原生描述实现 ExtensionInfoer，由所持可调用与是否注册钩子推导。
func (e *staticExtension) Info() ExtensionInfo {
	return deriveInfo(e.name, e.callables, e.attach != nil)
}

var (
	_ Extension       = (*staticExtension)(nil)
	_ ExtensionInfoer = (*staticExtension)(nil)
)

// CallableSink is the consumer-side port a compiled extension uses to hot-
// refresh its callable catalog (e.g. MCP tools/list_changed). It is defined
// here, in L1, next to the Extension/Registrar contracts, because the
// mechanism layer must depend on the contract, not the other way around;
// the installing party is the implementation.
//
// CallableSink 是编译后扩展用于热刷新可调用目录（如 MCP tools/list_changed）的
// 消费者侧端口。它定义在此处（L1），与 Extension/Registrar 契约同层，因为机制层
// 必须依赖契约而非反向；实现是安装方。
type CallableSink interface {
	// ReplaceExtensionCallables atomically replaces the callable membership of
	// the named extension, dropping callables it no longer exposes.
	//
	// ReplaceExtensionCallables 原子替换具名扩展的可调用成员，丢弃它不再暴露的
	// 可调用。
	ReplaceExtensionCallables(ctx context.Context, name string, callables []tools.Callable) error
}

// ── Interceptor registration ──────────────────────────────────────────────

// Registrar is how an extension registers the single callback mechanism —
// the Interceptor. Lifecycle observation travels on the event stream instead;
// there are no per-phase hook types. The returned function detaches the
// registration.
//
// Registrar 是扩展注册唯一回调机制（Interceptor）的途径。生命周期观测改走事件流；
// 不存在逐阶段的钩子类型。返回的函数摘除该注册。
type Registrar interface {
	// OnInterceptor registers an interceptor. The first registered
	// interceptor is outermost.
	//
	// OnInterceptor 注册一个拦截器。先注册者居最外层。
	OnInterceptor(fn tools.Interceptor) func()
}
