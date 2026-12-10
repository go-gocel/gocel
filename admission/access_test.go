package admission

import (
	"encoding/json"
	"testing"
)

// TestPathInScope pins the path-containment rule a permission scope applies:
// component-wise nesting, never a string prefix.
//
// TestPathInScope 固定权限范围对路径的包含判定：按路径分量嵌套，绝不按字符串前缀。
func TestPathInScope(t *testing.T) {
	s := Scope{Paths: []Path{"/work"}}
	cases := map[Path]bool{
		"/work":        true,
		"/work/a":      true,
		"/work/a/b":    true,
		"/workspace":   false, // shares a prefix, not a parent
		"/other":       false,
		"/work/../etc": false, // caller must have cleaned; still not under
	}
	for p, want := range cases {
		if got := p.InScope(s); got != want {
			t.Errorf("Path(%q).InScope = %v, want %v", p, got, want)
		}
	}
	if !(Path("/anywhere")).InScope(Scope{}) {
		t.Fatal("zero scope must admit every path")
	}
}

// TestHostnameInScope pins hostname matching: exact names, zero scope admits
// all.
//
// TestHostnameInScope 固定主机名匹配：精确名字，零 scope 放行全部。
func TestHostnameInScope(t *testing.T) {
	s := Scope{Hostnames: []Hostname{"api.example.com"}}
	if !(Hostname("api.example.com")).InScope(s) {
		t.Fatal("listed hostname must be in scope")
	}
	if (Hostname("evil.example.com")).InScope(s) {
		t.Fatal("unlisted hostname must not be in scope")
	}
	if !(Hostname("anything")).InScope(Scope{}) {
		t.Fatal("zero scope must admit every hostname")
	}
}

// TestNoResourceAlwaysInScope pins that an effect with no target has nothing
// to be outside of.
//
// TestNoResourceAlwaysInScope 固定无目标的作用没有「之外」。
func TestNoResourceAlwaysInScope(t *testing.T) {
	if !(NoResource{}).InScope(Scope{Paths: []Path{"/x"}, Hostnames: []Hostname{"h"}}) {
		t.Fatal("NoResource must be in every scope")
	}
}

// TestScopeIntersectMatrix pins every intersection shape on both resource
// axes. nil admits all, a non-nil empty list admits none, and the intersection
// of roots that do not overlap is empty-not-nil — an earlier revision got
// that wrong on each axis in turn, so both are enumerated here.
//
// TestScopeIntersectMatrix 固定两条资源轴上全部交集形态。nil 放行全部，非 nil 空切片
// 不放任何，互不重叠的根的交集是「空」而非「nil」——早先修订在两条轴上各错了一次，
// 故此处逐一枚举。
func TestScopeIntersectMatrix(t *testing.T) {
	P := func(p ...string) []Path {
		r := []Path{}
		for _, x := range p {
			r = append(r, Path(x))
		}
		return r
	}
	N := func(p ...string) []Hostname {
		r := []Hostname{}
		for _, x := range p {
			r = append(r, Hostname(x))
		}
		return r
	}
	type sc = Scope
	cases := []struct {
		name   string
		a, b   Scope
		paths  []Path // 期望的 Paths：nil 表示无限制；[] 表示不放任何
		hostOk map[string]bool
	}{
		{"nil,nil paths", sc{}, sc{}, nil, nil},
		{"nil,empty paths", sc{}, sc{Paths: []Path{}}, []Path{}, nil},
		{"empty,nil paths", sc{Paths: []Path{}}, sc{}, []Path{}, nil},
		{"nil,restricted paths", sc{}, sc{Paths: P("/w")}, P("/w"), nil},
		{"restricted,nil paths", sc{Paths: P("/w")}, sc{}, P("/w"), nil},
		{"nested paths", sc{Paths: P("/w")}, sc{Paths: P("/w/src")}, P("/w/src"), nil},
		{"disjoint paths", sc{Paths: P("/a")}, sc{Paths: P("/b")}, []Path{}, nil},
		{"overlap partial", sc{Paths: P("/a", "/b")}, sc{Paths: P("/b", "/c")}, P("/b"), nil},
		{"empty,restricted", sc{Paths: []Path{}}, sc{Paths: P("/w")}, []Path{}, nil},
	}
	for _, c := range cases {
		got := c.a.Intersect(c.b)
		var ok bool
		if c.paths == nil {
			ok = got.Paths == nil
		} else {
			ok = len(got.Paths) == len(c.paths)
			for i := range c.paths {
				if ok && got.Paths[i] != c.paths[i] {
					ok = false
				}
			}
		}
		if !ok {
			t.Errorf("%s: Paths = %v, want %v", c.name, got.Paths, c.paths)
		}
		_ = N
	}
	// Hostnames
	hc := []struct {
		name string
		a, b Scope
		want []Hostname
	}{
		{"nil,nil hosts", sc{}, sc{}, nil},
		{"nil,restricted hosts", sc{}, sc{Hostnames: N("a")}, N("a")},
		{"overlap hosts", sc{Hostnames: N("a", "b")}, sc{Hostnames: N("b", "c")}, N("b")},
		{"disjoint hosts", sc{Hostnames: N("a")}, sc{Hostnames: N("b")}, []Hostname{}},
	}
	for _, c := range hc {
		got := c.a.Intersect(c.b)
		if len(got.Hostnames) != len(c.want) {
			t.Errorf("%s: Hostnames = %v, want %v", c.name, got.Hostnames, c.want)
			continue
		}
		for i := range c.want {
			if got.Hostnames[i] != c.want[i] {
				t.Errorf("%s: Hostnames = %v, want %v", c.name, got.Hostnames, c.want)
			}
		}
	}
	// 关键语义：disjoint 的结果不放任何 hostname
	d := sc{Hostnames: N("a")}.Intersect(sc{Hostnames: N("b")})
	if (Hostname("a")).InScope(d) {
		t.Error("disjoint hostnames intersection admitted a")
	}
	if (Hostname("any")).InScope(d) {
		t.Error("disjoint hostnames intersection admitted any")
	}
}

// TestDecisionKindStrings pins the wire names of the verdicts.
//
// TestDecisionKindStrings 固定裁决的线协议名。
func TestDecisionKindStrings(t *testing.T) {
	want := map[DecisionKind]string{Allow: "allow", Ask: "ask", Deny: "deny", DecisionKind(9): "unknown"}
	for k, w := range want {
		if k.String() != w {
			t.Errorf("%d.String() = %q, want %q", k, k.String(), w)
		}
	}
}

// TestRequestRoundTripAllResources pins that every Resource type survives the
// JSON round trip, that an unknown kind fails to decode rather than silently
// becoming nil, and that an unsupported type fails to encode rather than
// being dropped.
//
// TestRequestRoundTripAllResources 固定每种 Resource 类型经 JSON 往返不丢失；未知
// kind 解码必须报错而非静默变 nil；不支持的类型编码必须报错而非被丢弃。
func TestRequestRoundTripAllResources(t *testing.T) {
	for _, res := range []Resource{Path("/p"), Hostname("h"), NoResource{}, Unresolved{Err: "e"}} {
		in := Request{Effect: EffectWrite, Resource: res, Tool: "t", Args: `{"a":1}`}
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatalf("%T: %v", res, err)
		}
		var out Request
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("%T: %v", res, err)
		}
		if out.Resource != res || out.Effect != EffectWrite || out.Tool != "t" || out.Args != `{"a":1}` {
			t.Errorf("%T round trip = %#v", res, out.Resource)
		}
	}
	// 未知 kind 必须报错而非静默成 nil
	var out Request
	if err := json.Unmarshal([]byte(`{"effect":2,"resource":{"kind":"bogus","value":"x"}}`), &out); err == nil {
		t.Error("unknown resource kind must fail to decode")
	}
	// 不支持的 Resource 类型必须报错而非静默丢
	if _, err := json.Marshal(Request{Resource: unsupportedRes{}}); err == nil {
		t.Error("unsupported resource type must fail to encode")
	}
}

type unsupportedRes struct{}

func (unsupportedRes) InScope(Scope) bool { return true }
