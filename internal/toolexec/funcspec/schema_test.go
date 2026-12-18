package funcspec_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/go-gocel/gocel/internal/toolexec/funcspec"
)

// TestStructSchemaAcceptsNilSeen is the regression for the nil-map panic
// carried over from the pre-split schema builder: a caller passing nil (the
// natural "no recursion yet" value) must get a schema, not a crash.
//
// TestStructSchemaAcceptsNilSeen 是拆分前 schema 构建器中 nil map panic 的回归
// 测试：传入 nil（"尚无递归"的自然取值）的调用方必须拿到 schema，而不是崩溃。
func TestStructSchemaAcceptsNilSeen(t *testing.T) {
	type args struct {
		Name string `json:"name"`
	}

	got := funcspec.StructSchema(reflect.TypeOf(args{}), nil)
	if got["type"] != "object" {
		t.Fatalf("type = %v, want object", got["type"])
	}
}

// TestStructSchemaFlattensFields pins the core convention: a struct parameter
// becomes the top-level object schema, exported fields become properties, and
// a `json:"-"` field is dropped.
//
// TestStructSchemaFlattensFields 锁定核心约定：struct 参数成为顶层 object
// schema，导出字段成为属性，`json:"-"` 字段被丢弃。
func TestStructSchemaFlattensFields(t *testing.T) {
	type args struct {
		Name    string  `json:"name" description:"the name"`
		Count   int     `json:"count,omitempty"`
		Skipped string  `json:"-"`
		Ratio   float64 `json:"ratio"`
	}

	got := funcspec.StructSchema(reflect.TypeOf(args{}), nil)

	props, ok := got["properties"].(map[string]any)
	if !ok {
		t.Fatalf("properties missing from %v", got)
	}
	if _, present := props["Skipped"]; present {
		t.Fatal(`json:"-" field must be omitted`)
	}
	if desc := props["name"].(map[string]any)["description"]; desc != "the name" {
		t.Fatalf("name description = %v, want %q", desc, "the name")
	}
	if typ := props["ratio"].(map[string]any)["type"]; typ != "number" {
		t.Fatalf("ratio type = %v, want number", typ)
	}

	required, _ := got["required"].([]any)
	if len(required) != 2 {
		t.Fatalf("required = %v, want exactly the two non-omitempty fields", required)
	}
	for _, name := range required {
		if name == "count" {
			t.Fatal("omitempty field must not be required")
		}
	}
}

// TestTypeSchemaMapsGoTypesToJSONTypes covers the scalar and container mapping
// table, including the byte-slice-as-string and string-keyed-map rules.
//
// TestTypeSchemaMapsGoTypesToJSONTypes 覆盖标量与容器映射表，含 byte 切片视为
// string、字符串键 map 视为 object 的规则。
func TestTypeSchemaMapsGoTypesToJSONTypes(t *testing.T) {
	cases := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"string", reflect.TypeOf(""), "string"},
		{"bool", reflect.TypeOf(false), "boolean"},
		{"int", reflect.TypeOf(0), "integer"},
		{"uint8", reflect.TypeOf(uint8(0)), "integer"},
		{"float64", reflect.TypeOf(0.0), "number"},
		{"bytes", reflect.TypeOf([]byte(nil)), "string"},
		{"string slice", reflect.TypeOf([]string(nil)), "array"},
		{"string map", reflect.TypeOf(map[string]int(nil)), "object"},
		{"raw message", reflect.TypeOf(json.RawMessage(nil)), "object"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := funcspec.TypeSchema(tc.typ, nil)
			if got["type"] != tc.want {
				t.Fatalf("type = %v, want %v (schema %v)", got["type"], tc.want, got)
			}
		})
	}
}

// TestTypeSchemaTerminatesOnRecursiveType guards the recursion cut-off: a type
// that contains itself must produce a finite schema instead of looping.
//
// TestTypeSchemaTerminatesOnRecursiveType 守护递归截断：包含自身的类型必须产出
// 有限 schema，而非死循环。
func TestTypeSchemaTerminatesOnRecursiveType(t *testing.T) {
	type node struct {
		Child *node `json:"child"`
	}

	got := funcspec.StructSchema(reflect.TypeOf(node{}), nil)
	props := got["properties"].(map[string]any)
	child := props["child"].(map[string]any)
	if child["description"] != "circular reference" {
		t.Fatalf("recursive child = %v, want a circular-reference marker", child)
	}
}

// TestStructSchemaPtrIsDereferenced pins that a pointer argument produces the
// same schema as its value form.
//
// TestStructSchemaPtrIsDereferenced 锁定指针参数与其值形式产出相同 schema。
func TestStructSchemaPtrIsDereferenced(t *testing.T) {
	type args struct {
		Value string `json:"value"`
	}

	value := funcspec.StructSchema(reflect.TypeOf(args{}), nil)
	ptr := funcspec.StructSchema(reflect.TypeOf(&args{}), nil)

	if !reflect.DeepEqual(value, ptr) {
		t.Fatalf("pointer schema %v differs from value schema %v", ptr, value)
	}
}
