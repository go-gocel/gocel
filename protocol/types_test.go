package protocol_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/protocol"
)

func TestRoleConstants(t *testing.T) {
	t.Run("values", func(t *testing.T) {
		if protocol.RoleSystem != "system" {
			t.Fatalf("RoleSystem = %q, want %q", protocol.RoleSystem, "system")
		}
		if protocol.RoleUser != "user" {
			t.Fatalf("RoleUser = %q, want %q", protocol.RoleUser, "user")
		}
		if protocol.RoleAssistant != "assistant" {
			t.Fatalf("RoleAssistant = %q, want %q", protocol.RoleAssistant, "assistant")
		}
		if protocol.RoleTool != "tool" {
			t.Fatalf("RoleTool = %q, want %q", protocol.RoleTool, "tool")
		}
	})
}

func TestNewSystemMessage(t *testing.T) {
	m := protocol.NewSystemMessage("be helpful")
	if m.Role != protocol.RoleSystem {
		t.Fatalf("Role = %q, want %q", m.Role, protocol.RoleSystem)
	}
	if m.Content != "be helpful" {
		t.Fatalf("Content = %q, want %q", m.Content, "be helpful")
	}
}

func TestNewUserMessage(t *testing.T) {
	m := protocol.NewUserMessage("hello")
	if m.Role != protocol.RoleUser {
		t.Fatalf("Role = %q, want %q", m.Role, protocol.RoleUser)
	}
	if m.Content != "hello" {
		t.Fatalf("Content = %q, want %q", m.Content, "hello")
	}
}

func TestNewAssistantMessage(t *testing.T) {
	m := protocol.NewAssistantMessage("hi there")
	if m.Role != protocol.RoleAssistant {
		t.Fatalf("Role = %q, want %q", m.Role, protocol.RoleAssistant)
	}
	if m.Content != "hi there" {
		t.Fatalf("Content = %q, want %q", m.Content, "hi there")
	}
}

func TestNewToolMessage(t *testing.T) {
	m := protocol.NewToolMessage("result", "call_1", "get_weather")
	if m.Role != protocol.RoleTool {
		t.Fatalf("Role = %q, want %q", m.Role, protocol.RoleTool)
	}
	if m.Content != "result" {
		t.Fatalf("Content = %q, want %q", m.Content, "result")
	}
	if m.ToolCallID != "call_1" {
		t.Fatalf("ToolCallID = %q, want %q", m.ToolCallID, "call_1")
	}
	if m.ToolName != "get_weather" {
		t.Fatalf("ToolName = %q, want %q", m.ToolName, "get_weather")
	}
}

func TestMessageFields(t *testing.T) {
	idx := 0
	m := &protocol.Message{
		Role:             protocol.RoleAssistant,
		Content:          "content",
		ReasoningContent: "thinking",
		ToolCalls: []protocol.Call{{
			ID:   "call_1",
			Type: "function",
			Function: protocol.ToolCallFunction{
				Name:      "get_weather",
				Arguments: `{"city":"NYC"}`,
			},
			Index: &idx,
		}},
		ToolCallID: "call_1",
		ToolName:   "get_weather",
		Meta:       map[string]any{"key": "val"},
	}
	if string(m.Role) != "assistant" {
		t.Fatal("bad role")
	}
	if m.Content != "content" {
		t.Fatal("bad content")
	}
	if m.ReasoningContent != "thinking" {
		t.Fatal("bad reasoning_content")
	}
	if len(m.ToolCalls) != 1 {
		t.Fatal("bad tool_calls")
	}
	if m.ToolCalls[0].ID != "call_1" || m.ToolCalls[0].Type != "function" {
		t.Fatal("bad toolcall")
	}
	if m.ToolCalls[0].Function.Name != "get_weather" {
		t.Fatal("bad function name")
	}
	if m.ToolCalls[0].Function.Arguments != `{"city":"NYC"}` {
		t.Fatal("bad function args")
	}
	if *m.ToolCalls[0].Index != 0 {
		t.Fatal("bad index")
	}
	if m.Meta["key"] != "val" {
		t.Fatal("bad meta")
	}
}

func TestTokenUsage(t *testing.T) {
	u := protocol.TokenUsage{PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30}
	if u.PromptTokens != 10 || u.CompletionTokens != 20 || u.TotalTokens != 30 {
		t.Fatal("TokenUsage fields mismatch")
	}
}

func TestSessionID(t *testing.T) {
	id1 := protocol.SessionID()
	id2 := protocol.SessionID()
	if !strings.HasPrefix(id1, "sess_") {
		t.Fatalf("SessionID %q does not start with sess_", id1)
	}
	if !strings.HasPrefix(id2, "sess_") {
		t.Fatalf("SessionID %q does not start with sess_", id2)
	}
	if id1 == id2 {
		t.Fatal("SessionIDs should be unique")
	}
}

func TestInvocationID(t *testing.T) {
	id1 := protocol.NewInvocationID()
	id2 := protocol.NewInvocationID()
	if !strings.HasPrefix(id1, "inv_") {
		t.Fatalf("NewInvocationID %q does not start with inv_", id1)
	}
	if id1 == id2 {
		t.Fatal("invocation IDs should be unique")
	}
}

func TestCloneMessage(t *testing.T) {
	t.Run("nil returns nil", func(t *testing.T) {
		if protocol.CloneMessage(nil) != nil {
			t.Fatal("expected nil")
		}
	})

	t.Run("deep copy", func(t *testing.T) {
		idx := 0
		orig := &protocol.Message{
			Role:             protocol.RoleAssistant,
			Content:          "hello",
			ReasoningContent: "thinking",
			ToolCalls: []protocol.Call{{
				ID: "tc1",
				Function: protocol.ToolCallFunction{
					Name:      "fn",
					Arguments: "{}",
				},
				Index: &idx,
			}},
			ToolCallID: "tc1",
			ToolName:   "fn",
			Meta:       map[string]any{"k": "v"},
		}
		clone := protocol.CloneMessage(orig)

		if clone.Role != orig.Role || clone.Content != orig.Content {
			t.Fatal("fields mismatch")
		}
		orig.Content = "modified"
		if clone.Content == orig.Content {
			t.Fatal("clone should be independent")
		}
		orig.Meta["k"] = "v2"
		if clone.Meta["k"] != "v" {
			t.Fatal("meta should be independent")
		}
		if &clone.ToolCalls[0] == &orig.ToolCalls[0] {
			t.Fatal("ToolCalls should be independent")
		}
	})
}

func TestCloneMessages(t *testing.T) {
	t.Run("nil returns nil", func(t *testing.T) {
		if protocol.CloneMessages(nil) != nil {
			t.Fatal("expected nil")
		}
	})

	t.Run("empty slice", func(t *testing.T) {
		result := protocol.CloneMessages([]*protocol.Message{})
		if len(result) != 0 {
			t.Fatal("expected empty")
		}
	})

	t.Run("deep copy slice", func(t *testing.T) {
		msgs := []*protocol.Message{
			protocol.NewUserMessage("hi"),
			protocol.NewAssistantMessage("bye"),
		}
		clone := protocol.CloneMessages(msgs)
		if len(clone) != 2 {
			t.Fatal("length mismatch")
		}
		if clone[0].Content != "hi" || clone[1].Content != "bye" {
			t.Fatal("content mismatch")
		}
		msgs[0].Content = "changed"
		if clone[0].Content == "changed" {
			t.Fatal("clone should be independent")
		}
	})
}

func TestEstimateTokens(t *testing.T) {
	t.Run("nil slice", func(t *testing.T) {
		if protocol.EstimateTokens(nil) != 0 {
			t.Fatal("expected 0")
		}
	})

	t.Run("empty slice", func(t *testing.T) {
		if protocol.EstimateTokens([]*protocol.Message{}) != 0 {
			t.Fatal("expected 0")
		}
	})

	t.Run("text messages", func(t *testing.T) {
		msgs := []*protocol.Message{
			protocol.NewSystemMessage("you are helpful"),
			protocol.NewUserMessage("hello world"),
		}
		tokens := protocol.EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("nil message in slice", func(t *testing.T) {
		msgs := []*protocol.Message{nil, protocol.NewUserMessage("test")}
		tokens := protocol.EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("with tool calls", func(t *testing.T) {
		msgs := []*protocol.Message{{
			Role: protocol.RoleAssistant,
			ToolCalls: []protocol.Call{{
				Function: protocol.ToolCallFunction{Name: "get_weather", Arguments: `{"city":"NYC"}`},
			}},
		}}
		tokens := protocol.EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("with reasoning content", func(t *testing.T) {
		msgs := []*protocol.Message{{
			Role:             protocol.RoleAssistant,
			Content:          "answer",
			ReasoningContent: "deep thinking here",
		}}
		tokens := protocol.EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})
}

func TestFrameKindConstants(t *testing.T) {
	if protocol.FrameOutput != 0 {
		t.Fatal("FrameOutput should be 0")
	}
	if protocol.FrameMark != 1 {
		t.Fatal("FrameMark should be 1")
	}
}

func TestMarkKindConstants(t *testing.T) {
	if protocol.MarkToolCall != "tool_call" {
		t.Fatal("MarkToolCall mismatch")
	}
	if protocol.MarkToolResult != "tool_result" {
		t.Fatal("MarkToolResult mismatch")
	}
	if protocol.MarkInterrupt != "interrupt" {
		t.Fatal("MarkInterrupt mismatch")
	}
	if protocol.MarkNotice != "notice" {
		t.Fatal("MarkNotice mismatch")
	}
}

func TestOutputStyleConstants(t *testing.T) {
	if protocol.StyleText != "text" {
		t.Fatal("StyleText mismatch")
	}
	if protocol.StyleReasoning != "reasoning" {
		t.Fatal("StyleReasoning mismatch")
	}
	if protocol.StyleToolOutput != "tool_output" {
		t.Fatal("StyleToolOutput mismatch")
	}
}

func TestOutputFrame(t *testing.T) {
	e := protocol.OutputFrame("hello")
	if e.Kind != protocol.FrameOutput {
		t.Fatal("expected FrameOutput")
	}
	if e.Content != "hello" {
		t.Fatal("content mismatch")
	}
	if e.Style != protocol.StyleText {
		t.Fatal("default style should be StyleText")
	}
}

func TestStyledOutputFrame(t *testing.T) {
	e := protocol.StyledOutputFrame("thinking", protocol.StyleReasoning)
	if e.Kind != protocol.FrameOutput || e.Style != protocol.StyleReasoning {
		t.Fatal("expected reasoning output frame")
	}
	if e.Content != "thinking" {
		t.Fatal("content mismatch")
	}
}

func TestTokenFrame(t *testing.T) {
	e := protocol.TokenFrame("hello")
	if e.Kind != protocol.FrameOutput {
		t.Fatal("expected FrameOutput")
	}
	if e.Content != "hello" || e.Style != protocol.StyleText {
		t.Fatal("token frame content/style mismatch")
	}
}

func TestReasoningFrame(t *testing.T) {
	e := protocol.ReasoningFrame("thinking")
	if e.Kind != protocol.FrameOutput {
		t.Fatal("expected FrameOutput")
	}
	if e.Content != "thinking" || e.Style != protocol.StyleReasoning {
		t.Fatal("reasoning frame content/style mismatch")
	}
}

func TestToolCallFrame(t *testing.T) {
	e := protocol.ToolCallFrame("get_weather", `{"city":"NYC"}`, "call_abc")
	if e.Kind != protocol.FrameMark || e.Mark != protocol.MarkToolCall {
		t.Fatal("expected MarkToolCall frame")
	}
	if e.ToolName != "get_weather" {
		t.Fatal("tool name mismatch")
	}
	if e.ToolArgs != `{"city":"NYC"}` {
		t.Fatal("tool args mismatch")
	}
	if e.ToolCallID != "call_abc" {
		t.Fatal("tool call id mismatch")
	}
}

func TestToolResultFrame(t *testing.T) {
	e := protocol.ToolResultFrame("get_weather", "sunny", "call_abc")
	if e.Kind != protocol.FrameMark || e.Mark != protocol.MarkToolResult {
		t.Fatal("expected MarkToolResult frame")
	}
	if e.ToolName != "get_weather" {
		t.Fatal("tool name mismatch")
	}
	if e.Content != "sunny" {
		t.Fatal("content mismatch")
	}
	if e.ToolCallID != "call_abc" {
		t.Fatal("tool call id mismatch")
	}
}

func TestInterruptFrame(t *testing.T) {
	e := protocol.InterruptFrame("req-1")
	if e.Kind != protocol.FrameMark || e.Mark != protocol.MarkInterrupt {
		t.Fatal("expected MarkInterrupt frame")
	}
	if e.RequestID != "req-1" {
		t.Fatal("request id mismatch")
	}
}

func TestStateFrame(t *testing.T) {
	e := protocol.StateFrame()
	if e.Kind != protocol.FrameMark || e.Mark != protocol.MarkState {
		t.Fatal("expected MarkState frame")
	}
}

func TestParseResultStruct(t *testing.T) {
	pr := &protocol.ParseResult{Raw: "raw", Value: "val", Error: nil}
	if pr.Raw != "raw" || pr.Value != "val" || pr.Error != nil {
		t.Fatal("ParseResult fields mismatch")
	}
}

func TestAgentInput(t *testing.T) {
	in := &protocol.AgentInput{
		Messages:     []*protocol.Message{protocol.NewUserMessage("hi")},
		SystemPrompt: "be helpful",
		StreamMode:   true,
		MaxSteps:     10,
		Meta:         map[string]any{"k": "v"},
	}
	if len(in.Messages) != 1 {
		t.Fatal("messages mismatch")
	}
	if in.SystemPrompt != "be helpful" {
		t.Fatal("system prompt mismatch")
	}
	if !in.StreamMode {
		t.Fatal("expected streaming mode enabled")
	}
	if in.MaxSteps != 10 {
		t.Fatal("max steps mismatch")
	}
}

func TestContentTypeConstants(t *testing.T) {
	if protocol.ContentTypeText != "text" {
		t.Fatal("ContentTypeText mismatch")
	}
	if protocol.ContentTypeImageURL != "image_url" {
		t.Fatal("ContentTypeImageURL mismatch")
	}
	if protocol.ContentTypeImageData != "image_data" {
		t.Fatal("ContentTypeImageData mismatch")
	}
	if protocol.ContentTypeAudioData != "audio_data" {
		t.Fatal("ContentTypeAudioData mismatch")
	}
	if protocol.ContentTypeVideoData != "video_data" {
		t.Fatal("ContentTypeVideoData mismatch")
	}
	if protocol.ContentTypeFileData != "file_data" {
		t.Fatal("ContentTypeFileData mismatch")
	}
}

func TestNewTextPart(t *testing.T) {
	p := protocol.NewTextPart("hello")
	if p.Type != protocol.ContentTypeText || p.Text != "hello" {
		t.Fatal("TextPart mismatch")
	}
}

func TestNewImageURLPart(t *testing.T) {
	p := protocol.NewImageURLPart("https://example.com/img.png")
	if p.Type != protocol.ContentTypeImageURL || p.ImageURL != "https://example.com/img.png" {
		t.Fatal("ImageURLPart mismatch")
	}
}

func TestNewImageDataPart(t *testing.T) {
	p := protocol.NewImageDataPart("base64data", "image/png", "high")
	if p.Type != protocol.ContentTypeImageData {
		t.Fatal("type mismatch")
	}
	if p.ImageData == nil {
		t.Fatal("expected ImageData")
	}
	if p.ImageData.Data != "base64data" || p.ImageData.MIMEType != "image/png" || p.ImageData.Detail != "high" {
		t.Fatal("ImageData fields mismatch")
	}
}

func TestNewAudioDataPart(t *testing.T) {
	p := protocol.NewAudioDataPart("audiodata", "audio/mpeg")
	if p.Type != protocol.ContentTypeAudioData {
		t.Fatal("type mismatch")
	}
	if p.AudioData == nil {
		t.Fatal("expected AudioData")
	}
	if p.AudioData.Data != "audiodata" || p.AudioData.MIMEType != "audio/mpeg" {
		t.Fatal("AudioData fields mismatch")
	}
}

func TestNewVideoDataPart(t *testing.T) {
	p := protocol.NewVideoDataPart("videodata", "video/mp4")
	if p.Type != protocol.ContentTypeVideoData {
		t.Fatal("type mismatch")
	}
	if p.VideoData == nil {
		t.Fatal("expected VideoData")
	}
	if p.VideoData.Data != "videodata" || p.VideoData.MIMEType != "video/mp4" {
		t.Fatal("VideoData fields mismatch")
	}
}

func TestNewFileDataPart(t *testing.T) {
	p := protocol.NewFileDataPart("filedata", "application/pdf", "doc.pdf")
	if p.Type != protocol.ContentTypeFileData {
		t.Fatal("type mismatch")
	}
	if p.FileData == nil {
		t.Fatal("expected FileData")
	}
	if p.FileData.Data != "filedata" || p.FileData.MIMEType != "application/pdf" || p.FileData.Name != "doc.pdf" {
		t.Fatal("FileData fields mismatch")
	}
}

func TestNewUserMultimodalMessage(t *testing.T) {
	p1 := protocol.NewTextPart("describe this")
	p2 := protocol.NewImageURLPart("https://example.com/img.png")
	m := protocol.NewUserMultimodalMessage(p1, p2)
	if m.Role != protocol.RoleUser {
		t.Fatal("expected RoleUser")
	}
	if len(m.ContentParts) != 2 {
		t.Fatal("expected 2 content parts")
	}
	if m.ContentParts[0].Type != protocol.ContentTypeText {
		t.Fatal("first part should be text")
	}
}

func TestNewSystemMultimodalMessage(t *testing.T) {
	p := protocol.NewTextPart("system instruction")
	m := protocol.NewSystemMultimodalMessage(p)
	if m.Role != protocol.RoleSystem {
		t.Fatal("expected RoleSystem")
	}
	if len(m.ContentParts) != 1 {
		t.Fatal("expected 1 content part")
	}
}

func TestHasMultimodalContent(t *testing.T) {
	t.Run("nil message", func(t *testing.T) {
		if (*protocol.Message)(nil).HasMultimodalContent() {
			t.Fatal("expected false for nil")
		}
	})

	t.Run("no parts", func(t *testing.T) {
		m := protocol.NewUserMessage("text")
		if m.HasMultimodalContent() {
			t.Fatal("expected false")
		}
	})

	t.Run("text only parts", func(t *testing.T) {
		m := protocol.NewUserMultimodalMessage(protocol.NewTextPart("hello"))
		if m.HasMultimodalContent() {
			t.Fatal("expected false for text-only parts")
		}
	})

	t.Run("non-text parts", func(t *testing.T) {
		m := protocol.NewUserMultimodalMessage(
			protocol.NewTextPart("desc"),
			protocol.NewImageURLPart("url"),
		)
		if !m.HasMultimodalContent() {
			t.Fatal("expected true")
		}
	})
}

func TestIsMultimodal(t *testing.T) {
	t.Run("nil message", func(t *testing.T) {
		if (*protocol.Message)(nil).IsMultimodal() {
			t.Fatal("expected false for nil")
		}
	})

	t.Run("no parts", func(t *testing.T) {
		m := protocol.NewUserMessage("text")
		if m.IsMultimodal() {
			t.Fatal("expected false")
		}
	})

	t.Run("has parts", func(t *testing.T) {
		m := protocol.NewUserMultimodalMessage(protocol.NewTextPart("hello"))
		if !m.IsMultimodal() {
			t.Fatal("expected true")
		}
	})
}

func TestImageContent(t *testing.T) {
	ic := &protocol.ImageContent{Data: "data", MIMEType: "image/png", Detail: "low"}
	if ic.Data != "data" || ic.MIMEType != "image/png" || ic.Detail != "low" {
		t.Fatal("ImageContent fields mismatch")
	}
}

func TestMediaContent(t *testing.T) {
	mc := &protocol.MediaContent{Data: "data", MIMEType: "audio/mpeg"}
	if mc.Data != "data" || mc.MIMEType != "audio/mpeg" {
		t.Fatal("MediaContent fields mismatch")
	}
}

func TestFileContent(t *testing.T) {
	fc := &protocol.FileContent{Data: "data", MIMEType: "application/pdf", Name: "doc.pdf"}
	if fc.Data != "data" || fc.MIMEType != "application/pdf" || fc.Name != "doc.pdf" {
		t.Fatal("FileContent fields mismatch")
	}
}

func TestEstimateTokensWithContentParts(t *testing.T) {
	t.Run("image URL part", func(t *testing.T) {
		msgs := []*protocol.Message{{
			Role: protocol.RoleUser,
			ContentParts: []protocol.ContentPart{
				protocol.NewImageURLPart("https://example.com/long-image-url.jpg"),
			},
		}}
		tokens := protocol.EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("image data part", func(t *testing.T) {
		msgs := []*protocol.Message{{
			Role: protocol.RoleUser,
			ContentParts: []protocol.ContentPart{
				protocol.NewImageDataPart("base64datahere", "image/png", "auto"),
			},
		}}
		tokens := protocol.EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("unknown content type part", func(t *testing.T) {
		msgs := []*protocol.Message{{
			Role: protocol.RoleUser,
			ContentParts: []protocol.ContentPart{
				{Type: "unknown_type"},
			},
		}}
		tokens := protocol.EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count for unknown type")
		}
	})
}

func TestFrameFields(t *testing.T) {
	e := &protocol.Frame{
		Kind:     protocol.FrameOutput,
		Style:    protocol.StyleText,
		Content:  "hello",
		ToolName: "tool",
		ToolArgs: "{}",
		Error:    errors.New("err"),
		Meta:     map[string]any{"k": "v"},
		RunPath:  "root/agent",
	}
	if e.Kind != protocol.FrameOutput || e.Content != "hello" {
		t.Fatal("basic fields mismatch")
	}
	if e.ToolName != "tool" || e.ToolArgs != "{}" {
		t.Fatal("tool fields mismatch")
	}
	if e.Error == nil || e.Error.Error() != "err" {
		t.Fatal("error mismatch")
	}
	if e.Meta["k"] != "v" {
		t.Fatal("meta mismatch")
	}
	if e.RunPath != "root/agent" {
		t.Fatal("run path mismatch")
	}
}

// TestCacheHitRateIsDerivedFromThePrompt proves the rate is cache reads over
// the whole prompt, matching the denominator pi uses.
//
// TestCacheHitRateIsDerivedFromThePrompt 证明命中率是缓存读除以完整提示，与 pi 所用
// 的分母一致。
func TestCacheHitRateIsDerivedFromThePrompt(t *testing.T) {
	u := &protocol.TokenUsage{PromptTokens: 25, CacheReadTokens: 75}
	if rate, ok := u.CacheHitRate(); !ok || rate != 0.75 {
		t.Fatalf("rate = %v ok=%v, want 0.75 true", rate, ok)
	}
	if got := u.PromptTotal(); got != 100 {
		t.Fatalf("PromptTotal = %d, want 100", got)
	}
}

// TestCacheHitRateIsUnknownWithoutCacheActivity proves an absent report is not
// drawn as a measured zero.
//
// TestCacheHitRateIsUnknownWithoutCacheActivity 证明未上报不会被画成实测为零。
func TestCacheHitRateIsUnknownWithoutCacheActivity(t *testing.T) {
	if _, ok := (&protocol.TokenUsage{PromptTokens: 100}).CacheHitRate(); ok {
		t.Fatal("no cache activity must report ok=false")
	}
	if _, ok := (&protocol.TokenUsage{}).CacheHitRate(); ok {
		t.Fatal("empty usage must report ok=false")
	}
	var nilUsage *protocol.TokenUsage
	if _, ok := nilUsage.CacheHitRate(); ok {
		t.Fatal("nil usage must report ok=false")
	}
	if got := nilUsage.PromptTotal(); got != 0 {
		t.Fatalf("nil PromptTotal = %d, want 0", got)
	}
}

// TestCacheWriteAloneCountsAsCacheActivity proves a write-only turn (the first
// call into a cold cache) still reports a measurable rate rather than unknown.
//
// TestCacheWriteAloneCountsAsCacheActivity 证明只有写入的一轮（首次调用冷缓存）仍返回
// 可测的比率而非未知。
func TestCacheWriteAloneCountsAsCacheActivity(t *testing.T) {
	u := &protocol.TokenUsage{PromptTokens: 100, CacheWriteTokens: 100}
	rate, ok := u.CacheHitRate()
	if !ok || rate != 0 {
		t.Fatalf("write-only rate = %v ok=%v, want 0 true", rate, ok)
	}
}

// TestUsageSurvivesJSONRoundTrip proves a message's usage report is persisted.
// This is the whole point of the field: Meta is json:"-" and vanishes on save,
// so a session read back from disk had no token numbers at all.
//
// TestUsageSurvivesJSONRoundTrip 证明消息的用量报告会被持久化。这正是该字段存在的
// 理由：Meta 是 json:"-" 且保存即消失，故从磁盘读回的会话此前完全没有 token 数字。
func TestUsageSurvivesJSONRoundTrip(t *testing.T) {
	msg := protocol.NewAssistantMessage("hi")
	msg.Usage = &protocol.TokenUsage{
		PromptTokens:     20,
		CompletionTokens: 5,
		TotalTokens:      105,
		CacheReadTokens:  70,
		CacheWriteTokens: 10,
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var back protocol.Message
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if back.Usage == nil {
		t.Fatal("usage did not survive the round trip")
	}
	if back.Usage.CacheReadTokens != 70 || back.Usage.CacheWriteTokens != 10 {
		t.Fatalf("cache = read %d write %d, want 70 10", back.Usage.CacheReadTokens, back.Usage.CacheWriteTokens)
	}
	if rate, ok := back.Usage.CacheHitRate(); !ok || rate != 0.7 {
		t.Fatalf("CacheHitRate = %v ok=%v, want 0.7 true", rate, ok)
	}
	// Meta must still be excluded, or a persisted message would carry
	// process-local data into the next run.
	//
	// Meta 仍须被排除，否则持久化的消息会把进程本地数据带进下次运行。
	if strings.Contains(string(raw), "\"meta\"") {
		t.Fatalf("meta leaked into JSON: %s", raw)
	}
}
