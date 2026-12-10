package window

import (
	"fmt"
	"strings"

	"github.com/go-gocel/gocel/model"
)

// Compaction and Summarizer are defined in gocel/session: the checkpoint type
// belongs to the durable record, not to the policy that creates it. This file
// keeps only the summarization helpers (prompts, serialization, request text)
// that the window policy uses to generate a checkpoint.

// CompactionSystemPrompt is the system prompt for the summarization call. It is
// exported so the layer that owns the model transport can issue the request,
// while its text stays here with the rest of the summarization policy.
//
// CompactionSystemPrompt 是摘要调用的系统提示。它被导出，使拥有模型传输的层能发出
// 请求，而其文本仍留在此处与其余摘要策略为伴。
func CompactionSystemPrompt() string { return compactionSystemPrompt }

// CompactionRequest renders the user message that asks for a checkpoint: the
// serialized rounds being dropped, the previous checkpoint if any, and the
// instruction. It is exported for the same reason as
// CompactionSystemPrompt — the request is policy, the call is transport.
//
// CompactionRequest 渲染请求检查点的用户消息：被丢弃的序列化轮次、已有的检查点
// （若有）以及指令。导出理由与 CompactionSystemPrompt 相同——请求是策略，调用是传输。
func CompactionRequest(dropped []*protocol.Message, previous string) string {
	return compactionRequestText(dropped, previous)
}

// planCompaction decides what a compaction at the current boundary would
// summarize and where the new boundary lands. It is separated from the decision
// to compact so the same plan can be inspected by tests and reused when the
// summary arrives.
//
// planCompaction 决定当前边界下压缩会摘要什么，以及新边界落在何处。它与「是否压缩」
// 的决定分开，使同一份计划可被测试检查，并在摘要到达时复用。
func (w *Window) planCompaction(cut int) (dropped []*protocol.Message, firstKept int) {
	if cut <= w.kept {
		return nil, 0
	}
	dropped = make([]*protocol.Message, 0, cut-w.kept)
	for _, m := range w.all[w.kept:cut] {
		if !sentToModel(m) {
			continue
		}
		dropped = append(dropped, m)
	}
	if len(dropped) == 0 {
		return nil, 0
	}
	return dropped, cut
}

// sentToModel reports whether a transcript message is part of what the model
// sees. Only the conversation is summarized: a system message is injected by the
// agent on every run and is not part of the history being replaced.
//
// sentToModel 报告某条轨迹消息是否属于模型所见内容。只有对话会被摘要：system 消息
// 由 agent 每轮注入，不属于被替换的历史。
func sentToModel(m *protocol.Message) bool {
	return m != nil && m.Role != protocol.RoleSystem
}

// compactionSystemPrompt mirrors pi's summarization preamble. The model is told
// not to continue the conversation, because the serialized history is wrapped as
// text and a model left to its own devices will answer it instead of describing
// it.
//
// compactionSystemPrompt 对应 pi 的摘要前言。模型被告知不要继续对话，因为序列化后的
// 历史以文本形式包裹，不加约束的模型会去回答它而不是描述它。
const compactionSystemPrompt = `You are a context summarization assistant. Your task is to read a conversation between a user and an AI assistant, then produce a structured summary following the exact format specified.

Do NOT continue the conversation. Do NOT respond to any questions in the conversation. ONLY output the structured summary.`

// compactionPrompt is pi's structured checkpoint template. The sections are
// fixed because the summary is read by another model that must be able to find
// the goal, the constraints and the next step without guessing where they are.
//
// compactionPrompt 是 pi 的结构化检查点模板。分节固定，因为摘要由另一个模型阅读，
// 它必须能直接找到目标、约束与下一步，而不必猜测它们在哪里。
const compactionPrompt = `The messages above are a conversation to summarize. Create a structured context checkpoint summary that another LLM will use to continue the work.

Use this EXACT format:

## Goal
[What is the user trying to accomplish? Can be multiple items if the session covers different tasks.]

## Constraints & Preferences
- [Any constraints, preferences, or requirements mentioned by user]
- [Or "(none)" if none were mentioned]

## Progress
### Done
- [x] [Completed tasks/changes]

### In Progress
- [ ] [Current work]

### Blocked
- [Issues preventing progress, if any]

## Key Decisions
- **[Decision]**: [Brief rationale]

## Next Steps
1. [Ordered list of what should happen next]

## Critical Context
- [Any data, examples, or references needed to continue]
- [Or "(none)" if not applicable]

Keep each section concise. Preserve exact file paths, function names, and error messages.`

// updateCompactionPrompt is pi's merge prompt, used when a checkpoint already
// exists. Without it a second compaction would summarize only the newest rounds
// and silently forget everything the first checkpoint recorded.
//
// updateCompactionPrompt 是 pi 的合并提示，在检查点已存在时使用。没有它，第二次压缩
// 只会摘要最新的轮次，并悄悄忘掉第一个检查点记录的一切。
const updateCompactionPrompt = `The messages above are NEW conversation messages to incorporate into the existing summary provided in <previous-summary> tags.

Update the existing structured summary with new information. RULES:
- PRESERVE all existing information from the previous summary
- ADD new progress, decisions, and context from the new messages
- UPDATE the Progress section: move items from "In Progress" to "Done" when completed
- UPDATE "Next Steps" based on what was accomplished
- Preserve exact file paths, function names, and error messages
- Keep each section concise

Use the EXACT format from the previous summary.`

// compactionRequestText builds the single user message the summarizer model
// receives: the serialized history wrapped in tags, the previous checkpoint when
// there is one, and the instruction. Wrapping the history in <conversation> is
// what keeps the model from treating it as a live turn.
//
// compactionRequestText 构造摘要模型收到的单条用户消息：以标签包裹的序列化历史、
// 已有的检查点（若有），以及指令。把历史包进 <conversation> 正是让模型不把它当成
// 活轮次的原因。
func compactionRequestText(dropped []*protocol.Message, previous string) string {
	var b strings.Builder
	b.WriteString("<conversation>\n")
	b.WriteString(serializeConversation(dropped))
	b.WriteString("\n</conversation>\n\n")
	if previous != "" {
		b.WriteString("<previous-summary>\n")
		b.WriteString(previous)
		b.WriteString("\n</previous-summary>\n\n")
		b.WriteString(updateCompactionPrompt)
		return b.String()
	}
	b.WriteString(compactionPrompt)
	return b.String()
}

// toolResultMaxChars bounds a tool result in the serialized history. A single
// large tool output can dwarf the conversation it belongs to, so the request
// meant to shrink the context would instead grow it.
//
// toolResultMaxChars 限定序列化历史中一个工具结果的长度。单个巨大的工具输出可以
// 远超它所属的对话，于是本用于缩小上下文的请求反而会把它撑大。
const toolResultMaxChars = 2000

// serializeConversation renders messages as labelled text for the summarizer,
// mirroring pi: thinking is omitted, tool calls are shown by name and arguments,
// and tool results are truncated. Visible text, tool calls and tool results
// record what happened; reasoning does not.
//
// serializeConversation 把消息渲染为带标签的文本供摘要器阅读，对应 pi：省略思考，
// 工具调用按其名与参数展示，工具结果被截断。可见文本、工具调用与工具结果记录了发生
// 了什么；推理则不然。
func serializeConversation(msgs []*protocol.Message) string {
	parts := make([]string, 0, len(msgs))
	for _, m := range msgs {
		if m == nil {
			continue
		}
		switch m.Role {
		case protocol.RoleUser:
			if text := messageText(m); text != "" {
				parts = append(parts, "[User]: "+text)
			}
		case protocol.RoleAssistant:
			if text := messageText(m); text != "" {
				parts = append(parts, "[Assistant]: "+text)
			}
			if calls := callText(m); calls != "" {
				parts = append(parts, "[Assistant tool calls]: "+calls)
			}
		case protocol.RoleTool:
			if text := messageText(m); text != "" {
				parts = append(parts, "[Tool result]: "+truncateText(text, toolResultMaxChars))
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

// messageText is the visible text of a message, preferring the multi-part form
// when present because that is where a streamed answer lands.
//
// messageText 是消息的可见文本；有多段形式时优先用它，因为流式作答落在那里。
func messageText(m *protocol.Message) string {
	if len(m.ContentParts) > 0 {
		var b strings.Builder
		for _, p := range m.ContentParts {
			if p.Type == protocol.ContentTypeText {
				b.WriteString(p.Text)
			}
		}
		if s := b.String(); s != "" {
			return s
		}
	}
	return m.Content
}

// callText renders tool calls as name(arg=value, ...) so the summary records
// what was attempted even though the arguments are not otherwise visible.
//
// callText 把工具调用渲染为 name(arg=value, ...)，使摘要记录下尝试过什么，即便
// 参数本来并不可见。
func callText(m *protocol.Message) string {
	if len(m.ToolCalls) == 0 {
		return ""
	}
	calls := make([]string, 0, len(m.ToolCalls))
	for _, c := range m.ToolCalls {
		calls = append(calls, fmt.Sprintf("%s(%s)", c.Function.Name, c.Function.Arguments))
	}
	return strings.Join(calls, "; ")
}

// truncateText keeps the beginning and says how much was cut, so the model can
// tell a short result from a clipped one.
//
// truncateText 保留开头并说明截去了多少，使模型能区分短结果与被裁剪的结果。
func truncateText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return fmt.Sprintf("%s\n\n[... %d more characters truncated]", s[:max], len(s)-max)
}

// Compaction is a durable checkpoint that stands in for the rounds it
// replaced. It is the compression vocabulary: what was summarized, how much
// was kept, and how large the context was before.
//
// Compaction 是替代被替换轮次的持久检查点。它属于压缩词汇：摘要了什么、保留了多少、
// 压缩前的上下文有多大。
type Compaction struct {
	Summary      string `json:"summary"`
	FirstKept    int    `json:"first_kept"`
	TokensBefore int    `json:"tokens_before,omitempty"`
}

// Summarizer turns the rounds being dropped into a checkpoint summary.
// Summarizer 把被丢弃的轮次转成检查点摘要。
type Summarizer func(messages []*model.Message, previous string) (string, error)
