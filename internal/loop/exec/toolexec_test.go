package exec

// Tests for the concurrent tool-execution mechanism (moved from the
// orchestration layer together with the mechanism itself). They pin the
// contract execTools depends on: error payloads stay valid JSON, panics and
// timeouts degrade to structured messages, ToolWithResult parts survive,
// and the concurrency cap holds.

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/hitl"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/model"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gocel/gocel/internal/toolexec/callable"
	"github.com/go-gocel/gocel/workspace"

	"github.com/go-gocel/gocel/channel"
)

type execMockTool struct {
	name    string
	effects []admission.Effect
	fn      func(ctx context.Context, args string) (string, error)
}

func (t *execMockTool) Name() string           { return t.name }
func (t *execMockTool) Description() string    { return "mock" }
func (t *execMockTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (t *execMockTool) Run(ctx context.Context, env extension.Run, args string) (string, error) {
	return t.fn(ctx, args)
}
func (t *execMockTool) Meta() extension.ToolMeta {
	return extension.ToolMeta{Kind: extension.ToolKindFunction, Effects: t.effects}
}

type execRegistry struct {
	mu    sync.Mutex
	tools map[string]extension.Callable
}

func newExecRegistry(callables ...extension.Callable) *execRegistry {
	r := &execRegistry{tools: map[string]extension.Callable{}}
	for _, t := range callables {
		r.tools[t.Name()] = t
	}
	return r
}

func (r *execRegistry) List(context.Context) []extension.Callable {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]extension.Callable, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	return out
}
func (r *execRegistry) Get(_ context.Context, name string) extension.Callable {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tools[name]
}
func (r *execRegistry) Add(_ context.Context, t extension.Callable) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[t.Name()] = t
	return nil
}
func (r *execRegistry) Replace(_ context.Context, t extension.Callable) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[t.Name()] = t
	return nil
}
func (r *execRegistry) Remove(_ context.Context, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tools, name)
	return nil
}
func (r *execRegistry) Apply(_ context.Context, upsert []extension.Callable, remove []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, name := range remove {
		delete(r.tools, name)
	}
	for _, t := range upsert {
		r.tools[t.Name()] = t
	}
	return nil
}
func (r *execRegistry) SchemaTokens() int { return 0 }

func execCall(id, name string) *model.Call {
	return &model.Call{ID: id, Type: "function", Function: model.ToolCallFunction{Name: name, Arguments: "{}"}}
}

// toolExecCtx builds a default run context (permissive policy) for tests that
// exercise execution mechanics rather than admission.
//
// toolExecCtx 为测试执行机制（而非准入）的用例构建默认运行上下文（宽松策略）。
func toolExecCtx() runctx.RunContext {
	return runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "inv", RunPath: "agent"})
}

// TestExecToolsDeniesCallExceedingGrantedPolicy pins the kernel admission
// point: a call whose declared effects exceed the run's policy never reaches
// the tool.
func TestExecToolsDeniesCallExceedingGrantedPolicy(t *testing.T) {
	var ran atomic.Bool
	reg := newExecRegistry(&execMockTool{
		name:    "writer",
		effects: []admission.Effect{admission.EffectWrite},
		fn: func(context.Context, string) (string, error) {
			ran.Store(true)
			return "wrote", nil
		},
	})
	env := runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "inv", RunPath: "agent"}, runctx.WithPolicy(readOnlyGrant{}))

	rt := NewExecutor(nil, reg)
	msgs, _ := rt.ExecTools(context.Background(), env, []*model.Call{execCall("c1", "writer")})

	if ran.Load() {
		t.Fatal("a denied call must not reach the tool")
	}
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "not authorized") {
		t.Fatalf("messages = %+v, want a not-authorized error", msgs)
	}
}

// readOnlyGrant is a test Policy admitting only EffectRead.
type readOnlyGrant struct{}

func (readOnlyGrant) Decide(req admission.Request) admission.Decision {
	if req.Effect == admission.EffectRead {
		return admission.Decision{Kind: admission.Allow}
	}
	return admission.Decision{Kind: admission.Deny, Reason: "read only"}
}

// extMockTool is an external-host callable carrying a host-declared provided
// set, to pin the provided half of admission.
type extMockTool struct {
	execMockTool
	provided admission.EffectSet
}

func (t *extMockTool) Meta() extension.ToolMeta {
	return extension.ToolMeta{
		Kind:     extension.ToolKindExternal,
		Effects:  t.effects,
		Provided: t.provided,
	}
}

// TestExecToolsDeniesCallBeyondProvided: even a fully granted run cannot
// exercise an effect the host does not physically provide.
func TestExecToolsDeniesCallBeyondProvided(t *testing.T) {
	var ran atomic.Bool
	reg := newExecRegistry(&extMockTool{
		execMockTool: execMockTool{
			name:    "runner",
			effects: []admission.Effect{admission.EffectExec},
			fn: func(context.Context, string) (string, error) {
				ran.Store(true)
				return "ran", nil
			},
		},
		provided: admission.NewEffectSet(admission.EffectRead),
	})

	rt := NewExecutor(nil, reg)
	msgs, _ := rt.ExecTools(context.Background(), runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "inv", RunPath: "agent"}), []*model.Call{execCall("c1", "runner")})

	if ran.Load() {
		t.Fatal("a call beyond host provided must not reach the tool")
	}
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "not authorized") {
		t.Fatalf("messages = %+v, want a not-authorized error", msgs)
	}
}
func TestExecToolsConcurrentResults(t *testing.T) {
	reg := newExecRegistry(
		&execMockTool{name: "ok", fn: func(context.Context, string) (string, error) { return "done", nil }},
		&execMockTool{name: "fail", fn: func(context.Context, string) (string, error) { return "", errors.New("boom") }},
	)

	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{
		execCall("c1", "ok"), execCall("c2", "fail"),
	}, reg)

	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].Err != nil || results[0].Message == nil || results[0].Message.Content != "done" {
		t.Fatalf("ok call: err=%v msg=%v", results[0].Err, results[0].Message)
	}
	if results[1].Err == nil || !strings.Contains(results[1].Message.Content, "boom") {
		t.Fatalf("fail call: err=%v msg=%v", results[1].Err, results[1].Message)
	}
}

// TestExecToolsConcurrentResults_CallTimeout: a tool with a declared budget
// times out with a structured TOOL_TIMEOUT error, while tools without a
// budget run under the batch context alone.
func TestExecToolsConcurrentResults_CallTimeout(t *testing.T) {
	reg := newExecRegistry(
		&execMockTool{name: "slow", fn: func(ctx context.Context, _ string) (string, error) {
			<-ctx.Done() // cooperative: observes the deadline
			return "", ctx.Err()
		}},
		&execMockTool{name: "fast", fn: func(context.Context, string) (string, error) { return "fast-done", nil }},
	)

	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{
		execCall("c1", "slow"), execCall("c2", "fast"),
	}, reg, withCallTimeout(func(name string) time.Duration {
		if name == "slow" {
			return 50 * time.Millisecond
		}
		return 0
	}))

	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].Err == nil || !errors.Is(results[0].Err, context.DeadlineExceeded) {
		t.Fatalf("slow call err = %v, want deadline exceeded", results[0].Err)
	}
	if !strings.Contains(results[0].Message.Content, "TOOL_TIMEOUT") {
		t.Fatalf("slow call message = %q, want TOOL_TIMEOUT code", results[0].Message.Content)
	}
	if results[1].Err != nil || results[1].Message.Content != "fast-done" {
		t.Fatalf("fast call = %+v, want success", results[1])
	}
}

// TestExecToolsConcurrentResults_ErrorPayloadValidJSON: error text with
// quotes/newlines must not produce invalid JSON fed back to the model (C6).
func TestExecToolsConcurrentResults_ErrorPayloadValidJSON(t *testing.T) {
	reg := newExecRegistry(&execMockTool{name: "boom", fn: func(context.Context, string) (string, error) {
		return "", errors.New("boom \"quoted\" and \nnewline")
	}})

	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{execCall("1", "boom")}, reg)
	if len(results) != 1 || results[0].Message == nil {
		t.Fatalf("expected 1 result message")
	}
	var v map[string]string
	if err := json.Unmarshal([]byte(results[0].Message.Content), &v); err != nil {
		t.Fatalf("error payload is not valid JSON: %v\ncontent: %s", err, results[0].Message.Content)
	}
	if !strings.Contains(v["error"], "quoted") {
		t.Fatalf("error payload missing text: %v", v)
	}
}

// TestExecToolsConcurrentResults_NilToolCallNoPanic: a nil element must not
// crash the batch.
func TestExecToolsConcurrentResults_NilToolCallNoPanic(t *testing.T) {
	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{nil}, newExecRegistry())
	if len(results) != 1 || results[0].Message == nil {
		t.Fatalf("expected 1 error result for nil tool call")
	}
	var v map[string]string
	if err := json.Unmarshal([]byte(results[0].Message.Content), &v); err != nil {
		t.Fatalf("nil-call payload is not valid JSON: %v", err)
	}
}

// TestExecToolsConcurrentResults_NilRegistryNoPanic: a nil registry must
// not panic — each call degrades to an error payload.
func TestExecToolsConcurrentResults_NilRegistryNoPanic(t *testing.T) {
	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{execCall("1", "boom")}, nil)
	if len(results) != 1 || results[0].Message == nil {
		t.Fatalf("expected 1 error result for nil registry")
	}
	if results[0].Err == nil {
		t.Fatalf("nil registry must surface an error")
	}
}

// TestExecToolsConcurrentResults_PanickingToolBecomesError: a tool that
// panics must degrade to an error payload message, never crash the host (C3).
func TestExecToolsConcurrentResults_PanickingToolBecomesError(t *testing.T) {
	reg := newExecRegistry(&execMockTool{name: "panic", fn: func(context.Context, string) (string, error) {
		panic("tool bug")
	}})

	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{execCall("1", "panic")}, reg)
	if len(results) != 1 || results[0].Message == nil {
		t.Fatalf("expected 1 result message")
	}
	if results[0].Err == nil || !strings.Contains(results[0].Err.Error(), "panicked") {
		t.Fatalf("err = %v, want a panic error", results[0].Err)
	}
	var v map[string]string
	if err := json.Unmarshal([]byte(results[0].Message.Content), &v); err != nil {
		t.Fatalf("panic payload is not valid JSON: %v", err)
	}
}

// emittingTool publishes tool-output frames through the runtime emitter
// exactly like shell/grep/find do, then returns a normal result. It is the
// regression double for output attribution under parallel execution.
type emittingTool struct {
	name  string
	chunk string
}

func (t *emittingTool) Name() string           { return t.name }
func (t *emittingTool) Description() string    { return "emitting" }
func (t *emittingTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (t *emittingTool) Meta() extension.ToolMeta {
	return extension.ToolMeta{Kind: extension.ToolKindFunction}
}
func (t *emittingTool) Run(ctx context.Context, env extension.Run, _ string) (string, error) {
	if env != nil {
		env.Emit(ctx, event.StyledOutputFrame(t.chunk+":1", event.StyleToolOutput))
		env.Emit(ctx, event.StyledOutputFrame(t.chunk+":2", event.StyleToolOutput))
	}
	return "ok", nil
}

// TestExecToolsStampsToolCallIDOnOutput proves every tool-output frame a
// tool emits through the runtime carries the executing call's identity, so a
// consumer can attribute it — the root of parallel-output crossing.
func TestExecToolsStampsToolCallIDOnOutput(t *testing.T) {
	ch := channel.New()
	env := runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "inv", RunPath: "agent", Channel: ch})
	rt := NewExecutor(nil, newExecRegistry(&emittingTool{name: "emit", chunk: "chunk"}))
	ctx := context.Background()

	rt.ExecTools(ctx, env, []*model.Call{execCall("call-1", "emit")})

	frames := collect(t, ch, 2)
	if len(frames) != 2 {
		t.Fatalf("got %d frames, want 2", len(frames))
	}
	for i, fr := range frames {
		if fr.Kind != event.FrameOutput || fr.Style != event.StyleToolOutput {
			t.Fatalf("frame %d = kind %v style %v, want tool-output", i, fr.Kind, fr.Style)
		}
		if fr.ToolCallID != "call-1" {
			t.Fatalf("frame %d ToolCallID = %q, want call-1", i, fr.ToolCallID)
		}
		if fr.ToolName != "emit" {
			t.Fatalf("frame %d ToolName = %q, want emit", i, fr.ToolName)
		}
	}
}

// TestExecToolsParallelOutputAttribution proves two tools running in
// parallel cannot steal each other's output: every emitted frame stays bound
// to its own tool call id and name.
func TestExecToolsParallelOutputAttribution(t *testing.T) {
	ch := channel.New()
	env := runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "inv", RunPath: "agent", Channel: ch})
	rt := NewExecutor(nil, newExecRegistry(
		&emittingTool{name: "tool-a", chunk: "tool-a"},
		&emittingTool{name: "tool-b", chunk: "tool-b"},
	))
	ctx := context.Background()

	rt.ExecTools(ctx, env, []*model.Call{
		execCall("call-A", "tool-a"), execCall("call-B", "tool-b"),
	})

	madefor := map[string]string{"call-A": "tool-a", "call-B": "tool-b"}
	frames := collect(t, ch, 4)
	if len(frames) != 4 {
		t.Fatalf("got %d frames, want 4", len(frames))
	}
	for i, fr := range frames {
		want, ok := madefor[fr.ToolCallID]
		if !ok {
			t.Fatalf("frame %d ToolCallID = %q, want one of call-A/call-B", i, fr.ToolCallID)
		}
		if fr.ToolName != want {
			t.Fatalf("frame %d ToolName = %q, want %q", i, fr.ToolName, want)
		}
		if !strings.HasPrefix(fr.Content, want+":") {
			t.Fatalf("frame %d content %q attributed to %q — output crossed calls", i, fr.Content, fr.ToolCallID)
		}
	}
}

// execMultimodalTool implements Tool and the optional
// WithResult capability: its result carries an image part.
type execMultimodalTool struct{ name string }

func (t *execMultimodalTool) Name() string           { return t.name }
func (t *execMultimodalTool) Description() string    { return "multimodal" }
func (t *execMultimodalTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (t *execMultimodalTool) Meta() extension.ToolMeta {
	return extension.ToolMeta{Kind: extension.ToolKindFunction}
}
func (t *execMultimodalTool) Run(context.Context, extension.Run, string) (string, error) {
	return "[screenshot:shot_1]", nil
}
func (t *execMultimodalTool) RunResult(context.Context, extension.Run, string) (string, []model.ContentPart, error) {
	return "[screenshot:shot_1]", []model.ContentPart{
		model.NewImageDataPart("iVBORw0KGgo=", "image/png", "auto"),
	}, nil
}

// TestExecToolsConcurrentResults_ToolWithResult verifies that a tool
// implementing ToolWithResult carries its multimodal parts onto the tool
// message, while a text-only tool stays unchanged.
func TestExecToolsConcurrentResults_ToolWithResult(t *testing.T) {
	reg := newExecRegistry(
		&execMultimodalTool{name: "shot"},
		&execMockTool{name: "txt", fn: func(context.Context, string) (string, error) { return "plain", nil }},
	)

	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{
		execCall("c1", "shot"), execCall("c2", "txt"),
	}, reg)

	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	shot := results[0].Message
	if shot.Role != model.RoleTool {
		t.Fatalf("shot role = %s, want tool", shot.Role)
	}
	if got := len(shot.ContentParts); got != 1 {
		t.Fatalf("shot parts = %d, want 1", got)
	}
	if shot.ContentParts[0].Type != model.ContentTypeImageData {
		t.Fatalf("shot part type = %s, want image_data", shot.ContentParts[0].Type)
	}
	if plain := results[1].Message; len(plain.ContentParts) != 0 || plain.Content != "plain" {
		t.Fatalf("plain message = %+v, want text-only path unchanged", plain)
	}
}

// TestExecToolsConcurrentResults_ToolNotFound keeps the batch self-contained:
// a missing tool yields a structured error message, not a hole in the list.
func TestExecToolsConcurrentResults_ToolNotFound(t *testing.T) {
	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{execCall("c1", "missing")}, newExecRegistry())
	if len(results) != 1 || !strings.Contains(results[0].Message.Content, "tool not found") {
		t.Fatalf("results = %+v, want tool-not-found payload", results)
	}
}

// TestExecToolsConcurrentResults_Empty: no calls, no work.
func TestExecToolsConcurrentResults_Empty(t *testing.T) {
	if results := execToolsConcurrentResults(context.Background(), toolExecCtx(), nil, newExecRegistry()); results != nil {
		t.Fatal("expected nil for empty calls")
	}
}

// TestExecToolsConcurrentResults_ConcurrencyLimit: withToolConcurrency caps
// in-flight executions.
func TestExecToolsConcurrentResults_ConcurrencyLimit(t *testing.T) {
	var concurrent, maxConcurrent atomic.Int32
	tracking := func(name string) *execMockTool {
		return &execMockTool{name: name, fn: func(context.Context, string) (string, error) {
			n := concurrent.Add(1)
			for {
				m := maxConcurrent.Load()
				if n <= m || maxConcurrent.CompareAndSwap(m, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			concurrent.Add(-1)
			return "ok", nil
		}}
	}
	reg := newExecRegistry(tracking("t1"), tracking("t2"), tracking("t3"))

	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{
		execCall("c1", "t1"), execCall("c2", "t2"), execCall("c3", "t3"),
	}, reg, withToolConcurrency(2))

	if len(results) != 3 {
		t.Fatalf("got %d results, want 3", len(results))
	}
	if maxConcurrent.Load() > 2 {
		t.Fatalf("maxConcurrent = %d, want <= 2", maxConcurrent.Load())
	}
}

// TestToolResultMessages_Flatten guards the message-list projection: a call
// that did not commit (nil message, e.g. a suspended call) is dropped so the
// conversation never carries a bogus result for it.
func TestToolResultMessages_Flatten(t *testing.T) {
	msg := model.NewToolMessage("x", "c1", "t")
	msgs := toolResultMessages([]toolExecResult{{Message: msg}, {Message: nil}})
	if len(msgs) != 1 || msgs[0] != msg {
		t.Fatalf("flatten broken: %+v", msgs)
	}
}

// TestConcurrencyLimit pins the worker-count cap helper directly: a positive
// limit below the batch size wins; zero/negative or a limit above the batch
// leaves every call concurrent.
//
// TestConcurrencyLimit 直接固定工作协程上限辅助：正且小于批次规模的上限生效；
// 零/负或高于批次规模的上限使全部调用并发。
func TestConcurrencyLimit(t *testing.T) {
	cases := []struct{ total, limit, want int }{
		{3, 0, 3}, {3, -1, 3}, {3, 2, 2}, {3, 5, 3}, {0, 2, 0},
	}
	for _, c := range cases {
		if got := concurrencyLimit(c.total, c.limit); got != c.want {
			t.Errorf("concurrencyLimit(%d,%d) = %d, want %d", c.total, c.limit, got, c.want)
		}
	}
}

// TestExecToolsConcurrentResults_ErrorKeepsCallIdentity pins that a structured
// error result still carries the failing call's identity, so a consumer can
// attribute an error payload to the call that produced it — the same identity
// contract successful output honors.
//
// TestExecToolsConcurrentResults_ErrorKeepsCallIdentity 固定结构化错误结果仍携带
// 失败调用的身份，使消费方能把错误载荷归属到产生它的调用——与成功输出遵守同一
// 身份契约。
func TestExecToolsConcurrentResults_ErrorKeepsCallIdentity(t *testing.T) {
	reg := newExecRegistry(
		&execMockTool{name: "fail", fn: func(context.Context, string) (string, error) {
			return "", errors.New("boom")
		}},
		&execMockTool{name: "panic", fn: func(context.Context, string) (string, error) {
			panic("bug")
		}},
	)
	results := execToolsConcurrentResults(context.Background(), toolExecCtx(), []*model.Call{
		execCall("call-fail", "fail"),
		execCall("call-panic", "panic"),
		execCall("call-missing", "missing"),
	}, reg)

	want := map[string]string{
		"call-fail":    "fail",
		"call-panic":   "panic",
		"call-missing": "missing",
	}
	for _, r := range results {
		if r.Message == nil {
			t.Fatalf("nil message in %+v", r)
		}
		if want[r.Message.ToolCallID] != r.Message.ToolName {
			t.Fatalf("identity = (%q,%q), want one of %v", r.Message.ToolCallID, r.Message.ToolName, want)
		}
	}
}

// collect gathers frames from a fresh iterator until n are seen or ctx expires.
// It mirrors the channel package's own test helper; tests in this package may
// not reach into another package's test files.
//
// collect 从新的迭代器收集帧，直到收够 n 个或 ctx 超时。它对应 channel 包自有的
// 测试辅助；本包测试不得伸手进其他包的测试文件。
func collect(t *testing.T, ch channel.Channel, n int) []*event.Frame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var out []*event.Frame
	for ev := range ch.Events(ctx) {
		if fr, ok := ev.Payload.(*event.Frame); ok {
			out = append(out, fr)
		}
		if len(out) >= n {
			break
		}
	}
	return out
}

// TestExecTools_ScopeJudgesResource pins the access model end to end: a tool
// that declares a resource resolver is judged on effect AND resource. A
// Within{workspace} policy admits a write inside the workspace and refuses
// one outside it, though both are the same effect on the same tool.
//
// TestExecTools_ScopeJudgesResource 端到端固定访问模型：声明了资源解析器的工具按
// 作用与资源一并裁判。Within{workspace} 放行工作区内的写，拒绝工作区外的写——尽管
// 两者是同一工具的同一作用。
func TestExecTools_ScopeJudgesResource(t *testing.T) {
	root := t.TempDir()
	ws, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	type writerArgs struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	tool := callable.MustNew("writer",
		func(ctx context.Context, env extension.Run, a writerArgs) (string, error) {
			ran++
			return "wrote", nil
		},
		callable.WithEffect(admission.EffectWrite, callable.PathFromArg("path")),
		callable.WithName("writer"),
	)
	policy := admission.Within{Scope: admission.Scope{Paths: []admission.Path{admission.Path(root)}}}
	rt := NewExecutor(nil, newExecRegistry(tool))

	call := func(path string) {
		args, _ := json.Marshal(map[string]string{"path": path, "content": "x"})
		tc := &model.Call{ID: "c", Type: "function", Function: model.ToolCallFunction{Name: "writer", Arguments: string(args)}}
		_, _ = rt.ExecTools(context.Background(), runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "i", RunPath: "a", Workspace: ws}, runctx.WithPolicy(policy)), []*model.Call{tc})
	}

	call(filepath.Join(root, "in.txt"))
	if ran != 1 {
		t.Fatalf("write inside workspace refused; ran=%d", ran)
	}
	call(filepath.Join(root, "..", "outside.txt"))
	if ran != 1 {
		t.Fatalf("write outside workspace ran; ran=%d", ran)
	}
}

// TestExecTools_AskPausesForHuman pins the Ask verdict: the engine routes it
// through RequestInput, an "approve" reply admits the call and the tool runs,
// any other reply refuses it.
//
// TestExecTools_AskPausesForHuman 固定 Ask 裁决：引擎经 RequestInput 路由，
// "approve" 回复放行使工具运行，其他回复拒绝。
func TestExecTools_AskPausesForHuman(t *testing.T) {
	ran := 0
	tool := callable.MustNew("toucher",
		func(ctx context.Context, env extension.Run) (string, error) {
			ran++
			return "ok", nil
		},
		callable.WithEffects(admission.EffectWrite),
		callable.WithName("toucher"),
	)
	ask := admission.Rules{List: []admission.Rule{{Effect: admission.EffectWrite, Decision: admission.Ask, Reason: "confirm"}}}

	run := func(reply string) {
		res := hitl.InputResolverFunc(func(ctx context.Context, runCtx hitl.Run, req event.PendingInput) (event.Inbound, error) {
			if req.Kind != ApprovalKind {
				t.Fatalf("pending kind = %q, want approval", req.Kind)
			}
			return event.Inbound{Kind: event.InboundApproval, Content: reply}, nil
		})
		_, _ = NewExecutor(nil, newExecRegistry(tool)).ExecTools(context.Background(),
			runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "i", RunPath: "a"}, runctx.WithPolicy(ask), runctx.WithInputResolver(res)),
			[]*model.Call{execCall("c", "toucher")})
	}

	run(InboundApprovalApprove)
	if ran != 1 {
		t.Fatalf("approved call did not run; ran=%d", ran)
	}
	run(InboundApprovalReject)
	if ran != 1 {
		t.Fatalf("refused call ran; ran=%d", ran)
	}
}

// TestExecTools_AskSuspendsRun pins that an Ask whose resolver suspends the
// run reaches ExecTools' error return as runctx.ErrInputSuspended. Before, only
// StopError was surfaced from the batch; the suspension stayed folded into a
// per-call result and the kernel never saw it, so a parked run ended instead.
//
// TestExecTools_AskSuspendsRun 固定：resolver 挂起运行的 Ask 以 runctx.ErrInputSuspended
// 抵达 ExecTools 的错误返回。此前批次只浮出 StopError；挂起被折进单次调用结果，内核
// 从未看见它，于是本该停驻的运行结束了。
func TestExecTools_AskSuspendsRun(t *testing.T) {
	tool := callable.MustNew("w", func(ctx context.Context, e extension.Run) (string, error) { return "ok", nil },
		callable.WithName("w"), callable.WithEffects(admission.EffectWrite))
	ask := admission.Rules{List: []admission.Rule{{Effect: admission.EffectWrite, Decision: admission.Ask}}}
	res := hitl.InputResolverFunc(func(context.Context, hitl.Run, event.PendingInput) (event.Inbound, error) {
		return event.Inbound{}, runctx.ErrInputSuspended
	})
	_, err := NewExecutor(nil, newExecRegistry(tool)).ExecTools(context.Background(),
		runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "i", RunPath: "a"}, runctx.WithPolicy(ask), runctx.WithInputResolver(res)),
		[]*model.Call{{ID: "c", Type: "function", Function: model.ToolCallFunction{Name: "w", Arguments: "{}"}}})
	if !errors.Is(err, runctx.ErrInputSuspended) {
		t.Fatalf("ExecTools err = %v, want runctx.ErrInputSuspended", err)
	}
}

// TestExecTools_PassesTheCallArgumentsToTheTool pins that a call's arguments
// reach the tool: with no human edit the call's own arguments run the tool,
// never empty ones.
//
// TestExecTools_PassesTheCallArgumentsToTheTool 固定调用的参数送达工具：无人改动时以调用
// 自身的参数运行工具，绝非空参数。
func TestExecTools_PassesTheCallArgumentsToTheTool(t *testing.T) {
	var got atomic.Value
	tool := &execMockTool{name: "echo", fn: func(_ context.Context, args string) (string, error) {
		got.Store(args)
		return "ok", nil
	}}
	rt := NewExecutor(nil, newExecRegistry(tool))
	rc := runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "i", RunPath: "a"}, runctx.WithPolicy(admission.AllowAll{}))
	_, err := rt.ExecTools(context.Background(), rc, []*model.Call{
		{ID: "c1", Type: "function", Function: model.ToolCallFunction{Name: "echo", Arguments: `{"path":"a.txt"}`}},
	})
	if err != nil {
		t.Fatalf("ExecTools: %v", err)
	}
	if v, _ := got.Load().(string); v != `{"path":"a.txt"}` {
		t.Fatalf("tool args = %q, want the call's own arguments", v)
	}
}

// TestExecTools_RunsTheToolWithTheModifiedArguments pins the executor side of
// the approval contract: arguments a human edited while approving reach the
// tool verbatim — including through the empty-sentinel-free Admit return.
//
// TestExecTools_RunsTheToolWithTheModifiedArguments 固定审批契约的执行器一侧：人在批准时
// 改过的参数原样送达工具——即使该参数会撞上旧的空串哨兵。
func TestExecTools_RunsTheToolWithTheModifiedArguments(t *testing.T) {
	var got atomic.Value
	tool := &execMockTool{name: "echo", effects: []admission.Effect{admission.EffectWrite},
		fn: func(_ context.Context, args string) (string, error) {
			got.Store(args)
			return "ok", nil
		}}
	ask := admission.Rules{List: []admission.Rule{{Effect: admission.EffectWrite, Decision: admission.Ask}}}
	res := hitl.InputResolverFunc(func(_ context.Context, _ hitl.Run, req event.PendingInput) (event.Inbound, error) {
		if req.Kind != ApprovalKind {
			t.Fatalf("pending kind = %q, want approval", req.Kind)
		}
		return event.Inbound{Kind: event.InboundApproval, Content: InboundApprovalModified,
			Meta: map[string]any{ApprovalModifiedArgs: `""`}}, nil
	})
	rt := NewExecutor(nil, newExecRegistry(tool))
	rc := runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "i", RunPath: "a"}, runctx.WithPolicy(ask), runctx.WithInputResolver(res))
	_, err := rt.ExecTools(context.Background(), rc, []*model.Call{
		{ID: "c1", Type: "function", Function: model.ToolCallFunction{Name: "echo", Arguments: `{"path":"a.txt"}`}},
	})
	if err != nil {
		t.Fatalf("ExecTools: %v", err)
	}
	if v, _ := got.Load().(string); v != `""` {
		t.Fatalf("tool args = %q, want the human's edited arguments", v)
	}
}
