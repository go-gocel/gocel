package admission

import (
	"strings"
	"testing"
)

func writeReq(res Resource) Request {
	return Request{Effect: EffectWrite, Resource: res, Tool: "write"}
}

func readReq(res Resource) Request {
	return Request{Effect: EffectRead, Resource: res, Tool: "read"}
}

func wantKind(t *testing.T, p Policy, req Request, kind DecisionKind, why string) {
	t.Helper()
	if d := p.Decide(req); d.Kind != kind {
		t.Fatalf("%s: Decide = %+v, want %s", why, d, kind)
	}
}

// TestBuiltinPolicies pins the four verdict shapes a host reaches for first.
//
// TestBuiltinPolicies 固定宿主最先会用到的四种裁决形态。
func TestBuiltinPolicies(t *testing.T) {
	wantKind(t, AllowAll{}, writeReq(Path("/anywhere")), Allow, "AllowAll")
	wantKind(t, DenyAll{}, readReq(Path("/x")), Deny, "DenyAll")

	wantKind(t, ReadOnly{}, readReq(Path("/x")), Allow, "ReadOnly read")
	wantKind(t, ReadOnly{}, writeReq(Path("/x")), Deny, "ReadOnly write")
	wantKind(t, ReadOnly{}, Request{Effect: EffectExec}, Deny, "ReadOnly exec")

	in := Within{Scope: Scope{Paths: []Path{"/work"}}}
	wantKind(t, in, writeReq(Path("/work/a")), Allow, "Within inside")
	wantKind(t, in, writeReq(Path("/etc/passwd")), Deny, "Within outside")
	wantKind(t, in, Request{Effect: EffectExec, Resource: NoResource{}}, Allow, "Within no-resource")
}

// TestRulesFirstMatchWins pins the ordered-rule semantics and that an
// unmatched request falls through to Deny.
//
// TestRulesFirstMatchWins 固定有序规则语义，以及未命中的请求落入 Deny。
func TestRulesFirstMatchWins(t *testing.T) {
	p := Rules{List: []Rule{
		{Effect: EffectWrite, Scope: Scope{Paths: []Path{"/work/secret"}}, Decision: Deny, Reason: "secrets"},
		{Effect: EffectWrite, Scope: Scope{Paths: []Path{"/work"}}, Decision: Ask, Reason: "confirm writes"},
		{Effect: EffectRead, Decision: Allow},
	}}
	wantKind(t, p, writeReq(Path("/work/secret/k")), Deny, "narrow Deny above wide Ask")
	wantKind(t, p, writeReq(Path("/work/a")), Ask, "wide rule")
	wantKind(t, p, writeReq(Path("/elsewhere")), Deny, "unmatched")
	wantKind(t, p, readReq(Path("/etc/shadow")), Allow, "zero-scope rule matches any resource")
	wantKind(t, p, Request{Effect: EffectExec, Resource: NoResource{}}, Deny, "no rule for exec")
}

// TestIntersect pins the composition rule: any Deny wins, else any Ask, else
// Allow — and nil sides are skipped so a host can compose an absent user
// preference without special cases.
//
// TestIntersect 固定组合规则：任一 Deny 即 Deny，否则任一 Ask 即 Ask，否则 Allow——nil
// 侧被跳过，宿主无需特例即可组合缺省的用户偏好。
func TestIntersect(t *testing.T) {
	ask := PolicyFunc(func(Request) Decision {
		return Decision{Kind: Ask, Reason: "confirm"}
	})
	deny := ReadOnly{}
	req := writeReq(Path("/work/a"))

	wantKind(t, Intersect(AllowAll{}, ask), req, Ask, "Allow ∩ Ask")
	wantKind(t, Intersect(ask, AllowAll{}), req, Ask, "Ask ∩ Allow")
	wantKind(t, Intersect(AllowAll{}, deny), req, Deny, "Allow ∩ Deny")
	wantKind(t, Intersect(deny, ask), req, Deny, "Deny beats Ask")
	wantKind(t, Intersect(AllowAll{}, AllowAll{}), req, Allow, "Allow ∩ Allow")
	wantKind(t, Intersect(nil, AllowAll{}, nil), req, Allow, "nil sides skipped")
	wantKind(t, Intersect(), req, Deny, "nothing admits")
}

// TestProvidedIsAPolicy pins that the host's physical capability is judged
// through the same path as every other policy: an effect the host cannot
// produce is Deny, and composes with Intersect.
//
// TestProvidedIsAPolicy 固定宿主物理能力经与其他策略相同的路径裁决：宿主无法产生的
// 作用是 Deny，且可与 Intersect 组合。
func TestProvidedIsAPolicy(t *testing.T) {
	ro := Provided(NewEffectSet(EffectRead))
	wantKind(t, ro, readReq(Path("/x")), Allow, "provided read")
	wantKind(t, ro, writeReq(Path("/x")), Deny, "unprovided write")
	wantKind(t, Intersect(AllowAll{}, ro), writeReq(Path("/x")), Deny, "Provided bounds AllowAll")
}

// TestExplain pins that the built-in policies state what they admit: the
// renderer tells the model what the policy says about itself, so a policy
// without an explanation would leave the model guessing.
//
// TestExplain 固定内置策略陈述自己放行什么：渲染器把策略对自身的陈述告诉模型，
// 没有说明的策略会让模型只能猜。
func TestExplain(t *testing.T) {
	for _, p := range []Explainer{AllowAll{}, DenyAll{}, ReadOnly{}, Within{Scope: Scope{Paths: []Path{"/w"}}}} {
		if p.Explain() == "" {
			t.Errorf("%T.Explain() is empty", p)
		}
	}
	if got := (Within{Scope: Scope{Paths: []Path{"/w"}}}).Explain(); !strings.Contains(got, "/w") {
		t.Errorf("Within.Explain() = %q, want it to name the scope", got)
	}
	if _, ok := interface{}(Intersect(AllowAll{}, ReadOnly{})).(Explainer); ok {
		t.Fatal("Intersect has no single explanation; it must not claim one")
	}
}
