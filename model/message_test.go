package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRoleConstants(t *testing.T) {
	t.Run("values", func(t *testing.T) {
		if RoleSystem != "system" {
			t.Fatalf("RoleSystem = %q, want %q", RoleSystem, "system")
		}
		if RoleUser != "user" {
			t.Fatalf("RoleUser = %q, want %q", RoleUser, "user")
		}
		if RoleAssistant != "assistant" {
			t.Fatalf("RoleAssistant = %q, want %q", RoleAssistant, "assistant")
		}
		if RoleTool != "tool" {
			t.Fatalf("RoleTool = %q, want %q", RoleTool, "tool")
		}
	})
}

func TestNewSystemMessage(t *testing.T) {
	m := NewSystemMessage("be helpful")
	if m.Role != RoleSystem {
		t.Fatalf("Role = %q, want %q", m.Role, RoleSystem)
	}
	if m.Content != "be helpful" {
		t.Fatalf("Content = %q, want %q", m.Content, "be helpful")
	}
}

func TestNewUserMessage(t *testing.T) {
	m := NewUserMessage("hello")
	if m.Role != RoleUser {
		t.Fatalf("Role = %q, want %q", m.Role, RoleUser)
	}
	if m.Content != "hello" {
		t.Fatalf("Content = %q, want %q", m.Content, "hello")
	}
}

func TestNewAssistantMessage(t *testing.T) {
	m := NewAssistantMessage("hi there")
	if m.Role != RoleAssistant {
		t.Fatalf("Role = %q, want %q", m.Role, RoleAssistant)
	}
	if m.Content != "hi there" {
		t.Fatalf("Content = %q, want %q", m.Content, "hi there")
	}
}

func TestNewToolMessage(t *testing.T) {
	m := NewToolMessage("result", "call_1", "get_weather")
	if m.Role != RoleTool {
		t.Fatalf("Role = %q, want %q", m.Role, RoleTool)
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
	m := &Message{
		Role:             RoleAssistant,
		Content:          "content",
		ReasoningContent: "thinking",
		ToolCalls: []Call{{
			ID:   "call_1",
			Type: "function",
			Function: ToolCallFunction{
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
	u := TokenUsage{PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30}
	if u.PromptTokens != 10 || u.CompletionTokens != 20 || u.TotalTokens != 30 {
		t.Fatal("TokenUsage fields mismatch")
	}
}

func TestCloneMessage(t *testing.T) {
	t.Run("nil returns nil", func(t *testing.T) {
		if CloneMessage(nil) != nil {
			t.Fatal("expected nil")
		}
	})

	t.Run("deep copy", func(t *testing.T) {
		idx := 0
		orig := &Message{
			Role:             RoleAssistant,
			Content:          "hello",
			ReasoningContent: "thinking",
			ToolCalls: []Call{{
				ID: "tc1",
				Function: ToolCallFunction{
					Name:      "fn",
					Arguments: "{}",
				},
				Index: &idx,
			}},
			ToolCallID: "tc1",
			ToolName:   "fn",
			Meta:       map[string]any{"k": "v"},
		}
		clone := CloneMessage(orig)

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
		if CloneMessages(nil) != nil {
			t.Fatal("expected nil")
		}
	})

	t.Run("empty slice", func(t *testing.T) {
		result := CloneMessages([]*Message{})
		if len(result) != 0 {
			t.Fatal("expected empty")
		}
	})

	t.Run("deep copy slice", func(t *testing.T) {
		msgs := []*Message{
			NewUserMessage("hi"),
			NewAssistantMessage("bye"),
		}
		clone := CloneMessages(msgs)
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
		if EstimateTokens(nil) != 0 {
			t.Fatal("expected 0")
		}
	})

	t.Run("empty slice", func(t *testing.T) {
		if EstimateTokens([]*Message{}) != 0 {
			t.Fatal("expected 0")
		}
	})

	t.Run("text messages", func(t *testing.T) {
		msgs := []*Message{
			NewSystemMessage("you are helpful"),
			NewUserMessage("hello world"),
		}
		tokens := EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("nil message in slice", func(t *testing.T) {
		msgs := []*Message{nil, NewUserMessage("test")}
		tokens := EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("with tool calls", func(t *testing.T) {
		msgs := []*Message{{
			Role: RoleAssistant,
			ToolCalls: []Call{{
				Function: ToolCallFunction{Name: "get_weather", Arguments: `{"city":"NYC"}`},
			}},
		}}
		tokens := EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("with reasoning content", func(t *testing.T) {
		msgs := []*Message{{
			Role:             RoleAssistant,
			Content:          "answer",
			ReasoningContent: "deep thinking here",
		}}
		tokens := EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})
}

func TestContentTypeConstants(t *testing.T) {
	if ContentTypeText != "text" {
		t.Fatal("ContentTypeText mismatch")
	}
	if ContentTypeImageURL != "image_url" {
		t.Fatal("ContentTypeImageURL mismatch")
	}
	if ContentTypeImageData != "image_data" {
		t.Fatal("ContentTypeImageData mismatch")
	}
	if ContentTypeAudioData != "audio_data" {
		t.Fatal("ContentTypeAudioData mismatch")
	}
	if ContentTypeVideoData != "video_data" {
		t.Fatal("ContentTypeVideoData mismatch")
	}
	if ContentTypeFileData != "file_data" {
		t.Fatal("ContentTypeFileData mismatch")
	}
}

func TestNewTextPart(t *testing.T) {
	p := NewTextPart("hello")
	if p.Type != ContentTypeText || p.Text != "hello" {
		t.Fatal("TextPart mismatch")
	}
}

func TestNewImageURLPart(t *testing.T) {
	p := NewImageURLPart("https://example.com/img.png")
	if p.Type != ContentTypeImageURL || p.ImageURL != "https://example.com/img.png" {
		t.Fatal("ImageURLPart mismatch")
	}
}

func TestNewImageDataPart(t *testing.T) {
	p := NewImageDataPart("base64data", "image/png", "high")
	if p.Type != ContentTypeImageData {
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
	p := NewAudioDataPart("audiodata", "audio/mpeg")
	if p.Type != ContentTypeAudioData {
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
	p := NewVideoDataPart("videodata", "video/mp4")
	if p.Type != ContentTypeVideoData {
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
	p := NewFileDataPart("filedata", "application/pdf", "doc.pdf")
	if p.Type != ContentTypeFileData {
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
	p1 := NewTextPart("describe this")
	p2 := NewImageURLPart("https://example.com/img.png")
	m := NewUserMultimodalMessage(p1, p2)
	if m.Role != RoleUser {
		t.Fatal("expected RoleUser")
	}
	if len(m.ContentParts) != 2 {
		t.Fatal("expected 2 content parts")
	}
	if m.ContentParts[0].Type != ContentTypeText {
		t.Fatal("first part should be text")
	}
}

func TestNewSystemMultimodalMessage(t *testing.T) {
	p := NewTextPart("system instruction")
	m := NewSystemMultimodalMessage(p)
	if m.Role != RoleSystem {
		t.Fatal("expected RoleSystem")
	}
	if len(m.ContentParts) != 1 {
		t.Fatal("expected 1 content part")
	}
}

func TestHasMultimodalContent(t *testing.T) {
	t.Run("nil message", func(t *testing.T) {
		if (*Message)(nil).HasMultimodalContent() {
			t.Fatal("expected false for nil")
		}
	})

	t.Run("no parts", func(t *testing.T) {
		m := NewUserMessage("text")
		if m.HasMultimodalContent() {
			t.Fatal("expected false")
		}
	})

	t.Run("text only parts", func(t *testing.T) {
		m := NewUserMultimodalMessage(NewTextPart("hello"))
		if m.HasMultimodalContent() {
			t.Fatal("expected false for text-only parts")
		}
	})

	t.Run("non-text parts", func(t *testing.T) {
		m := NewUserMultimodalMessage(
			NewTextPart("desc"),
			NewImageURLPart("url"),
		)
		if !m.HasMultimodalContent() {
			t.Fatal("expected true")
		}
	})
}

func TestIsMultimodal(t *testing.T) {
	t.Run("nil message", func(t *testing.T) {
		if (*Message)(nil).IsMultimodal() {
			t.Fatal("expected false for nil")
		}
	})

	t.Run("no parts", func(t *testing.T) {
		m := NewUserMessage("text")
		if m.IsMultimodal() {
			t.Fatal("expected false")
		}
	})

	t.Run("has parts", func(t *testing.T) {
		m := NewUserMultimodalMessage(NewTextPart("hello"))
		if !m.IsMultimodal() {
			t.Fatal("expected true")
		}
	})
}

func TestImageContent(t *testing.T) {
	ic := &ImageContent{Data: "data", MIMEType: "image/png", Detail: "low"}
	if ic.Data != "data" || ic.MIMEType != "image/png" || ic.Detail != "low" {
		t.Fatal("ImageContent fields mismatch")
	}
}

func TestMediaContent(t *testing.T) {
	mc := &MediaContent{Data: "data", MIMEType: "audio/mpeg"}
	if mc.Data != "data" || mc.MIMEType != "audio/mpeg" {
		t.Fatal("MediaContent fields mismatch")
	}
}

func TestFileContent(t *testing.T) {
	fc := &FileContent{Data: "data", MIMEType: "application/pdf", Name: "doc.pdf"}
	if fc.Data != "data" || fc.MIMEType != "application/pdf" || fc.Name != "doc.pdf" {
		t.Fatal("FileContent fields mismatch")
	}
}

func TestEstimateTokensWithContentParts(t *testing.T) {
	t.Run("image URL part", func(t *testing.T) {
		msgs := []*Message{{
			Role: RoleUser,
			ContentParts: []ContentPart{
				NewImageURLPart("https://example.com/long-image-url.jpg"),
			},
		}}
		tokens := EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("image data part", func(t *testing.T) {
		msgs := []*Message{{
			Role: RoleUser,
			ContentParts: []ContentPart{
				NewImageDataPart("base64datahere", "image/png", "auto"),
			},
		}}
		tokens := EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count")
		}
	})

	t.Run("unknown content type part", func(t *testing.T) {
		msgs := []*Message{{
			Role: RoleUser,
			ContentParts: []ContentPart{
				{Type: "unknown_type"},
			},
		}}
		tokens := EstimateTokens(msgs)
		if tokens <= 0 {
			t.Fatal("expected positive token count for unknown type")
		}
	})
}

// TestCacheHitRateIsDerivedFromThePrompt proves the rate is cache reads over
// the whole prompt, matching the denominator pi uses.
//
// TestCacheHitRateIsDerivedFromThePrompt 证明命中率是缓存读除以完整提示，与 pi 所用
// 的分母一致。
func TestCacheHitRateIsDerivedFromThePrompt(t *testing.T) {
	u := &TokenUsage{PromptTokens: 25, CacheReadTokens: 75}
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
	if _, ok := (&TokenUsage{PromptTokens: 100}).CacheHitRate(); ok {
		t.Fatal("no cache activity must report ok=false")
	}
	if _, ok := (&TokenUsage{}).CacheHitRate(); ok {
		t.Fatal("empty usage must report ok=false")
	}
	var nilUsage *TokenUsage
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
	u := &TokenUsage{PromptTokens: 100, CacheWriteTokens: 100}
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
	msg := NewAssistantMessage("hi")
	msg.Usage = &TokenUsage{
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
	var back Message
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
