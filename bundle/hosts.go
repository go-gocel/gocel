package bundle

import (
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/tools"

	"github.com/go-gocel/gocel/extension/host"
	"github.com/go-gocel/gocel/extension/host/glua"
	"github.com/go-gocel/gocel/extension/host/jsonrpc"
	"github.com/go-gocel/gocel/extension/host/mcp"
	"github.com/go-gocel/gocel/extension/host/skill"
	"github.com/go-gocel/gocel/extension/host/wasm"
)

// Registry returns a host registry holding every bundled host.
//
// Registry 返回持有全部随附宿主的宿主注册表。
func BundledHosts() *host.Registry {
	hosts := host.NewRegistry()
	// provided is the host's physical capability, declared once here (D6/E5).
	// It is what the host mechanism cannot prevent. wasm/lua are true
	// sandboxes (no WASI/OpenLibs) → nothing; a jsonrpc subprocess and an MCP
	// pipe enforce no sandbox, so they provide every effect ("全权") and rely
	// on granted policy to restrict — declaring them less would wrongly reject
	// their own conservative effect defaults (e.g. MCP's exec+network); a
	// skill only reads its directory → read.
	//
	// provided 是宿主的物理能力，在此声明一次（D6/E5）。它是宿主机制无法阻止的效应。
	// wasm/lua 是真沙箱（无 WASI/OpenLibs）→ 无；jsonrpc 子进程与 mcp 管道不设沙箱，
	// 故提供全部效应（“全权”），靠 granted 策略来约束——声明显小于此会误拒它们自身的
	// 保守效应默认（如 MCP 的 exec+network）；skill 只读自己的目录 → read。
	mustRegister(hosts, tools.HostWasm, 0, wasmBlob, wasm.Compiler)
	mustRegister(hosts, tools.HostLua, 0, luaBlob, glua.Compiler)
	mustRegister(hosts, tools.HostJSONRPC, admission.AllEffects(), jsonrpcBlob, jsonrpc.Compiler)
	mustRegister(hosts, tools.HostMCP, admission.AllEffects(), mcpBlob, mcp.Compiler)
	mustRegister(hosts, tools.HostSkill, admission.NewEffectSet(admission.EffectRead), skillBlob, skill.Compiler)
	return hosts
}

// The blob descriptions below are what the model reads when it decides how to
// encode an extension, so each one states the encoding a parser actually
// enforces — not an idealized version of it. They live here, beside the
// compilers they describe, rather than in the evolve tools: the shape is a fact
// only the host knows, and a copy kept elsewhere would drift.
//
// 下列 blob 描述是模型在决定如何编码扩展时读到的内容，故每一条都陈述解析器真正
// 执行的编码，而非其理想化版本。它们在此处、紧挨着所描述的编译器，而非放在 evolve
// 工具里：形状是只有宿主知道的事实，放在别处的副本必然漂移。
const (
	// wasmBlob: a binary module, not JSON. Passing JSON gets a confusing
	// "invalid magic number", so the description names the magic up front.
	//
	// wasmBlob：二进制模块，不是 JSON。传 JSON 会得到费解的 invalid magic
	// number，故描述直接点名 magic。
	wasmBlob = "a WebAssembly binary (.wasm bytes, magic \"\\0asm\"), NOT JSON and NOT base64 of a JSON document; export invoke(args_ptr, args_len, result_ptr, result_cap) -> result_len for the callable position"

	// luaBlob: the script source text itself, so config must be a JSON string
	// (or code_base64), never an object holding the script under a key.
	//
	// luaBlob：脚本源码文本本身，故 config 必须是 JSON 字符串（或 code_base64），
	// 绝不能是「用某个键装着脚本」的对象。
	luaBlob = "the Lua source text itself (Lua 5.1); define a global function invoke(args) returning a string or a table (JSON-encoded) for the callable position, and/or on_event(event) returning the edited event or nil to observe only. Because the blob IS the source, pass it as config: a JSON string, or code_base64 — an object such as {\"script\": \"...\"} is compiled as literal source and fails to parse"

	// jsonrpcBlob: a launch description for a subprocess speaking one method.
	//
	// jsonrpcBlob：一个子进程的启动描述，该进程只实现一个方法。
	jsonrpcBlob = "a JSON launch description {\"command\": \"python\", \"args\": [\"server.py\"]} for a process that reads stdin and writes stdout; implement JSON-RPC method 'invoke' with params {\"args\": \"<json string>\"} returning {\"result\": \"<json string>\"}, and optionally 'on_event'"

	// mcpBlob: a launch description for an MCP server, whose catalog is
	// expanded into one tool per remote tool. Installing starts the process.
	//
	// mcpBlob：MCP 服务的启动描述，其目录被展开为每个远程工具一个工具。安装即启动
	// 进程。
	mcpBlob = "a JSON launch description {\"name\": \"files\", \"command\": \"npx\", \"args\": [\"-y\", \"@mcp/server-filesystem\", \"/data\"], \"env\": {}, \"effects\": [\"exec\", \"network\"]} for a Model Context Protocol server; each tool it advertises becomes its own first-class tool. Installing starts the server process and completes the initialize handshake, so a bad launch spec fails the install"

	// skillBlob: roots to scan, and the layout that makes a directory a skill.
	// The subdirectory + frontmatter rules are what a model gets wrong first,
	// so both are stated, and the resulting tool name is shown.
	//
	// skillBlob：待扫描的根目录，以及使一个目录成为技能所需的布局。子目录 + frontmatter
	// 规则是模型最先弄错的地方，故两者都写明，并给出产出的工具名。
	skillBlob = "a JSON object {\"dirs\": [\"/path/to/skills\"]} listing roots to scan. Each skill is a SUBDIRECTORY of a root containing SKILL.md whose first lines are YAML front matter between '---' fences declaring name and description; a SKILL.md at the root itself is not found. Each skill becomes a tool named ext/<extension name>/<skill name>, so installing name 'notes' with skill 'digest' yields the tool ext/notes/digest"
)

// mustRegister registers a bundled host. Both the tag and the compiler are
// package constants, so a rejection is an internal invariant violation rather
// than caller input.
//
// mustRegister 注册一个随附宿主。标签与编译器都是包级常量，故被拒绝意味着内部
// 不变量被破坏，而非调用方输入。
func mustRegister(hosts *host.Registry, h tools.Host, provided admission.EffectSet, blob string, fn host.CompileFunc) {
	if err := hosts.Register(host.HostSpec{Tag: h, Provided: provided, Blob: blob}, fn); err != nil {
		panic(fmt.Sprintf("bundled: register %q: %v", h, err))
	}
}
