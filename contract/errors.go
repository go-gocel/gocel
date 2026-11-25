package contract

import "errors"

// Sentinel errors reported by the execution runtime.
//
// 执行内核自身报出的哨兵错误。
var (
	// ErrNilModel marks a runtime assembled without a model.
	// ErrNilModel 组装 Runtime 时未提供模型。
	ErrNilModel = errors.New("nil model")
	// ErrNilCallables marks tool execution without a tool registry.
	// ErrNilCallables 执行工具时未提供工具注册表。
	ErrNilCallables = errors.New("nil tool registry")
)
