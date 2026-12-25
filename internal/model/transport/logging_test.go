package transport

import (
	"context"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type transportRecord struct {
	Message string
	Attrs   []slog.Attr
}

type recordSink struct {
	mu      sync.Mutex
	records []transportRecord
}

type sinkHandler struct {
	sink *recordSink
}

func (h sinkHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h sinkHandler) Handle(_ context.Context, r slog.Record) error {
	rec := transportRecord{Message: r.Message}
	r.Attrs(func(a slog.Attr) bool {
		rec.Attrs = append(rec.Attrs, a)
		return true
	})
	h.sink.mu.Lock()
	h.sink.records = append(h.sink.records, rec)
	h.sink.mu.Unlock()
	return nil
}
func (h sinkHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h sinkHandler) WithGroup(string) slog.Handler      { return h }

func (s *recordSink) logger() *slog.Logger { return slog.New(sinkHandler{sink: s}) }

func (s *recordSink) find(msg string) []slog.Attr {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.records {
		if r.Message == msg {
			return r.Attrs
		}
	}
	return nil
}

func TestTransportLogsTruncatedRequestBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	sink := &recordSink{}
	tr := NewTransport(TransportConfig{BaseURL: srv.URL, Model: "m"})
	ctx := obs.ContextWithLogger(context.Background(), sink.logger())
	body := []byte(`{"pad":"` + strings.Repeat("x", 9000) + `"}`)
	if _, _, err := tr.Do(ctx, http.MethodPost, "/x", nil, body); err != nil {
		t.Fatalf("Do: %v", err)
	}
	var reqBody, respBody string
	for _, a := range sink.find("http request started") {
		if a.Key == "request_body" {
			reqBody = a.Value.String()
		}
	}
	for _, a := range sink.find("http request finished") {
		if a.Key == "response_body" {
			respBody = a.Value.String()
		}
	}
	if !strings.HasSuffix(reqBody, "…[truncated]") {
		t.Fatalf("request body was not truncated: %q", reqBody)
	}
	if respBody != `{"ok":true}` {
		t.Fatalf("response body = %q", respBody)
	}
}

func TestTransportLogsTruncatedResponseBodyAndRedactsAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("y", 9000)))
	}))
	defer srv.Close()

	sink := &recordSink{}
	tr := NewTransport(TransportConfig{BaseURL: srv.URL, Model: "m", APIKey: "secret-api-key"})
	ctx := obs.ContextWithLogger(context.Background(), sink.logger())
	if _, _, err := tr.Do(ctx, http.MethodPost, "/x", nil, []byte(`{"ok":true}`)); err != nil {
		t.Fatalf("Do: %v", err)
	}
	var respBody string
	for _, a := range sink.find("http request finished") {
		if a.Key == "response_body" {
			respBody = a.Value.String()
		}
	}
	if !strings.HasSuffix(respBody, "…[truncated]") {
		t.Fatalf("response body was not truncated: %q", respBody)
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	for _, r := range sink.records {
		for _, a := range r.Attrs {
			if strings.Contains(a.Value.String(), "secret-api-key") || strings.EqualFold(a.Key, "Authorization") {
				t.Fatalf("transport record %q leaked authentication data in attr %q", r.Message, a.Key)
			}
		}
	}
}
