package shell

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

// capRunContext is a minimal RunContext whose Workspace() returns the given
// non-nil workspace; every other method reports a neutral value.
type capRunContext struct {
	ws workspace.Workspace
}

func (c *capRunContext) Invocation() string                           { return "inv" }
func (c *capRunContext) RunPath() string                              { return "agent" }
func (c *capRunContext) Workspace() workspace.Workspace               { return c.ws }
func (c *capRunContext) Channel() channel.Channel                     { return nil }
func (c *capRunContext) Sampler() tools.Sampler                       { return nil }
func (c *capRunContext) Emit(_ context.Context, ev *event.Frame) bool { return true }

var _ tools.Run = (*capRunContext)(nil)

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
