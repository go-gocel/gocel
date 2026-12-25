package host

import (
	"context"
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-gocel/gocel/internal/extension/abi"
)

// Artifact is the compiled product of a host: zero or more callable
// positions (Callables), an optional interceptor position (Interceptors), or
// both. A host that only exposes callable functions fills Callables; one that
// only subscribes to lifecycle events sets Interceptors; one that does both
// sets both.
//
// Callables carries 0..N entries because a single host blob may expand into
// many callables: an MCP server advertises a catalog, a skill root holds many
// skills. A host that exposes exactly one anonymous function (wasm/lua/jsonrpc)
// leaves Ext.Name empty; the install path fills identity from the caller.
// A host that expands a catalog names each callable itself (Ext.Name
// non-empty), because only the host knows the names at compile time.
//
// Artifact 是宿主的编译产物：0..N 个可调用位置（Callables）、可选的拦截器
// 位置（Interceptors），或两者兼有。只暴露可调用函数的宿主填 Callables；只订阅
// 生命周期事件的宿主设 Interceptors；两者兼有的设两者。
type Artifact struct {
	// Callables are the callable positions, in host-defined order. Empty means
	// the host exposes no callable function.
	// Callables 是可调用位置，顺序由宿主决定。为空表示宿主不暴露可调用函数。
	Callables []CallableSpec

	// Interceptors is the interceptor position, or nil if the host does not
	// subscribe to lifecycle events.
	// Interceptors 是拦截器位置；宿主不订阅生命周期事件时为 nil。
	Interceptors abi.ExtHooks

	// Reload, when non-nil, is the one host-driven, post-install seam: the
	// host's underlying catalog can change after compile (an MCP server may
	// advertise tools/list_changed), and this is how it reports that. The
	// lifecycle manager starts Reload once after a successful install and
	// stops it (by canceling ctx) on removal or same-name replacement.
	//
	// Reload runs until ctx is done, calling publish with a freshly compiled
	// Artifact each time the catalog changes. The manager hot-swaps the
	// extension's tool set in place — no remove-then-add race, no restart of
	// the live resource. A published artifact the manager can no longer apply
	// (the extension was removed or replaced) is discarded and its resources
	// closed by the manager. A recompiled artifact MUST leave Reload nil, or
	// it would subscribe a second watcher.
	//
	// Reload receives its own context from the manager — not the install
	// call's, which is canceled the moment the tool call returns — so a host
	// must NOT tie its resource's lifetime to it.
	//
	// Reload 是唯一的宿主驱动、安装后接入的缝：宿主的底层目录可在编译后变化
	// （MCP 服务可能声明 tools/list_changed），这是它报告变化的方式。lifecycle
	// 管理器在成功安装后启动一次 Reload，并在卸载或同名替换时（经取消 ctx）停止
	// 它。
	//
	// Reload 运行至 ctx 结束，每次目录变化时调用 publish 送出新编译的 Artifact。
	// 管理器就地热替换扩展的工具集——无 remove-then-add 竞态，不重启活动资源。
	// 管理器已无法应用的产物（扩展被卸载或替换）被丢弃，其资源由管理器关闭。
	// 重新编译的产物必须让 Reload 为 nil，否则会订阅出第二个观察者。
	//
	// Reload 由管理器传入自己的 context——而非安装调用的（工具调用一返回即
	// 取消）——故宿主绝不可把资源生命周期绑定到它。
	Reload func(ctx context.Context, publish func(Artifact))
}

// CallableSpec pairs one tool's pure-data description with its executable half.
// Ext.Name empty marks the anonymous single-tool shape (wasm/lua/jsonrpc);
// a non-empty Ext.Name marks a host-named tool from a multi-tool catalog.
//
// CallableSpec 把一个工具的纯数据描述与其可执行半边配对。Ext.Name 为空是匿名
// 单工具形态（wasm/lua/jsonrpc）；非空是宿主命名的多工具目录条目。
type CallableSpec struct {
	Ext abi.ExtCallable
	Inv abi.ExtInvoker
}

// CompileFunc turns a host's code blob into an Artifact. The host owns the
// interpretation of "code" — wasm bytes, lua source, a JS program, a jsonrpc
// endpoint description — the registry only sees bytes in, artifact out.
//
// CompileFunc 把宿主的代码块变成 Artifact。宿主拥有「代码」的解释权——
// wasm 字节、lua 源码、JS 程序、jsonrpc 端点描述——注册表只见到字节进、
// artifact 出。
type CompileFunc func(ctx context.Context, runCtx extension.Run, code []byte) (Artifact, error)

// HostSpec is everything a host declares about itself when it registers: the
// tag the caller names it by, the effects it physically provides, and the shape
// of the code blob it accepts. The blob description is part of registration
// because the model can only install a host it can learn about — an
// undescribed host is an unusable one — and keeping it beside the CompileFunc
// is what stops the description from drifting away from the parser that
// enforces it.
//
// Blob is deliberately prose, not a machine schema: five hosts accept five
// different shapes (wasm bytes, Lua source, a launch description, a server
// description, a list of skill roots), and no single schema describes all of
// them. It is written for the model to read.
//
// HostSpec 是宿主注册时对自身的一切声明：调用方用以命名它的标签、它物理提供的
// 效应，以及它接受的代码块形状。blob 描述属于注册的一部分，因为模型只能安装它
// 能了解的宿主——未被描述的宿主即不可用的宿主——而把它与 CompileFunc 放在一起，
// 正是防止描述漂离执行它的解析器。
//
// Blob 刻意是散文而非机器 schema：五个宿主接受五种形状（wasm 字节、Lua 源码、
// 启动描述、服务描述、技能根列表），没有单一 schema 能描述全部。它是写给模型读的。
type HostSpec struct {
	// Tag is the host's name, the value a host registry lookup keys on.
	// Tag 是宿主名，即宿主注册表查找所依据的键。
	Tag extension.Host
	// Provided is the host's physical capability (sandbox), the authoritative
	// source the kernel admits calls against (D6/E5).
	// Provided 是宿主的物理能力（沙箱），内核准入所依据的权威来源（D6/E5）。
	Provided admission.EffectSet
	// Blob describes what a code blob for this host looks like, in words the
	// model reads when choosing how to encode an extension.
	// Blob 用文字描述本宿主的代码块长什么样，供模型在决定如何编码扩展时阅读。
	Blob string
}

// hostEntry is one registered host: its declaration plus the compiler that
// produced artifacts for it.
//
// hostEntry 是一个注册宿主：它的声明，以及与它对应的编译器。
type hostEntry struct {
	spec    HostSpec
	compile CompileFunc
}

// Registry maps Host tags onto their compile functions and declared provided
// sets. It is the single place a host consults to install an
// extension, and the single place a new host plugs in.
//
// Registry 把 Host 标签映射到编译函数与声明的 provided 集合。它是宿主
// 安装扩展时唯一的咨询点，也是新宿主唯一的接入点。
type Registry struct {
	mu    sync.RWMutex
	hosts map[extension.Host]hostEntry
}

// NewRegistry returns an empty host registry.
// NewRegistry 返回空的宿主注册表。
func NewRegistry() *Registry {
	return &Registry{hosts: make(map[extension.Host]hostEntry)}
}

// Register binds a host's declaration to its compile function. The declaration
// is mandatory rather than optional: a host that cannot describe its blob is a
// host the model cannot use, so there is no valid state in which a host is
// registered but undescribed. Requiring it here means the description cannot
// be forgotten, and no later runtime check has to guess at it.
//
// Registering an already bound tag replaces it (last writer wins), matching the
// hot-swap spirit of the rest of the extension stack. An empty tag, a nil
// compile function, or an empty blob description is rejected with an error and
// nothing is stored, so a broken mapping can never be installed.
//
// Register 把宿主声明绑定到它的编译函数。声明是必填而非可选：无法描述自己 blob 的
// 宿主，就是模型无法使用的宿主，故不存在「已注册但未描述」这一合法状态。在此强制
// 它，意味着描述不可能被遗忘，也不需要后续的运行期检查去猜。
//
// 重复注册覆盖（后者胜），与扩展栈其余部分的热替换精神一致。空标签、nil 编译函数
// 或空 blob 描述被拒绝并返回错误，且不存储任何映射，因此坏映射永远无法被安装。
func (r *Registry) Register(spec HostSpec, fn CompileFunc) error {
	if spec.Tag == "" || fn == nil {
		return fmt.Errorf("host: Register requires a non-empty Host and non-nil CompileFunc, got host %q", spec.Tag)
	}
	if strings.TrimSpace(spec.Blob) == "" {
		return fmt.Errorf("host: Register requires a non-empty Blob description for host %q; a host the model cannot learn is unusable", spec.Tag)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hosts[spec.Tag] = hostEntry{spec: spec, compile: fn}
	return nil
}

// Specs returns every registered host's declaration, sorted by tag so the
// result is stable. It is what a host reads to describe which
// hosts exist and how each one's blob is shaped, which is why a newly added
// host reaches the model without any edit to a second place.
//
// Specs 返回每个已注册宿主的声明，按标签排序使结果稳定。宿主读取它来告诉
// 模型有哪些宿主、每个宿主的 blob 是什么形状；正因如此，新增宿主无需改动第二处
// 即可抵达模型。
func (r *Registry) Specs() []HostSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]HostSpec, 0, len(r.hosts))
	for _, e := range r.hosts {
		out = append(out, e.spec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tag < out[j].Tag })
	return out
}

// Compile resolves a host tag and compiles the code blob into an Artifact. It
// fails with a clear error for an unknown host — the caller must have
// registered that host first (contract over defense) — and for an artifact
// that carries no position at all: an extension that is neither callable nor
// an observer is a programming error, not a valid extension (fail-closed at
// the single entry point).
//
// Compile 解析宿主标签并把代码块编译成 Artifact。未知宿主返回明确错误——
// 调用方必须已注册该宿主（契约优先）——产物不含任何位置也返回错误：既不可
// 调用也不观察的扩展是编程错误，不是合法扩展（唯一入口 fail-closed）。
func (r *Registry) Compile(ctx context.Context, runCtx extension.Run, h extension.Host, code []byte) (art Artifact, err error) {
	start := time.Now()
	defer func() {
		attrs := []slog.Attr{
			slog.Any("host", string(h)),
			slog.Int("code_bytes", len(code)),
			obs.Duration(start),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelWarn, "host compile failed", attrs...)
			return
		}
		obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "host compile finished", attrs...)
	}()
	r.mu.RLock()
	entry, ok := r.hosts[h]
	r.mu.RUnlock()
	if !ok {
		return Artifact{}, fmt.Errorf("host: no compiler registered for %q", h)
	}
	art, err = entry.compile(ctx, runCtx, code)
	if err != nil {
		return Artifact{}, err
	}
	if len(art.Callables) == 0 && art.Interceptors == nil {
		return Artifact{}, fmt.Errorf("host: %q produced an empty artifact (no tool or interceptor position)", h)
	}
	for i, ts := range art.Callables {
		if ts.Inv == nil {
			return Artifact{}, fmt.Errorf("host: %q tool %d has no invoker", h, i)
		}
		// The registration-time declaration is authoritative: stamp it onto
		// every callable so the kernel's single admission rule sees exactly
		// what this host physically provides.
		//
		// 注册时的声明是权威：盖上每个可调用，使内核唯一准入规则恰好看到本
		// 宿主物理提供的能力。
		art.Callables[i].Ext.Provided = entry.spec.Provided
	}
	if art.Reload != nil {
		// The declaration governs hot-swapped catalogs too: the host's
		// recompile path publishes refreshed artifacts without re-entering
		// the registry, so wrap publish and stamp every refresh the same
		// way — an unstamped refresh would be fail-closed denied by the
		// kernel's admission rule.
		//
		// 声明对热替换目录同样有效：宿主的重编译路径发布刷新产物时不再经过
		// 注册表，故包装 publish 并对每个刷新产物同样盖章——未盖章的刷新会
		// 被内核准入规则 fail-closed 拒绝。
		provided := entry.spec.Provided
		src := art.Reload
		art.Reload = func(ctx context.Context, publish func(Artifact)) {
			src(ctx, func(fresh Artifact) {
				for i := range fresh.Callables {
					fresh.Callables[i].Ext.Provided = provided
				}
				publish(fresh)
			})
		}
	}
	return art, nil
}

// Has reports whether a host tag is registered.
// Has 报告某宿主标签是否已注册。
func (r *Registry) Has(h extension.Host) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.hosts[h]
	return ok
}
