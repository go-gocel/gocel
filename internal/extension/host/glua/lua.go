package glua

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"strconv"
	"sync"
	"time"

	glua "github.com/yuin/gopher-lua"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
)

// Global function names that expose the two access positions.
// 暴露两个接入位置的全局函数名。
const (
	invokeFn  = "invoke"
	onEventFn = "on_event"
)

// instance owns one Lua state machine shared by the callable and hooks views.
// Access is serialized because gopher-lua's LState is not concurrency-safe.
//
// instance 拥有工具与模块视图共享的一个 Lua 状态机。因 gopher-lua 的 LState
// 非并发安全，访问被串行化。
type instance struct {
	mu sync.Mutex
	L  *glua.LState

	closeOnce sync.Once
	closeErr  error
}

func (in *instance) close() error {
	in.closeOnce.Do(func() {
		in.mu.Lock()
		defer in.mu.Unlock()
		if in.L != nil {
			in.L.Close()
		}
	})
	return in.closeErr
}

// globalFunc returns the global function with the given name, if it is a
// function.
//
// globalFunc 返回指定名字的全局函数（若其确为函数）。
func (in *instance) globalFunc(name string) (*glua.LFunction, bool) {
	fn, ok := in.L.GetGlobal(name).(*glua.LFunction)
	return fn, ok
}

// Invoker is the callable position over a Lua state machine.
// Invoker 是基于 Lua 状态机的工具位置。
type Invoker struct{ in *instance }

// Close releases the Lua state machine.
// Close 释放 Lua 状态机。
func (i *Invoker) Close() error { return i.in.close() }

// Invoke runs the script's `invoke` with the decoded JSON arguments and
// returns its result as a string (a non-string result is JSON-encoded).
//
// Invoke 用解码后的 JSON 参数运行脚本的 `invoke`，并把结果作为字符串返回
// （非字符串结果会被 JSON 编码）。
func (i *Invoker) Invoke(ctx context.Context, _ extension.Run, argsJSON string) (out string, err error) {
	start := time.Now()
	obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "lua invoke started",
		slog.Int("args_bytes", len(argsJSON)))
	defer func() {
		attrs := []slog.Attr{
			slog.Int("args_bytes", len(argsJSON)),
			slog.Int(obs.KeyResultBytes, len(out)),
			obs.Duration(start),
		}
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelWarn, "lua invoke failed", attrs...)
		} else {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelDebug, "lua invoke finished", attrs...)
		}
	}()
	in := i.in
	in.mu.Lock()
	defer in.mu.Unlock()
	in.L.SetContext(ctx)

	fn, ok := in.globalFunc(invokeFn)
	if !ok {
		return "", fmt.Errorf("lua: script does not define %q", invokeFn)
	}
	arg, err := in.decodeJSON(argsJSON)
	if err != nil {
		return "", fmt.Errorf("lua: decode args: %w", err)
	}
	if err := in.L.CallByParam(glua.P{Fn: fn, NRet: 1, Protect: true}, arg); err != nil {
		return "", fmt.Errorf("lua: invoke: %w", err)
	}
	ret := in.L.Get(-1)
	in.L.Pop(1)
	return resultString(ret)
}

// Hooks is the interceptor position over a Lua state machine.
// Hooks 是基于 Lua 状态机的模块位置。
type Hooks struct{ in *instance }

// Close releases the Lua state machine.
// Close 释放 Lua 状态机。
func (m *Hooks) Close() error { return m.in.close() }

// OnEvent runs the script's `on_event` with the event decoded into a Lua
// table. Returning nil observes without rewriting; returning an edited table
// writes back (see the write-back table in package abi); raising a Lua error
// blocks the operation.
//
// OnEvent 用解码为 Lua 表的事件运行脚本的 `on_event`。返回 nil 表示只观测不
// 改写；返回已编辑的表则写回（写回表见 abi 包）；抛出 Lua error 则阻断操作。
func (m *Hooks) OnEvent(ctx context.Context, _ extension.Run, evt abi.ExtEvent) (abi.ExtEvent, error) {
	in := m.in
	in.mu.Lock()
	defer in.mu.Unlock()
	in.L.SetContext(ctx)

	fn, ok := in.globalFunc(onEventFn)
	if !ok {
		return evt, fmt.Errorf("lua: script does not define %q", onEventFn)
	}
	encoded, err := json.Marshal(evt)
	if err != nil {
		return evt, fmt.Errorf("lua: encode event: %w", err)
	}
	arg, err := in.decodeJSON(string(encoded))
	if err != nil {
		return evt, fmt.Errorf("lua: decode event: %w", err)
	}
	if err := in.L.CallByParam(glua.P{Fn: fn, NRet: 1, Protect: true}, arg); err != nil {
		return evt, fmt.Errorf("lua: on_event: %w", err) // block
	}
	ret := in.L.Get(-1)
	in.L.Pop(1)
	if ret == glua.LNil {
		return evt, nil // observation only
	}
	raw, err := in.encodeJSON(ret)
	if err != nil {
		return evt, fmt.Errorf("lua: encode on_event result: %w", err)
	}
	var out abi.ExtEvent
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return evt, fmt.Errorf("lua: decode on_event result: %w", err)
	}
	return out, nil
}

// CompileArtifact instantiates a Lua script and returns the positions it
// exposes: the callable position when `invoke` is defined, the interceptor position
// when `on_event` is defined, or both. It fails when neither is defined.
//
// CompileArtifact 实例化一个 Lua 脚本并返回它暴露的位置：定义 `invoke` 时为
// 工具位置，定义 `on_event` 时为模块位置，两者皆可。都未定义时失败。
func CompileArtifact(ctx context.Context, src []byte) (host.Artifact, error) {
	in, err := instantiate(src)
	if err != nil {
		return host.Artifact{}, err
	}
	var art host.Artifact
	if _, ok := in.globalFunc(invokeFn); ok {
		art.Callables = append(art.Callables, host.CallableSpec{Inv: &Invoker{in: in}})
	}
	if _, ok := in.globalFunc(onEventFn); ok {
		art.Interceptors = &Hooks{in: in}
	}
	if len(art.Callables) == 0 && art.Interceptors == nil {
		in.close()
		return host.Artifact{}, fmt.Errorf("lua: script defines neither %q nor %q", invokeFn, onEventFn)
	}
	return art, nil
}

// Compiler adapts CompileArtifact to the host.CompileFunc signature, so Lua
// can be registered in a host.Registry under extension.Host("lua") — the
// single plug-in point hosts consult to install a compiled extension.
//
// Compiler 把 CompileArtifact 适配为 host.CompileFunc 签名，使 Lua 能以
// extension.Host("lua") 注册进 host.Registry——宿主安装编译扩展的唯一接入点。
func Compiler(ctx context.Context, _ extension.Run, code []byte) (host.Artifact, error) {
	return CompileArtifact(ctx, code)
}

// instantiate creates a fresh Lua state machine, installs the json helper,
// and runs the script.
//
// instantiate 创建全新的 Lua 状态机、安装 json 辅助、运行脚本。
func instantiate(src []byte) (*instance, error) {
	L := glua.NewState()
	in := &instance{L: L}
	installJSON(L)
	if err := L.DoString(string(src)); err != nil {
		in.close()
		return nil, fmt.Errorf("lua: load script: %w", err)
	}
	return in, nil
}

// resultString renders a tool result as a string: strings pass through, nil
// is empty, anything else is JSON-encoded.
//
// resultString 把工具结果渲染为字符串：字符串原样、nil 为空、其余 JSON 编码。
func resultString(v glua.LValue) (string, error) {
	if v == glua.LNil {
		return "", nil
	}
	if s, ok := v.(glua.LString); ok {
		return string(s), nil
	}
	g, err := luaToGo(v)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(g)
	if err != nil {
		return "", fmt.Errorf("lua: encode result: %w", err)
	}
	return string(b), nil
}

// ── JSON ⇄ Lua ───────────────────────────────────────────────────────────
//
// A minimal, dependency-free bridge: Lua tables map to JSON objects, tables
// with consecutive 1..n integer keys map to arrays. An empty table maps to an
// empty object (the safer default for ExtEvent payloads).
//
// ── JSON ⇄ Lua ────────────────────────────────────────────────────────────
//
// 极简、无额外依赖的桥接：Lua 表映射为 JSON 对象，键为连续 1..n 整数的表映射为
// 数组。空表映射为空对象（对 ExtEvent 载荷更安全的默认）。

func installJSON(L *glua.LState) {
	tbl := L.NewTable()
	L.SetField(tbl, "decode", L.NewFunction(func(L *glua.LState) int {
		var v any
		if err := json.Unmarshal([]byte(L.CheckString(1)), &v); err != nil {
			L.RaiseError("json.decode: %v", err)
			return 0
		}
		L.Push(goToLua(L, v))
		return 1
	}))
	L.SetField(tbl, "encode", L.NewFunction(func(L *glua.LState) int {
		g, err := luaToGo(L.Get(1))
		if err != nil {
			L.RaiseError("json.encode: %v", err)
			return 0
		}
		b, err := json.Marshal(g)
		if err != nil {
			L.RaiseError("json.encode: %v", err)
			return 0
		}
		L.Push(glua.LString(b))
		return 1
	}))
	L.SetGlobal("json", tbl)
}

func (in *instance) decodeJSON(s string) (glua.LValue, error) {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, err
	}
	return goToLua(in.L, v), nil
}

func (in *instance) encodeJSON(v glua.LValue) (string, error) {
	g, err := luaToGo(v)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(g)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func goToLua(L *glua.LState, v any) glua.LValue {
	switch x := v.(type) {
	case nil:
		return glua.LNil
	case bool:
		return glua.LBool(x)
	case float64:
		return glua.LNumber(x)
	case string:
		return glua.LString(x)
	case []any:
		t := L.CreateTable(len(x), 0)
		for i, e := range x {
			t.RawSetInt(i+1, goToLua(L, e))
		}
		return t
	case map[string]any:
		t := L.CreateTable(0, len(x))
		for k, e := range x {
			t.RawSetString(k, goToLua(L, e))
		}
		return t
	default:
		return glua.LNil
	}
}

func luaToGo(v glua.LValue) (any, error) {
	switch x := v.(type) {
	case *glua.LNilType:
		return nil, nil
	case glua.LBool:
		return bool(x), nil
	case glua.LNumber:
		return float64(x), nil
	case glua.LString:
		return string(x), nil
	case *glua.LTable:
		return tableToGo(x)
	default:
		return nil, fmt.Errorf("lua: cannot JSON-encode value of type %s", v.Type())
	}
}

func tableToGo(t *glua.LTable) (any, error) {
	isArray, n, keys := 0, 0, 0
	t.ForEach(func(k, _ glua.LValue) {
		keys++
		if isArray < 0 {
			return
		}
		kn, ok := k.(glua.LNumber)
		if !ok {
			isArray = -1
			return
		}
		i := int(kn)
		if float64(i) != float64(kn) || i < 1 {
			isArray = -1
			return
		}
		if i > n {
			n = i
		}
		isArray = 1
	})
	// Empty table → empty object (safer default for event payloads).
	if keys == 0 {
		return map[string]any{}, nil
	}
	if isArray == 1 && n == keys {
		out := make([]any, n)
		for i := 1; i <= n; i++ {
			g, err := luaToGo(t.RawGetInt(i))
			if err != nil {
				return nil, err
			}
			out[i-1] = g
		}
		return out, nil
	}
	out := make(map[string]any, keys)
	var err error
	t.ForEach(func(k, v glua.LValue) {
		if err != nil {
			return
		}
		var key string
		switch kk := k.(type) {
		case glua.LString:
			key = string(kk)
		case glua.LNumber:
			key = strconv.FormatFloat(float64(kk), 'g', -1, 64)
		default:
			err = fmt.Errorf("lua: table key of type %s cannot be JSON-encoded", k.Type())
			return
		}
		g, e := luaToGo(v)
		if e != nil {
			err = e
			return
		}
		out[key] = g
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// compile-time assertions: the views satisfy their contracts.
// 编译期断言：两个视图满足各自契约。
var (
	_ abi.ExtInvoker       = (*Invoker)(nil)
	_ abi.CloseableInvoker = (*Invoker)(nil)
	_ abi.ExtHooks         = (*Hooks)(nil)
	_ abi.CloseableHooks   = (*Hooks)(nil)
)
