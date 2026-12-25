package agent

import (
	"context"
	"errors"
	"github.com/go-gocel/gocel/conversation"
	"github.com/go-gocel/gocel/hitl"
	"github.com/go-gocel/gocel/internal/loop/exec"
	"github.com/go-gocel/gocel/internal/loop/ports"
	react "github.com/go-gocel/gocel/internal/loop/react"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/obs"
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/result"
	"log/slog"
	"time"
)

// ── Turn execution ────────────────────────────────────────────────────────

// RunTurn executes one turn over conv. The per-turn input wins over the
// agent's configuration where it sets a value; the configuration fills what
// the input left unset. One configuration snapshot serves the whole turn, so
// every per-turn object is built from the same configuration even if Apply
// runs concurrently.
//
// RunTurn 在 conv 上执行一轮。逐轮输入设了值的地方优先于 agent 配置；输入未设的
// 由配置填补。一份配置快照服务整轮，即使 Apply 并发执行，每个逐轮对象也由同一份
// 配置构建。
func (a *Agent) RunTurn(ctx context.Context, conv conversation.Conversation, input Input) (*result.Result, error) {
	if conv == nil {
		return nil, errors.New("gocel: Agent.RunTurn: nil conversation")
	}
	a.mu.RLock()
	cfg := a.cfg
	a.mu.RUnlock()
	if input.SystemPrompt == "" {
		input.SystemPrompt = cfg.systemPrompt
	}
	if input.MaxSteps <= 0 {
		input.MaxSteps = cfg.maxSteps
	}
	return a.run(ctx, cfg, conv, input), nil
}

// run drives one turn over conv with the agent's per-turn objects, all built
// from the one configuration snapshot cfg.
//
// run 用 agent 的逐轮对象在 conv 上驱动一轮，全部对象由同一份配置快照 cfg 构建。
func (a *Agent) run(ctx context.Context, cfg agentConfig, conv conversation.Conversation, input Input) *result.Result {
	start := time.Now()
	runCtx := a.newRunContext(cfg)
	ctx = obs.ContextWithLogger(ctx, runCtx.Logger())
	obs.LogRun(runCtx, ctx, slog.LevelInfo, "turn started",
		slog.Any(obs.KeyAgent, a.name),
		slog.Any(obs.KeyMessageCount, len(input.Messages)),
		slog.Any("max_steps", input.MaxSteps),
		slog.Any("stream", input.StreamMode),
		slog.Any("system_prompt_chars", len(input.SystemPrompt)))
	conv.SetSystemPrompt(input.SystemPrompt)
	obs.LogRun(runCtx, ctx, slog.LevelDebug, "conversation system prompt set",
		slog.Any(obs.KeyContentBytes, len(input.SystemPrompt)))

	kernelInput := &react.KernelInput{
		AgentName:    a.name,
		Conversation: conv,
		Input:        input.Messages,
		MaxSteps:     input.MaxSteps,
		StreamMode:   input.StreamMode,
	}
	res := a.kernel.Run(ctx, runCtx, a.newPorts(), kernelInput)
	attrs := []slog.Attr{
		slog.Any(obs.KeyAgent, a.name),
		obs.Duration(start),
	}
	if res != nil {
		attrs = append(attrs,
			slog.Any(obs.KeyReason, res.Reason.String()),
			slog.Any(obs.KeyContentBytes, len(res.Content)),
			slog.Any("trace_messages", len(res.Messages)))
		if res.TokenUsage != nil {
			attrs = append(attrs, slog.Any(obs.KeyTokens, res.TokenUsage.TotalTokens))
		}
		attrs = append(attrs, obs.Err(res.Err)...)
		if res.Err != nil {
			obs.LogRun(runCtx, ctx, slog.LevelError, "turn finished with error", attrs...)
		} else {
			obs.LogRun(runCtx, ctx, slog.LevelInfo, "turn finished", attrs...)
		}
	} else {
		obs.LogRun(runCtx, ctx, slog.LevelError, "turn finished with nil result", attrs...)
	}
	return res
}

// newPorts builds this turn's Ports from the session pieces the agent holds.
func (a *Agent) newPorts() ports.Ports {
	return exec.NewExecutor(a.model, a.registry,
		exec.WithHooks(a.hooks),
		exec.WithAgentName(a.name),
		exec.WithStateManager(a.state),
	)
}

// newRunContext builds this turn's explicit environment from the turn's
// configuration snapshot. The sampler is the agent's one model through the
// interceptor chain, wired unconditionally: a run without it could not answer
// a sampling request.
//
// newRunContext 由本轮的配置快照构建本轮的显式环境。sampler 是 agent 的唯一模型经
// 拦截器链的视图，无条件接入：没有它运行就无法应答 sampling 请求。
func (a *Agent) newRunContext(cfg agentConfig) runctx.RunContext {
	return runctx.NewRunContext(runctx.Params{
		SessionID:  session.SessionID(),
		Invocation: session.SessionID(),
		RunPath:    cfg.name,
		Workspace:  cfg.workspace,
		State:      a.state,
		Channel:    a.channel,
		Logger:     cfg.logger,
	},
		runctx.WithSampler(exec.NewSampler(cfg.model, a.hooks)),
		runctx.WithPolicy(cfg.policy),
		runctx.WithInputResolver(a.inputResolver(cfg.inputResolver)),
	)
}

// inputResolver returns the configured HITL strategy, or the in-process one
// when none was configured. The kernel installs no default; the assembly
// does.
//
// inputResolver 返回配置的 HITL 策略；未配置时返回进程内策略。内核不安装默认值，
// 组装方安装。
func (a *Agent) inputResolver(configured hitl.InputResolver) hitl.InputResolver {
	if configured != nil {
		return configured
	}
	return hitl.InProcessInputResolver()
}
