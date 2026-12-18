package exec

import (
	"context"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/model"
	"strings"
	"testing"
)

// Regression: a panicking module interceptor must surface as an error, never
// crash the host process (C3). The single Interceptor replaced the phase-hook
// mechanism; it carries the same containment guarantee.
func TestInterceptorPanicBecomesError(t *testing.T) {
	rt := NewExecutor(&mockModel{}, nil)
	rt.OnInterceptor(func(context.Context, extension.Run, *extension.Call, extension.Next) (*extension.CallResult, error) {
		panic("interceptor bug")
	})
	_, _, err := rt.CallModel(context.Background(), nil, []*model.Message{model.NewUserMessage("hi")})
	if err == nil || !strings.Contains(err.Error(), "panicked") {
		t.Fatalf("CallModel err = %v, want a panic error", err)
	}
}
