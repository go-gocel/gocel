package contract_test

import (
	"context"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/contract"
)

// TestDispatchCallOnionOrder pins D8: the first registered interceptor is
// outermost — it enters first and exits last.
func TestDispatchCallOnionOrder(t *testing.T) {
	var order []string
	mk := func(name string) contract.Interceptor {
		return func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
			order = append(order, name+":enter")
			res, err := next(ctx, call)
			order = append(order, name+":exit")
			return res, err
		}
	}
	terminal := func(ctx context.Context, call *contract.Call) (*contract.CallResult, error) {
		order = append(order, "terminal")
		return &contract.CallResult{Content: "ok"}, nil
	}

	res, err := contract.DispatchCall(nil, []contract.Interceptor{mk("a"), mk("b")}, terminal)(context.Background(), &contract.Call{Kind: contract.CallKindTool})
	if err != nil || res == nil || res.Content != "ok" {
		t.Fatalf("result = (%v, %v), want ok", res, err)
	}
	if got := strings.Join(order, ","); got != "a:enter,b:enter,terminal,b:exit,a:exit" {
		t.Fatalf("order = %q", got)
	}
}

// TestDispatchCallAbortWithoutNext verifies an interceptor can short-circuit
// by returning without calling next; the terminal never runs.
func TestDispatchCallAbortWithoutNext(t *testing.T) {
	terminalRan := false
	terminal := func(ctx context.Context, call *contract.Call) (*contract.CallResult, error) {
		terminalRan = true
		return &contract.CallResult{Content: "reached"}, nil
	}
	deny := func(ctx context.Context, runCtx contract.RunContext, call *contract.Call, next contract.Next) (*contract.CallResult, error) {
		return &contract.CallResult{Content: "denied"}, nil
	}

	res, err := contract.DispatchCall(nil, []contract.Interceptor{deny}, terminal)(context.Background(), &contract.Call{Kind: contract.CallKindTool})
	if err != nil || res.Content != "denied" {
		t.Fatalf("result = (%v, %v), want denied", res, err)
	}
	if terminalRan {
		t.Fatal("terminal ran despite interception")
	}
}

// TestDispatchCallSkipsNil verifies nil interceptors are transparent.
func TestDispatchCallSkipsNil(t *testing.T) {
	called := false
	terminal := func(ctx context.Context, call *contract.Call) (*contract.CallResult, error) {
		called = true
		return &contract.CallResult{Content: "ok"}, nil
	}
	if _, err := contract.DispatchCall(nil, []contract.Interceptor{nil, nil}, terminal)(context.Background(), &contract.Call{}); err != nil {
		t.Fatalf("err = %v", err)
	}
	if !called {
		t.Fatal("terminal did not run")
	}
}
