package mcp

import (
	"context"
	"github.com/go-gocel/gocel/internal/channel"
	"github.com/go-gocel/gocel/internal/event"
	"github.com/go-gocel/gocel/internal/tools"
	"github.com/go-gocel/gocel/internal/workspace"
)

// Tests build the same mechanisms a session does, through the public
// fake tools.Run; nothing here reaches into the kernel.
// implementation.
//
// 测试把通道、工作区与 sampler 绑到假的 tools.Run，不伸入内核。
// 内部实现。
// fakeRun is a tools.Run bound to a channel, a workspace and a sampler: what
// an MCP host asks of its run.
//
// fakeRun 是绑定到通道、工作区与 sampler 的 tools.Run：MCP 宿主向运行索取的全部。
type fakeRun struct {
	ch  channel.Channel
	ws  workspace.Workspace
	smp tools.Sampler
}

func (r fakeRun) Invocation() string             { return "inv" }
func (r fakeRun) RunPath() string                { return "agent" }
func (r fakeRun) Workspace() workspace.Workspace { return r.ws }
func (r fakeRun) Emit(_ context.Context, ev *event.Frame) bool {
	if r.ch == nil {
		return false
	}
	return r.ch.Publish(&channel.Event{Payload: ev})
}
func (r fakeRun) Channel() channel.Channel { return r.ch }
func (r fakeRun) Sampler() tools.Sampler   { return r.smp }

// newRunContext builds the run environment for a test.
func newRunContext(ch channel.Channel, ws workspace.Workspace, smp tools.Sampler) tools.Run {
	return fakeRun{ch: ch, ws: ws, smp: smp}
}
