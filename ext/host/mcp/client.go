package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// protocolVersion is the MCP revision spoken on the wire.
// protocolVersion 是线上使用的 MCP 协议版本。
const protocolVersion = "2024-11-05"

// outboundQueueLimit bounds the single-writer queue. Enqueuing past it applies
// backpressure to the caller instead of growing without limit against a peer
// that has stopped reading.
//
// outboundQueueLimit 限定单一写协程队列。超过它时对调用方施加背压，而非在
// 对端停止读取时无界增长。
const outboundQueueLimit = 64

// errClientClosed reports use of a client whose stream has ended.
// errClientClosed 表示使用了流已结束的客户端。
var errClientClosed = errors.New("mcp: connection closed")

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcCall struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      float64         `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

// inbound is the read loop's view of one line: it keeps the raw id so a
// server-initiated REQUEST (method + id) can be told apart from a
// notification (method, no id). rpcResponse's float64 id cannot make that
// distinction because an absent id and id 0 both decode to zero.
//
// inbound 是读循环对一行的视图：保留原始 id，以便区分服务端主动请求
// （method + id）与通知（method，无 id）。rpcResponse 的 float64 id 无法
// 区分——缺失 id 与 id 0 都解码为零。
type inbound struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// present reports whether the message carried a non-null id.
// present 报告消息是否携带非 null 的 id。
func (m inbound) present() bool {
	return len(m.ID) > 0 && string(m.ID) != "null"
}

// rpcServerError is the reply to a server-initiated request this client does
// not implement: JSON-RPC method-not-found, so the server can fail its call
// instead of waiting forever for an answer.
//
// rpcServerError 是对本客户端未实现的服务端主动请求的应答：JSON-RPC
// method-not-found，使服务端能失败其调用，而非永久等待应答。
type rpcServerError struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   *rpcError       `json:"error"`
}

// rpcServerResult is the reply to a server-initiated request this client DOES
// serve (ping, and roots/list when opted in): a result. ID is kept raw so any
// id shape the server used is echoed back verbatim.
//
// rpcServerResult 是对本客户端确实服务的服务端主动请求（ping，以及选择后的
// roots/list）的应答：一个结果。ID 保持原始形式，使服务端所用的任意 id 形状被
// 原样回显。
type rpcServerResult struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
}

// mcpRoot is one filesystem root the client exposes to a server (MCP
// roots/list): a file:// URI with an optional display name.
//
// mcpRoot 是客户端向服务端暴露的一个文件系统根（MCP roots/list）：file:// URI
// 加可选显示名。
type mcpRoot struct {
	URI  string `json:"uri"`
	Name string `json:"name,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("mcp rpc error %d: %s", e.Code, e.Message) }

// serverLog is the MCP notifications/message payload: the server's logging
// channel. It is the server->client observability traffic the host surfaces
// as a tool-output frame during a run.
//
// serverLog 是 MCP notifications/message 载荷：服务端的日志通道。它是宿主在
// 运行期间作为工具输出帧呈现的服务端→客户端观测流量。
type serverLog struct {
	Level  string          `json:"level"`
	Logger string          `json:"logger,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
}

// messageHandler receives one server logging notification; it runs on the
// read loop goroutine, so it must be cheap and never block.
//
// messageHandler 接收一条服务端日志通知；它在读循环协程上运行，必须轻量且
// 绝不阻塞。
type messageHandler func(serverLog)

// progressNotification is the MCP notifications/progress payload: a server
// emits it (no id) during a long-running request that declared a
// progressToken.
//
// progressNotification 是 MCP notifications/progress 载荷：服务端在声明了
// progressToken 的长耗时请求期间以无 id 通知的形式发出。
type progressNotification struct {
	ProgressToken string  `json:"progressToken"`
	Progress      float64 `json:"progress"`
	Total         float64 `json:"total,omitempty"`
}

// progressHandler receives one progress notification; it runs on the read
// loop goroutine, so it must be cheap and never block.
//
// progressHandler 接收一条进度通知；它在读循环协程上运行，必须轻量且绝不阻塞。
type progressHandler func(progressNotification)

// rpcClient multiplexes concurrent calls over one message transport.
// A single writer goroutine owns Send and drains an outbound queue, so neither
// the read loop nor a caller ever blocks on a slow or stalled peer — the read
// loop only enqueues replies and returns to reading. The transport is a
// message channel rather than a byte stream because the Streamable HTTP
// transport answers each message with its own HTTP response; see transport.go.
//
// rpcClient 在单一消息传输上多路复用并发调用。单一写协程独占 Send 并排空出站
// 队列，故读循环与调用方都不会阻塞在慢或停滞的对端上——读循环只入队应答便返回
// 继续读取。传输是消息通道而非字节流，因为 Streamable HTTP 用各自的 HTTP 响应
// 应答每条消息；详见 transport.go。
type rpcClient struct {
	t      transport
	nextID int64

	// outCond guards outQueue/outErr via outMu: write enqueues (waiting only
	// under backpressure), writeLoop drains. Owned by no other lock.
	//
	// outCond 经 outMu 保护 outQueue/outErr：write 入队（仅在背压下等待），
	// writeLoop 排空。不与其他锁关联。
	outMu    sync.Mutex
	outCond  *sync.Cond
	outQueue [][]byte
	outErr   error

	mu      sync.Mutex
	pending map[int64]chan rpcResponse
	closed  bool
	done    chan struct{}

	// progress maps a progressToken to its handler. It is written by
	// callWithProgress and read (and deleted) by the read loop; both sides
	// hold mu.
	//
	// progress 将 progressToken 映射到处理器。callWithProgress 写入，读循环
	// 读取并删除；两侧均持 mu。
	progress map[string]progressHandler

	// onMessage handles server logging notifications. It is set once by the
	// owning conn and read by the read loop; both sides hold mu.
	//
	// onMessage 处理服务端日志通知。由所属 conn 设置一次，读循环读取；两侧
	// 均持 mu。
	onMessage messageHandler

	// onCatalogChanged is notified (not called with data) when the server
	// reports tools/list_changed. It runs on the read loop, so it must not
	// block; the owning conn only signals a channel. Set once by the conn and
	// read by the read loop; both sides hold mu.
	//
	// onCatalogChanged 在服务端报告 tools/list_changed 时被通知（不带数据）。
	// 它在读循环上运行，故绝不阻塞；所属 conn 只对通道发信号。由 conn 设置
	// 一次，读循环读取；两侧均持 mu。
	onCatalogChanged func()

	// rootsHandler supplies the client's current roots for a server
	// roots/list request. It runs on the read loop, so it must not block; the
	// owner returns a copy. nil means the client did not opt into roots, and a
	// roots/list request is refused method-not-found.
	//
	// rootsHandler 为服务端 roots/list 请求提供客户端当前根。它在读循环上运行，
	// 故绝不阻塞；拥有者返回副本。nil 表示客户端未选择 roots，roots/list 请求
	// 以 method-not-found 拒绝。
	rootsHandler func() []mcpRoot

	// asyncRequestHandler takes over a server request that must not run on the
	// read loop (sampling: a model call; elicitation: a human wait). It is
	// called ON the read loop and must return quickly after spawning its own
	// goroutine, reporting whether it owned the reply. nil, or false, falls
	// through to the method-not-found refusal.
	//
	// asyncRequestHandler 接管不得在读循环上运行的服务端请求（sampling：模型
	// 调用；elicitation：等人）。它在读循环上被调用，须在启动自己的协程后迅速
	// 返回，并报告是否拥有应答。nil 或返回 false 落到 method-not-found 拒绝。
	asyncRequestHandler func(*rpcClient, inbound) bool
}

func newRPCClient(rw io.ReadWriteCloser) *rpcClient {
	return newRPCClientTransport(newStdioTransport(rw))
}

// readMessages routes every message the transport delivers. It is the only
// reader, so routing needs no lock ordering against other messages.
//
// readMessages 路由传输投递的每条消息。它是唯一读者，故路由无需与其他消息
// 建立锁序。
func (c *rpcClient) readMessages() {
	for msg := range c.t.Receive() {
		if msg.Method != "" {
			c.routeServerInitiated(msg)
			continue
		}
		if !msg.present() {
			continue
		}
		var id float64
		if err := json.Unmarshal(msg.ID, &id); err != nil {
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[int64(id)]
		c.mu.Unlock()
		if ok {
			ch <- rpcResponse{JSONRPC: msg.JSONRPC, ID: id, Result: msg.Result, Error: msg.Error}
		}
	}
	c.fail(nil)
}

// fail marks the stream dead, waking pending calls and a backpressured writer.
// It is idempotent and closes done exactly once; a nil err (the read loop
// seeing EOF) still ends the stream for writers.
//
// fail 标记流失效，唤醒等待中的调用与被背压的写协程。幂等，且只关闭一次 done；
// err 为 nil（读循环见 EOF）对写方同样意味着流已结束。
func (c *rpcClient) fail(err error) {
	if err == nil {
		err = errClientClosed
	}
	c.mu.Lock()
	already := c.closed
	c.closed = true
	c.mu.Unlock()
	if already {
		return
	}
	c.outMu.Lock()
	if c.outErr == nil {
		c.outErr = err
	}
	c.outCond.Broadcast()
	c.outMu.Unlock()
	close(c.done)
}

// writeLoop is the sole caller of rw.Write. It drains the outbound queue in
// order and, on the first write error, fails the stream once.
//
// writeLoop 是 rw.Write 的唯一调用者。它按序排空出站队列，并在首个写错误时
// 一次性令流失效。
func (c *rpcClient) writeLoop() {
	for {
		data, ok := c.nextWrite()
		if !ok {
			return
		}
		if err := c.t.Send(context.Background(), data); err != nil {
			c.fail(transportError("send", err))
			return
		}
	}
}

// nextWrite pops one queued line, waiting while the queue is empty and the
// stream is live.
//
// nextWrite 弹出一条排队行；队列为空且流仍存活时等待。
func (c *rpcClient) nextWrite() ([]byte, bool) {
	c.outMu.Lock()
	defer c.outMu.Unlock()
	for len(c.outQueue) == 0 {
		if c.outErr != nil {
			return nil, false
		}
		c.outCond.Wait()
	}
	data := c.outQueue[0]
	c.outQueue = c.outQueue[1:]
	c.outCond.Signal() // wake a write blocked on backpressure
	return data, true
}

// routeServerInitiated handles a message carrying a method: a notification
// (progress, server logging, and future observers) or a server-initiated
// request. ping is answered with an empty result (the MCP client's one
// mandatory reply); roots/list is answered when the client opted into roots;
// sampling/elicitation are dispatched off the read loop when opted in; any
// other request is answered method-not-found so a server that asks for a
// capability the operator did not grant fails fast instead of blocking on a
// reply that never comes.
//
// routeServerInitiated 处理携带 method 的消息：通知（progress、服务端日志及未来
// 的观察者）或服务端主动请求。ping 以空结果应答（MCP 客户端唯一必须的应答）；
// 客户端选择 roots 时 roots/list 被应答；选择后 sampling/elicitation 被派到读
// 循环之外；其余请求以 method-not-found 应答，使请求运维方未授予能力的服务端
// 快速失败，而非阻塞在永不到来的应答上。
func (c *rpcClient) routeServerInitiated(msg inbound) {
	if msg.present() {
		c.replyServerRequest(msg)
		return
	}
	switch msg.Method {
	case "notifications/progress":
		var pn progressNotification
		if err := json.Unmarshal(msg.Params, &pn); err != nil {
			return
		}
		c.mu.Lock()
		h, ok := c.progress[pn.ProgressToken]
		c.mu.Unlock()
		if ok && h != nil {
			h(pn)
		}
	case "notifications/message":
		c.mu.Lock()
		h := c.onMessage
		c.mu.Unlock()
		if h == nil {
			return
		}
		var lg serverLog
		if err := json.Unmarshal(msg.Params, &lg); err != nil {
			return
		}
		h(lg)
	case "notifications/tools/list_changed":
		c.mu.Lock()
		h := c.onCatalogChanged
		c.mu.Unlock()
		if h != nil {
			h()
		}
	}
}

// replyServerRequest answers a server-initiated request. ping is the one
// request every MCP client must serve; it gets an empty object result.
// roots/list is served only when the client opted into roots (a handler is
// installed); otherwise — and for every other request — it is refused
// method-not-found, so a server cannot assume capabilities the operator did
// not grant.
//
// replyServerRequest 应答服务端主动请求。ping 是每个 MCP 客户端都必须服务的
// 请求，以空对象结果应答。roots/list 仅在客户端选择 roots（已安装处理器）时
// 服务；否则——以及其余请求——以 method-not-found 拒绝，使服务端不能假定运维方
// 未授予的能力。
func (c *rpcClient) replyServerRequest(msg inbound) {
	if msg.Method == "ping" {
		_ = c.write(rpcServerResult{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage("{}")})
		return
	}
	if msg.Method == "roots/list" {
		c.mu.Lock()
		h := c.rootsHandler
		c.mu.Unlock()
		if h != nil {
			result, err := json.Marshal(map[string]any{"roots": h()})
			if err == nil {
				_ = c.write(rpcServerResult{JSONRPC: "2.0", ID: msg.ID, Result: result})
				return
			}
		}
	}
	// A request that needs a slow callback (model call, human wait) is handed
	// to the async handler, which takes ownership of the reply. This call runs
	// on the read loop, so the handler only spawns a goroutine.
	//
	// 需要慢回调（模型调用、等人）的请求交给异步处理器，由它拥有应答。本调用
	// 在读循环上运行，故处理器只启动协程。
	c.mu.Lock()
	h := c.asyncRequestHandler
	c.mu.Unlock()
	if h != nil && h(c, msg) {
		return
	}
	reply := rpcServerError{JSONRPC: "2.0", ID: msg.ID, Error: &rpcError{Code: -32601, Message: "gocel client does not implement " + msg.Method}}
	_ = c.write(reply)
}

// setMessageHandler installs the server logging handler (nil disables it).
//
// setMessageHandler 安装服务端日志处理器（nil 禁用）。
func (c *rpcClient) setMessageHandler(h messageHandler) {
	c.mu.Lock()
	c.onMessage = h
	c.mu.Unlock()
}

// setCatalogChangedHandler installs the tools/list_changed handler (nil
// disables it).
//
// setCatalogChangedHandler 安装 tools/list_changed 处理器（nil 禁用）。
func (c *rpcClient) setCatalogChangedHandler(h func()) {
	c.mu.Lock()
	c.onCatalogChanged = h
	c.mu.Unlock()
}

// setRootsHandler installs the roots/list supplier (nil disables it, making
// roots/list answer method-not-found).
//
// setRootsHandler 安装 roots/list 供给器（nil 禁用，使 roots/list 以
// method-not-found 应答）。
func (c *rpcClient) setRootsHandler(h func() []mcpRoot) {
	c.mu.Lock()
	c.rootsHandler = h
	c.mu.Unlock()
}

// setAsyncRequestHandler installs the handler for server requests that must
// run off the read loop (nil disables it).
//
// setAsyncRequestHandler 安装「不得在读循环上运行」的服务端请求处理器（nil 禁用）。
func (c *rpcClient) setAsyncRequestHandler(h func(*rpcClient, inbound) bool) {
	c.mu.Lock()
	c.asyncRequestHandler = h
	c.mu.Unlock()
}

// call performs one request and waits for its response, the context, or a
// dead stream — whichever comes first.
// call 执行一次请求，等待响应、context 结束或流断开（先到者生效）。
func (c *rpcClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, fmt.Errorf("mcp: connection closed")
	}
	c.nextID++
	id := c.nextID
	ch := make(chan rpcResponse, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	if err := c.write(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params}); err != nil {
		return nil, err
	}
	select {
	case resp := <-ch:
		if resp.Error != nil {
			return nil, resp.Error
		}
		return resp.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, fmt.Errorf("mcp: connection closed")
	}
}

// notify sends a one-way message.
// notify 发送单向消息。
func (c *rpcClient) notify(method string, params any) error {
	return c.write(rpcCall{JSONRPC: "2.0", Method: method, Params: params})
}

// callWithProgress performs a request whose server may emit
// notifications/progress for the given token. The handler runs on the read
// loop goroutine and is unregistered before the call returns (success, error,
// or cancellation), so a stale server notification can never leak into a
// later call. h may be nil; then the token is still declared (harmless) but
// no progress is delivered.
//
// callWithProgress 执行一个请求，其服务端可能对给定 token 发出
// notifications/progress。handler 在读循环协程上运行，并在调用返回（成功、
// 出错或取消）前注销，因此过期的服务端通知绝不会泄漏到后续调用。h 可为
// nil；此时 token 仍被声明（无害）但不投递进度。
func (c *rpcClient) callWithProgress(ctx context.Context, method string, params any, token string, h progressHandler) (json.RawMessage, error) {
	if token != "" && h != nil {
		c.mu.Lock()
		c.progress[token] = h
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			delete(c.progress, token)
			c.mu.Unlock()
		}()
	}
	return c.call(ctx, method, params)
}

// write marshals and enqueues one message for the writer goroutine, returning
// as soon as it is queued — never waiting on the peer unless the bounded queue
// is full (backpressure), and never returning the I/O error, which the writer
// surfaces by failing the stream. A marshal error is returned directly; a
// message attempted on an already-dead stream returns that stream's error.
//
// write 序列化一条消息并排入写协程队列，入队即返回——除非有界队列已满（背压），
// 否则绝不等待对端，也不返回 I/O 错误（由写方令流失效来呈现）。序列化错误直接
// 返回；对已失效的流写入则返回该流的错误。
func (c *rpcClient) write(msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("mcp: marshal: %w", err)
	}
	line := append(data, '\n')
	c.outMu.Lock()
	for len(c.outQueue) >= outboundQueueLimit && c.outErr == nil {
		c.outCond.Wait()
	}
	if c.outErr != nil {
		err := c.outErr
		c.outMu.Unlock()
		return err
	}
	c.outQueue = append(c.outQueue, line)
	c.outCond.Signal()
	c.outMu.Unlock()
	return nil
}

func (c *rpcClient) Close() error {
	c.mu.Lock()
	already := c.closed
	c.closed = true
	c.mu.Unlock()
	if already {
		return nil
	}
	c.outMu.Lock()
	if c.outErr == nil {
		c.outErr = errClientClosed
	}
	c.outCond.Broadcast()
	c.outMu.Unlock()
	close(c.done)
	return c.t.Close()
}
