package tools

import (
	"context"

	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/event"
	"github.com/go-gocel/gocel/internal/model"
	"github.com/go-gocel/gocel/internal/workspace"
)

// Run is what a capability may ask of the run it executes in: which run it
// is (Invocation, RunPath), where files may go (Workspace), how to publish an
// event (Emit), how to reach the input stream (Channel), and how to ask the
// run's model for a plain completion (Sampler).
//
// It is declared here, at the consumer: a tool, an interceptor and a host all
// see a capability's view of the run, never the kernel's own run context. The
// kernel's run context satisfies it structurally.
//
// Run 是能力可以向它所在的运行索取的全部：它是哪次运行（Invocation、RunPath）、
// 文件能去哪里（Workspace）、怎么发事件（Emit）、怎么接触输入流（Channel）、怎么让
// 运行的模型做一次补全（Sampler）。
//
// 它声明在消费侧：工具、拦截器、宿主看到的是能力视角的运行，而不是内核自己的运行
// 环境。内核的运行环境在结构上满足它。
type Run interface {
	Invocation() string
	RunPath() string
	Workspace() workspace.Workspace
	Emit(ctx context.Context, ev *event.Frame) bool
	Channel() channel.Channel
	Sampler() Sampler
}

// Sampler is the run's model-call capability as a capability sees it: one
// plain completion through the same interceptor chain every other model call
// goes through. It is how an external host answers a server-side sampling
// request with the run's own model.
//
// Sampler 是能力视角下运行的模型调用能力：经与其他模型调用相同的拦截器链做一次
// 普通补全。外部宿主用它、以运行自己的模型应答服务端的 sampling 请求。
type Sampler interface {
	Name() string
	CallModel(ctx context.Context, run Run, msgs []*model.Message, opts ...model.GenOption) (*model.Message, *model.TokenUsage, error)
}
