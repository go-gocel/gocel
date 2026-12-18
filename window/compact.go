package window

import (
	"context"
	"fmt"
	"github.com/go-gocel/gocel/internal/session"
)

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
func (w *Window) Compact(context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	cut := w.cut()
	w.overBudget = w.stillOverBudget(cut)
	if cut <= w.kept {
		// Already at or beyond this boundary: nothing new to elide. Keeping the
		// existing boundary avoids re-eliding a round that is already hidden.
		//
		// 已到达或超过该边界：没有新的要省略。保持既有边界，避免重复省略已隐藏的轮。
		return nil
	}
	// Summarize before moving the boundary. The dropped rounds are still in hand
	// here; once kept moves past them the only record left would be the
	// transcript, which the model never sees.
	//
	// 移动边界前先摘要。此处被丢弃的轮次还在手上；一旦 kept 越过它们，剩下的唯一记录
	// 就只有模型永远看不到的轨迹了。
	err := w.summarizeLocked(cut)
	w.elided += w.countRounds(w.kept, cut)
	w.kept = cut
	return err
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
func (w *Window) summarizeLocked(cut int) error {
	if w.budget.Summarize == nil {
		return nil
	}
	dropped, firstKept := w.planCompaction(cut)
	if len(dropped) == 0 {
		return nil
	}
	previous := ""
	if w.checkpoint != nil {
		previous = w.checkpoint.Summary
	}
	summary, err := w.budget.Summarize(dropped, previous)
	if err != nil {
		return fmt.Errorf("window: summarize %d dropped messages: %w", len(dropped), err)
	}
	if summary == "" {
		return fmt.Errorf("window: summarize %d dropped messages: model returned no content", len(dropped))
	}
	w.checkpoint = &session.Compaction{
		Summary:      summary,
		FirstKept:    firstKept,
		TokensBefore: w.lastPromptTokens(),
	}
	return nil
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
func (w *Window) Compaction() *session.Compaction {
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
func (w *Window) Restore(cp *session.Compaction) {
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

// CompactNow compacts regardless of the budget: the oldest rounds that leave
// the newest round intact are summarized and dropped now. Compact applies the
// policy — it cuts only when the budget is exceeded, which is what the loop
// wants before every model call — so within budget it does nothing; CompactNow
// is for the user who decides the context is long enough before the budget
// does. Returns the same error as Compact when the summary fails.
//
// CompactNow 不论预算立即压缩：在保留最新一轮的前提下，把最旧的轮次摘要并丢弃。
// Compact 是应用策略——只在超预算时裁剪，这是循环在每次模型调用前想要的行为——
// 故预算内它什么都不做；CompactNow 给的是在预算之前就认定上下文已经够长的用户。
// 摘要失败时返回与 Compact 相同的错误。
func (w *Window) CompactNow() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	// Keep at least the newest round; cut everything older.
	cut := w.roundStart(1)
	if cut <= w.kept || cut >= len(w.all) {
		return nil
	}
	err := w.summarizeLocked(cut)
	w.elided += w.countRounds(w.kept, cut)
	w.kept = cut
	return err
}
