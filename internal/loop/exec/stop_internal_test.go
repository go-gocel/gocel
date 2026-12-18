package exec

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/registry"
	"github.com/go-gocel/gocel/internal/toolexec"
	"github.com/go-gocel/gocel/model"
	"testing"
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
	reg := registry.NewRegistry([]extension.Callable{&flakyTool{name: "danger"}})
	stop := func(context.Context, extension.Run, *extension.Call, extension.Next) (*extension.CallResult, error) {
		return nil, toolexec.StopRun("guard: budget")
	}
	rt := NewExecutor(&mockModel{}, reg)
	rt.OnInterceptor(stop)

	msgs, err := rt.ExecTools(context.Background(), execCtx(), []*model.Call{
		{ID: "c1", Type: "function", Function: model.ToolCallFunction{Name: "danger", Arguments: "{}"}},
	})
	if len(msgs) != 0 {
		t.Fatalf("a stopped batch must commit no message, got %d", len(msgs))
	}
	var se *toolexec.StopError
	if !errors.As(err, &se) || se.Reason != "guard: budget" {
		t.Fatalf("ExecTools err = %v, want a StopError carrying the reason", err)
	}
	if !errors.Is(err, toolexec.ErrStopRun) {
		t.Fatal("the stop error must match the ErrStopRun sentinel")
	}
}
