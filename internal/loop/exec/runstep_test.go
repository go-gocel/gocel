package exec

import (
	"context"
	"errors"
	"fmt"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/registry"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/model"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-gocel/gocel/channel"
)

// execCtx builds a default run context (permissive policy) for tests that
// exercise execution mechanics rather than admission.
//
// execCtx 为测试执行机制（而非准入）的用例构建默认运行上下文（宽松策略）。
func execCtx() runctx.RunContext {
	return runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "inv", RunPath: "agent"})
}

// flakyTool fails its first `fails` calls, then succeeds. It is the double
// for tool-retry modules built on the interceptor chain.
type flakyTool struct {
	name  string
	fails int32
	calls atomic.Int32
}

func (t *flakyTool) Name() string           { return t.name }
func (t *flakyTool) Description() string    { return "flaky test tool" }
func (t *flakyTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (t *flakyTool) Meta() extension.ToolMeta {
	return extension.ToolMeta{Kind: extension.ToolKindFunction}
}
func (t *flakyTool) Run(ctx context.Context, env extension.Run, argsJSON string) (string, error) {
	n := t.calls.Add(1)
	if n <= t.fails {
		return "", fmt.Errorf("boom attempt %d", n)
	}
	return fmt.Sprintf("ok attempt %d", n), nil
}

// TestExecTools_Interceptor covers tool-call decoration through the
// interceptor chain: the kernel performs exactly one attempt; retry lives in
// an interceptor.
func TestExecTools_Interceptor(t *testing.T) {
	newRT := func(tl extension.Callable, ints ...extension.Interceptor) *Executor {
		reg := registry.NewRegistry([]extension.Callable{tl})
		rt := NewExecutor(&mockModel{}, reg)
		for _, fn := range ints {
			rt.OnInterceptor(fn)
		}
		return rt
	}
	exec := func(rt *Executor) *model.Message {
		msgs, _ := rt.ExecTools(context.Background(), execCtx(), []*model.Call{
			{ID: "c1", Type: "function", Function: model.ToolCallFunction{Name: "flaky", Arguments: "{}"}},
		})
		if len(msgs) != 1 {
			t.Fatalf("got %d messages, want 1", len(msgs))
		}
		return msgs[0]
	}

	retryOnce := func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		res, err := next(ctx, call)
		if err != nil {
			return next(ctx, call)
		}
		return res, err
	}

	t.Run("interceptor sees the stamped call envelope", func(t *testing.T) {
		tl := &flakyTool{name: "flaky", fails: 0}
		var got *extension.Call
		capture := func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
			got = call
			return next(ctx, call)
		}
		_ = exec(newRT(tl, capture))
		if got == nil || got.Kind != extension.CallKindTool || got.Name != "flaky" || got.ID != "c1" {
			t.Fatalf("call envelope = %+v", got)
		}
		if got.InvocationID != "inv" || got.AgentName != "agent" {
			t.Fatalf("identity not stamped: %+v", got)
		}
	})

	t.Run("kernel alone does not retry", func(t *testing.T) {
		tl := &flakyTool{name: "flaky", fails: 1}
		msg := exec(newRT(tl))
		if tl.calls.Load() != 1 {
			t.Fatalf("tool called %d times, want 1", tl.calls.Load())
		}
		if !strings.Contains(msg.Content, "boom attempt 1") {
			t.Fatalf("content = %q, want original failure", msg.Content)
		}
	})

	t.Run("interceptor implements retry", func(t *testing.T) {
		tl := &flakyTool{name: "flaky", fails: 1}
		msg := exec(newRT(tl, retryOnce))
		if tl.calls.Load() != 2 {
			t.Fatalf("tool called %d times, want 2", tl.calls.Load())
		}
		if !strings.Contains(msg.Content, "ok attempt 2") {
			t.Fatalf("content = %q, want successful retry", msg.Content)
		}
	})

	t.Run("interceptor can short-circuit", func(t *testing.T) {
		tl := &flakyTool{name: "flaky", fails: 0}
		deny := func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
			return &extension.CallResult{Content: "denied"}, nil
		}
		msg := exec(newRT(tl, deny))
		if tl.calls.Load() != 0 {
			t.Fatalf("tool called %d times, want 0", tl.calls.Load())
		}
		if msg.Content != "denied" {
			t.Fatalf("content = %q, want canned result", msg.Content)
		}
	})
}

// noopBody is a step body that records it ran and passes info through.
func noopBody(called *bool) func(context.Context, *ports.StepInfo) (context.Context, *ports.StepInfo, error) {
	return func(ctx context.Context, info *ports.StepInfo) (context.Context, *ports.StepInfo, error) {
		*called = true
		return ctx, info, nil
	}
}

// stepTestCtx builds a RunContext bound to a fresh Memory channel so RunStep's
// lifecycle frames can be observed.
func stepTestCtx(t *testing.T) (runctx.RunContext, channel.Channel) {
	t.Helper()
	ch := channel.New()
	t.Cleanup(func() { _ = ch.Close() })
	env := runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "inv", RunPath: "agent", Channel: ch})
	return env, ch
}

// replay drains a channel's replay ring synchronously by iterating with an
// already-canceled context (buffered frames are yielded before ctx is polled).
func replay(ch channel.Channel) []*event.Frame {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out []*event.Frame
	for ev := range ch.Events(ctx) {
		if fr, ok := ev.Payload.(*event.Frame); ok {
			out = append(out, fr)
		}
	}
	return out
}

func marks(frames []*event.Frame) []event.MarkKind {
	out := make([]event.MarkKind, 0, len(frames))
	for _, f := range frames {
		out = append(out, f.Mark)
	}
	return out
}

// TestRunStep_EmitsStartAndEndAroundBody verifies the lifecycle frames bracket
// the body in order, carrying the step payload.
func TestRunStep_EmitsStartAndEndAroundBody(t *testing.T) {
	rt := NewExecutor(&mockModel{}, nil)
	env, ch := stepTestCtx(t)
	var bodyCalled bool
	_, info, err := rt.RunStep(context.Background(), env, &ports.StepInfo{StepIndex: 2, MaxSteps: 5, AgentName: "agent"}, noopBody(&bodyCalled))
	if err != nil || !bodyCalled || info == nil {
		t.Fatalf("RunStep = (err=%v, body=%v, info=%v)", err, bodyCalled, info)
	}
	frames := replay(ch)
	if len(frames) != 2 || frames[0].Mark != event.MarkStepStart || frames[1].Mark != event.MarkStepEnd {
		t.Fatalf("marks = %v, want [step_start step_end]", marks(frames))
	}
	if frames[0].Meta["step_index"] != 2 || frames[0].Meta["max_steps"] != 5 {
		t.Fatalf("step_start meta = %v", frames[0].Meta)
	}
	if frames[0].Invocation != "inv" {
		t.Fatalf("step_start invocation = %q, want inv", frames[0].Invocation)
	}
}

// TestRunStep_InjectsStepCursor verifies the step index reaches a Call
// interceptor fired from the body.
func TestRunStep_InjectsStepCursor(t *testing.T) {
	rt := NewExecutor(&mockModel{}, nil)
	env, _ := stepTestCtx(t)
	seen := -99
	rt.OnInterceptor(func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		if call.Kind == extension.CallKindModel {
			seen = call.StepIndex
		}
		return next(ctx, call)
	})
	_, _, err := rt.RunStep(context.Background(), env, &ports.StepInfo{StepIndex: 3}, func(ctx context.Context, info *ports.StepInfo) (context.Context, *ports.StepInfo, error) {
		if _, _, err := rt.CallModel(ctx, env, []*model.Message{model.NewUserMessage("hi")}); err != nil {
			return ctx, info, err
		}
		return ctx, info, nil
	})
	if err != nil {
		t.Fatalf("RunStep: %v", err)
	}
	if seen != 3 {
		t.Fatalf("interceptor saw StepIndex=%d, want 3", seen)
	}
}

// TestRunStep_EmitsEndOnBodyError verifies step_end is still observed when the
// body fails, and the body error is returned.
func TestRunStep_EmitsEndOnBodyError(t *testing.T) {
	rt := NewExecutor(&mockModel{}, nil)
	env, ch := stepTestCtx(t)
	bodyErr := errors.New("body boom")
	_, _, err := rt.RunStep(context.Background(), env, &ports.StepInfo{StepIndex: 0},
		func(ctx context.Context, info *ports.StepInfo) (context.Context, *ports.StepInfo, error) {
			return ctx, info, bodyErr
		})
	if !errors.Is(err, bodyErr) {
		t.Fatalf("err = %v, want body error", err)
	}
	if got := marks(replay(ch)); len(got) != 2 || got[1] != event.MarkStepEnd {
		t.Fatalf("marks = %v, want [step_start step_end]", got)
	}
}

// TestRunStep_EmitsEndOnBodyPanic verifies step_end is observed before a body
// panic propagates (engine bugs are not swallowed).
func TestRunStep_EmitsEndOnBodyPanic(t *testing.T) {
	rt := NewExecutor(&mockModel{}, nil)
	env, ch := stepTestCtx(t)
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic from body")
			}
			if got := marks(replay(ch)); len(got) != 2 || got[1] != event.MarkStepEnd {
				t.Fatalf("marks = %v, want [step_start step_end]", got)
			}
		}()
		rt.RunStep(context.Background(), env, &ports.StepInfo{StepIndex: 0},
			func(ctx context.Context, info *ports.StepInfo) (context.Context, *ports.StepInfo, error) {
				panic("body panic")
			})
	}()
}

// TestCallModel_InterceptorSeesAndRewrites verifies a model interceptor gets
// the stamped Call envelope and can rewrite the result the caller observes.
func TestCallModel_InterceptorSeesAndRewrites(t *testing.T) {
	rt := NewExecutor(&mockModel{}, nil)
	var got *extension.Call
	rewrite := func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		got = call
		res, err := next(ctx, call)
		if err != nil {
			return nil, err
		}
		res.Message = model.NewAssistantMessage("rewritten")
		return res, nil
	}
	rt.OnInterceptor(rewrite)

	resp, _, err := rt.CallModel(context.Background(), execCtx(), []*model.Message{model.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("CallModel: %v", err)
	}
	if got == nil || got.Kind != extension.CallKindModel || len(got.Messages) != 1 {
		t.Fatalf("call envelope = %+v", got)
	}
	if resp == nil || resp.Content != "rewritten" {
		t.Fatalf("resp = %+v, want rewritten", resp)
	}
}

// TestCallModelStream_InterceptorSeesStreamingFlag verifies a streaming model
// call is discriminated by the envelope and the reader flows back through the
// chain.
func TestCallModelStream_InterceptorSeesStreamingFlag(t *testing.T) {
	rt := NewExecutor(&mockModel{}, nil)
	var sawStreaming bool
	passthrough := func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		sawStreaming = call.Streaming
		return next(ctx, call)
	}
	rt.OnInterceptor(passthrough)

	reader, err := rt.CallModelStream(context.Background(), execCtx(), []*model.Message{model.NewUserMessage("hi")})
	if err != nil {
		t.Fatalf("CallModelStream: %v", err)
	}
	if !sawStreaming {
		t.Fatal("interceptor did not see Streaming=true")
	}
	if reader == nil {
		t.Fatal("nil reader returned")
	}
}

// denyAllPolicy admits nothing; it forces admission to deny.
type denyAllPolicy struct{}

func (denyAllPolicy) Decide(admission.Request) admission.Decision {
	return admission.Decision{Kind: admission.Deny, Reason: "denied by test"}
}

// TestExecTools_InterceptorSeesCallBeforeAdmission pins the chain boundary: the
// interceptor wraps admission, so a policy interceptor observes every call —
// including one the Policy will deny — yet cannot bypass admission, because
// the terminal always asks the Policy first.
func TestExecTools_InterceptorSeesCallBeforeAdmission(t *testing.T) {
	reg := registry.NewRegistry([]extension.Callable{&flakyTool{name: "flaky"}})
	var saw *extension.Call
	observe := func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		saw = call
		return next(ctx, call)
	}
	rt := NewExecutor(&mockModel{}, reg)
	rt.OnInterceptor(observe)
	restricted := runctx.NewRunContext(runctx.Params{SessionID: "s", Invocation: "inv", RunPath: "agent"},
		runctx.WithPolicy(denyAllPolicy{}))

	msgs, _ := rt.ExecTools(context.Background(), restricted, []*model.Call{
		{ID: "c1", Type: "function", Function: model.ToolCallFunction{Name: "flaky", Arguments: "{}"}},
	})
	if saw == nil || saw.Kind != extension.CallKindTool || saw.Name != "flaky" {
		t.Fatalf("interceptor did not see the call pre-admission: %+v", saw)
	}
	if len(msgs) != 1 || !strings.Contains(msgs[0].Content, "not authorized") {
		t.Fatalf("admission not enforced after interception: %v", msgs)
	}
}
