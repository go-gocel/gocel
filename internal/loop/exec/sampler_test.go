package exec

import (
	"bytes"
	"context"
	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/loop/hooks"
	"github.com/go-gocel/gocel/internal/loop/registry"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/workspace"
	"log/slog"
	"strings"
	"testing"
)

type namelessModel struct{ n int }

func (m *namelessModel) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}
func (m *namelessModel) Generate(context.Context, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	m.n++
	return model.NewAssistantMessage("ok"), nil, nil
}
func (m *namelessModel) Stream(context.Context, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, nil
}

// TestSamplerName pins that the sampler reports the model's name when the
// model knows it (model.NamedModel) and nothing when it does not — never
// an invented name.
//
// TestSamplerName 固定：模型知道自己的名字（model.NamedModel）时 sampler 报告之，
// 不知道时什么都不报——绝不编造名字。
func TestSamplerName(t *testing.T) {
	var s extension.Sampler = NewSampler(&namelessModel{}, hooks.NewHooks(nil))
	if got := s.Name(); got != "" {
		t.Fatalf("Name() on a model without NamedModel = %q, want \"\"", got)
	}
}

// TestWiringTakesTheHookCollectionTyped pins that the executor and the sampler
// take the hook collection by its own type, not as the wider Registrar the
// modules see. A registrar that is not a hooks collection therefore cannot
// reach the interceptor chain at all — the compiler refuses it, which is the
// loud failure the old runtime type assertion used to provide.
//
// TestWiringTakesTheHookCollectionTyped 固定：executor 与 sampler 以钩子集合自身的类型
// 接收它，而非模块看到的更宽的 Registrar。不是钩子集合的 registrar 根本到不了
// 拦截器链——编译器拒绝之，这正是旧的运行时类型断言所提供的显式失败。
func TestWiringTakesTheHookCollectionTyped(t *testing.T) {
	h := hooks.NewHooks(nil)
	reg := registry.NewRegistry(nil)

	rt := NewExecutor(&namelessModel{}, reg, WithHooks(h))
	if rt.hooks != h {
		t.Fatal("WithHooks did not install the collection it was given")
	}
	_ = NewSampler(&namelessModel{}, h)
}

type loggedRun struct {
	logger *slog.Logger
}

func (r *loggedRun) Invocation() string                      { return "" }
func (r *loggedRun) RunPath() string                         { return "" }
func (r *loggedRun) Workspace() workspace.Workspace          { return nil }
func (r *loggedRun) Emit(context.Context, *event.Frame) bool { return false }
func (r *loggedRun) Channel() channel.Channel                { return nil }
func (r *loggedRun) Sampler() extension.Sampler              { return nil }
func (r *loggedRun) Logger() *slog.Logger                    { return r.logger }

func TestSamplerUsesRunLoggerWhenContextCarriesNone(t *testing.T) {
	var buf bytes.Buffer
	run := &loggedRun{logger: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	s := NewSampler(&namelessModel{}, hooks.NewHooks(nil))
	if _, _, err := s.CallModel(context.Background(), run, []*model.Message{model.NewUserMessage("hi")}); err != nil {
		t.Fatalf("CallModel: %v", err)
	}
	if !strings.Contains(buf.String(), "sampler model call finished") {
		t.Fatalf("sampler did not use the run logger when ctx carried none: %q", buf.String())
	}
}
