package protocol

import "encoding/json"

// GenOption configures a chat model generation call.
// GenOption 是模型调用参数的配置选项函数。
type GenOption func(*GenConfig)

// GenConfig holds all configurable parameters for a model call.
//
// GenConfig 保存模型调用的所有可配置参数。
type GenConfig struct {
	Tools          []*ToolInfo
	Temperature    float32
	MaxTokens      int
	TopP           float32
	Stop           []string
	Meta           map[string]any
	ResponseFormat *ResponseFormat
}

// Apply applies all given options to the config.
// Apply 将所有选项应用到配置中。
func (c *GenConfig) Apply(opts []GenOption) {
	for _, opt := range opts {
		opt(c)
	}
}

// ResponseFormat controls the output format of the model response.
//
// ResponseFormat 控制模型输出的格式。
type ResponseFormat struct {
	// Type is one of "text", "json_object", or "json_schema".
	Type string `json:"type"`
	// Schema is the JSON Schema for "json_schema" mode (optional).
	Schema json.RawMessage `json:"json_schema,omitempty"`
}

// ResponseFormatJSON returns a format that asks the model to output valid JSON.
//
// ResponseFormatJSON 要求模型输出合法 JSON，不约束具体结构。
func ResponseFormatJSON() ResponseFormat {
	return ResponseFormat{Type: "json_object"}
}

// ResponseFormatJSONSchema returns a format that asks the model to output
// JSON conforming to the given JSON Schema.
//
// ResponseFormatJSONSchema 要求模型输出符合给定 JSON Schema 的 JSON。
func ResponseFormatJSONSchema(schema json.RawMessage) ResponseFormat {
	return ResponseFormat{Type: "json_schema", Schema: schema}
}

// WithResponseFormat sets the response format for a model call.
//
// WithResponseFormat 设置模型调用的响应格式。
func WithResponseFormat(format ResponseFormat) GenOption {
	return func(c *GenConfig) {
		c.ResponseFormat = &format
	}
}

// WithTools sets the tools available for the model call.
//
// WithTools 设置模型调用可用的工具列表。
func WithTools(tools []*ToolInfo) GenOption {
	return func(c *GenConfig) {
		c.Tools = tools
	}
}

// WithTemperature sets the temperature for the model call.
//
// WithTemperature 设置模型调用的 temperature 参数。
func WithTemperature(temp float32) GenOption {
	return func(c *GenConfig) {
		c.Temperature = temp
	}
}

// WithMaxTokens sets the maximum tokens for the model call.
//
// WithMaxTokens 设置模型调用的最大 token 数。
func WithMaxTokens(max int) GenOption {
	return func(c *GenConfig) {
		c.MaxTokens = max
	}
}

// WithTopP sets the top-p sampling parameter.
//
// WithTopP 设置 top-p 采样参数。
func WithTopP(topP float32) GenOption {
	return func(c *GenConfig) {
		c.TopP = topP
	}
}

// WithStop sets the stop sequences.
//
// WithStop 设置停止序列。
func WithStop(stop []string) GenOption {
	return func(c *GenConfig) {
		c.Stop = stop
	}
}
