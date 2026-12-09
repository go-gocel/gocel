package protocol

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

// TestScopeIntersect pins that the intersection keeps nesting: the root of
// one side that lies under the other side's root survives, and a restriction
// on one side is a restriction on the result.
//
// TestScopeIntersect 固定交集保留嵌套：一侧的根若落在另一侧的根之下则保留，且任一侧
// 的限制都是结果的限制。
func TestScopeIntersect(t *testing.T) {
	outer := Scope{Paths: []Path{"/work"}}
	inner := Scope{Paths: []Path{"/work/src"}}
	got := outer.Intersect(inner)
	if len(got.Paths) != 1 || got.Paths[0] != "/work/src" {
		t.Fatalf("intersect = %v, want [/work/src]", got.Paths)
	}
	if Path("/work/other").InScope(got) {
		t.Fatal("intersection must not admit a path outside the inner root")
	}

	disjoint := Scope{Paths: []Path{"/elsewhere"}}.Intersect(outer)
	if len(disjoint.Paths) != 0 {
		t.Fatalf("disjoint intersect = %v, want empty (admits nothing)", disjoint.Paths)
	}
	if Path("/anything").InScope(disjoint) {
		t.Fatal("empty path list from disjoint roots admits nothing, but zero-scope rule admitted it")
	}

	mixed := Scope{}.Intersect(Scope{Hostnames: []Hostname{"h"}})
	if len(mixed.Hostnames) != 1 {
		t.Fatalf("zero scope must take the other side's restriction: %v", mixed.Hostnames)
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

// TestRequestJSON pins that a Request survives a JSON round trip with its
// concrete resource type restored. A Request crosses the approval channel,
// so its encoding is part of the contract.
//
// TestRequestJSON 固定 Request 经 JSON 往返后具体资源类型得以恢复。Request 会跨审批
// 通道传递，故其编码属于契约。
func TestRequestJSON(t *testing.T) {
	in := Request{Effect: EffectWrite, Resource: Path("/w/f"), Tool: "write", Args: `{"path":"f"}`}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out Request
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	p, ok := out.Resource.(Path)
	if !ok || p != "/w/f" || out.Effect != EffectWrite || out.Tool != "write" || out.Args != `{"path":"f"}` {
		t.Fatalf("round trip = %+v (resource %T), want %+v", out, out.Resource, in)
	}

	none, err := json.Marshal(Request{Effect: EffectExec, Resource: NoResource{}, Tool: "shell"})
	if err != nil {
		t.Fatal(err)
	}
	var back Request
	if err := json.Unmarshal(none, &back); err != nil {
		t.Fatal(err)
	}
	if _, ok := back.Resource.(NoResource); !ok {
		t.Fatalf("NoResource round trip = %T, want NoResource", back.Resource)
	}
}
