package lifecycle

import (
	"context"
	"fmt"
	"github.com/go-gocel/gocel/extension"
	"sync"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
)

// CompileExtension names and folds a host artifact into a extension.Extension.
// Anonymous single-tool hosts take the qualified extension name; host-named
// tools become QualifyTool(name, tool). A interceptor position folds into the
// extension's Attach. A Reload position is not started here — it starts when
// the extension meets its home at Attach, with the home's set as the sink.
//
// CompileExtension 命名并把宿主 artifact 折叠为 extension.Extension。匿名单工具
// 宿主取限定扩展名；宿主命名工具变为 QualifyTool(name, tool)。模块位置折入扩展的
// Attach。Reload 位置不在此启动——扩展在 Attach 见到家时才启动，以家的集合为
// 刷新落点。
func CompileExtension(ctx context.Context, name string, art host.Artifact, fallback abi.ExtCallable) (extension.Extension, error) {
	if name == "" {
		CloseArtifact(art)
		return nil, fmt.Errorf("lifecycle: extension name must not be empty")
	}
	key := QualifyName(name)
	specs, err := resolveCallables(key, art.Callables, fallback)
	if err != nil {
		CloseArtifact(art)
		return nil, err
	}
	if len(specs) == 0 && art.Interceptors == nil {
		CloseArtifact(art)
		return nil, fmt.Errorf("lifecycle: extension %q has no position", name)
	}
	if err := probeArtifact(ctx, art); err != nil {
		CloseArtifact(art)
		return nil, err
	}

	ext := &compiledExtension{
		name:      key,
		module:    art.Interceptors,
		reloadSrc: art.Reload,
		fallback:  fallback,
	}
	for _, s := range specs {
		ext.tools = append(ext.tools, abi.AdaptCallable(s.ext, s.inv))
		ext.callableNames = append(ext.callableNames, s.ext.Name)
		ext.invokers = append(ext.invokers, s.inv)
	}
	return ext, nil
}

// compiledExtension implements extension.Extension.
type compiledExtension struct {
	name      string
	module    abi.ExtHooks
	reloadSrc func(context.Context, func(host.Artifact))
	fallback  abi.ExtCallable

	toolsMu       sync.Mutex
	tools         []extension.Callable
	callableNames []string
	invokers      []abi.ExtInvoker

	reloadMu     sync.Mutex
	reloadCancel context.CancelFunc
	reloadDone   chan struct{}
}

var (
	_ extension.Extension       = (*compiledExtension)(nil)
	_ extension.ExtensionInfoer = (*compiledExtension)(nil)
)

func (e *compiledExtension) Name() string { return e.name }

// Tools returns a snapshot of the current callable set.
// Tools 返回当前可调用集合的快照。
func (e *compiledExtension) Callables() []extension.Callable {
	e.toolsMu.Lock()
	defer e.toolsMu.Unlock()
	return append([]extension.Callable(nil), e.tools...)
}

// Attach binds the extension to its home: it registers the interceptor
// position (if any) on the registrar facet, and starts the catalog watcher
// (if any) with the home's set as the hot-swap sink. It returns the closure
// detaching the interceptor registration; the watcher stops at Release.
//
// Attach 把扩展绑定到它的家：模块位置（若有）注册到注册器面，目录观察者
// （若有）以家的集合为热替换落点启动。返回摘除模块注册的闭包；观察者在
// Release 时停止。
func (e *compiledExtension) Attach(h extension.Home) func() {
	if e.reloadSrc != nil {
		e.startReload(e.reloadSrc, h.Sink)
	}
	if e.module == nil {
		return nil
	}
	return abi.AdaptHooks(e.module).RegisterHooks(h.Registrar)
}

// Info implements extension.ExtensionInfoer for a host-compiled extension:
// external kind, source from the first callable's metadata, and positions
// derived from the callable/module presence.
//
// Info 为宿主编译扩展实现 extension.ExtensionInfoer：external 种类，来源取自
// 首个可调用的元数据，位置由可调用/模块的存在性推导。
func (e *compiledExtension) Info() extension.ExtensionInfo {
	e.toolsMu.Lock()
	defer e.toolsMu.Unlock()
	positions := make([]extension.Position, 0, 2)
	var source extension.Host
	if len(e.tools) > 0 {
		positions = append(positions, extension.PositionCallable)
		if m := e.tools[0].Meta(); m.Source != "" {
			source = m.Source
		}
	}
	if e.module != nil {
		positions = append(positions, extension.PositionInterceptor)
	}
	return extension.ExtensionInfo{
		Name:      e.name,
		Kind:      extension.ExtensionKindExternal,
		Source:    source,
		Positions: positions,
		Callables: append([]string(nil), e.callableNames...),
	}
}

// Release stops any catalog watcher, closes every invoker, and releases the
// module. It is irreversible.
func (e *compiledExtension) Release() error {
	e.stopReload()
	e.toolsMu.Lock()
	invokers := e.invokers
	e.invokers = nil
	e.toolsMu.Unlock()
	for _, inv := range invokers {
		abi.CloseInvoker(inv)
	}
	if e.module != nil {
		abi.CloseHooks(e.module)
	}
	return nil
}

// swapTools installs a freshly compiled catalog and closes the invokers of
// the set it replaced.
//
// swapTools 装载新编译的目录并关闭被替换集合的 invoker。
func (e *compiledExtension) swapTools(tools []extension.Callable, names []string, invokers []abi.ExtInvoker) {
	e.toolsMu.Lock()
	old := e.invokers
	e.tools = tools
	e.callableNames = names
	e.invokers = invokers
	e.toolsMu.Unlock()
	for _, inv := range old {
		abi.CloseInvoker(inv)
	}
}

// startReload subscribes to the host's post-install catalog changes and
// hot-swaps the tool set through the home's sink.
//
// startReload 订阅宿主安装后的目录变化，并经家的落点热替换工具集。
func (e *compiledExtension) startReload(src func(context.Context, func(host.Artifact)), sink extension.CallableSink) {
	fallback := e.fallback
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	e.reloadMu.Lock()
	e.reloadCancel = cancel
	e.reloadDone = done
	e.reloadMu.Unlock()

	go func() {
		defer close(done)
		src(ctx, func(art host.Artifact) {
			specs, err := resolveCallables(e.name, art.Callables, fallback)
			if err != nil {
				CloseArtifact(art)
				return
			}
			if err := probeArtifact(ctx, art); err != nil {
				CloseArtifact(art)
				return
			}
			tools := make([]extension.Callable, 0, len(specs))
			names := make([]string, 0, len(specs))
			invokers := make([]abi.ExtInvoker, 0, len(specs))
			for _, s := range specs {
				tools = append(tools, abi.AdaptCallable(s.ext, s.inv))
				names = append(names, s.ext.Name)
				invokers = append(invokers, s.inv)
			}
			if err := sink.ReplaceExtensionCallables(ctx, e.name, tools); err != nil {
				for _, inv := range invokers {
					abi.CloseInvoker(inv)
				}
				return
			}
			e.swapTools(tools, names, invokers)
		})
	}()
}

func (e *compiledExtension) stopReload() {
	e.reloadMu.Lock()
	cancel := e.reloadCancel
	done := e.reloadDone
	e.reloadCancel = nil
	e.reloadDone = nil
	e.reloadMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// resolveCallables names and fills every tool the artifact exposes.
func resolveCallables(key string, tools []host.CallableSpec, fallback abi.ExtCallable) ([]resolvedTool, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	out := make([]resolvedTool, 0, len(tools))
	seen := make(map[string]bool, len(tools))
	for i, ts := range tools {
		if ts.Inv == nil {
			return nil, fmt.Errorf("lifecycle: tool %d has no invoker", i)
		}
		ext := ts.Ext
		if ext.Name == "" {
			if len(tools) != 1 {
				return nil, fmt.Errorf("lifecycle: host exposed %d tools but named none", len(tools))
			}
			ext.Name = key
		} else {
			ext.Name = QualifyTool(key, ext.Name)
		}
		if seen[ext.Name] {
			return nil, fmt.Errorf("lifecycle: duplicate tool name %q", ext.Name)
		}
		seen[ext.Name] = true

		if ext.Description == "" {
			ext.Description = fallback.Description
		}
		if len(ext.Schema) == 0 {
			ext.Schema = fallback.Schema
		}
		if len(ext.Effects) == 0 {
			ext.Effects = fallback.Effects
		}
		if ext.TimeoutMs == 0 {
			ext.TimeoutMs = fallback.TimeoutMs
		}
		if ext.Source == "" {
			ext.Source = fallback.Source
		}
		// A host that declares no provided effects is fail-closed to nothing:
		// the kernel intersects the host's floor with the policy, and an
		// empty floor denies every call. The fallback is where the assembly
		// states what the host physically provides when the artifact itself
		// is silent (Lua, JSON-RPC, WASM); MCP and skills declare their own.
		//
		// 未声明宿主提供何能力的产物按 fail-closed 为空：内核把宿主底线与策略取交集，
		// 空底线拒绝一切调用。fallback 是装配方声明宿主物理能力之处（Lua、JSON-RPC、
		// WASM）；MCP 与技能自行声明。
		if ext.Provided == 0 {
			ext.Provided = fallback.Provided
		}
		out = append(out, resolvedTool{ext: ext, inv: ts.Inv})
	}
	return out, nil
}

// resolvedTool is one named, metadata-filled tool.
type resolvedTool struct {
	ext abi.ExtCallable
	inv abi.ExtInvoker
}
