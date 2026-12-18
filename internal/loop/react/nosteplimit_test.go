package react

import (
	"context"
	"errors"
	loopports "github.com/go-gocel/gocel/internal/loop/ports"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/loop/state"
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/internal/toolexec"
	"github.com/go-gocel/gocel/model"
	"github.com/go-gocel/gocel/tools"
	"testing"
)

// endlessPorts models a task that keeps calling tools: every model call asks
// for one more tool, and every tool succeeds. Nothing about this run is a
// mistake, it simply takes many steps. Only the step counter decides when it
// stops, so a built-in ceiling becomes visible as an early stop.
//
// endlessPorts 模拟一个持续调用工具的任：每次模型调用都再要一次工具，每次工具都
// 成功。这次运行没有任何错误，只是步数很多。只有步数上限决定它何时停止，故内置上限
// 会表现为提前停止。
type endlessPorts struct {
	steps int
	// stopAt ends the run from the outside once this many model calls have
	// happened, so an unbounded loop cannot hang the test. Zero means never,
	// which is only safe for a run the engine itself must stop.
	//
	// stopAt 在发生这么多次模型调用后从外部结束运行，使无上限的循环不会挂住测试。
	// 零表示从不，仅对必须由引擎自己停住的运行才是安全的。
	stopAt int
}

func (p *endlessPorts) CallModel(context.Context, runctx.RunContext, []*model.Message, ...model.GenOption) (*model.Message, *model.TokenUsage, error) {
	if p.stopAt > 0 && p.steps >= p.stopAt {
		return nil, nil, toolexec.StopRun("test: enough steps")
	}
	p.steps++
	return &model.Message{
		Role:      model.RoleAssistant,
		ToolCalls: []model.Call{{ID: "call-1", Type: "function", Function: model.ToolCallFunction{Name: "work", Arguments: "{}"}}},
	}, nil, nil
}

func (p *endlessPorts) CallModelStream(context.Context, runctx.RunContext, []*model.Message, ...model.GenOption) (model.StreamReader, error) {
	return nil, errors.New("stream not used")
}

func (p *endlessPorts) ExecTools(context.Context, runctx.RunContext, []*model.Call) ([]*model.Message, error) {
	return []*model.Message{model.NewToolMessage("done", "call-1", "work")}, nil
}

func (p *endlessPorts) CountTokens(context.Context, []*model.Message, ...model.GenOption) (int, error) {
	return 0, nil
}

func (p *endlessPorts) ListTools(context.Context) []tools.Callable { return nil }

func (p *endlessPorts) State() state.StateManager { return nil }

func (p *endlessPorts) RunStep(ctx context.Context, _ runctx.RunContext, info *loopports.StepInfo, body func(context.Context, *loopports.StepInfo) (context.Context, *loopports.StepInfo, error)) (context.Context, *loopports.StepInfo, error) {
	return body(ctx, info)
}

// TestReact_UnsetBudgetHasNoStepCeiling proves a run with no step budget is not
// cut short by a built-in step count.
//
// The step count is a resource knob the operator sets, not a correctness bound
// the engine imposes. A default ceiling silently truncates long, healthy tasks:
// the work is going fine, the loop simply stops and reports TerminateMaxSteps,
// which reads like the task ended on its own. Removing the default makes the
// engine follow the operator's budget alone — no ceiling unless one is asked
// for.
//
// The run stops here because the ports raise an orderly stop after 45 model
// calls, which is one and a half times the old default of 30. A surviving
// ceiling would stop it at 30 and fail the count.
//
// TestReact_UnsetBudgetHasNoStepCeiling 证明未设步数预算的运行不会被内置步数截断。
//
// 步数是操作者设定的资源旋钮，而非引擎强加的约束。默认上限会静默截断健康的长任务：
// 工作一切正常，循环却停下并报告 TerminateMaxSteps，读起来像任务自己结束了。去掉
// 默认值使引擎只服从操作者的预算——没人要求就没有上限。
//
// 本次运行在 45 次模型调用后由端口抛出有序停止而停下，是旧默认值 30 的一点五倍。
// 残留的上限会在 30 处停住并使计数失败。
func TestReact_UnsetBudgetHasNoStepCeiling(t *testing.T) {
	const want = 45

	ports := &endlessPorts{stopAt: want}
	eng := NewReact()

	res := eng.Run(context.Background(), nil, ports, &KernelInput{
		AgentName:    "t",
		Conversation: newMemConversation(),
		Input:        []*model.Message{model.NewUserMessage("go")},
	})

	if ports.steps != want {
		t.Fatalf("model was called %d times, want %d: an unset budget must not cap the run (got %v)", ports.steps, want, res.Reason)
	}
	if res.Reason != session.TerminateAborted {
		t.Fatalf("Reason = %v, want TerminateAborted from the test's own stop", res.Reason)
	}
}

// TestReact_ExplicitBudgetStillBounds proves removing the default did not
// remove the bound: an operator who sets a budget still gets exactly that
// budget, reported as TerminateMaxSteps.
//
// TestReact_ExplicitBudgetStillBounds 证明去掉默认值并未去掉约束：设了预算的
// 操作者仍得到恰好该预算，并以 TerminateMaxSteps 报告。
func TestReact_ExplicitBudgetStillBounds(t *testing.T) {
	const budget = 5

	ports := &endlessPorts{}
	eng := NewReact()

	res := eng.Run(context.Background(), nil, ports, &KernelInput{
		AgentName:    "t",
		MaxSteps:     budget,
		Conversation: newMemConversation(),
		Input:        []*model.Message{model.NewUserMessage("go")},
	})

	if ports.steps != budget {
		t.Fatalf("model was called %d times, want exactly the %d-step budget", ports.steps, budget)
	}
	if res.Reason != session.TerminateMaxSteps {
		t.Fatalf("Reason = %v, want TerminateMaxSteps", res.Reason)
	}
}

// TestReact_ZeroBudgetMeansNoCeiling pins what a zero budget means once the
// built-in default is gone: no ceiling, not a budget of zero.
//
// A zero read as "no steps" would stop every run before its first model call,
// so the field cannot be a plain count. It means "not set", and unset now means
// unlimited.
//
// TestReact_ZeroBudgetMeansNoCeiling 钉住内置默认值消失后零预算的含义：没有上限，
// 而非预算为零。
//
// 若零被读作「零步」，每次运行都会在第一次模型调用前停住，故该字段不能是纯计数。
// 它表示「未设定」，而未设定现在即无上限。
func TestReact_ZeroBudgetMeansNoCeiling(t *testing.T) {
	const want = 40

	ports := &endlessPorts{stopAt: want}
	eng := NewReact()

	eng.Run(context.Background(), nil, ports, &KernelInput{
		AgentName:    "t",
		MaxSteps:     0,
		Conversation: newMemConversation(),
		Input:        []*model.Message{model.NewUserMessage("go")},
	})

	if ports.steps != want {
		t.Fatalf("model was called %d times, want %d: a zero budget must not cap the run", ports.steps, want)
	}
}
