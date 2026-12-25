package set

import (
	"context"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"sync"
	"time"
)

// Set is the live collection of installed extensions. It owns the whole
// install lifecycle — the callable position, the interceptor position and the
// extension table — over the two runtime primitives that make a capability
// visible: a Registry for callables and a Registrar for interceptors.
//
// Set keeps no session state of its own: it does not know which session it
// serves, it does not persist, and it does not observe frames. Those belong to
// whatever assembles it.
//
// Set 是已装扩展的活集合。它拥有安装生命周期的全部——可调用位置、拦截器位置与
// 扩展表——建立在使能力可见的两个 runtime 原语之上：承载可调用的 Registry 与承载
// 拦截器的 Registrar。
//
// Set 不自持任何会话状态：它不知道自己在服务哪个会话，不做持久化，也不观测帧。
// 那些属于组装它的一方。
type Set struct {
	mu           sync.Mutex
	reg          extension.Registry
	hooks        extension.Registrar
	loggerSource func() *slog.Logger
	byName       map[string]*entry
	order        []string
}

var (
	_ extension.CallableSink = (*Set)(nil)
	_ extension.CallableSink = (*Set)(nil)
)

// entry is one installed extension plus its derived description and the
// detach closure for the hooks it attached.
//
// entry 是一个已装扩展及其推导出的描述，以及所挂钩子的摘除闭包。
type entry struct {
	ext    extension.Extension
	info   extension.ExtensionInfo
	detach func()
}

// NewSet builds an empty set over the given primitives. Both are required: a
// set with no registry cannot make callables visible, and a set with no
// registrar cannot attach interceptors.
//
// NewSet 在给定原语之上构建空集合。两者皆必需：无 registry 的集合无法使可调用
// 可见，无 registrar 的集合无法挂载拦截器。
func NewSet(reg extension.Registry, hooks extension.Registrar, loggerSource ...func() *slog.Logger) (*Set, error) {
	if reg == nil {
		return nil, errors.New("ext: NewSet: nil Registry")
	}
	if hooks == nil {
		return nil, errors.New("ext: NewSet: nil Registrar")
	}
	var src func() *slog.Logger
	if len(loggerSource) > 0 {
		src = loggerSource[0]
	}
	return &Set{
		reg:          reg,
		hooks:        hooks,
		loggerSource: src,
		byName:       make(map[string]*entry),
	}, nil
}

// log emits one set diagnostic through the context logger, falling back to
// the assembly's current run logger for background callbacks (such as host
// catalog reload) whose context carries none.
//
// log 经上下文的 logger 发出一条集合诊断；上下文没有时回退到组装层当前运行
// logger，覆盖宿主目录重载等无 logger 上下文的后台回调。
func (s *Set) log(ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	l := obs.FromContext(ctx)
	if l == nil && s.loggerSource != nil {
		l = s.loggerSource()
	}
	obs.Log(l, ctx, level, msg, attrs...)
}

// BindRegistrar replaces the registrar the set hands to extensions. It is the
// one seam a caller needs when it owns the set but the layer serving it must
// add something to what extensions see — e.g. a channel the module bridge uses
// to observe lifecycle frames.
//
// BindRegistrar does not re-register extensions already installed: it applies
// to extensions installed afterwards. Rebinding while extensions are live
// leaves their hooks on the previous registrar.
//
// BindRegistrar 替换集合交给扩展的 Registrar。当调用方持有集合、而服务它的层
// 必须给扩展所见的东西补上一点时，这是唯一需要的缝隙——例如补上通道，使
// 模块桥能观测生命周期帧。
//
// BindRegistrar 不重新注册已装扩展：它只对之后安装的扩展生效。在扩展存活时重绑
// 会让它们的钩子留在先前的 Registrar 上。
func (s *Set) BindRegistrar(hooks extension.Registrar) error {
	if hooks == nil {
		return errors.New("ext: BindRegistrar: nil Registrar")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks = hooks
	return nil
}

// Install hot-installs an extension. It replaces any same-named extension in
// place, keeping its position in the enumeration order.
//
// Install is a transaction with one commit point: set-replace the callable
// position first (the only fallible step), then — infallibly — swap the
// extension table, detach the old hooks before attaching the new ones (so a
// same-name swap never double-fires), and release the old version. A failure
// in the fallible step leaves the set exactly as it was.
//
// Install consumes ext: on success the set owns it; on failure it is released
// here, so the caller must not release it again.
//
// Install 热装扩展。同名扩展原地替换，保留其在枚举顺序中的位置。
//
// Install 是以单一提交点构成的事务：先集合替换可调用位置（唯一可能失败的一步），
// 然后——不会失败地——交换扩展表、先摘旧钩子再挂新钩子（使同名替换绝不重复触发）、
// 释放旧版本。可能失败的一步出错时，集合保持原样。
//
// Install 消费 ext：成功归集合所有；失败则在此释放，故调用方不得再次释放。
func (s *Set) Install(ctx context.Context, ext extension.Extension) (err error) {
	if ext == nil {
		return errors.New("ext: Install: nil extension")
	}

	// Consume-on-failure: the caller hands over ownership by calling Install,
	// so a rejection — including a nameless one — never leaves a live caller
	// resource behind.
	//
	// 失败即消费：调用方调用 Install 即移交所有权，故被拒绝——包括无名——绝不留下
	// 调用方的活资源。
	defer func() {
		if err != nil {
			_ = ext.Release()
		}
	}()

	name := ext.Name()
	if name == "" {
		return errors.New("ext: Install: extension name must not be empty")
	}
	start := time.Now()
	var installedNames []string
	replaced := false
	defer func() {
		attrs := []slog.Attr{
			slog.Any(obs.KeyExtension, name),
			slog.Any(obs.KeyNames, installedNames),
			slog.Any("replaced", replaced),
			slog.Any(obs.KeyDuration, time.Since(start).String()),
		}
		if err != nil {
			attrs = append(attrs, slog.Any(obs.KeyError, err.Error()))
			s.log(ctx, slog.LevelWarn, "extension install failed", attrs...)
			return
		}
		s.log(ctx, slog.LevelInfo, "extension installed", attrs...)
	}()

	s.mu.Lock()
	defer s.mu.Unlock()

	old := s.byName[name]
	replaced = old != nil
	tools, names := collectCallables(ext.Callables())
	installedNames = names

	// Callable ownership. The set is the one owner of the extension→callable
	// membership, so it is the one place that can refuse a silent cross-extension
	// takeover: a later extension may re-expose its own names (replace-in-place),
	// never a name another installed extension owns. Both writers of that
	// membership (Install, ReplaceExtensionCallables) apply this check before
	// the registry is touched, so a rejection leaves the set untouched.
	//
	// callable 归属。集合是扩展→callable 成员关系的唯一拥有者，故只有它能拒绝静默的
	// 跨扩展抢占：后装扩展可重新暴露自己的名字（原地替换），绝不能接管其他已装扩展
	// 拥有的名字。该成员关系的两个写入口（Install、ReplaceExtensionCallables）均在
	// 触碰 registry 之前执行此检查，拒绝时集合保持原样。
	if err := s.checkOwnership(name, names); err != nil {
		return fmt.Errorf("ext: install %q: %w", name, err)
	}
	stale := staleCallables(old, names)

	// Callable visibility. On failure nothing has moved: the table, the hooks
	// and the old version are all untouched.
	//
	// 可调用可见性。失败时一切未变：扩展表、钩子与旧版本均未触碰。
	if err := s.reg.Apply(ctx, tools, stale); err != nil {
		return fmt.Errorf("ext: install %q: %w", name, err)
	}

	// Commit (infallible). Detach the old hooks before attaching the new ones
	// so a same-name swap never double-fires; binding cannot fail. Here the
	// extension meets its home: the registrar facet for its hooks, the set
	// itself as the membership facet.
	//
	// 提交（不会失败）。先摘除旧钩子再绑定新扩展，使同名替换绝不重复触发；
	// 绑定不会失败。扩展在此见到它的家：挂钩子的注册器面，以及作为成员面
	// 的集合自身。
	if old != nil && old.detach != nil {
		old.detach()
	}
	detach := ext.Attach(extension.Home{Registrar: s.hooks, Sink: s})

	info := extension.Describe(ext)
	info.Callables = names
	s.put(name, &entry{ext: ext, info: info, detach: detach})

	// Only now is the old version released (irreversible).
	// 现在才释放旧版本（不可逆）。
	if old != nil {
		_ = old.ext.Release()
	}
	return nil
}

// Uninstall removes an extension by name. Like Install it commits at a single
// point: drop the callable position first, then — infallibly — detach the
// hooks, remove the entry and release the extension. A failure before the drop
// leaves the set untouched. A release error is reported after the removal is
// committed (the extension is gone; its resources leaked).
//
// Uninstall 按名移除扩展。与 Install 一样在单点提交：先移除可调用位置，然后——
// 不会失败地——摘钩、删条目并释放扩展。移除前的失败使集合保持原样。释放错误在
// 移除提交后上报（扩展已移除，其资源泄漏）。
func (s *Set) Uninstall(ctx context.Context, name string) (err error) {
	start := time.Now()
	defer func() {
		attrs := []slog.Attr{
			slog.Any(obs.KeyExtension, name),
			slog.Any(obs.KeyDuration, time.Since(start).String()),
		}
		if err != nil {
			attrs = append(attrs, slog.Any(obs.KeyError, err.Error()))
			s.log(ctx, slog.LevelWarn, "extension uninstall failed", attrs...)
			return
		}
		s.log(ctx, slog.LevelInfo, "extension uninstalled", attrs...)
	}()
	s.mu.Lock()
	defer s.mu.Unlock()

	e := s.byName[name]
	if e == nil {
		return fmt.Errorf("ext: no extension named %q", name)
	}

	// Callable visibility. On failure the table and hooks are untouched.
	// 可调用可见性。失败时扩展表与钩子未触碰。
	if err := s.reg.Apply(ctx, nil, e.info.Callables); err != nil {
		return fmt.Errorf("ext: uninstall %q: %w", name, err)
	}

	// Commit (infallible).
	// 提交（不会失败）。
	s.delete(name)
	if e.detach != nil {
		e.detach()
	}
	return e.ext.Release()
}

// ReplaceExtensionCallables atomically replaces the callable membership of an
// installed extension. It is the consumer-side reload sink: a host pushes a refreshed
// catalog, the set drops the tools the extension no longer exposes and updates
// its authoritative description. Tools still exposed are re-inserted in place.
//
// ReplaceExtensionCallables 原子替换已装扩展的可调用成员。它是消费者侧的 reload 汇点：宿主推送刷新
// 后的目录，集合丢弃扩展不再暴露的工具并更新其权威描述。仍暴露的工具原地重插入。
func (s *Set) ReplaceExtensionCallables(ctx context.Context, name string, callables []extension.Callable) (err error) {
	start := time.Now()
	var newNames []string
	defer func() {
		attrs := []slog.Attr{
			slog.Any(obs.KeyExtension, name),
			slog.Any(obs.KeyNames, newNames),
			slog.Any(obs.KeyDuration, time.Since(start).String()),
		}
		if err != nil {
			attrs = append(attrs, slog.Any(obs.KeyError, err.Error()))
			s.log(ctx, slog.LevelWarn, "extension callables refresh failed", attrs...)
			return
		}
		s.log(ctx, slog.LevelInfo, "extension callables refreshed", attrs...)
	}()
	s.mu.Lock()
	e := s.byName[name]
	if e == nil {
		s.mu.Unlock()
		return fmt.Errorf("ext: no extension named %q", name)
	}
	stale := staleCallables(e, namesOf(callables))
	fresh, names := collectCallables(callables)
	newNames = names
	// Same ownership rule as Install, at the same point: before the registry
	// is touched, under the lock that reads the authoritative membership.
	//
	// 与 Install 同一归属规则，同一位置：在触碰 registry 之前、在读权威成员关系
	// 的锁内。
	if err := s.checkOwnership(name, names); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("ext: refresh %q: %w", name, err)
	}
	s.mu.Unlock()

	if err := s.reg.Apply(ctx, fresh, stale); err != nil {
		return fmt.Errorf("ext: refresh %q: %w", name, err)
	}

	s.mu.Lock()
	if e := s.byName[name]; e != nil {
		e.info.Callables = names
	}
	s.mu.Unlock()
	return nil
}

// List returns the descriptions of installed extensions in installation order.
// The result is a copy: mutating it cannot change the set's authoritative
// descriptions.
//
// List 按安装顺序返回已装扩展的描述。结果是副本：改动它无法改变集合的权威描述。
func (s *Set) List() []extension.ExtensionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]extension.ExtensionInfo, 0, len(s.order))
	for _, n := range s.order {
		if e := s.byName[n]; e != nil {
			out = append(out, cloneInfo(e.info))
		}
	}
	return out
}

// Get returns the extension installed under name, if any.
// Get 返回 name 下已装的扩展（若有）。
func (s *Set) Get(name string) (extension.Extension, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.byName[name]
	if e == nil {
		return nil, false
	}
	return e.ext, true
}

// Release releases every installed extension in reverse installation order and
// empties the set. Teardown must run newest-first: an extension installed later
// may hold a resource an earlier one depends on.
//
// Release 按安装逆序释放所有已装扩展并清空集合。拆除必须从新到旧：后装的扩展可能
// 持有先装者所依赖的资源。
func (s *Set) Release() error {
	s.mu.Lock()
	var errs []error
	for i := len(s.order) - 1; i >= 0; i-- {
		if e := s.byName[s.order[i]]; e != nil {
			if e.detach != nil {
				e.detach()
			}
			if err := e.ext.Release(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	s.byName = make(map[string]*entry)
	s.order = nil
	s.mu.Unlock()
	return errors.Join(errs...)
}

// put stores an entry, appending to the order on first insert and replacing in
// place otherwise (same-name hot-swap keeps its original position). Callers
// hold s.mu.
//
// put 存入条目：首次插入追加到顺序尾，否则原地替换（同名热替换保留原位置）。
// 调用方须持有 s.mu。
func (s *Set) put(name string, e *entry) {
	if _, ok := s.byName[name]; !ok {
		s.order = append(s.order, name)
	}
	s.byName[name] = e
}

// delete removes the entry under name. Callers hold s.mu.
// delete 移除 name 下的条目。调用方须持有 s.mu。
func (s *Set) delete(name string) {
	delete(s.byName, name)
	for i, n := range s.order {
		if n == name {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
}

// collectCallables filters nil callables and returns them alongside their
// names.
// collectCallables 过滤 nil 可调用并连同名字返回。
func collectCallables(in []extension.Callable) ([]extension.Callable, []string) {
	tools := make([]extension.Callable, 0, len(in))
	names := make([]string, 0, len(in))
	for _, t := range in {
		if t == nil {
			continue
		}
		tools = append(tools, t)
		names = append(names, t.Name())
	}
	return tools, names
}

// namesOf returns the names of the given callables, ignoring nils.
// namesOf 返回给定可调用的名字，忽略 nil。
func namesOf(in []extension.Callable) []string {
	names := make([]string, 0, len(in))
	for _, t := range in {
		if t != nil {
			names = append(names, t.Name())
		}
	}
	return names
}

// checkOwnership rejects a callable name in names that an installed extension
// other than self already owns. The caller must hold s.mu: it reads the
// authoritative membership and is applied before the registry is written.
//
// checkOwnership 拒绝 names 中已被 self 以外已装扩展拥有的 callable 名。调用方必须
// 持有 s.mu：它读取权威成员关系，且须在写 registry 之前执行。
func (s *Set) checkOwnership(self string, names []string) error {
	owner := make(map[string]string)
	for n, e := range s.byName {
		if n == self {
			continue
		}
		for _, c := range e.info.Callables {
			owner[c] = n
		}
	}
	for _, c := range names {
		if o, taken := owner[c]; taken {
			return fmt.Errorf("callable %q already registered by extension %q", c, o)
		}
	}
	return nil
}

// staleCallables returns the names an entry currently exposes that are absent
// from the replacement set.
// staleCallables 返回条目当前暴露、但不在替换集合中的名字。
func staleCallables(e *entry, next []string) []string {
	if e == nil {
		return nil
	}
	live := make(map[string]bool, len(next))
	for _, n := range next {
		live[n] = true
	}
	var stale []string
	for _, n := range e.info.Callables {
		if !live[n] {
			stale = append(stale, n)
		}
	}
	return stale
}

// cloneInfo deep-copies the slice fields so callers cannot mutate the set's
// authoritative description through an enumeration result.
// cloneInfo 深拷贝切片字段，使调用方无法经枚举结果改动集合的权威描述。
func cloneInfo(in extension.ExtensionInfo) extension.ExtensionInfo {
	out := in
	out.Positions = append([]extension.Position(nil), in.Positions...)
	out.Callables = append([]string(nil), in.Callables...)
	return out
}
