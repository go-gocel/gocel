package protocol

import "strings"

// EffectSet is an immutable bitset over the closed Effect enum. Set algebra is
// the single representation of "which effects", so permission data can be
// compared and audited without drift (D5: closed enum, no open strings).
//
// EffectSet 是封闭 Effect 枚举上的不可变位集。集合代数就是「哪些副作用」的
// 单一表示，权限数据因此可比较、可审计而不漂移（D5：封闭枚举，无开放字符串）。
type EffectSet uint32

// NewEffectSet builds a set from any number of effects.
// NewEffectSet 从任意个副作用构建集合。
func NewEffectSet(effects ...Effect) EffectSet {
	var s EffectSet
	for _, e := range effects {
		s |= EffectSet(e)
	}
	return s
}

// AllEffects returns the set of every declared effect. It is the allow-all
// default and must stay in step with the enum (guarded by test).
//
// AllEffects 返回全部已声明副作用的集合。它是 allow-all 默认值，必须与枚举
// 同步（由测试守护）。
func AllEffects() EffectSet {
	var s EffectSet
	for _, en := range effectNames {
		s |= EffectSet(en.effect)
	}
	return s
}

// Has reports whether e is a member.
// Has 报告 e 是否为成员。
func (s EffectSet) Has(e Effect) bool { return s&EffectSet(e) != 0 }

// ContainsAll reports whether every member of required is present — the
// containment test at the heart of admission.
//
// ContainsAll 报告 required 的每个成员是否都在本集合内——准入判定的核心包含测试。
func (s EffectSet) ContainsAll(required EffectSet) bool { return s&required == required }

// Intersect returns the members common to both sets (granted ∩ provided).
// Intersect 返回两集合的公共成员（granted ∩ provided）。
func (s EffectSet) Intersect(other EffectSet) EffectSet { return s & other }

// Union returns the members of either set.
// Union 返回任一集合的成员。
func (s EffectSet) Union(other EffectSet) EffectSet { return s | other }

// Effects enumerates the members in canonical ascending order.
// Effects 按规范升序列出成员。
func (s EffectSet) Effects() []Effect {
	out := make([]Effect, 0, len(effectNames))
	for _, en := range effectNames {
		if s.Has(en.effect) {
			out = append(out, en.effect)
		}
	}
	return out
}

// String returns the canonical "a|b" names, or "none" for the empty set.
// String 返回规范 "a|b" 名称，空集返回 "none"。
func (s EffectSet) String() string {
	members := s.Effects()
	if len(members) == 0 {
		return "none"
	}
	names := make([]string, len(members))
	for i, e := range members {
		names[i] = e.String()
	}
	return strings.Join(names, "|")
}
