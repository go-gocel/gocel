package agent

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/internal/toolkit/callable"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/result"
)

type logRecord struct {
	Time    time.Time
	Level   slog.Level
	Message string
	Attrs   []slog.Attr
}

// logCollector is a concurrency-safe slog sink that keeps every record and
// the attrs attached via WithAttrs.
type logCollector struct {
	mu      sync.Mutex
	records []logRecord
}

type collectorHandler struct {
	col   *logCollector
	attrs []slog.Attr
}

func (h collectorHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h collectorHandler) Handle(_ context.Context, r slog.Record) error {
	rec := logRecord{Time: r.Time, Level: r.Level, Message: r.Message}
	rec.Attrs = append(rec.Attrs, h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		rec.Attrs = append(rec.Attrs, a)
		return true
	})
	h.col.mu.Lock()
	h.col.records = append(h.col.records, rec)
	h.col.mu.Unlock()
	return nil
}

func (h collectorHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := append([]slog.Attr(nil), h.attrs...)
	next = append(next, attrs...)
	return collectorHandler{col: h.col, attrs: next}
}

func (h collectorHandler) WithGroup(string) slog.Handler { return h }

func (c *logCollector) logger() *slog.Logger {
	return slog.New(collectorHandler{col: c})
}

func (c *logCollector) snapshot() []logRecord {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]logRecord(nil), c.records...)
}

// toolCallingModel asks for one tool call, then answers "final".
type toolCallingModel struct {
	mu    sync.Mutex
	calls int
}

func (m *toolCallingModel) Name() string { return "logging-test-model" }

func (m *toolCallingModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}

func (m *toolCallingModel) Generate(context.Context, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	m.mu.Lock()
	m.calls++
	n := m.calls
	m.mu.Unlock()
	if n == 1 {
		msg := model.NewAssistantMessage("calling tool")
		msg.ToolCalls = []model.Call{{
			ID:   "call-1",
			Type: "function",
			Function: model.ToolCallFunction{
				Name:      "echo",
				Arguments: `{"text":"hi"}`,
			},
		}}
		return msg, &model.TokenUsage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5}, nil
	}
	return model.NewAssistantMessage("final answer"), &model.TokenUsage{PromptTokens: 4, CompletionTokens: 1, TotalTokens: 5}, nil
}

func (m *toolCallingModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, errors.New("toolCallingModel: Stream not expected")
}

type echoCallable struct{}

func (echoCallable) Name() string           { return "echo" }
func (echoCallable) Description() string    { return "echo" }
func (echoCallable) Schema() map[string]any { return map[string]any{"type": "object"} }
func (echoCallable) Meta() extension.ToolMeta {
	return extension.ToolMeta{Kind: extension.ToolKindFunction}
}
func (echoCallable) Run(_ context.Context, _ extension.Run, argsJSON string) (string, error) {
	return "echo:" + argsJSON, nil
}

func messageSet(records []logRecord) map[string]bool {
	out := make(map[string]bool, len(records))
	for _, r := range records {
		out[r.Message] = true
	}
	return out
}

func hasAttr(records []logRecord, key, value string) bool {
	for _, r := range records {
		for _, a := range r.Attrs {
			if a.Key == key && a.Value.String() == value {
				return true
			}
		}
	}
	return false
}

func hasKey(records []logRecord, key string) bool {
	for _, r := range records {
		for _, a := range r.Attrs {
			if a.Key == key {
				return true
			}
		}
	}
	return false
}

func TestWithLoggerRecordsDetailedRun(t *testing.T) {
	col := &logCollector{}
	ext := extension.NewExtension("logging-tools", []extension.Callable{echoCallable{}}, nil)
	a, err := New(
		WithModel(&toolCallingModel{}),
		WithExtension(ext),
		WithPolicy(admission.AllowAll{}),
		WithLogger(col.logger(), slog.LevelDebug),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer a.Close()

	res, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput("hello"))
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if res.Reason != result.TerminateFinished {
		t.Fatalf("Reason = %v, want finished", res.Reason)
	}

	records := col.snapshot()
	msgs := messageSet(records)
	for _, want := range []string{
		"agent initialized",
		"extension installed",
		"tool set applied",
		"turn started",
		"kernel run started",
		"step started",
		"conversation context built",
		"model call started",
		"model provider generate finished",
		"admission judging effect",
		"admission decision",
		"tool dispatch started",
		"tool execution finished",
		"tool call finished",
		"step finished",
		"kernel run finished",
		"turn finished",
	} {
		if !msgs[want] {
			t.Errorf("missing log record %q; have %v", want, sortedKeys(msgs))
		}
	}
	if !hasAttr(records, obs.KeyRunPath, "gocel") {
		t.Error("no record carried the run path identity attr")
	}
	if !hasKey(records, obs.KeySessionID) {
		t.Error("no record carried session_id")
	}
	for _, r := range records {
		if r.Time.IsZero() {
			t.Errorf("record %q has zero Time", r.Message)
		}
	}
}

func sortedKeys(m map[string]bool) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return strings.Join(keys, ", ")
}

func TestWithLoggerRejectsNil(t *testing.T) {
	if _, err := New(WithModel(&recordingModel{}), WithLogger(nil, slog.LevelInfo)); err == nil {
		t.Fatal("New(WithLogger(nil, slog.LevelInfo)) = nil error, want rejection")
	}
	a := mustAgent(t, &recordingModel{})
	if err := a.Apply(WithLogger(nil, slog.LevelInfo)); err == nil {
		t.Fatal("Apply(WithLogger(nil, slog.LevelInfo)) = nil error, want rejection")
	}
}

func TestApplySwapsLoggerForNextTurn(t *testing.T) {
	oldCol := &logCollector{}
	newCol := &logCollector{}
	a := mustAgent(t, &recordingModel{}, WithLogger(oldCol.logger(), slog.LevelDebug))
	if _, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput("one")); err != nil {
		t.Fatalf("first RunTurn: %v", err)
	}
	oldBefore := len(oldCol.snapshot())
	if oldBefore == 0 {
		t.Fatal("old logger received no records on first turn")
	}
	if err := a.Apply(WithLogger(newCol.logger(), slog.LevelDebug)); err != nil {
		t.Fatalf("Apply(WithLogger): %v", err)
	}
	if _, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput("two")); err != nil {
		t.Fatalf("second RunTurn: %v", err)
	}
	if !messageSet(newCol.snapshot())["turn started"] {
		t.Fatal("new logger did not receive the next turn")
	}
	if len(oldCol.snapshot()) != oldBefore {
		t.Fatal("old logger received records after Apply swapped it out")
	}
}

func TestWithLoggerLevelFilters(t *testing.T) {
	warnCol := &logCollector{}
	a, err := New(WithModel(&recordingModel{}), WithLogger(warnCol.logger(), slog.LevelWarn))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer a.Close()
	if _, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput("hello")); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	for _, r := range warnCol.snapshot() {
		if r.Level < slog.LevelWarn {
			t.Errorf("record %q (%s) passed a warn-level logger", r.Message, r.Level)
		}
	}

	allCol := &logCollector{}
	b, err := New(WithModel(&recordingModel{}), WithLogger(allCol.logger(), slog.LevelDebug))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer b.Close()
	if _, err := b.RunTurn(context.Background(), b.NewConversation(), b.TurnInput("hello")); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if len(allCol.snapshot()) == 0 {
		t.Fatal("debug-level logger received no records")
	}
}

func hasAttrContaining(records []logRecord, key, substr string) bool {
	for _, r := range records {
		for _, a := range r.Attrs {
			if a.Key == key && strings.Contains(a.Value.String(), substr) {
				return true
			}
		}
	}
	return false
}

func TestWithLoggerReachesBundledProviderAndApplySwaps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"done"}}]}`))
	}))
	defer srv.Close()

	m, err := OpenAI(OpenAIConfig{BaseURL: srv.URL, Model: "test-model", APIKey: "secret-api-key"})
	if err != nil {
		t.Fatalf("OpenAI: %v", err)
	}
	oldCol := &logCollector{}
	a, err := New(WithModel(m), WithLogger(oldCol.logger(), slog.LevelDebug))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer a.Close()

	conv := a.NewConversation()
	if _, err := a.RunTurn(context.Background(), conv, a.TurnInput("one")); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if !messageSet(oldCol.snapshot())["http request finished"] {
		t.Fatal("bundled provider transport did not log through WithLogger")
	}
	for _, r := range oldCol.snapshot() {
		for _, at := range r.Attrs {
			if strings.Contains(at.Value.String(), "secret-api-key") {
				t.Fatalf("log record %q leaked the auth credential in attr %q", r.Message, at.Key)
			}
		}
	}
	oldBefore := len(oldCol.snapshot())

	newCol := &logCollector{}
	if err := a.Apply(WithLogger(newCol.logger(), slog.LevelDebug)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := a.RunTurn(context.Background(), conv, a.TurnInput("two")); err != nil {
		t.Fatalf("second RunTurn: %v", err)
	}
	if !messageSet(newCol.snapshot())["http request finished"] {
		t.Fatal("bundled provider did not use the new WithLogger logger after Apply")
	}
	if len(oldCol.snapshot()) != oldBefore {
		t.Fatal("old logger still received provider records after Apply")
	}
}

func TestBundledProviderLogsRespectWithLoggerLevel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"done"}}]}`))
	}))
	defer srv.Close()

	m, err := OpenAI(OpenAIConfig{BaseURL: srv.URL, Model: "test-model", APIKey: "k"})
	if err != nil {
		t.Fatalf("OpenAI: %v", err)
	}
	col := &logCollector{}
	a, err := New(WithModel(m), WithLogger(col.logger(), slog.LevelError))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer a.Close()
	if _, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput("hi")); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if messageSet(col.snapshot())["http request started"] || messageSet(col.snapshot())["http request finished"] {
		t.Fatal("provider transport records below the WithLogger level were emitted")
	}
}

func TestWindowReceivesWithLogger(t *testing.T) {
	oldCol := &logCollector{}
	a, err := New(WithModel(&recordingModel{}), WithLogger(oldCol.logger(), slog.LevelDebug))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer a.Close()

	conv := a.NewConversation()
	if _, err := a.RunTurn(context.Background(), conv, a.TurnInput("one")); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if !messageSet(oldCol.snapshot())["conversation context built"] {
		t.Fatal("built-in window did not log through the WithLogger logger")
	}
	oldBefore := len(oldCol.snapshot())

	newCol := &logCollector{}
	if err := a.Apply(WithLogger(newCol.logger(), slog.LevelDebug)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := a.RunTurn(context.Background(), conv, a.TurnInput("two")); err != nil {
		t.Fatalf("second RunTurn: %v", err)
	}
	if !messageSet(newCol.snapshot())["conversation context built"] {
		t.Fatal("existing conversation did not log through the new WithLogger logger after Apply")
	}
	if len(oldCol.snapshot()) != oldBefore {
		t.Fatal("old logger still received conversation records after Apply")
	}
}

type passthroughConversation struct {
	inner conversation.Conversation
}

func (c *passthroughConversation) SetSystemPrompt(p string)          { c.inner.SetSystemPrompt(p) }
func (c *passthroughConversation) Compact(ctx context.Context) error { return c.inner.Compact(ctx) }
func (c *passthroughConversation) Context(ctx context.Context) []*model.Message {
	return c.inner.Context(ctx)
}
func (c *passthroughConversation) Append(msgs ...*model.Message) { c.inner.Append(msgs...) }

func TestCustomConversationReceivesCoreBoundaryLogs(t *testing.T) {
	col := &logCollector{}
	a, err := New(WithModel(&recordingModel{}), WithLogger(col.logger(), slog.LevelDebug))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer a.Close()

	conv := &passthroughConversation{inner: a.NewConversation()}
	if _, err := a.RunTurn(context.Background(), conv, a.TurnInput("hi")); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	records := col.snapshot()
	if !messageSet(records)["conversation context built"] {
		t.Fatal("custom conversation did not receive core boundary logs")
	}
	if !hasAttrContaining(records, "conversation_type", "passthroughConversation") {
		t.Fatal("conversation logs did not identify the custom conversation type")
	}
}

func TestWithoutWithLoggerCoreWritesNothing(t *testing.T) {
	oldOut, oldErr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout, os.Stderr = w, w
	restore := func() {
		os.Stdout, os.Stderr = oldOut, oldErr
		_ = w.Close()
	}
	a, err := New(WithModel(&recordingModel{}))
	if err != nil {
		restore()
		t.Fatalf("New: %v", err)
	}
	if _, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput("hi")); err != nil {
		restore()
		_ = a.Close()
		t.Fatalf("RunTurn: %v", err)
	}
	_ = a.Close()
	restore()
	out, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatalf("read captured output: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("core wrote %d bytes without WithLogger: %q", len(out), out)
	}
}

type echoArgs struct {
	Text string `json:"text"`
}

func echoFunc(_ context.Context, _ extension.Run, args echoArgs) (string, error) {
	return "echo:" + args.Text, nil
}

func TestWithLoggerLogsBundledFuncToolInternals(t *testing.T) {
	col := &logCollector{}
	tool := callable.MustNew("echo", echoFunc)
	ext := extension.NewExtension("logging-func-tools", []extension.Callable{tool}, nil)
	a, err := New(
		WithModel(&toolCallingModel{}),
		WithExtension(ext),
		WithPolicy(admission.AllowAll{}),
		WithLogger(col.logger(), slog.LevelDebug),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer a.Close()
	if _, err := a.RunTurn(context.Background(), a.NewConversation(), a.TurnInput("hi")); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if !messageSet(col.snapshot())["tool func invoke finished"] {
		t.Fatal("bundled Func tool did not emit internal invocation diagnostics through WithLogger")
	}
}
