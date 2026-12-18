package window

import (
	"github.com/go-gocel/gocel/internal/session"
	"github.com/go-gocel/gocel/model"
	"sync"

	"github.com/go-gocel/gocel/conversation"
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
	all  []*model.Message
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
	checkpoint *session.Compaction

	budget Settings
}

var _ conversation.Conversation = (*Window)(nil)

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
	// Model is where the window takes what it does not get: the token budget
	// (from ContextWindow) and the summarizer (the model itself). Nil means
	// neither is available: the window then falls back to counting rounds
	// and to dropping old messages without summarizing them.
	//
	// Model 是窗口缺什么就从哪里取的来源：token 预算（来自 ContextWindow）与
	// 摘要器（模型自身）。为 nil 表示两者都不可得：窗口退回按轮数计数、且丢弃旧
	// 消息而不摘要。
	Model model.ChatModel

	// Summarize turns dropped messages into a summary.

	Summarize Summarizer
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
// NewWindow builds a window. Settings is what the caller wants to pin; what
// it leaves zero is taken from Model (budget from ContextWindow, summarizer
// from the model itself) and, failing that, from the package defaults. A
// zero Settings therefore yields the same policy agent hands out by default.
//
// NewWindow 构建一个窗口。Settings 是调用方要钉住的部分；留零的从 Model 取（预算取自
// ContextWindow，摘要器取自模型自身），取不到则取包内默认值。零值 Settings 因此得到
// 与 agent 默认给出的一致的策略。
func NewWindow(w Settings) *Window {
	if w.TokenBudget <= 0 && w.Model != nil {
		if cw, ok := w.Model.(model.ContextWindower); ok {
			// Only a window that survives the reply reserve becomes a token
			// budget; a smaller one would make every context look
			// over-budget, so the policy falls back to counting rounds.
			//
			// 只有扣掉回复预留后仍有余量的窗口才成为 token 预算；更小的窗口会让每个
			// 上下文都显得超预算，故策略回落为计轮数。
			if cw2 := cw.ContextWindow(); cw2 > DefaultReserveTokens {
				w.TokenBudget = cw2 - DefaultReserveTokens
			}
		}
	}
	if w.Summarize == nil && w.Model != nil {
		w.Summarize = SummarizeWith(w.Model)
	}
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
func (w *Window) Append(msgs ...*model.Message) {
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
		if m.Role == model.RoleSystem {
			continue
		}
		// Guard: empty assistant messages cannot possibly be a meaningful
		// model reply. They occur when a provider returns 200 with an empty
		// stream, and admitting them into the transcript would silently
		// bloat the context with no-op turns.
		//
		// 防御：空 assistant 消息不可能是有效的模型回复。当提供方以空流返回 200
		// 时出现，将其接纳进轨迹会以空操作轮次静默膨胀上下文。
		if m.Role == model.RoleAssistant &&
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
