package protocol

import "fmt"

// ErrorCode is a machine-readable error classification carried on errors
// that opt into it (currently ModelError, set by model providers).
//
// ErrorCode 是机器可读的错误分类码，由选择携带它的错误使用
// （目前仅 ModelError，由模型提供方设置）。
type ErrorCode string

const (
	// CodeModelError marks model-call failures (API errors, timeouts).
	// CodeModelError 模型调用失败（API 异常、超时）。
	CodeModelError ErrorCode = "MODEL_ERROR"
)

// ModelError is the model-call failure contract produced by provider
// adapters (gocel/llm). Retryable is a declaration for resiliency layers;
// permanent model failures must not fall through to generic retry defaults.
//
// ModelError 是模型提供方适配器（gocel/llm）产出的模型调用失败契约。
// Retryable 是给弹性层的声明：声明为不可重试的模型错误不得落入通用
// 重试兜底。
type ModelError struct {
	Code      ErrorCode
	Model     string
	Cause     error
	Message   string
	Retryable bool
}

// Error returns the formatted model error message.
// Error 返回格式化后的模型错误消息。
func (e *ModelError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("[MODEL_ERROR] model %q: %s (retryable=%v): %v", e.Model, e.Message, e.Retryable, e.Cause)
	}
	return fmt.Sprintf("[MODEL_ERROR] model %q: %s (retryable=%v)", e.Model, e.Message, e.Retryable)
}

// Unwrap returns the underlying cause error.
// Unwrap 返回底层原因错误。
func (e *ModelError) Unwrap() error { return e.Cause }
