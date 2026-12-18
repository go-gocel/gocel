package agent

import (
	"context"
	"encoding/json"

	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/internal/extension/host"
	"github.com/go-gocel/gocel/internal/extension/host/glua"
	"github.com/go-gocel/gocel/internal/extension/host/jsonrpc"
	"github.com/go-gocel/gocel/internal/extension/host/mcp"
	"github.com/go-gocel/gocel/internal/extension/host/skill"
	"github.com/go-gocel/gocel/internal/extension/host/wasm"
	"github.com/go-gocel/gocel/internal/extension/lifecycle"
)

// ── Host extensions ───────────────────────────────────────────────────────
//
// An extension need not be written in Go. These factories compile a host
// artifact — an MCP server, a skills directory, a WASM module, a Lua script,
// a JSON-RPC service — into the same extension.Extension the Go ones are, so
// it goes through WithExtension like anything else. Each takes the host's
// launch description as JSON (WASM takes the module bytes, Lua the source).
//
// 扩展不必用 Go 写。这些工厂把宿主产物——MCP 服务器、技能目录、WASM 模块、Lua 脚本、
// JSON-RPC 服务——编译成与 Go 扩展相同的 extension.Extension，经同一个 WithExtension
// 安装。各工厂接收该宿主的启动描述（JSON）；WASM 接收模块字节，Lua 接收源码。
//
// The compile step probes the artifact with an empty call to learn whether
// it exposes tools, hooks, or both; a server that cannot be started is
// rejected here, at assembly, rather than on the first call.
//
// 编译步骤以一次空调用探测产物，确认它暴露的是工具、钩子还是两者；启动不了的
// 服务器在装配时即被拒绝，而非留到首次调用。

// MCPSpec launches an MCP server. Transport is derived from which of
// Command / URL is set unless given explicitly. The four switches opt the
// server into the corresponding server-initiated protocol feature; a server
// that asks for a feature the spec did not enable is refused.
//
// MCPSpec 启动一个 MCP 服务器。除非显式给出，Transport 由 Command / URL 中设了
// 的那一个推导。四个开关分别允许服务器发起对应的协议特性；服务器请求未启用的
// 特性时被拒绝。
type MCPSpec struct {
	Name        string            `json:"name,omitempty"`
	Transport   string            `json:"transport,omitempty"`
	Command     string            `json:"command,omitempty"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	URL         string            `json:"url,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Effects     []string          `json:"effects,omitempty"`
	Events      bool              `json:"events,omitempty"`
	Roots       bool              `json:"roots,omitempty"`
	Sampling    bool              `json:"sampling,omitempty"`
	Elicitation bool              `json:"elicitation,omitempty"`
}

// MCP compiles an MCP server into an extension: its tools/list becomes the
// callable set, its server-initiated requests are answered through the run.
//
// MCP 把 MCP 服务器编译成扩展：其 tools/list 成为可调用集，其服务器主动请求经
// 运行应答。
func MCP(ctx context.Context, spec MCPSpec) (extension.Extension, error) {
	return compileHost(ctx, "mcp", spec, mcp.Compiler)
}

// SkillsSpec names the directories to scan for SKILL.md files.
//
// SkillsSpec 命名要扫描 SKILL.md 的目录。
type SkillsSpec struct {
	Dirs []string `json:"dirs"`
}

// Skills compiles a skills directory: every SKILL.md becomes one callable
// that returns the skill's instructions; bundled files are read lazily.
//
// Skills 编译技能目录：每个 SKILL.md 成为一个返回该技能说明的可调用；附带文件按需
// 读取。
func Skills(ctx context.Context, spec SkillsSpec) (extension.Extension, error) {
	return compileHost(ctx, "skills", spec, skill.Compiler)
}

// JSONRPCSpec launches a line-delimited JSON-RPC 2.0 service over stdio and
// exposes its methods as callables.
//
// JSONRPCSpec 经 stdio 启动一个按行分隔的 JSON-RPC 2.0 服务，把它的方法暴露为
// 可调用。
type JSONRPCSpec struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Methods []string `json:"methods,omitempty"`
}

// JSONRPC compiles a JSON-RPC service into an extension.
//
// JSONRPC 把 JSON-RPC 服务编译成扩展。
func JSONRPC(ctx context.Context, spec JSONRPCSpec) (extension.Extension, error) {
	return compileHost(ctx, "jsonrpc", spec, jsonrpc.Compiler)
}

// WASM compiles a WebAssembly module (the guest ABI) into an extension.
//
// WASM 把 WebAssembly 模块（客体 ABI）编译成扩展。
func WASM(ctx context.Context, module []byte) (extension.Extension, error) {
	art, err := wasm.Compiler(ctx, nil, module)
	if err != nil {
		return nil, err
	}
	return lifecycle.CompileExtension(ctx, "wasm", art, inProcessHost())
}

// Lua compiles a glua script into an extension.
//
// Lua 把 glua 脚本编译成扩展。
func Lua(ctx context.Context, source []byte) (extension.Extension, error) {
	art, err := glua.Compiler(ctx, nil, source)
	if err != nil {
		return nil, err
	}
	return lifecycle.CompileExtension(ctx, "lua", art, inProcessHost())
}

// compileHost runs one host compiler over the JSON spec and folds the result
// into an extension. A nil extension.Run is fine at compile time: hosts
// resolve the run only when a call is made.
//
// compileHost 以一个宿主编译器处理 JSON 描述，并把结果折成扩展。编译时 extension.Run
// 为 nil 是允许的：宿主只在真正调用时才解析运行。
func compileHost(ctx context.Context, name string, spec any, compile host.CompileFunc) (extension.Extension, error) {
	code, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	art, err := compile(ctx, nil, code)
	if err != nil {
		return nil, err
	}
	fallback := abi.ExtCallable{}
	if name == "jsonrpc" {
		fallback = inProcessHost()
	}
	return lifecycle.CompileExtension(ctx, name, art, fallback)
}

// inProcessHost is the fallback for hosts that run arbitrary code on this
// machine (Lua, WASM in-process; JSON-RPC as a child process) and so can
// physically produce any effect. Their artifacts do not declare what they
// provide, and an undeclared host is fail-closed to nothing; this fallback
// says the host provides every effect and leaves the decision to the
// caller's policy, which is the right place for it. MCP servers and skills
// declare their own effects and do not use it.
//
// inProcessHost 是在本机运行任意代码的宿主（Lua、WASM 在进程内；JSON-RPC 为子进程）
// 的回退：它们物理上能产生任何作用。这些产物的描述不声明自己提供什么，而未声明的
// 宿主按 fail-closed 为空；此回退声明宿主提供全部作用，把裁决交给调用方的策略——
// 那才是它该在的地方。MCP 服务器与技能自行声明作用，不使用它。
func inProcessHost() abi.ExtCallable {
	return abi.ExtCallable{Provided: admission.AllEffects()}
}
