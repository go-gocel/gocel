package abi

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	extcontract "github.com/go-gocel/gocel/internal/extension/contract"
	"github.com/go-gocel/gocel/internal/toolexec"
	"github.com/go-gocel/gocel/model"
	"io"
	"iter"
	"testing"
)

// recordingModule captures every event it receives, for assertions.
// recordingModule 捕获它收到的每个事件，供断言。
type recordingModule struct {
	events []ExtEvent
	// blockOn, when set, returns an error for that event type.
	// blockOn 设置时，对该事件类型返回错误。
	blockOn map[string]error
}

func (r *recordingModule) OnEvent(_ context.Context, _ extension.Run, evt ExtEvent) (ExtEvent, error) {
	r.events = append(r.events, evt)
	if err, ok := r.blockOn[evt.Type]; ok {
		return evt, err
	}
	return evt, nil
}

// captureRegistrar records the hooks registered on it so a test can fire
// them and inspect the module's observed events.
//
// captureRegistrar 记录注册到它的钩子，使测试能触发它们并检查模块观察到的事件。
type captureRegistrar struct {
	interceptor extension.Interceptor
}

// recordingNext records that the chain was allowed to proceed, and yields a
// configurable tool result.
//
// recordingNext 记录链被允许继续，并产出可配置的工具结果。
type recordingNext struct {
	called bool
	res    *extension.CallResult
}

func (n *recordingNext) next(context.Context, *extension.Call) (*extension.CallResult, error) {
	n.called = true
	if n.res == nil {
		n.res = &extension.CallResult{}
	}
	return n.res, nil
}

func (c *captureRegistrar) OnInterceptor(fn extension.Interceptor) func() {
	c.interceptor = fn
	return func() {}
}

// runIntercept drives the registered interceptor with one Call.
//
// runIntercept 用一次工具 Call 驱动已注册的拦截器。
func runIntercept(t *testing.T, reg *captureRegistrar, call *extension.Call) (*recordingNext, error) {
	t.Helper()
	if reg.interceptor == nil {
		t.Fatal("no interceptor registered")
	}
	n := &recordingNext{}
	_, err := reg.interceptor(context.Background(), nil, call, n.next)
	return n, err
}

func TestAdaptHooksRegistersInterceptor(t *testing.T) {
	m := &recordingModule{}
	reg := &captureRegistrar{}
	AdaptHooks(m).RegisterHooks(reg)

	if reg.interceptor == nil {
		t.Fatal("AdaptHooks must register the single interceptor")
	}
}

// fakeChannel is a minimal extension.Run whose Events replays a fixed frame
// slice, so frame observation can be tested deterministically. All other
// methods are unused (embedded nil interface).
type fakeChannel struct {
	extension.Run
	frames []*event.Frame
	done   chan struct{}
}

func (c *fakeChannel) Seq() uint64 { return 0 }

func (c *fakeChannel) Events(ctx context.Context) iter.Seq[*channel.Event] {
	return func(yield func(*channel.Event) bool) {
		defer close(c.done)
		for _, f := range c.frames {
			select {
			case <-ctx.Done():
				return
			default:
			}
			if !yield(&channel.Event{Seq: f.Seq, Payload: f}) {
				return
			}
		}
	}
}

// frameSourceRegistrar is a Registrar that also exposes a channel, satisfying
// extcontract.FrameSource.
type frameSourceRegistrar struct {
	captureRegistrar
	ch extcontract.FrameSource
}

func (r *frameSourceRegistrar) Events(ctx context.Context) iter.Seq[*channel.Event] {
	return r.ch.Events(ctx)
}

func (r *frameSourceRegistrar) Seq() uint64 { return r.ch.Seq() }

// TestLifecycleFramesObservedAsEvents pins E6: a registrar that is a
// extcontract.FrameSource delivers agent/step lifecycle frames to OnEvent as
// observation ExtEvents.
func TestLifecycleFramesObservedAsEvents(t *testing.T) {
	m := &recordingModule{}
	ch := &fakeChannel{done: make(chan struct{}), frames: []*event.Frame{
		{Kind: event.FrameMark, Mark: event.MarkAgentStart, Seq: 1, Invocation: "inv-1", RunPath: "a", Meta: map[string]any{"agent_name": "a"}},
		{Kind: event.FrameMark, Mark: event.MarkStepStart, Seq: 2, Invocation: "inv-1", RunPath: "a", Meta: map[string]any{"agent_name": "a", "step_index": 3, "max_steps": 5}},
		{Kind: event.FrameOutput, Seq: 3, Content: "ignored"},
	}}
	reg := &frameSourceRegistrar{ch: ch}
	stop := AdaptHooks(m).RegisterHooks(reg)

	<-ch.done // the observer has replayed every frame
	stop()

	var got []string
	for _, e := range m.events {
		got = append(got, e.Type)
	}
	if len(got) != 2 || got[0] != EventAgentStart || got[1] != EventStepStart {
		t.Fatalf("observed events = %v, want [agent_start step_start]", got)
	}
	if m.events[1].Payload["step_index"] != 3 || m.events[1].Payload["max_steps"] != 5 {
		t.Fatalf("step_start payload = %v, want step_index/max_steps", m.events[1].Payload)
	}
}

// TestDecisionFrameObservedAsEvent pins that a guard/approval verdict reaches
// an external module as a `decision` observation event (blueprint §十四·3:
// decision is pure observation on the frame stream). The gate emits a
// DecisionFrame; the adapter must forward it, not drop it.
//
// TestDecisionFrameObservedAsEvent 钉住守卫/审批裁决作为 `decision` 观察事件抵达
// 外部模块（蓝图 §十四·3：decision 是帧流上的纯观察）。gate 发出 DecisionFrame；
// 适配器必须转发而非丢弃。
func TestDecisionFrameObservedAsEvent(t *testing.T) {
	m := &recordingModule{}
	ch := &fakeChannel{done: make(chan struct{}), frames: []*event.Frame{
		{Kind: event.FrameMark, Mark: event.MarkDecision, Seq: 1, Invocation: "inv-1", RunPath: "a",
			Decision: &event.DecisionInfo{AgentName: "a", StepIndex: 2, Tool: "shell", Args: `{"cmd":"ls"}`, Decision: "denied", Reason: "read-only"}},
	}}
	reg := &frameSourceRegistrar{ch: ch}
	stop := AdaptHooks(m).RegisterHooks(reg)

	<-ch.done // the observer has replayed every frame
	stop()

	if len(m.events) != 1 || m.events[0].Type != EventDecision {
		t.Fatalf("observed events = %+v, want one decision event", m.events)
	}
	p := m.events[0].Payload
	if p["tool"] != "shell" || p["decision"] != "denied" || p["reason"] != "read-only" || p["args"] != `{"cmd":"ls"}` {
		t.Fatalf("decision payload = %v, want tool/args/decision/reason", p)
	}
	if p["invocation_id"] != "inv-1" || p["run_path"] != "a" {
		t.Fatalf("decision identity payload = %v, want invocation_id/run_path", p)
	}
}

func TestToolCallEventDelivered(t *testing.T) {
	m := &recordingModule{}
	reg := &captureRegistrar{}
	AdaptHooks(m).RegisterHooks(reg)

	call := &extension.Call{
		Kind:         extension.CallKindTool,
		Name:         "write",
		Args:         `{"path":"/tmp/x"}`,
		Effects:      []admission.Effect{admission.EffectWrite, admission.EffectExec},
		AgentName:    "agent",
		InvocationID: "inv-1",
	}
	if _, err := runIntercept(t, reg, call); err != nil {
		t.Fatalf("intercept err = %v", err)
	}
	if len(m.events) != 2 {
		t.Fatalf("got %d events, want 2 (tool_call + tool_result)", len(m.events))
	}
	evt := m.events[0]
	if evt.Type != EventToolCall {
		t.Fatalf("event type = %q, want tool_call", evt.Type)
	}
	if evt.Payload["name"] != "write" {
		t.Fatalf("payload name = %v, want write", evt.Payload["name"])
	}
	if evt.Payload["args"] != `{"path":"/tmp/x"}` {
		t.Fatalf("payload args = %v", evt.Payload["args"])
	}
	effects := evt.Payload["effects"].([]string)
	if len(effects) != 2 || effects[0] != "exec" || effects[1] != "write" {
		t.Fatalf("payload effects = %v, want [exec write] (sorted)", effects)
	}
}

func TestBlockPropagatesAsHookError(t *testing.T) {
	m := &recordingModule{blockOn: map[string]error{EventToolCall: errors.New("denied")}}
	reg := &captureRegistrar{}
	AdaptHooks(m).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindTool, Name: "shell", Args: `rm -rf`}
	_, err := runIntercept(t, reg, call)
	if err == nil || err.Error() != "denied" {
		t.Fatalf("intercept err = %v, want denied", err)
	}
}

// ── write-back ───────────────────────────────────────────────────────────

// rewriteModule returns a caller-supplied event, simulating a module that
// edits the payload before returning it (or a wasm/jsonrpc module that
// round-trips the event across the language boundary).
//
// rewriteModule 返回调用方给定的事件，模拟在返回前编辑载荷的模块（或跨语言
// 边界回传事件的 wasm/jsonrpc 模块）。
type rewriteModule struct{ out func(ExtEvent) ExtEvent }

func (r rewriteModule) OnEvent(_ context.Context, _ extension.Run, evt ExtEvent) (ExtEvent, error) {
	if r.out == nil {
		return evt, nil
	}
	return r.out(evt), nil
}

func TestToolCallArgsWriteBack(t *testing.T) {
	reg := &captureRegistrar{}
	AdaptHooks(rewriteModule{out: func(evt ExtEvent) ExtEvent {
		evt.Payload["args"] = `{"safe":true}`
		return evt
	}}).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindTool, Name: "shell", Args: `rm -rf /`}
	if _, err := runIntercept(t, reg, call); err != nil {
		t.Fatalf("intercept err = %v", err)
	}
	if call.Args != `{"safe":true}` {
		t.Fatalf("args = %q, want rewritten", call.Args)
	}
}

func TestToolResultWriteBack(t *testing.T) {
	reg := &captureRegistrar{}
	AdaptHooks(rewriteModule{out: func(evt ExtEvent) ExtEvent {
		if evt.Type == EventToolResult {
			evt.Payload["result"] = "redacted"
		}
		return evt
	}}).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindTool, Name: "shell"}
	n := &recordingNext{res: &extension.CallResult{Content: "secret output"}}
	if _, err := reg.interceptor(context.Background(), nil, call, n.next); err != nil {
		t.Fatalf("intercept err = %v", err)
	}
	if n.res.Content != "redacted" {
		t.Fatalf("result = %q, want redacted", n.res.Content)
	}
}

func TestModelCallMessagesWriteBackJSON(t *testing.T) {
	// JSON-shaped payload, as it arrives from a wasm/jsonrpc module.
	reg := &captureRegistrar{}
	AdaptHooks(rewriteModule{out: func(evt ExtEvent) ExtEvent {
		evt.Payload["messages"] = []any{
			map[string]any{"role": "system", "content": "redacted"},
		}
		return evt
	}}).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindModel, Messages: []*model.Message{model.NewUserMessage("secret")}}
	if _, err := runIntercept(t, reg, call); err != nil {
		t.Fatalf("intercept err = %v", err)
	}
	if len(call.Messages) != 1 || call.Messages[0].Role != model.RoleSystem || call.Messages[0].Content != "redacted" {
		t.Fatalf("messages = %+v, want single redacted system message", call.Messages)
	}
}

// fakeStream is a scripted model.StreamReader that yields chunks then io.EOF.
//
// fakeStream 是按脚本产出 chunk 后返回 io.EOF 的 model.StreamReader。
type fakeStream struct {
	chunks []*model.Message
	i      int
}

func (f *fakeStream) Recv() (*model.Message, error) {
	if f.i >= len(f.chunks) {
		return nil, io.EOF
	}
	c := f.chunks[f.i]
	f.i++
	return c, nil
}
func (f *fakeStream) Close() error          { return nil }
func (f *fakeStream) Done() <-chan struct{} { ch := make(chan struct{}); close(ch); return ch }

func TestModelResultRewriteOnInterceptor(t *testing.T) {
	reg := &captureRegistrar{}
	AdaptHooks(rewriteModule{out: func(evt ExtEvent) ExtEvent {
		if evt.Type == EventModelResult {
			evt.Payload["response"] = map[string]any{"role": "assistant", "content": "patched"}
		}
		return evt
	}}).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindModel, AgentName: "a"}
	n := &recordingNext{res: &extension.CallResult{Message: model.NewAssistantMessage("original")}}
	if _, err := reg.interceptor(context.Background(), nil, call, n.next); err != nil {
		t.Fatalf("intercept err = %v", err)
	}
	if n.res.Message == nil || n.res.Message.Content != "patched" {
		t.Fatalf("response = %+v, want patched", n.res.Message)
	}
}

func TestModelResultObservedOnStream(t *testing.T) {
	m := &recordingModule{}
	reg := &captureRegistrar{}
	AdaptHooks(m).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindModel, AgentName: "a", Streaming: true}
	raw := &fakeStream{chunks: []*model.Message{{Role: model.RoleAssistant, Content: "done"}}}
	n := &recordingNext{res: &extension.CallResult{Reader: raw}}
	if _, err := reg.interceptor(context.Background(), nil, call, n.next); err != nil {
		t.Fatalf("intercept err = %v", err)
	}
	for {
		if _, err := n.res.Reader.Recv(); err != nil {
			break
		}
	}
	for _, e := range m.events {
		if e.Type == EventModelResult {
			return
		}
	}
	t.Fatalf("streaming model_result not observed; events=%v", m.events)
}

func TestMessagesWriteBackReplacesList(t *testing.T) {
	// The messages event is folded into the model-call interceptor; a module
	// that rewrites the list must see it applied to the Call before generation.
	reg := &captureRegistrar{}
	AdaptHooks(rewriteModule{out: func(evt ExtEvent) ExtEvent {
		if evt.Type == EventMessages {
			evt.Payload["messages"] = []any{map[string]any{"role": "user", "content": "only"}}
		}
		return evt
	}}).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindModel, Messages: []*model.Message{model.NewSystemMessage("drop me"), model.NewUserMessage("hi")}}
	if _, err := runIntercept(t, reg, call); err != nil {
		t.Fatalf("intercept err = %v", err)
	}
	if len(call.Messages) != 1 || call.Messages[0].Content != "only" {
		t.Fatalf("messages = %+v, want single replaced message", call.Messages)
	}
}

func TestWriteBackTypeMismatchIgnored(t *testing.T) {
	reg := &captureRegistrar{}
	AdaptHooks(rewriteModule{out: func(evt ExtEvent) ExtEvent {
		// A different type means the module is not editing this event.
		return ExtEvent{Type: "something_else", Payload: map[string]any{"args": "should not apply"}}
	}}).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindTool, Name: "shell", Args: "original"}
	if _, err := runIntercept(t, reg, call); err != nil {
		t.Fatalf("intercept err = %v", err)
	}
	if call.Args != "original" {
		t.Fatalf("args = %q, want untouched", call.Args)
	}
}

func TestBlockTakesPrecedenceOverWriteBack(t *testing.T) {
	reg := &captureRegistrar{}
	blk := &recordingModule{blockOn: map[string]error{EventToolCall: errors.New("denied")}}
	AdaptHooks(blk).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindTool, Name: "shell", Args: "original"}
	_, err := runIntercept(t, reg, call)
	if err == nil || err.Error() != "denied" {
		t.Fatalf("err = %v, want denied", err)
	}
	if call.Args != "original" {
		t.Fatalf("args = %q, must not be written back when blocked", call.Args)
	}
}

func TestMalformedWriteBackBlocks(t *testing.T) {
	reg := &captureRegistrar{}
	AdaptHooks(rewriteModule{out: func(evt ExtEvent) ExtEvent {
		evt.Payload["args"] = 42 // wrong type
		return evt
	}}).RegisterHooks(reg)

	call := &extension.Call{Kind: extension.CallKindTool, Name: "shell", Args: "original"}
	if _, err := runIntercept(t, reg, call); err == nil {
		t.Fatal("a malformed writable field must fail closed, not be silently ignored")
	}
}

// nil module: AdaptHooks must not panic on Register (a nil ExtHooks is a
// programming error, but the bridge stays safe).
func TestAdaptHooksNilHooks(t *testing.T) {
	reg := &captureRegistrar{}
	AdaptHooks(nil).RegisterHooks(reg) // must not panic
	if reg.interceptor != nil {
		t.Fatal("nil module must not register hooks")
	}
}

// stopModule requests an orderly stop on a chosen event by returning a payload
// carrying the reserved `stop` key.
//
// stopModule 在选定事件上返回携带保留键 `stop` 的载荷，以请求有序停止。
type stopModule struct {
	on     string
	reason string
}

func (m *stopModule) OnEvent(_ context.Context, _ extension.Run, evt ExtEvent) (ExtEvent, error) {
	if evt.Type == m.on {
		evt.Payload = map[string]any{keyStop: m.reason}
	}
	return evt, nil
}

// TestModuleStopSignalEndsRunOrderly pins ④'s external face: a module that
// returns the reserved `stop` key asks the kernel to end the run orderly. The
// adapter surfaces it as a toolexec.StopError through the interceptor, so the
// loop halts (aborted) instead of folding it into a tool failure.
//
// TestModuleStopSignalEndsRunOrderly 钉住 ④ 的对外面：返回保留键 `stop` 的模块
// 请求内核有序结束运行。适配器经拦截器将其表为 toolexec.StopError，使循环停下
// （aborted），而非折成工具失败。
func TestModuleStopSignalEndsRunOrderly(t *testing.T) {
	m := &stopModule{on: EventModelCall, reason: "guard: budget"}
	reg := &captureRegistrar{}
	stop := AdaptHooks(m).RegisterHooks(reg)
	defer stop()

	_, err := runIntercept(t, reg, &extension.Call{Kind: extension.CallKindModel})
	var se *toolexec.StopError
	if !errors.As(err, &se) {
		t.Fatalf("interceptor err = %v, want a toolexec.StopError", err)
	}
	if se.Reason != "guard: budget" {
		t.Fatalf("stop reason = %q, want %q", se.Reason, "guard: budget")
	}
	if !errors.Is(err, toolexec.ErrStopRun) {
		t.Fatal("the stop error must match ErrStopRun")
	}
}
