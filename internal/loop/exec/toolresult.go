package exec

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/toolexec"
	"github.com/go-gocel/gocel/model"
)

func dispatchTool(ctx context.Context, runCtx runctx.RunContext, call *extension.Call, interceptors []extension.Interceptor, terminal extension.Next) (*extension.CallResult, error) {
	if len(interceptors) == 0 {
		return terminal(ctx, call)
	}
	return toolexec.DispatchCall(runCtx, interceptors, terminal)(ctx, call)
}

// runToolResult runs a tool, honoring the optional ToolWithResult capability.
// Tools that only implement Tool return a nil parts slice — the zero value
// that keeps the text-only path unchanged.
//
// runToolResult 执行工具，支持可选的 ToolWithResult 能力。仅实现 Tool
// 的工具返回 nil 片段——该零值保持纯文本路径不变。
func runToolResult(ctx context.Context, env runctx.RunContext, t extension.Callable, argsJSON string) (string, []model.ContentPart, error) {
	if twr, ok := t.(extension.ResultCallable); ok {
		return twr.RunResult(ctx, env, argsJSON)
	}
	s, err := t.Run(ctx, env, argsJSON)
	return s, nil, err
}

// newToolResultMessage builds a tool result message, attaching multimodal
// content parts when present. A nil parts slice yields a text-only message.
//
// newToolResultMessage 构造工具结果消息，存在多模态片段时一并附加。
// nil 片段保持纯文本消息不变。
func newToolResultMessage(content string, parts []model.ContentPart, toolCallID, toolName string) *model.Message {
	msg := model.NewToolMessage(content, toolCallID, toolName)
	if len(parts) > 0 {
		msg.ContentParts = parts
	}
	return msg
}

// toolResultMessages flattens toolExecResult into the message list, dropping
// calls that did not commit (a suspended call carries a nil message).
//
// toolResultMessages 把 toolExecResult 展平为消息列表，丢弃未提交的调用
// （挂起的调用携带 nil 消息）。
func toolResultMessages(results []toolExecResult) []*model.Message {
	msgs := make([]*model.Message, 0, len(results))
	for _, r := range results {
		if r.Message == nil {
			continue
		}
		msgs = append(msgs, r.Message)
	}
	return msgs
}

// stopFromResults returns the first control signal a call raised, so the
// batch can hand it to the kernel: an orderly stop (StopError) or a
// suspension (runctx.ErrInputSuspended, from an Ask that parked for a human). nil
// when neither. Ordinary per-call failures stay folded into the messages and
// are not reported here.
//
// stopFromResults 返回某次调用抛出的首个控制信号，使批次能把它交给内核：有序停止
// （StopError）或挂起（runctx.ErrInputSuspended，来自为人停驻的 Ask）。二者皆无时返回 nil。
// 普通的单次调用失败折入消息，不在此报告。
func stopFromResults(results []toolExecResult) error {
	for _, r := range results {
		var stop *toolexec.StopError
		if errors.As(r.Err, &stop) {
			return r.Err
		}
		if errors.Is(r.Err, runctx.ErrInputSuspended) {
			return r.Err
		}
	}
	return nil
}

// requestOf builds the Request of one effect for the call being judged,
// asking the tool for the resource when it resolves one and falling back to
// NoResource when it does not. A resolver error is a refusal: a resource the
// tool cannot name cannot be judged in scope.
//
// requestOf 为被裁判调用的一项作用构建 Request：工具提供解析器时向它索取资源，否则
// 回退到 NoResource。解析器出错即为拒绝：工具说不出资源，就无法裁判其是否在范围内。
