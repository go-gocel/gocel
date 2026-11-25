package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// transport carries JSON-RPC messages to and from an MCP server. It is a
// message channel, not a byte stream: the Streamable HTTP transport answers
// each client message with its own HTTP response, so a single full-duplex
// ReadWriteCloser cannot model it without dropping the messages the server
// interleaves on that response.
//
// Implementations guarantee:
//   - Send delivers one whole message; concurrent calls are not allowed
//     (rpcClient has exactly one writer).
//   - Receive yields every message the server sends, in arrival order, and
//     closes the channel exactly once when the connection ends.
//   - Close releases the connection and is idempotent.
//
// transport 在 MCP 服务端之间搬运 JSON-RPC 消息。它是消息通道，而非字节流：
// Streamable HTTP 用各自的 HTTP 响应应答每条客户端消息，故单一全双工
// ReadWriteCloser 无法建模它，除非丢弃服务端在该响应上穿插的消息。
//
// 实现保证：
//   - Send 投递一整条消息；不允许并发调用（rpcClient 恰好只有一个写方）。
//   - Receive 按到达顺序产出服务端发来的每条消息，并在连接结束时恰好关闭一次通道。
//   - Close 释放连接，且幂等。
//
// The two transports this package implements. They are named once here and
// referenced everywhere else, so a typo cannot silently mean "stdio".
//
// 本包实现的两条传输。名字只在此处定义、他处引用，故拼写错误不会静默变成
// 「stdio」。
const (
	transportStdio = "stdio"
	transportHTTP  = "http"
)

type transport interface {
	Send(ctx context.Context, msg []byte) error
	Receive() <-chan inbound
	Close() error
}

// stdioTransport adapts a child process's stdio pair, where the lines the
// server writes are the messages it sends.
//
// stdioTransport 适配子进程的 stdio 对：服务端写出的行即它发送的消息。
type stdioTransport struct {
	rw io.ReadWriteCloser
	in chan inbound

	closeOnce sync.Once
}

// newStdioTransport starts reading rw immediately; rpcClient reads from the
// returned channel so nothing depends on goroutine start order.
//
// newStdioTransport 立即开始读 rw；rpcClient 从返回的通道读取，故不依赖协程
// 启动顺序。
func newStdioTransport(rw io.ReadWriteCloser) *stdioTransport {
	t := &stdioTransport{rw: rw, in: make(chan inbound)}
	go t.readLoop()
	return t
}

// Send writes one message as one line, which is what the stdio framing
// requires.
//
// Send 把一条消息写成一行，这正是 stdio 分帧所要求的。
func (t *stdioTransport) Send(_ context.Context, msg []byte) error {
	if _, err := t.rw.Write(msg); err != nil {
		return err
	}
	return nil
}

// Receive exposes the message channel.
// Receive 暴露消息通道。
func (t *stdioTransport) Receive() <-chan inbound { return t.in }

// readLoop decodes lines into messages and closes the channel when the stream
// ends, so rpcClient's read loop terminates exactly as it did on a scanner
// EOF.
//
// readLoop 把行解码为消息，并在流结束时关闭通道，使 rpcClient 的读循环像
// 之前在 scanner EOF 时那样终止。
func (t *stdioTransport) readLoop() {
	defer close(t.in)
	sc := bufio.NewScanner(t.rw)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		msg, ok := decodeInbound(sc.Bytes())
		if !ok {
			continue
		}
		t.in <- msg
	}
}

// Close releases the underlying stream.
// Close 释放底层流。
func (t *stdioTransport) Close() error {
	var err error
	t.closeOnce.Do(func() { err = t.rw.Close() })
	return err
}

// errForeignMessage reports a line that is not a JSON-RPC 2.0 message. stdio
// servers sometimes print to stdout, so such a line is skipped rather than
// treated as a protocol violation.
//
// errForeignMessage 表示该行不是 JSON-RPC 2.0 消息。stdio 服务端有时会向 stdout
// 打印内容，故这种行被跳过，而非当作协议违规。
var errForeignMessage = errors.New("mcp: not a JSON-RPC 2.0 message")

// decodeInbound parses one JSON-RPC message, reporting ok=false for anything
// that is not one. Both transports share this so framing differences cannot
// produce different routing decisions.
//
// decodeInbound 解析一条 JSON-RPC 消息，非该类型时 ok=false。两种传输共用它，
// 使分帧差异不会产生不同的路由决策。
func decodeInbound(line []byte) (msg inbound, ok bool) {
	if len(line) == 0 {
		return inbound{}, false
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		return inbound{}, false
	}
	if msg.JSONRPC != "2.0" {
		return inbound{}, false
	}
	if msg.Method == "" && !msg.present() {
		return inbound{}, false
	}
	return msg, true
}

// newRPCClient over a message transport.
//
// newRPCClient 基于消息传输构造。
func newRPCClientTransport(t transport) *rpcClient {
	c := &rpcClient{t: t, pending: map[int64]chan rpcResponse{}, done: make(chan struct{}), progress: map[string]progressHandler{}}
	c.outCond = sync.NewCond(&c.outMu)
	go c.writeLoop()
	go c.readMessages()
	return c
}

// transportError wraps a transport failure with the operation that failed.
//
// transportError 把传输失败包装上出错的操作。
func transportError(op string, err error) error {
	return fmt.Errorf("mcp: %s: %w", op, err)
}
