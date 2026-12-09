package contract

import "github.com/go-gocel/gocel/protocol"

// Policy is the run's declarative permission source: the effects a call is
// granted. It is pure — Grant only reads the call and returns a set; it never
// approves, audits, or mutates (those belong to Interceptors and the event
// stream). A Policy is
// carried by RunContext; a host that runs one agent on behalf of another
// composes the two with Tighten.
//
// Policy 是本运行声明式的权限来源：一次调用被授予的副作用。它是纯的——Grant 只
// 读取调用并返回集合，绝不审批、审计或改状态（那些属于 Interceptor 与事件流）。
// Policy 由 RunContext 承载；代为运行另一 agent 的宿主
// 用 Tighten 组合二者。
type Policy interface {
	// Grant returns the effects granted for this call. It receives the run
	// context so a declarative rule set may reason about the run's facts, and
	// the call's resolved required effects so it may reason about what the
	// call would do. It is total: an empty set grants nothing.
	//
	// Grant 返回本次调用被授予的副作用。它接收运行上下文，使声明式规则集能就
	// 运行事实推理；并接收本次调用已解析的 required 副作用，使规则能就调用将
	// 做什么推理。它是全函数：空集即不授予任何副作用。
	Grant(runCtx RunContext, call *protocol.Call, required protocol.EffectSet) protocol.EffectSet
}

// AllowAllEffects is the permissive policy a session installs when it declares
// no restriction. It is an explicit choice made at the assembly boundary, not
// a hidden kernel fallback.
//
// AllowAllEffects 是会话未声明限制时安装的宽松策略。它是在组装边界显式做出的
// 选择，而非内核隐藏的兜底。
type AllowAllEffects struct{}

// Grant grants every effect.
// Grant 授予全部副作用。
func (AllowAllEffects) Grant(RunContext, *protocol.Call, protocol.EffectSet) protocol.EffectSet {
	return protocol.AllEffects()
}

// ReadOnlyEffects is the restrictive policy: it grants the read effect and
// nothing else, so an agent under it may inspect but never change anything.
// gocel.New installs it when the host declares no policy, so a default agent
// is read-only by the one admission point rather than by checks scattered
// inside individual tools.
//
// ReadOnlyEffects 是限制性策略：只授予 read 副作用，其余一概不授予，故其下的 agent
// 只能查看、不能改变任何东西。宿主未声明策略时 gocel.New 安装它，使默认 agent 的
// 只读由唯一准入点保证，而非由分散在各个工具内的检查保证。
type ReadOnlyEffects struct{}

// Grant grants only the read effect.
// Grant 只授予 read 副作用。
func (ReadOnlyEffects) Grant(RunContext, *protocol.Call, protocol.EffectSet) protocol.EffectSet {
	return protocol.NewEffectSet(protocol.EffectRead)
}

// Tighten returns a Policy that grants only what both parent and child grant —
// the per-call intersection of their verdicts. It is the building block a host
// uses when it schedules an agent on behalf of another: the child policy is
// applied under the delegator's, so it can narrow but never widen. Both
// policies see the same run context and call, so the delegator's rules reason
// about the child's actual request. A nil side imposes no ceiling, so
// Tighten(parent, nil) is parent and Tighten(nil, child) is child.
//
// Tighten 返回一个仅授予 parent 与 child 都授予的副作用的 Policy——二者裁决的
// 逐调用交集。权限自委托者流出：委托运行被约束在父策略内，故子策略只能收窄，绝不
// 放大。两个策略看到同一运行上下文与调用，故委托方规则就子 agent 的实际请求推理。nil 侧
// 不设天花板，故 Tighten(parent, nil) 即 parent，Tighten(nil, child) 即 child。
func Tighten(parent, child Policy) Policy {
	if parent == nil {
		return child
	}
	if child == nil {
		return parent
	}
	return tightenedPolicy{parent: parent, child: child}
}

type tightenedPolicy struct{ parent, child Policy }

// Grant returns the intersection of the two verdicts for this call.
//
// Grant 返回两者就本次调用的裁决交集。
func (t tightenedPolicy) Grant(runCtx RunContext, call *protocol.Call, required protocol.EffectSet) protocol.EffectSet {
	return t.parent.Grant(runCtx, call, required).Intersect(t.child.Grant(runCtx, call, required))
}

// Decision is the pure verdict of the single admission rule. It carries no
// side effect and no authority of its own — it is data.
//
// Decision 是唯一准入规则的纯裁决。它不携带副作用，也不自有权威——它是数据。
type Decision struct {
	Allow  bool
	Reason string
}

// Authorize is the single, pure admission point: a call is allowed iff its
// required effects fit inside the intersection of what the run is granted and
// what the host physically provides — required ⊆ (granted ∩ provided). It has
// no side effects and is total; a nil RunContext (or one whose Policy is nil)
// grants nothing.
//
// Authorize 是唯一、纯的准入点：当且仅当调用所需的副作用落在「运行被授予」与
// 「宿主物理提供」的交集之内时放行——required ⊆ (granted ∩ provided)。它无副作用
// 且是全函数；nil RunContext（或其 Policy 为 nil）不授予任何副作用。
func Authorize(runCtx RunContext, call *protocol.Call, required, provided protocol.EffectSet) Decision {
	var granted protocol.EffectSet
	if runCtx != nil && runCtx.Policy() != nil {
		granted = runCtx.Policy().Grant(runCtx, call, required)
	}
	allowed := granted.Intersect(provided)
	if allowed.ContainsAll(required) {
		return Decision{Allow: true}
	}
	return Decision{
		Allow: false,
		Reason: "required [" + required.String() + "] not within granted∩provided [" +
			allowed.String() + "]",
	}
}
