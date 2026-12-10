package gocel

import "github.com/go-gocel/gocel/extension"

// 扩展作者的 DSL。实现属于 extension 模块（extension/api.go），根包只保留
// 调用手感：写扩展的人仍然写 gocel.Ext / gocel.Define，概念却归位到扩展模块。
//
// The extension-authoring DSL. The implementation belongs to the extension
// module (extension/api.go); the root only keeps the call shape.
type (
	// ExtOption configures an extension being assembled.
	// ExtOption 配置正在组装的扩展。
	ExtOption = extension.ExtOption

	// DefineOption configures one tool definition.
	// DefineOption 配置一个工具定义。
	DefineOption = extension.DefineOption

	// HookFunc is the intercept hook shape.
	// HookFunc 是拦截钩子的形态。
	HookFunc = extension.HookFunc

	// CallView is the read-only view a hook sees.
	// CallView 是钩子看到的只读视图。
	CallView = extension.CallView
)

var (
	// Ext assembles an extension from options.
	// Ext 由选项组装一个扩展。
	Ext = extension.Ext

	// Define declares one tool from a Go function.
	// Define 由一个 Go 函数声明一个工具。
	Define = extension.Define

	// Use adds an existing callable to the extension.
	// Use 把一个既有 callable 加入扩展。
	Use = extension.Use

	// Hook installs an intercept hook.
	// Hook 安装一个拦截钩子。
	Hook = extension.Hook
)

// Desc sets the model-facing description of a defined tool.
// Desc 设置被定义工具的模型可见描述。
func Desc(desc string) DefineOption { return extension.Desc(desc) }