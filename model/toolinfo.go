package model

// ToolInfo provides a summary of a tool for LLM function-calling schemas.
//
// ToolInfo 提供工具摘要，用于 LLM 函数调用 schema。
type ToolInfo struct {
	Name        string
	Description string
	Parameters  map[string]any
	Kind        string
}
