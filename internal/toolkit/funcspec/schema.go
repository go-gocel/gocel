// Package funcspec turns a Go function signature into the JSON Schema an LLM
// tool definition needs. It is pure reflection: no state, no policy, no
// execution — give it a reflect.Type and it returns the schema a model reads.
//
// The inference rules it encodes are the tool-calling convention:
//   - a struct parameter flattens into the top-level properties;
//   - slices become arrays, maps with string keys become objects with
//     additionalProperties, byte slices become strings;
//   - `json` tags name and omit fields, `description` tags document them;
//   - a recursive type is cut off at the first repeat instead of looping.
//
// Package funcspec 把 Go 函数签名转成 LLM 工具定义所需的 JSON Schema。它是纯反射：
// 无状态、无策略、无执行——给定 reflect.Type，返回模型读到的 schema。
//
// 它编码的推导规则即工具调用约定：
//   - struct 参数展平为顶层属性；
//   - slice 变为 array，键为 string 的 map 变为带 additionalProperties 的 object，
//     byte slice 变为 string；
//   - json 标签决定字段名与省略，description 标签提供字段说明；
//   - 递归类型在首次重复处截断，而非死循环。
package funcspec

import (
	"encoding/json"
	"reflect"
	"strings"
)

// StructSchema builds the JSON Schema for a struct type. Pointer types are
// dereferenced; a non-struct type falls back to TypeSchema. A nil seen is
// allowed and starts a fresh recursion branch.
//
// StructSchema 为 struct 类型构建 JSON Schema。指针类型自动解引用；非 struct
// 类型回退到 TypeSchema。seen 可为 nil，表示开始一条新的递归分支。
func StructSchema(t reflect.Type, seen map[reflect.Type]bool) map[string]any {
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return TypeSchema(t, seen)
	}

	if seen == nil {
		seen = make(map[reflect.Type]bool)
	}
	if seen[t] {
		return map[string]any{"type": "object", "description": "circular reference"}
	}
	seen[t] = true

	properties := make(map[string]any)
	required := make([]any, 0)

	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		fieldSchema := fieldSchema(field, seen)
		if fieldSchema == nil {
			continue
		}

		name, opts := parseJSONTag(field.Tag.Get("json"))
		if name == "" {
			name = field.Name
		}
		if name == "-" {
			continue
		}

		if desc := field.Tag.Get("description"); desc != "" {
			fieldSchema["description"] = desc
		}

		properties[name] = fieldSchema

		if !opts["omitempty"] {
			required = append(required, name)
		}
	}

	result := map[string]any{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		result["required"] = required
	}

	return result
}

// TypeSchema returns the JSON Schema for a single type. `seen` carries the
// types already visited on the current branch, so recursive structures
// terminate.
//
// TypeSchema 返回单个类型的 JSON Schema。seen 记录当前分支已访问的类型，使
// 递归结构能够终止。
func TypeSchema(t reflect.Type, seen map[reflect.Type]bool) map[string]any {
	if t == rawMessageType {
		return map[string]any{"type": "object"}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		elemType := t.Elem()
		if elemType.Kind() == reflect.Uint8 {
			return map[string]any{"type": "string"}
		}
		return map[string]any{
			"type":  "array",
			"items": TypeSchema(elemType, seen),
		}
	case reflect.Map:
		if t.Key().Kind() == reflect.String {
			return map[string]any{
				"type":                 "object",
				"additionalProperties": TypeSchema(t.Elem(), seen),
			}
		}
		return map[string]any{"type": "object"}
	case reflect.Struct:
		return StructSchema(t, seen)
	case reflect.Interface:
		return map[string]any{}
	default:
		return map[string]any{"type": "string"}
	}
}

// fieldSchema returns the schema for one struct field, dereferencing pointers.
// A nil result means the field is skipped.
//
// fieldSchema 返回单个 struct 字段的 schema，自动解引用指针。返回 nil 表示
// 该字段应被跳过。
func fieldSchema(field reflect.StructField, seen map[reflect.Type]bool) map[string]any {
	ft := field.Type

	if ft.Kind() == reflect.Ptr {
		ft = ft.Elem()
	}

	return TypeSchema(ft, seen)
}

var rawMessageType = reflect.TypeOf(json.RawMessage{})

// parseJSONTag splits a `json` tag into its name and option set.
// parseJSONTag 把 json 标签拆成名称与选项集合。
func parseJSONTag(tag string) (string, map[string]bool) {
	opts := make(map[string]bool)
	if tag == "" {
		return "", opts
	}
	parts := strings.Split(tag, ",")
	name := parts[0]
	for _, opt := range parts[1:] {
		opts[strings.TrimSpace(opt)] = true
	}
	return name, opts
}
