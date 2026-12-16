package evolve

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	admission "github.com/go-gocel/gocel/admission"
	extcontract "github.com/go-gocel/gocel/extension/contract"
	tools "github.com/go-gocel/gocel/tools"
	"strings"

	"github.com/go-gocel/gocel/extension/abi"
	"github.com/go-gocel/gocel/extension/host"
	"github.com/go-gocel/gocel/extension/lifecycle"
	"github.com/go-gocel/gocel/tools/callable"
	"github.com/go-gocel/gocel/tools/utils"
)

// The names this package owns: the extension itself and the three tools it
// exposes. They are exported because a host application that wraps these tools
// (to add an audit trail, say) must refer to them by the same names — and a
// second hand-written copy of a name is a copy that drifts. ToolNames is the
// single ordered source for the tool set.
//
// 本包拥有的名字：扩展自身与它暴露的三个工具。它们被导出，是因为包装这些工具的
// 宿主应用（例如要加审计轨迹）必须用同一批名字引用它们——而手写的第二份名字拷贝
// 必然漂移。ToolNames 是工具集唯一的有序来源。
const (
	// ExtensionName is the extension's registry name.
	// ExtensionName 是扩展的注册表名。
	ExtensionName = "evolve"
	// ToolInstall installs a host blob as an extension.
	// ToolInstall 把一个宿主 blob 安装为扩展。
	ToolInstall = "install_extension"
	// ToolRemove removes an installed extension by name.
	// ToolRemove 按名移除已装扩展。
	ToolRemove = "remove_extension"
	// ToolList lists the extensions installed in the session.
	// ToolList 列出会话中已装的扩展。
	ToolList = "list_extensions"
)

// ToolNames returns this package's tool names in canonical order.
//
// ToolNames 按规范顺序返回本包的工具名。
func ToolNames() []string {
	return []string{ToolInstall, ToolRemove, ToolList}
}

// New returns the self-evolution extension over the given host registry.
// The set it acts on arrives at install time through Attach — the extension
// learns its home when it is installed, not when it is assembled, so
// WithExtension stays the single assembly path. The three tools it exposes
// are ordinary callables: an agent installs, removes and lists extensions
// through the same mechanism it uses to read a file or run a command.
//
// New 在给定宿主注册表之上返回自进化扩展。它操作的集合在安装时经 Attach 到
// 达——扩展在安装时而非装配时认识它的家，故 WithExtension 保持唯一装配路径。
// 它暴露的三个工具都是普通可调用：agent 通过与读文件、跑命令同一套机制来
// 安装、移除与列举扩展。
func New(hosts *host.Registry) (extcontract.Extension, error) {
	if hosts == nil {
		return nil, fmt.Errorf("evolve: nil host registry")
	}
	p := &provider{hosts: hosts}
	return extcontract.NewExtension(ExtensionName, []tools.Callable{
		callable.MustNew(ToolInstall, p.install,
			callable.WithDescription(installDescription(hosts)),
			callable.WithEffects(admission.EffectEvolve),
			callable.WithSource(tools.HostGo),
		),
		callable.MustNew(ToolRemove, p.remove,
			callable.WithDescription("Remove a previously installed extension by name, as given to install (the bare name, not the qualified tool key). Only installed extensions can be removed — built-in tools are never affected."),
			callable.WithEffects(admission.EffectEvolve),
			callable.WithSource(tools.HostGo),
		),
		callable.MustNew(ToolList, p.list,
			callable.WithDescription("List the extensions currently installed in this session. This covers every extension in the session's set, including the ones shipped in the binary (read, write, edit, find, grep, terminal — kind \"native\") and the ones compiled from a host blob (wasm, lua, mcp, jsonrpc, skill — kind \"external\"). These evolve tools are themselves a native extension. Tools registered on the registry without going through an extension do not appear."),
			callable.WithEffects(admission.EffectRead),
			callable.WithSource(tools.HostGo),
		),
	}, func(h extcontract.Home) func() {
		p.set = h.Set
		return nil
	}), nil
}

// provider carries the two collaborators the tools act through. set arrives
// at install time (Attach) before any tool call can run, and never changes
// afterwards.
//
// provider 承载工具所操作的两个协作者。set 在安装时（Attach）到达，早于任
// 何工具调用，且此后不再变化。
type provider struct {
	hosts *host.Registry
	set   extcontract.InstalledSet
}

// home returns the installed set, or fails closed when the extension was
// never installed (its tools must not act on a home it does not have).
//
// home 返回已装集合；扩展从未被安装时 fail-closed（其工具不得作用于一个
// 不存在的家）。
func (p *provider) home() (extcontract.InstalledSet, error) {
	if p.set == nil {
		return nil, fmt.Errorf("evolve: extension is not installed into a set")
	}
	return p.set, nil
}

// installDescription states the install mechanism once, then appends every
// registered host's self-description. The prose below covers only what is true
// of all hosts (the two equivalent ways to carry a blob, the namespace, the
// position selector); anything host-specific comes from the host itself, so a
// newly registered host appears in the text with no edit here.
//
// It is generated at construction time, so the text reflects the registry that
// will actually accept the call.
//
// installDescription 陈述一次安装机制，然后附上每个已注册宿主的自述。下面的散文
// 只覆盖对所有宿主都成立的部分（承载 blob 的两种等价形式、命名空间、位置选择）；
// 任何宿主特有的内容来自宿主自身，故新注册的宿主会自动出现在文本中，无需改动此处。
//
// 它在构造时生成，故文本反映的是实际会接受该调用的注册表。
func installDescription(hosts *host.Registry) string {
	var b strings.Builder
	b.WriteString("Install a new extension into this session, replacing any same-named extension (hot-swap). Give the host's code blob in exactly one of two equivalent forms: code_base64 (base64 of the blob), or config (the same blob as JSON) — both work for any host; config is just the convenient form when the blob itself is JSON. The tools join the session immediately; the model sees them from its next turn, since a turn's tool list is fixed when the turn starts.\n\n")
	b.WriteString("source is required and selects the host; the blob must match that host's shape:\n")
	for _, s := range hosts.Specs() {
		fmt.Fprintf(&b, "- %s: %s\n", s.Tag, s.Blob)
	}
	b.WriteString("\nposition ('callable'/'interceptor'/'both') narrows or forces which positions to install; omit it to install whatever the blob provides.")
	return b.String()
}

// listScopeNote states what the list covers, so an entry count is not read as
// "this session has nothing else". It names both extension kinds because both
// appear here, and it names the one thing that does not.
//
// listScopeNote 说明该列表覆盖什么，使条目数不被读成「本会话别无他物」。它点出两种
// 扩展种类，因为两者都出现在此处，并点出唯一不出现的那一类。
const listScopeNote = "these are extensions only — native ones shipped in the binary (read, write, edit, find, grep, terminal) and external ones compiled from a host blob; tools put on the registry without an extension are not listed"

// InstallArgs is the argument contract of the install tool: every field here is
// one the model may send, and the JSON tags are the wire names. It is exported
// because a host application that stores installs for replay must persist
// exactly this payload — re-declaring these fields elsewhere would be a second
// copy of the contract, free to drift from the schema the model actually sees.
//
// InstallArgs 是安装工具的参数契约：此处每个字段都是模型可以发送的，JSON 标签即
// 线上名字。它被导出，是因为要存储安装以便回放的宿主应用必须持久化正是这份载荷
// ——在别处重新声明这些字段就是契约的第二份拷贝，随时可能与模型真正看到的 schema
// 脱钩。
type InstallArgs struct {
	Name        string         `json:"name" description:"Extension name (e.g. 'echo'); installed under the ext/ namespace"`
	Description string         `json:"description" description:"What the extension does"`
	Source      string         `json:"source" description:"Host tag selecting the compiler; required. The blob must match that host's shape — see the tag list in the tool description"`
	CodeBase64  string         `json:"code_base64,omitempty" description:"Base64-encoded code blob for the host"`
	Config      map[string]any `json:"config,omitempty" description:"Host code blob as a JSON object; serialized to the same bytes code_base64 would carry. Equivalent to code_base64 — pass exactly one"`
	Schema      map[string]any `json:"schema,omitempty" description:"JSON Schema for the tool arguments"`
	Effects     []string       `json:"effects,omitempty" description:"Side-effect classes: read, write, exec, network, user_data, evolve (privileged: rewrites the session's capability set). Omit for a tool that only computes."`
	Position    string         `json:"position,omitempty" description:"Which access position(s) to install: 'callable', 'interceptor', or 'both'"`
}

func (p *provider) install(ctx context.Context, env tools.Run, args InstallArgs) (string, error) {
	home, err := p.home()
	if err != nil {
		return "", err
	}
	if args.Name == "" {
		return "", fmt.Errorf("evolve: name is required")
	}
	haveConfig := len(args.Config) > 0
	haveCode := args.CodeBase64 != ""
	if haveConfig == haveCode {
		return "", fmt.Errorf("evolve: exactly one of config or code_base64 is required")
	}

	// The host is never guessed. A blob has no self-identifying header, so any
	// default sent blobs to a compiler that could not read them and reported
	// that compiler's parse error — naming the wrong problem. The field is
	// simply required; the host list lives in the tool description, which is
	// the one place the model reads, so the error does not restate it.
	//
	// 宿主绝不靠猜。blob 没有自识别头，故任何缺省都会把 blob 送进读不懂它的编译器并
	// 报出该编译器的解析错误——指出的是错误的问题。此字段就是必填；宿主清单位于工具
	// 描述中（模型读取的唯一处），故错误消息不再重述它。
	source := tools.Host(args.Source)
	if source == "" {
		return "", fmt.Errorf("evolve: source is required: name the host whose blob shape you are sending")
	}

	code, err := decodeCode(args, haveConfig)
	if err != nil {
		return "", err
	}
	art, err := p.hosts.Compile(ctx, env, source, code)
	if err != nil {
		return "", fmt.Errorf("evolve: compile %q: %w", source, err)
	}

	wantCallable, wantInterceptor, err := resolvePosition(args.Position, art)
	if err != nil {
		lifecycle.CloseArtifact(art)
		return "", err
	}
	dropUnwantedPositions(&art, wantCallable, wantInterceptor)

	effects, err := abi.ParseEffects(args.Effects)
	if err != nil {
		lifecycle.CloseArtifact(art)
		return "", fmt.Errorf("evolve: install: %w", err)
	}
	meta := abi.ExtCallable{
		Name:        args.Name,
		Description: args.Description,
		Schema:      args.Schema,
		Effects:     effects,
		Source:      source,
	}
	compiled, err := lifecycle.CompileExtension(ctx, args.Name, art, meta)
	if err != nil {
		return "", fmt.Errorf("evolve: install: %w", err)
	}
	if err := home.Install(ctx, compiled); err != nil {
		// Install consumes the extension: on failure it has already released
		// it, so the caller must not release it again.
		//
		// Install 消费扩展：失败时它已释放该扩展，故调用方不得再释放。
		return "", fmt.Errorf("evolve: install: %w", err)
	}

	info := extcontract.Describe(compiled)
	detail := map[string]any{"name": info.Name, "positions": info.Positions}
	if len(info.Callables) > 0 {
		detail["tools"] = info.Callables
	}
	return utils.FormatResult(
		fmt.Sprintf("installed extension %q (%s)", info.Name, joinPositions(info.Positions)),
		detail,
	), nil
}

// decodeCode turns the tool argument into the host's code blob: config-driven
// hosts take JSON, code-driven hosts take base64.
//
// decodeCode 把工具参数变为宿主的代码块：配置驱动宿主取 JSON，代码驱动宿主取
// base64。
func decodeCode(args InstallArgs, haveConfig bool) ([]byte, error) {
	if haveConfig {
		encoded, err := json.Marshal(args.Config)
		if err != nil {
			return nil, fmt.Errorf("evolve: encode config: %w", err)
		}
		return encoded, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(args.CodeBase64)
	if err != nil {
		return nil, fmt.Errorf("evolve: invalid code_base64: %w", err)
	}
	return decoded, nil
}

// dropUnwantedPositions releases the positions the caller asked not to install.
// dropUnwantedPositions 释放调用方声明的、不安装的位置。
func dropUnwantedPositions(art *host.Artifact, wantCallable, wantInterceptor bool) {
	if !wantCallable {
		for _, ts := range art.Callables {
			abi.CloseInvoker(ts.Inv)
		}
		art.Callables = nil
		art.Reload = nil
	}
	if !wantInterceptor {
		abi.CloseHooks(art.Interceptors)
		art.Interceptors = nil
	}
}

// joinPositions renders positions as "callable+interceptor".
// joinPositions 把位置渲染为 "callable+interceptor"。
func joinPositions(positions []extcontract.Position) string {
	parts := make([]string, len(positions))
	for i, pos := range positions {
		parts[i] = string(pos)
	}
	return strings.Join(parts, "+")
}

func resolvePosition(spec string, art host.Artifact) (wantCallable, wantInterceptor bool, err error) {
	hasCallable := len(art.Callables) > 0
	hasInterceptor := art.Interceptors != nil
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case "", "infer":
		return hasCallable, hasInterceptor, nil
	case "callable":
		if !hasCallable {
			return false, false, fmt.Errorf("evolve: position 'callable' requested but the artifact provides no callable position")
		}
		return true, false, nil
	case "interceptor":
		if !hasInterceptor {
			return false, false, fmt.Errorf("evolve: position 'interceptor' requested but the artifact provides no interceptor position")
		}
		return false, true, nil
	case "both", "all":
		if !hasCallable || !hasInterceptor {
			return false, false, fmt.Errorf("evolve: position 'both' requested but the artifact does not provide both positions")
		}
		return true, true, nil
	default:
		return false, false, fmt.Errorf("evolve: unknown position %q (want callable, interceptor, or both)", spec)
	}
}

type removeArgs struct {
	Name string `json:"name" description:"Extension name to remove (bare or ext/ qualified)"`
}

func (p *provider) remove(ctx context.Context, _ tools.Run, args removeArgs) (string, error) {
	home, err := p.home()
	if err != nil {
		return "", err
	}
	if args.Name == "" {
		return "", fmt.Errorf("evolve: name is required")
	}
	key := lifecycle.QualifyName(args.Name)
	if err := home.Uninstall(ctx, key); err != nil {
		return "", fmt.Errorf("evolve: remove: %w", err)
	}
	return utils.FormatResult(
		fmt.Sprintf("removed extension %q", key),
		map[string]any{"name": key},
	), nil
}

func (p *provider) list(_ context.Context, _ tools.Run, _ struct{}) (string, error) {
	home, err := p.home()
	if err != nil {
		return "", err
	}
	infos := home.List()
	names := make([]string, 0, len(infos))
	detail := make([]map[string]any, 0, len(infos))
	for _, info := range infos {
		names = append(names, info.Name)
		d := map[string]any{"name": info.Name, "kind": info.Kind, "positions": info.Positions}
		if len(info.Callables) > 0 {
			d["tools"] = info.Callables
		}
		detail = append(detail, d)
	}
	return utils.FormatResult(
		fmt.Sprintf("%d extension(s) installed: %s", len(names), listScopeNote),
		map[string]any{"names": names, "extensions": detail},
	), nil
}
