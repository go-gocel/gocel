package admission

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// Request is one effect an agent asks to produce, addressed at the resource
// it falls on. A single tool call yields one Request per effect the tool
// declares; the permission system judges each on its own.
//
// Request 是 agent 请求产生的一项作用，指向它所落的资源。一次工具调用按其声明的每个
// effect 各产生一个 Request；权限系统逐个裁决。
type Request struct {
	// Effect is the class of the effect asked for.
	// Effect 是所请求作用的类别。
	Effect Effect `json:"effect"`

	// Resource is what the effect falls on; NoResource when the effect has
	// no addressable target (a shell command, a computation).
	// Resource 是作用所落的对象；作用无可寻址目标时（shell 命令、纯计算）为
	// NoResource。
	Resource Resource `json:"resource,omitempty"`

	// Tool is the callable that would produce the effect.
	// Tool 是将产生该作用的可调用。
	Tool string `json:"tool"`

	// Args is the tool's raw JSON arguments, for a policy that needs more
	// than the resolved Resource.
	// Args 是工具的原始 JSON 参数，供需要比已解析 Resource 更多信息的策略使用。
	Args string `json:"args,omitempty"`
}

// Resource is what an effect falls on. It is compared against a Scope, never
// against another Resource: the question is always "is this inside that".
//
// Resource 是作用所落的对象。它只与 Scope 比较，不与另一个 Resource 比较：问题永远是
// 「这个是否在那个之内」。
type Resource interface {
	// InScope reports whether the resource lies within scope.
	// InScope 报告该资源是否落在 scope 之内。
	InScope(Scope) bool
}

// Path is a filesystem resource. It must be absolute and cleaned before it
// reaches the permission system: a scope comparison on a relative path is a
// comparison on nothing.
//
// Path 是文件系统资源。抵达权限系统前必须是已解析的绝对路径：对相对路径做范围比较
// 等于什么都没比较。
type Path string

// InScope reports whether p lies under one of the scope's paths. A scope with
// no paths admits every path.
//
// InScope 报告 p 是否位于 scope 的某条路径之下。无路径的 scope 放行所有路径。
func (p Path) InScope(s Scope) bool {
	if s.Paths == nil {
		return true
	}
	for _, root := range s.Paths {
		if pathWithin(string(root), string(p)) {
			return true
		}
	}
	return false
}

// pathWithin reports whether child is root or nested under it, by path
// components rather than string prefix so that /a/bc is not under /a/b.
// The same semantics as builtin/workspace's containment check.
//
// pathWithin 报告 child 是否为 root 或嵌套于其下——按路径分量而非字符串前缀判定，
// 故 /a/bc 不在 /a/b 之下。与 builtin/workspace 的越界判定语义相同。
func pathWithin(root, child string) bool {
	if child == root {
		return true
	}
	rel, err := filepath.Rel(root, child)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Hostname is a network resource: a hostname without scheme or port. (It is
// not protocol.Host, which names where a tool's code came from.)
//
// Hostname 是网络资源：不带 scheme 与端口的主机名。（它不是 protocol.Host——后者
// 命名工具代码的来源。）
type Hostname string

// InScope reports whether h is one of the scope's hostnames. A scope with no
// hostnames admits every host.
//
// InScope 报告 h 是否为 scope 的主机名之一。无主机名的 scope 放行所有主机。
func (h Hostname) InScope(s Scope) bool {
	if s.Hostnames == nil {
		return true
	}
	for _, want := range s.Hostnames {
		if string(h) == string(want) {
			return true
		}
	}
	return false
}

// NoResource is the resource of an effect with no addressable target.
//
// NoResource 是无可寻址目标的作用的资源。
type NoResource struct{}

// InScope is always true: with no target there is nothing to be outside of.
//
// InScope 恒为真：没有目标，也就没有「之外」。
func (NoResource) InScope(Scope) bool { return true }

// Scope is a set of resources an effect may fall on. The zero scope admits
// every resource; it is the shape of "no restriction".
//
// Scope 是作用可落于其上的资源集合。零值 Scope 放行所有资源——它就是「无限制」
// 的形态。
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

func containsPath(all []Path, p Path) bool {
	for _, x := range all {
		if x == p {
			return true
		}
	}
	return false
}

// DecisionKind is the verdict on a Request.
//
// DecisionKind 是对一个 Request 的裁决。
type DecisionKind int

const (
	// Allow admits the request.
	// Allow 放行请求。
	Allow DecisionKind = iota
	// Ask admits the request once a human approves it.
	// Ask 在人工批准后放行请求。
	Ask
	// Deny refuses the request.
	// Deny 拒绝请求。
	Deny
)

// String returns the machine-readable name of the kind.
// String 返回裁决种类的机器可读名。
func (k DecisionKind) String() string {
	switch k {
	case Allow:
		return "allow"
	case Ask:
		return "ask"
	case Deny:
		return "deny"
	default:
		return "unknown"
	}
}

// Decision is a verdict and the reason it was reached. The reason is for
// people — the user reading why a call was blocked, the auditor tracing a
// decision — and is never parsed.
//
// Decision 是裁决及其理由。理由是给人看的——读为什么调用被拦的用户、追溯裁决的审计
// 者——绝不被程序解析。
type Decision struct {
	Kind   DecisionKind `json:"kind"`
	Reason string       `json:"reason,omitempty"`
}

// Rule is one line of a rule table: an effect over a scope, and what to do
// when a request matches. The first matching rule decides; a request no rule
// matches is denied.
//
// Rule 是规则表的一行：某 scope 内的某类作用，以及请求命中时怎么处理。首条命中的
// 规则决定裁决；无规则命中的请求被拒绝。
type Rule struct {
	Effect   Effect       `json:"effect"`
	Scope    Scope        `json:"scope"`
	Decision DecisionKind `json:"decision"`
	Reason   string       `json:"reason,omitempty"`
}

// MarshalJSON encodes the concrete resource type with a discriminator so a
// Request survives the round trip through the approval channel.
//
// MarshalJSON 用判别字段编码具体资源类型，使 Request 经审批通道往返后仍可还原。
func (r Request) MarshalJSON() ([]byte, error) {
	type wire struct {
		Effect   Effect          `json:"effect"`
		Tool     string          `json:"tool"`
		Args     string          `json:"args,omitempty"`
		Resource json.RawMessage `json:"resource,omitempty"`
	}
	res, err := marshalResource(r.Resource)
	if err != nil {
		return nil, err
	}
	return json.Marshal(wire{Effect: r.Effect, Tool: r.Tool, Args: r.Args, Resource: res})
}

// UnmarshalJSON restores the concrete resource type from its discriminator.
//
// UnmarshalJSON 从判别字段恢复具体资源类型。
func (r *Request) UnmarshalJSON(b []byte) error {
	var wire struct {
		Effect   Effect          `json:"effect"`
		Tool     string          `json:"tool"`
		Args     string          `json:"args,omitempty"`
		Resource json.RawMessage `json:"resource,omitempty"`
	}
	if err := json.Unmarshal(b, &wire); err != nil {
		return err
	}
	res, err := unmarshalResource(wire.Resource)
	if err != nil {
		return err
	}
	r.Effect, r.Tool, r.Args, r.Resource = wire.Effect, wire.Tool, wire.Args, res
	return nil
}

type resourceWire struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func marshalResource(res Resource) (json.RawMessage, error) {
	switch v := res.(type) {
	case nil, NoResource:
		return nil, nil
	case Path:
		return json.Marshal(resourceWire{Kind: "path", Value: string(v)})
	case Hostname:
		return json.Marshal(resourceWire{Kind: "hostname", Value: string(v)})
	case Unresolved:
		return json.Marshal(resourceWire{Kind: "unresolved", Value: v.Err})
	default:
		return nil, fmt.Errorf("protocol: unsupported resource type %T", res)
	}
}

func unmarshalResource(raw json.RawMessage) (Resource, error) {
	if len(raw) == 0 {
		return NoResource{}, nil
	}
	var w resourceWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return nil, err
	}
	switch w.Kind {
	case "path":
		return Path(w.Value), nil
	case "hostname":
		return Hostname(w.Value), nil
	case "unresolved":
		return Unresolved{Err: w.Value}, nil
	default:
		return nil, fmt.Errorf("protocol: unsupported resource kind %q", w.Kind)
	}
}

// Unresolved is the resource of an effect whose target the tool could not
// name. It lies in no scope, and contract.Admit refuses it before consulting
// any policy: what cannot be located cannot be permitted.
//
// Unresolved 是工具无法指明目标的作用的资源。它不属于任何 scope，且 contract.Admit
// 在询问任何策略之前就拒绝它：无法定位的东西无法被放行。
type Unresolved struct{ Err string }

// InScope is always false.
// InScope 恒为假。
func (Unresolved) InScope(Scope) bool { return false }
