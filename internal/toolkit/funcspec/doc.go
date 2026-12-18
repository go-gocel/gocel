// Package funcspec 把 Go 类型变成 JSON Schema：结构体的字段即属性，tag 与类型决定
// 约束。toolkit/callable 用它生成模型看到的参数 schema。
//
// # 它是什么
//
// 反射驱动的 schema 推导。
//
// # 在项目中的位置
//
// toolkit 能力面的叶子子包。只依赖标准库。
//
// # 开放的 API
//
//	StructSchema(v any) map[string]any   结构体的 schema
//	TypeSchema(t reflect.Type) map[string]any   任意类型的 schema
//
// # 怎么用
//
// 一般不直接使用；写工具时由 callable 代劳。
package funcspec
