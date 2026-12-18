package window

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-gocel/gocel/model"
	"strings"
	"testing"
)

// msg builds a message of the given role with text, keeping the tests about
// the windowing policy rather than message construction.
//
// msg 构造给定角色与文本的消息，使测试聚焦于窗口策略而非消息构造。
func msg(role model.Role, text string) *model.Message {
	return &model.Message{Role: role, Content: text}
}

func user(t *testing.T, text string) *model.Message {
	t.Helper()
	return msg(model.RoleUser, text)
}

func assistant(t *testing.T, text string) *model.Message {
	t.Helper()
	return msg(model.RoleAssistant, text)
}

func roles(msgs []*model.Message) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = string(m.Role)
	}
	return out
}

// TestContextReturnsEverythingUnderBudget proves the policy is inert while the
// transcript fits: dropping anything early would be a silent loss of history
// for the common case.
//
// TestContextReturnsEverythingUnderBudget 证明轨迹未超预算时策略是惰性的：
// 提前丢弃任何内容都会在常见情形下静默丢失历史。
func TestContextReturnsEverythingUnderBudget(t *testing.T) {
	c := NewWindow(Settings{RoundBudget: 4})
	c.Append(user(t, "u1"), assistant(t, "a1"), user(t, "u2"), assistant(t, "a2"))

	got := c.Context(context.Background())
	if len(got) != 4 {
		t.Fatalf("len = %d, want all 4 messages under budget: %v", len(got), roles(got))
	}
}

// TestCompactKeepsTheLastRounds proves the cut lands on a round boundary: the
// model keeps whole recent rounds, and the oldest ones stop being sent.
//
// TestCompactKeepsTheLastRounds 证明切点落在轮边界：模型保留完整的最近数轮，
// 最旧的轮次不再发送。
func TestCompactKeepsTheLastRounds(t *testing.T) {
	c := NewWindow(Settings{RoundBudget: 2})
	c.Append(
		user(t, "u1"), assistant(t, "a1"),
		user(t, "u2"), assistant(t, "a2"),
		user(t, "u3"), assistant(t, "a3"),
	)
	c.Compact(context.Background())

	got := c.Context(context.Background())
	// Two rounds kept (u2/a2, u3/a3) behind one elision note.
	//
	// 保留两轮（u2/a2、u3/a3），前面有一条省略说明。
	conv := withoutNote(got)
	if len(conv) != 4 {
		t.Fatalf("len = %d, want 4 conversation messages: %v", len(conv), roles(conv))
	}
	if conv[0].Content != "u2" {
		t.Fatalf("first kept = %q, want u2 (a round boundary)", conv[0].Content)
	}
}

// TestCompactNeverSplitsAToolCall proves a cut cannot separate a tool call from
// its results: a model sent results without their call cannot interpret them.
//
// TestCompactNeverSplitsAToolCall 证明切点无法把工具调用与其结果分开：模型收到
// 没有对应调用的结果便无法解读。
func TestCompactNeverSplitsAToolCall(t *testing.T) {
	c := NewWindow(Settings{RoundBudget: 1})
	call := assistant(t, "calling")
	call.ToolCalls = []model.Call{{ID: "call_1", Type: "function", Function: model.ToolCallFunction{Name: "read"}}}
	result := msg(model.RoleTool, "file body")
	result.ToolCallID = "call_1"

	c.Append(
		user(t, "old"), assistant(t, "old answer"),
		user(t, "use a tool"), call, result,
	)
	c.Compact(context.Background())

	got := withoutNote(c.Context(context.Background()))
	// The kept round is the tool one; if the call survived, the result must
	// too, and vice versa.
	//
	// 保留的是带工具的那一轮；若调用留下，其结果必须也留下，反之亦然。
	hasCall, hasResult := false, false
	for _, m := range got {
		if len(m.ToolCalls) > 0 {
			hasCall = true
		}
		if m.ToolCallID == "call_1" {
			hasResult = true
		}
	}
	if hasCall != hasResult {
		t.Fatalf("tool call and result were split apart: %v", roles(got))
	}
	if !hasCall {
		t.Fatalf("the recent round should be kept whole: %v", roles(got))
	}
}

// TestCompactDoesNotDeleteTheTranscript proves the policy only changes what is
// SENT, never what is stored: the transcript keeps every message so the UI,
// replay and fork still see the real history.
//
// TestCompactDoesNotDeleteTheTranscript 证明策略只改变「发送什么」，绝不改变
// 「存储什么」：轨迹保留每条消息，故界面、回放与分叉仍见到真实历史。
func TestCompactDoesNotDeleteTheTranscript(t *testing.T) {
	c := NewWindow(Settings{RoundBudget: 1})
	c.Append(
		user(t, "u1"), assistant(t, "a1"),
		user(t, "u2"), assistant(t, "a2"),
	)
	c.Compact(context.Background())

	if got := c.Transcript(); len(got) != 4 {
		t.Fatalf("transcript len = %d, want 4 (compaction must not delete): %v", len(got), roles(got))
	}
	if got := c.Context(context.Background()); len(got) >= 4 {
		t.Fatalf("context len = %d, want fewer than 4 after compaction: %v", len(got), roles(got))
	}
}

// TestContextStartsWithASummaryWhenOlderRoundsAreDropped proves the model is
// told that history was elided, instead of silently seeing a conversation that
// begins mid-way and assuming nothing came before.
//
// TestContextStartsWithASummaryWhenOlderRoundsAreDropped 证明模型被告知历史被省略，
// 而不是静默看到一个从中途开始的对话并以为此前空无一物。
func TestContextStartsWithASummaryWhenOlderRoundsAreDropped(t *testing.T) {
	c := NewWindow(Settings{RoundBudget: 1})
	c.Append(
		user(t, "u1"), assistant(t, "a1"),
		user(t, "u2"), assistant(t, "a2"),
	)
	c.Compact(context.Background())

	got := c.Context(context.Background())
	if len(got) == 0 {
		t.Fatal("context is empty")
	}
	if !strings.Contains(got[0].Content, "elided") {
		t.Fatalf("first message = %q, want a note that earlier history was elided", got[0].Content)
	}
}

// TestAppendIsTheOnlySourceOfTranscript proves reloading from a stored
// transcript reproduces the same context: the policy must be derived from the
// transcript, not from private state that a restart would lose.
//
// TestAppendIsTheOnlySourceOfTranscript 证明从已存轨迹重载得到相同上下文：
// 策略必须由轨迹推导，而非依赖重启会丢失的私有状态。
func TestAppendIsTheOnlySourceOfTranscript(t *testing.T) {
	first := NewWindow(Settings{RoundBudget: 1})
	first.Append(user(t, "u1"), assistant(t, "a1"), user(t, "u2"), assistant(t, "a2"))
	first.Compact(context.Background())
	want := first.Context(context.Background())

	// A fresh window seeded from the transcript, then compacted.
	//
	// 一个由轨迹播种的新窗口，再压缩。
	second := NewWindow(Settings{RoundBudget: 1})
	second.Append(first.Transcript()...)
	second.Compact(context.Background())
	got := second.Context(context.Background())

	if len(got) != len(want) {
		t.Fatalf("reloaded context len = %d, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i].Content != want[i].Content {
			t.Fatalf("reloaded[%d] = %q, want %q", i, got[i].Content, want[i].Content)
		}
	}
}

// TestWindowReadsMessagesProducedByTheLoop proves the context ends with what
// the loop just appended, so a running turn always sees its own output.
//
// TestWindowReadsMessagesProducedByTheLoop 证明上下文以循环刚追加的内容结尾，
// 故运行中的轮次总能看到自己的产出。
func TestWindowReadsMessagesProducedByTheLoop(t *testing.T) {
	c := NewWindow(Settings{RoundBudget: 8})
	c.Append(user(t, "hello"))
	c.Compact(context.Background())
	c.Append(assistant(t, "world"))

	got := c.Context(context.Background())
	if len(got) != 2 || got[1].Content != "world" {
		t.Fatalf("got %v, want the appended reply last", roles(got))
	}
}

// withoutNote drops the leading elision note so a test can assert on the
// conversation the model actually reads. The note is checked separately, so
// mixing it into every count would make the assertions about rounds unreadable.
//
// withoutNote 去掉头部的省略说明，使测试可断言模型实际读到的对话。说明单独检查，
// 故把它混进每次计数会让关于轮次的断言难以阅读。
func withoutNote(msgs []*model.Message) []*model.Message {
	if len(msgs) > 0 && msgs[0].Role == model.RoleSystem && strings.Contains(msgs[0].Content, "elided") {
		return msgs[1:]
	}
	return msgs
}

// usageMsg builds an assistant message carrying the provider's token report,
// which is how a context-window policy learns the real size of the context.
//
// usageMsg 构造携带提供方 token 报告的助手消息，上下文窗口策略据此获知上下文的
// 真实规模。
func usageMsg(promptTokens int) *model.Message {
	m := &model.Message{Role: model.RoleAssistant, Content: "answer"}
	m.Meta = map[string]any{model.MetaUsage: &model.TokenUsage{
		PromptTokens: promptTokens, CompletionTokens: 10, TotalTokens: promptTokens + 10,
	}}
	return m
}

// TestCompactUsesTheMeasuredContextSize proves the policy triggers on the
// tokens the provider actually counted, not on an estimate or a round count.
//
// Guessing is the thing to avoid: a character-based estimate drifts from the
// real tokenizer by a large factor for code and CJK text, so a policy built on
// it either elides far too early or overflows the window it was meant to bound.
//
// TestCompactUsesTheMeasuredContextSize 证明策略按提供方实际计数的 token 触发，
// 而非估算或轮数。
//
// 要避免的正是猜测：对代码与中日韩文本，按字符估算与真实分词器相差很大，基于它的
// 策略要么过早省略，要么溢出它本要约束的窗口。
func TestCompactUsesTheMeasuredContextSize(t *testing.T) {
	// The old round is long and the new one short, so dropping the old round
	// actually brings the context well inside the budget; equally sized rounds
	// would leave the ratio ambiguous and prove nothing.
	//
	// 旧轮长、新轮短，故丢掉旧轮确实能把上下文带回预算内；等长的轮会让比例无从
	// 判别，什么也证明不了。
	old := strings.Repeat("x", 900)
	c := NewWindow(Settings{TokenBudget: 100})
	c.Append(user(t, old), usageMsg(60))
	c.Compact(context.Background())
	// Measured 60 is under the 100 budget: nothing may be elided yet.
	//
	// 实测 60 在 100 预算内：此时不得省略任何内容。
	if got := withoutNote(c.Context(context.Background())); len(got) != 2 {
		t.Fatalf("len = %d, want both messages kept under budget: %v", len(got), roles(got))
	}

	c.Append(user(t, "u2"), usageMsg(600))
	c.Compact(context.Background())
	// The newest call measured 600 tokens against a 100 budget, and the kept
	// round is tiny in characters, so the old round goes.
	//
	// 最近一次调用测得 600 token 对 100 预算，且保留轮字符极少，故旧轮被省略。
	got := withoutNote(c.Context(context.Background()))
	if len(got) != 2 || got[0].Content != "u2" {
		t.Fatalf("after exceeding the budget: %v, want only the newest round", roles(got))
	}
}

// TestCompactStillActsWhenTheNewestRoundHoldsMostOfTheText pins the bug an
// earlier version had: it multiplied the measured total by the character share
// the kept rounds represent, so with ONE round left the elision note's own
// tokens dominated that share, kept the ratio above the budget, and the policy
// refused to act at all. A context 800 tokens over budget was sent whole.
//
// The kept round here is 20k characters against a 1k budget, so keeping it
// would plainly overflow the window; it must still be dropped.
//
// TestCompactStillActsWhenTheNewestRoundHoldsMostOfTheText 锁定早先版本的缺陷：
// 它把实测量乘以保留轮所占字符比例，故只剩一轮时省略说明自身的 token 主导了该占比，
// 使比例永远高于预算，策略结果完全拒绝动作。一个超预算 800 token 的上下文被整段
// 发送了出去。
//
// 此处保留轮为 20k 字符对 1k 预算，保留它显然会溢出窗口；它必须仍被丢掉。
func TestCompactStillActsWhenTheNewestRoundHoldsMostOfTheText(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 1000})
	c.Append(
		user(t, strings.Repeat("x", 20000)), usageMsg(5000),
		user(t, "newest"), usageMsg(5000),
	)
	c.Compact(context.Background())

	got := withoutNote(c.Context(context.Background()))
	if len(got) != 2 || got[0].Content != "newest" {
		t.Fatalf("kept %d messages, want only the newest round: the policy must act even when the kept round dominates the text", len(got))
	}
}

// TestCompactReportsWhenNothingDroppableRemains proves the note never claims
// the window was brought under control when it was not: once every earlier
// round is gone and the context still overruns, the note says exactly that.
//
// The shape matters: an old round must exist to be dropped, because that is
// what makes the note appear at all. With a single round nothing is elided and
// the context is simply sent as-is.
//
// TestCompactReportsWhenNothingDroppableRemains 证明说明绝不在窗口并未被控制住时
// 声称已控制住：一旦早先的轮全部丢光而上下文仍然超限，说明就如实陈述这一点。
//
// 形状很重要：必须存在一个可被丢弃的旧轮，因为那才是说明出现的原因。只有一轮时什么
// 都不会被省略，上下文就那样发出。
func TestCompactReportsWhenNothingDroppableRemains(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 10})
	c.Append(
		user(t, "old"), usageMsg(5000),
		user(t, strings.Repeat("x", 5000)), usageMsg(5000),
	)
	c.Compact(context.Background())

	got := c.Context(context.Background())
	// The old round is droppable, so the newest round (user+assistant) is kept
	// behind a note.
	//
	// 旧轮可丢，故最新一轮（user+assistant）保留在一条说明之后。
	if len(got) != 3 {
		t.Fatalf("len = %d, want the newest round kept plus one note: %v", len(got), roles(got))
	}
	if got[0].Role != model.RoleSystem || !strings.Contains(got[0].Content, "still exceeds") {
		t.Fatalf("note = %q, want an admission that the context still exceeds the window", got[0].Content)
	}
}

// TestCompactSendsASingleRoundWithoutANote proves a conversation with nothing
// to elide is not saddled with an elision note: the note reports a loss, and
// reporting a loss that did not happen is a lie the model would act on.
//
// TestCompactSendsASingleRoundWithoutANote 证明没有可省略内容的对话不会被强加一条
// 省略说明：说明报告的是丢失，报告一次并未发生的丢失是模型会据以行动的谎言。
func TestCompactSendsASingleRoundWithoutANote(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 10})
	c.Append(user(t, strings.Repeat("x", 5000)), usageMsg(5000))
	c.Compact(context.Background())

	got := c.Context(context.Background())
	if len(got) != 2 || got[0].Role != model.RoleUser {
		t.Fatalf("got %v, want the lone round (user+assistant) sent without a note", roles(got))
	}
}

// TestElisionNoteIsNotChargedToTheKeptRounds proves the note's own size cannot
// tilt the decision: two identically shaped conversations, one already elided
// and one not, must cut at the same place.
//
// TestElisionNoteIsNotChargedToTheKeptRounds 证明说明自身的体积无法左右决策：两段
// 形状相同的对话，一段已被省略过、一段没有，必须在同一处切分。
func TestElisionNoteIsNotChargedToTheKeptRounds(t *testing.T) {
	build := func() *Window {
		c := NewWindow(Settings{TokenBudget: 1000})
		c.Append(
			user(t, strings.Repeat("a", 4000)), usageMsg(3000),
			user(t, strings.Repeat("b", 4000)), usageMsg(3000),
			user(t, strings.Repeat("c", 4000)), usageMsg(3000),
		)
		return c
	}

	fresh := build()
	fresh.Compact(context.Background())

	// Compact twice: the second pass sees a note in front of what it keeps.
	//
	// 压缩两次：第二遍在其保留内容之前已有一句说明。
	again := build()
	again.Compact(context.Background())
	again.Compact(context.Background())

	first := withoutNote(fresh.Context(context.Background()))
	second := withoutNote(again.Context(context.Background()))
	if len(first) != len(second) {
		t.Fatalf("kept %d after one pass and %d after two; the note must not change the cut", len(first), len(second))
	}
}

// TestCompactIgnoresMessagesWithoutUsage proves an unreported call does not
// silently disable the policy: the last known measurement stays authoritative
// until a newer one arrives.
//
// TestCompactIgnoresMessagesWithoutUsage 证明未上报的调用不会静默让策略失效：在更新
// 的测量到来前，最后一次已知测量仍具权威。
func TestCompactIgnoresMessagesWithoutUsage(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 100})
	c.Append(user(t, strings.Repeat("x", 900)), usageMsg(500))
	c.Append(user(t, "u2"), assistant(t, "no usage here"))
	c.Compact(context.Background())

	// Keeping u2/a2 costs well under the 100-token budget, so the measured 500
	// must drop the old round and keep this one.
	//
	// 保留 u2/a2 的开销远低于 100 token 预算，故实测的 500 必须丢掉旧轮、留下这一轮。
	got := withoutNote(c.Context(context.Background()))
	if len(got) != 2 || got[0].Content != "u2" {
		t.Fatalf("got %v, want the last measured 500 tokens to still bound the context", roles(got))
	}
}

// TestCompactKeepsEverythingWhileUnmeasured proves that without a provider
// measurement, a conversation whose character estimate fits the budget is left
// intact: elision must not trigger on a borderline guess.
//
// TestCompactKeepsEverythingWhileUnmeasured 证明没有提供方测量时，字符估算在预算内
// 的对话保持完整：省略不得凭临界猜测触发。
func TestCompactKeepsEverythingWhileUnmeasured(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 100})
	c.Append(user(t, "u1"), assistant(t, "a1"), user(t, "u2"), assistant(t, "a2"))
	c.Compact(context.Background())

	if got := c.Context(context.Background()); len(got) != 4 {
		t.Fatalf("len = %d, want all 4 kept when estimate fits budget: %v", len(got), roles(got))
	}
}

// TestCompactElidesWhenEstimateClearlyExceedsBudget proves that without a
// provider measurement, a conversation whose character estimate clearly
// exceeds the budget IS elided. Waiting for a measurement that can never
// arrive (a call rejected for context overflow never produces usage) would
// paralyse the policy forever.
//
// TestCompactElidesWhenEstimateClearlyExceedsBudget 证明没有提供方测量时，字符估算
// 明显超出预算的对话会被省略。等待一个永不能到达的测量（因上下文溢出被拒的调用永
// 不产生 usage）会让策略永远瘫痪。
func TestCompactElidesWhenEstimateClearlyExceedsBudget(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 1})
	c.Append(user(t, "u1"), assistant(t, "a1"), user(t, "u2"), assistant(t, "a2"))
	c.Compact(context.Background())

	got := c.Context(context.Background())
	// Elision note + the newest round (u2, a2) = 3 messages.
	//
	// 省略说明 + 最新一轮（u2, a2）= 3 条消息。
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3 (note + newest round): %v", len(got), roles(got))
	}
	elided, over := c.Elision()
	if elided != 1 {
		t.Fatalf("elided = %d, want 1", elided)
	}
	if !over {
		t.Fatal("overBudget must be true when even the newest round barely fits")
	}
}

// TestTokenBudgetTakesPrecedenceOverRoundBudget proves the two settings do not
// silently fight: when a token budget is configured it governs, because it is
// the measurement-based one.
//
// TestTokenBudgetTakesPrecedenceOverRoundBudget 证明两个设置不会悄悄打架：配置了
// token 预算时以它为准，因为它是基于实测的那个。
func TestTokenBudgetTakesPrecedenceOverRoundBudget(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 100, RoundBudget: 1})
	c.Append(user(t, "u1"), usageMsg(10), user(t, "u2"), usageMsg(20))
	c.Compact(context.Background())

	if got := withoutNote(c.Context(context.Background())); len(got) != 4 {
		t.Fatalf("len = %d, want all 4 under the token budget despite RoundBudget=1: %v", len(got), roles(got))
	}
}

// TestElisionStateIsReadableFromOutside proves the window reports what it did
// to the context, not just the result. Dropping rounds is invisible in the
// message list — the transcript is intact by design — so a caller that wants to
// tell the reader "older rounds were elided" has no way to find out unless the
// policy says so itself.
//
// TestElisionStateIsReadableFromOutside 证明窗口报告它对上下文做了什么，而不只是
// 结果。丢弃轮次在消息列表里是不可见的——轨迹按设计保持完整——故调用方想让读者知道
// 「旧轮次已被省略」时无从得知，除非策略自己说出来。
func TestElisionStateIsReadableFromOutside(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 1000})
	c.Append(user(t, strings.Repeat("x", 20000)), usageMsg(5000), user(t, "newest"), usageMsg(5000))

	if got, _ := c.Elision(); got != 0 {
		t.Fatalf("Elided() = %d before any compaction, want 0", got)
	}

	c.Compact(context.Background())

	elided, over := c.Elision()
	if elided != 1 {
		t.Fatalf("Elided() = %d, want 1 round dropped", elided)
	}
	if over {
		t.Fatal("Elision() reported over budget, but dropping the older round was enough")
	}
}

// TestCompactionSummaryReplacesTheDroppedRounds proves the policy keeps the
// information it drops. Eliding alone withholds older rounds and leaves only a
// note saying how many; a checkpoint summary instead carries what they said, so
// the model can continue the work rather than only knowing that something was
// removed.
//
// TestCompactionSummaryReplacesTheDroppedRounds 证明策略保留了它所丢弃的信息。仅
// 省略只是扣下更早的轮次并留一条说明说有多少；检查点摘要则携带它们说了什么，故模型
// 能继续工作，而非只知道有东西被移除了。
func TestCompactionSummaryReplacesTheDroppedRounds(t *testing.T) {
	var got []*model.Message
	c := NewWindow(Settings{
		TokenBudget: 1000,
		Summarize: func(messages []*model.Message, _ string) (string, error) {
			got = messages
			return "## Goal\nship the terminal", nil
		},
	})
	c.Append(user(t, strings.Repeat("x", 20000)), usageMsg(5000), user(t, "newest"), usageMsg(5000))
	c.Compact(context.Background())

	if len(got) == 0 {
		t.Fatal("the summarizer was never called; the dropped rounds were withheld instead of summarized")
	}
	// The summarized set is exactly what stopped being sent whole.
	//
	// 被摘要的集合正是那些不再被完整发送的消息。
	if got[0].Content != strings.Repeat("x", 20000) {
		t.Fatalf("summarizer received %q, want the dropped round's prompt", got[0].Content[:20])
	}

	summary := c.Compaction()
	if summary == nil {
		t.Fatal("no checkpoint was stored; a restart would lose what the summary said")
	}
	if summary.FirstKept != c.kept {
		t.Fatalf("checkpoint FirstKept = %d, want the new boundary %d", summary.FirstKept, c.kept)
	}

	head := c.Context(context.Background())[0]
	if !strings.Contains(head.Content, "ship the terminal") {
		t.Fatalf("context head = %q, want the checkpoint summary the model must continue from", head.Content)
	}
	if strings.Contains(head.Content, "elided") {
		t.Fatal("the context still carries the bare elision note; the summary should have replaced it")
	}
}

// TestRestoredCheckpointSurvivesARestart proves a compaction taken before a
// restart still governs the context after it. Without this the summary is a
// per-process cache: the model would reopen a long session having forgotten
// everything the checkpoint recorded.
//
// TestRestoredCheckpointSurvivesARestart 证明重启前取的压缩在重启后仍支配上下文。少了
// 它，摘要就只是进程内缓存：模型重新打开长会话时会忘掉检查点记录的一切。
func TestRestoredCheckpointSurvivesARestart(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 1000})
	c.Append(user(t, "old-1"), usageMsg(10), user(t, "old-2"), usageMsg(10), user(t, "newest"), usageMsg(10))
	c.Restore(&Compaction{Summary: "## Goal\nrestored", FirstKept: 4})

	head := c.Context(context.Background())[0]
	if !strings.Contains(head.Content, "restored") {
		t.Fatalf("context head = %q, want the restored checkpoint", head.Content)
	}
	if got := len(c.Context(context.Background())); got != 3 {
		t.Fatalf("context has %d messages, want the summary plus the 2 kept: the boundary was not restored", got)
	}
}

// TestRestoreRefusesACheckpointPastTheTranscript proves a checkpoint naming a
// boundary the transcript cannot have is refused whole. Adopting one would send
// the summary while still sending the rounds it claims to replace, so the model
// would be told twice about the same conversation — once as a summary, once as
// the original messages.
//
// TestRestoreRefusesACheckpointPastTheTranscript 证明命名了轨迹不可能拥有的边界的检查
// 点被整体拒绝。采信它会一边发送摘要、一边仍发送它声称替换掉的轮次，于是模型对同一段
// 对话被告知两次——一次作为摘要，一次作为原始消息。
func TestRestoreRefusesACheckpointPastTheTranscript(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 1000})
	c.Append(user(t, "only"), usageMsg(10))
	c.Restore(&Compaction{Summary: "## Goal\nimpossible", FirstKept: 5})

	for _, m := range c.Context(context.Background()) {
		if strings.Contains(m.Content, "impossible") {
			t.Fatal("a checkpoint past the end of the transcript was adopted: its summary " +
				"reached the context although the rounds it describes are not here")
		}
	}
	if got := len(c.Context(context.Background())); got != 2 {
		t.Fatalf("context has %d messages, want only the two appended ones", got)
	}
}

// TestSummarizerFailureFallsBackToTheNote proves a failed summarization does not
// wedge the conversation. The transcript is intact either way, so the honest
// outcome is the plain elision note: the model is told less was sent, and the
// turn proceeds.
//
// TestSummarizerFailureFallsBackToTheNote 证明摘要失败不会卡住对话。两种情况下轨迹都
// 完整，故诚实的结果就是那条朴素省略说明：模型被告知发得更少，轮次继续。
func TestSummarizerFailureFallsBackToTheNote(t *testing.T) {
	c := NewWindow(Settings{
		TokenBudget: 1000,
		Summarize: func([]*model.Message, string) (string, error) {
			return "", errors.New("provider down")
		},
	})
	c.Append(user(t, strings.Repeat("x", 20000)), usageMsg(5000), user(t, "newest"), usageMsg(5000))
	c.Compact(context.Background())

	if c.Compaction() != nil {
		t.Fatal("a failed summary was stored as a checkpoint")
	}
	head := c.Context(context.Background())[0]
	if !strings.Contains(head.Content, "elided") {
		t.Fatalf("context head = %q, want the elision note as the fallback", head.Content)
	}
}

// TestOccupancyReportsTheMeasuredPromptAndItsCeiling proves the panel can state
// how full the context is: the provider's measured prompt size against the
// budget that actually governs it.
//
// TestOccupancyReportsTheMeasuredPromptAndItsCeiling 证明面板能说出上下文占用多少：
// 提供方实测的提示规模，对照真正约束它的预算。
func TestOccupancyReportsTheMeasuredPromptAndItsCeiling(t *testing.T) {
	win := NewWindow(Settings{TokenBudget: 1000})
	if tokens, budget := win.Occupancy(); tokens != 0 || budget != 1000 {
		t.Fatalf("before any report: tokens=%d budget=%d, want 0 1000", tokens, budget)
	}

	// A measured message: the whole prompt counts, cached part included,
	// because that is the size the context actually occupies.
	//
	// 一条实测消息：计入完整提示、含缓存部分，因为那才是上下文真正占用的规模。
	msg := model.NewAssistantMessage("hi")
	msg.Usage = &model.TokenUsage{
		PromptTokens:     200,
		CompletionTokens: 50,
		TotalTokens:      450,
		CacheReadTokens:  200,
	}
	win.Append(model.NewUserMessage("question"), msg)

	tokens, budget := win.Occupancy()
	if tokens != 400 {
		t.Fatalf("tokens = %d, want 400 (200 uncached + 200 cached)", tokens)
	}
	if budget != 1000 {
		t.Fatalf("budget = %d, want 1000", budget)
	}
}

// TestOccupancyReadsPersistedUsage proves occupancy survives a reload: the
// report is read from the persisted field, so a session restored from disk
// still knows how full its context is.
//
// TestOccupancyReadsPersistedUsage 证明占用信息熬过重载：报告读自持久化字段，故从
// 磁盘恢复的会话仍知道其上下文有多满。
func TestOccupancyReadsPersistedUsage(t *testing.T) {
	msg := model.NewAssistantMessage("hi")
	msg.Usage = &model.TokenUsage{PromptTokens: 300, TotalTokens: 340}
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var restored model.Message
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	win := NewWindow(Settings{TokenBudget: 1000})
	win.Append(model.NewUserMessage("q"), &restored)
	if tokens, _ := win.Occupancy(); tokens != 300 {
		t.Fatalf("tokens after reload = %d, want 300", tokens)
	}
}

// TestOccupancyWithoutAReportStaysUnknown proves an unreported context is not
// drawn as an empty one.
//
// TestOccupancyWithoutAReportStaysUnknown 证明未上报的上下文不会被画成空的。
func TestOccupancyWithoutAReportStaysUnknown(t *testing.T) {
	win := NewWindow(Settings{TokenBudget: 1000})
	win.Append(model.NewUserMessage("q"), model.NewAssistantMessage("a"))
	if tokens, _ := win.Occupancy(); tokens != 0 {
		t.Fatalf("tokens = %d, want 0 when nothing reported", tokens)
	}
}

// TestCompactReportsSummarizerFailure: a summarizer that fails must surface
// as an error from Compact. The transcript is intact and the context falls
// back to the elision note — the run is not wedged — but the loss is
// reported, never swallowed.
//
// 摘要器失败必须作为 Compact 的错误返回。轨迹完整，上下文回退到省略说明——运行不
// 卡住——但丢失被报告，绝不吞掉。
func TestCompactReportsSummarizerFailure(t *testing.T) {
	boom := errors.New("provider 429")
	c := NewWindow(Settings{
		RoundBudget: 1,
		Summarize:   func([]*model.Message, string) (string, error) { return "", boom },
	})
	c.Append(user(t, "u1"), assistant(t, "a1"), user(t, "u2"), assistant(t, "a2"))

	err := c.Compact(context.Background())
	if !errors.Is(err, boom) {
		t.Fatalf("Compact err = %v, want the summarizer's error", err)
	}
	got := c.Context(context.Background())
	if len(got) == 0 || !strings.Contains(got[0].Content, "elided") {
		t.Fatalf("context after a failed summary = %v, want the elision note", got)
	}
}

// TestCompactReportsEmptySummary: a summarizer that returns nothing is the
// same failure by another name.
//
// 摘要器返回空是同一种失败的另一种形态。
func TestCompactReportsEmptySummary(t *testing.T) {
	c := NewWindow(Settings{RoundBudget: 1, Summarize: func([]*model.Message, string) (string, error) { return "", nil }})
	c.Append(user(t, "u1"), assistant(t, "a1"), user(t, "u2"), assistant(t, "a2"))
	if err := c.Compact(context.Background()); err == nil {
		t.Fatal("Compact with an empty summary = nil, want an error")
	}
}

// TestCompactSucceedsWithoutSummarizer: no summarizer is a legitimate choice,
// not a failure — the elision note is then the whole policy.
//
// 没有摘要器是合法选择而非失败——省略说明就是全部策略。
func TestCompactSucceedsWithoutSummarizer(t *testing.T) {
	c := NewWindow(Settings{RoundBudget: 1})
	c.Append(user(t, "u1"), assistant(t, "a1"), user(t, "u2"), assistant(t, "a2"))
	if err := c.Compact(context.Background()); err != nil {
		t.Fatalf("Compact without a summarizer = %v, want nil", err)
	}
}

// TestCompactCountsCacheReadFromMeta: a usage carried only in Meta still
// reports cache activity, and the window must size the context by the full
// prompt — cached part included — exactly as it does for the Usage field.
// The uncached remainder alone would let a heavily cached context sit over
// budget without ever compacting.
//
// 只由 Meta 携带的用量同样上报缓存活动，window 必须按完整提示——含缓存部分——计算
// 上下文大小，与 Usage 字段一致。只算未缓存余量会让重度缓存的上下文长期超预算却
// 永不压缩。
func TestCompactCountsCacheReadFromMeta(t *testing.T) {
	c := NewWindow(Settings{TokenBudget: 100})
	c.Append(user(t, "u1"), metaUsageMsg(10, 90, 0)) // 10 uncached + 90 read = 100, at budget
	c.Compact(context.Background())
	if got := withoutNote(c.Context(context.Background())); len(got) != 2 {
		t.Fatalf("at budget: %v, want both messages kept", roles(got))
	}

	c.Append(user(t, "u2"), metaUsageMsg(60, 440, 0)) // 60 uncached + 440 read = 500, over
	c.Compact(context.Background())
	got := withoutNote(c.Context(context.Background()))
	if len(got) != 2 || got[0].Content != "u2" {
		t.Fatalf("after exceeding via cache: %v, want only the newest round", roles(got))
	}
}

// metaUsageMsg builds a message whose usage lives only in Meta, the way a
// streaming adapter reports it before the loop stamps the Usage field.
//
// metaUsageMsg 构造用量只在 Meta 里的消息——流式适配器在循环盖上 Usage 字段之前
// 的上报方式。
func metaUsageMsg(uncached, cacheRead, cacheWrite int) *model.Message {
	m := &model.Message{Role: model.RoleAssistant, Content: "answer"}
	m.Meta = map[string]any{model.MetaUsage: &model.TokenUsage{
		PromptTokens:     uncached,
		CompletionTokens: 10,
		TotalTokens:      uncached + cacheRead + cacheWrite + 10,
		CacheReadTokens:  cacheRead,
		CacheWriteTokens: cacheWrite,
	}}
	return m
}
