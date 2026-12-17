package admission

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

func (i intersected) Decide(req Request) Decision {
	out := Decision{Kind: Allow}
	for _, p := range i.policies {
		d := p.Decide(req)
		switch d.Kind {
		case Deny:
			return d
		case Ask:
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
func Provided(effects EffectSet) Policy {
	return PolicyFunc(func(req Request) Decision {
		if effects.Has(req.Effect) {
			return Decision{Kind: Allow}
		}
		return Decision{Kind: Deny, Reason: "host does not provide " + req.Effect.String()}
	})
}
