package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-gocel/gocel/internal/extension/abi"
)

// progressTokenSeq supplies unique progress tokens per call. Tokens are
// process-local and opaque to the server; uniqueness only needs to prevent
// cross-call collision on a single connection, which a monotonic counter
// satisfies.
//
// progressTokenSeq 为每次调用供给唯一 progress token。token 进程本地且对
// 服务端不透明；唯一性只需避免单连接上跨调用碰撞，单调计数器即可满足。
var progressTokenSeq atomic.Int64

// progressToken returns a fresh unique token for one tools/call.
//
// progressToken 返回一次 tools/call 的全新唯一 token。
func progressToken(tool string) string {
	return fmt.Sprintf("gocel-%d-%s", progressTokenSeq.Add(1), tool)
}

// ServerConfig declares one MCP server. Values come from user configuration;
// nothing is hardcoded (single source of truth).
//
// ServerConfig 声明一个 MCP 服务器。配置均来自用户侧，代码不写死（单一来源）。
type ServerConfig struct {
	Name string
	// Transport selects how the server is reached: "stdio" (default when
	// empty and Command is set) or "http" (Streamable HTTP when URL is set).
	// Exactly one of Command and URL must be given; the Compiler validates it
	// at the entry point rather than letting a later layer guess.
	//
	// Transport 选择访问服务端的方式：stdio（Command 存在且为空时默认）或
	// http（URL 存在时为 Streamable HTTP）。Command 与 URL 必须恰给一个；
	// Compiler 在入口处校验，而不是让后续层去猜。
	Transport string
	Command   string
	Args      []string
	Env       map[string]string
	// URL is the MCP endpoint for the http transport. It is ignored by stdio,
	// and Command is ignored by http; the Compiler rejects the combination
	// instead of silently preferring one.
	//
	// URL 是 http 传输的 MCP 端点。stdio 忽略它，http 忽略 Command；组合出现时
	// Compiler 直接拒绝，而非静默偏向其一。
	URL string
	// Headers are extra HTTP headers for the http transport (for example an
	// Authorization token). They are sent on every request, including the
	// initialize handshake.
	//
	// Headers 是 http 传输的额外 HTTP 头（例如 Authorization 令牌）。它们在每个
	// 请求上都发送，包括 initialize 握手。
	Headers map[string]string
	// Roots opts the connection into the MCP roots capability: the server may
	// ask roots/list and is told the session's workspace root and working
	// directory. It is off by default — exposing the filesystem layout is a
	// deliberate operator choice, not an inference.
	//
	// Roots 使连接选择 MCP roots 能力：服务端可请求 roots/list，并获知会话的
	// 工作区根与工作目录。默认关闭——暴露文件系统布局是运维方的刻意选择，非推断。
	Roots bool
	// Sampling opts into the MCP sampling capability: the server may ask the
	// client to complete a prompt with the run's model. Off by default.
	//
	// Sampling 选择 MCP sampling 能力：服务端可请客户端用本次运行的模型补全
	// 提示。默认关闭。
	Sampling bool
	// Elicitation opts into the MCP elicitation capability: the server may ask
	// the human for structured data over the run's channel. Off by default.
	//
	// Elicitation 选择 MCP elicitation 能力：服务端可经运行的通道请人类提供
	// 结构化数据。默认关闭。
	Elicitation bool
}

// remoteCallable is one tool advertised by an MCP server.
// remoteCallable 是 MCP 服务器声明的单个工具。
type remoteCallable struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// conn owns one live MCP server connection. All mutable state lives behind
// mu; callers only ever use the rpc handle returned by ensureLive.
//
// conn 持有一条活动的 MCP 服务器连接。可变状态全部由 mu 保护；调用方
// 只使用 ensureLive 返回的 rpc 句柄。
type conn struct {
	cfg ServerConfig

	mu          sync.Mutex
	rpc         *rpcClient
	initialized bool
	tools       []remoteCallable // cache; valid once initialized
	closed      bool

	// runView is the most recent run context seen on this connection, used to
	// attribute unsolicited server logging notifications (which carry no call
	// token) to the run's event channel. sampler is the matching narrow
	// model-call capability carried by that run context (needed only for MCP
	// sampling). Last writer wins: every caller on one connection belongs to
	// the same run in practice.
	//
	// It has its OWN mutex (runMu), not mu: the read loop calls
	// handleServerMessage, while ensureLive holds mu across the initialize RPC
	// (whose response the read loop must deliver). Sharing mu would deadlock.
	//
	// runView 是本连接最近见到的运行上下文，用于把不带调用 token 的服务端日志
	// 通知归到运行的事件通道。sampler 是该运行上下文携带的配套窄模型调用能力
	// （仅 MCP sampling 需要）。后写者胜：实践中同一连接上的所有调用都属于
	// 同一次运行。
	//
	// 它有自己的锁（runMu），而非 mu：读循环调用 handleServerMessage，而
	// ensureLive 跨 initialize RPC 持有 mu（该响应须由读循环投递）。共用 mu
	// 会死锁。
	runMu   sync.Mutex
	runView extension.Run
	sampler extension.Sampler

	// roots is the most recent roots snapshot the session exposed, guarded by
	// runMu (it is captured from the same run contexts as runCtx). It is
	// served to a server's roots/list request and refreshed on every call, so
	// a run with a different working directory does not leave a stale answer.
	//
	// roots 是会话暴露的最近一次根快照，由 runMu 保护（与 runCtx 从相同运行
	// 上下文捕获）。它用于应答服务端 roots/list，并在每次调用时刷新，故工作目录
	// 不同的运行不会留下陈旧答案。
	roots []mcpRoot

	// changed receives a non-blocking signal when the server reports
	// tools/list_changed. Capacity 1 coalesces a burst of notifications into
	// one pending refresh; the catalog watcher drains it. It is created once
	// and never closed, so the read loop can always signal safely.
	//
	// changed 在服务端报告 tools/list_changed 时收到一个非阻塞信号。容量 1 把
	// 突发通知合并为一次待刷新；目录观察者排空它。它创建一次且从不关闭，故读
	// 循环总能安全发信号。
	changed chan struct{}

	// async bounds concurrent server-initiated callbacks (sampling,
	// elicitation). A full semaphore means a request is refused immediately
	// rather than queued. It is allocated with the conn; a nil channel (only a
	// hand-built test conn) is treated as unbounded.
	//
	// async 限制并发服务端主动回调（sampling、elicitation）。信号量满时请求
	// 立即被拒而非排队。随 conn 分配；nil 通道（只可能是手工构造的测试 conn）
	// 按无界处理。
	async chan struct{}
}

// stdioRW adapts a child process's stdin/stdout pair to one
// ReadWriteCloser for the JSON-RPC client.
//
// stdioRW 把子进程的 stdin/stdout 适配为 JSON-RPC 客户端所需的单一
// ReadWriteCloser。
type stdioRW struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	out   io.ReadCloser
}

func (s *stdioRW) Read(p []byte) (int, error)  { return s.out.Read(p) }
func (s *stdioRW) Write(p []byte) (int, error) { return s.stdin.Write(p) }
func (s *stdioRW) Close() error {
	_ = s.stdin.Close()
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	_ = s.cmd.Wait()
	return nil
}

// startFunc opens the transport named by cfg; overridable in tests.
// startFunc 按 cfg 指定的传输建立连接；测试中可替换。
var startFunc = startTransport

// startTransport dispatches on the configured transport. It is the single
// place that decides stdio versus http, so no caller has to re-derive it.
//
// startTransport 按配置的传输分派。它是决定 stdio 与 http 的唯一位置，故没有
// 调用方需要重新推导。
func startTransport(ctx context.Context, cfg ServerConfig) (transport, error) {
	if cfg.Transport == transportHTTP {
		return newHTTPTransport(cfg.URL, cfg.Headers, nil), nil
	}
	rw, err := startStdio(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return newStdioTransport(rw), nil
}

func startStdio(ctx context.Context, cfg ServerConfig) (io.ReadWriteCloser, error) {
	// The process lifetime belongs to the conn (killed explicitly by
	// stdioRW.Close), never to the caller's context. Tying it to ctx would
	// kill a long-lived MCP server the moment the installing tool call (or the
	// run) is canceled — the server must outlive any single call.
	//
	// 进程生命周期属于 conn（由 stdioRW.Close 显式杀掉），绝不属于调用方的
	// context。绑到 ctx 会在安装工具调用（或本次运行）取消的瞬间杀掉长活动
	// MCP 服务——服务必须比任何单次调用活得更久。
	_ = ctx
	cmd := exec.Command(cfg.Command, cfg.Args...)
	cmd.Env = os.Environ()
	for k, v := range cfg.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("mcp %q: start %s: %w", cfg.Name, cfg.Command, err)
	}
	return &stdioRW{cmd: cmd, stdin: stdin, out: stdout}, nil
}

// ensureLive lazily starts the process and performs the initialize
// handshake once, returning the live rpc handle.
//
// ensureLive 惰性启动进程、只执行一次 initialize 握手，返回可用的 rpc 句柄。
func (c *conn) ensureLive(ctx context.Context) (*rpcClient, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, fmt.Errorf("mcp %q: connection closed", c.cfg.Name)
	}
	if c.initialized {
		return c.rpc, nil
	}
	t, err := startFunc(ctx, c.cfg)
	if err != nil {
		return nil, err
	}
	rpc := newRPCClientTransport(t)
	rpc.setMessageHandler(c.handleServerMessage)
	rpc.setCatalogChangedHandler(c.notifyCatalogChanged)
	rpc.setAsyncRequestHandler(c.handleServerRequest)
	if c.cfg.Roots {
		rpc.setRootsHandler(c.rootsSnapshot)
	}
	c.rpc = rpc
	caps := map[string]any{}
	if c.cfg.Roots {
		caps["roots"] = map[string]any{}
	}
	if c.cfg.Sampling {
		caps["sampling"] = map[string]any{}
	}
	if c.cfg.Elicitation {
		caps["elicitation"] = map[string]any{}
	}
	params := map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    caps,
		"clientInfo":      map[string]string{"name": "gocel", "version": "1.0"},
	}
	if _, err := rpc.call(ctx, "initialize", params); err != nil {
		_ = rpc.Close()
		return nil, fmt.Errorf("mcp %q: initialize: %w", c.cfg.Name, err)
	}
	if err := rpc.notify("notifications/initialized", nil); err != nil {
		_ = rpc.Close()
		return nil, fmt.Errorf("mcp %q: initialized: %w", c.cfg.Name, err)
	}
	c.initialized = true
	return rpc, nil
}

// listTools returns the cached (or freshly fetched) tool catalog.
// listTools 返回缓存的（或新拉取的）工具目录。
func (c *conn) listTools(ctx context.Context) ([]remoteCallable, error) {
	if _, err := c.ensureLive(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.tools != nil {
		tools := c.tools
		c.mu.Unlock()
		return tools, nil
	}
	c.mu.Unlock()
	return c.fetchTools(ctx)
}

// refreshTools bypasses the cache and re-reads the catalog, updating it. It
// is the catalog watcher's read path after tools/list_changed.
//
// refreshTools 绕过缓存重新读取目录并更新它。它是目录观察者在
// tools/list_changed 后的读取路径。
func (c *conn) refreshTools(ctx context.Context) ([]remoteCallable, error) {
	if _, err := c.ensureLive(ctx); err != nil {
		return nil, err
	}
	return c.fetchTools(ctx)
}

// fetchTools performs one tools/list and caches the result. It is the single
// source of the catalog fetch.
//
// fetchTools 执行一次 tools/list 并缓存结果。它是目录拉取的单一来源。
func (c *conn) fetchTools(ctx context.Context) ([]remoteCallable, error) {
	rpc, err := c.ensureLive(ctx)
	if err != nil {
		return nil, err
	}
	result, err := rpc.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, fmt.Errorf("mcp %q: tools/list: %w", c.cfg.Name, err)
	}
	var payload struct {
		Tools []remoteCallable `json:"tools"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		return nil, fmt.Errorf("mcp %q: decode tools/list: %w", c.cfg.Name, err)
	}
	c.mu.Lock()
	c.tools = payload.Tools
	c.mu.Unlock()
	return payload.Tools, nil
}

// notifyCatalogChanged signals the catalog watcher without blocking: a full
// buffer already means a refresh is pending, so dropping the duplicate is
// correct (and required — this runs on the read loop).
//
// notifyCatalogChanged 非阻塞地对目录观察者发信号：缓冲已满即表示有待刷新，
// 故丢弃重复信号是正确的（且必需——它在读循环上运行）。
func (c *conn) notifyCatalogChanged() {
	select {
	case c.changed <- struct{}{}:
	default:
	}
}

// callTool invokes a remote tool and flattens its text content into a string.
// callTool 调用远程工具并把文本内容展平为字符串。
func (c *conn) callTool(ctx context.Context, runCtx extension.Run, name string, args map[string]any) (out string, err error) {
	start := time.Now()
	obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "mcp tool call started",
		slog.Any("server", c.cfg.Name),
		slog.Any(obs.KeyTool, name))
	defer func() {
		attrs := []slog.Attr{
			slog.Any("server", c.cfg.Name),
			slog.Any(obs.KeyTool, name),
			slog.Int(obs.KeyResultBytes, len(out)),
			obs.Duration(start),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelWarn, "mcp tool call failed", attrs...)
		} else {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "mcp tool call finished", attrs...)
		}
	}()
	c.setRunContext(runCtx)
	rpc, err := c.ensureLive(ctx)
	if err != nil {
		return "", err
	}
	params := map[string]any{"name": name}
	if args != nil {
		params["arguments"] = args
	}

	// Declare a progress token so a long-running server can stream progress;
	// forward each notification as an advisory tool-output frame. Servers
	// that ignore the token simply never notify — behaviour is unchanged.
	//
	// 声明 progress token 使长耗时服务端可流式上报进度；把每条通知转发为
	// 建议性工具输出帧。忽略 token 的服务端只是不发通知——行为不变。
	token := progressToken(name)
	params["_meta"] = map[string]any{"progressToken": token}
	var h progressHandler
	if runCtx != nil {
		h = func(pn progressNotification) {
			msg := fmt.Sprintf("mcp %s/%s: progress %.0f%%", c.cfg.Name, name, pn.Progress*100)
			runCtx.Emit(ctx, event.StyledOutputFrame(msg, event.StyleToolOutput))
		}
	}

	result, err := rpc.callWithProgress(ctx, "tools/call", params, token, h)
	if err != nil {
		return "", fmt.Errorf("mcp %q: tools/call %s: %w", c.cfg.Name, name, err)
	}
	var payload struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		return "", fmt.Errorf("mcp %q: decode tools/call: %w", c.cfg.Name, err)
	}
	var text string
	for _, part := range payload.Content {
		if part.Type == "text" {
			text += part.Text
		}
	}
	if payload.IsError {
		return "", fmt.Errorf("mcp %q: tool %s failed: %s", c.cfg.Name, name, text)
	}
	return text, nil
}

// eventMethod is the gocel extension notification method. An MCP server that
// opts into the interceptor position receives one notification per agent lifecycle
// event; it is namespaced so it can never collide with a standard MCP method.
//
// eventMethod 是 gocel 扩展通知方法。选择模块位置的服务端每个 agent 生命周期
// 事件收到一条通知；它带命名空间，绝不会与标准 MCP 方法冲突。
const eventMethod = "notifications/gocel/event"

// notifyEvent delivers one lifecycle event to the server as a JSON-RPC
// notification. It is fire-and-forget: the server cannot rewrite or block via
// a notification, which is why an MCP hook handler is an observer. A write failure
// is still returned as an error, so a dead connection is never silent.
//
// notifyEvent 把一个生命周期事件以 JSON-RPC 通知投递给服务端。它是即发即忘：
// 服务端无法通过通知改写或阻断，故 MCP 模块是观察者。写失败仍返回错误，使死
// 连接绝不被静默。
func (c *conn) notifyEvent(ctx context.Context, runCtx extension.Run, evt abi.ExtEvent) error {
	c.setRunContext(runCtx)
	rpc, err := c.ensureLive(ctx)
	if err != nil {
		return err
	}
	if err := rpc.notify(eventMethod, evt); err != nil {
		return fmt.Errorf("mcp %q: %s: %w", c.cfg.Name, eventMethod, err)
	}
	return nil
}

func (c *conn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.initialized = false
	c.tools = nil
	if c.rpc == nil {
		return nil
	}
	rpc := c.rpc
	c.rpc = nil
	return rpc.Close()
}

// setRunContext records the run context used to attribute unsolicited server
// traffic (logging notifications) and, when the connection opted into roots,
// to derive the current filesystem roots. Last writer wins; all callers on one
// connection belong to the same run in practice.
//
// setRunContext 记录用于归属服务端主动流量（日志通知）的运行上下文，并在连接
// 选择 roots 时派生当前文件系统根。后写者胜；实践中同一连接上的所有调用都
// 属于同一次运行。
func (c *conn) setRunContext(runCtx extension.Run) {
	if runCtx == nil {
		return
	}
	c.runMu.Lock()
	c.runView = runCtx
	c.sampler = runCtx.Sampler()
	if c.cfg.Roots {
		c.roots = rootsFromContext(runCtx)
	}
	c.runMu.Unlock()
}

// rootsSnapshot returns a copy of the current roots for a server roots/list
// request. It runs on the read loop, so it must never block (runMu is held
// only for the copy). It never returns nil: an opted-in but rootless session
// answers with an empty list, as MCP requires.
//
// rootsSnapshot 为服务端 roots/list 请求返回当前根的副本。它在读循环上运行，
// 故绝不阻塞（runMu 仅为复制而持有）。它绝不返回 nil：已选择但无根的会话以空
// 列表应答，这是 MCP 的要求。
func (c *conn) rootsSnapshot() []mcpRoot {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	out := make([]mcpRoot, len(c.roots))
	copy(out, c.roots)
	return out
}

// rootsFromContext derives the client's roots from the run's runtime facts:
// the workspace root and the working directory — the authoritative locations
// a server may address. Non-absolute paths are dropped: a file URI needs an
// absolute path, and a relative root would be a lie.
//
// rootsFromContext 从运行的运行时事实派生客户端根：工作区根与工作目录——
// 告知服务端可寻址的权威位置。非绝对路径被丢弃：file URI 需要绝对路径，
// 相对根会是谎言。
func rootsFromContext(runCtx extension.Run) []mcpRoot {
	if runCtx == nil {
		return nil
	}
	ws := runCtx.Workspace()
	if ws == nil {
		return nil
	}
	root := ws.Root()
	if !filepath.IsAbs(root) {
		return nil
	}
	return []mcpRoot{{URI: fileURI(root), Name: filepath.Base(root)}}
}

// fileURI renders an absolute path as a file:// URI. A Windows path is absolute
// by its volume ("C:..."), which url.URL would read as a host, so the volume is
// placed behind the URI's root slash: file:///C:/... . Unix paths already begin
// at the root and are unchanged.
//
// fileURI 把绝对路径渲染为 file:// URI。Windows 路径由其卷名（"C:..."）而绝对，
// url.URL 会把卷名读作主机，故卷名被放到 URI 的根斜杠之后：file:///C:/...。Unix 路径
// 本就始于根，不变。
func fileURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// runContext returns the recorded run view and matching sampler, or nils if
// none was seen.
//
// runContext 返回已记录的运行视图与配套采样器；未见过时为 nil。
func (c *conn) runContext() (extension.Run, extension.Sampler) {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	return c.runView, c.sampler
}

// handleServerMessage surfaces one server logging notification as an advisory
// tool-output frame on the run's channel. It runs on the connection's read
// loop, so it never blocks: without a recorded run context or emitter the
// notification is dropped (observability is best-effort, never load-bearing).
//
// handleServerMessage 把一条服务端日志通知作为建议性工具输出帧发布到运行的
// 通道。它在连接的读循环上运行，故绝不阻塞：没有记录的运行上下文或 emitter 时
// 通知被丢弃（观测是尽力而为，绝非承重）。
func (c *conn) handleServerMessage(lg serverLog) {
	runCtx, _ := c.runContext()
	if runCtx == nil {
		return
	}
	runCtx.Emit(context.Background(), event.StyledOutputFrame(formatServerLog(c.cfg.Name, lg), event.StyleToolOutput))
}

// formatServerLog renders one server log line for the run's event stream.
//
// formatServerLog 为运行的事件流渲染一行服务端日志。
func formatServerLog(server string, lg serverLog) string {
	data := string(lg.Data)
	if data == "" {
		data = "{}"
	}
	if lg.Logger != "" {
		return fmt.Sprintf("mcp %s: [%s] %s: %s", server, lg.Level, lg.Logger, data)
	}
	return fmt.Sprintf("mcp %s: [%s] %s", server, lg.Level, data)
}
