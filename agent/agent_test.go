package agent

import (
	"context"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/internal/admission"
	"github.com/go-gocel/gocel/internal/event"
	extcontract "github.com/go-gocel/gocel/internal/extension/contract"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/model"
	"github.com/go-gocel/gocel/internal/tools"
	"github.com/go-gocel/gocel/internal/workspace"
	"strings"
	"sync"
	"testing"
)

// recordingModel is a ChatModel fake that records the messages each Generate
// call receives and returns a fixed assistant message. It models a provider
// that answers without requesting tools, so a run ends after a single step.
type recordingModel struct {
	mu    sync.Mutex
	calls [][]*model.Message
}

func (m *recordingModel) Name() string { return "recording" }

func (m *recordingModel) CountTokens(_ context.Context, _ []*model.Message, _ ...model.GenOption) (int, error) {
	return 0, nil
}

func (m *recordingModel) Generate(_ context.Context, msgs []*model.Message, _ ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	m.mu.Lock()
	m.calls = append(m.calls, append([]*model.Message(nil), msgs...))
	m.mu.Unlock()
	return model.NewAssistantMessage("done"), nil, nil
}

func (m *recordingModel) Stream(_ context.Context, _ []*model.Message, _ ...model.GenOption) (model.StreamReader, error) {
	return nil, errors.New("recordingModel: Stream not expected")
}

func (m *recordingModel) snapshot() [][]*model.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][]*model.Message(nil), m.calls...)
}

// firstCall returns the messages of the model's first Generate call.
func (m *recordingModel) firstCall(t *testing.T) []*model.Message {
	t.Helper()
	calls := m.snapshot()
	if len(calls) == 0 {
		t.Fatal("model was never called")
	}
	return calls[0]
}

func mustAgent(t *testing.T, m model.ChatModel, opts ...Option) *Agent {
	t.Helper()
	a, err := New(append([]Option{WithModel(m)}, opts...)...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

// TestAgentCallable_DoesNotClearSystemPrompt pins that running an agent as a
// tool does not blank the system prompt. The pre-fix path called run() with an
// empty AgentInput.SystemPrompt, which ran conv.SetSystemPrompt("") and dropped
// the agent's charter from the model context. The model must see the charter as
// the leading system message.
func TestAgentCallable_DoesNotClearSystemPrompt(t *testing.T) {
	m := &recordingModel{}
	child := mustAgent(t, m, WithSystemPrompt("child-charter"))

	callable := child.Callables()[0]
	if _, err := callable.Run(context.Background(), nil, `{"message":"hi"}`); err != nil {
		t.Fatalf("Run: %v", err)
	}

	msgs := m.firstCall(t)
	if len(msgs) == 0 {
		t.Fatal("model received no messages")
	}
	first := msgs[0]
	if first.Role != model.RoleSystem {
		t.Fatalf("first message role = %q, want %q; system prompt was cleared", first.Role, model.RoleSystem)
	}
	if first.Content != "child-charter" {
		t.Fatalf("first message content = %q, want %q", first.Content, "child-charter")
	}
}

// releaseRecordingExtension is a minimal extcontract.Extension that records how
// many times its Release method is invoked. It is used to assert the Agent's
// Close teardown releases installed extensions exactly once.
type releaseRecordingExtension struct {
	name  string
	tools []tools.Callable

	mu       sync.Mutex
	released int
}

func (e *releaseRecordingExtension) Name() string                { return e.name }
func (e *releaseRecordingExtension) Callables() []tools.Callable { return e.tools }
func (e *releaseRecordingExtension) Attach(extcontract.Home) (detach func()) {
	return nil
}
func (e *releaseRecordingExtension) Release() error {
	e.mu.Lock()
	e.released++
	e.mu.Unlock()
	return nil
}

func (e *releaseRecordingExtension) releaseCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.released
}

// nameCallable is a minimal tools.Callable exposing only a fixed name. It
// is used to build extensions whose callable names collide.
type nameCallable struct{ name string }

func (c nameCallable) Name() string           { return c.name }
func (c nameCallable) Description() string    { return "" }
func (c nameCallable) Schema() map[string]any { return nil }
func (c nameCallable) Meta() tools.ToolMeta   { return tools.ToolMeta{} }
func (c nameCallable) Run(context.Context, tools.Run, string) (string, error) {
	return "", nil
}

// TestAgentCloseReleasesExtensions pins that closing an Agent releases each
// installed extension once. The pre-refactor New never called ext.Release at
// all; Close is the seam that finally runs the set's teardown.
func TestAgentCloseReleasesExtensions(t *testing.T) {
	ext := &releaseRecordingExtension{name: "rec", tools: []tools.Callable{nameCallable{name: "rec-tool"}}}
	a, err := New(WithModel(&recordingModel{}), WithExtension(ext))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := ext.releaseCount(); got != 1 {
		t.Fatalf("extension released %d times, want 1", got)
	}
}

// TestAgentNewRejectsCallableNameConflict pins that installing two extensions
// whose callable names collide makes New return an error. This is the pre-
// existing behaviour preserved by delegating installation to ext.Set.
func TestAgentNewRejectsCallableNameConflict(t *testing.T) {
	mk := func(name string) extcontract.Extension {
		return extcontract.NewExtension(name, []tools.Callable{nameCallable{name: "dup"}}, nil)
	}
	_, err := New(WithModel(&recordingModel{}), WithExtension(mk("one"), mk("two")))
	if err == nil {
		t.Fatal("New: want error for colliding callable names, got nil")
	}
}

// TestNewInstallsNoDefaultTools pins that choice belongs to the caller: an
// agent built without WithExtension has an empty callable set. The framework
// ships no toolset of its own — a host imports the tools it wants and names
// the extension.
//
// TestNewInstallsNoDefaultTools 固定：选择权归调用方。未传 WithExtension 构建的 agent
// 可调用集为空。框架不自带工具集——宿主自己 import 想要的工具并为扩展命名。
func TestNewInstallsNoDefaultTools(t *testing.T) {
	a := mustAgent(t, &recordingModel{})
	if got := a.Registry().List(context.Background()); len(got) != 0 {
		t.Fatalf("registry holds %d callables; the framework decided for the caller", len(got))
	}
}

// TestWithExtensionInstallsCallables pins the caller's path: import the
// tools, fold them into an extension, install it with WithExtension.
//
// TestWithExtensionInstallsCallables 固定调用方的路径：import 工具，折成扩展，经
// WithExtension 安装。
func TestWithExtensionInstallsCallables(t *testing.T) {
	ext := extcontract.NewExtension("mine", []tools.Callable{nameCallable{name: "mine-tool"}}, nil)
	a, err := New(WithModel(&recordingModel{}), WithExtension(ext))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if a.Registry().Get(context.Background(), "mine-tool") == nil {
		t.Fatal("WithExtension did not install the extension's callables")
	}
}

// TestAgentCallable_DoesNotShareHistoryBetweenCalls pins that two calls of the
// same agent-as-tool do not share a conversation. The pre-fix path reused
// c.agent.conversation across calls, so the second call inherited the first
// call's transcript. Each call must see only its own user message (plus the
// charter).
func TestAgentCallable_DoesNotShareHistoryBetweenCalls(t *testing.T) {
	m := &recordingModel{}
	child := mustAgent(t, m, WithSystemPrompt("child-charter"))
	callable := child.Callables()[0]

	if _, err := callable.Run(context.Background(), nil, `{"message":"first"}`); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if _, err := callable.Run(context.Background(), nil, `{"message":"second"}`); err != nil {
		t.Fatalf("second Run: %v", err)
	}

	calls := m.snapshot()
	if len(calls) != 2 {
		t.Fatalf("model called %d times, want 2", len(calls))
	}
	second := calls[1]
	for _, msg := range second {
		if msg.Role == model.RoleUser && msg.Content == "first" {
			t.Fatalf("second call inherited first call's user message; conversation was shared")
		}
	}
	// The second call must still carry its own user message.
	var sawSecond bool
	for _, msg := range second {
		if msg.Role == model.RoleUser && msg.Content == "second" {
			sawSecond = true
		}
	}
	if !sawSecond {
		t.Fatal("second call did not carry its own user message")
	}
}

// TestAgentDefaultPolicyAllowsAll pins that an agent built without
// WithPolicy permits every effect. The default is the permissive policy the
// run context installs; a host that wants restriction names a Policy. This
// keeps the default honest: there is exactly one admission point and nothing
// is denied by a second, hidden check.
//
// TestAgentDefaultPolicyAllowsAll 固定：未设 WithPolicy 构建的 agent 放行全部作用。默认
// 即运行上下文安装的宽松策略；要限制的宿主显式给出 Policy。这使默认保持诚实：只有
// 一个准入点，没有任何东西被第二个隐藏检查拒绝。
func TestAgentDefaultPolicyAllowsAll(t *testing.T) {
	a := mustAgent(t, &recordingModel{})
	runCtx := a.newRunContext(a.cfg)
	p := runCtx.Policy()
	for _, e := range []admission.Effect{admission.EffectRead, admission.EffectWrite, admission.EffectExec} {
		if d := p.Decide(admission.Request{Effect: e, Resource: admission.NoResource{}}); d.Kind != admission.Allow {
			t.Fatalf("default agent must admit %s: %+v", e, d)
		}
	}
}

// TestAgentDerivesSamplerFromModel pins that an agent built with only
// WithModel exposes a working Sampler on its run context. Before, the host
// had to implement tools.Sampler itself and pass WithSampler — a second
// copy of the model it had already supplied — or the MCP sampling request
// was refused. The one model the agent holds is the one in-run collaborators
// call.
//
// TestAgentDerivesSamplerFromModel 固定：只以 WithModel 构建的 agent 在其运行上下文
// 上暴露可用的 Sampler。此前宿主必须自己实现 tools.Sampler 并传 WithSampler——
// 一份已经给出的模型的副本——否则 MCP sampling 请求被拒。agent 持有的唯一模型
// 就是运行内协作者调用的那个。
func TestAgentDerivesSamplerFromModel(t *testing.T) {
	m := &recordingModel{}
	a := mustAgent(t, m)
	runCtx := a.newRunContext(a.cfg)
	s := runCtx.Sampler()
	if s == nil {
		t.Fatal("Sampler() = nil for an agent built with only WithModel")
	}
	out, _, err := s.CallModel(context.Background(), runCtx, []*model.Message{model.NewUserMessage("q")})
	if err != nil {
		t.Fatalf("CallModel: %v", err)
	}
	if out == nil || out.Content != "done" {
		t.Fatalf("CallModel output = %+v, want the model's answer", out)
	}
	if len(m.snapshot()) != 1 {
		t.Fatalf("model Generate calls = %d, want 1", len(m.snapshot()))
	}
	if s.Name() != "recording" {
		t.Fatalf("Sampler.Name() = %q, want the model's name", s.Name())
	}
}

// TestApplyInputResolverReachesNextRunContext pins that a resolver set with
// Apply is the one the next turn's run context hands to RequestInput. The run
// context is built from one configuration snapshot per turn, so an unset
// resolver must stay the in-process default and a set one must arrive as is.
//
// TestApplyInputResolverReachesNextRunContext 固定：经 Apply 设置的 resolver 就是下一轮
// 运行环境交给 RequestInput 的那个。运行环境由每轮一份配置快照构建，故未设置的
// resolver 保持进程内默认，已设置的原样抵达。
func TestApplyInputResolverReachesNextRunContext(t *testing.T) {
	a := mustAgent(t, &recordingModel{})
	res := runctx.InputResolverFunc(func(context.Context, runctx.Run, event.PendingInput) (event.Inbound, error) {
		return event.Inbound{}, nil
	})
	if err := a.Apply(WithInputResolver(res)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	runCtx := a.newRunContext(a.cfg)
	req := event.PendingInput{RequestID: "r1"}
	in, err := runCtx.RequestInput(context.Background(), req)
	if err != nil {
		t.Fatalf("RequestInput: %v", err)
	}
	_ = in
	if _, pending := runCtx.Pending(); pending {
		t.Fatal("request still pending after the resolver answered")
	}
}

// TestApplyInstallsExtensionAtRuntime pins the one-extension-seam contract:
// the same WithExtension option that New takes is what Apply takes later.
// The tool becomes visible to the next turn with no other API.
//
// TestApplyInstallsExtensionAtRuntime 固定唯一扩展缝契约：New 接受的 WithExtension
// 正是 Apply 此后接受的同一选项。工具对下一轮可见，无需任何其他 API。
func TestApplyInstallsExtensionAtRuntime(t *testing.T) {
	a := mustAgent(t, &recordingModel{})
	later := extcontract.NewExtension("later", []tools.Callable{nameCallable{name: "later-tool"}}, nil)
	if err := a.Apply(WithExtension(later)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !hasTool(a, "later-tool") {
		t.Fatal("later-tool not visible after Apply")
	}
	// Re-applying the same extension is a no-op, not a duplicate install.
	if err := a.Apply(WithExtension(later)); err != nil {
		t.Fatalf("Apply again: %v", err)
	}
	n := 0
	for _, c := range a.Registry().List(context.Background()) {
		if c.Name() == "later-tool" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("later-tool registered %d times, want 1", n)
	}
}

// TestApplyRefusesConstructionFacts pins the per-field rule: a model, name or
// workspace change on a running agent is refused because it would invalidate
// the live session, while runtime state is accepted.
//
// TestApplyRefusesConstructionFacts 固定按字段的规则：运行中变更 model、name 或
// workspace 被拒绝（会使活会话失效），而运行时状态被接受。
func TestApplyRefusesConstructionFacts(t *testing.T) {
	a := mustAgent(t, &recordingModel{})
	cases := map[string]Option{
		"model":     WithModel(&recordingModel{}),
		"name":      WithName("other"),
		"workspace": WithWorkspace(mustOpenWorkspace(t)),
	}
	for field, opt := range cases {
		if err := a.Apply(opt); err == nil {
			t.Errorf("Apply(%s) must refuse a construction-fact change", field)
		}
	}
	if err := a.Apply(WithSystemPrompt("new charter"), WithMaxSteps(3), WithPolicy(admission.AllowAll{})); err != nil {
		t.Fatalf("Apply(runtime state) = %v, want nil", err)
	}
}

func hasTool(a *Agent, name string) bool {
	for _, c := range a.Registry().List(context.Background()) {
		if c.Name() == name {
			return true
		}
	}
	return false
}

// mustOpenWorkspace opens a throwaway sandbox for the tests that need one.
func mustOpenWorkspace(t *testing.T) workspace.Workspace {
	t.Helper()
	w, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatalf("workspace.Open: %v", err)
	}
	return w
}

// TestApplyConcurrentInstallsAll pins the reconcile-under-lock rule: two
// Apply calls racing from the same snapshot must not lose either install
// (the naive snapshot-then-commit drops the earlier one's extensions).
//
// TestApplyConcurrentInstallsAll 固定锁内对账规则：从同一快照出发竞争的两个 Apply
// 不得丢失任一安装（朴素的先快照后提交会丢掉前者的扩展）。
func TestApplyConcurrentInstallsAll(t *testing.T) {
	a := mustAgent(t, &recordingModel{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := fmt.Sprintf("racer-%d", i)
			ext := extcontract.NewExtension(name, []tools.Callable{nameCallable{name: name + "-tool"}}, nil)
			if err := a.Apply(WithExtension(ext)); err != nil {
				t.Errorf("Apply(%s): %v", name, err)
			}
		}(i)
	}
	wg.Wait()
	have := 0
	for _, c := range a.Registry().List(context.Background()) {
		if strings.HasPrefix(c.Name(), "racer-") {
			have++
		}
	}
	if have != 8 {
		t.Fatalf("registry holds %d racer tools, want 8 (lost installs)", have)
	}
}
