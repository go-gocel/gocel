package mcp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
)

// sessionHeader is the header the server uses to pin a session to this
// client; once seen it must be echoed on every subsequent request.
//
// sessionHeader 是服务端用来把会话绑定到本客户端的头；一旦见到，其后每个
// 请求都必须回带。
const sessionHeader = "Mcp-Session-Id"

// httpTransport speaks the MCP Streamable HTTP transport (spec revision
// 2025-03-26, carried forward by 2025-06-18). Every message is its own HTTP
// POST to one endpoint, and the POST's response carries the reply: either one
// application/json object or a text/event-stream whose events are the reply
// plus any notifications the server chose to interleave for that request.
//
// It deliberately does NOT keep one long-lived SSE connection as the main
// channel. The spec requires client messages to be POSTed and makes the
// standalone GET stream optional and free of responses, so a GET-only design
// would both violate the POST rule and lose the messages a server interleaves
// on a POST response.
//
// httpTransport 实现 MCP Streamable HTTP 传输（规范修订 2025-03-26，
// 2025-06-18 沿用）。每条消息都是发往同一端点的独立 HTTP POST，POST 的响应
// 承载应答：或为一个 application/json 对象，或为 text/event-stream，其事件即
// 应答加上服务端为该请求穿插的通知。
//
// 它刻意不把一条长连 SSE 当主通道。规范要求客户端消息必须 POST，且把独立的
// GET 流列为可选且不承载应答，故仅用 GET 的设计既违反 POST 规则，又会丢掉
// 服务端在 POST 响应上穿插的消息。
type httpTransport struct {
	url     string
	headers map[string]string
	client  *http.Client

	in  chan inbound
	out chan inbound

	// quit is closed by Close so a deliver blocked on a full channel can give
	// up instead of leaking the goroutine.
	//
	// quit 由 Close 关闭，使阻塞在满通道上的 deliver 可以放弃而非泄漏协程。
	quit chan struct{}

	mu      sync.Mutex
	session string
	closed  bool

	closeOnce sync.Once
	wg        sync.WaitGroup
}

// newHTTPTransport returns a transport posting to url. The session id is
// learned from the first response and echoed afterwards.
//
// newHTTPTransport 返回向 url 发起 POST 的传输。会话 id 从首个响应学到，其后
// 回带。
func newHTTPTransport(url string, headers map[string]string, client *http.Client) *httpTransport {
	if client == nil {
		client = http.DefaultClient
	}
	t := &httpTransport{url: url, headers: headers, client: client, in: make(chan inbound, 16), out: make(chan inbound), quit: make(chan struct{})}
	go t.pump()
	return t
}

// Receive exposes a channel that ends when the transport closes. The internal
// channel is not closed by Close (a concurrent sender would panic), so this
// closes the view instead.
//
// Receive 暴露在传输关闭时结束的通道。内部通道不由 Close 关闭（并发发送方会
// panic），故改为关闭这个视图。
func (t *httpTransport) Receive() <-chan inbound { return t.out }

// Send posts one message and feeds every message in its response to Receive.
// It returns once the response has been consumed, so the single writer in
// rpcClient cannot interleave two POSTs.
//
// Send 投递一条消息，并把其响应中的每条消息送入 Receive。它在响应被消费完后
// 才返回，故 rpcClient 的单一写方不会交错两次 POST。
func (t *httpTransport) Send(ctx context.Context, msg []byte) error {
	req, err := t.newRequest(ctx, msg)
	if err != nil {
		return transportError("request", err)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return transportError("post", err)
	}
	defer resp.Body.Close()

	if err := t.captureSession(resp); err != nil {
		return err
	}
	if resp.StatusCode == http.StatusAccepted {
		return nil // notification/response: accepted, nothing to read
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024))
		return transportError("post", fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(body))))
	}
	return t.consume(resp)
}

// newRequest builds the POST, applying the headers the spec requires: the
// dual Accept (both reply shapes must be supported) and any configured
// headers plus the learned session id.
//
// newRequest 构造该 POST，应用规范要求的头：双 Accept（两种应答形态都必须
// 支持）以及配置的头和已学到的会话 id。
func (t *httpTransport) newRequest(ctx context.Context, msg []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(msg))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	// The spec: "The client MUST include an Accept header, listing both
	// application/json and text/event-stream as supported content types."
	//
	// 规范：客户端必须带上同时列出 application/json 与 text/event-stream 的
	// Accept 头。
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	t.mu.Lock()
	if t.session != "" {
		req.Header.Set(sessionHeader, t.session)
	}
	t.mu.Unlock()
	return req, nil
}

// captureSession records the session id the server assigned, rejecting a
// response that discards a session we already had: the spec defines that as a
// new session, and silently continuing would split the conversation across
// two servers.
//
// captureSession 记录服务端分配的会话 id；若响应丢弃了我们已有的会话则报错：
// 规范把那种情况定义为新会话，静默续用会把对话劈到两个服务端上。
func (t *httpTransport) captureSession(resp *http.Response) error {
	got := resp.Header.Get(sessionHeader)
	if got == "" {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.session != "" && t.session != got {
		return transportError("session", fmt.Errorf("server replaced session %q with %q", t.session, got))
	}
	t.session = got
	return nil
}

// consume reads a successful response body, which is either one JSON object
// or an SSE stream, and feeds every message found to Receive.
//
// consume 读取成功的响应体（或为一个 JSON 对象，或为 SSE 流），并把找到的每条
// 消息送入 Receive。
func (t *httpTransport) consume(resp *http.Response) error {
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		media = ""
	}
	switch media {
	case "text/event-stream":
		return t.consumeSSE(resp.Body)
	case "application/json", "":
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		if err != nil {
			return transportError("read", err)
		}
		if !t.deliver(body) {
			return nil // empty or non-JSON body: nothing to route
		}
		return nil
	default:
		return transportError("content-type", fmt.Errorf("unsupported %q", media))
	}
}

// consumeSSE reads an event stream until it ends or the connection closes.
// Only data fields carry messages; event/id/retry fields are framing.
//
// consumeSSE 读取事件流直至结束或连接关闭。只有 data 字段承载消息；
// event/id/retry 属于分帧。
func (t *httpTransport) consumeSSE(body io.Reader) error {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var data bytes.Buffer
	for sc.Scan() {
		line := sc.Text()
		if line == "" { // blank line ends an event
			if data.Len() > 0 {
				t.deliver(data.Bytes())
				data.Reset()
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			chunk := strings.TrimPrefix(line, "data:")
			chunk = strings.TrimPrefix(chunk, " ")
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(chunk)
		}
	}
	if data.Len() > 0 {
		t.deliver(data.Bytes())
	}
	if err := sc.Err(); err != nil && err != io.ErrUnexpectedEOF {
		return transportError("stream", err)
	}
	return nil
}

// deliver routes one payload to Receive, reporting whether it was a message
// this client routes. A non-message payload is dropped rather than ending the
// connection: servers are allowed to interleave unrelated output.
//
// deliver 把一个载荷送入 Receive，并报告它是否为本客户端路由的消息。非消息载荷
// 被丢弃而非结束连接：服务端允许穿插无关输出。
func (t *httpTransport) deliver(payload []byte) bool {
	msg, ok := decodeInbound(bytes.TrimSpace(payload))
	if !ok {
		return false
	}
	// Sending on a closed channel panics, so the channel is never closed while
	// a sender may still run: senders give up on quit instead, and only
	// Receive's consumer observes the end. The spec allows a connection to drop
	// at any time, so Close racing an in-flight POST is normal, not exceptional.
	//
	// 向已关闭通道发送会 panic，故在有发送方可能仍在运行时绝不关闭该通道：
	// 发送方改为在 quit 上放弃，只有 Receive 的消费方观察到结束。规范允许连接
	// 随时中断，故 Close 与在途 POST 竞态是常态而非异常。
	select {
	case t.in <- msg:
		return true
	case <-t.quit:
		return false
	}
}

// done closes when the transport is closed, releasing a blocked deliver.
//
// done 在传输关闭时关闭，用以释放阻塞的 deliver。
func (t *httpTransport) done() <-chan struct{} { return t.quit }

// Close ends the session. The spec lets a client terminate a session with
// DELETE on the same endpoint; a failure here is not an error worth
// surfacing, because the local side is closed either way.
//
// Close 结束会话。规范允许客户端对同一端点发 DELETE 终止会话；此处失败不值得
// 上报，因为本地一侧无论如何都已关闭。
func (t *httpTransport) Close() error {
	var err error
	t.closeOnce.Do(func() {
		t.mu.Lock()
		t.closed = true
		session := t.session
		t.mu.Unlock()
		close(t.quit)
		if session != "" {
			err = t.deleteSession(session)
		}
	})
	return err
}

// deleteSession asks the server to drop the session, which is the only
// protocol-level way to say "this client is done" instead of leaving the
// server to time it out.
//
// deleteSession 请求服务端丢弃该会话，这是「该客户端已完成」的唯一协议层
// 表达，而不是让服务端等超时。
func (t *httpTransport) deleteSession(session string) error {
	req, err := http.NewRequest(http.MethodDelete, t.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set(sessionHeader, session)
	// 405 means the server does not allow client termination; that is legal.
	//
	// 405 表示服务端不允许客户端终止；这是合法的。
	resp, err := t.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4*1024))
	return nil
}

// pump moves messages to the public channel and ends it exactly once, so a
// closed transport is observed by the reader without any sender touching the
// closed channel.
//
// pump 把消息搬到公开通道并恰好结束它一次，使读方观察到传输已关闭，而无需任何
// 发送方触碰已关闭的通道。
func (t *httpTransport) pump() {
	defer close(t.out)
	for {
		select {
		case msg := <-t.in:
			select {
			case t.out <- msg:
			case <-t.quit:
				return
			}
		case <-t.quit:
			return
		}
	}
}
