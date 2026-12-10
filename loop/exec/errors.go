package exec

import "errors"

// Sentinel errors reported by the execution runtime.
//
// 执行内核自身报出的哨兵错误。
var (
	// ErrNilModel marks a runtime assembled without a model.
	// ErrNilModel 构造执行器时未提供模型。
	ErrNilModel = errors.New("nil model")
)
