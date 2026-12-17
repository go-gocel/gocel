package react

import (
	"encoding/json"
	"github.com/go-gocel/gocel/internal/admission"
	"github.com/go-gocel/gocel/internal/loop/runctx"
	"github.com/go-gocel/gocel/internal/model"
	"strings"
)

// environmentHeader opens the environment block the model reads. It names the
// block so the model can tell its situation from instructions, and gives the
// renderer a stable anchor to build under.
//
// environmentHeader 开启模型读取的环境块。它为该块命名，使模型能把处境与指令区分开，
// 并给渲染器一个稳定的构建锚点。
const environmentHeader = "# Environment\n"

// renderEnvironment builds the environment block for one model call from the
// three things the model reasons from and nothing else:
//
//   - what the run may do, read from the policy that enforces it, so what the
//     model believes about permission is what Admit decides;
//   - how much is left: tokens spent this run, and the step budget when one
//     is set;
//   - what the host knows about the surroundings, through
//     runctx.RunContext.Environment — the part the framework cannot derive.
//
// Every value is read fresh per call and the block is per-call context, never
// stored in the conversation: the model carries exactly one picture, and a
// change the run itself made is what the next call sees. Values the sources do
// not supply are omitted: an unset fact is unknown, not zero.
//
// renderEnvironment 为一次模型调用构建环境块，只取模型据以推理的三项内容：
//   - 本次运行能做什么——读自执行它的策略，故模型所信的权限就是 Admit 的裁决；
//   - 还剩多少——本次运行已花的 token，以及设定了的步数预算；
//   - 宿主对环境的所知，经 runctx.RunContext.Environment——框架无法推导的那部分。
//
// 每个值每次调用重新读取，该块是逐次上下文，绝不存入会话：模型恰携带一份画面，
// 运行自身造成的变化正是下一次调用所见。来源未提供的值被省略：未设置的事实是
// 未知，而非零。
func renderEnvironment(runCtx runctx.RunContext, usage *model.TokenUsage, step, maxSteps int) string {
	// The host's environment goes in first and the framework's own values are
	// written over it: a host key named "permission" or "tokens_used" is
	// replaced by what is actually enforced, never the other way round.
	//
	// 宿主的环境先放入，框架自身的值随后覆盖：名为 "permission" 或 "tokens_used" 的
	// 宿主键会被实际执行的值替换，绝不能反过来。
	m := map[string]any{}
	if runCtx != nil {
		for k, v := range runCtx.Environment() {
			m[k] = v
		}
		if ex, ok := runCtx.Policy().(admission.Explainer); ok {
			if s := ex.Explain(); s != "" {
				m["permission"] = s
			}
		}
		if ws := runCtx.Workspace(); ws != nil {
			if r := ws.Root(); r != "" {
				m["workspace_root"] = r
			}
		}
	}
	if usage != nil && usage.TotalTokens > 0 {
		m["tokens_used"] = usage.TotalTokens
	}
	if maxSteps > 0 {
		m["step"] = step + 1 // the loop's index is zero-based; a person counts from one
		m["max_steps"] = maxSteps
	}
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		// Environment holds arbitrary host values; an unencodable one must
		// not take the run down — drop the block rather than the run.
		// Environment 持有宿主的任意值；不可编码的值不得拖垮运行——宁可丢块，不丢运行。
		return ""
	}
	return environmentHeader + string(b)
}

// withEnvironment places the rendered block right after the leading system
// charter, or at the head when there is no charter. It is per-call context:
// never appended to the durable conversation.
//
// withEnvironment 把渲染后的块紧跟在首个 system 章程之后；无章程时置于首位。它是
// 逐次上下文：绝不追加到持久会话。
func withEnvironment(msgs []*model.Message, block string) []*model.Message {
	if block == "" {
		return msgs
	}
	envMsg := model.NewSystemMessage(block)
	out := make([]*model.Message, 0, len(msgs)+1)
	if len(msgs) > 0 && msgs[0].Role == model.RoleSystem && !strings.HasPrefix(msgs[0].Content, environmentHeader) {
		out = append(out, msgs[0], envMsg)
		return append(out, msgs[1:]...)
	}
	out = append(out, envMsg)
	return append(out, msgs...)
}
