package input

import (
	"context"
	"errors"
	"testing"
)

// stubResolver is a test InputResolver returning a fixed verdict and counting
// calls.
//
// stubResolver 是测试用 InputResolver：返回固定裁决并计数调用。
type stubResolver struct {
	in    Inbound
	err   error
	calls int
}

func (s *stubResolver) ResolveInput(context.Context, Run, PendingInput) (Inbound, error) {
	s.calls++
	return s.in, s.err
}

// TestInProcessResolverFailsClosedWithoutChannel pins the default strategy's
// fail-closed contract: no channel means no answer.
//
// TestInProcessResolverFailsClosedWithoutChannel 钉住默认策略的 fail-closed 契约：
// 无通道即无答案。
func TestInProcessResolverFailsClosedWithoutChannel(t *testing.T) {
	if _, err := InProcessResolver().ResolveInput(context.Background(), nil, PendingInput{}); !errors.Is(err, ErrInputUnavailable) {
		t.Fatalf("err = %v, want ErrInputUnavailable", err)
	}
}

// TestEscalateFallsThroughOnError proves escalation: a failing primary hands
// off to the next tier.
//
// TestEscalateFallsThroughOnError 证明升级：失败的上一层交给下一层。
func TestEscalateFallsThroughOnError(t *testing.T) {
	primary := &stubResolver{err: errors.New("timeout")}
	secondary := &stubResolver{in: Inbound{Content: "approve"}}
	got, err := Escalate(primary, secondary).ResolveInput(context.Background(), nil, PendingInput{})
	if err != nil || got.Content != "approve" {
		t.Fatalf("got %+v, %v; want approve", got, err)
	}
	if primary.calls != 1 || secondary.calls != 1 {
		t.Fatalf("calls = %d/%d, want 1/1", primary.calls, secondary.calls)
	}
}

// TestEscalateStopsOnFirstAnswer proves the chain stops at the first tier that
// answers.
//
// TestEscalateStopsOnFirstAnswer 证明链在首个给出答案的层停止。
func TestEscalateStopsOnFirstAnswer(t *testing.T) {
	primary := &stubResolver{in: Inbound{Content: "approve"}}
	secondary := &stubResolver{err: errors.New("must not run")}
	got, err := Escalate(primary, secondary).ResolveInput(context.Background(), nil, PendingInput{})
	if err != nil || got.Content != "approve" || secondary.calls != 0 {
		t.Fatalf("got %+v, %v; secondary calls = %d", got, err, secondary.calls)
	}
}

// TestEscalateSuspensionShortCircuits proves a parked run is a decision, not a
// failure: the chain propagates the suspension without escalating.
//
// TestEscalateSuspensionShortCircuits 证明停驻的运行为决定而非失败：链原样传播
// 挂起信号而不升级。
func TestEscalateSuspensionShortCircuits(t *testing.T) {
	primary := &stubResolver{err: ErrInputSuspended}
	secondary := &stubResolver{in: Inbound{Content: "approve"}}
	_, err := Escalate(primary, secondary).ResolveInput(context.Background(), nil, PendingInput{})
	if !errors.Is(err, ErrInputSuspended) {
		t.Fatalf("err = %v, want ErrInputSuspended", err)
	}
	if secondary.calls != 0 {
		t.Fatalf("secondary must not run after a suspension, calls = %d", secondary.calls)
	}
}

// TestEscalateAllFailReturnsLastError proves the chain stays fail-closed: when
// every tier fails, the last error surfaces.
//
// TestEscalateAllFailReturnsLastError 证明链保持 fail-closed：全部层失败时，
// 最后一个错误浮出。
func TestEscalateAllFailReturnsLastError(t *testing.T) {
	last := errors.New("second")
	_, err := Escalate(&stubResolver{err: errors.New("first")}, &stubResolver{err: last}).
		ResolveInput(context.Background(), nil, PendingInput{})
	if !errors.Is(err, last) {
		t.Fatalf("err = %v, want the last error", err)
	}
}

// TestEscalateSkipsNilAndCollapses pins the constructor's shape rules: nil
// entries are skipped, no resolvers yield nil, and a single resolver is
// returned as-is.
//
// TestEscalateSkipsNilAndCollapses 钉住构造函数形态规则：nil 项被跳过，无解析器
// 得 nil，单个解析器原样返回。
func TestEscalateSkipsNilAndCollapses(t *testing.T) {
	if Escalate(nil) != nil {
		t.Fatal("no resolvers must yield nil")
	}
	r := &stubResolver{}
	if Escalate(nil, r) != InputResolver(r) {
		t.Fatal("a single non-nil resolver must be returned as-is")
	}
}
