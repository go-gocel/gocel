package executor_test

import (
	"context"
	contract "github.com/go-gocel/gocel/contract"
	"testing"

	"github.com/go-gocel/gocel/internal/executor"
	"github.com/go-gocel/gocel/internal/registry"
	"github.com/go-gocel/gocel/protocol"
)

// screenshotTool implements executor.Callable + executor.WithResult, returning an
// image part alongside its text marker.
type screenshotTool struct{}

func (s *screenshotTool) Name() string           { return "screenshot" }
func (s *screenshotTool) Description() string    { return "capture a screenshot" }
func (s *screenshotTool) Schema() map[string]any { return map[string]any{"type": "object"} }
func (s *screenshotTool) Meta() protocol.ToolMeta {
	return protocol.ToolMeta{Kind: protocol.ToolKindFunction}
}
func (s *screenshotTool) Run(ctx context.Context, env contract.RunContext, args string) (string, error) {
	return "[screenshot:shot_1]", nil
}
func (s *screenshotTool) RunResult(ctx context.Context, env contract.RunContext, args string) (string, []protocol.ContentPart, error) {
	return "[screenshot:shot_1]", []protocol.ContentPart{
		protocol.NewImageDataPart("iVBORw0KGgo=", "image/png", "auto"),
	}, nil
}

func newScreenshotRuntime() *executor.Executor {
	reg := registry.New([]contract.Callable{&screenshotTool{}})
	return executor.New(&mockModel{}, reg)
}

func execScreenshot(t *testing.T, rt *executor.Executor) *protocol.Message {
	t.Helper()
	msgs, _ := rt.ExecTools(context.Background(), execCtx(), []*protocol.Call{
		{ID: "c1", Type: "function", Function: protocol.ToolCallFunction{Name: "screenshot", Arguments: "{}"}},
	})
	if len(msgs) != 1 {
		t.Fatalf("got %d messages, want 1", len(msgs))
	}
	return msgs[0]
}

// TestInterceptorToolResult_KeepsPartsWhenOnlyTextRewritten (P1 regression):
// an interceptor that rewrites only the result text must not wipe the tool's
// own multimodal parts.
func TestInterceptorToolResult_KeepsPartsWhenOnlyTextRewritten(t *testing.T) {
	rt := newScreenshotRuntime()
	rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		res, err := next(ctx, call)
		if err != nil {
			return res, err
		}
		res.Content = "sanitized:" + res.Content
		return res, nil
	})

	msg := execScreenshot(t, rt)
	if len(msg.ContentParts) != 1 || msg.ContentParts[0].Type != protocol.ContentTypeImageData {
		t.Fatalf("parts were lost: %+v", msg.ContentParts)
	}
	if msg.Content != "sanitized:[screenshot:shot_1]" {
		t.Fatalf("content = %q, want sanitized text", msg.Content)
	}
}

// TestInterceptorToolResult_ReplacesParts: an interceptor may attach its own
// parts in the same step.
func TestInterceptorToolResult_ReplacesParts(t *testing.T) {
	rt := newScreenshotRuntime()
	rt.OnInterceptor(func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		res, err := next(ctx, call)
		if err != nil {
			return res, err
		}
		res.Parts = []protocol.ContentPart{protocol.NewImageDataPart("AAAA", "image/jpeg", "high")}
		return res, nil
	})

	msg := execScreenshot(t, rt)
	if len(msg.ContentParts) != 1 {
		t.Fatalf("parts = %d, want 1", len(msg.ContentParts))
	}
	if got := msg.ContentParts[0].ImageData.MIMEType; got != "image/jpeg" {
		t.Fatalf("part mime = %q, want image/jpeg (interceptor-replaced)", got)
	}
}
