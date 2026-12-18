package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"strings"
	"sync"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
)

// launchSpec is the code blob for this host: how to start the MCP server,
// plus optional name and effect overrides. All values come from the install
// request; nothing is hardcoded.
//
// launchSpec 是本宿主的代码块：如何启动 MCP 服务，外加可选的名字与副作用
// 覆盖。所有值均来自安装请求，代码不写死。
type launchSpec struct {
	Name string `json:"name,omitempty"`
	// Transport is "stdio" (the default) or "http". It is optional: an
	// omitted value is derived from which of Command/URL was given, so the
	// common cases stay one field shorter while an explicit value stays
	// possible for clarity.
	//
	// Transport 为 stdio（默认）或 http。可省略：缺省值由 Command/URL 中给出
	// 的那一个推导，故常见情形少写一个字段，同时仍可显式指定以求清晰。
	Transport string            `json:"transport,omitempty"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	// URL is the MCP endpoint for the http transport (Streamable HTTP).
	// Exactly one of Command and URL must be present.
	//
	// URL 是 http 传输（Streamable HTTP）的 MCP 端点。Command 与 URL 必须恰给
	// 一个。
	URL string `json:"url,omitempty"`
	// Headers are extra HTTP headers for the http transport, typically an
	// Authorization token. They are sent on every request.
	//
	// Headers 是 http 传输的额外 HTTP 头，通常是 Authorization 令牌。它们在
	// 每个请求上发送。
	Headers map[string]string `json:"headers,omitempty"`
	Effects []string          `json:"effects,omitempty"`
	Events  bool              `json:"events,omitempty"`
	// Roots opts into the MCP roots capability: the server may ask roots/list
	// and is told the session's workspace root and working directory (from the
	// run's workspace). Off by default.
	//
	// Roots 选择 MCP roots 能力：服务端可请求 roots/list，并获知会话的工作区根
	// （来自运行的 workspace）。默认关闭。
	Roots bool `json:"roots,omitempty"`
	// Sampling opts into the MCP sampling capability: the server may ask the
	// client to complete a prompt with the run's model. Off by default.
	//
	// Sampling 选择 MCP sampling 能力：服务端可请客户端用本次运行的模型补全
	// 提示。默认关闭。
	Sampling bool `json:"sampling,omitempty"`
	// Elicitation opts into the MCP elicitation capability: the server may ask
	// the human for structured data over the run's channel. Off by default.
	//
	// Elicitation 选择 MCP elicitation 能力：服务端可经运行的通道请人类提供
	// 结构化数据。默认关闭。
	Elicitation bool `json:"elicitation,omitempty"`
}

// defaultEffects is the conservative declaration for an arbitrary MCP server:
// it can run commands and reach the network. A launch spec may narrow or
// widen it.
//
// defaultEffects 是任意 MCP 服务的保守声明：可执行命令并访问网络。启动描述可
// 收窄或放宽。
var defaultEffects = []admission.Effect{admission.EffectExec, admission.EffectNetwork}

// Compiler implements host.CompileFunc: it starts the server, completes the
// initialize handshake, reads the tool catalog, and returns one CallableSpec per
// remote tool. A server that advertises no usable tools fails closed — an
// empty artifact is a programming error, not a valid extension.
//
// Compiler 实现 host.CompileFunc：启动服务、完成 initialize 握手、读取工具
// 目录，并为每个远程工具返回一个 CallableSpec。声明不出可用工具的服务 fail-closed
// ——空产物是编程错误，不是合法扩展。
func Compiler(ctx context.Context, runCtx extension.Run, code []byte) (host.Artifact, error) {
	var spec launchSpec
	if err := json.Unmarshal(code, &spec); err != nil {
		return host.Artifact{}, fmt.Errorf("mcp: decode launch spec: %w", err)
	}
	transportKind, err := resolveTransport(spec)
	if err != nil {
		return host.Artifact{}, err
	}

	name := spec.Name
	if name == "" {
		name = "mcp"
	}
	effects, err := abi.ParseEffects(spec.Effects)
	if err != nil {
		return host.Artifact{}, fmt.Errorf("mcp: %w", err)
	}
	if len(effects) == 0 {
		effects = defaultEffects
	}

	c := &conn{cfg: ServerConfig{Name: name, Transport: transportKind, Command: spec.Command, Args: spec.Args, Env: spec.Env, URL: spec.URL, Headers: spec.Headers, Roots: spec.Roots, Sampling: spec.Sampling, Elicitation: spec.Elicitation}, changed: make(chan struct{}, 1), async: make(chan struct{}, asyncRequestLimit)}
	// Seed the run context (and, when opted in, the roots snapshot) from the
	// installing call before the handshake, so a server that asks roots/list
	// during initialize gets the session's real locations instead of an empty
	// list.
	//
	// 在握手前从安装调用播种运行上下文（以及选择后的根快照），使在 initialize
	// 期间请求 roots/list 的服务端得到会话真实位置而非空列表。
	c.setRunContext(runCtx)
	remote, err := c.listTools(ctx) // starts the process and completes the handshake
	if err != nil {
		_ = c.Close()
		return host.Artifact{}, err
	}

	srv := &server{conn: c, name: name, effects: effects}
	art, err := srv.buildTools(remote)
	if err != nil {
		_ = c.Close()
		return host.Artifact{}, err
	}
	if spec.Events {
		srv.acquire() // the module holds one reference to the shared connection
		art.Interceptors = &eventHooks{srv: srv}
	}
	// Subscribe the catalog watcher: the server may advertise
	// tools/list_changed after install, and the extension then hot-swaps in
	// place instead of going stale.
	//
	// 订阅目录观察者：服务端可在安装后声明 tools/list_changed，此时扩展就地
	// 热替换而非陈旧。
	art.Reload = srv.watch
	return art, nil
}

// server owns the single live connection shared by every tool it produced.
// The connection is reference-counted so a hot-swap or removal of one tool
// does not kill a process the remaining tools still use.
//
// server 拥有它产出的每个工具共享的单条活动连接。连接按引用计数，使热替换或
// 卸载单个工具不会杀掉其余工具仍在使用的进程。
type server struct {
	conn    *conn
	name    string
	effects []admission.Effect

	mu     sync.Mutex
	refs   int
	closed bool
}

// acquire adds one reference to the shared connection.
// acquire 为共享连接增加一个引用。
func (s *server) acquire() {
	s.mu.Lock()
	s.refs++
	s.mu.Unlock()
}

// release drops one reference, closing the connection when the last tool
// goes away.
//
// release 释放一个引用，最后一个工具消失时关闭连接。
func (s *server) release() {
	s.mu.Lock()
	s.refs--
	last := s.refs <= 0 && !s.closed
	if last {
		s.closed = true
	}
	s.mu.Unlock()
	if last {
		_ = s.conn.Close()
	}
}

// buildTools turns one catalog snapshot into a fresh artifact's tool set:
// each remote tool becomes one host-named CallableSpec whose invoker calls back
// through the shared connection. It is the single source of the catalog ->
// artifact mapping, used by both Compiler (initial) and recompile (reload); a
// duplicate or empty name fails closed. On error any tool already built is
// closed, so a rejected catalog never leaks references.
//
// buildTools 把一次目录快照变成新产物的工具集：每个远程工具变成一个宿主命名的
// CallableSpec，其 invoker 经共享连接回调。它是目录 -> 产物映射的单一来源，
// Compiler（初始）与 recompile（重载）共用；重名或空名 fail-closed。出错时
// 已构建的工具被关闭，使被拒目录绝不泄漏引用。
func (s *server) buildTools(remote []remoteCallable) (host.Artifact, error) {
	var art host.Artifact
	seen := make(map[string]bool, len(remote))
	fail := func(format string, args ...any) (host.Artifact, error) {
		for _, ts := range art.Callables {
			abi.CloseInvoker(ts.Inv)
		}
		return host.Artifact{}, fmt.Errorf(format, args...)
	}
	for _, rt := range remote {
		toolName := host.SanitizeName(rt.Name)
		if toolName == "" {
			return fail("mcp: server %q advertises a tool with an empty name", s.name)
		}
		if seen[toolName] {
			return fail("mcp: server %q advertises duplicate tool name %q after sanitization", s.name, toolName)
		}
		seen[toolName] = true

		var schema map[string]any
		if len(rt.InputSchema) > 0 {
			if err := json.Unmarshal(rt.InputSchema, &schema); err != nil {
				return fail("mcp: tool %q input schema: %w", rt.Name, err)
			}
		}
		art.Callables = append(art.Callables, host.CallableSpec{
			Ext: abi.ExtCallable{
				Name:        toolName,
				Description: rt.Description,
				Schema:      schema,
				Effects:     s.effects,
				// The operator launched this server and declared its effects;
				// that declaration is also the host floor. Without it the
				// kernel refuses every call before the policy is asked.
				//
				// 操作者启动了此服务器并声明了它的作用；该声明同时就是宿主底线。
				// 缺了它，内核在问到策略之前即拒绝每次调用。
				Provided: admission.NewEffectSet(s.effects...),
				Source:   extension.HostMCP,
			},
			Inv: &toolInvoker{srv: s, remote: rt.Name},
		})
		s.acquire()
	}
	if len(art.Callables) == 0 {
		return fail("mcp: server %q advertises no usable tools", s.name)
	}
	return art, nil
}

// recompile re-reads the catalog and builds a fresh tool set for it. It is
// the watcher's read path; a transient server error leaves the current
// catalog untouched.
//
// recompile 重新读取目录并为它构建新工具集。它是观察者的读取路径；服务端瞬时
// 错误不影响当前目录。
func (s *server) recompile(ctx context.Context) (host.Artifact, error) {
	remote, err := s.conn.refreshTools(ctx)
	if err != nil {
		return host.Artifact{}, err
	}
	return s.buildTools(remote)
}

// watch runs until ctx is done, publishing a freshly compiled artifact each
// time the server reports tools/list_changed. It is handed to the lifecycle
// manager as Artifact.Reload, and it never stops itself (the manager cancels
// its context). It does not close the connection when it ends: the shared
// server's lifetime is governed by its references, not by the watcher.
//
// watch 运行至 ctx 结束，每次服务端报告 tools/list_changed 时发布新编译产物。
// 它作为 Artifact.Reload 交给 lifecycle 管理器，绝不自行停止（由管理器取消其
// context）。它结束时也不关闭连接：共享服务的生命周期由其引用治理，而非观察者。
func (s *server) watch(ctx context.Context, publish func(host.Artifact)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.conn.changed:
			art, err := s.recompile(ctx)
			if err != nil {
				continue // keep the current catalog; retry on the next signal
			}
			publish(art)
		}
	}
}

// toolInvoker is the executable half of one remote tool. It performs a single
// MCP tools/call, preserving the run context so progress notifications reach
// the runtime emitter.
//
// toolInvoker 是单个远程工具的可执行半边。它执行一次 MCP tools/call，并保留
// 运行上下文，使进度通知抵达 runtime emitter。
type toolInvoker struct {
	srv    *server
	remote string
	once   sync.Once
}

// Invoke calls the remote tool with the JSON object arguments. A non-object
// argument blob is a contract violation and fails closed.
//
// Invoke 用 JSON 对象参数调用远程工具。非对象参数违反契约，fail-closed。
func (t *toolInvoker) Invoke(ctx context.Context, runCtx extension.Run, argsJSON string) (string, error) {
	var args map[string]any
	if s := strings.TrimSpace(argsJSON); s != "" {
		if err := json.Unmarshal([]byte(s), &args); err != nil {
			return "", fmt.Errorf("mcp: decode args for %q: %w", t.remote, err)
		}
	}
	return t.srv.conn.callTool(ctx, runCtx, t.remote, args)
}

// Close releases this tool's reference to the shared connection (idempotent).
//
// Close 释放本工具对共享连接的引用（幂等）。
func (t *toolInvoker) Close() error {
	t.once.Do(func() { t.srv.release() })
	return nil
}

// eventHooks is the interceptor position: it forwards every agent lifecycle
// event to the server as a JSON-RPC notification, so the server can audit or
// record the run. It holds one reference to the shared connection, keeping
// the process alive while it is attached and releasing it on Close.
//
// It is a pure observer: it returns an empty event (no rewrite) and blocks
// only when the notification cannot be written — a dead connection must not
// be silent.
//
// eventHooks 是模块位置：把每个 agent 生命周期事件作为 JSON-RPC 通知转发给
// 服务端，使服务端可审计/记录本次运行。它持有共享连接的一个引用，挂载期间保持
// 进程存活，Close 时释放。
//
// 它是纯观察者：返回空事件（不改写），仅在通知写不出去时阻断——死连接绝不能
// 静默。
type eventHooks struct {
	srv  *server
	once sync.Once
}

// OnEvent sends one lifecycle event to the server. Returning an empty event
// signals "observed, no rewrite"; see package abi.
//
// OnEvent 向服务端发送一个生命周期事件。返回空事件表示「已观测，不改写」；
// 见 abi 包。
func (e *eventHooks) OnEvent(ctx context.Context, runCtx extension.Run, evt abi.ExtEvent) (abi.ExtEvent, error) {
	if err := e.srv.conn.notifyEvent(ctx, runCtx, evt); err != nil {
		return abi.ExtEvent{}, err
	}
	return abi.ExtEvent{}, nil
}

// Close releases the module's reference to the shared connection (idempotent).
//
// Close 释放模块对共享连接的引用（幂等）。
func (e *eventHooks) Close() error {
	e.once.Do(func() { e.srv.release() })
	return nil
}

// compile-time assertions: the tool view satisfies both the invoker and the
// optional close capability; the module view satisfies the module and its
// optional close capability.
// 编译期断言：工具视图满足 invoker 与可选关闭能力；模块视图满足模块与可选
// 关闭能力。
var (
	_ abi.ExtInvoker       = (*toolInvoker)(nil)
	_ abi.CloseableInvoker = (*toolInvoker)(nil)
	_ abi.ExtHooks         = (*eventHooks)(nil)
	_ abi.CloseableHooks   = (*eventHooks)(nil)
)

// resolveTransport validates the launch spec at the entry point and returns
// the transport to use. Exactly one of Command and URL must be given, and an
// explicit transport must agree with them; a mismatch is an error rather than
// a silent preference, because guessing here would send a user's credentials
// to the wrong place or start a process they did not ask for.
//
// resolveTransport 在入口处校验启动描述并返回要用的传输。Command 与 URL 必须
// 恰给一个，显式的 transport 必须与之一致；不一致即报错而非静默偏向，因为在此
// 猜测会把用户的凭据发到错处，或启动一个他们没要求的进程。
func resolveTransport(spec launchSpec) (string, error) {
	hasCommand, hasURL := spec.Command != "", spec.URL != ""
	if hasCommand == hasURL {
		return "", fmt.Errorf("mcp: exactly one of command or url is required")
	}
	want := transportStdio
	if hasURL {
		want = transportHTTP
	}
	if spec.Transport == "" {
		return want, nil
	}
	if spec.Transport != transportStdio && spec.Transport != transportHTTP {
		return "", fmt.Errorf("mcp: unknown transport %q (want %q or %q)", spec.Transport, transportStdio, transportHTTP)
	}
	if spec.Transport != want {
		return "", fmt.Errorf("mcp: transport %q does not match %s", spec.Transport, givenField(hasURL))
	}
	return want, nil
}

// givenField names which field the caller supplied, so the mismatch error
// says what to remove.
//
// givenField 指名称调用方给出的是哪个字段，使不一致错误能说明该去掉什么。
func givenField(hasURL bool) string {
	if hasURL {
		return "url"
	}
	return "command"
}
