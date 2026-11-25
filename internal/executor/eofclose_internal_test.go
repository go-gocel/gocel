package executor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// ── fake stream / model / registry ──────────────────────────────────────

type fakeRawStream struct {
	closed bool
	msgs   []*protocol.Message
}

func (f *fakeRawStream) Recv() (*protocol.Message, error) {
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

func (m *countModel) CountTokens(context.Context, []*protocol.Message, ...protocol.GenOption) (int, error) {
	return 0, nil
}
func (m *countModel) Generate(context.Context, []*protocol.Message, ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	m.calls++
	return nil, nil, m.err
}
func (m *countModel) Stream(context.Context, []*protocol.Message, ...protocol.GenOption) (protocol.StreamReader, error) {
	return nil, nil
}

type fakeToolReg struct{ t contract.Callable }

func (f *fakeToolReg) List(context.Context) []contract.Callable {
	if f.t != nil {
		return []contract.Callable{f.t}
	}
	return nil
}
func (f *fakeToolReg) Get(context.Context, string) contract.Callable    { return f.t }
func (f *fakeToolReg) SchemaTokens() int                                { return 0 }
func (f *fakeToolReg) Add(context.Context, contract.Callable) error     { return nil }
func (f *fakeToolReg) Replace(context.Context, contract.Callable) error { return nil }
func (f *fakeToolReg) Remove(context.Context, string) error             { return nil }
func (f *fakeToolReg) Apply(context.Context, []contract.Callable, []string) error {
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
	rt := New(nil, &fakeToolReg{t: &kernelSimpleTool{name: "t"}})
	rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		return nil, errors.New(`blocked "quoted" and
newline`)
	})
	msgs, _ := rt.ExecTools(context.Background(), execCtx(), []*protocol.Call{
		{ID: "1", Function: protocol.ToolCallFunction{Name: "t", Arguments: "{}"}},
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
// exactly one generate attempt — the kernel owns no retry policy (retry is
// a module built on the interceptor chain).
func TestCallModel_ErrorPropagates(t *testing.T) {
	m := &countModel{err: errors.New("boom")}
	rt := New(m, nil)
	_, _, err := rt.CallModel(context.Background(), nil, []*protocol.Message{protocol.NewUserMessage("hi")})
	if m.calls != 1 {
		t.Fatalf("model called %d times, want 1 (no kernel retry)", m.calls)
	}
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v, want the raw model error propagated", err)
	}
}
