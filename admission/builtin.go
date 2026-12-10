package admission

import (
	"fmt"
	"strings"

	"github.com/go-gocel/gocel/protocol"
)

// AllowAll admits every request. It is the default when a host declares no
// restriction.
//
// AllowAll 放行所有请求。宿主未声明限制时它是默认值。
type AllowAll struct{}

// Decide allows.
// Decide 放行。
func (AllowAll) Decide(protocol.Request) protocol.Decision {
	return protocol.Decision{Kind: protocol.Allow}
}

// Explain describes the policy.
// Explain 描述该策略。
func (AllowAll) Explain() string { return "every effect is permitted" }

// DenyAll refuses every request. It is what Intersect of nothing amounts
// to: no source of permission, no permission.
//
// DenyAll 拒绝所有请求。它就是「空集合的 Intersect」：没有权限来源，就没有权限。
type DenyAll struct{}

// Decide denies.
// Decide 拒绝。
func (DenyAll) Decide(protocol.Request) protocol.Decision {
	return protocol.Decision{Kind: protocol.Deny, Reason: "no policy admits it"}
}

// Explain describes the policy.
// Explain 描述该策略。
func (DenyAll) Explain() string { return "no effect is permitted" }

// ReadOnly admits reads and refuses everything else. It is the permission
// shape of a planning session: the agent may inspect, never change.
//
// ReadOnly 放行读取、拒绝其余一切。它是规划会话的权限形态：agent 只能查看，不能改变。
type ReadOnly struct{}

// Decide allows read effects and denies the rest.
// Decide 放行 read 作用，拒绝其余。
func (ReadOnly) Decide(req protocol.Request) protocol.Decision {
	if req.Effect == protocol.EffectRead {
		return protocol.Decision{Kind: protocol.Allow}
	}
	return protocol.Decision{Kind: protocol.Deny, Reason: "read-only session: " + req.Effect.String() + " is not permitted"}
}

// Explain describes the policy.
// Explain 描述该策略。
func (ReadOnly) Explain() string { return "read-only: only reading is permitted" }

// Within admits every request whose resource lies within the scope and
// refuses the rest. An effect with no resource (a shell command, a
// computation) has nothing to be outside of and is admitted.
//
// Within 放行资源落在 scope 内的所有请求，拒绝其余。无资源的作用（shell 命令、纯计算）
// 没有「之外」可言，故被放行。
type Within struct{ Scope protocol.Scope }

// Decide admits a request in scope and denies one outside it.
// Decide 放行范围内的请求，拒绝范围外的。
func (w Within) Decide(req protocol.Request) protocol.Decision {
	if w.Scope.Contains(req.Resource) {
		return protocol.Decision{Kind: protocol.Allow}
	}
	return protocol.Decision{Kind: protocol.Deny,
		Reason: fmt.Sprintf("%s on %v is outside the permitted scope", req.Effect, req.Resource)}
}

// Explain describes the policy.
// Explain 描述该策略。
func (w Within) Explain() string {
	return "effects are permitted only on: " + describeScope(w.Scope)
}

func describeScope(s protocol.Scope) string {
	var parts []string
	for _, p := range s.Paths {
		parts = append(parts, string(p))
	}
	for _, h := range s.Hostnames {
		parts = append(parts, string(h))
	}
	if len(parts) == 0 {
		return "anything"
	}
	return strings.Join(parts, ", ")
}

// Rules is an ordered rule table: the first rule whose effect and scope match
// the request decides it; a request no rule matches is denied. Order is the
// user's statement of priority — a narrow Deny above a wide Allow is how an
// exception is written.
//
// Rules 是有序规则表：首条 effect 与 scope 都命中的规则决定裁决；无规则命中的请求被
// 拒绝。顺序就是用户陈述的优先级——窄的 Deny 排在宽的 Allow 之上，就是例外规则的
// 写法。
type Rules struct{ List []protocol.Rule }

// Decide applies the first matching rule.
// Decide 应用首条命中的规则。
func (r Rules) Decide(req protocol.Request) protocol.Decision {
	for _, rule := range r.List {
		if rule.Effect != req.Effect || !rule.Scope.Contains(req.Resource) {
			continue
		}
		return protocol.Decision{Kind: rule.Decision, Reason: rule.Reason}
	}
	return protocol.Decision{Kind: protocol.Deny,
		Reason: fmt.Sprintf("no rule admits %s on %v", req.Effect, req.Resource)}
}
