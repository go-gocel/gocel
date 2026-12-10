package admission

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/protocol"
)

// Policy is the run's permission source. Given one Request — an effect
// falling on a resource — it returns a Decision. It is pure: no I/O, no
// blocking, no state; the same request always yields the same verdict. It
// is the one place a call is judged; nothing downstream of it re-checks.
//
// Ask is a first-class verdict: the engine pauses for a human and admits the
// request only on approval. Deny carries a reason people can read.
//
// Policy 是运行的权限来源。给定一个 Request——落在某资源上的一项作用——它返回一个
// Decision。它是纯的：无 I/O、无阻塞、无状态；同一请求永远得到同一裁决。它是调用被
// 裁判的唯一场所；其下游没有任何再检查。
//
// Ask 是一等裁决：引擎为人暂停，仅在批准后放行请求。Deny 携带人可读的理由。
type Policy interface {
	Decide(req protocol.Request) protocol.Decision
}

// PolicyFunc adapts a function to Policy.
//
// PolicyFunc 把函数适配为 Policy。
type PolicyFunc func(protocol.Request) protocol.Decision

// Decide calls f.
// Decide 调用 f。
func (f PolicyFunc) Decide(req protocol.Request) protocol.Decision { return f(req) }

// Intersect returns a Policy admitting a request only when every given
// policy admits it: any Deny is Deny, else any Ask is Ask, else Allow. A nil
// side is skipped, so Intersect(host, user) composes the host's floor with
// the user's preference without either knowing about the other.
//
// Intersect 返回只在每个给定策略都放行时才放行的 Policy：任一 Deny 即 Deny，否则任一
// Ask 即 Ask，否则 Allow。nil 侧被跳过，故 Intersect(host, user) 把宿主的底线与用户
// 的偏好组合起来，二者互不知晓。
func Intersect(policies ...Policy) Policy {
	var live []Policy
	for _, p := range policies {
		if p != nil {
			live = append(live, p)
		}
	}
	if len(live) == 0 {
		return DenyAll{}
	}
	if len(live) == 1 {
		return live[0]
	}
	return intersected{live}
}

type intersected struct{ policies []Policy }

func (i intersected) Decide(req protocol.Request) protocol.Decision {
	out := protocol.Decision{Kind: protocol.Allow}
	for _, p := range i.policies {
		d := p.Decide(req)
		switch d.Kind {
		case protocol.Deny:
			return d
		case protocol.Ask:
			out = d
		}
	}
	return out
}

// Provided returns the Policy expressing what the host physically provides:
// an effect outside the provided set cannot be produced at all, whatever any
// other policy says. It is the "can" of the access model, expressed as a
// Policy so every judgement runs through the one path.
//
// Provided 返回表达宿主物理提供之物的 Policy：提供集合之外的作用根本无法产生，无论
// 其他策略怎么说。它是访问模型的「能不能」，以 Policy 形态表达，使每个裁决都走同一条
// 路径。
func Provided(effects protocol.EffectSet) Policy {
	return PolicyFunc(func(req protocol.Request) protocol.Decision {
		if effects.Has(req.Effect) {
			return protocol.Decision{Kind: protocol.Allow}
		}
		return protocol.Decision{Kind: protocol.Deny, Reason: "host does not provide " + req.Effect.String()}
	})
}

// Admit judges a tool call against the run's policy: one Request per effect
// the tool declares, each decided against the intersection of what the host
// provides and the run's policy. Every request must be admitted for the call
// to proceed. A refusal returns *NotAuthorizedError with the reason; a
// suspension returns ErrInputSuspended unchanged so the kernel parks.
//
// Two things no policy can override. A nil policy denies everything: the
// default-permissive choice is the assembly root's to make and pass in, not
// Admit's to assume. A resource the tool could not name is denied whatever
// the policy says, because a scope cannot be checked against nothing.
//
// An Ask verdict pauses for a human through the run's RequestInput. A reply
// whose content is "approve" admits the request; "modified" admits it with the
// modified arguments (returned so the caller runs the tool with them); any
// other reply, including none, refuses it. A suspending resolver propagates
// ErrInputSuspended so the run parks and resumes on the pending record.
//
// Admit 以运行的策略裁判一次工具调用：按工具声明的每个 effect 各一个 Request，逐个
// 以「宿主提供 ∩ 运行策略」裁决。每个请求都须放行，调用才继续。拒绝返回
// *NotAuthorizedError 及理由；挂起原样返回 ErrInputSuspended，使内核停驻。
//
// 有两件事任何策略都不能覆盖。nil 策略拒绝一切：默认宽松是组装根该做并显式传入
// 的选择，不是 Admit 该假设的。工具无法指明的资源无论策略怎么说都拒绝，因为范围
// 无法对着「无」检查。
//
// Ask 裁决经运行的 RequestInput 为人暂停。内容为 "approve" 的回复放行请求；"modified"
// 以修改后的参数放行（返回之，使调用方以之运行工具）；其他任何回复——包括没有
// 回复——拒绝之。挂起型 resolver 传播 ErrInputSuspended，使运行停驻并凭待决记录恢复。
func Admit(ctx context.Context, runCtx RunContext, policy Policy, provided protocol.EffectSet, required protocol.EffectSet, req RequestOf) (modified string, err error) {
	if policy == nil {
		return "", &NotAuthorizedError{Reason: "no policy"}
	}
	full := Intersect(Provided(provided), policy)
	for _, e := range required.Effects() {
		r := req(e)
		if _, unresolved := r.Resource.(protocol.Unresolved); unresolved {
			return "", &NotAuthorizedError{Tool: r.Tool, Reason: r.Tool + " could not name the target of " + r.Effect.String()}
		}
		d := full.Decide(r)
		switch d.Kind {
		case protocol.Deny:
			return "", &NotAuthorizedError{Tool: r.Tool, Reason: d.Reason}
		case protocol.Ask:
			verdict, modified, err := askHuman(ctx, runCtx, r)
			if err != nil {
				if errors.Is(err, ErrInputUnavailable) {
					// Nobody to ask is a refusal, same shape as "reject":
					// the call is not authorized, not broken.
					return "", &NotAuthorizedError{Tool: r.Tool, Reason: "ask: " + err.Error()}
				}
				return "", err // ErrInputSuspended and transport errors reach the kernel as themselves
			}
			if verdict == InboundApprovalApprove {
				continue
			}
			if verdict == InboundApprovalModified {
				return modified, nil
			}
			return "", &NotAuthorizedError{Tool: r.Tool, Reason: "human refused: " + d.Reason}
		}
	}
	return "", nil
}

// NotAuthorizedError is Admit's refusal. The executor renders it as the
// not-authorized tool result; the kernel treats it as an ordinary failure.
//
// NotAuthorizedError 是 Admit 的拒绝。executor 把它渲染为未授权的工具结果；内核视之
// 为普通失败。
type NotAuthorizedError struct {
	Tool   string
	Reason string
}

func (e *NotAuthorizedError) Error() string { return "tool " + e.Tool + " not authorized: " + e.Reason }

// RequestOf builds the Request for one effect of the call being judged.
//
// RequestOf 为被裁判调用的一项作用构建 Request。
type RequestOf func(protocol.Effect) protocol.Request

// ApprovalKind is the PendingInput.Kind of an approval request.
//
// ApprovalKind 是审批请求的 PendingInput.Kind。
const ApprovalKind = "approval"

// askHuman routes one Ask verdict through the run's RequestInput and returns
// the human's answer: "approve", "modified" (with the modified arguments) or
// anything else as a refusal.
//
// askHuman 把一个 Ask 裁决经运行的 RequestInput 路由，返回人的答复："approve"、
// "modified"（附修改后的参数）或其他任何值（视为拒绝）。
func askHuman(ctx context.Context, runCtx RunContext, r protocol.Request) (verdict string, modified string, err error) {
	if runCtx == nil {
		return "", "", ErrInputUnavailable
	}
	pending := protocol.PendingInput{
		Kind:   ApprovalKind,
		Tool:   r.Tool,
		Args:   r.Args,
		Prompt: "Approve " + r.Effect.String() + " on " + describeResource(r.Resource) + " by " + r.Tool + "?",
	}
	in, err := runCtx.RequestInput(ctx, pending)
	if err != nil {
		return "", "", err
	}
	if in.Kind != protocol.InboundApproval {
		return "", "", nil
	}
	if in.Meta != nil {
		if m, ok := in.Meta[ApprovalModifiedArgs].(string); ok {
			return InboundApprovalModified, m, nil
		}
	}
	return in.Content, "", nil
}

// ApprovalModifiedArgs is the Inbound.Meta key carrying the arguments a
// human edited while approving.
//
// ApprovalModifiedArgs 是 Inbound.Meta 中携带人在批准时修改过的参数的键。
const ApprovalModifiedArgs = "modified_args"

// Approval verdicts carried in Inbound.Content.
//
// 由 Inbound.Content 携带的审批裁决。
const (
	InboundApprovalApprove  = "approve"
	InboundApprovalModified = "modified"
	InboundApprovalReject   = "reject"
)

func describeResource(r protocol.Resource) string {
	switch v := r.(type) {
	case nil, protocol.NoResource:
		return "(no target)"
	case protocol.Path:
		return string(v)
	case protocol.Hostname:
		return string(v)
	default:
		return "?"
	}
}

// Explainer is an optional Policy capability: a one-line statement of what
// the policy admits, for the model's context and for people. The renderer
// tells the model what the run's policy says about itself, so what the model
// believes about permission is what is enforced — never a second, unenforced
// declaration.
//
// Explainer 是 Policy 的可选能力：一行说明该策略放行什么，供模型上下文与人阅读。
// 渲染器把运行的策略对自身的陈述告诉模型，故模型所信的权限就是被执行的权限——
// 绝不是第二份未被执行的声明。
type Explainer interface {
	Policy
	Explain() string
}
