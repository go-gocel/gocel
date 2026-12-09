package contract

import (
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

// Admit judges a tool call: one Request per effect the tool declares, each
// decided against the intersection of what the host provides and the run's
// policy. Every request must be admitted for the call to proceed. The first
// refusing verdict is returned with its reason.
//
// Admit 裁判一次工具调用：按工具声明的每个 effect 各一个 Request，逐个以「宿主提供
// ∩ 运行策略」裁决。每个请求都须放行，调用才继续。返回首个拒绝裁决及其理由。
func Admit(policy Policy, provided protocol.EffectSet, required protocol.EffectSet, req RequestOf) (protocol.Decision, bool) {
	full := Intersect(Provided(provided), policy)
	for _, e := range required.Effects() {
		d := full.Decide(req(e))
		if d.Kind == protocol.Deny {
			return d, false
		}
	}
	return protocol.Decision{Kind: protocol.Allow}, true
}

// RequestOf builds the Request for one effect of the call being judged.
//
// RequestOf 为被裁判调用的一项作用构建 Request。
type RequestOf func(protocol.Effect) protocol.Request
