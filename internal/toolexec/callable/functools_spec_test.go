package callable_test

import (
	"context"
	"github.com/go-gocel/gocel/extension"
	"testing"

	"github.com/go-gocel/gocel/internal/toolexec/callable"
)

// TestFuncDefaults 验证 functools 规范约定的默认值：
// 未显式声明时 Kind 必须是 function，Schema 必须是 object 结构。
func TestFuncDefaults(t *testing.T) {
	add, err := callable.FromFunc(func(_ context.Context, _ extension.Run, req struct {
		A int `json:"a"`
		B int `json:"b"`
	}) int {
		return req.A + req.B
	}, callable.WithName("add"))
	if err != nil {
		t.Fatalf("FromFunc: %v", err)
	}
	if got := add.Meta().Kind; got != extension.ToolKindFunction {
		t.Fatalf("default Kind = %q, want %q", got, extension.ToolKindFunction)
	}
	s := add.Schema()
	if s["type"] != "object" {
		t.Fatalf("schema type = %v, want object", s["type"])
	}
	if _, ok := s["properties"].(map[string]any); !ok {
		t.Fatalf("schema properties missing: %v", s["properties"])
	}
}
