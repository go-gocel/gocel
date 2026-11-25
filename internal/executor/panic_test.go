package executor_test

import (
	"context"
	"strings"
	"testing"

	contract "github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/executor"
	"github.com/go-gocel/gocel/protocol"
)

// Regression: a panicking module interceptor must surface as an error, never
// crash the host process (C3). The single Interceptor replaced the phase-hook
// mechanism; it carries the same containment guarantee.
func TestInterceptorPanicBecomesError(t *testing.T) {
	rt := executor.New(&mockModel{}, nil)
	rt.OnInterceptor(func(context.Context, contract.RunContext, *contract.Call, contract.Next) (*contract.CallResult, error) {
		panic("interceptor bug")
	})
	_, _, err := rt.CallModel(context.Background(), nil, []*protocol.Message{protocol.NewUserMessage("hi")})
	if err == nil || !strings.Contains(err.Error(), "panicked") {
		t.Fatalf("CallModel err = %v, want a panic error", err)
	}
}
