package grep

import (
	"context"
	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/event"
	"github.com/go-gocel/gocel/internal/tools"
	"github.com/go-gocel/gocel/internal/workspace"
)

// Tests bind a workspace and a channel to a fake tools.Run; nothing here reaches
// into the kernel.

//
// 测试把工作区与通道绑到一个假的 tools.Run；没有任何测试伸入内核。
// 内部实现。

// fakeRun is a tools.Run bound to a workspace and a channel: everything a
// search or shell tool asks of its run.
//
// fakeRun 是绑定到工作区与通道的 tools.Run：搜索或 shell 工具向运行索取的全部。
type fakeRun struct {
	ws workspace.Workspace
	ch channel.Channel
}

func (r fakeRun) Invocation() string             { return "inv" }
func (r fakeRun) RunPath() string                { return "agent" }
func (r fakeRun) Workspace() workspace.Workspace { return r.ws }
func (r fakeRun) Emit(_ context.Context, ev *event.Frame) bool {
	if r.ch == nil {
		return false
	}
	return r.ch.Publish(&channel.Event{Droppable: ev.Kind == event.FrameOutput, Payload: ev})
}
func (r fakeRun) Channel() channel.Channel { return r.ch }
func (r fakeRun) Sampler() tools.Sampler   { return nil }

// newRunContext builds the run environment for a test.
func newRunContext(ws workspace.Workspace, ch channel.Channel) tools.Run {
	return fakeRun{ws: ws, ch: ch}
}
