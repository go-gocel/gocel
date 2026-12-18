package session

import "fmt"

// DefaultAbortReason is the fallback abort reason used when an abort signal
// carries no explicit content. It is the single source of truth for the default,
// shared by every abort path (the runner's channel watcher and the stop-signal
// mapping).
//
// DefaultAbortReason 是中止信号未携带明确内容时使用的默认中止原因。它是该默认值的
// 单一来源，供所有中止路径（runner 的通道监听者与停止信号映射）共享。
const DefaultAbortReason = "steering abort"

// AbortError renders an abort reason in the shape every abort path emits, so a
// channel-watcher abort and a run-stop abort carry an identical error form.
// This is the single source of truth for that format; callers must not
// re-format it.
//
// AbortError 以每条中止路径都使用的一致形式渲染中止原因，使通道监听中止与
// 运行停止中止携带相同的错误形态。这是该格式的单一来源，调用方不得重新
// 格式化。
func AbortError(reason string) error {
	return fmt.Errorf("engine: %s", reason)
}
