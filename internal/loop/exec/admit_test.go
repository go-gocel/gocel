package exec

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/event"
	"log/slog"
)

// denies everything (the permissive default is the assembly root's explicit
// choice), and a resource the tool could not name is denied even by AllowAll.
//
// TestAdmitFailClosed 固定任何策略都不能覆盖的两件事：nil 策略拒绝一切（宽松默认是
// 组装根的显式选择），工具无法指明的资源即使 AllowAll 也拒绝。
func TestAdmitFailClosed(t *testing.T) {
	read := admission.NewEffectSet(admission.EffectRead)
	plain := func(e admission.Effect, _ string) admission.Request {
		return admission.Request{Effect: e, Resource: admission.NoResource{}, Tool: "t"}
	}
	if _, _, err := Admit(context.Background(), nil, nil, admission.AllEffects(), read, "", plain); err == nil {
		t.Fatal("Admit(nil policy) must refuse")
	}
	lost := func(e admission.Effect, _ string) admission.Request {
		return admission.Request{Effect: e, Resource: admission.Unresolved{Err: "x"}, Tool: "t"}
	}
	var nae *NotAuthorizedError
	if _, _, err := Admit(context.Background(), nil, admission.AllowAll{}, admission.AllEffects(), read, "", lost); !errors.As(err, &nae) {
		t.Fatalf("Admit(unresolved under AllowAll) err = %v, want NotAuthorizedError", err)
	}
	if _, _, err := Admit(context.Background(), nil, admission.AllowAll{}, admission.AllEffects(), read, "", plain); err != nil {
		t.Fatalf("plain request under AllowAll refused: %v", err)
	}
}

// TestAdmitUnresolvedCarriesReason pins that a refusal caused by an
// unresolvable resource tells the caller WHY: the resolver's underlying
// error (e.g. "path escapes the workspace root") must reach the
// NotAuthorizedError reason, or the model cannot self-correct — it only
// learns the call failed, never that the path was out of bounds.
//
// TestAdmitUnresolvedCarriesReason 固定：资源不可解析导致的拒绝必须告诉调用方
// 原因——解析器的底层错误（如「路径逃逸工作区根」）必须抵达 NotAuthorizedError
// 的 Reason，否则模型无法自我纠正：它只知道调用失败，永远不知道路径越界。
func TestAdmitUnresolvedCarriesReason(t *testing.T) {
	read := admission.NewEffectSet(admission.EffectRead)
	lost := func(e admission.Effect, _ string) admission.Request {
		return admission.Request{Effect: e, Resource: admission.Unresolved{Err: "path escapes the workspace root"}, Tool: "t"}
	}
	var nae *NotAuthorizedError
	if _, _, err := Admit(context.Background(), nil, admission.AllowAll{}, admission.AllEffects(), read, "{}", lost); !errors.As(err, &nae) {
		t.Fatalf("Admit(unresolved) err = %v, want NotAuthorizedError", err)
	} else if !strings.Contains(nae.Reason, "escapes the workspace root") {
		t.Fatalf("reason %q drops the resolver's underlying error", nae.Reason)
	}
}

// TestAdmitPropagatesSuspension pins that an Ask whose resolver suspends the
// run surfaces as runctx.ErrInputSuspended, not as a refusal: the kernel parks on
// that error and resumes from the pending record, so folding it into Deny
// would end the run instead of pausing it.
//
// TestAdmitPropagatesSuspension 固定：resolver 挂起运行的 Ask 以 runctx.ErrInputSuspended
// 浮出，而非拒绝：内核凭该错误停驻并从待决记录恢复，若把它折成 Deny，运行会结束而
// 不是暂停。
func TestAdmitPropagatesSuspension(t *testing.T) {
	ask := admission.Rules{List: []admission.Rule{{Effect: admission.EffectWrite, Decision: admission.Ask}}}
	rc := &suspendingRunCtx{}
	_, _, err := Admit(context.Background(), rc, ask, admission.AllEffects(), admission.NewEffectSet(admission.EffectWrite), "",
		func(e admission.Effect, _ string) admission.Request {
			return admission.Request{Effect: e, Resource: admission.NoResource{}, Tool: "w"}
		})
	if !errors.Is(err, runctx.ErrInputSuspended) {
		t.Fatalf("Admit err = %v, want runctx.ErrInputSuspended", err)
	}
}

// suspendingRunCtx is a runctx.RunContext whose RequestInput suspends the run.
//
// suspendingRunCtx 是 RequestInput 挂起运行的 runctx.RunContext。
type suspendingRunCtx struct{ runctx.RunContext }

func (*suspendingRunCtx) RequestInput(context.Context, event.PendingInput) (event.Inbound, error) {
	return event.Inbound{}, runctx.ErrInputSuspended
}

func (*suspendingRunCtx) Logger() *slog.Logger { return obs.Or(nil) }
func (*suspendingRunCtx) SessionID() string    { return "" }
func (*suspendingRunCtx) Invocation() string   { return "" }
func (*suspendingRunCtx) RunPath() string      { return "" }

type rc struct {
	runctx.RunContext
	reply event.Inbound
	err   error
	tool  string
}

func (r *rc) RequestInput(_ context.Context, req event.PendingInput) (event.Inbound, error) {
	r.tool = req.Tool
	return r.reply, r.err
}

func (*rc) Logger() *slog.Logger { return obs.Or(nil) }
func (*rc) SessionID() string    { return "" }
func (*rc) Invocation() string   { return "" }
func (*rc) RunPath() string      { return "" }

// TestAdmitMatrix pins Admit over the full input space: every policy shape,
// provided, resource kind, and human reply, including the fail-closed cells
// (nil policy, unresolvable resource, nobody to ask) and the precedence
// between an unresolvable resource and an Ask that would have approved it.
//
// TestAdmitMatrix 固定 Admit 在完整输入空间上的行为：每种策略形态、provided、资源种类
// 与人的回复，含 fail-closed 的格子（nil 策略、无法解析的资源、无人可问），以及无法
// 解析的资源与本会批准的 Ask 之间的优先级。
func TestAdmitMatrix(t *testing.T) {
	all := admission.AllEffects()
	write := admission.NewEffectSet(admission.EffectWrite)
	req := func(res admission.Resource) RequestOf {
		return func(e admission.Effect, args string) admission.Request {
			return admission.Request{Effect: e, Resource: res, Tool: "w", Args: args}
		}
	}
	inside := admission.Path("/w/f")
	outside := admission.Path("/etc/f")
	nores := admission.NoResource{}
	lost := admission.Unresolved{Err: "x"}
	approve := event.Inbound{Kind: event.InboundApproval, Content: InboundApprovalApprove}
	reject := event.Inbound{Kind: event.InboundApproval, Content: InboundApprovalReject}
	empty := event.Inbound{}
	modified := event.Inbound{Kind: event.InboundApproval, Content: InboundApprovalModified, Meta: map[string]any{ApprovalModifiedArgs: `{"path":"y"}`}}
	modifiedEmpty := event.Inbound{Kind: event.InboundApproval, Content: InboundApprovalModified, Meta: map[string]any{ApprovalModifiedArgs: ""}}
	approveWithMeta := event.Inbound{Kind: event.InboundApproval, Content: InboundApprovalApprove, Meta: map[string]any{ApprovalModifiedArgs: `{"path":"y"}`}}
	modifiedNonString := event.Inbound{Kind: event.InboundApproval, Content: InboundApprovalModified, Meta: map[string]any{ApprovalModifiedArgs: 42}}

	type want struct {
		err      error  // nil = admitted
		modArgs  string // non-empty = the human's edited arguments
		modified bool
	}
	type row struct {
		name     string
		policy   admission.Policy
		provided admission.EffectSet
		res      admission.Resource
		rc       *rc
		want     want
	}
	rows := []row{
		// policy 维度
		{"nil policy denies", nil, all, nores, &rc{}, want{err: &NotAuthorizedError{}}},
		{"AllowAll admits", admission.AllowAll{}, all, nores, &rc{}, want{}},
		{"DenyAll denies", admission.DenyAll{}, all, nores, &rc{}, want{err: &NotAuthorizedError{}}},
		{"ReadOnly denies write", admission.ReadOnly{}, all, nores, &rc{}, want{err: &NotAuthorizedError{}}},
		{"Within inside admits", admission.Within{Scope: admission.Scope{Paths: []admission.Path{"/w"}}}, all, inside, &rc{}, want{}},
		{"Within outside denies", admission.Within{Scope: admission.Scope{Paths: []admission.Path{"/w"}}}, all, outside, &rc{}, want{err: &NotAuthorizedError{}}},
		{"Within admits no-resource", admission.Within{Scope: admission.Scope{Paths: []admission.Path{"/w"}}}, all, nores, &rc{}, want{}},
		// provided 维度
		{"unprovided denies even AllowAll", admission.AllowAll{}, admission.NewEffectSet(admission.EffectRead), nores, &rc{}, want{err: &NotAuthorizedError{}}},
		// resource 维度（fail-closed，不受 policy 影响）
		{"unresolved denies under AllowAll", admission.AllowAll{}, all, lost, &rc{}, want{err: &NotAuthorizedError{}}},
		{"unresolved denies under Within", admission.Within{}, all, lost, &rc{}, want{err: &NotAuthorizedError{}}},
		// Ask × reply 维度
		{"ask approve admits", askPolicy(), all, nores, &rc{reply: approve}, want{}},
		{"ask reject denies", askPolicy(), all, nores, &rc{reply: reject}, want{err: &NotAuthorizedError{}}},
		{"ask empty reply denies", askPolicy(), all, nores, &rc{reply: empty}, want{err: &NotAuthorizedError{}}},
		{"ask wrong-kind reply denies", askPolicy(), all, nores, &rc{reply: event.Inbound{Kind: event.InboundMessage, Content: InboundApprovalApprove}}, want{err: &NotAuthorizedError{}}},
		{"ask modified admits with args", askPolicy(), all, nores, &rc{reply: modified}, want{modArgs: `{"path":"y"}`, modified: true}},
		{"ask modified to empty is still modified", askPolicy(), all, nores, &rc{reply: modifiedEmpty}, want{modified: true}},
		{"ask approve wins over stray meta", askPolicy(), all, nores, &rc{reply: approveWithMeta}, want{}},
		{"ask modified with non-string meta denies", askPolicy(), all, nores, &rc{reply: modifiedNonString}, want{err: &NotAuthorizedError{}}},
		{"ask resolver suspends propagates", askPolicy(), all, nores, &rc{err: runctx.ErrInputSuspended}, want{err: runctx.ErrInputSuspended}},
		{"ask resolver other error", askPolicy(), all, nores, &rc{err: errors.New("boom")}, want{err: errors.New("boom")}},
		{"ask with nil runCtx", askPolicy(), all, nores, nil, want{err: &NotAuthorizedError{}}},
		// Ask 在 Unresolved 之后：unresolved 优先
		{"unresolved beats ask", askPolicy(), all, lost, &rc{reply: approve}, want{err: &NotAuthorizedError{}}},
	}
	for _, r := range rows {
		var rc runctx.RunContext
		if r.rc != nil {
			rc = r.rc
		}
		mod, changed, err := Admit(context.Background(), rc, r.policy, r.provided, write, `{"path":"x"}`, req(r.res))
		if r.want.err == nil {
			if err != nil {
				t.Errorf("%s: err = %v, want admitted", r.name, err)
			}
		} else {
			if err == nil {
				t.Errorf("%s: admitted, want error", r.name)
				continue
			}
			var nae *NotAuthorizedError
			if errors.As(r.want.err, &nae) && !errors.As(err, &nae) {
				t.Errorf("%s: err = %T %v, want NotAuthorizedError", r.name, err, err)
			}
			if errors.Is(r.want.err, runctx.ErrInputSuspended) && !errors.Is(err, runctx.ErrInputSuspended) {
				t.Errorf("%s: err = %v, want runctx.ErrInputSuspended", r.name, err)
			}
		}
		if mod != r.want.modArgs {
			t.Errorf("%s: modArgs = %q, want %q", r.name, mod, r.want.modArgs)
		}
		if changed != r.want.modified {
			t.Errorf("%s: modified flag = %v, want %v", r.name, changed, r.want.modified)
		}
		if r.rc != nil && r.rc.tool != "" && r.name == "ask approve admits" && r.rc.tool != "w" {
			t.Errorf("%s: PendingInput.Tool = %q, want w", r.name, r.rc.tool)
		}
	}
}

func askPolicy() admission.Policy {
	return admission.Rules{List: []admission.Rule{{Effect: admission.EffectWrite, Decision: admission.Ask}}}
}

// TestAdmitModifiedWithoutArgsRefuses pins that a "modified" reply carrying no
// modified_args is malformed and refuses the call: running the tool with the
// original arguments would silently discard the human's verdict.
//
// TestAdmitModifiedWithoutArgsRefuses 固定：未携带 modified_args 的 "modified" 回复是畸形
// 回复，拒绝该调用：以原始参数运行工具会无声丢弃人的裁决。
func TestAdmitModifiedWithoutArgsRefuses(t *testing.T) {
	ask := askPolicy()
	r := &rc{reply: event.Inbound{Kind: event.InboundApproval, Content: InboundApprovalModified}}
	_, _, err := Admit(context.Background(), r, ask, admission.AllEffects(), admission.NewEffectSet(admission.EffectWrite), `{"path":"x"}`,
		func(e admission.Effect, args string) admission.Request {
			return admission.Request{Effect: e, Resource: admission.NoResource{}, Tool: "w", Args: args}
		})
	var nae *NotAuthorizedError
	if !errors.As(err, &nae) {
		t.Fatalf("Admit err = %v, want NotAuthorizedError for a malformed modified reply", err)
	}
}

// seqRunCtx answers each RequestInput with the next inbound and records every
// pending question, so a test can pin what later effects were asked.
//
// seqRunCtx 依次以下一个 inbound 回答每次 RequestInput，并记录每个待决问题，
// 使测试能固定后续 effect 被问了什么。
type seqRunCtx struct {
	runctx.RunContext
	replies []event.Inbound
	asked   []event.PendingInput
}

func (s *seqRunCtx) RequestInput(_ context.Context, req event.PendingInput) (event.Inbound, error) {
	if len(s.replies) == 0 {
		return event.Inbound{}, errors.New("no reply prepared")
	}
	s.asked = append(s.asked, req)
	r := s.replies[0]
	s.replies = s.replies[1:]
	return r, nil
}

func (*seqRunCtx) Logger() *slog.Logger { return obs.Or(nil) }
func (*seqRunCtx) SessionID() string    { return "" }
func (*seqRunCtx) Invocation() string   { return "" }
func (*seqRunCtx) RunPath() string      { return "" }

// TestAdmitModifiedContinuesRemainingEffects pins that a "modified" verdict does
// not end adjudication: the remaining effects are still asked, with requests
// rebuilt from the modified arguments.
//
// TestAdmitModifiedContinuesRemainingEffects 固定："modified" 裁决不终结准入：其余 effect
// 仍被逐个询问，且请求以修改后的参数重建。
func TestAdmitModifiedContinuesRemainingEffects(t *testing.T) {
	ask := admission.Rules{List: []admission.Rule{
		{Effect: admission.EffectWrite, Decision: admission.Ask},
		{Effect: admission.EffectExec, Decision: admission.Ask},
	}}
	s := &seqRunCtx{replies: []event.Inbound{
		{Kind: event.InboundApproval, Content: InboundApprovalModified, Meta: map[string]any{ApprovalModifiedArgs: `{"path":"y"}`}},
		{Kind: event.InboundApproval, Content: InboundApprovalApprove},
	}}
	_, _, err := Admit(context.Background(), s, ask, admission.AllEffects(), admission.NewEffectSet(admission.EffectWrite, admission.EffectExec), `{"path":"x"}`,
		func(e admission.Effect, args string) admission.Request {
			return admission.Request{Effect: e, Resource: admission.NoResource{}, Tool: "w", Args: args}
		})
	if err != nil {
		t.Fatalf("Admit: %v", err)
	}
	if len(s.asked) != 2 {
		t.Fatalf("asked %d questions, want 2 (the effect after a modified verdict must still be adjudicated)", len(s.asked))
	}
	if got := s.asked[1].Args; got != `{"path":"y"}` {
		t.Fatalf("second ask args = %q, want the modified arguments", got)
	}
}
