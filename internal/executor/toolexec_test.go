package executor

// Tests for the concurrent tool-execution mechanism (moved from the
// orchestration layer together with the mechanism itself). They pin the
// contract execTools depends on: error payloads stay valid JSON, panics and
// timeouts degrade to structured messages, ToolWithResult parts survive,
// and the concurrency cap holds.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-gocel/gocel/builtin/workspace"
	contract "github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext/callable"

	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/runctx"
	"github.com/go-gocel/gocel/protocol"
)

type execMockTool struct {
	name    string
	effects []protocol.Effect
	fn      func(ctx context.Context, args string) (string, error)
}

func (t *execMockTool) Name() string           { return t.name }
func (t *execMockTool) Description() string    { return "mock" }
func (t *execMockTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (t *execMockTool) Run(ctx context.Context, env contract.RunContext, args string) (string, error) {
	return t.fn(ctx, args)
}
func (t *execMockTool) Meta() protocol.ToolMeta {
	return protocol.ToolMeta{Kind: protocol.ToolKindFunction, Effects: t.effects}
}

type execRegistry struct {
	mu    sync.Mutex
	tools map[string]contract.Callable
}

func newExecRegistry(tools ...contract.Callable) *execRegistry {
	r := &execRegistry{tools: map[string]contract.Callable{}}
	for _, t := range tools {
		r.tools[t.Name()] = t
	}
	return r
}

func (r *execRegistry) List(context.Context) []contract.Callable {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]contract.Callable, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	return out
}
func (r *execRegistry) Get(_ context.Context, name string) contract.Callable {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tools[name]
}
func (r *execRegistry) Add(_ context.Context, t contract.Callable) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[t.Name()] = t
	return nil
}
func (r *execRegistry) Replace(_ context.Context, t contract.Callable) error {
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
func (r *execRegistry) Apply(_ context.Context, upsert []contract.Callable, remove []string) error {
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

func execCall(id, name string) *protocol.Call {
	return &protocol.Call{ID: id, Type: "function", Function: protocol.ToolCallFunction{Name: name, Arguments: "{}"}}
}

// execCtx builds a default run context (permissive policy) for tests that
// exercise execution mechanics rather than admission.
//
// execCtx 为测试执行机制（而非准入）的用例构建默认运行上下文（宽松策略）。
func execCtx() *runctx.RunContext {
	return runctx.New("s", "inv", "agent", nil, nil, nil, nil)
}

// TestExecToolsDeniesCallExceedingGrantedPolicy pins the kernel admission
// point: a call whose declared effects exceed the run's policy never reaches
// the tool.
func TestExecToolsDeniesCallExceedingGrantedPolicy(t *testing.T) {
	var ran atomic.Bool
	reg := newExecRegistry(&execMockTool{
		name:    "writer",
		effects: []protocol.Effect{protocol.EffectWrite},
		fn: func(context.Context, string) (string, error) {
			ran.Store(true)
			return "wrote", nil
		},
	})
	env := runctx.New("s", "inv", "agent", nil, nil, nil, nil, runctx.WithPolicy(readOnlyGrant{}))

	rt := New(nil, reg)
	msgs, _ := rt.ExecTools(context.Background(), env, []*protocol.Call{execCall("c1", "writer")})

	if ran.Load() {
		t.Fatal("a denied call must not reach the tool")
	}
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "not authorized") {
		t.Fatalf("messages = %+v, want a not-authorized error", msgs)
	}
}

// readOnlyGrant is a test Policy admitting only EffectRead.
type readOnlyGrant struct{}

func (readOnlyGrant) Decide(req protocol.Request) protocol.Decision {
	if req.Effect == protocol.EffectRead {
		return protocol.Decision{Kind: protocol.Allow}
	}
	return protocol.Decision{Kind: protocol.Deny, Reason: "read only"}
}

// extMockTool is an external-host callable carrying a host-declared provided
// set, to pin the provided half of admission.
type extMockTool struct {
	execMockTool
	provided protocol.EffectSet
}

func (t *extMockTool) Meta() protocol.ToolMeta {
	return protocol.ToolMeta{
		Kind:     protocol.ToolKindExternal,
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
			effects: []protocol.Effect{protocol.EffectExec},
			fn: func(context.Context, string) (string, error) {
				ran.Store(true)
				return "ran", nil
			},
		},
		provided: protocol.NewEffectSet(protocol.EffectRead),
	})

	rt := New(nil, reg)
	msgs, _ := rt.ExecTools(context.Background(), runctx.New("s", "inv", "agent", nil, nil, nil, nil), []*protocol.Call{execCall("c1", "runner")})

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

	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{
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

	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{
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

	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{execCall("1", "boom")}, reg)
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
	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{nil}, newExecRegistry())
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
	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{execCall("1", "boom")}, nil)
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

	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{execCall("1", "panic")}, reg)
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
func (t *emittingTool) Meta() protocol.ToolMeta {
	return protocol.ToolMeta{Kind: protocol.ToolKindFunction}
}
func (t *emittingTool) Run(ctx context.Context, env contract.RunContext, _ string) (string, error) {
	if env != nil {
		env.Emit(ctx, protocol.StyledOutputFrame(t.chunk+":1", protocol.StyleToolOutput))
		env.Emit(ctx, protocol.StyledOutputFrame(t.chunk+":2", protocol.StyleToolOutput))
	}
	return "ok", nil
}

// TestExecToolsStampsToolCallIDOnOutput proves every tool-output frame a
// tool emits through the runtime carries the executing call's identity, so a
// consumer can attribute it — the root of parallel-output crossing.
func TestExecToolsStampsToolCallIDOnOutput(t *testing.T) {
	ch := channel.New()
	env := runctx.New("s", "inv", "agent", nil, nil, ch, nil)
	rt := New(nil, newExecRegistry(&emittingTool{name: "emit", chunk: "chunk"}))
	ctx := context.Background()

	rt.ExecTools(ctx, env, []*protocol.Call{execCall("call-1", "emit")})

	frames := collect(t, ch, 2)
	if len(frames) != 2 {
		t.Fatalf("got %d frames, want 2", len(frames))
	}
	for i, fr := range frames {
		if fr.Kind != protocol.FrameOutput || fr.Style != protocol.StyleToolOutput {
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
	env := runctx.New("s", "inv", "agent", nil, nil, ch, nil)
	rt := New(nil, newExecRegistry(
		&emittingTool{name: "tool-a", chunk: "tool-a"},
		&emittingTool{name: "tool-b", chunk: "tool-b"},
	))
	ctx := context.Background()

	rt.ExecTools(ctx, env, []*protocol.Call{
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
func (t *execMultimodalTool) Meta() protocol.ToolMeta {
	return protocol.ToolMeta{Kind: protocol.ToolKindFunction}
}
func (t *execMultimodalTool) Run(context.Context, contract.RunContext, string) (string, error) {
	return "[screenshot:shot_1]", nil
}
func (t *execMultimodalTool) RunResult(context.Context, contract.RunContext, string) (string, []protocol.ContentPart, error) {
	return "[screenshot:shot_1]", []protocol.ContentPart{
		protocol.NewImageDataPart("iVBORw0KGgo=", "image/png", "auto"),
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

	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{
		execCall("c1", "shot"), execCall("c2", "txt"),
	}, reg)

	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	shot := results[0].Message
	if shot.Role != protocol.RoleTool {
		t.Fatalf("shot role = %s, want tool", shot.Role)
	}
	if got := len(shot.ContentParts); got != 1 {
		t.Fatalf("shot parts = %d, want 1", got)
	}
	if shot.ContentParts[0].Type != protocol.ContentTypeImageData {
		t.Fatalf("shot part type = %s, want image_data", shot.ContentParts[0].Type)
	}
	if plain := results[1].Message; len(plain.ContentParts) != 0 || plain.Content != "plain" {
		t.Fatalf("plain message = %+v, want text-only path unchanged", plain)
	}
}

// TestExecToolsConcurrentResults_ToolNotFound keeps the batch self-contained:
// a missing tool yields a structured error message, not a hole in the list.
func TestExecToolsConcurrentResults_ToolNotFound(t *testing.T) {
	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{execCall("c1", "missing")}, newExecRegistry())
	if len(results) != 1 || !strings.Contains(results[0].Message.Content, "tool not found") {
		t.Fatalf("results = %+v, want tool-not-found payload", results)
	}
}

// TestExecToolsConcurrentResults_Empty: no calls, no work.
func TestExecToolsConcurrentResults_Empty(t *testing.T) {
	if results := execToolsConcurrentResults(context.Background(), execCtx(), nil, newExecRegistry()); results != nil {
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

	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{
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
	msg := protocol.NewToolMessage("x", "c1", "t")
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
	results := execToolsConcurrentResults(context.Background(), execCtx(), []*protocol.Call{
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
func collect(t *testing.T, ch contract.Channel, n int) []*protocol.Frame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var out []*protocol.Frame
	for fr := range ch.Events(ctx) {
		out = append(out, fr)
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
		func(ctx context.Context, env contract.RunContext, a writerArgs) (string, error) {
			ran++
			return "wrote", nil
		},
		callable.WithEffect(protocol.EffectWrite, callable.PathFromArg("path")),
		callable.WithName("writer"),
	)
	policy := contract.Within{Scope: protocol.Scope{Paths: []protocol.Path{protocol.Path(root)}}}
	rt := New(nil, newExecRegistry(tool))

	call := func(path string) {
		args, _ := json.Marshal(map[string]string{"path": path, "content": "x"})
		tc := &protocol.Call{ID: "c", Type: "function", Function: protocol.ToolCallFunction{Name: "writer", Arguments: string(args)}}
		_, _ = rt.ExecTools(context.Background(), runctx.New("s", "i", "a", ws, nil, nil, nil, runctx.WithPolicy(policy)), []*protocol.Call{tc})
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
		func(ctx context.Context, env contract.RunContext) (string, error) {
			ran++
			return "ok", nil
		},
		callable.WithEffects(protocol.EffectWrite),
		callable.WithName("toucher"),
	)
	ask := contract.Rules{List: []protocol.Rule{{Effect: protocol.EffectWrite, Decision: protocol.Ask, Reason: "confirm"}}}

	run := func(reply string) {
		res := contract.InputResolverFunc(func(ctx context.Context, runCtx contract.RunContext, req protocol.PendingInput) (protocol.Inbound, error) {
			if req.Kind != contract.ApprovalKind {
				t.Fatalf("pending kind = %q, want approval", req.Kind)
			}
			return protocol.Inbound{Kind: protocol.InboundApproval, Content: reply}, nil
		})
		_, _ = New(nil, newExecRegistry(tool)).ExecTools(context.Background(),
			runctx.New("s", "i", "a", nil, nil, nil, nil, runctx.WithPolicy(ask), runctx.WithInputResolver(res)),
			[]*protocol.Call{execCall("c", "toucher")})
	}

	run(contract.InboundApprovalApprove)
	if ran != 1 {
		t.Fatalf("approved call did not run; ran=%d", ran)
	}
	run(contract.InboundApprovalReject)
	if ran != 1 {
		t.Fatalf("refused call ran; ran=%d", ran)
	}
}

// TestExecTools_AskSuspendsRun pins that an Ask whose resolver suspends the
// run reaches ExecTools' error return as ErrInputSuspended. Before, only
// StopError was surfaced from the batch; the suspension stayed folded into a
// per-call result and the kernel never saw it, so a parked run ended instead.
//
// TestExecTools_AskSuspendsRun 固定：resolver 挂起运行的 Ask 以 ErrInputSuspended
// 抵达 ExecTools 的错误返回。此前批次只浮出 StopError；挂起被折进单次调用结果，内核
// 从未看见它，于是本该停驻的运行结束了。
func TestExecTools_AskSuspendsRun(t *testing.T) {
	tool := callable.MustNew("w", func(ctx context.Context, e contract.RunContext) (string, error) { return "ok", nil },
		callable.WithName("w"), callable.WithEffects(protocol.EffectWrite))
	ask := contract.Rules{List: []protocol.Rule{{Effect: protocol.EffectWrite, Decision: protocol.Ask}}}
	res := contract.InputResolverFunc(func(context.Context, contract.RunContext, protocol.PendingInput) (protocol.Inbound, error) {
		return protocol.Inbound{}, contract.ErrInputSuspended
	})
	_, err := New(nil, newExecRegistry(tool)).ExecTools(context.Background(),
		runctx.New("s", "i", "a", nil, nil, nil, nil, runctx.WithPolicy(ask), runctx.WithInputResolver(res)),
		[]*protocol.Call{{ID: "c", Type: "function", Function: protocol.ToolCallFunction{Name: "w", Arguments: "{}"}}})
	if !errors.Is(err, contract.ErrInputSuspended) {
		t.Fatalf("ExecTools err = %v, want ErrInputSuspended", err)
	}
}
