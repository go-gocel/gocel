package admission

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/protocol"
)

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

