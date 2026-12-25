package react

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/internal/loop/exec"
	"github.com/go-gocel/gocel/internal/loop/registry"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/model/openai"
	"github.com/go-gocel/gocel/model"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type errorStreamReader struct{ err error }

func (r *errorStreamReader) Recv() (*model.Message, error) { return nil, r.err }
func (r *errorStreamReader) Close() error                  { return nil }
func (r *errorStreamReader) Done() <-chan struct{}         { return nil }

type flakyStreamModel struct {
	calls     int
	failTimes int
	err       error
}

func (m *flakyStreamModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}
func (m *flakyStreamModel) Generate(context.Context, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	return nil, nil, errors.New("flakyStreamModel: Generate not expected")
}
func (m *flakyStreamModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	m.calls++
	if m.calls <= m.failTimes {
		return &errorStreamReader{err: m.err}, nil
	}
	return newSliceStreamReader(model.NewAssistantMessage("ok")), nil
}

type flakyGenerateModel struct {
	calls     int
	failTimes int
	err       error
}

func (m *flakyGenerateModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}
func (m *flakyGenerateModel) Generate(context.Context, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	m.calls++
	if m.calls <= m.failTimes {
		return nil, nil, m.err
	}
	return model.NewAssistantMessage("ok"), nil, nil
}
func (m *flakyGenerateModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, errors.New("flakyGenerateModel: Stream not expected")
}

func fastRetryPolicy() modelRetryPolicy {
	return modelRetryPolicy{
		maxRetries: maxModelRetries,
		backoff:    func(int) time.Duration { return 0 },
	}
}

func retryNotices(frames []*event.Frame) []*event.Notice {
	var out []*event.Notice
	for _, f := range frames {
		if f != nil && f.Mark == event.MarkNotice && f.Notice != nil && f.Notice.Kind == event.NoticeModelRetry {
			out = append(out, f.Notice)
		}
	}
	return out
}

func TestCallModelRetriesRetryableStreamErrorAndEmitsNotice(t *testing.T) {
	m := &flakyStreamModel{failTimes: 2, err: &model.ModelError{
		Code: model.CodeModelError, Model: "m", Message: "upstream HTTP 503", Retryable: true,
	}}
	rt := exec.NewExecutor(m, registry.NewRegistry(nil))
	var frames []*event.Frame
	resp, _, err := callModelWithPolicy(context.Background(), nil, rt, []*model.Message{model.NewUserMessage("go")}, nil, true, func(f *event.Frame) {
		frames = append(frames, f)
	}, fastRetryPolicy())
	if err != nil {
		t.Fatalf("callModel: %v", err)
	}
	if resp == nil || resp.Content != "ok" {
		t.Fatalf("resp = %+v, want ok", resp)
	}
	if m.calls != 3 {
		t.Fatalf("Stream calls = %d, want 3 (1 initial + 2 retries)", m.calls)
	}
	notices := retryNotices(frames)
	if len(notices) != 2 {
		t.Fatalf("retry notices = %d, want 2", len(notices))
	}
	for i, n := range notices {
		if n.Status != "retrying" || !strings.Contains(n.Err, "HTTP 503") {
			t.Fatalf("notice[%d] = %+v", i, n)
		}
		if n.Meta["attempt"] != i+1 || n.Meta["max_retries"] != maxModelRetries || n.Meta["discard_partial_output"] != true {
			t.Fatalf("notice[%d] meta = %+v", i, n.Meta)
		}
	}
}

func TestCallModelStopsAfterThreeRetries(t *testing.T) {
	m := &flakyStreamModel{failTimes: 10, err: &model.ModelError{
		Code: model.CodeModelError, Model: "m", Message: "upstream HTTP 503", Retryable: true,
	}}
	rt := exec.NewExecutor(m, registry.NewRegistry(nil))
	var frames []*event.Frame
	_, _, err := callModelWithPolicy(context.Background(), nil, rt, []*model.Message{model.NewUserMessage("go")}, nil, true, func(f *event.Frame) {
		frames = append(frames, f)
	}, fastRetryPolicy())
	if err == nil {
		t.Fatal("callModel = nil error, want retryable failure after budget exhausted")
	}
	var me *model.ModelError
	if !errors.As(err, &me) || !me.Retryable || !strings.Contains(me.Message, "HTTP 503") {
		t.Fatalf("err = %v, want retryable *model.ModelError preserving message", err)
	}
	if m.calls != maxModelRetries+1 {
		t.Fatalf("Stream calls = %d, want %d", m.calls, maxModelRetries+1)
	}
	if notices := retryNotices(frames); len(notices) != maxModelRetries {
		t.Fatalf("retry notices = %d, want %d", len(notices), maxModelRetries)
	}
}

func TestCallModelDoesNotRetryNonRetryableError(t *testing.T) {
	m := &flakyStreamModel{failTimes: 10, err: &model.ModelError{
		Code: model.CodeModelError, Model: "m", Message: "bad request HTTP 400", Retryable: false,
	}}
	rt := exec.NewExecutor(m, registry.NewRegistry(nil))
	var frames []*event.Frame
	_, _, err := callModelWithPolicy(context.Background(), nil, rt, []*model.Message{model.NewUserMessage("go")}, nil, true, func(f *event.Frame) {
		frames = append(frames, f)
	}, fastRetryPolicy())
	if err == nil {
		t.Fatal("callModel = nil error, want permanent failure")
	}
	if m.calls != 1 {
		t.Fatalf("Stream calls = %d, want 1 (no retry on permanent failure)", m.calls)
	}
	if notices := retryNotices(frames); len(notices) != 0 {
		t.Fatalf("retry notices = %d, want 0", len(notices))
	}
}

func TestCallModelRetriesRetryableGenerateError(t *testing.T) {
	m := &flakyGenerateModel{failTimes: 1, err: &model.ModelError{
		Code: model.CodeModelError, Model: "m", Message: "upstream HTTP 502", Retryable: true,
	}}
	rt := exec.NewExecutor(m, registry.NewRegistry(nil))
	var frames []*event.Frame
	resp, _, err := callModelWithPolicy(context.Background(), nil, rt, []*model.Message{model.NewUserMessage("go")}, nil, false, func(f *event.Frame) {
		frames = append(frames, f)
	}, fastRetryPolicy())
	if err != nil {
		t.Fatalf("callModel: %v", err)
	}
	if resp == nil || resp.Content != "ok" || m.calls != 2 {
		t.Fatalf("resp=%+v calls=%d, want ok after 1 retry", resp, m.calls)
	}
	if notices := retryNotices(frames); len(notices) != 1 {
		t.Fatalf("retry notices = %d, want 1", len(notices))
	}
}

func TestReactPublishesRetryNoticeToChannel(t *testing.T) {
	m := &flakyStreamModel{failTimes: 1, err: &model.ModelError{
		Code: model.CodeModelError, Model: "m", Message: "upstream HTTP 503", Retryable: true,
	}}
	ch := channel.New()
	runCtx := runctx.NewRunContext(runctx.Params{SessionID: "sess", Invocation: "inv-retry", RunPath: "agent", Channel: ch})
	rt := exec.NewExecutor(m, registry.NewRegistry(nil))
	res := NewReact().Run(context.Background(), runCtx, rt, &KernelInput{
		AgentName:    "t",
		Conversation: newMemConversation(),
		Input:        []*model.Message{model.NewUserMessage("go")},
		StreamMode:   true,
		MaxSteps:     2,
	})
	if res.Err != nil {
		t.Fatalf("Run err = %v", res.Err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stages []*event.Frame
	for ev := range ch.Events(ctx) {
		if fr, ok := ev.Payload.(*event.Frame); ok {
			stages = append(stages, fr)
		}
	}
	var found *event.Notice
	for _, f := range stages {
		if f.Mark == event.MarkNotice && f.Notice != nil && f.Notice.Kind == event.NoticeModelRetry {
			if f.Invocation != "inv-retry" {
				t.Fatalf("retry frame not stamped with run identity: %+v", f)
			}
			found = f.Notice
			break
		}
	}
	if found == nil {
		t.Fatal("no model retry notice published to channel")
	}
	if found.Status != "retrying" || !strings.Contains(found.Err, "HTTP 503") {
		t.Fatalf("retry notice = %+v", found)
	}
}

func TestCallModelUnifiesRetryAcrossTransportAndLoop(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"upstream HTTP 503","type":"api_error"}}`))
	}))
	defer srv.Close()

	provider, err := openai.New(openai.Config{BaseURL: srv.URL, APIKey: "k", Model: "test-model"})
	if err != nil {
		t.Fatalf("openai.New: %v", err)
	}
	rt := exec.NewExecutor(provider, registry.NewRegistry(nil))
	var frames []*event.Frame
	_, _, err = callModelWithPolicy(context.Background(), nil, rt, []*model.Message{model.NewUserMessage("go")}, nil, true, func(f *event.Frame) {
		frames = append(frames, f)
	}, fastRetryPolicy())
	if err == nil {
		t.Fatal("callModel = nil error, want retryable 503 failure")
	}
	if hits != maxModelRetries+1 {
		t.Fatalf("HTTP hits = %d, want %d (1 initial + %d retries, no nested transport retries)", hits, maxModelRetries+1, maxModelRetries)
	}
	if notices := retryNotices(frames); len(notices) != maxModelRetries {
		t.Fatalf("retry notices = %d, want %d", len(notices), maxModelRetries)
	}
}

func TestCallModelRetryNoticeUsesPolicyMaxRetries(t *testing.T) {
	m := &flakyStreamModel{failTimes: 1, err: &model.ModelError{
		Code: model.CodeModelError, Model: "m", Message: "upstream HTTP 503", Retryable: true,
	}}
	rt := exec.NewExecutor(m, registry.NewRegistry(nil))
	var frames []*event.Frame
	if _, _, err := callModelWithPolicy(context.Background(), nil, rt, []*model.Message{model.NewUserMessage("go")}, nil, true, func(f *event.Frame) {
		frames = append(frames, f)
	}, modelRetryPolicy{maxRetries: 1, backoff: func(int) time.Duration { return 0 }}); err != nil {
		t.Fatalf("callModel: %v", err)
	}
	notices := retryNotices(frames)
	if len(notices) != 1 {
		t.Fatalf("retry notices = %d, want 1", len(notices))
	}
	if notices[0].Meta["max_retries"] != 1 || notices[0].Meta["attempt"] != 1 {
		t.Fatalf("notice meta = %+v, want attempt=1 max_retries=1", notices[0].Meta)
	}
}
