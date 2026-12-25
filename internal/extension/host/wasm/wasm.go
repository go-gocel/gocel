package wasm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"sync"
	"time"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// ABI-mandated exported function names.
// ABI 约定的导出函数名。
const (
	invokeFn  = "invoke"
	onEventFn = "on_event"
)

// resultCap is the default result buffer capacity in bytes.
// resultCap 是默认结果缓冲容量（字节）。
const resultCap = 4096

// instance owns one instantiated wasm module and its contract. Both the tool
// and module views share it, so a module that exposes both positions
// instantiates once and closes once (idempotent via closeOnce).
//
// instance 拥有一个已实例化的 wasm 模块及其运行时。工具与模块两个视图共享
// 它，因此同时暴露两种位置的模块只实例化一次、关闭一次（经 closeOnce 幂等）。
type instance struct {
	rt  wazero.Runtime
	mod api.Module

	closeOnce sync.Once
	closeErr  error
}

func (in *instance) close() error {
	in.closeOnce.Do(func() {
		if in.rt != nil {
			in.closeErr = in.rt.Close(context.Background())
		}
	})
	return in.closeErr
}

// call runs an exported function under the double-buffer ABI shared by
// invoke and on_event.
//
// call 按 invoke 与 on_event 共享的双缓冲 ABI 运行一个导出函数。
func (in *instance) call(ctx context.Context, fnName, argJSON string) (out string, err error) {
	start := time.Now()
	obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "wasm call started",
		slog.Any("function", fnName),
		slog.Int("args_bytes", len(argJSON)))
	defer func() {
		attrs := []slog.Attr{
			slog.Any("function", fnName),
			slog.Int("args_bytes", len(argJSON)),
			slog.Int(obs.KeyResultBytes, len(out)),
			obs.Duration(start),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelWarn, "wasm call failed", attrs...)
		} else {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "wasm call finished", attrs...)
		}
	}()
	fn := in.mod.ExportedFunction(fnName)
	if fn == nil {
		return "", fmt.Errorf("wasm: %q not exported", fnName)
	}
	mem := in.mod.Memory()
	if mem == nil {
		return "", fmt.Errorf("wasm: module has no exported memory")
	}

	args := []byte(argJSON)
	argsPtr := uint32(0)
	resultPtr := uint32(len(args))

	// Write args at offset 0, reserve the result buffer right after.
	if !mem.Write(argsPtr, args) {
		return "", fmt.Errorf("wasm: write args out of range")
	}

	results, err := fn.Call(ctx, uint64(argsPtr), uint64(len(args)), uint64(resultPtr), uint64(resultCap))
	if err != nil {
		return "", fmt.Errorf("wasm: %s: %w", fnName, err)
	}
	if len(results) == 0 {
		return "", fmt.Errorf("wasm: %s returned no result length", fnName)
	}
	resultLen := uint32(results[0])
	if resultLen > resultCap {
		return "", fmt.Errorf("wasm: result length %d exceeds capacity %d", resultLen, resultCap)
	}
	raw, ok := mem.Read(resultPtr, resultLen)
	if !ok {
		return "", fmt.Errorf("wasm: read result out of range")
	}
	return string(raw), nil
}

// Invoker implements abi.ExtInvoker over a single instantiated wasm module.
//
// Invoker 在单个已实例化的 wasm 模块之上实现 abi.ExtInvoker。
type Invoker struct{ in *instance }

// Close releases the underlying wazero runtime and module.
// Close 释放底层的 wazero runtime 与 module。
func (i *Invoker) Close() error { return i.in.close() }

// Invoke runs the module's invoke function under the double-buffer ABI.
// Invoke 按双缓冲 ABI 运行模块的 invoke 函数。
func (i *Invoker) Invoke(ctx context.Context, _ extension.Run, argsJSON string) (string, error) {
	return i.in.call(ctx, invokeFn, argsJSON)
}

// Hooks implements abi.ExtHooks over a single instantiated wasm module. It
// is the interceptor position: the module observes lifecycle events and may block
// one by returning a {"error": "..."} object from its on_event export.
//
// Hooks 在单个已实例化的 wasm 模块之上实现 abi.ExtHooks。它是模块位置：
// 模块观察生命周期事件，并可通过其 on_event 导出返回 {"error": "..."} 对象
// 来阻断某个事件。
type Hooks struct{ in *instance }

// Close releases the underlying wazero runtime and module.
// Close 释放底层的 wazero runtime 与 module。
func (m *Hooks) Close() error { return m.in.close() }

// OnEvent delivers one lifecycle event to the module's on_event export and
// returns whatever event it echoes back. A non-empty top-level "error" in the
// result blocks the operation; otherwise the returned event's payload is
// written back (see the write-back table in package abi).
//
// OnEvent 把一个生命周期事件投递给模块的 on_event 导出，并返回它回显的事件。
// 结果中顶层非空的 "error" 阻断操作；否则返回事件的载荷被写回（写回表见 abi 包）。
func (m *Hooks) OnEvent(ctx context.Context, _ extension.Run, evt abi.ExtEvent) (abi.ExtEvent, error) {
	data, err := json.Marshal(evt)
	if err != nil {
		return evt, fmt.Errorf("wasm: encode event: %w", err)
	}
	out, err := m.in.call(ctx, onEventFn, string(data))
	if err != nil {
		return evt, err
	}
	var resp struct {
		Type    string         `json:"type"`
		Payload map[string]any `json:"payload"`
		Error   string         `json:"error,omitempty"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return evt, fmt.Errorf("wasm: decode on_event result: %w", err)
	}
	if resp.Error != "" {
		return evt, errors.New(resp.Error)
	}
	return abi.ExtEvent{Type: resp.Type, Payload: resp.Payload}, nil
}

// instantiate creates a wazero runtime and instantiates the module.
// instantiate 创建 wazero 运行时并实例化模块。
func instantiate(ctx context.Context, wasmBytes []byte) (*instance, error) {
	rt := wazero.NewRuntime(ctx)
	mod, err := rt.Instantiate(ctx, wasmBytes)
	if err != nil {
		rt.Close(ctx)
		return nil, fmt.Errorf("wasm: instantiate: %w", err)
	}
	return &instance{rt: rt, mod: mod}, nil
}

// Compile instantiates a wasm module and returns an ExtInvoker bound to it.
// It is the tool-only entry point: it fails if the binary is not valid wasm
// or does not export "invoke".
//
// Compile 实例化 wasm 模块并返回绑定到它的 ExtInvoker。它是仅工具入口：
// 二进制非合法 wasm 或未导出 "invoke" 时失败。
func Compile(ctx context.Context, wasmBytes []byte) (*Invoker, error) {
	in, err := instantiate(ctx, wasmBytes)
	if err != nil {
		return nil, err
	}
	if in.mod.ExportedFunction(invokeFn) == nil {
		in.close()
		return nil, fmt.Errorf("wasm: module does not export %q", invokeFn)
	}
	return &Invoker{in: in}, nil
}

// CompileArtifact instantiates a wasm module and returns the positions it
// exposes: the callable position when "invoke" is exported, the interceptor position
// when "on_event" is exported, or both. It fails when neither is exported.
//
// CompileArtifact 实例化 wasm 模块并返回它暴露的位置：导出 "invoke" 时为工具
// 位置，导出 "on_event" 时为模块位置，两者皆可。两者都未导出时失败。
func CompileArtifact(ctx context.Context, wasmBytes []byte) (host.Artifact, error) {
	in, err := instantiate(ctx, wasmBytes)
	if err != nil {
		return host.Artifact{}, err
	}
	var art host.Artifact
	if in.mod.ExportedFunction(invokeFn) != nil {
		art.Callables = append(art.Callables, host.CallableSpec{Inv: &Invoker{in: in}})
	}
	if in.mod.ExportedFunction(onEventFn) != nil {
		art.Interceptors = &Hooks{in: in}
	}
	if len(art.Callables) == 0 && art.Interceptors == nil {
		in.close()
		return host.Artifact{}, fmt.Errorf("wasm: module exports neither %q nor %q", invokeFn, onEventFn)
	}
	return art, nil
}

// compile-time assertions: the views satisfy their contracts.
// 编译期断言：两个视图满足各自契约。
var (
	_ abi.ExtInvoker       = (*Invoker)(nil)
	_ abi.CloseableInvoker = (*Invoker)(nil)
	_ abi.ExtHooks         = (*Hooks)(nil)
	_ abi.CloseableHooks   = (*Hooks)(nil)
)

// Compiler adapts CompileArtifact to the host.CompileFunc signature, so wasm
// can be registered in a host.Registry under extension.Host("wasm") — the
// single plug-in point hosts consult to install a compiled extension.
//
// Compiler 把 CompileArtifact 适配为 host.CompileFunc 签名，使 wasm 能以
// extension.Host("wasm") 注册进 host.Registry——宿主安装编译扩展的唯一接入点。
func Compiler(ctx context.Context, _ extension.Run, code []byte) (host.Artifact, error) {
	return CompileArtifact(ctx, code)
}
