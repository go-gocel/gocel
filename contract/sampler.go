package contract

import (
	"context"

	"github.com/go-gocel/gocel/protocol"
)

// Sampler is the narrow per-run model capability an in-run collaborator needs
// to synthesize a completion outside the kernel's own loop — notably an
// external host answering a server-initiated sampling request (MCP
// sampling/createMessage). It is deliberately smaller than ModelExecutor: a
// host may ask the model, nothing more.
//
// Sampler 是运行内协作者在核循环之外合成补全所需的窄 per-run 模型能力——典型为
// 外部宿主应答服务端发起的 sampling 请求（MCP sampling/createMessage）。它刻意
// 小于 ModelExecutor：宿主只能问模型，仅此而已。
type Sampler interface {
	// Name returns the model's identifier, so a collaborator can attribute
	// the completions it asks for (an MCP sampling response carries the
	// model name).
	//
	// Name 返回模型标识，使协作者能标注它所请求的补全（MCP sampling 响应携带
	// 模型名）。
	Name() string

	// CallModel performs one synchronous model call for the given run.
	//
	// CallModel 为给定运行执行一次同步模型调用。
	CallModel(ctx context.Context, runCtx RunContext, msgs []*protocol.Message, opts ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error)
}
