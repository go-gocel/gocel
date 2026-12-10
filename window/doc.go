// Package window implements conversation.Conversation: it owns what the model sees
// of a conversation. The transcript is append-only and never truncated;
// compaction moves only the boundary of the model context, so an aggressive
// policy can never destroy user history.
//
// It is the default policy implementation, not the only possible one. A host
// that wants different behaviour (fixed-size sliding window, token-bucket
// eviction, retrieval instead of summaries) implements conversation.Conversation
// itself and passes it to Agent.RunTurn; nothing in this package is required.
//
// Package window 实现 conversation.Conversation：它拥有「对话中模型看得见的部分」。
// 轨迹只追加、永不截断；压缩只移动模型上下文的边界，故激进的策略也无法毁掉用户
// 历史。
//
// 它是默认的策略实现，而非唯一可能的实现。想要别的行为（定长滑窗、按 token 桶
// 淘汰、用检索替代摘要）的宿主，自行实现 conversation.Conversation 并交给
// Agent.RunTurn 即可；本包中的任何东西都不是必需的。
//
// Layer: L3 (implementation). Sits above protocol and contract, beside model and
// the ext/native tools. It is constructed by an assembly root (a host or an
// engine), never by the loop.
//
// Open surface: NewWindow with Settings (RoundBudget, TokenBudget, Summarize),
// the summarisation helpers CompactionRequest and CompactionSystemPrompt, and
// the policy defaults DefaultRoundBudget, DefaultTokenBudget and
// DefaultReserveTokens. Compaction and Summarizer are defined in gocel/session
// so the durable record and the policy name the same types without circular
// imports.
//
// 层：L3（实现层）。位于 protocol 与 contract 之上，与 model、ext/native 的
// 工具并列。它由组装根（宿主或引擎）构造，绝不由循环构造。
//
// 开放能力：NewWindow 与 Settings（RoundBudget、TokenBudget、Summarize）、
// 摘要辅助 CompactionRequest 与 CompactionSystemPrompt，以及策略默认值
// DefaultRoundBudget、DefaultTokenBudget、DefaultReserveTokens。
// Compaction 与 Summarizer 定义在 gocel/session，故持久记录与策略引用同一组类型
// 而无需循环导入。
//
// May depend on: protocol, contract, session, standard library.
//
// Must not: import assembly or internal/* (an implementation does not reach up
// into the assembly root or the module-private mechanism); take on transport,
// storage or configuration concerns — a provider reports usage as a message
// field, and a caller supplies the summarizer.
//
// 允许依赖：protocol、contract、session、标准库。
//
// 禁止：import assembly 或 internal/*（实现不得向上触达组装根或模块私有机制）；
// 承担传输、存储或配置关切——提供方以消息字段上报用量，摘要器由调用方注入。
//
// Fixed cost of a request (tool schemas, an injected memory block) is not visible
// here: this package only measures messages. Callers that attach such fixed cost
// to every call must account for it themselves, or a budget that fits the
// messages will still overrun the provider's window.
//
// 一次请求的固定开销（工具 schema、注入的记忆块）在此不可见：本包只度量消息。
// 每次调用都附加这类固定开销的调用方必须自行记账，否则「消息装得下」的预算仍会
// 撑爆提供方的窗口。
package window
