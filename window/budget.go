package window

import (
	"github.com/go-gocel/gocel/model"
)

func (w *Window) stillOverBudget(cut int) bool {
	if w.budget.TokenBudget <= 0 {
		return false
	}
	effBudget := w.effectiveBudget()
	if effBudget <= 0 {
		// Fixed overhead alone exceeds the total budget — not even one round
		// can fit, so the context is always over.
		//
		// 固定开销单就已超过总预算——连一轮都放不下，故上下文永远超限。
		return true
	}
	starts := w.roundStarts()
	if len(starts) == 0 {
		return false
	}
	newest := starts[len(starts)-1]
	if cut > newest {
		// The budget was met before reaching the floor.
		//
		// 在到达下限之前预算已满足。
		return false
	}
	// Character estimate is always available; the provider measurement (when
	// present) was already consumed by cut() and roundStartFitting(). Here the
	// question is whether the newest round alone — counted by its characters —
	// fills the available budget, and characters answer that without a
	// provider round-trip.
	//
	// 字符估算始终可用；提供方测量（存在时）已被 cut() 与 roundStartFitting()
	// 消费。此处的问题是单独最新一轮——按其字符计数——是否填满可用预算，而字符
	// 无需提供方往返即可回答。
	return !w.fitsBudget(w.charCount(newest, len(w.all)), 0, effBudget)
}

// cut returns the index of the first message the model should see.
//
// A configured token budget governs when a measurement exists: the provider
// reports how many input tokens the last call actually consumed, which is the
// only non-guessed size of the context. Without a measurement there is nothing
// honest to act on, so the whole transcript stays visible until one arrives —
// eliding on a guess would drop history for no reason.
//
// cut 返回模型应看到的首条消息下标。
//
// 存在实测值时以配置的 token 预算为准：提供方报告上次调用实际消耗多少输入 token，
// 这是上下文唯一非猜测的规模。没有实测值时没有可诚实依据的东西，故整段轨迹保持可见
// 直至测量到来——凭猜测省略等于无故丢弃历史。
//
// roundStart 返回保留最新 n 轮时保留的首条消息下标。它绝不把一轮切成两半，也
// 绝不把工具调用与其结果分开。
func (w *Window) roundStart(n int) int {
	if n <= 0 {
		return len(w.all)
	}
	starts := w.roundStarts()
	if len(starts) <= n {
		return 0
	}
	return starts[len(starts)-n]
}

// cut applies whichever policy is configured.
//
// When a token budget is set the effective ceiling is the configured budget
// minus the fixed overhead (tool schemas, memory block), because those costs
// are borne by every model call regardless of what the transcript holds.
//
// Without a provider measurement the policy falls back to character estimation
// to avoid indefinite inaction: a call rejected for exceeding the context never
// produces usage, so the policy would otherwise wait forever for a measurement
// that can never arrive.
//
// cut 应用已配置的策略。
//
// 有 token 预算时，有效的上限是配置的预算减去固定开销（工具 schema、记忆块），
// 因为那部分开销每次模型调用都承担，无论轨迹里有什么。
//
// 没有提供方实测值时，策略回落为字符估算，以避免无限不动作：因超出上下文而被拒
// 的调用永不会产生 usage，故策略会永远等一个永不能到达的测量值。
func (w *Window) cut() int {
	if w.budget.TokenBudget <= 0 {
		return w.roundStart(w.budget.RoundBudget)
	}
	effBudget := w.effectiveBudget()
	if effBudget <= 0 {
		// Fixed overhead alone exceeds the total budget. There is nothing
		// to cut — the transcript is not the problem — but the policy
		// still must return a valid index so the turn sees its prompt.
		//
		// 固定开销单就已超过总预算。没什么可裁的——问题不在轨迹——但策略
		// 仍须返回有效下标使该轮看到自己的提示。
		return w.kept
	}
	measured := w.lastPromptTokens()
	if measured <= 0 {
		// No measurement: estimate from characters. Only trigger elision
		// when the estimate is clearly over budget; a borderline call is
		// left alone to avoid dropping history on a guess. A 25% margin is
		// enough to distinguish a 6k prompt in a 4k window from a 4.2k
		// prompt that might squeak through.
		//
		// 无实测值：从字符估算。仅在估算值明显超预算时触发省略；临界情
		// 况不动，避免凭猜测丢弃历史。25% 的余量足以区分 4k 窗口中的 6k
		// 提示和可能勉强通过的 4.2k 提示。
		est := tokensAtMost(w.charCount(w.kept, len(w.all)))
		if est <= effBudget*5/4 {
			return w.kept
		}
		return w.roundStartFitting(effBudget)
	}
	if measured <= w.budget.TokenBudget {
		return w.kept
	}
	return w.roundStartFitting(effBudget)
}

// lastPromptTokens returns the newest provider measurement of the context's
// size, or 0 when none has been reported.
//
// It scans backwards because the newest report describes the current context;
// older ones describe contexts that have since grown.
//
// lastPromptTokens 返回最新的提供方对上下文规模的测量，未上报则为 0。
//
// 它自后向前扫描，因为最新的报告描述当前上下文；更早的报告描述的是此后已增长的
// 上下文。
func (w *Window) lastPromptTokens() int {
	for i := len(w.all) - 1; i >= 0; i-- {
		if n := promptTokens(w.all[i]); n > 0 {
			return n
		}
	}
	return 0
}

// promptTokens reads the provider's input-token count off a message, or 0 when
// that message carries no report.
//
// It prefers the persisted Usage field, which is set both on messages just
// generated and on messages read back from storage. Meta is only the fallback
// for a message built before this field existed, because Meta is json:"-" and
// is empty on anything that came from disk.
//
// promptTokens 从消息上读出提供方的输入 token 数，消息未携带报告时为 0。
//
// 它优先读持久化的 Usage 字段，该字段在刚生成的消息与从存储读回的消息上都有值。Meta
// 仅作本字段存在之前所构建消息的后备，因为 Meta 是 json:"-"，凡来自磁盘的消息上都为空。
func promptTokens(m *model.Message) int {
	if m == nil {
		return 0
	}
	if m.Usage != nil {
		// The context is the whole prompt, cached part included: providers bill
		// and size the context against the full prompt, not just the uncached
		// remainder.
		//
		// 上下文是整个提示，含缓存部分：提供方以完整提示计量与计费上下文，而非
		// 仅未缓存的余量。
		if total := m.Usage.PromptTotal(); total > 0 {
			return total
		}
	}
	if m.Meta == nil {
		return 0
	}
	u, ok := m.Meta[model.MetaUsage].(*model.TokenUsage)
	if !ok || u == nil {
		return 0
	}
	// The Meta path must speak the same number as the Usage path above: the
	// whole prompt, cached part included. A usage carried only in Meta still
	// reports cache read/write, and the context the model sees is the full
	// prompt, not the uncached remainder.
	//
	// Meta 路径必须说出与上面 Usage 路径相同的数字：完整提示、含缓存部分。只由
	// Meta 携带的用量同样上报缓存读写，而模型看到的上下文是完整提示，不是未缓存的
	// 余量。
	return u.PromptTotal()
}

// roundStartFitting returns the index of the first message kept once enough
// oldest rounds are dropped to bring the measured context under budget.
//
// The absolute count is known — the provider measured the whole context — but
// its distribution across rounds is not, because nothing reports per-message
// counts. What is left is to convert characters into tokens.
//
// An earlier version multiplied the measured total by the character share the
// kept rounds represent, which is wrong in BOTH directions and was: it charged
// the elision note's tokens to the kept rounds, so when only a round or two
// remained the inflating note kept the share above the budget forever and the
// policy refused to act at all. It also assumed the character-to-token ratio
// was uniform, which under-charges CJK and code by several times.
//
// So estimate the size of what is kept rather than a share of what was
// measured: divide the kept characters by the smallest plausible
// characters-per-token. That errs towards over-estimating, which costs an extra
// elided round at worst, where under-estimating overflows the window.
//
// A kept set that does not fit leaves the oldest round dropped and continues, so
// a single enormous round is reached eventually; the floor is the newest round,
// which is never elided because the turn has to see its own prompt.
//
// roundStartFitting 返回在丢弃足够多的最旧轮使实测上下文回到预算内后，保留的首条
// 消息下标。
//
// 绝对量已知——提供方测量了整段上下文——但它在各轮间的分布未知，因为没有东西报告
// 逐消息计数。剩下要做的就是把字符折算成 token。
//
// 早先的版本把实测总量乘以保留轮所占的字符比例，而这在**两个方向上都错**，且确实
// 错着：它把省略说明的 token 算进保留轮，故只剩一两轮时那句膨胀的说明让占比永远
// 高于预算，策略结果完全拒绝动作。它还假设字符与 token 之比是均一的，这会让中日韩
// 文本与代码少算好几倍。
//
// 故改为估算「保留部分有多大」，而不是「实测量的占比」：把保留的字符数除以最可能
// 小的每 token 字符数。这偏于高估，代价至多多省略一轮；低估则会溢出窗口。
//
// 保留集若放不下就继续丢掉最旧的一轮，故单独一个巨大的轮终将被轮到；下限是最新一
// 轮，它永不被省略，因为该轮必须看到自己的提示。
func (w *Window) roundStartFitting(budget int) int {
	starts := w.roundStarts()
	if len(starts) == 0 {
		return w.kept
	}
	// The newest round is the floor. It is never elided — eliding it would leave
	// an empty context and the turn would stop seeing its own prompt — so when
	// even that one does not fit, the oldest rounds still go and the note says
	// the context is still over. Returning w.kept instead would decline to act
	// at all, which is the failure this function exists to avoid.
	//
	// 最新一轮是下限。它永不被省略——省略它只会留下空上下文，该轮便看不到自己的
	// 提示——故连它都放不下时，仍要丢掉最旧的各轮，并由说明承认上下文依然超限。
	// 若改为返回 w.kept 就变成完全不动作，而那正是本函数要避免的失败。
	newest := starts[len(starts)-1]
	keepFrom := len(w.all)
	keptChars := 0
	for i := len(starts) - 1; i >= 0; i-- {
		start := starts[i]
		if start < w.kept {
			break
		}
		keptChars += w.charCount(start, keepFrom)
		if w.fitsBudget(keptChars, i, budget) {
			return start
		}
		keepFrom = start
		if i == 0 {
			break
		}
	}
	if newest < w.kept {
		return w.kept
	}
	return newest
}

// fitsBudget reports whether the characters kept so far plausibly fit in
// budget, once the elision note's own cost and every round still dropped are
// accounted for.
//
// keptChars is what is being sent; the note is emitted only if something is
// dropped, which is the case while i > 0; the rounds before i are elided and
// cost nothing but the note already counted.
//
// fitsBudget 报告在计入省略说明自身开销以及仍被丢掉的各轮之后，目前已保留的字符
// 是否可能放得进 budget。
//
// keptChars 是即将发送的内容；只有当有东西被丢掉时才会发出说明，而这正是 i > 0 的
// 情形；i 之前的各轮被省略，除已计入的说明外不再有开销。
func (w *Window) fitsBudget(keptChars int, i int, budget int) bool {
	tokens := tokensAtMost(keptChars)
	if i > 0 {
		tokens += usageNoteTokens
	}
	return tokens <= budget
}

// tokensAtMost returns the largest token count text of n characters can
// plausibly be: n divided by the smallest characters-per-token seen in practice.
//
// tokensAtMost 返回 n 字符文本最多可能是多少 token：n 除以实践中见到的最小每
// token 字符数。
func tokensAtMost(n int) int {
	if n <= 0 {
		return 0
	}
	return n / minCharsPerToken
}

// charCount sums the characters in [from, to), the proxy from which a token
// count is estimated. Characters are the only per-round size available: the
// provider reports one total for the whole context and nothing per message.
//
// charCount 累加 [from, to) 的字符数，它是估算 token 数的代理量。字符是唯一可得
// 的逐轮规模：提供方只报整段上下文的一个总量，不报逐消息计数。
func (w *Window) charCount(from, to int) int {
	n := 0
	for i := from; i < to && i < len(w.all); i++ {
		n += messageChars(w.all[i])
	}
	return n
}

// messageChars returns a message's text length, covering the parts a provider
// bills for: content, reasoning and tool-call payloads.
//
// messageChars 返回消息文本长度，覆盖提供方计费的部分：内容、推理与工具调用载荷。
func messageChars(m *model.Message) int {
	if m == nil {
		return 0
	}
	n := len(m.Content) + len(m.ReasoningContent) + len(m.ToolCallID) + len(m.ToolName)
	for _, c := range m.ToolCalls {
		n += len(c.ID) + len(c.Function.Name) + len(c.Function.Arguments)
	}
	for _, p := range m.ContentParts {
		n += len(p.Text)
	}
	return n
}

// roundStarts returns the index of every user message that begins a round.
//
// roundStarts 返回每条开启一轮的用户消息的下标。
func (w *Window) roundStarts() []int {
	var out []int
	for i, m := range w.all {
		if m.Role == model.RoleUser {
			out = append(out, i)
		}
	}
	return out
}

// countRounds counts the rounds beginning in [from, to).
//
// countRounds 统计 [from, to) 内开始的轮数。
func (w *Window) countRounds(from, to int) int {
	n := 0
	for i := from; i < to && i < len(w.all); i++ {
		if w.all[i].Role == model.RoleUser {
			n++
		}
	}
	return n
}

// Context returns the bounded message list for the model. When earlier rounds
// were elided a leading note says so, because a conversation that silently
// begins mid-way invites the model to assume nothing came before it.
//
// The result is a copy: the caller (or an interceptor rewriting a model call)
// must not be able to mutate the transcript through the slice it was handed.
//
// Context 返回发给模型的有界消息列表。若有较早的轮被省略，头部会有一句说明，
// 因为静默从中途开始的对话会让模型以为此前空无一物。
//
// 结果是一份副本：调用方（或改写模型调用的拦截器）不得通过所得切片变更轨迹。

func (w *Window) Elision() (elidedRounds int, overBudget bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.elided, w.overBudget
}

// Occupancy reports how full the model context is: the provider's measured size
// of the last sent prompt, and the input-token ceiling it is measured against.
//
// The ceiling is the budget, not the model's documented window. The budget is
// what actually governs what fits, so a share of the window would describe a
// limit nothing enforces. Either value is 0 when it does not apply: no provider
// has reported yet, or the window policy falls back to counting rounds. A zero
// ceiling therefore means "no token limit", not "a limit of zero tokens".
//
// Occupancy 报告模型上下文的占用程度：提供方对最后一次发送提示的实测规模，以及用来
// 衡量它的输入 token 上限。
//
// 上限是预算，不是模型声明的窗口。真正决定能否放下的是预算，故以窗口为分母会描述一个
// 无人执行的限制。两个值在不适用时均为 0：提供方尚未上报，或窗口策略回落为计轮数。
// 故上限为零意味着「没有 token 限制」，而非「限制为 0 token」。
func (w *Window) Occupancy() (tokens, budget int) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.lastPromptTokens(), w.budget.TokenBudget
}

// Transcript returns every message ever committed, in order. It is the
// authority for persistence, replay and fork; the context window never alters
// it.
//
// Transcript 返回所有已提交消息，按序。它是持久化、回放与分叉的权威；上下文
// 窗口绝不改变它。
