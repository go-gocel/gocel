package contract

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/protocol"
)

func writeReq(res protocol.Resource) protocol.Request {
	return protocol.Request{Effect: protocol.EffectWrite, Resource: res, Tool: "write"}
}

func readReq(res protocol.Resource) protocol.Request {
	return protocol.Request{Effect: protocol.EffectRead, Resource: res, Tool: "read"}
}

func wantKind(t *testing.T, p Policy, req protocol.Request, kind protocol.DecisionKind, why string) {
	t.Helper()
	if d := p.Decide(req); d.Kind != kind {
		t.Fatalf("%s: Decide = %+v, want %s", why, d, kind)
	}
}

// TestBuiltinPolicies pins the four verdict shapes a host reaches for first.
//
// TestBuiltinPolicies 固定宿主最先会用到的四种裁决形态。
func TestBuiltinPolicies(t *testing.T) {
	wantKind(t, AllowAll{}, writeReq(protocol.Path("/anywhere")), protocol.Allow, "AllowAll")
	wantKind(t, DenyAll{}, readReq(protocol.Path("/x")), protocol.Deny, "DenyAll")

	wantKind(t, ReadOnly{}, readReq(protocol.Path("/x")), protocol.Allow, "ReadOnly read")
	wantKind(t, ReadOnly{}, writeReq(protocol.Path("/x")), protocol.Deny, "ReadOnly write")
	wantKind(t, ReadOnly{}, protocol.Request{Effect: protocol.EffectExec}, protocol.Deny, "ReadOnly exec")

	in := Within{Scope: protocol.Scope{Paths: []protocol.Path{"/work"}}}
	wantKind(t, in, writeReq(protocol.Path("/work/a")), protocol.Allow, "Within inside")
	wantKind(t, in, writeReq(protocol.Path("/etc/passwd")), protocol.Deny, "Within outside")
	wantKind(t, in, protocol.Request{Effect: protocol.EffectExec, Resource: protocol.NoResource{}}, protocol.Allow, "Within no-resource")
}

// TestRulesFirstMatchWins pins the ordered-rule semantics and that an
// unmatched request falls through to Deny.
//
// TestRulesFirstMatchWins 固定有序规则语义，以及未命中的请求落入 Deny。
func TestRulesFirstMatchWins(t *testing.T) {
	p := Rules{List: []protocol.Rule{
		{Effect: protocol.EffectWrite, Scope: protocol.Scope{Paths: []protocol.Path{"/work/secret"}}, Decision: protocol.Deny, Reason: "secrets"},
		{Effect: protocol.EffectWrite, Scope: protocol.Scope{Paths: []protocol.Path{"/work"}}, Decision: protocol.Ask, Reason: "confirm writes"},
		{Effect: protocol.EffectRead, Decision: protocol.Allow},
	}}
	wantKind(t, p, writeReq(protocol.Path("/work/secret/k")), protocol.Deny, "narrow Deny above wide Ask")
	wantKind(t, p, writeReq(protocol.Path("/work/a")), protocol.Ask, "wide rule")
	wantKind(t, p, writeReq(protocol.Path("/elsewhere")), protocol.Deny, "unmatched")
	wantKind(t, p, readReq(protocol.Path("/etc/shadow")), protocol.Allow, "zero-scope rule matches any resource")
	wantKind(t, p, protocol.Request{Effect: protocol.EffectExec, Resource: protocol.NoResource{}}, protocol.Deny, "no rule for exec")
}

// TestIntersect pins the composition rule: any Deny wins, else any Ask, else
// Allow — and nil sides are skipped so a host can compose an absent user
// preference without special cases.
//
// TestIntersect 固定组合规则：任一 Deny 即 Deny，否则任一 Ask 即 Ask，否则 Allow——nil
// 侧被跳过，宿主无需特例即可组合缺省的用户偏好。
func TestIntersect(t *testing.T) {
	ask := PolicyFunc(func(protocol.Request) protocol.Decision {
		return protocol.Decision{Kind: protocol.Ask, Reason: "confirm"}
	})
	deny := ReadOnly{}
	req := writeReq(protocol.Path("/work/a"))

	wantKind(t, Intersect(AllowAll{}, ask), req, protocol.Ask, "Allow ∩ Ask")
	wantKind(t, Intersect(ask, AllowAll{}), req, protocol.Ask, "Ask ∩ Allow")
	wantKind(t, Intersect(AllowAll{}, deny), req, protocol.Deny, "Allow ∩ Deny")
	wantKind(t, Intersect(deny, ask), req, protocol.Deny, "Deny beats Ask")
	wantKind(t, Intersect(AllowAll{}, AllowAll{}), req, protocol.Allow, "Allow ∩ Allow")
	wantKind(t, Intersect(nil, AllowAll{}, nil), req, protocol.Allow, "nil sides skipped")
	wantKind(t, Intersect(), req, protocol.Deny, "nothing admits")
}

// TestProvidedIsAPolicy pins that the host's physical capability is judged
// through the same path as every other policy: an effect the host cannot
// produce is Deny, and composes with Intersect.
//
// TestProvidedIsAPolicy 固定宿主物理能力经与其他策略相同的路径裁决：宿主无法产生的
// 作用是 Deny，且可与 Intersect 组合。
func TestProvidedIsAPolicy(t *testing.T) {
	ro := Provided(protocol.NewEffectSet(protocol.EffectRead))
	wantKind(t, ro, readReq(protocol.Path("/x")), protocol.Allow, "provided read")
	wantKind(t, ro, writeReq(protocol.Path("/x")), protocol.Deny, "unprovided write")
	wantKind(t, Intersect(AllowAll{}, ro), writeReq(protocol.Path("/x")), protocol.Deny, "Provided bounds AllowAll")
}

// TestExplain pins that the built-in policies state what they admit: the
// renderer tells the model what the policy says about itself, so a policy
// without an explanation would leave the model guessing.
//
// TestExplain 固定内置策略陈述自己放行什么：渲染器把策略对自身的陈述告诉模型，
// 没有说明的策略会让模型只能猜。
func TestExplain(t *testing.T) {
	for _, p := range []Explainer{AllowAll{}, DenyAll{}, ReadOnly{}, Within{Scope: protocol.Scope{Paths: []protocol.Path{"/w"}}}} {
		if p.Explain() == "" {
			t.Errorf("%T.Explain() is empty", p)
		}
	}
	if got := (Within{Scope: protocol.Scope{Paths: []protocol.Path{"/w"}}}).Explain(); !strings.Contains(got, "/w") {
		t.Errorf("Within.Explain() = %q, want it to name the scope", got)
	}
	if _, ok := interface{}(Intersect(AllowAll{}, ReadOnly{})).(Explainer); ok {
		t.Fatal("Intersect has no single explanation; it must not claim one")
	}
}

// TestAdmitFailClosed pins the two things no policy overrides: a nil policy
// denies everything (the permissive default is the assembly root's explicit
// choice), and a resource the tool could not name is denied even by AllowAll.
//
// TestAdmitFailClosed 固定任何策略都不能覆盖的两件事：nil 策略拒绝一切（宽松默认是
// 组装根的显式选择），工具无法指明的资源即使 AllowAll 也拒绝。
func TestAdmitFailClosed(t *testing.T) {
	read := protocol.NewEffectSet(protocol.EffectRead)
	plain := func(e protocol.Effect) protocol.Request {
		return protocol.Request{Effect: e, Resource: protocol.NoResource{}, Tool: "t"}
	}
	if _, err := Admit(context.Background(), nil, nil, protocol.AllEffects(), read, plain); err == nil {
		t.Fatal("Admit(nil policy) must refuse")
	}
	lost := func(e protocol.Effect) protocol.Request {
		return protocol.Request{Effect: e, Resource: protocol.Unresolved{Err: "x"}, Tool: "t"}
	}
	var nae *NotAuthorizedError
	if _, err := Admit(context.Background(), nil, AllowAll{}, protocol.AllEffects(), read, lost); !errors.As(err, &nae) {
		t.Fatalf("Admit(unresolved under AllowAll) err = %v, want NotAuthorizedError", err)
	}
	if _, err := Admit(context.Background(), nil, AllowAll{}, protocol.AllEffects(), read, plain); err != nil {
		t.Fatalf("plain request under AllowAll refused: %v", err)
	}
}

// TestAdmitPropagatesSuspension pins that an Ask whose resolver suspends the
// run surfaces as ErrInputSuspended, not as a refusal: the kernel parks on
// that error and resumes from the pending record, so folding it into Deny
// would end the run instead of pausing it.
//
// TestAdmitPropagatesSuspension 固定：resolver 挂起运行的 Ask 以 ErrInputSuspended
// 浮出，而非拒绝：内核凭该错误停驻并从待决记录恢复，若把它折成 Deny，运行会结束而
// 不是暂停。
func TestAdmitPropagatesSuspension(t *testing.T) {
	ask := Rules{List: []protocol.Rule{{Effect: protocol.EffectWrite, Decision: protocol.Ask}}}
	rc := &suspendingRunCtx{}
	_, err := Admit(context.Background(), rc, ask, protocol.AllEffects(), protocol.NewEffectSet(protocol.EffectWrite),
		func(e protocol.Effect) protocol.Request { return protocol.Request{Effect: e, Resource: protocol.NoResource{}, Tool: "w"} })
	if !errors.Is(err, ErrInputSuspended) {
		t.Fatalf("Admit err = %v, want ErrInputSuspended", err)
	}
}

// suspendingRunCtx is a RunContext whose RequestInput suspends the run.
//
// suspendingRunCtx 是 RequestInput 挂起运行的 RunContext。
type suspendingRunCtx struct{ RunContext }

func (*suspendingRunCtx) RequestInput(context.Context, protocol.PendingInput) (protocol.Inbound, error) {
	return protocol.Inbound{}, ErrInputSuspended
}
