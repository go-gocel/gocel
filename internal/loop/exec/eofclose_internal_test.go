package exec

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/model"
	"io"
	"strings"
	"testing"
)

// ── fake stream / model / registry ──────────────────────────────────────

type fakeRawStream struct {
	closed bool
	msgs   []*model.Message
}

func (f *fakeRawStream) Recv() (*model.Message, error) {
	if len(f.msgs) > 0 {
		m := f.msgs[0]
		f.msgs = f.msgs[1:]
		return m, nil
	}
	return nil, io.EOF
}
func (f *fakeRawStream) Close() error          { f.closed = true; return nil }
func (f *fakeRawStream) Done() <-chan struct{} { return nil }

type countModel struct {
	calls int
	err   error
}

func (m *countModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}
func (m *countModel) Generate(context.Context, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	m.calls++
	return nil, nil, m.err
}
func (m *countModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, nil
}

type fakeToolReg struct{ t extension.Callable }

func (f *fakeToolReg) List(context.Context) []extension.Callable {
	if f.t != nil {
		return []extension.Callable{f.t}
	}
	return nil
}
func (f *fakeToolReg) Get(context.Context, string) extension.Callable    { return f.t }
func (f *fakeToolReg) SchemaTokens() int                                 { return 0 }
func (f *fakeToolReg) Add(context.Context, extension.Callable) error     { return nil }
func (f *fakeToolReg) Replace(context.Context, extension.Callable) error { return nil }
func (f *fakeToolReg) Remove(context.Context, string) error              { return nil }
func (f *fakeToolReg) Apply(context.Context, []extension.Callable, []string) error {
	return nil
}

// ── regression tests ────────────────────────────────────────────────────

// TestEOFCloseReader_EOFClosesUnderlying: at EOF the wrapper must release
// the underlying stream — a later Close() is a no-op, so without this the
// HTTP body never closes (C5).
func TestEOFCloseReader_EOFClosesUnderlying(t *testing.T) {
	raw := &fakeRawStream{}
	r := &eofCloseReader{raw: raw}
	if _, err := r.Recv(); !errors.Is(err, io.EOF) {
		t.Fatalf("first Recv: %v", err)
	}
	if !raw.closed {
		t.Fatalf("underlying stream not closed after EOF")
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close after EOF: %v", err)
	}
}

// TestEOFCloseReader_EarlyCloseClosesUnderlying: Close before EOF must
// still release the underlying stream exactly once.
func TestEOFCloseReader_EarlyCloseClosesUnderlying(t *testing.T) {
	raw := &fakeRawStream{}
	r := &eofCloseReader{raw: raw}
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !raw.closed {
		t.Fatalf("underlying stream not closed on early Close")
	}
	if err := r.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

// TestExecTools_BlockedMessageValidJSON: guard-blocked tool messages must
// carry a JSON-parseable payload — raw error text breaks the message JSON
// fed back to the provider (C6).
func TestExecTools_BlockedMessageValidJSON(t *testing.T) {
	rt := NewExecutor(nil, &fakeToolReg{t: &noOpTool{}})
	rt.OnInterceptor(func(ctx context.Context, runCtx extension.Run, call *extension.Call, next extension.Next) (*extension.CallResult, error) {
		return nil, errors.New(`blocked "quoted" and
newline`)
	})
	msgs, _ := rt.ExecTools(context.Background(), execCtx(), []*model.Call{
		{ID: "1", Function: model.ToolCallFunction{Name: "t", Arguments: "{}"}},
	})
	if len(msgs) != 1 || msgs[0] == nil {
		t.Fatalf("expected 1 blocked tool message, got %d", len(msgs))
	}
	var v map[string]string
	if err := json.Unmarshal([]byte(msgs[0].Content), &v); err != nil {
		t.Fatalf("blocked message content is not valid JSON: %v\ncontent: %s", err, msgs[0].Content)
	}
	if !strings.Contains(v["error"], "blocked") {
		t.Fatalf("error payload missing: %v", v)
	}
}

// TestCallModel_ErrorPropagates: a model error surfaces unchanged after
// exactly one generate attempt — the executor performs one attempt; outer
// retryable-ModelError retries live in the React loop and interceptor-level
// retry modules.
func TestCallModel_ErrorPropagates(t *testing.T) {
	m := &countModel{err: errors.New("boom")}
	rt := NewExecutor(m, nil)
	_, _, err := rt.CallModel(context.Background(), nil, []*model.Message{model.NewUserMessage("hi")})
	if m.calls != 1 {
		t.Fatalf("model called %d times, want 1 (no kernel retry)", m.calls)
	}
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v, want the raw model error propagated", err)
	}
}

// noOpTool is a callable that does nothing; it stands in the registry when a
// test only needs a tool to exist.
//
// noOpTool 是什么都不做的 callable：测试只需要有一个工具存在时用它占位。
type noOpTool struct{}

func (noOpTool) Name() string                                               { return "noop" }
func (noOpTool) Description() string                                        { return "does nothing" }
func (noOpTool) Schema() map[string]any                                     { return map[string]any{"type": "object"} }
func (noOpTool) Meta() extension.ToolMeta                                   { return extension.ToolMeta{} }
func (noOpTool) Run(context.Context, extension.Run, string) (string, error) { return "ok", nil }
