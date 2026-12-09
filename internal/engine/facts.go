package engine

import (
	"encoding/json"
	"strings"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// factsHeader opens the runtime-facts block the model sees. It names the
// block so the model can tell environment facts from instructions, and so a
// renderer replacing the block (one per run, superseding the previous one)
// has a stable anchor to replace by.
//
// factsHeader 开启模型可见的运行时事实块。它为该块命名，使模型能把环境事实与指令
// 区分开，也使替换该块的渲染器（每次运行一份，取代前一份）有稳定的替换锚点。
const factsHeader = "# Runtime facts\n"

// renderFacts renders the run's RuntimeFacts as the system block the model
// reads. Only fields with a value are emitted — an unset fact is unknown, not
// false or zero, and asserting it would mislead the model. Empty facts
// render to "", so a run without facts carries no block at all.
//
// renderFacts 把本次运行的 RuntimeFacts 渲染为模型读取的 system 块。只输出有值
// 的字段——未设置的事实是未知，而非 false 或 0，断言它会误导模型。空事实渲染为
// 空串，故无事实的运行不携带任何块。
func renderFacts(runCtx contract.RunContext) string {
	f := runCtx.Facts()
	m := map[string]any{}
	put := func(key string, v any) {
		switch t := v.(type) {
		case string:
			if t != "" {
				m[key] = t
			}
		case int:
			if t != 0 {
				m[key] = t
			}
		case int64:
			if t != 0 {
				m[key] = t
			}
		}
	}
	put("cwd", f.CWD)
	put("workspace_root", f.WorkspaceRoot)
	put("model", f.Model)
	put("session_id", f.SessionID)
	put("token_budget", f.TokenBudget)
	put("tokens_used", f.TokensUsed)
	put("goal", f.GoalSummary)
	put("active_jobs", f.ActiveJobs)
	put("session_log_seq", f.SessionLogSeq)
	// What is permitted comes from the policy that enforces it, never from
	// a facts field the host could set independently.
	//
	// 允许什么来自执行它的策略，绝不来自宿主可独立设置的事实字段。
	if ex, ok := runCtx.Policy().(contract.Explainer); ok {
		put("permission", ex.Explain())
	}
	for k, v := range f.Extra {
		m[k] = v
	}
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		// Extra holds arbitrary values; an unencodable one must not take
		// the run down — drop the block rather than the run.
		// Extra 持有任意值；不可编码的值不得拖垮运行——宁可丢块，不丢运行。
		return ""
	}
	return factsHeader + string(b)
}

// withFacts places the rendered facts block right after the leading system
// charter, or at the head when there is no charter. The block is per-call
// context built from the run's current facts: it is never appended to the
// durable conversation, so each step renders exactly one block and a change
// the run itself made (an extension it installed, tokens it spent) is what
// the next step sees.
//
// withFacts 把渲染后的事实块紧跟在首个 system 章程之后；无章程时置于首位。该块
// 是按本次运行当前事实构建的逐次上下文：绝不追加到持久会话，故每步恰渲染一份，
// 运行自身造成的变化（它装的扩展、花掉的 token）正是下一步所见。
func withFacts(msgs []*protocol.Message, runCtx contract.RunContext) []*protocol.Message {
	if runCtx == nil {
		return msgs
	}
	block := renderFacts(runCtx)
	if block == "" {
		return msgs
	}
	factsMsg := protocol.NewSystemMessage(block)
	out := make([]*protocol.Message, 0, len(msgs)+1)
	if len(msgs) > 0 && msgs[0].Role == protocol.RoleSystem && !strings.HasPrefix(msgs[0].Content, factsHeader) {
		out = append(out, msgs[0], factsMsg)
		out = append(out, msgs[1:]...)
		return out
	}
	out = append(out, factsMsg)
	return append(out, msgs...)
}
