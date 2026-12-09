package mechanism

import (
	"context"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/internal/hooks"
	"github.com/go-gocel/gocel/protocol"
)

// sampler is the Sampler an in-run collaborator (an external host answering
// a server-initiated sampling request) uses to complete outside the kernel's
// own loop. It is the agent's one model reached through the same interceptor
// chain every other model call takes — retry, limiter and audit see it — but
// without the tool schemas the kernel loop injects: a sampling request asks
// for a completion, not for the model to pick a tool.
//
// sampler 是运行内协作者（应答服务端发起的 sampling 请求的外部宿主）在内核循环之外
// 用来补全的 Sampler。它是 agent 的唯一模型，经与其他模型调用相同的拦截器链——重试、
// 限流、审计都看得见它——但不注入内核循环注入的工具 schema：sampling 请求要的是
// 一次补全，不是让模型选工具。
type sampler struct {
	model protocol.ChatModel
	hooks hooks.Registry
}

var _ contract.Sampler = (*sampler)(nil)

// NewSampler builds the Sampler over the agent's model and hook collection.
//
// NewSampler 在 agent 的模型与钩子集合之上构建 Sampler。
func (Assemble) NewSampler(model protocol.ChatModel, h contract.Registrar) contract.Sampler {
	return &sampler{model: model, hooks: h.(hooks.Registry)}
}

// Name returns the model's identifier.
// Name 返回模型标识。
func (s *sampler) Name() string {
	if s == nil || s.model == nil {
		return ""
	}
	if n, ok := s.model.(protocol.NamedModel); ok {
		return n.Name()
	}
	return ""
}

// CallModel performs one synchronous completion through the interceptors.
//
// CallModel 经拦截器链执行一次同步补全。
func (s *sampler) CallModel(ctx context.Context, runCtx contract.RunContext, msgs []*protocol.Message, opts ...protocol.GenOption) (*protocol.Message, *protocol.TokenUsage, error) {
	if s == nil || s.model == nil {
		return nil, nil, contract.ErrNilModel
	}
	call := &contract.Call{Kind: contract.CallKindModel, Messages: msgs, Opts: opts}
	hooks.StampCall(ctx, runCtx, call)
	terminal := func(ctx context.Context, c *contract.Call) (*contract.CallResult, error) {
		resp, usage, err := s.model.Generate(ctx, c.Messages, c.Opts...)
		if err != nil {
			return nil, err
		}
		return &contract.CallResult{Message: resp, Usage: usage}, nil
	}
	res, err := contract.DispatchCall(runCtx, s.hooks.Interceptors(), terminal)(ctx, call)
	if err != nil {
		return nil, nil, err
	}
	if res == nil {
		return nil, nil, nil
	}
	return res.Message, res.Usage, nil
}
