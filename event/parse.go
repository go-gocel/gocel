package event

// ParseResult wraps parsed structured output with optional error.
// ParseResult 包装解析后的结构化输出及可能的错误。
type ParseResult struct {
	Raw   string
	Value any
	Error error
}
