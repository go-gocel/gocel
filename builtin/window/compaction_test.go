package window

import (
	"strings"
	"testing"

	"github.com/go-gocel/gocel/protocol"
)

// TestCompactionRequestWrapsHistoryAsText proves the history is handed over as
// enclosed text rather than as conversation turns. A model given the rounds as
// real messages would answer them instead of describing them.
//
// TestCompactionRequestWrapsHistoryAsText 证明历史以被包裹的文本形式交付，而非作为
// 对话轮次。把轮次当作真实消息交给模型，它会去回答而非描述。
func TestCompactionRequestWrapsHistoryAsText(t *testing.T) {
	msgs := []*protocol.Message{
		protocol.NewUserMessage("build the terminal"),
		{Role: protocol.RoleAssistant, Content: "on it"},
	}
	text := CompactionRequest(msgs, "")

	if !strings.HasPrefix(text, "<conversation>\n") || !strings.Contains(text, "</conversation>") {
		t.Fatalf("request is not wrapped as conversation text: %.80q", text)
	}
	if !strings.Contains(text, "[User]: build the terminal") || !strings.Contains(text, "[Assistant]: on it") {
		t.Fatal("the request does not carry the history it must summarize")
	}
	if strings.Contains(text, "<previous-summary>") {
		t.Fatal("a first compaction was given a previous-summary block")
	}
	if !strings.Contains(text, "## Goal") || !strings.Contains(text, "## Next Steps") {
		t.Fatal("the request omits the fixed checkpoint format")
	}
}

// TestCompactionRequestUpdatesAnExistingCheckpoint proves a second compaction
// merges instead of restarting. Without the previous summary the model would
// describe only the newest rounds and forget everything the first checkpoint
// recorded.
//
// TestCompactionRequestUpdatesAnExistingCheckpoint 证明第二次压缩是合并而非重来。缺少
// 上一个摘要，模型只会描述最新的轮次，并忘掉第一个检查点记录的一切。
func TestCompactionRequestUpdatesAnExistingCheckpoint(t *testing.T) {
	text := CompactionRequest([]*protocol.Message{protocol.NewUserMessage("more")}, "## Goal\nearlier goal")

	if !strings.Contains(text, "<previous-summary>\n## Goal\nearlier goal\n</previous-summary>") {
		t.Fatalf("request does not carry the previous checkpoint: %.120q", text)
	}
	if !strings.Contains(text, "PRESERVE all existing information") {
		t.Fatal("request does not ask the model to preserve the previous summary")
	}
}

// TestSerializedHistoryOmitsReasoning proves thinking is left out. Replayed
// reasoning is often not part of the live context, so including it can make the
// request meant to shrink the context larger than what it summarizes.
//
// TestSerializedHistoryOmitsReasoning 证明思考被排除。回放的推理常不在活上下文中，
// 纳入它会让本用于缩小上下文的请求大于它所摘要的内容。
func TestSerializedHistoryOmitsReasoning(t *testing.T) {
	got := serializeConversation([]*protocol.Message{
		{Role: protocol.RoleAssistant, Content: "answer", ReasoningContent: "secret chain of thought"},
	})
	if strings.Contains(got, "secret chain of thought") {
		t.Fatalf("serialized history leaked reasoning: %q", got)
	}
	if !strings.Contains(got, "answer") {
		t.Fatal("serialized history dropped the visible answer")
	}
}

// TestSerializedToolResultIsTruncated proves one huge tool output cannot dwarf
// the request that is supposed to shrink the context.
//
// TestSerializedToolResultIsTruncated 证明单个巨大的工具输出不能压倒本应缩小上下文的
// 请求。
func TestSerializedToolResultIsTruncated(t *testing.T) {
	big := strings.Repeat("y", toolResultMaxChars+500)
	got := serializeConversation([]*protocol.Message{{Role: protocol.RoleTool, Content: big}})

	if len(got) > toolResultMaxChars+200 {
		t.Fatalf("serialized tool result is %d chars, want it truncated near %d", len(got), toolResultMaxChars)
	}
	if !strings.Contains(got, "500 more characters truncated") {
		t.Fatal("truncation marker missing; the model cannot tell the result was clipped")
	}
}

// TestSerializedToolCallsAreRecorded proves what was attempted survives into the
// summary even though the arguments are not otherwise visible.
//
// TestSerializedToolCallsAreRecorded 证明尝试过什么会留存进摘要，即便参数本来并不
// 可见。
func TestSerializedToolCallsAreRecorded(t *testing.T) {
	got := serializeConversation([]*protocol.Message{{
		Role: protocol.RoleAssistant,
		ToolCalls: []protocol.Call{
			{Function: protocol.ToolCallFunction{Name: "read", Arguments: `{"path":"a.go"}`}},
		},
	}})
	if !strings.Contains(got, `[Assistant tool calls]: read({"path":"a.go"})`) {
		t.Fatalf("serialized history dropped the tool call: %q", got)
	}
}
