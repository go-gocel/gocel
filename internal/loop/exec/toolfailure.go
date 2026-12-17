package exec

import (
	"encoding/json"
	"errors"
	"fmt"
		"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/model"
	"github.com/go-gocel/gocel/internal/tools"
)

func foldToolCallError(err error, tc *model.Call) toolExecResult {
	if errors.Is(err, runctx.ErrInputSuspended) {
		return toolExecResult{Err: err}
	}
	var stop *tools.StopError
	if errors.As(err, &stop) {
		return toolExecResult{Err: err}
	}
	var nae *NotAuthorizedError
	if errors.As(err, &nae) {
		return failedResult(tc.ID, tc.Function.Name, "tool call not authorized: "+nae.Reason,
			fmt.Errorf("tool %s not authorized: %s", tc.Function.Name, nae.Reason))
	}
	return failedResult(tc.ID, tc.Function.Name, err.Error(), err)
}

// toolIdentity returns a call's name and id, tolerating a nil call.
//
// toolIdentity 返回调用的名字与 id，容忍 nil 调用。
func toolIdentity(tc *model.Call) (name, id string) {
	if tc == nil {
		return "", ""
	}
	return tc.Function.Name, tc.ID
}

// failedResult builds a structured error result carrying the call's identity
// and a JSON-safe {"error": ...} payload; extra fields (code/tool) may be
// supplied.
//
// failedResult 构造携带调用身份与 JSON 安全 {"error": ...} 载荷的结构化错误
// 结果；可附加 code/tool 字段。
func failedResult(tcID, tcName, msg string, err error, extra ...map[string]any) toolExecResult {
	return toolExecResult{
		Message: model.NewToolMessage(jsonErrorPayload(msg, extra...), tcID, tcName),
		Err:     err,
	}
}

// jsonErrorPayload builds a JSON-safe {"error": ...} tool-message payload;
// extra fields (code/tool) may be supplied. Raw error text (quotes,
// newlines) must never break the message JSON fed back to the LLM
// provider (C6).
//
// jsonErrorPayload 构造 JSON 安全的 {"error": ...} 工具消息载荷；可附加
// code/tool 字段。原始错误文本绝不能破坏回喂给模型的消息 JSON。
func jsonErrorPayload(msg string, extra ...map[string]any) string {
	m := map[string]any{"error": msg}
	if len(extra) > 0 {
		for k, v := range extra[0] {
			m[k] = v
		}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// dispatchTool runs the terminal through the interceptor chain, or directly
// when the chain is empty (zero-cost fast path). The chain wraps the whole
// call lifecycle: the terminal owns admission and invocation.
//
// dispatchTool 让终点穿过拦截器链；链为空时直接执行（零成本快路径）。链包裹整条
// 调用生命周期：终点拥有准入与调用。
