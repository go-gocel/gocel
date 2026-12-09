package contract_test

import (
	"testing"

	"github.com/go-gocel/gocel/contract"

	"github.com/go-gocel/gocel/protocol"
)

// policyRunCtx is a minimal RunContext exposing only the two things a Policy
// may read: the run's facts and the installed policy. The embedded (nil)
// RunContext satisfies the rest of the interface; overriding Facts and Policy
// keeps the test honest about what reaches a Grant.
//
// policyRunCtx 是最小 RunContext，只暴露策略可读的两样：运行的 facts 与已装策略。
// 内嵌（nil）的 RunContext 满足接口其余方法；覆写 Facts 与 Policy 使测试如实
// 反映 Grant 能读到什么。
type policyRunCtx struct {
	contract.RunContext
	policy contract.Policy
	facts  protocol.RuntimeFacts
}

func (r *policyRunCtx) Policy() contract.Policy      { return r.policy }
func (r *policyRunCtx) Facts() protocol.RuntimeFacts { return r.facts }

// fixedPolicy grants one effect set regardless of the call — the simplest
// data-shaped Policy, used to pin the pure admission rule.
//
// fixedPolicy 无视调用、固定授予一个副作用集——最简单的数据形 Policy，用来钉住
// 纯准入规则。
type fixedPolicy protocol.EffectSet

func (p fixedPolicy) Grant(runCtx contract.RunContext, call *protocol.Call, required protocol.EffectSet) protocol.EffectSet {
	return protocol.EffectSet(p)
}

// cwdPolicy grants everything only when the run's cwd is /work; it exists to
// prove the run context reaches Grant (the blueprint's Authorizer.Check(runCtx,
// call) contract).
//
// cwdPolicy 仅当运行 cwd 为 /work 时授予全部；用于证明运行上下文抵达 Grant
// （蓝图的 Authorizer.Check(runCtx, call) 契约）。
type cwdPolicy struct{}

func (cwdPolicy) Grant(runCtx contract.RunContext, call *protocol.Call, required protocol.EffectSet) protocol.EffectSet {
	if runCtx != nil && runCtx.Facts().CWD == "/work" {
		return protocol.AllEffects()
	}
	return protocol.NewEffectSet(protocol.EffectRead)
}

// echoRequiredPolicy grants exactly the required set it is handed, proving the
// resolved tool effects reach Grant.
//
// echoRequiredPolicy 原样授予被交给的 required 集，证明已解析的工具副作用抵达
// Grant。
type echoRequiredPolicy struct{}

func (echoRequiredPolicy) Grant(runCtx contract.RunContext, call *protocol.Call, required protocol.EffectSet) protocol.EffectSet {
	return required
}

// TestAuthorizeAllowsRequiredWithinGrantedAndProvided pins the single
// admission rule: required ⊆ (granted ∩ provided) ⇒ allow.
func TestAuthorizeAllowsRequiredWithinGrantedAndProvided(t *testing.T) {
	ctx := &policyRunCtx{policy: fixedPolicy(protocol.NewEffectSet(protocol.EffectRead, protocol.EffectWrite))}
	d := contract.Authorize(ctx, &protocol.Call{}, protocol.NewEffectSet(protocol.EffectRead), protocol.AllEffects())
	if !d.Allow {
		t.Fatalf("read within granted∩provided must be allowed: %+v", d)
	}
}

// TestAuthorizeDeniesRequiredBeyondGranted: a tool that declares more effect
// than the run is granted is refused.
func TestAuthorizeDeniesRequiredBeyondGranted(t *testing.T) {
	ctx := &policyRunCtx{policy: fixedPolicy(protocol.NewEffectSet(protocol.EffectRead))}
	d := contract.Authorize(ctx, &protocol.Call{}, protocol.NewEffectSet(protocol.EffectWrite), protocol.AllEffects())
	if d.Allow {
		t.Fatal("write beyond a read-only grant must be denied")
	}
	if d.Reason == "" {
		t.Fatal("a denial must carry a reason")
	}
}

// TestAuthorizeDeniesRequiredBeyondProvided: even a fully granted run cannot
// exercise an effect the host cannot physically provide (sandbox).
func TestAuthorizeDeniesRequiredBeyondProvided(t *testing.T) {
	ctx := &policyRunCtx{policy: fixedPolicy(protocol.AllEffects())}
	d := contract.Authorize(ctx, &protocol.Call{}, protocol.NewEffectSet(protocol.EffectExec), protocol.NewEffectSet(protocol.EffectRead))
	if d.Allow {
		t.Fatal("exec beyond a read-only host must be denied")
	}
}

// TestAuthorizeWithNilRunContextGrantsNothing: the pure rule is strict; the
// permissive default lives at the assembly boundary, never inside the check.
func TestAuthorizeWithNilRunContextGrantsNothing(t *testing.T) {
	if contract.Authorize(nil, &protocol.Call{}, protocol.NewEffectSet(protocol.EffectRead), protocol.AllEffects()).Allow {
		t.Fatal("a nil contract.RunContext grants nothing")
	}
	if !contract.Authorize(nil, &protocol.Call{}, 0, protocol.AllEffects()).Allow {
		t.Fatal("a call requiring nothing is always admissible")
	}
}

// TestAuthorizePolicySeesRunFacts pins that the run's facts reach the policy —
// the reason Authorize takes the RunContext rather than a bare Policy.
func TestAuthorizePolicySeesRunFacts(t *testing.T) {
	inWork := &policyRunCtx{policy: cwdPolicy{}, facts: protocol.RuntimeFacts{CWD: "/work"}}
	if d := contract.Authorize(inWork, &protocol.Call{}, protocol.NewEffectSet(protocol.EffectWrite), protocol.AllEffects()); !d.Allow {
		t.Fatalf("write under /work must be allowed: %+v", d)
	}
	outside := &policyRunCtx{policy: cwdPolicy{}, facts: protocol.RuntimeFacts{CWD: "/home"}}
	if d := contract.Authorize(outside, &protocol.Call{}, protocol.NewEffectSet(protocol.EffectWrite), protocol.AllEffects()); d.Allow {
		t.Fatalf("write outside /work must be denied: %+v", d)
	}
}

// TestAuthorizePolicySeesRequiredEffects pins that the resolved tool effects
// reach the policy, so a rule can reason about what a call would do.
func TestAuthorizePolicySeesRequiredEffects(t *testing.T) {
	ctx := &policyRunCtx{policy: echoRequiredPolicy{}}
	required := protocol.NewEffectSet(protocol.EffectWrite)
	if d := contract.Authorize(ctx, &protocol.Call{}, required, protocol.AllEffects()); !d.Allow {
		t.Fatalf("echo-required policy must allow the required set: %+v", d)
	}
}

// TestTightenIntersectsVerdicts pins the delegation ceiling: the tightened
// policy grants only what both sides grant, so a permissive child under a
// restrictive parent cannot widen.
//
// TestTightenIntersectsVerdicts 钉住委派天花板：收紧后的策略仅授予双方都授予的，
// 故宽松子运行在严格父之下无法放大。
func TestTightenIntersectsVerdicts(t *testing.T) {
	parent := fixedPolicy(protocol.NewEffectSet(protocol.EffectRead))
	child := fixedPolicy(protocol.NewEffectSet(protocol.EffectRead, protocol.EffectWrite))
	got := contract.Tighten(parent, child).Grant(nil, &protocol.Call{}, 0)
	want := protocol.NewEffectSet(protocol.EffectRead)
	if got != want {
		t.Fatalf("contract.Tighten(read).Grant = %s, want %s", got, want)
	}
}

// TestTightenNilSideImposesNoCeiling pins the total helper contract: a nil side
// returns the other side unchanged.
//
// TestTightenNilSideImposesNoCeiling 钉住全函数契约：nil 侧原样返回另一侧。
func TestTightenNilSideImposesNoCeiling(t *testing.T) {
	child := fixedPolicy(protocol.NewEffectSet(protocol.EffectRead))
	if got := contract.Tighten(nil, child).Grant(nil, &protocol.Call{}, 0); got != protocol.NewEffectSet(protocol.EffectRead) {
		t.Fatalf("contract.Tighten(nil, child) = %s, want the child", got)
	}
	parent := fixedPolicy(protocol.NewEffectSet(protocol.EffectWrite))
	if got := contract.Tighten(parent, nil).Grant(nil, &protocol.Call{}, 0); got != protocol.NewEffectSet(protocol.EffectWrite) {
		t.Fatalf("contract.Tighten(parent, nil) = %s, want the parent", got)
	}
	if contract.Tighten(nil, nil) != nil {
		t.Fatal("contract.Tighten(nil, nil) must be nil")
	}
}

// TestReadOnlyEffectsGrantsOnlyRead pins the read-only policy: it grants the
// read effect and nothing else, so a write or exec call is denied by
// Authorize while a read passes.
//
// TestReadOnlyEffectsGrantsOnlyRead 固定只读策略：它只授予 read 副作用，其余一概
// 不授予，故写与执行调用被 Authorize 拒绝，读取放行。
func TestReadOnlyEffectsGrantsOnlyRead(t *testing.T) {
	var p contract.ReadOnlyEffects
	granted := p.Grant(&policyRunCtx{}, &protocol.Call{}, protocol.AllEffects())
	want := protocol.NewEffectSet(protocol.EffectRead)
	if granted != want {
		t.Fatalf("granted = %v, want %v", granted, want)
	}
	if d := contract.Authorize(&policyRunCtx{policy: p}, &protocol.Call{}, protocol.NewEffectSet(protocol.EffectWrite), protocol.AllEffects()); d.Allow {
		t.Fatal("write must be denied under read-only policy")
	}
	if d := contract.Authorize(&policyRunCtx{policy: p}, &protocol.Call{}, protocol.NewEffectSet(protocol.EffectRead), protocol.AllEffects()); !d.Allow {
		t.Fatalf("read must be allowed under read-only policy: %+v", d)
	}
}
