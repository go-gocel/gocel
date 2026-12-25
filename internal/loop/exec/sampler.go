package exec

import (
	"context"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/internal/toolkit"
	"github.com/go-gocel/gocel/model"
	"log/slog"
	"time"
)

// sampler is the extension.Sampler an in-run collaborator (an external host answering
// a server-initiated sampling request) uses to complete outside the kernel's
// own loop. It is the agent's one model reached through the same interceptor
// chain every other model call takes — retry, limiter and audit see it — but
// without the tool schemas the kernel loop injects: a sampling request asks
// for a completion, not for the model to pick a tool.
//
// sampler 是运行内协作者（应答服务端发起的 sampling 请求的外部宿主）在内核循环之外
// 用来补全的 extension.Sampler。它是 agent 的唯一模型，经与其他模型调用相同的拦截器链——重试、
// 限流、审计都看得见它——但不注入内核循环注入的工具 schema：sampling 请求要的是
// 一次补全，不是让模型选工具。
type sampler struct {
	model model.ChatModel
	hooks hooks.HookRegistry
}

var _ extension.Sampler = (*sampler)(nil)

// NewSampler builds the extension.Sampler over the agent's model and hook collection.
// The collection is taken by its own type so a registrar that cannot supply the
// interceptor chain cannot be handed in.
//
// NewSampler 在 agent 的模型与钩子集合之上构建 extension.Sampler。集合以其自身类型接收，
// 故无法提供拦截器链的 registrar 无法被传入。
func NewSampler(model model.ChatModel, h hooks.HookRegistry) extension.Sampler {
	return &sampler{model: model, hooks: h}
}

// Name returns the model's identifier.
// Name 返回模型标识。
func (s *sampler) Name() string {
	if s == nil || s.model == nil {
		return ""
	}
	if n, ok := s.model.(model.NamedModel); ok {
		return n.Name()
	}
	return ""
}

// CallModel performs one synchronous completion through the interceptors.
//
// CallModel 经拦截器链执行一次同步补全。
func (s *sampler) CallModel(ctx context.Context, runCtx extension.Run, msgs []*model.Message, opts ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	if s == nil || s.model == nil {
		return nil, nil, ErrNilModel
	}
	// Server-initiated host callbacks (e.g. MCP sampling) invoke the run's
	// sampler from a goroutine whose ctx has no run logger. The run context
	// itself carries it, so re-attach it here before logging or calling the
	// model; otherwise transport logs would vanish exactly on those paths.
	if lp, ok := runCtx.(interface{ Logger() *slog.Logger }); ok {
		ctx = obs.ContextWithLogger(ctx, lp.Logger())
	}
	start := time.Now()
	obs.Log(obs.FromContext(ctx), ctx, slog.LevelInfo, "sampler model call started",
		slog.Any(obs.KeyModel, modelName(s.model)),
		slog.Any(obs.KeyMessageCount, len(msgs)))
	call := &extension.Call{Kind: extension.CallKindModel, Messages: msgs, Opts: opts}
	hooks.StampCall(ctx, runCtx, call)
	terminal := func(ctx context.Context, c *extension.Call) (*extension.CallResult, error) {
		t0 := time.Now()
		resp, usage, err := s.model.Generate(ctx, c.Messages, c.Opts...)
		attrs := []slog.Attr{
			slog.Any(obs.KeyModel, modelName(s.model)),
			slog.Any("call_kind", "sampler"),
			elapsed(t0),
		}
		attrs = append(attrs, messageSummary(resp)...)
		attrs = append(attrs, usageAttrs(usage)...)
		attrs = append(attrs, obs.Err(err)...)
		if err != nil {
			obs.Log(obs.FromContext(ctx), ctx, slog.LevelError, "sampler model call failed", attrs...)
			return nil, err
		}
		obs.Log(obs.FromContext(ctx), ctx, slog.LevelInfo, "sampler model call finished", attrs...)
		return &extension.CallResult{Message: resp, Usage: usage}, nil
	}
	res, err := toolkit.DispatchCall(runCtx, s.hooks.Interceptors(), terminal)(ctx, call)
	if err != nil {
		obs.Log(obs.FromContext(ctx), ctx, slog.LevelError, "sampler dispatch failed", append([]slog.Attr{
			slog.Any(obs.KeyModel, modelName(s.model)), elapsed(start),
		}, obs.Err(err)...)...)
		return nil, nil, err
	}
	if res == nil {
		obs.Log(obs.FromContext(ctx), ctx, slog.LevelWarn, "sampler returned nil result",
			slog.Any(obs.KeyModel, modelName(s.model)), elapsed(start))
		return nil, nil, nil
	}
	return res.Message, res.Usage, nil
}
