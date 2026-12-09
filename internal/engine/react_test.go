package engine

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	contract "github.com/go-gocel/gocel/contract"
	internalchannel "github.com/go-gocel/gocel/internal/channel"
	internalexecutor "github.com/go-gocel/gocel/internal/executor"
	internalregistry "github.com/go-gocel/gocel/internal/registry"
	"github.com/go-gocel/gocel/internal/runctx"
	internalrunctx "github.com/go-gocel/gocel/internal/runctx"
	"github.com/go-gocel/gocel/protocol"
)

// memConversation is a minimal engine.Conversation for loop tests.
type memConversation struct {
	mu   sync.Mutex
	msgs []*protocol.Message
}

func newMemConversation() *memConversation { return &memConversation{} }

// SetSystemPrompt is a no-op: engine tests commit the system prompt through the
// regular message list, and memConversation applies no budget policy.
//
// SetSystemPrompt 是空操作：引擎测试通过常规消息列表提交系统提示词，memConversation
// 不应用预算策略。
func (*memConversation) SetSystemPrompt(string) {}

func (c *memConversation) Compact(context.Context) {}

func (c *memConversation) Context(context.Context) []*protocol.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*protocol.Message(nil), c.msgs...)
}

func (c *memConversation) Append(msgs ...*protocol.Message) {
	c.mu.Lock()
	c.msgs = append(c.msgs, msgs...)
	c.mu.Unlock()
}

// sliceStreamReader serves a fixed chunk sequence, then io.EOF.
type sliceStreamReader struct {
	chunks []*protocol.Message
	i      int
	done   chan struct{}
	closed bool
}

func (r *sliceStreamReader) Recv() (*protocol.Message, error) {
	if r.i >= len(r.chunks) {
		return nil, io.EOF
	}
	c := r.chunks[r.i]
	r.i++
	return c, nil
}

func (r *sliceStreamReader) Close() error {
	if !r.closed {
		r.closed = true
		close(r.done)
	}
	return nil
}

func (r *sliceStreamReader) Done() <-chan struct{} { return r.done }

func newSliceStreamReader(chunks ...*protocol.Message) *sliceStreamReader {
	return &sliceStreamReader{chunks: chunks, done: make(chan struct{})}
}

// streamModel is a ChatModel whose Stream returns a usage-bearing reader.
type streamModel struct {
	usage *protocol.TokenUsage
}

func (m *streamModel) CountTokens(_ context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (int, error) {
	return 0, nil
}

func (m *streamModel) Generate(_ context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	return nil, nil, errors.New("streamModel: Generate not expected")
}

func (m *streamModel) Stream(_ context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (protocol.StreamReader, error) {
	// Deliver text chunks, then a final usage-only chunk via Meta[MetaUsage]
	// (the gocel-llms producer convention).
	chunks := []*protocol.Message{
		{Role: protocol.RoleAssistant, Content: "hello "},
		{Role: protocol.RoleAssistant, Content: "world"},
	}
	if m.usage != nil {
		chunks = append(chunks, &protocol.Message{
			Role: protocol.RoleAssistant,
			Meta: map[string]any{protocol.MetaUsage: m.usage},
		})
	}
	return newSliceStreamReader(chunks...), nil
}

// TestReact_StreamUsageAccumulated verifies that token usage reported by a
// streaming provider through Message.Meta[MetaUsage] reaches the final
// Result.TokenUsage (previously lost — review item 5's root cause).
func TestReact_StreamUsageAccumulated(t *testing.T) {
	model := &streamModel{usage: &protocol.TokenUsage{
		PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30,
	}}
	rt := internalexecutor.New(model, internalregistry.New(nil))
	eng := New()

	res := eng.Run(context.Background(), nil, rt, &contract.KernelInput{
		AgentName:    "t",
		Conversation: newMemConversation(),
		Input:        []*protocol.Message{protocol.NewUserMessage("go")},
		StreamMode:   true,
	})

	if res.Err != nil {
		t.Fatalf("Run err = %v", res.Err)
	}
	if res.TokenUsage == nil {
		t.Fatal("Result.TokenUsage is nil; streaming usage was dropped")
	}
	if res.TokenUsage.TotalTokens != 30 || res.TokenUsage.PromptTokens != 10 || res.TokenUsage.CompletionTokens != 20 {
		t.Fatalf("TokenUsage = %+v, want {10 20 30}", res.TokenUsage)
	}
}

// TestReact_EmitsThroughRunContext pins D3: kernel events leave through the
// per-run RunContext's Emit (stamped with run identity), not a separate
// emitter port.
func TestReact_EmitsThroughRunContext(t *testing.T) {
	model := &streamModel{}
	rt := internalexecutor.New(model, internalregistry.New(nil))
	ch := internalchannel.New()
	runCtx := internalrunctx.New("sess", "inv-1", "agent", nil, nil, ch, nil)
	eng := New()

	res := eng.Run(context.Background(), runCtx, rt, &contract.KernelInput{
		AgentName:    "t",
		Conversation: newMemConversation(),
		Input:        []*protocol.Message{protocol.NewUserMessage("go")},
		StreamMode:   true,
	})
	if res.Err != nil {
		t.Fatalf("Run err = %v", res.Err)
	}

	// Drain the replay ring synchronously (buffered frames are yielded before
	// ctx is polled), so the assertion is deterministic.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var frames []*protocol.Frame
	for ev := range ch.Events(ctx) {
		frames = append(frames, ev)
	}

	var tokens int
	var sawStart, sawEnd bool
	for _, ev := range frames {
		if ev.Invocation != "inv-1" {
			t.Fatalf("frame not stamped with run identity: %+v", ev)
		}
		switch ev.Mark {
		case protocol.MarkStepStart:
			sawStart = true
		case protocol.MarkStepEnd:
			sawEnd = true
		}
		if ev.Kind == protocol.FrameOutput {
			tokens++
		}
	}
	if tokens != 2 {
		t.Fatalf("token frames = %d, want 2", tokens)
	}
	if !sawStart || !sawEnd {
		t.Fatalf("step lifecycle frames missing: start=%v end=%v", sawStart, sawEnd)
	}
}

// TestReact_StreamWithoutUsageLeavesUsageNil verifies the absence of a usage
// chunk does not fabricate a TokenUsage.
func TestReact_StreamWithoutUsageLeavesUsageNil(t *testing.T) {
	model := &streamModel{usage: nil}
	rt := internalexecutor.New(model, internalregistry.New(nil))
	eng := New()

	res := eng.Run(context.Background(), nil, rt, &contract.KernelInput{
		AgentName:    "t",
		Conversation: newMemConversation(),
		Input:        []*protocol.Message{protocol.NewUserMessage("go")},
		StreamMode:   true,
	})

	if res.Err != nil {
		t.Fatalf("Run err = %v", res.Err)
	}
	if res.TokenUsage != nil {
		t.Fatalf("TokenUsage = %+v, want nil (no usage reported)", res.TokenUsage)
	}
}

// cancelingModel returns ctx.Err() from Generate, standing for a model call
// that was cut short because the caller's context ended mid-request — a
// timeout on the HTTP round trip looks exactly like this to the engine.
//
// cancelingModel 从 Generate 返回 ctx.Err()，代表因调用方上下文在请求中途结束而被
// 截断的模型调用——HTTP 往返超时在引擎看来就是这样。
type cancelingModel struct{ started chan struct{} }

func (m *cancelingModel) CountTokens(_ context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (int, error) {
	return 0, nil
}

func (m *cancelingModel) Generate(ctx context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	// Announce that the call is in flight, then wait for the context to end.
	// The point of the test is that the context was still alive when the call
	// started — only then is the cancellation invisible to the step-entry check.
	//
	// 声明调用已开始，然后等待上下文结束。本测试的要点是调用开始时上下文仍然活着——
	// 唯有如此，取消才对步骤入口的检查不可见。
	close(m.started)
	<-ctx.Done()
	return nil, nil, ctx.Err()
}

func (m *cancelingModel) Stream(context.Context, []*protocol.Message, ...protocol.GenOption) (protocol.StreamReader, error) {
	return nil, nil
}

// TestReact_CancellationDuringModelCallIsCanceledNotError pins the reason a
// caller needs to tell "I stopped this" from "it broke". The check at the top
// of a step catches a context that was already done, but a context that ends
// while the model call is in flight surfaces as an error from the call itself —
// and reporting that as TerminateError makes an aborted run indistinguishable
// from a provider failure, so a retry policy retries a run the user cancelled.
//
// TestReact_CancellationDuringModelCallIsCanceledNotError 锁定调用方区分「我停的」与
// 「它坏了」所需的原因。步骤顶端的检查能捕获已结束的上下文，但在模型调用飞行途中结束
// 的上下文会作为调用自身的错误浮出——把它报成 TerminateError 会使中止的运行与
// provider 故障不可区分，于是重试策略会重试一个用户已取消的运行。
func TestReact_CancellationDuringModelCallIsCanceledNotError(t *testing.T) {
	model := &cancelingModel{started: make(chan struct{})}
	rt := internalexecutor.New(model, internalregistry.New(nil))
	eng := New()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-model.started // cancel only once the model call is in flight
		cancel()
	}()
	res := eng.Run(ctx, nil, rt, &contract.KernelInput{
		AgentName:    "t",
		Conversation: newMemConversation(),
		Input:        []*protocol.Message{protocol.NewUserMessage("go")},
	})

	if res.Reason != protocol.TerminateCanceled {
		t.Fatalf("Reason = %v (err %v), want TerminateCanceled", res.Reason, res.Err)
	}
	if !errors.Is(res.Err, context.Canceled) {
		t.Fatalf("Err = %v, want context.Canceled preserved", res.Err)
	}
}

// TestReact_DeadlineDuringModelCallIsCanceled pins the same rule for a timeout,
// which is the shape a real run takes: the caller's deadline expires while the
// HTTP request is outstanding.
//
// TestReact_DeadlineDuringModelCallIsCanceled 为超时锁定同一规则，这是真实运行的
// 形态：调用方的截止时间在 HTTP 请求尚未完成时到期。
func TestReact_DeadlineDuringModelCallIsCanceled(t *testing.T) {
	model := &cancelingModel{started: make(chan struct{})}
	rt := internalexecutor.New(model, internalregistry.New(nil))
	eng := New()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	res := eng.Run(ctx, nil, rt, &contract.KernelInput{
		AgentName:    "t",
		Conversation: newMemConversation(),
		Input:        []*protocol.Message{protocol.NewUserMessage("go")},
	})

	if res.Reason != protocol.TerminateCanceled {
		t.Fatalf("Reason = %v (err %v), want TerminateCanceled", res.Reason, res.Err)
	}
	if !errors.Is(res.Err, context.DeadlineExceeded) {
		t.Fatalf("Err = %v, want context.DeadlineExceeded preserved", res.Err)
	}
}

// endlessStreamModel streams forever: every Recv returns another chunk. It
// models a provider that keeps producing tokens, so a run can only end because
// it was canceled — never because the stream ran out.
//
// endlessStreamModel 永远流式：每次 Recv 都返回下一个 chunk。它模拟持续产出 token
// 的提供方，故运行只能因被取消而结束——绝不会因流耗尽而结束。
type endlessStreamModel struct {
	started chan struct{}
	recvs   *atomic.Int32
}

func (m *endlessStreamModel) CountTokens(context.Context, []*protocol.Message, ...protocol.GenOption) (int, error) {
	return 0, nil
}

func (m *endlessStreamModel) Generate(context.Context, []*protocol.Message, ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	return protocol.NewAssistantMessage("generate path not used"), nil, nil
}

func (m *endlessStreamModel) Stream(context.Context, []*protocol.Message, ...protocol.GenOption) (protocol.StreamReader, error) {
	close(m.started)
	return &endlessReader{m: m, done: make(chan struct{})}, nil
}

type endlessReader struct {
	m    *endlessStreamModel
	done chan struct{}
	once sync.Once
}

func (r *endlessReader) Recv() (*protocol.Message, error) {
	r.m.recvs.Add(1)
	return &protocol.Message{Role: protocol.RoleAssistant, Content: "tick "}, nil
}

func (r *endlessReader) Close() error          { r.once.Do(func() { close(r.done) }); return nil }
func (r *endlessReader) Done() <-chan struct{} { return r.done }

// TestReact_CancelDuringStreamEndsTheRun pins that canceling the run stops a
// streaming response. The stream never ends on its own, so the only way this
// test can return is for the engine to notice cancellation while draining it.
// Without that check the run spins until the provider closes the stream, which
// for a real provider is "when it is done generating" — not when the user asked
// it to stop.
//
// TestReact_CancelDuringStreamEndsTheRun 锁定取消能终止流式响应。该流永不自行结束，
// 故此测试唯一可能返回的方式，是引擎在排空它时察觉取消。没有该检查，运行会空转至
// 提供方关闭流——对真实提供方而言那是「生成完毕」，而非「用户叫停」。
func TestReact_CancelDuringStreamEndsTheRun(t *testing.T) {
	recvs := &atomic.Int32{}
	model := &endlessStreamModel{started: make(chan struct{}), recvs: recvs}
	rt := internalexecutor.New(model, internalregistry.New(nil))
	eng := New()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-model.started
		// Let a few chunks through, then cancel mid-stream.
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	done := make(chan *protocol.Result, 1)
	go func() {
		done <- eng.Run(ctx, nil, rt, &contract.KernelInput{
			AgentName:    "t",
			Conversation: newMemConversation(),
			Input:        []*protocol.Message{protocol.NewUserMessage("go")},
			StreamMode:   true,
		})
	}()

	select {
	case res := <-done:
		if res.Reason != protocol.TerminateCanceled {
			t.Fatalf("Reason = %v (err %v), want TerminateCanceled", res.Reason, res.Err)
		}
		if !errors.Is(res.Err, context.Canceled) {
			t.Fatalf("Err = %v, want context.Canceled preserved", res.Err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("run did not stop after cancel: the stream drain ignores the context (recvs=%d)", recvs.Load())
	}
}

// TestCallModelStampsUsageOnTheMessage verifies the provider's token usage is
// attached to the assistant message, not only returned beside it.
//
// The Conversation port is the only place a context-window policy can live,
// and it is handed messages — never a TokenUsage. A policy that wanted to
// measure the real context therefore had no way to learn it. Stamping the
// message closes that gap at the point the usage is already known.
//
// TestCallModelStampsUsageOnTheMessage 验证提供方的 token 用量挂在助手消息上，
// 而不只是在其旁边返回。
//
// Conversation 端口是上下文窗口策略唯一能落脚之处，它拿到的是消息——从不是
// TokenUsage。故想测量真实上下文的策略无从得知。在用量已知之处把它挂到消息上，
// 即补上该缺口。
func TestCallModelStampsUsageOnTheMessage(t *testing.T) {
	resp, got := streamOneCall(t)

	stamped, ok := resp.Meta[protocol.MetaUsage].(*protocol.TokenUsage)
	if got == nil || got.PromptTokens != 10 {
		t.Fatalf("returned usage = %+v, want PromptTokens 10", got)
	}
	if !ok || stamped == nil {
		t.Fatalf("assistant message carries no %q in Meta: %+v", protocol.MetaUsage, resp.Meta)
	}
	if stamped.PromptTokens != 10 || stamped.TotalTokens != 30 {
		t.Fatalf("stamped usage = %+v, want the provider's report", stamped)
	}
}

// TestConversationReadsUsageFromAppendedMessages verifies the port a policy
// actually receives: a conversation appended by the loop can recover the last
// call's input size from the assistant message alone.
//
// TestConversationReadsUsageFromAppendedMessages 验证策略实际收到的端口：被循环追加
// 的会话仅凭助手消息即可恢复上次调用的输入规模。
// streamOneCall drives one streaming model call through callModel with a
// provider that reports usage, returning the assistant message and the usage.
//
// streamOneCall 用会上报用量的提供方经 callModel 驱动一次流式模型调用，返回助手
// 消息与用量。
func streamOneCall(t *testing.T) (*protocol.Message, *protocol.TokenUsage) {
	t.Helper()
	model := &streamModel{usage: &protocol.TokenUsage{PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30}}
	rt := internalexecutor.New(model, internalregistry.New(nil))
	resp, usage, err := callModel(context.Background(), nil, rt, []*protocol.Message{protocol.NewUserMessage("go")}, nil, true, func(*protocol.Frame) {})
	if err != nil {
		t.Fatalf("callModel: %v", err)
	}
	return resp, usage
}

func TestConversationReadsUsageFromAppendedMessages(t *testing.T) {
	conv := newMemConversation()
	conv.Append(protocol.NewUserMessage("go"))
	conv.Append(&protocol.Message{
		Role:    protocol.RoleAssistant,
		Content: "answer",
		Meta:    map[string]any{protocol.MetaUsage: &protocol.TokenUsage{PromptTokens: 42, TotalTokens: 50}},
	})

	msgs := conv.Context(context.Background())
	last := msgs[len(msgs)-1]
	u, ok := last.Meta[protocol.MetaUsage].(*protocol.TokenUsage)
	if !ok || u == nil || u.PromptTokens != 42 {
		t.Fatalf("last message usage = %+v (ok=%v), want PromptTokens 42", last.Meta, ok)
	}
}

// nonStreamModel reports usage the way a non-streaming provider does: as a
// return value only, with nothing on the message.
//
// nonStreamModel 以非流式提供方的方式上报用量：仅作返回值，消息上什么都没有。
type nonStreamModel struct {
	usage *protocol.TokenUsage
}

func (m *nonStreamModel) CountTokens(_ context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (int, error) {
	return 0, nil
}

func (m *nonStreamModel) Generate(_ context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	return &protocol.Message{Role: protocol.RoleAssistant, Content: "hi"}, m.usage, nil
}

func (m *nonStreamModel) Stream(_ context.Context, _ []*protocol.Message, _ ...protocol.GenOption) (protocol.StreamReader, error) {
	return nil, errors.New("nonStreamModel: Stream not expected")
}

// TestCallModelStampsUsageWithoutStreaming verifies the non-streaming path is
// covered too: a policy must not depend on whether the caller streamed.
//
// TestCallModelStampsUsageWithoutStreaming 验证非流式路径同样被覆盖：策略不得依赖
// 调用方是否流式。
func TestCallModelStampsUsageWithoutStreaming(t *testing.T) {
	model := &nonStreamModel{usage: &protocol.TokenUsage{PromptTokens: 7, CompletionTokens: 3, TotalTokens: 10}}
	rt := internalexecutor.New(model, internalregistry.New(nil))

	resp, usage, err := callModel(context.Background(), nil, rt, []*protocol.Message{protocol.NewUserMessage("go")}, nil, false, func(*protocol.Frame) {})
	if err != nil {
		t.Fatalf("callModel: %v", err)
	}
	if usage == nil || usage.PromptTokens != 7 {
		t.Fatalf("returned usage = %+v, want PromptTokens 7", usage)
	}
	stamped, ok := resp.Meta[protocol.MetaUsage].(*protocol.TokenUsage)
	if !ok || stamped == nil || stamped.PromptTokens != 7 {
		t.Fatalf("non-streaming message carries no usage: %+v", resp.Meta)
	}
}

// recordingStreamModel is a streamModel that records the messages each
// Stream call receives.
type recordingStreamModel struct {
	streamModel
	mu    sync.Mutex
	calls [][]*protocol.Message
}

func (m *recordingStreamModel) Stream(ctx context.Context, msgs []*protocol.Message, opts ...protocol.GenOption) (protocol.StreamReader, error) {
	m.mu.Lock()
	m.calls = append(m.calls, append([]*protocol.Message(nil), msgs...))
	m.mu.Unlock()
	return m.streamModel.Stream(ctx, msgs, opts...)
}

// TestReact_EnvironmentReachesTheModelOncePerCall pins that the environment
// block the model reads is built from the three things it reasons from — the
// policy in force, the host's environment, the run's own usage — placed right
// after the charter, refreshed on every call, and never committed to the
// durable conversation. Before, a host had to describe the framework's own
// state through WithRuntimeFacts, and nothing the host could not know (the
// session id, the real permission) was ever right.
//
// TestReact_EnvironmentReachesTheModelOncePerCall 固定：模型读取的环境块由它据以
// 推理的三项内容构建——生效的策略、宿主的环境、运行自身的用量——紧跟章程之后、
// 每次调用刷新、绝不提交到持久会话。此前宿主须经 WithRuntimeFacts 描述框架自身
// 的状态，而宿主不可能知道的东西（会话 id、真实权限）从未正确过。
func TestReact_EnvironmentReachesTheModelOncePerCall(t *testing.T) {
	model := &recordingStreamModel{}
	rt := internalexecutor.New(model, internalregistry.New(nil))
	runCtx := internalrunctx.New("sess", "inv-1", "agent", nil, nil, internalchannel.New(),
		func() map[string]any { return map[string]any{"cwd": "/work", "deployment": "demo"} },
		runctx.WithPolicy(contract.ReadOnly{}))
	conv := newMemConversation()
	eng := New()

	res := eng.Run(context.Background(), runCtx, rt, &contract.KernelInput{
		AgentName:    "t",
		Conversation: conv,
		Input:        []*protocol.Message{protocol.NewSystemMessage("charter"), protocol.NewUserMessage("go")},
		StreamMode:   true,
		MaxSteps:     5,
	})
	if res.Err != nil {
		t.Fatalf("Run err = %v", res.Err)
	}

	if len(model.calls) == 0 {
		t.Fatal("model was never called")
	}
	msgs := model.calls[0]
	if len(msgs) < 3 || msgs[0].Role != protocol.RoleSystem || msgs[0].Content != "charter" {
		t.Fatalf("charter not first: %+v", msgs)
	}
	if msgs[1].Role != protocol.RoleSystem || !strings.HasPrefix(msgs[1].Content, environmentHeader) {
		t.Fatalf("environment block not a system message at position 1: %+v", msgs[1])
	}
	block := msgs[1].Content
	// From the policy that enforces it, not from anything the host said.
	for _, want := range []string{"read-only", `"/work"`, `"demo"`, `"step":1`, `"max_steps":5`} {
		if !strings.Contains(block, want) {
			t.Errorf("environment block missing %q: %q", want, block)
		}
	}
	// Exactly one block per call.
	for i, call := range model.calls {
		n := 0
		for _, m := range call {
			if strings.HasPrefix(m.Content, environmentHeader) {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("call %d carries %d environment blocks, want 1", i, n)
		}
	}
	// Never durable history.
	conv.mu.Lock()
	durable := len(conv.msgs)
	var leaked bool
	for _, m := range conv.msgs {
		if strings.HasPrefix(m.Content, environmentHeader) {
			leaked = true
		}
	}
	conv.mu.Unlock()
	if leaked {
		t.Fatal("environment block leaked into the durable conversation")
	}
	if durable == 0 {
		t.Fatal("durable conversation lost its messages")
	}
}

// TestReact_EnvironmentOmitsWhatIsUnknown pins that an unset fact is left out
// rather than rendered as zero: a run with no policy explanation, no
// environment and no usage carries no block at all, and a step budget that is
// not set is not reported as 0.
//
// TestReact_EnvironmentOmitsWhatIsUnknown 固定未设置的事实被省略而非渲染为零：没有
// 策略说明、没有环境、没有用量的运行完全不携带块；未设置的步数预算不被报告为 0。
func TestReact_EnvironmentOmitsWhatIsUnknown(t *testing.T) {
	model := &recordingStreamModel{}
	rt := internalexecutor.New(model, internalregistry.New(nil))
	runCtx := internalrunctx.New("sess", "inv-1", "agent", nil, nil, internalchannel.New(), nil)
	_ = New().Run(context.Background(), runCtx, rt, &contract.KernelInput{
		AgentName: "t", Conversation: newMemConversation(), StreamMode: true,
		Input: []*protocol.Message{protocol.NewUserMessage("go")},
	})
	for _, m := range model.calls[0] {
		if strings.HasPrefix(m.Content, environmentHeader) {
			if strings.Contains(m.Content, "step") || strings.Contains(m.Content, "tokens_used") {
				t.Fatalf("unset values rendered: %q", m.Content)
			}
		}
	}
}

// explainingPolicy is a Policy with an Explain, for tests of the environment
// block.
//
// explainingPolicy 是带 Explain 的 Policy，供环境块测试使用。
type explainingPolicy struct{ s string }

func (e explainingPolicy) Decide(protocol.Request) protocol.Decision {
	return protocol.Decision{Kind: protocol.Allow}
}
func (e explainingPolicy) Explain() string { return e.s }

// TestEnvironment_HostCannotForgeFrameworkValues pins the write order in
// renderEnvironment: the host's environment goes in first and the framework's
// own values are written over it. A host key named "permission" must be
// replaced by what the policy actually enforces — otherwise the block would
// carry an unenforced declaration, the very thing the access model removed.
//
// TestEnvironment_HostCannotForgeFrameworkValues 固定 renderEnvironment 的写入顺序：
// 宿主的环境先放入，框架自身的值随后覆盖。名为 "permission" 的宿主键必须被策略实际
// 执行的值替换——否则该块会携带一份未被执行的声明，正是访问模型要消灭的东西。
func TestEnvironment_HostCannotForgeFrameworkValues(t *testing.T) {
	rc := runctx.New("s", "i", "a", nil, nil, nil,
		func() map[string]any { return map[string]any{"permission": "everything allowed"} },
		runctx.WithPolicy(explainingPolicy{"only reads"}))
	got := renderEnvironment(rc, nil, 0, 0)
	if strings.Contains(got, "everything allowed") {
		t.Fatalf("host forged permission: %q", got)
	}
	if !strings.Contains(got, "only reads") {
		t.Fatalf("real permission missing: %q", got)
	}
}
