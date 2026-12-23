package read

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-gocel/gocel/extension"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/internal/toolkit/utils"
)

// newReadTool resolves the standard-API tool instance.
func newReadTool() extension.Callable { return Tools()[0] }

func makeArgs(m map[string]any) string {
	data, _ := json.Marshal(m)
	return string(data)
}

func TestToolName(t *testing.T) {
	tools := Tools()
	if len(tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(tools))
	}
	if tools[0].Name() != "read" {
		t.Errorf("expected name 'read', got %q", tools[0].Name())
	}
}

func TestReadFile_SmallFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	content := "line1\nline2\nline3"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	tool := newReadTool()
	result, err := tool.Run(context.Background(), nil, makeArgs(map[string]any{"path": path}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var tr utils.ToolResult
	if err := json.Unmarshal([]byte(result), &tr); err != nil {
		t.Fatalf("failed to unmarshal result: %v", err)
	}
	if tr.Status != "ok" {
		t.Errorf("expected status 'ok', got %q", tr.Status)
	}
	if !strings.Contains(tr.Message, "3 lines") {
		t.Errorf("expected line count in message, got: %q", tr.Message)
	}
	data := tr.Data.(map[string]any)
	contentOut, _ := data["content"].(string)
	if !strings.Contains(contentOut, "line1") || !strings.Contains(contentOut, "line3") {
		t.Errorf("expected file content in data.content, got: %q", contentOut)
	}
}

func TestReadFile_WithOffsetAndLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "multi.txt")
	content := "a\nb\nc\nd\ne"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	tool := newReadTool()
	result, err := tool.Run(context.Background(), nil, makeArgs(map[string]any{"path": path, "offset": 2, "limit": 2}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var tr utils.ToolResult
	if err := json.Unmarshal([]byte(result), &tr); err != nil {
		t.Fatalf("failed to unmarshal result: %v", err)
	}
	if tr.Status != "ok" {
		t.Errorf("expected status 'ok', got %q", tr.Status)
	}
	data := tr.Data.(map[string]any)
	contentOut, _ := data["content"].(string)
	if !strings.Contains(contentOut, "2→b") {
		t.Errorf("expected line 2 'b' in content, got: %q", contentOut)
	}
	if !strings.Contains(contentOut, "3→c") {
		t.Errorf("expected line 3 'c' in content, got: %q", contentOut)
	}
	if strings.Contains(contentOut, "4→d") {
		t.Errorf("line 4 should not be present with limit=2: %q", contentOut)
	}
}

func TestReadFile_NonExistent(t *testing.T) {
	tool := newReadTool()
	_, err := tool.Run(context.Background(), nil, `{"path":"/nonexistent/path.txt"}`)
	if err == nil {
		t.Error("expected error for non-existent file, got nil")
	}
}

func TestReadFile_EmptyPath(t *testing.T) {
	tool := newReadTool()
	_, err := tool.Run(context.Background(), nil, `{"path":""}`)
	if err == nil {
		t.Error("expected error for empty path, got nil")
	}
}

func TestReadFile_InvalidArgs(t *testing.T) {
	tool := newReadTool()
	_, err := tool.Run(context.Background(), nil, `bad json`)
	if err == nil {
		t.Error("expected error for invalid JSON, got nil")
	}
}

func TestReadFile_OnlyOffset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.txt")
	content := "1\n2\n3\n4\n5"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	tool := newReadTool()
	result, err := tool.Run(context.Background(), nil, makeArgs(map[string]any{"path": path, "offset": 3}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var tr utils.ToolResult
	if err := json.Unmarshal([]byte(result), &tr); err != nil {
		t.Fatalf("failed to unmarshal result: %v", err)
	}
	if tr.Status != "ok" {
		t.Errorf("expected status 'ok', got %q", tr.Status)
	}
	data := tr.Data.(map[string]any)
	contentOut, _ := data["content"].(string)
	if !strings.Contains(contentOut, "3→3") {
		t.Errorf("expected line 3 to be first: %q", contentOut)
	}
	if !strings.Contains(contentOut, "5→5") {
		t.Errorf("expected line 5 to be last: %q", contentOut)
	}
}

// TestReadSchemaConformance 校验规范 API 推导的 schema 与入口拦截行为。
func TestReadSchemaConformance(t *testing.T) {
	tool := newReadTool()
	schema := tool.Schema()
	req, _ := schema["required"].([]any)
	if len(req) != 1 || req[0] != "path" {
		t.Fatalf("required = %v, want [path]", req)
	}
	props, _ := schema["properties"].(map[string]any)
	for _, k := range []string{"path", "symbol", "offset", "limit", "force", "raw"} {
		if props[k] == nil {
			t.Fatalf("property %q missing from schema", k)
		}
	}
	if _, err := tool.Run(context.Background(), nil, `{"offset":2}`); err == nil {
		t.Error("missing required path must fail, never zero-fill")
	}
	if _, err := tool.Run(context.Background(), nil, `{"path":""}`); err == nil {
		t.Error("empty path must fail at entry")
	}
}

func TestValidatePath_Directory(t *testing.T) {
	dir := t.TempDir()
	err := validatePath(dir)
	if err == nil {
		t.Error("expected error for directory path")
	}
}

// readData unmarshals a read tool result and returns its data object.
func readData(t *testing.T, result string) map[string]any {
	t.Helper()
	var tr utils.ToolResult
	if err := json.Unmarshal([]byte(result), &tr); err != nil {
		t.Fatalf("failed to unmarshal result: %v", err)
	}
	data, ok := tr.Data.(map[string]any)
	if !ok {
		t.Fatalf("data is not an object: %T", tr.Data)
	}
	return data
}

// TestReadFile_RawExactContent: raw mode returns the file byte-for-byte,
// including indentation and the trailing newline, so old_string can be fed to
// edit without stripping any line-number gutter.
func TestReadFile_RawExactContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "raw.go")
	content := "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	result, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{"path": path, "raw": true}))
	if err != nil {
		t.Fatal(err)
	}
	data := readData(t, result)
	if got := data["content"].(string); got != content {
		t.Fatalf("raw content = %q, want exact %q", got, content)
	}
	if data["raw"] != true {
		t.Fatalf("raw flag = %v, want true", data["raw"])
	}
}

// TestReadFile_RawOffsetLimit: a raw range is the selected lines verbatim,
// without the N→ gutter.
func TestReadFile_RawOffsetLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "range.txt")
	if err := os.WriteFile(path, []byte("a\nb\nc\nd\n"), 0644); err != nil {
		t.Fatal(err)
	}
	result, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "offset": 2, "limit": 2, "raw": true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	data := readData(t, result)
	if got := data["content"].(string); got != "b\nc" {
		t.Fatalf("raw range = %q, want %q", got, "b\nc")
	}
	if data["start_line"].(float64) != 2 || data["end_line"].(float64) != 3 {
		t.Fatalf("range = %v-%v, want 2-3", data["start_line"], data["end_line"])
	}
}

// TestReadFile_RawTailKeepsTrailingNewline: selecting through the last line of
// a newline-terminated file preserves the trailing newline.
func TestReadFile_RawTailKeepsTrailingNewline(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tail.txt")
	if err := os.WriteFile(path, []byte("a\nb\nc\n"), 0644); err != nil {
		t.Fatal(err)
	}
	result, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "offset": 2, "raw": true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := readData(t, result)["content"].(string); got != "b\nc\n" {
		t.Fatalf("raw tail = %q, want %q", got, "b\nc\n")
	}
}

// TestReadFile_VersionOnSymbolRead: the symbol path must also carry the
// version fingerprint, otherwise read-before-edit cannot be enforced.
func TestReadFile_VersionOnSymbolRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sym.go")
	if err := os.WriteFile(path, []byte("package main\n\nfunc answer() int {\n\treturn 42\n}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	result, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{"path": path, "symbol": "answer"}))
	if err != nil {
		t.Fatal(err)
	}
	data := readData(t, result)
	if data["version"] == nil || data["version"] == "" {
		t.Fatalf("symbol read must carry a version fingerprint, got %+v", data)
	}
	if !strings.Contains(data["content"].(string), "return 42") {
		t.Fatalf("symbol body missing: %q", data["content"])
	}
}

// TestReadFile_SymbolRaw: raw symbol mode returns the body without the gutter.
func TestReadFile_SymbolRaw(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sym.go")
	if err := os.WriteFile(path, []byte("package main\n\nfunc answer() int {\n\treturn 42\n}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	result, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "symbol": "answer", "raw": true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	got := readData(t, result)["content"].(string)
	if !strings.Contains(got, "return 42") || strings.Contains(got, "→") {
		t.Fatalf("raw symbol body = %q, want verbatim body without gutter", got)
	}
}

// TestReadFile_ReportsRange: display reads expose the 1-based inclusive range
// they cover, so callers can locate the text they saw.
func TestReadFile_ReportsRange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "r.txt")
	if err := os.WriteFile(path, []byte("a\nb\nc\nd\ne"), 0644); err != nil {
		t.Fatal(err)
	}
	result, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "offset": 2, "limit": 2,
	}))
	if err != nil {
		t.Fatal(err)
	}
	data := readData(t, result)
	if data["start_line"].(float64) != 2 || data["end_line"].(float64) != 3 {
		t.Fatalf("range = %v-%v, want 2-3", data["start_line"], data["end_line"])
	}
	if data["raw"] != false {
		t.Fatalf("display read raw = %v, want false", data["raw"])
	}
}

// TestReadFile_DefaultSkeletonBoundary pins the default read boundary at the
// display line cap: files up to maxReadLines render their content, and only
// files above it default to a skeleton.
//
// TestReadFile_DefaultSkeletonBoundary 固定默认读取边界等于展示行数上限：
// maxReadLines 及以内的文件直接展示内容，只有超过上限才默认返回 skeleton。
func TestReadFile_DefaultSkeletonBoundary(t *testing.T) {
	for _, tc := range []struct {
		name         string
		lines        int
		wantSkeleton bool
	}{
		{"between old threshold and display cap", 1200, false},
		{"at display line cap", maxReadLines, false},
		{"above display line cap", maxReadLines + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "lines.txt")
			if err := os.WriteFile(path, []byte(strings.Repeat("x\n", tc.lines)), 0o644); err != nil {
				t.Fatal(err)
			}
			result, err := newReadTool().Run(context.Background(), nil, makeArgs(map[string]any{"path": path}))
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			data := readData(t, result)
			if got := data["skeleton"]; got != tc.wantSkeleton {
				t.Fatalf("skeleton = %v, want %v", got, tc.wantSkeleton)
			}
			content := data["content"].(string)
			if tc.wantSkeleton {
				if !strings.Contains(content, "showing skeleton") {
					t.Fatalf("skeleton content missing marker: %q", content)
				}
			} else if !strings.Contains(content, fmt.Sprintf("%d→x", tc.lines)) {
				t.Fatalf("full content missing last line: %q", content)
			}
		})
	}
}
