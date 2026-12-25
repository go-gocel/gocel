package jsonrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
)

// Wire method names. "invoke" is the callable position; "on_event" is the module
// position. A service may implement either or both.
//
// 线上方法名。"invoke" 是工具位置；"on_event" 是模块位置。服务可实现其一或两者。
const (
	methodInvoke  = "invoke"
	methodOnEvent = "on_event"
)

// launchSpec is the "code blob" for this host: how to start the service, and
// which access positions it offers. Methods is optional and defaults to
// ["invoke"] so existing launch specs keep behaving as tool-only extensions.
//
// launchSpec 是本宿主的「代码块」：如何启动服务，以及它提供哪些接入位置。
// Methods 可选，默认 ["invoke"]，使既有启动描述继续表现为仅工具扩展。
type launchSpec struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Methods []string `json:"methods,omitempty"`
}

// rpcRequest is a JSON-RPC 2.0 request.
// rpcRequest 是 JSON-RPC 2.0 请求。
type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// rpcResponse is a JSON-RPC 2.0 response.
// rpcResponse 是 JSON-RPC 2.0 响应。
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// invoker runs a stdio service and multiplexes invoke calls over one line
// stream, correlating responses by id.
//
// invoker 运行一个 stdio 服务，在单条行流上多路复用 invoke 调用，按 id
// 关联响应。
type invoker struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader

	mu      sync.Mutex
	pending map[int64]chan rpcResponse
	closed  bool
}

var idSeq atomic.Int64

// Compiler implements host.CompileFunc: it decodes the launch spec, starts the
// service, and returns the positions the spec declares (callable and/or hooks).
// An unknown declared method is rejected — the launch spec is part of the
// contract, not a hint to be silently ignored.
//
// Compiler 实现 host.CompileFunc：解码启动描述、启动服务，并返回该描述声明的
// 位置（工具与/或模块）。声明了未知方法则拒绝——启动描述是契约的一部分，不是
// 可静默忽略的提示。
func Compiler(ctx context.Context, _ extension.Run, code []byte) (host.Artifact, error) {
	var spec launchSpec
	if err := json.Unmarshal(code, &spec); err != nil {
		return host.Artifact{}, fmt.Errorf("jsonrpc: decode launch spec: %w", err)
	}
	if spec.Command == "" {
		return host.Artifact{}, fmt.Errorf("jsonrpc: command is required")
	}

	// The process lifetime belongs to the invoker (killed explicitly by
	// Close), never to the caller's context. Tying it to ctx would kill a
	// long-lived service the moment the installing tool call (or the run) is
	// canceled — the service must outlive any single call.
	//
	// 进程生命周期属于 invoker（由 Close 显式杀掉），绝不属于调用方的 context。
	// 绑到 ctx 会在安装工具调用（或本次运行）取消的瞬间杀掉长活动服务——服务
	// 必须比任何单次调用活得更久。
	_ = ctx
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Env = os.Environ()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return host.Artifact{}, fmt.Errorf("jsonrpc: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return host.Artifact{}, fmt.Errorf("jsonrpc: stdout pipe: %w", err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return host.Artifact{}, fmt.Errorf("jsonrpc: start %s: %w", spec.Command, err)
	}

	inv := &invoker{
		cmd:     cmd,
		stdin:   stdin,
		reader:  bufio.NewReader(stdout),
		pending: make(map[int64]chan rpcResponse),
	}

	methods := spec.Methods
	if len(methods) == 0 {
		methods = []string{methodInvoke}
	}
	var art host.Artifact
	for _, m := range methods {
		switch m {
		case methodInvoke:
			art.Callables = append(art.Callables, host.CallableSpec{Inv: inv})
		case methodOnEvent:
			art.Interceptors = inv
		default:
			_ = inv.Close()
			return host.Artifact{}, fmt.Errorf("jsonrpc: unknown method %q", m)
		}
	}
	if len(art.Callables) == 0 && art.Interceptors == nil {
		_ = inv.Close()
		return host.Artifact{}, fmt.Errorf("jsonrpc: launch spec declares no access position")
	}

	inv.start()
	return art, nil
}

// call performs one JSON-RPC round trip and returns the raw result.
// call 执行一次 JSON-RPC 往返并返回原始结果。
func (i *invoker) call(ctx context.Context, method string, params any) (raw json.RawMessage, err error) {
	start := time.Now()
	obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "jsonrpc request started",
		slog.Any("method", method))
	defer func() {
		attrs := []slog.Attr{
			slog.Any("method", method),
			slog.Int(obs.KeyResultBytes, len(raw)),
			obs.Duration(start),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelWarn, "jsonrpc request failed", attrs...)
		} else {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "jsonrpc request finished", attrs...)
		}
	}()
	i.mu.Lock()
	if i.closed {
		i.mu.Unlock()
		return nil, fmt.Errorf("jsonrpc: closed")
	}
	id := idSeq.Add(1)
	ch := make(chan rpcResponse, 1)
	i.pending[id] = ch
	i.mu.Unlock()

	req := rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if _, err := i.stdin.Write(append(data, '\n')); err != nil {
		return nil, fmt.Errorf("jsonrpc: write: %w", err)
	}

	select {
	case resp := <-ch:
		if resp.Error != nil {
			return nil, fmt.Errorf("jsonrpc: %s", resp.Error.Message)
		}
		return resp.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Invoke calls the remote "invoke" method and returns its result string.
// Invoke 调用远程 "invoke" 方法并返回其结果字符串。
func (i *invoker) Invoke(ctx context.Context, _ extension.Run, argsJSON string) (string, error) {
	raw, err := i.call(ctx, methodInvoke, map[string]string{"args": argsJSON})
	if err != nil {
		return "", err
	}
	var result struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", fmt.Errorf("jsonrpc: decode result: %w", err)
	}
	return result.Result, nil
}

// OnEvent calls the remote "on_event" method, delivering one lifecycle event.
// A JSON-RPC error (or a top-level "error" in the result) blocks the
// operation; otherwise the returned event's payload is written back.
//
// OnEvent 调用远程 "on_event" 方法，投递一个生命周期事件。JSON-RPC error
// （或结果中顶层 "error"）阻断操作；否则返回事件的载荷被写回。
func (i *invoker) OnEvent(ctx context.Context, _ extension.Run, evt abi.ExtEvent) (abi.ExtEvent, error) {
	raw, err := i.call(ctx, methodOnEvent, map[string]abi.ExtEvent{"event": evt})
	if err != nil {
		return evt, err
	}
	var out struct {
		Type    string         `json:"type"`
		Payload map[string]any `json:"payload"`
		Error   string         `json:"error,omitempty"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return evt, fmt.Errorf("jsonrpc: decode on_event result: %w", err)
	}
	if out.Error != "" {
		return evt, fmt.Errorf("jsonrpc: %s", out.Error)
	}
	return abi.ExtEvent{Type: out.Type, Payload: out.Payload}, nil
}

// start launches the single readLoop that consumes responses from the
// service and routes them to the waiting Invoke callers by id. One loop per
// invoker keeps concurrent Invoke calls from serializing on the stream.
//
// start 启动唯一的 readLoop，消费服务端的响应并按 id 路由给等待中的 Invoke
// 调用方。每个 invoker 一个循环，避免并发 Invoke 调用在流上串行。
func (i *invoker) start() {
	go func() {
		for {
			line, err := i.reader.ReadBytes('\n')
			if err != nil {
				i.mu.Lock()
				i.closed = true
				for _, ch := range i.pending {
					close(ch)
				}
				i.pending = make(map[int64]chan rpcResponse)
				i.mu.Unlock()
				return
			}
			var resp rpcResponse
			if err := json.Unmarshal(line, &resp); err != nil {
				continue
			}
			i.mu.Lock()
			ch, ok := i.pending[resp.ID]
			delete(i.pending, resp.ID)
			i.mu.Unlock()
			if ok {
				ch <- resp
			}
		}
	}()
}

// Close terminates the service process.
// Close 终止服务进程。
func (i *invoker) Close() error {
	i.mu.Lock()
	i.closed = true
	i.mu.Unlock()
	_ = i.stdin.Close()
	if i.cmd.Process != nil {
		_ = i.cmd.Process.Kill()
	}
	return i.cmd.Wait()
}

// compile-time assertions: invoker satisfies both positions and the optional
// close capability.
// 编译期断言：invoker 同时满足两个位置与可选关闭能力。
var (
	_ abi.ExtInvoker       = (*invoker)(nil)
	_ abi.CloseableInvoker = (*invoker)(nil)
	_ abi.ExtHooks         = (*invoker)(nil)
	_ abi.CloseableHooks   = (*invoker)(nil)
)
