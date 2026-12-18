package agent

import (
	"testing"
	"time"

	"github.com/go-gocel/gocel/model"
)

// fakeModel is the ChatModel the assembly tests run against.
type fakeModel struct{ recordingModel }

// TestOpenAIRefusesEmptyConfig: the factory is the system entrance; it must
// reject a configuration the provider cannot use rather than return a model
// that fails on the first call.
//
// 空配置被拒绝：工厂是系统入口，必须拒绝提供方无法使用的配置，而不是返回一个首次
// 调用才失败的模型。
func TestOpenAIRefusesEmptyConfig(t *testing.T) {
	m, err := OpenAI(OpenAIConfig{})
	if err == nil {
		t.Fatalf("OpenAI(empty) = %v, want error", m)
	}
}

// TestAnthropicAndGeminiRefuseEmptyConfig: same entrance rule for the other
// two bundled dialects.
//
// 另外两个内置方言遵守同一入口规则。
func TestAnthropicAndGeminiRefuseEmptyConfig(t *testing.T) {
	if m, err := Anthropic(AnthropicConfig{}); err == nil {
		t.Fatalf("Anthropic(empty) = %v, want error", m)
	}
	if m, err := Gemini(GeminiConfig{}); err == nil {
		t.Fatalf("Gemini(empty) = %v, want error", m)
	}
}

// TestModelFactoriesReturnChatModel: the bundled providers satisfy the one
// contract the kernel knows. The assignment is the check.
//
// 内置提供方满足内核唯一认识的契约。赋值即检查。
func TestModelFactoriesReturnChatModel(t *testing.T) {
	cfg := OpenAIConfig{BaseURL: "http://127.0.0.1:1/v1", Model: "m", APIKey: "k", Timeout: time.Second}
	m, err := OpenAI(cfg)
	if err != nil {
		t.Fatalf("OpenAI: %v", err)
	}
	var _ model.ChatModel = m
	if _, ok := m.(model.ContextWindower); ok {
		// A provider may or may not know its window; both are valid. The
		// conversation derives a budget only when it does.
		t.Log("provider declares a context window")
	}
}

// TestFileSystemInstallsDeclaredTools: the file-system extension is one unit
// whose callable set is exactly the bundled file tools, each declaring its
// effects so the policy can judge it.
//
// 文件系统扩展是一个整体，其可调用集恰为内置文件工具，每个都声明副作用供策略裁判。
func TestFileSystemInstallsDeclaredTools(t *testing.T) {
	ext := FileSystem()
	names := map[string]bool{}
	for _, c := range ext.Callables() {
		names[c.Name()] = true
		if len(c.Meta().Effects) == 0 {
			t.Errorf("tool %q declares no effects; the policy could not judge it", c.Name())
		}
	}
	for _, want := range []string{"read", "write", "edit", "grep", "find"} {
		if !names[want] {
			t.Errorf("FileSystem() lacks tool %q; have %v", want, names)
		}
	}
}

// TestShellPassesOptionsThrough: the public shell options reach the bundled
// tool. Construction with every option set must succeed and yield the one
// callable the extension promises, with its effect declared.
//
// 公开的 shell 选项到达内置工具。设置每个选项后构造必须成功，并产出扩展承诺的那一个
// 可调用，且声明了副作用。
func TestShellPassesOptionsThrough(t *testing.T) {
	ext := Shell(
		ShellWithDefaultTimeout(5*time.Second),
		ShellWithMaxTimeout(time.Minute),
		ShellWithShell("/bin/sh", "-c"),
	)
	callables := ext.Callables()
	if len(callables) != 1 {
		t.Fatalf("Shell() exposes %d callables, want 1", len(callables))
	}
	if callables[0].Name() != "terminal" {
		t.Fatalf("Shell() callable = %q, want terminal", callables[0].Name())
	}
	if e := callables[0].Meta().Effects; len(e) == 0 {
		t.Fatal("shell tool declares no effects")
	}
}

// TestExtensionsInstallThroughWithExtension: the bundled extensions go through
// the one assembly path. Nothing about them is special.
//
// 内置扩展经由唯一组装路径安装。它们没有任何特殊之处。
func TestExtensionsInstallThroughWithExtension(t *testing.T) {
	a, err := New(WithModel(&fakeModel{}), WithExtension(FileSystem(), Shell()))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer a.Close()
	if got := len(a.registry.List(t.Context())); got != 6 {
		t.Fatalf("installed %d callables, want 6 (5 file tools + shell)", got)
	}
}
