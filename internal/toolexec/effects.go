package toolexec

import (
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/model"
)

var conservativeFallback = []admission.Effect{admission.EffectWrite, admission.EffectExec}

// EffectiveEffects returns the callable's declared effects, or the
// conservative default when none are declared.
//
// EffectiveEffects 返回可调用声明的副作用；未声明时返回保守默认。
func EffectiveEffects(c extension.Callable) []admission.Effect {
	effects := c.Meta().Effects
	if len(effects) == 0 {
		return append([]admission.Effect(nil), conservativeFallback...)
	}
	return append([]admission.Effect(nil), effects...)
}

// ProvidedEffects returns the effects the callable's origin physically
// provides. The sandbox question only exists at an external host boundary:
// in-process callables (functions, builtins, agents) have none and report
// the full set; an external callable reports exactly what its host declared
// at registration (zero = nothing, fail-closed).
//
// ProvidedEffects 返回可调用来源物理提供的副作用。沙箱问题只存在于外部宿主边界：
// 进程内可调用（函数、内置、agent）没有该边界，报告全集；外部可调用报告宿主在
// 注册时声明的集合（零值 = 什么都不提供，fail-closed）。
func ProvidedEffects(c extension.Callable) admission.EffectSet {
	if c.Meta().Kind == extension.ToolKindExternal {
		return c.Meta().Provided
	}
	return admission.AllEffects()
}

// FromInfo converts a Callable to its ToolInfo representation.
//
// FromInfo 将 Callable 转换为 ToolInfo 表示。
func FromInfo(c extension.Callable) *model.ToolInfo {
	return &model.ToolInfo{
		Name:        c.Name(),
		Description: c.Description(),
		Parameters:  c.Schema(),
	}
}

// FromCallables converts a slice of Callables to a ToolInfo slice.
//
// FromCallables 将可调用切片转换为 ToolInfo 切片。
func FromCallables(callables []extension.Callable) []*model.ToolInfo {
	infos := make([]*model.ToolInfo, len(callables))
	for i, c := range callables {
		infos[i] = FromInfo(c)
	}
	return infos
}

// NormalizeToolCall normalizes a tool call's ID, type, and arguments.
//
// NormalizeToolCall 标准化工具调用的 ID、类型和参数。
func NormalizeToolCall(tc *model.Call) {
	if tc == nil {
		return
	}
	if tc.Type == "" {
		tc.Type = "function"
	}
	if tc.ID == "" {
		tc.ID = "call_" + session.SessionID()
	}
	if tc.Function.Arguments == "" {
		tc.Function.Arguments = "{}"
	}
}
