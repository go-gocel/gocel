// Package edit_test verifies the read→edit hand-off across tool packages.
//
// edit_test 验证跨工具包的 read→edit 交接。
package edit_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/internal/toolexec/native/edit"
	"github.com/go-gocel/gocel/internal/toolexec/native/read"
	"github.com/go-gocel/gocel/internal/toolexec/utils"
)

func argsJSON(m map[string]any) string {
	data, _ := json.Marshal(m)
	return string(data)
}

func runData(t *testing.T, result string) map[string]any {
	t.Helper()
	var tr utils.ToolResult
	if err := json.Unmarshal([]byte(result), &tr); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	data, _ := tr.Data.(map[string]any)
	return data
}

// TestReadRawThenEdit: the exact snippet returned by read raw=true is accepted
// verbatim as edit's old_string, and the read's version guards the edit. This
// is the end-to-end contract the two tools are optimized for.
func TestReadRawThenEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	original := "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	readTool := read.Tools()[0]
	readOut, err := readTool.Run(context.Background(), nil, argsJSON(map[string]any{
		"path": path, "offset": 4, "limit": 1, "raw": true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	readMeta := runData(t, readOut)
	snippet, _ := readMeta["content"].(string)
	if snippet != "\tprintln(\"hi\")" {
		t.Fatalf("raw snippet = %q, want exact source line", snippet)
	}
	version, _ := readMeta["version"].(string)
	if version == "" {
		t.Fatal("read raw must return a version for the edit guard")
	}

	editTool := edit.Tools()[0]
	if _, err := editTool.Run(context.Background(), nil, argsJSON(map[string]any{
		"path": path, "old_string": snippet, "new_string": "\tprintln(\"bye\")", "expect_version": version,
	})); err != nil {
		t.Fatalf("edit with read-raw snippet = %v, want nil", err)
	}

	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "println(\"bye\")") {
		t.Fatalf("file not edited: %q", got)
	}
}

// TestReadRawThenEditStaleRejected: a second write after the read makes the
// captured version stale, and the edit is refused rather than clobbering.
func TestReadRawThenEditStaleRejected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.go")
	if err := os.WriteFile(path, []byte("package main\n\nvar x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	readTool := read.Tools()[0]
	readOut, err := readTool.Run(context.Background(), nil, argsJSON(map[string]any{"path": path, "raw": true}))
	if err != nil {
		t.Fatal(err)
	}
	version, _ := runData(t, readOut)["version"].(string)

	// External modification invalidates the captured version.
	if err := os.WriteFile(path, []byte("package main\n\nvar x = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	editTool := edit.Tools()[0]
	_, err = editTool.Run(context.Background(), nil, argsJSON(map[string]any{
		"path": path, "old_string": "var x = 2", "new_string": "var x = 3", "expect_version": version,
	}))
	if err == nil {
		t.Fatal("stale edit must be rejected")
	}
	if !utils.IsStaleVersion(err) {
		t.Fatalf("stale error = %T %v, want StaleVersionError", err, err)
	}
}
