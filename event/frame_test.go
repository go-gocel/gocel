package event

import (
	"errors"
	"testing"
)

func TestFrameKindConstants(t *testing.T) {
	if FrameOutput != 0 {
		t.Fatal("FrameOutput should be 0")
	}
	if FrameMark != 1 {
		t.Fatal("FrameMark should be 1")
	}
}
func TestMarkKindConstants(t *testing.T) {
	if MarkToolCall != "tool_call" {
		t.Fatal("MarkToolCall mismatch")
	}
	if MarkToolResult != "tool_result" {
		t.Fatal("MarkToolResult mismatch")
	}
	if MarkInterrupt != "interrupt" {
		t.Fatal("MarkInterrupt mismatch")
	}
	if MarkNotice != "notice" {
		t.Fatal("MarkNotice mismatch")
	}
}
func TestOutputFrame(t *testing.T) {
	e := OutputFrame("hello")
	if e.Kind != FrameOutput {
		t.Fatal("expected FrameOutput")
	}
	if e.Content != "hello" {
		t.Fatal("content mismatch")
	}
	if e.Style != StyleText {
		t.Fatal("default style should be StyleText")
	}
}
func TestStyledOutputFrame(t *testing.T) {
	e := StyledOutputFrame("thinking", StyleReasoning)
	if e.Kind != FrameOutput || e.Style != StyleReasoning {
		t.Fatal("expected reasoning output frame")
	}
	if e.Content != "thinking" {
		t.Fatal("content mismatch")
	}
}
func TestTokenFrame(t *testing.T) {
	e := TokenFrame("hello")
	if e.Kind != FrameOutput {
		t.Fatal("expected FrameOutput")
	}
	if e.Content != "hello" || e.Style != StyleText {
		t.Fatal("token frame content/style mismatch")
	}
}
func TestReasoningFrame(t *testing.T) {
	e := ReasoningFrame("thinking")
	if e.Kind != FrameOutput {
		t.Fatal("expected FrameOutput")
	}
	if e.Content != "thinking" || e.Style != StyleReasoning {
		t.Fatal("reasoning frame content/style mismatch")
	}
}
func TestToolCallFrame(t *testing.T) {
	e := ToolCallFrame("get_weather", `{"city":"NYC"}`, "call_abc")
	if e.Kind != FrameMark || e.Mark != MarkToolCall {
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
	e := ToolResultFrame("get_weather", "sunny", "call_abc")
	if e.Kind != FrameMark || e.Mark != MarkToolResult {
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
	e := InterruptFrame("req-1")
	if e.Kind != FrameMark || e.Mark != MarkInterrupt {
		t.Fatal("expected MarkInterrupt frame")
	}
	if e.RequestID != "req-1" {
		t.Fatal("request id mismatch")
	}
}
func TestStateFrame(t *testing.T) {
	e := StateFrame()
	if e.Kind != FrameMark || e.Mark != MarkState {
		t.Fatal("expected MarkState frame")
	}
}
func TestFrameFields(t *testing.T) {
	e := &Frame{
		Kind:     FrameOutput,
		Style:    StyleText,
		Content:  "hello",
		ToolName: "tool",
		ToolArgs: "{}",
		Error:    errors.New("err"),
		Meta:     map[string]any{"k": "v"},
		RunPath:  "root/agent",
	}
	if e.Kind != FrameOutput || e.Content != "hello" {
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
func TestOutputStyleConstants(t *testing.T) {
	if StyleText != "text" {
		t.Fatal("StyleText mismatch")
	}
	if StyleReasoning != "reasoning" {
		t.Fatal("StyleReasoning mismatch")
	}
	if StyleToolOutput != "tool_output" {
		t.Fatal("StyleToolOutput mismatch")
	}
}
func TestParseResultStruct(t *testing.T) {
	pr := &ParseResult{Raw: "raw", Value: "val", Error: nil}
	if pr.Raw != "raw" || pr.Value != "val" || pr.Error != nil {
		t.Fatal("ParseResult fields mismatch")
	}
}
