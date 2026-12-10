package host

import (
	"context"
	"testing"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// TestRegisterRejectsInvalidInput reports invalid registrations as an error.
// Register is a public entry point whose inputs come from the caller, so it
// must validate and return — not panic. Its sibling entry point Compile
// already returns errors for unknown hosts, and one registry that answers
// invalid input two different ways is a surprise for the caller.
//
// TestRegisterRejectsInvalidInput 以错误报告非法注册。Register 是公开入口，输入
// 来自调用方，故必须校验并返回，而非 panic。同级的 Compile 对未知宿主已返回
// 错误；同一注册表对非法输入两种答复，会让调用方意外。
func TestRegisterRejectsInvalidInput(t *testing.T) {
	valid := func(context.Context, contract.RunContext, []byte) (Artifact, error) { return Artifact{}, nil }
	cases := []struct {
		name string
		spec HostSpec
		fn   CompileFunc
	}{
		{name: "empty host", spec: HostSpec{Tag: "", Provided: protocol.AllEffects(), Blob: "test blob"}, fn: valid},
		{name: "nil compile func", spec: HostSpec{Tag: protocol.Host("h"), Provided: protocol.AllEffects(), Blob: "test blob"}, fn: nil},
		{name: "empty blob description", spec: HostSpec{Tag: protocol.Host("h"), Provided: protocol.AllEffects(), Blob: ""}, fn: valid},
		{name: "blank blob description", spec: HostSpec{Tag: protocol.Host("h"), Provided: protocol.AllEffects(), Blob: "   "}, fn: valid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRegistry()
			err := r.Register(tc.spec, tc.fn)
			if err == nil {
				t.Fatalf("Register accepted %s", tc.name)
			}
			if r.Has(tc.spec.Tag) {
				t.Fatalf("Register stored a broken mapping for %q", tc.spec.Tag)
			}
		})
	}
}

// TestRegisterAcceptsValidInput pins the success path and the last-writer-wins
// replacement documented on Register.
//
// TestRegisterAcceptsValidInput 锁定成功路径，以及 Register 文档所述的
// 后者覆盖语义。
func TestRegisterAcceptsValidInput(t *testing.T) {
	r := NewRegistry()
	first := func(context.Context, contract.RunContext, []byte) (Artifact, error) { return Artifact{}, nil }
	second := func(context.Context, contract.RunContext, []byte) (Artifact, error) { return Artifact{}, nil }

	if err := r.Register(HostSpec{Tag: protocol.Host("h"), Provided: protocol.AllEffects(), Blob: "first blob"}, first); err != nil {
		t.Fatalf("first register: %v", err)
	}
	if err := r.Register(HostSpec{Tag: protocol.Host("h"), Provided: protocol.AllEffects(), Blob: "second blob"}, second); err != nil {
		t.Fatalf("replace register: %v", err)
	}
	if !r.Has(protocol.Host("h")) {
		t.Fatal("host h not registered")
	}
	// Replacement replaces the whole declaration, not only the compiler: a
	// stale blob description would describe a parser that no longer runs.
	//
	// 替换替换整份声明，而非仅编译器：陈旧的 blob 描述会描述一个已不再运行的
	// 解析器。
	specs := r.Specs()
	if len(specs) != 1 || specs[0].Blob != "second blob" {
		t.Fatalf("Specs() = %+v, want the replacement declaration", specs)
	}
}
