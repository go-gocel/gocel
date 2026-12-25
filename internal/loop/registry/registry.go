package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"sort"
	"sync"
)

// Registry is the run-view owner of the current callable set: the landing
// spot of "register this tool". It serves four roles - dispatch lookup by
// name, the per-call model tool list, atomic runtime mutation, and the
// schema-token budget input.
//
// Registry 是运行视图下当前可调用集的所有者："把这个工具注册进来"的落点。
// 它承担四个角色——按名的派发查找、逐次调用的模型工具单、原子的运行时增删、
// 以及 schema token 预算的输入。
type Registry struct {
	mu           sync.RWMutex
	tools        map[string]extension.Callable
	cache        []extension.Callable
	cached       bool
	schemaTokens int // cached JSON token cost; 0 means not computed
}

// NewRegistry creates a registry from the given tools.
// NewRegistry 由给定工具创建注册表。
func NewRegistry(callables []extension.Callable) *Registry {
	r := &Registry{tools: make(map[string]extension.Callable, len(callables))}
	for _, t := range callables {
		r.tools[t.Name()] = t
	}
	return r
}

// Add registers a tool under its name, failing if the name is taken.
// Add 以工具名注册，名称已存在时报错。
func (r *Registry) Add(ctx context.Context, tool extension.Callable) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tools[tool.Name()]; ok {
		return fmt.Errorf("tool %q already registered", tool.Name())
	}
	r.tools[tool.Name()] = tool
	r.cached = false
	r.schemaTokens = 0
	obs.Log(obs.FromContext(ctx), ctx, slog.LevelInfo, "tool registered", slog.Any("tool", tool.Name()))
	return nil
}

// Apply upserts every tool and removes every name in one critical section:
// readers observe either the old set or the new set, never a mix. It is the
// set-replace primitive the session uses to (re)install an extension
// atomically.
//
// Apply 在单个临界区内 upsert 全部工具并移除全部名字：读者只能看到旧集合或
// 新集合，绝不会看到混合。它是会话原子（重）装扩展的集合替换原语。
func (r *Registry) Apply(ctx context.Context, upsert []extension.Callable, remove []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range upsert {
		if t == nil {
			continue
		}
		r.tools[t.Name()] = t
	}
	for _, n := range remove {
		delete(r.tools, n)
	}
	r.cached = false
	r.schemaTokens = 0
	obs.Log(obs.FromContext(ctx), ctx, slog.LevelInfo, "tool set applied",
		slog.Any("upsert", len(upsert)),
		slog.Any("remove", len(remove)))
	return nil
}

// Remove unregisters the named tool, failing if unknown.
// Remove 注销指定名称的工具，未知时报错。
func (r *Registry) Remove(ctx context.Context, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tools[name]; !ok {
		return fmt.Errorf("tool %q not found", name)
	}
	delete(r.tools, name)
	r.cached = false
	r.schemaTokens = 0
	obs.Log(obs.FromContext(ctx), ctx, slog.LevelInfo, "tool removed", slog.Any("tool", name))
	return nil
}

// List returns all registered tools (sorted by name), cached and copied.
// List 返回全部已注册工具（按名排序），带缓存并复制返回。
func (r *Registry) List(_ context.Context) []extension.Callable {
	r.mu.RLock()
	if r.cached {
		out := make([]extension.Callable, len(r.cache))
		copy(out, r.cache)
		r.mu.RUnlock()
		return out
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cached {
		out := make([]extension.Callable, len(r.cache))
		copy(out, r.cache)
		return out
	}
	result := make([]extension.Callable, 0, len(r.tools))
	for _, t := range r.tools {
		result = append(result, t)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name() < result[j].Name() })
	r.cache = result
	r.cached = true
	out := make([]extension.Callable, len(result))
	copy(out, result)
	return out
}

// Get returns the tool under name, or nil when absent.
// Get 返回 name 下的工具，缺失时返回 nil。
func (r *Registry) Get(_ context.Context, name string) extension.Callable {
	r.mu.RLock()
	t := r.tools[name]
	r.mu.RUnlock()
	return t
}

// SchemaTokens returns the estimated token cost of all registered tool
// schemas, derived from the actual JSON serialisation of each
// Callable.Schema(). The value is cached and only recomputed when tools
// change.
//
// SchemaTokens 返回全部已注册工具 schema 的预估 token 开销，由每个
// Callable.Schema() 的实际 JSON 序列化推导。该值被缓存，仅在工具变更时重算。
func (r *Registry) SchemaTokens() int {
	r.mu.RLock()
	if r.schemaTokens > 0 {
		n := r.schemaTokens
		r.mu.RUnlock()
		return n
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.schemaTokens > 0 {
		return r.schemaTokens
	}
	total := 0
	for _, t := range r.tools {
		data, _ := json.Marshal(t.Schema())
		total += len(data)
	}
	// JSON is roughly 3 characters per token; dividing here gives the total
	// tool-schema tokens the model provider will bill for.
	//
	// JSON 约 3 字符/token；此处除法给出了提供方将计费的 schema token 总数。
	r.schemaTokens = total / 3
	return r.schemaTokens
}
