package admission

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/protocol"
)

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

