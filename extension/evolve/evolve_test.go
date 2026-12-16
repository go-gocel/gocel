package evolve

import (
	"context"
	"encoding/base64"
	"encoding/json"
	admission "github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/loop/hooks"
	"github.com/go-gocel/gocel/loop/registry"
	tools "github.com/go-gocel/gocel/tools"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/extension/abi"
	extcontract "github.com/go-gocel/gocel/extension/contract"
	"github.com/go-gocel/gocel/extension/host"
	"github.com/go-gocel/gocel/extension/lifecycle"
	extset "github.com/go-gocel/gocel/extension/set"
	"github.com/go-gocel/gocel/tools/native/read"
)

// fakeInvoker returns the compiled code blob as its result.
type fakeInvoker struct{ result string }

func (f *fakeInvoker) Invoke(context.Context, tools.Run, string) (string, error) {
	return f.result, nil
}

// fakeHooks is an empty interceptor position.
type fakeHooks struct{}

func (fakeHooks) OnEvent(context.Context, tools.Run, abi.ExtEvent) (abi.ExtEvent, error) {
	return abi.ExtEvent{}, nil
}

// newHosts registers a deterministic "fake" host.
func newHosts(withHooks bool) *host.Registry {
	r := host.NewRegistry()
	r.Register(host.HostSpec{Tag: tools.Host("fake"), Provided: admission.AllEffects(), Blob: "test blob"}, func(_ context.Context, _ tools.Run, code []byte) (host.Artifact, error) {
		art := host.Artifact{Callables: []host.CallableSpec{{Ext: abi.ExtCallable{}, Inv: &fakeInvoker{result: string(code)}}}}
		if withHooks {
			art.Interceptors = fakeHooks{}
		}
		return art, nil
	})
	return r
}

// newProvider builds the tool provider over a real extension set.
func newProvider(t *testing.T, withHooks bool) (*provider, *extset.Set) {
	t.Helper()
	set, err := extset.NewSet(registry.NewRegistry(nil), hooks.NewHooks(nil))
	if err != nil {
		t.Fatalf("NewSet: %v", err)
	}
	t.Cleanup(func() { _ = set.Release() })
	return &provider{hosts: newHosts(withHooks), set: set}, set
}

// installed returns the callable installed under name, or nil.
func installed(set *extset.Set, name string) tools.Callable {
	e, ok := set.Get(lifecycle.QualifyName(name))
	if !ok {
		return nil
	}
	for _, c := range e.Callables() {
		if c.Name() == lifecycle.QualifyName(name) {
			return c
		}
	}
	return nil
}

func codeBlob(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestInstallExtensionFromCode(t *testing.T) {
	p, set := newProvider(t, false)
	out, err := p.install(context.Background(), nil, InstallArgs{
		Name:       "echo",
		Source:     "fake",
		CodeBase64: codeBlob("hello"),
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !strings.Contains(out, lifecycle.QualifyName("echo")) {
		t.Fatalf("result = %q, want the qualified key for echo", out)
	}
	c := installed(set, "echo")
	if c == nil {
		t.Fatal("the qualified callable for echo is not installed")
	}
	res, err := c.Run(context.Background(), nil, "{}")
	if err != nil || res != "hello" {
		t.Fatalf("Run = (%q,%v), want (hello,nil)", res, err)
	}
}

func TestInstallModulePositionOnly(t *testing.T) {
	p, set := newProvider(t, true)
	if _, err := p.install(context.Background(), nil, InstallArgs{
		Name:       "mod",
		Source:     "fake",
		CodeBase64: codeBlob("x"),
		Position:   "interceptor",
	}); err != nil {
		t.Fatalf("install interceptor: %v", err)
	}
	if c := installed(set, "mod"); c != nil {
		t.Fatalf("interceptor-position install must not expose a callable, got %v", c)
	}
	if _, ok := set.Get(lifecycle.QualifyName("mod")); !ok {
		t.Fatal("the extension itself must still be installed")
	}
}

func TestInstallAndListAndRemove(t *testing.T) {
	p, set := newProvider(t, false)
	ctx := context.Background()
	if _, err := p.install(ctx, nil, InstallArgs{Name: "one", Source: "fake", CodeBase64: codeBlob("1")}); err != nil {
		t.Fatalf("install: %v", err)
	}
	out, err := p.list(ctx, nil, struct{}{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, lifecycle.QualifyName("one")) {
		t.Fatalf("list = %q, want the qualified key for one", out)
	}
	if _, err := p.remove(ctx, nil, removeArgs{Name: "one"}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	out, _ = p.list(ctx, nil, struct{}{})
	if strings.Contains(out, lifecycle.QualifyName("one")) {
		t.Fatalf("list still shows removed extension: %q", out)
	}
	if _, ok := set.Get(lifecycle.QualifyName("one")); ok {
		t.Fatal("removed extension still in the set")
	}
}

func TestInstallValidation(t *testing.T) {
	p, _ := newProvider(t, false)
	ctx := context.Background()
	cases := []struct {
		name string
		args InstallArgs
	}{
		{"missing name", InstallArgs{Source: "fake", CodeBase64: codeBlob("x")}},
		{"both config and code", InstallArgs{Name: "x", Source: "fake", CodeBase64: codeBlob("x"), Config: map[string]any{"a": 1}}},
		{"neither config nor code", InstallArgs{Name: "x", Source: "fake"}},
		{"unknown source", InstallArgs{Name: "x", Source: "nope", CodeBase64: codeBlob("x")}},
		{"missing source", InstallArgs{Name: "x", CodeBase64: codeBlob("x")}},
	}
	for _, c := range cases {
		if _, err := p.install(ctx, nil, c.args); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
}

// TestInstallRequiresExplicitSource pins that the host is never guessed. A blob
// carries no self-identifying header a non-wasm host could be inferred from, so
// a default silently sent lua scripts and JSON launch specs to the wasm
// compiler, which reported "invalid magic number" — an error naming a language
// the caller never mentioned. The fix is the absence of a default, not a better
// default: there is nothing to infer from.
//
// The error names the field and stops there. The host list belongs to the tool
// description, which the model reads; restating it in the error would be a
// second place that must keep agreeing with the registry.
//
// TestInstallRequiresExplicitSource 钉住「宿主绝不靠猜」。blob 没有可供推断非 wasm
// 宿主的自识别头，故缺省会把 lua 脚本与 JSON 启动描述静默送进 wasm 编译器，后者报
// "invalid magic number"——一个点出调用方从未提到过的语言的错误。修法是「不存在
// 缺省」而非「更好的缺省」：根本没有可推断的依据。
//
// 错误只点名字段便止步。宿主清单属于工具描述（模型读取之处）；在错误里重述它就是
// 第二处必须与注册表保持一致的文本。
func TestInstallRequiresExplicitSource(t *testing.T) {
	p, set := newProvider(t, false)
	_, err := p.install(context.Background(), nil, InstallArgs{Name: "x", CodeBase64: codeBlob("x")})
	if err == nil {
		t.Fatal("install accepted a call with no source")
	}
	if !strings.Contains(err.Error(), "source") {
		t.Errorf("error does not name the missing field: %v", err)
	}
	if installed(set, "x") != nil {
		t.Error("a rejected install still registered the extension")
	}
}

func TestInstallPositionMismatch(t *testing.T) {
	p, _ := newProvider(t, false)
	if _, err := p.install(context.Background(), nil, InstallArgs{
		Name: "x", Source: "fake", CodeBase64: codeBlob("x"), Position: "interceptor",
	}); err == nil {
		t.Fatal("position 'interceptor' on a callable-only artifact must fail")
	}
}

func TestRemoveQualifiesName(t *testing.T) {
	p, set := newProvider(t, false)
	ctx := context.Background()
	if _, err := p.install(ctx, nil, InstallArgs{Name: "q", Source: "fake", CodeBase64: codeBlob("q")}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := p.remove(ctx, nil, removeArgs{Name: lifecycle.QualifyName("q")}); err != nil {
		t.Fatalf("remove pre-qualified: %v", err)
	}
	if installed(set, "q") != nil {
		t.Fatal("callable still present after remove")
	}
}

func TestListIncludesModulePosition(t *testing.T) {
	p, _ := newProvider(t, true)
	ctx := context.Background()
	if _, err := p.install(ctx, nil, InstallArgs{
		Name:       "mod",
		Source:     "fake",
		CodeBase64: codeBlob("x"),
		Position:   "interceptor",
	}); err != nil {
		t.Fatalf("install interceptor: %v", err)
	}
	out, err := p.list(ctx, nil, struct{}{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, lifecycle.QualifyName("mod")) {
		t.Fatalf("interceptor-only extension missing from list: %q", out)
	}
	if !strings.Contains(out, "interceptor") {
		t.Fatalf("interceptor position not reported in list: %q", out)
	}
	if !strings.Contains(out, "external") {
		t.Fatalf("extension kind not reported in list: %q", out)
	}
}

func TestNewBuildsTheThreeTools(t *testing.T) {
	e, err := New(newHosts(false))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if e.Name() != "evolve" {
		t.Fatalf("extension name = %q, want evolve", e.Name())
	}
	names := make(map[string]bool)
	for _, c := range e.Callables() {
		names[c.Name()] = true
	}
	for _, want := range []string{"install_extension", "remove_extension", "list_extensions"} {
		if !names[want] {
			t.Fatalf("missing callable %q in %v", want, names)
		}
	}
}

func TestNewRejectsMissingCollaborators(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("New must reject a nil host registry")
	}
}

// TestEvolveToolsDeclareEvolveEffect pins the contract: the capability-changing
// tools declare EffectEvolve (their own class), not a borrowed exec; the
// read-only listing stays a read.
//
// TestEvolveToolsDeclareEvolveEffect 钉住契约：改变能力的工具声明 EffectEvolve
// （自成一类），而非借用 exec；只读列举仍是 read。
func TestEvolveToolsDeclareEvolveEffect(t *testing.T) {
	e, err := New(newHosts(false))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	byName := make(map[string]tools.Callable)
	for _, c := range e.Callables() {
		byName[c.Name()] = c
	}
	wantEvolve := admission.NewEffectSet(admission.EffectEvolve)
	for _, name := range []string{"install_extension", "remove_extension"} {
		c, ok := byName[name]
		if !ok {
			t.Fatalf("callable %q missing", name)
		}
		if got := admission.NewEffectSet(c.Meta().Effects...); got != wantEvolve {
			t.Fatalf("%s effects = %s, want %s", name, got, wantEvolve)
		}
	}
	c, ok := byName["list_extensions"]
	if !ok {
		t.Fatal("list_extensions missing")
	}
	if got := admission.NewEffectSet(c.Meta().Effects...); got != admission.NewEffectSet(admission.EffectRead) {
		t.Fatalf("list_extensions effects = %s, want read", got)
	}
}

// TestListStatesWhatItCovers pins that the answer says which thing it counts,
// so a bare entry count is not read as "this session has no capabilities".
//
// The wording must not claim built-in tools are absent: the binary's own
// extensions (read, write, …) are extensions and do appear here. It must name
// the one category that genuinely does not — tools put on the registry without
// an extension.
//
// TestListStatesWhatItCovers 锁定答复说明了它在计什么，使单纯的条目数不被读成「本
// 会话没有任何能力」。
//
// 措辞不得声称内置工具不存在：二进制自带的扩展（read、write 等）就是扩展，确实出现在
// 此处。它必须点出真正不出现的那一类——未经扩展直接放进 registry 的工具。
func TestListStatesWhatItCovers(t *testing.T) {
	p, _ := newProvider(t, false)
	out, err := p.list(context.Background(), nil, struct{}{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "extensions only") {
		t.Fatalf("list does not state its scope: %q", out)
	}
	if !strings.Contains(out, "registry") {
		t.Fatalf("list does not name what is not listed: %q", out)
	}
}

// TestListKeepsExtensionsWhenScopeNoteAdded pins that the scope note is
// additive: an installed extension must still be listed, so the note cannot
// displace the real answer.
//
// TestListKeepsExtensionsWhenScopeNoteAdded 锁定范围说明是附加的：已装扩展仍须列出，
// 故说明不能取代真正的答案。
func TestListKeepsExtensionsWhenScopeNoteAdded(t *testing.T) {
	p, _ := newProvider(t, false)
	ctx := context.Background()
	if _, err := p.install(ctx, nil, InstallArgs{
		Name:       "real",
		Source:     "fake",
		CodeBase64: codeBlob("y"),
	}); err != nil {
		t.Fatalf("install: %v", err)
	}
	out, err := p.list(ctx, nil, struct{}{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, lifecycle.QualifyName("real")) {
		t.Fatalf("installed extension missing from list: %q", out)
	}
	if !strings.Contains(out, "extensions only") {
		t.Fatalf("scope note missing from list: %q", out)
	}
}

// TestInstallConfigAndCodeBase64AreEquivalent pins that config and code_base64
// are two ways to supply the same blob, not two different capabilities. The
// description used to present config as the way for config-driven hosts and
// code_base64 as the way for others, which reads as an exclusion; in fact the
// compiler receives identical bytes either way, so a caller who passes
// code_base64 to a config-driven host is doing something supported.
//
// TestInstallConfigAndCodeBase64AreEquivalent 锁定 config 与 code_base64 是同一份
// 代码块的两种提供方式，而非两种不同能力。描述曾把 config 说成配置驱动宿主的途径、
// 把 code_base64 说成其他的途径，读起来像互斥；实际上编译器两条路收到的字节完全相同，
// 故向配置驱动宿主传 code_base64 是被支持的做法。
func TestInstallConfigAndCodeBase64AreEquivalent(t *testing.T) {
	blob := []byte(`{"dirs":["skills"]}`)

	viaConfig, _ := newProvider(t, false)
	outCfg, err := viaConfig.install(context.Background(), nil, InstallArgs{
		Name:   "by_config",
		Source: "fake",
		Config: map[string]any{"dirs": []any{"skills"}},
	})
	if err != nil {
		t.Fatalf("install via config: %v", err)
	}

	viaCode, _ := newProvider(t, false)
	outCode, err := viaCode.install(context.Background(), nil, InstallArgs{
		Name:       "by_code",
		Source:     "fake",
		CodeBase64: base64.StdEncoding.EncodeToString(blob),
	})
	if err != nil {
		t.Fatalf("install via code_base64: %v", err)
	}

	// Both must succeed and report the same shape of result: the name differs
	// by design, so compare everything else.
	//
	// 两者都必须成功且报告同形状的结果：名字按设计不同，故比较其余部分。
	norm := func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "by_config", "X"), "by_code", "X")
	}
	if norm(outCfg) != norm(outCode) {
		t.Fatalf("config path and code_base64 path differ:\n config: %s\n code:   %s", outCfg, outCode)
	}
}


// TestInstallInjectsHome pins the install-time seam end to end: the evolve
// extension is assembled with only a host registry, installed through
// set.Install like every other extension, and only then do its tools act —
// on the very set it was installed into. Before installation they fail
// closed, because there is no home to act on.
//
// TestInstallInjectsHome 端到端钉住安装时注入缝：evolve 扩展只携宿主注册表
// 装配，与其他扩展一样经 set.Install 安装，此后其工具才行动——且作用于它
// 被装入的那个集合。安装前工具 fail-closed，因为尚无家可供其作用。
func TestInstallInjectsHome(t *testing.T) {
	set, err := extset.NewSet(registry.NewRegistry(nil), hooks.NewHooks(nil))
	if err != nil {
		t.Fatalf("NewSet: %v", err)
	}
	t.Cleanup(func() { _ = set.Release() })
	e, err := New(newHosts(false))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var install, list tools.Callable
	for _, c := range e.Callables() {
		switch c.Name() {
		case ToolInstall:
			install = c
		case ToolList:
			list = c
		}
	}
	if _, err := list.Run(context.Background(), nil, "{}"); err == nil {
		t.Fatal("list before installation must fail closed")
	}
	if err := set.Install(context.Background(), e); err != nil {
		t.Fatalf("Install: %v", err)
	}
	args := `{"name":"echo","source":"fake","code_base64":"` + codeBlob("hello") + `"}`
	if _, err := install.Run(context.Background(), nil, args); err != nil {
		t.Fatalf("install_extension: %v", err)
	}
	c := installed(set, "echo")
	if c == nil {
		t.Fatal("self-installed extension is not in the home set")
	}
	res, err := c.Run(context.Background(), nil, "{}")
	if err != nil || res != "hello" {
		t.Fatalf("Run = (%q,%v), want (hello,nil)", res, err)
	}
}

// TestInstallDescriptionDoesNotClaimExclusiveConfig pins that the tool
// description, which is what the model reads before calling, does not present
// config as the only route for config-driven hosts. A model that believes this
// will either refuse a working call or contort its arguments to satisfy a rule
// the implementation does not have.
//
// TestInstallDescriptionDoesNotClaimExclusiveConfig 锁定工具描述（模型调用前读到的
// 文字）不把 config 说成配置驱动宿主的唯一途径。相信这一点的模型要么拒绝一个本来可
// 用的调用，要么为了满足实现里并不存在的规则而扭曲自己的参数。
func TestInstallDescriptionDoesNotClaimExclusiveConfig(t *testing.T) {
	e, err := New(newHosts(false))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var desc string
	for _, c := range e.Callables() {
		if c.Name() == "install_extension" {
			desc = c.Description()
		}
	}
	if desc == "" {
		t.Fatal("install_extension not found")
	}
	for _, claim := range []string{
		"pass config instead",
		"for config-driven hosts (mcp, skill) pass config",
	} {
		if strings.Contains(desc, claim) {
			t.Fatalf("description still claims config is exclusive (%q): %s", claim, desc)
		}
	}
	if !strings.Contains(desc, "code_base64") || !strings.Contains(desc, "config") {
		t.Fatalf("description must mention both routes: %s", desc)
	}
}

// TestListCountsNativeExtensions pins that Go-built extensions installed into
// the set are counted like any other. They are extensions — kind "native",
// source "go" — so a message claiming that built-in tools are "not counted
// here" contradicts what the list plainly shows the moment one is installed.
//
// The earlier wording came from a probe that added tools straight to the
// registry instead of installing extensions, which made built-ins invisible to
// this list for a reason that had nothing to do with what they are.
//
// TestListCountsNativeExtensions 锁定装入集合的 Go 构建扩展与其他扩展一样被计数。它们
// 就是扩展——kind "native"、source "go"——故声称内置工具「不在此计数」的消息，一旦装了
// 一个就会与列表所显示的明显矛盾。
//
// 先前的措辞来自一个探针：它把工具直接加进 registry 而非安装扩展，使内置工具因一个与
// 其本质无关的原因对本列表不可见。
func TestListCountsNativeExtensions(t *testing.T) {
	p, set := newProvider(t, false)
	if err := set.Install(context.Background(), extcontract.NewExtension("read", read.Tools(), nil)); err != nil {
		t.Fatalf("install read extension: %v", err)
	}
	out, err := p.list(context.Background(), nil, struct{}{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, lifecycle.QualifyName("read")) && !strings.Contains(out, "\"read\"") {
		t.Fatalf("native extension read missing from list: %q", out)
	}
	if strings.Contains(out, "not counted here") {
		t.Fatalf("message denies counting what the list shows: %q", out)
	}
}

// TestInstallSchemaDescribesEveryRegisteredHost is the guard for the root cause:
// the model only sees install_extension's description and schema, so every
// registered host's blob shape MUST reach the model through them. A host added
// later is covered automatically — the description is built from the registry,
// not hand-written — so this test never needs editing when a host is added.
//
// TestInstallSchemaDescribesEveryRegisteredHost 是根因的守门人：模型只见
// install_extension 的描述与 schema，故每个已注册宿主的 blob 形状都必须经它们
// 抵达模型。后加的宿主自动被覆盖——描述由注册表构建而非手写——故此测试在新增
// 宿主时永不需编辑。
func TestInstallSchemaDescribesEveryRegisteredHost(t *testing.T) {
	hosts := host.NewRegistry()
	if err := hosts.Register(host.HostSpec{
		Tag:      tools.Host("fakehost"),
		Provided: admission.AllEffects(),
		Blob:     "a blob shape unique to fakehost",
	}, func(_ context.Context, _ tools.Run, code []byte) (host.Artifact, error) {
		return host.Artifact{Callables: []host.CallableSpec{{Inv: &fakeInvoker{result: string(code)}}}}, nil
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	extn, err := New(hosts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var install tools.Callable
	for _, c := range extn.Callables() {
		if c.Name() == "install_extension" {
			install = c
		}
	}
	if install == nil {
		t.Fatal("install_extension not exposed")
	}
	// The blob shape must be reachable from the schema (preferred) or the
	// description; either is fine as long as no host is silently missing.
	//
	// blob 形状必须可从 schema（优先）或描述抵达；两者皆可，只要没有宿主被静默遗漏。
	haystack := install.Description() + "\n"
	if b, err := json.Marshal(install.Schema()); err == nil {
		haystack += string(b)
	}
	if !strings.Contains(haystack, "fakehost") {
		t.Errorf("install_extension does not mention registered host %q; a host the model cannot learn is unusable", "fakehost")
	}
	if !strings.Contains(haystack, "a blob shape unique to fakehost") {
		t.Errorf("install_extension does not surface host %q's blob shape", "fakehost")
	}
}

// TestExportedNamesMatchExposedTools pins the exported name constants to the
// tools actually built. A wrapper that keys off ToolInstall must fail here
// rather than silently target a tool that no longer exists by that name.
//
// TestExportedNamesMatchExposedTools 把导出的名字常量钉在真正构建出的工具上。
// 依赖 ToolInstall 的包装方必须在此失败，而非悄悄指向一个已不叫该名的工具。
func TestExportedNamesMatchExposedTools(t *testing.T) {
	hosts := host.NewRegistry()
	if err := hosts.Register(host.HostSpec{
		Tag:      tools.Host("fake"),
		Provided: admission.AllEffects(),
		Blob:     "any bytes",
	}, func(context.Context, tools.Run, []byte) (host.Artifact, error) {
		return host.Artifact{Callables: []host.CallableSpec{{Inv: &fakeInvoker{}}}}, nil
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	extn, err := New(hosts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if extn.Name() != ExtensionName {
		t.Errorf("extension name = %q, want %q", extn.Name(), ExtensionName)
	}
	exposed := make(map[string]bool)
	for _, c := range extn.Callables() {
		exposed[c.Name()] = true
	}
	want := ToolNames()
	if len(want) != len(exposed) {
		t.Fatalf("ToolNames() has %d names but %d tools are exposed: %v", len(want), len(exposed), exposed)
	}
	for _, n := range want {
		if !exposed[n] {
			t.Errorf("ToolNames() names %q but no such tool is exposed", n)
		}
	}
}

// TestInstallDescriptionDoesNotPromiseSameTurnTools pins the one claim the
// description used to get wrong. It said the extension's tools are callable
// "in the same run"; a turn's tool list is fixed when the turn starts, so a
// tool installed during a turn becomes callable on the next one. A model that
// believed the old text called a tool it could not see and concluded the
// install had failed.
//
// TestInstallDescriptionDoesNotPromiseSameTurnTools 钉住描述曾经写错的那一条。它曾
// 说扩展的工具"在同一轮即可调用"；而一轮的工具清单在轮次开始时即固定，故轮内装上的
// 工具要到下一轮才可调用。相信旧文本的模型会去调用它看不见的工具，并断定安装失败。
func TestInstallDescriptionDoesNotPromiseSameTurnTools(t *testing.T) {
	p, _ := newProvider(t, false)
	desc := installDescription(p.hosts)
	if strings.Contains(desc, "in the same run") {
		t.Error("description still claims the tools are callable in the same run")
	}
	if !strings.Contains(desc, "next turn") {
		t.Error("description should say when the tools become visible")
	}
}
