package exec

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/hitl"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
)

// Admit judges a tool call against the run's policy: one admission.Request per effect
// the tool declares, each decided against the intersection of what the host
// provides and the run's policy. Every request must be admitted for the call
// to proceed. A refusal returns *NotAuthorizedError with the reason; a
// suspension returns runctx.ErrInputSuspended unchanged so the kernel parks.
//
// Two things no policy can override. A nil policy denies everything: the
// default-permissive choice is the assembly root's to make and pass in, not
// Admit's to assume. A resource the tool could not name is denied whatever
// the policy says, because a scope cannot be checked against nothing.
//
// An admission.Ask verdict pauses for a human through the run's RequestInput. A reply
// whose content is "approve" admits the request; "modified" admits it with the
// arguments under modified_args — adjudication then continues over the remaining
// effects with requests rebuilt from the edited arguments; a "modified" reply
// without modified_args is malformed and refuses; any other reply, including
// none, refuses it. A suspending resolver propagates
// runctx.ErrInputSuspended so the run parks and resumes on the pending record.
//
// Admit 以运行的策略裁判一次工具调用：按工具声明的每个 effect 各一个 admission.Request，逐个
// 以「宿主提供 ∩ 运行策略」裁决。每个请求都须放行，调用才继续。拒绝返回
// *NotAuthorizedError 及理由；挂起原样返回 runctx.ErrInputSuspended，使内核停驻。
//
// 有两件事任何策略都不能覆盖。nil 策略拒绝一切：默认宽松是组装根该做并显式传入
// 的选择，不是 Admit 该假设的。工具无法指明的资源无论策略怎么说都拒绝，因为范围
// 无法对着「无」检查。
//
// admission.Ask 裁决经运行的 RequestInput 为人暂停。内容为 "approve" 的回复放行请求；"modified"
// 以 modified_args 下的参数放行——裁决随后以修改后的参数重建请求，继续对其余 effect 逐个
// 裁决；未携带 modified_args 的 "modified" 回复是畸形回复，拒绝之；其他任何回复——包括没有
// 回复——拒绝之。挂起型 resolver 传播 runctx.ErrInputSuspended，使运行停驻并凭待决记录恢复。
func Admit(ctx context.Context, runCtx runctx.RunContext, policy admission.Policy, provided admission.EffectSet, required admission.EffectSet, args string, of RequestOf) (edited string, modified bool, err error) {
	if policy == nil {
		obs.LogRun(runCtx, ctx, slog.LevelWarn, "admission denied: no policy")
		return "", false, &NotAuthorizedError{Reason: "no policy"}
	}
	full := admission.Intersect(admission.Provided(provided), policy)
	for _, e := range required.Effects() {
		r := of(e, args)
		obs.LogRun(runCtx, ctx, slog.LevelInfo, "admission judging effect",
			slog.Any(obs.KeyTool, r.Tool),
			slog.Any("effect", e.String()),
			slog.Any("resource", describeResource(r.Resource)),
			slog.Any(obs.KeyArgs, args))
		if unresolved, isUnresolved := r.Resource.(admission.Unresolved); isUnresolved {
			// Carry the resolver's underlying error: the model reading this
			// refusal must learn WHY the target could not be named (e.g. the
			// path escapes the workspace root), or it cannot self-correct and
			// retries the same class of call.
			//
			// 携带解析器的底层错误：读到这条拒绝的模型必须知道目标为何无法指明
			// （如路径逃逸工作区根），否则它无法自我纠正，只会重试同类调用。
			obs.LogRun(runCtx, ctx, slog.LevelWarn, "admission unresolved resource",
				slog.Any(obs.KeyTool, r.Tool),
				slog.Any("effect", e.String()),
				slog.Any("reason", describeResource(r.Resource)))
			return "", false, &NotAuthorizedError{Tool: r.Tool, Reason: r.Tool + " could not name the target of " + r.Effect.String() + ": " + unresolved.Err}
		}
		d := full.Decide(r)
		obs.LogRun(runCtx, ctx, slog.LevelInfo, "admission decision",
			slog.Any(obs.KeyTool, r.Tool),
			slog.Any("effect", e.String()),
			slog.Any("decision", d.Kind),
			slog.Any(obs.KeyReason, d.Reason))
		switch d.Kind {
		case admission.Deny:
			return "", false, &NotAuthorizedError{Tool: r.Tool, Reason: d.Reason}
		case admission.Ask:
			obs.LogRun(runCtx, ctx, slog.LevelInfo, "admission asking human",
				slog.Any(obs.KeyTool, r.Tool),
				slog.Any("effect", e.String()))
			verdict, reply, hasArgs, err := askHuman(ctx, runCtx, r)
			if err != nil {
				if errors.Is(err, hitl.ErrInputUnavailable) {
					// Nobody to ask is a refusal, same shape as "reject":
					// the call is not authorized, not broken.
					obs.LogRun(runCtx, ctx, slog.LevelWarn, "admission ask unavailable",
						append([]slog.Attr{slog.Any(obs.KeyTool, r.Tool)}, obs.Err(err)...)...)
					return "", false, &NotAuthorizedError{Tool: r.Tool, Reason: "ask: " + err.Error()}
				}
				obs.LogRun(runCtx, ctx, slog.LevelWarn, "admission ask failed",
					append([]slog.Attr{slog.Any(obs.KeyTool, r.Tool)}, obs.Err(err)...)...)
				return "", false, err // runctx.ErrInputSuspended and transport errors reach the kernel as themselves
			}
			obs.LogRun(runCtx, ctx, slog.LevelInfo, "admission human verdict",
				slog.Any(obs.KeyTool, r.Tool),
				slog.Any("verdict", verdict),
				slog.Any("modified", hasArgs))
			if verdict == InboundApprovalApprove {
				continue
			}
			if verdict == InboundApprovalModified {
				if !hasArgs {
					// A "modified" reply without arguments is malformed:
					// running the original arguments would silently discard
					// the human's verdict.
					//
					// 无参数的 "modified" 回复是畸形回复：以原始参数运行会
					// 无声丢弃人的裁决。
					return "", false, &NotAuthorizedError{Tool: r.Tool, Reason: "human replied modified without " + ApprovalModifiedArgs}
				}
				// The human rewrote the arguments while approving this effect
				// (an explicit edit to empty included); adjudication continues
				// over the remaining effects with requests rebuilt from the
				// edited arguments.
				//
				// 人在批准该 effect 时改写了参数（显式改为空串亦然）；裁决以
				// 修改后的参数重建请求，继续对其余 effect 逐个裁决。
				args, edited, modified = reply, reply, true
				continue
			}
			return "", false, &NotAuthorizedError{Tool: r.Tool, Reason: "human refused: " + d.Reason}
		}
	}
	return edited, modified, nil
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

// RequestOf builds the admission.Request for one effect of the call being
// judged, from the arguments currently in force — the call's own arguments at
// first, the human's edited arguments after a "modified" verdict.
//
// RequestOf 以当前生效的参数为被裁判调用的一项作用构建 admission.Request——最初是调用
// 自身的参数，出现 "modified" 裁决后是人改过的参数。
// RequestOf 为被裁判调用的一项作用构建 admission.Request。
type RequestOf func(admission.Effect, string) admission.Request

// ApprovalKind is the event.PendingInput.Kind of an approval request.
//
// ApprovalKind 是审批请求的 event.PendingInput.Kind。
const ApprovalKind = "approval"

// askHuman routes one admission.Ask verdict through the run's RequestInput and returns
// the human's answer: "approve", "modified" (with the modified arguments and
// hasArgs set — an explicit edit to empty counts) or anything else as a refusal.
//
// askHuman 把一个 admission.Ask 裁决经运行的 RequestInput 路由，返回人的答复："approve"、
// "modified"（附修改后的参数并置 hasArgs——显式改为空串亦算）或其他任何值（视为拒绝）。
func askHuman(ctx context.Context, runCtx runctx.RunContext, r admission.Request) (verdict string, args string, hasArgs bool, err error) {
	if runCtx == nil {
		return "", "", false, hitl.ErrInputUnavailable
	}
	pending := event.PendingInput{
		Kind:   ApprovalKind,
		Tool:   r.Tool,
		Args:   r.Args,
		Prompt: "Approve " + r.Effect.String() + " on " + describeResource(r.Resource) + " by " + r.Tool + "?",
	}
	in, err := runCtx.RequestInput(ctx, pending)
	if err != nil {
		return "", "", false, err
	}
	if in.Kind != event.InboundApproval {
		return "", "", false, nil
	}
	if in.Meta != nil {
		if m, ok := in.Meta[ApprovalModifiedArgs].(string); ok {
			return in.Content, m, true, nil
		}
	}
	return in.Content, "", false, nil
}

// ApprovalModifiedArgs is the event.Inbound.Meta key carrying the arguments a
// human edited while approving.
//
// ApprovalModifiedArgs 是 event.Inbound.Meta 中携带人在批准时修改过的参数的键。
const ApprovalModifiedArgs = "modified_args"

// Approval verdicts carried in event.Inbound.Content.
//
// 由 event.Inbound.Content 携带的审批裁决。
const (
	InboundApprovalApprove  = "approve"
	InboundApprovalModified = "modified"
	InboundApprovalReject   = "reject"
)

func describeResource(r admission.Resource) string {
	switch v := r.(type) {
	case nil, admission.NoResource:
		return "(no target)"
	case admission.Path:
		return string(v)
	case admission.Hostname:
		return string(v)
	default:
		return "?"
	}
}

// Explainer is an optional admission.Policy capability: a one-line statement of what
// the policy admits, for the model's context and for people. The renderer
// tells the model what the run's policy says about itself, so what the model
// believes about permission is what is enforced — never a second, unenforced
// declaration.
//
// Explainer 是 admission.Policy 的可选能力：一行说明该策略放行什么，供模型上下文与人阅读。
// 渲染器把运行的策略对自身的陈述告诉模型，故模型所信的权限就是被执行的权限——
// 绝不是第二份未被执行的声明。
