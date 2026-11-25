package executor_test

import (
	"context"
	"errors"
	"testing"

	contract "github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/executor"
	"github.com/go-gocel/gocel/internal/registry"
	"github.com/go-gocel/gocel/protocol"
)

// TestExecTools_StopInterceptor pins ④'s tool-position wiring: a tool-call
// interceptor returning a StopError surfaces as ExecTools' control error with
// no committed tool message, so the engine can halt the run orderly instead of
// folding the signal into a tool failure.
//
// TestExecTools_StopInterceptor 钉住 ④ 的工具位接线：工具调用拦截器返回
// StopError 时，它作为 ExecTools 的控制错误浮出且不提交任何工具消息，使引擎能有
// 序停止运行，而非把信号折成工具失败。
func TestExecTools_StopInterceptor(t *testing.T) {
	reg := registry.New([]contract.Callable{&flakyTool{name: "danger"}})
	stop := func(context.Context, contract.RunContext, *contract.Call, contract.Next) (*contract.CallResult, error) {
		return nil, contract.StopRun("guard: budget")
	}
	rt := executor.New(&mockModel{}, reg, executor.WithInterceptors(stop))

	msgs, err := rt.ExecTools(context.Background(), execCtx(), []*protocol.Call{
		{ID: "c1", Type: "function", Function: protocol.ToolCallFunction{Name: "danger", Arguments: "{}"}},
	})
	if len(msgs) != 0 {
		t.Fatalf("a stopped batch must commit no message, got %d", len(msgs))
	}
	var se *contract.StopError
	if !errors.As(err, &se) || se.Reason != "guard: budget" {
		t.Fatalf("ExecTools err = %v, want a StopError carrying the reason", err)
	}
	if !errors.Is(err, contract.ErrStopRun) {
		t.Fatal("the stop error must match the ErrStopRun sentinel")
	}
}
