package admission

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

type Scope struct {
	// Paths restricts Path resources to these roots. nil means no
	// restriction; a non-nil empty slice admits no path at all (the
	// intersection of roots that do not overlap).
	//
	// Paths 把 Path 资源限制在这些根之下。nil 表示无限制；非 nil 的空切片不放入任何
	// 路径（互不重叠的根的交集）。
	Paths []Path `json:"paths,omitempty"`
	// Hostnames restricts Hostname resources to these names, with the same
	// nil / non-nil-empty meaning as Paths.
	//
	// Hostnames 把 Hostname 资源限制为这些名字，nil 与非 nil 空的语义同 Paths。
	Hostnames []Hostname `json:"hostnames,omitempty"`
}

// Contains reports whether r lies within s.
// Contains 报告 r 是否落在 s 之内。
func (s Scope) Contains(r Resource) bool {
	if r == nil {
		return true
	}
	return r.InScope(s)
}

// Intersect returns the scope admitting only what both admit.
//
// Intersect 返回只放行二者都放行之物的 scope。
func (s Scope) Intersect(o Scope) Scope {
	out := Scope{}
	switch {
	case s.Paths == nil:
		out.Paths = o.Paths
	case o.Paths == nil:
		out.Paths = s.Paths
	default:
		// Both restrict: a path is admitted when it is under some root of
		// each. Keep the roots of s that fall under some root of o, and
		// vice versa, so nesting is not lost to a flat union. Start from
		// an empty, non-nil slice: no overlap must mean "no path", never
		// the nil that means "any path".
		//
		// 二者皆限制：路径须同时落在各自某根之下才被放行。保留 s 中落在 o 某根之下
		// 的根，以及 o 中落在 s 某根之下的根，使嵌套关系不被扁平并集丢失。从非 nil
		// 空切片起步：无重叠必须意味着「无路径」，绝不能是 nil 所代表的「任意路径」。
		out.Paths = []Path{}
		for _, p := range s.Paths {
			if p.InScope(o) {
				out.Paths = append(out.Paths, p)
			}
		}
		for _, p := range o.Paths {
			if p.InScope(s) && !containsPath(out.Paths, p) {
				out.Paths = append(out.Paths, p)
			}
		}
	}
	switch {
	case s.Hostnames == nil:
		out.Hostnames = o.Hostnames
	case o.Hostnames == nil:
		out.Hostnames = s.Hostnames
	default:
		// Same rule as Paths: no overlap must mean "no host", never nil.
		// 与 Paths 同一规则：无重叠必须意味着「无主机」，绝不能是 nil。
		out.Hostnames = []Hostname{}
		for _, h := range s.Hostnames {
			if h.InScope(o) {
				out.Hostnames = append(out.Hostnames, h)
			}
		}
	}
	return out
}


