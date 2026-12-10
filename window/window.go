package window

import (
	"context"
	"fmt"
	"sync"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
	
)

// Window is the context-window policy. It is the single owner of the live
// conversation state, appended by the loop and read as the bounded model
// context.
//
// Window 是上下文窗口策略。它是活会话状态的唯一所有者，由循环追加、作为有界
// 模型上下文读取。
type Window struct {
	mu sync.RWMutex
	// systemPrompt is the charter that prefixes every model context. It is NOT
	// part of the transcript — it is framing, re-declared each turn via
	// SetSystemPrompt, so the transcript stays a clean record of what happened.
	//
	// systemPrompt 是前缀于每个模型上下文的宪章。它不属于轨迹——它是框架，每轮经
	// SetSystemPrompt 重新声明，故轨迹保持干净的「发生了什么」记录。
	systemPrompt string
	// all is the transcript: append-only, never truncated. kept is the index
	// of the first message still sent to the model, so compaction is a single
	// integer move rather than a copy.
	//
	// all 是轨迹：只追加，永不截断。kept 是仍发给模型的第一条消息下标，故压缩是
	// 一次整数移动而非拷贝。
	all  []*protocol.Message
	kept int
	// elided records how many rounds have been dropped, so the note placed at
	// the head of the context can say so honestly and stay stable across
	// repeated compactions.
	//
	// elided 记录已丢弃多少轮，使置于上下文头部的说明能诚实陈述，并在反复压缩时
	// 保持稳定。
	elided int
	// overBudget records that the last Compact reached the newest round — the
	// floor — and the context still did not fit there. It is separate from
	// elided because the two answer different questions: elided counts what was
	// dropped, overBudget reports that dropping was not enough.
	//
	// overBudget 记录上一次 Compact 已到达最新一轮——下限——而上下文在那里仍然放不
	// 下。它与 elided 分开，因为两者回答不同问题：elided 数被丢掉了什么，
	// overBudget 报告丢掉并不够。
	overBudget bool
	// checkpoint is the summary standing in for the rounds before kept. It is
	// what makes dropping lossless rather than merely bounded: the model is
	// handed a structured account of what it no longer sees whole.
	//
	// checkpoint 是代表 kept 之前那些轮次的摘要。它正使丢弃无损，而不只是有界：模型
	// 会拿到一份关于它不再完整看到的内容的结构化记述。
	checkpoint *protocol.Compaction

	budget Settings
}

var _ contract.Conversation = (*Window)(nil)

// Settings configures the policy. The zero value would keep nothing, so callers
// use NewWindow, which applies the documented defaults.
//
// Settings 配置策略。零值将什么都不保留，故调用方使用 NewWindow，它应用文档化的
// 默认值。
type Settings struct {
	// RoundBudget is how many recent user rounds stay in the model context,
	// counting back from the newest. A round starts at a user message and
	// includes the assistant and tool messages it caused.
	//
	// RoundBudget 是模型上下文中保留的最近用户轮数，从最新往前数。一轮始于一条
	// 用户消息，并包含它引发的 assistant 与 tool 消息。
	RoundBudget int
	// TokenBudget is the input-token ceiling for the model context, measured by
	// the provider rather than estimated. When set it governs and RoundBudget is
	// ignored, because a measurement beats a count of rounds.
	//
	// TokenBudget 是模型上下文的输入 token 上限，由提供方实测而非估算。设置后以它
	// 为准并忽略 RoundBudget，因为实测胜过轮数。
	TokenBudget int
	// FixedOverhead is the estimated token cost of everything the caller attaches
	// to every model call but this window never sees: tool schemas, the injected
	// memory block. The effective budget is TokenBudget minus this overhead, so a
	// compaction never counts on space that the interceptor chain will consume.
	//
	// FixedOverhead 是调用方每次模型调用都附加但本窗口永不可见的部分的预估 token
	// 开销：工具 schema、注入的记忆块。有效预算为 TokenBudget 减去此开销，故压缩
	// 永不会指望拦截器链将要消耗的空间。
	FixedOverhead int
	// Summarize produces the checkpoint that replaces the rounds a compaction
	// drops. It is injected because generating one calls a model, and this
	// package owns the policy, not a transport.
	//
	// A nil Summarize keeps the older behaviour: dropped rounds are withheld and
	// a note says how many. That is strictly less useful, so callers that can
	// summarize should.
	//
	// Summarize 生成替代压缩所丢弃轮次的检查点。它以注入方式提供，因为生成摘要要调用
	// 模型，而本包拥有策略而非传输。
	//
	// Summarize 为 nil 时保持旧行为：被丢弃的轮次被扣下，并留一条说明说有多少。那
	// 用处明显更小，故能摘要的调用方应当提供它。
	Summarize protocol.Summarizer
}

// Defaults for Settings.
//
// Settings 的默认值。
const (
	// DefaultRoundBudget keeps a generous recent window: enough for the current
	// task to remain coherent, while still bounding growth. It applies only when
	// no token budget is configured.
	//
	// DefaultRoundBudget 保留宽裕的最近窗口：足够当前任务保持连贯，同时仍限定增长。
	// 它仅在未配置 token 预算时生效。
	DefaultRoundBudget = 20

	// minCharsPerToken is the divisor used to turn characters into a token
	// count. One is the smallest ratio text realistically reaches: CJK, JSON and
	// dense code run close to a token per character, while English prose runs to
	// about four. Dividing by the smallest yields the most tokens a text can
	// plausibly be, which is the safe side — an over-estimate elides a round too
	// eagerly, an under-estimate overflows the window the policy exists to bound.
	//
	// minCharsPerToken 是把字符折成 token 时所用的除数。一是文本现实中能达到的最小
	// 比值：中日韩文本、JSON 与密集代码接近一字符一 token，而英文散文约四字符一
	// token。除以最小值得到一段文本最多可能是多少 token，这正是安全的一侧——高估
	// 不过多省略一轮，低估则会溢出本策略要约束的窗口。
	minCharsPerToken = 1

	// usageNoteTokens is the elision note's own cost, counted against the budget
	// because it is really sent. It must stay small: reserving a fixed lump for
	// it would make any budget below that lump unreachable, so every context
	// would look over-budget and the policy would elide for no reason.
	//
	// usageNoteTokens 是省略说明自身的开销，计入预算，因为它确实被发送。它必须保持
	// 小：为它预留一个固定大数会让低于该数的任何预算都无法达成，于是每个上下文都
	// 显得超预算，策略便会无故省略。
	usageNoteTokens = 40

	// DefaultReserveTokens is the headroom kept free below the model's window for
	// the reply itself. A ceiling equal to the window would leave the answer
	// nowhere to go: output consumes the same budget as input.
	//
	// DefaultReserveTokens 是为回复本身在模型窗口之下留出的余量。与窗口等高的上限
	// 会让回答无处安放：输出与输入消耗的是同一份预算。
	DefaultReserveTokens = 16384

	// piDefaultWindow is the context window pi assumes for a model that
	// declares none: the model-config schema default, also used as the
	// fallback in provider-composer and branch summarization. It is a window,
	// not a budget, so the reserve must still come out of it.
	//
	// piDefaultWindow 是 pi 为未声明窗口的模型所假设的上下文窗口：model-config
	// 的 schema 默认值，也被 provider-composer 与分支摘要用作兜底。它是窗口而非
	// 预算，故预留量仍须从中扣除。
	piDefaultWindow = 128000

	// DefaultTokenBudget is the input-token ceiling applied when the model
	// declares no window at all. It is a last resort, not a policy: a model
	// that states its window yields a derived budget instead.
	//
	// Deriving it from piDefaultWindow instead of naming a number keeps the
	// relationship the reserve already establishes, and matching pi matters more
	// than the exact figure: a smaller fallback does not make paw safer, it
	// makes paw forget sooner, eliding and summarizing a conversation pi would
	// still be holding in full.
	//
	// DefaultTokenBudget 是模型完全未声明窗口时采用的输入 token 上限。它是最后的
	// 兜底而非策略：声明了窗口的模型会用推导出的预算。
	//
	// 从 piDefaultWindow 推导而非直接写一个数，保持了预留量既已确立的关系；而与 pi
	// 一致比具体数字更重要：更小的兜底不会让 paw 更安全，只会让它更早健忘——把 pi
	// 仍会完整保留的对话拿去省略与摘要。
	DefaultTokenBudget = piDefaultWindow - DefaultReserveTokens
)

// NewWindow builds a policy with the given settings, filling unset fields from
// the defaults so a caller can override one value without restating the rest.
//
// NewWindow 以给定设置构建策略，未设字段取默认值，故调用方可以只覆盖一个值而
// 不必重述其余。
func NewWindow(w Settings) *Window {
	if w.RoundBudget <= 0 && w.TokenBudget <= 0 {
		w.RoundBudget = DefaultRoundBudget
	}
	return &Window{budget: w}
}

// Append commits the messages the loop produced. The transcript grows and the
// model context follows it, because a running turn must see its own output.
//
// System messages are silently dropped: the charter is handled by SetSystemPrompt
// and Context, not by transcript accumulation. Empty assistant messages
// (no content, no tool_calls, no content parts) are likewise dropped — they
// cannot be a meaningful turn and their presence would mislead both the budget
// and future compaction.
//
// Append 提交循环产出的消息。轨迹增长，模型上下文随之跟进，因为运行中的轮次必须
// 看到自己的产出。
//
// 系统消息被静默丢弃：宪章由 SetSystemPrompt 与 Context 处理，不由轨迹累积。空
// assistant 消息（无 content、无 tool_calls、无 content parts）同样丢弃——它不
// 可能是有意义的轮次，其存在会误导预算与后续压缩。
func (w *Window) Append(msgs ...*protocol.Message) {
	if len(msgs) == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, m := range msgs {
		if m == nil {
			continue
		}
		// System prompts belong to framing, not the transcript.
		//
		// 系统提示词属于框架，不属于轨迹。
		if m.Role == protocol.RoleSystem {
			continue
		}
		// Guard: empty assistant messages cannot possibly be a meaningful
		// model reply. They occur when a provider returns 200 with an empty
		// stream, and admitting them into the transcript would silently
		// bloat the context with no-op turns.
		//
		// 防御：空 assistant 消息不可能是有效的模型回复。当提供方以空流返回 200
		// 时出现，将其接纳进轨迹会以空操作轮次静默膨胀上下文。
		if m.Role == protocol.RoleAssistant &&
			m.Content == "" && len(m.ToolCalls) == 0 && len(m.ContentParts) == 0 {
			continue
		}
		w.all = append(w.all, m)
	}
}

// SetSystemPrompt stores the charter this turn. It must be called before
// Compact so Context() can prepend the system prompt at the head of every
// model context. The per-prompt overhead (tool schemas, memory injection)
// is a per-session concern set via Settings.FixedOverhead at Window creation.
//
// SetSystemPrompt 存储本轮宪章。必须在 Compact 之前调用，使 Context() 可将
// 系统提示词置于每个模型上下文头部。每次提示的开销（工具 schema、记忆注入）是
// per-session 的关注点，在 Window 创建时经 Settings.FixedOverhead 设置。
func (w *Window) SetSystemPrompt(prompt string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.systemPrompt = prompt
}

// effectiveBudget returns the token ceiling available for transcript messages
// after subtracting the fixed overhead (tool schemas, memory, system prompt)
// that every model call carries but the Window does not store.
//
// effectiveBudget 返回在减去每轮模型调用都携带但 Window 不存储的固定开销（工具
// schema、记忆、系统提示词）后，可供轨迹消息使用的 token 上限。
func (w *Window) effectiveBudget() int {
	b := w.budget.TokenBudget - w.budget.FixedOverhead
	if b < 0 {
		return 0
	}
	return b
}

// Compact applies the policy before the next model call: it moves the boundary
// so only the most recent rounds are sent. It never removes transcript
// messages, so calling it repeatedly (or on every model call) is safe.
//
// Compact 在下次模型调用前应用策略：移动边界，使只有最近数轮被发送。它绝不删除
// 轨迹消息，故反复调用（或每次模型调用都调用）是安全的。
func (w *Window) Compact(context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()

	cut := w.cut()
	w.overBudget = w.stillOverBudget(cut)
	if cut <= w.kept {
		// Already at or beyond this boundary: nothing new to elide. Keeping the
		// existing boundary avoids re-eliding a round that is already hidden.
		//
		// 已到达或超过该边界：没有新的要省略。保持既有边界，避免重复省略已隐藏的轮。
		return
	}
	// Summarize before moving the boundary. The dropped rounds are still in hand
	// here; once kept moves past them the only record left would be the
	// transcript, which the model never sees.
	//
	// 移动边界前先摘要。此处被丢弃的轮次还在手上；一旦 kept 越过它们，剩下的唯一记录
	// 就只有模型永远看不到的轨迹了。
	w.summarizeLocked(cut)
	w.elided += w.countRounds(w.kept, cut)
	w.kept = cut
}

// summarizeLocked replaces the rounds a cut would drop with a checkpoint
// summary, merging into the existing checkpoint when there is one. A failure
// leaves the previous checkpoint in place and lets the caller fall back to the
// plain elision note: the transcript is intact either way, so a provider outage
// must not wedge the conversation.
//
// summarizeLocked 用检查点摘要替代切点将丢弃的轮次，已有检查点时合并进去。失败时保留
// 原检查点，并让调用方回退到朴素省略说明：两种情况下轨迹都完整，故提供方故障不得卡住
// 对话。
func (w *Window) summarizeLocked(cut int) {
	if w.budget.Summarize == nil {
		return
	}
	dropped, firstKept := w.planCompaction(cut)
	if len(dropped) == 0 {
		return
	}
	previous := ""
	if w.checkpoint != nil {
		previous = w.checkpoint.Summary
	}
	summary, err := w.budget.Summarize(dropped, previous)
	if err != nil || summary == "" {
		return
	}
	w.checkpoint = &protocol.Compaction{
		Summary:      summary,
		FirstKept:    firstKept,
		TokensBefore: w.lastPromptTokens(),
	}
}

// when nothing has been summarized. It is the value persistence stores, so a
// restart reopens the session with the same understanding the summary gave it.
//
// Compaction 返代表性被丢弃轮次的检查点，未摘要过任何东西时为 nil。它就是持久化所存
// 的值，故重启后会话重开时所拥有的理解与摘要给它的一致。
// Compaction returns the checkpoint standing in for the dropped rounds, or nil
// when nothing has been summarized. It is the value persistence stores, so a
// restart reopens the session with the same understanding the summary gave it.
//
// Compaction 返代表性被丢弃轮次的检查点，未摘要过任何东西时为 nil。它就是持久化所存
// 的值，故重启后会话重开时所拥有的理解与摘要给它的一致。
func (w *Window) Compaction() *protocol.Compaction {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.checkpoint == nil {
		return nil
	}
	cp := *w.checkpoint
	return &cp
}

// Restore reopens the window on a stored checkpoint: the transcript is seeded
// separately, and this re-establishes the boundary and the summary that
// described it. Without it a summary would be a per-process cache and a long
// conversation would reopen having forgotten everything it recorded.
//
// A checkpoint is adopted only when its boundary is one this transcript can
// have: FirstKept must fall at or before the newest message. A checkpoint that
// names a boundary past the end describes rounds that are not here — most often
// because the document and the transcript were written at different times — and
// adopting it would put a summary into the model's context while the rounds it
// claims to replace are still sent. The whole checkpoint is then refused rather
// than half applied: a boundary without its summary, or a summary without its
// boundary, misreports what the model was given either way.
//
// Restore 在已存的检查点上重开窗口：轨迹另行播种，它重建边界与描述该边界的摘要。少了
// 它，摘要就只是进程内缓存，长会话重开时会忘掉它记录的一切。
//
// 只有当边界是这段轨迹可能拥有的时候才采信检查点：FirstKept 必须落在最新消息处或之前。
// 指向末端之外边界的检查点描述了并不在此的轮次——最常是因为文档与轨迹写于不同时刻——
// 采信它会把摘要放进模型上下文，而它声称替换掉的轮次仍被发送。此时整个检查点被拒而非
// 半应用：有边界无摘要、或有摘要无边界，两种情况下都错误地描述了模型拿到的东西。
func (w *Window) Restore(cp *protocol.Compaction) {
	if cp == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if cp.FirstKept < 0 || cp.FirstKept > len(w.all) {
		return
	}
	stored := *cp
	w.checkpoint = &stored
	if stored.FirstKept > w.kept {
		w.kept = stored.FirstKept
		w.elided = w.countRounds(0, stored.FirstKept)
	}
}

// stillOverBudget reports whether the context will overrun its budget even with
// only the newest round kept — the floor the policy will not go below.
//
// It is asked of the newest round directly rather than inferred from the cut,
// because a cut that lands on the newest round is ambiguous on its own: it is
// the result both of "everything else had to go" and of "that was enough". Only
// measuring that one round distinguishes them.
//
// stillOverBudget 报告即使只保留最新一轮——策略不会越过的下限——上下文是否仍会
// 超出预算。
//
// 它直接询问最新一轮而不是从切点推断，因为落在最新一轮上的切点本身是有歧义的：它既
// 是「其余都必须走」的结果，也是「到这就够了」的结果。只有实量那一轮才能区分。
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
func promptTokens(m *protocol.Message) int {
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
	u, ok := m.Meta[protocol.MetaUsage].(*protocol.TokenUsage)
	if !ok || u == nil {
		return 0
	}
	return u.PromptTokens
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
func messageChars(m *protocol.Message) int {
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
		if m.Role == protocol.RoleUser {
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
		if w.all[i].Role == protocol.RoleUser {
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
func (w *Window) Context(context.Context) []*protocol.Message {
	w.mu.RLock()
	defer w.mu.RUnlock()

	kept := w.all[w.kept:]
	// One extra slot for the system charter (always), plus room for a
	// checkpoint summary or elision note when applicable.
	//
	// 一个额外的槽位给系统宪章（始终），再加给检查点摘要或省略说明的槽位。
	out := make([]*protocol.Message, 0, len(kept)+2)

	// The system charter is framing, not transcript. It is always first so
	// providers that require system instructions up front see it there, and
	// so the memory injector (InsertContext) naturally places the memory
	// block right after it.
	//
	// 系统宪章是框架而非轨迹。它恒在首位，使要求系统指令在前的提供方能在该位
	// 置看到它，也使记忆注入器（InsertContext）自然地把记忆块放在它之后。
	if w.systemPrompt != "" {
		out = append(out, protocol.NewSystemMessage(w.systemPrompt))
	}

	// The checkpoint is what the model gets when rounds were summarized: it
	// carries what those rounds said, where the bare note only says how many
	// were dropped.
	//
	// 轮次被摘要时，模型拿到的就是检查点：它携带了那些轮次说了什么，而朴素说明只
	// 说有多少被丢掉。
	if w.checkpoint != nil && w.checkpoint.Summary != "" {
		out = append(out, &protocol.Message{
			Role:    protocol.RoleSystem,
			Content: w.checkpoint.Summary,
		})
	} else if w.elided > 0 {
		out = append(out, &protocol.Message{
			Role:    protocol.RoleSystem,
			Content: w.noteText(),
		})
	}
	return append(out, kept...)
}

// noteText is the elision note. It has two forms because there are two
// situations, and only one of them is "we trimmed": when even the floor cannot
// fit, the note must say the context still overruns, otherwise the model and the
// operator are both told the window was brought under control when it was not.
//
// noteText 是省略说明。它有两种形式，因为有两种情形，而只有一种是「我们裁剪了」：
// 连下限都放不下时，说明必须承认上下文仍然超限，否则模型与操作者都会被告知窗口已被
// 控制住，而事实并非如此。
func (w *Window) noteText() string {
	if w.overBudget {
		return "(the context still exceeds this model's window even after eliding every earlier round; the transcript is intact.)"
	}
	return fmt.Sprintf("(%d earlier round(s) of this conversation were elided to fit the context window; the transcript is intact.)", w.elided)
}

// Elision reports what the context-window policy has dropped: how many rounds
// are no longer sent to the model, and whether even the floor — the newest round
// — does not fit. The two are separate because they call for different words:
// the first explains a trimmed context, the second admits the window is still
// overrun. Both are zero/false while nothing has been dropped.
//
// It exists because dropping is invisible in the message list: the transcript is
// kept whole by design, so a reader shown the full history cannot tell that the
// model saw less. Only the policy knows, so it must be able to say.
//
// Elision 报告上下文窗口策略丢掉了什么：有多少轮不再发给模型，以及连下限——最新
// 一轮——是否都放不下。两者分开，因为需要的措辞不同：前者解释上下文被裁剪，后者
// 承认窗口仍然超限。什么都没丢时均为零值。
//
// 它之所以存在，是因为丢弃在消息列表里不可见：轨迹按设计保持完整，故看到完整历史的
// 读者无法得知模型看得更少。只有策略知道，故它必须能说出来。
// Elision reports how many earlier rounds the policy left out of what the model
// was sent, and whether even the newest round failed to fit.
//
// Elision 报告策略从发给模型的内容中略去了多少个更早的轮次，以及连最新一轮是否都
// 放不下。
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
func (w *Window) Transcript() []*protocol.Message {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := make([]*protocol.Message, len(w.all))
	copy(out, w.all)
	return out
}
