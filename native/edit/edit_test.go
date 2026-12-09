package edit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/builtin/workspace"
	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
	"github.com/go-gocel/gocel/toolutil"
)

// makeArgs builds a JSON string from a map, properly escaping values.
func makeArgs(m map[string]any) string {
	data, _ := json.Marshal(m)
	return string(data)
}

// capRunContext is a minimal RunContext whose Workspace() returns the given
// non-nil workspace; every other method reports a neutral value.
type capRunContext struct {
	ws contract.Workspace
}

func (c *capRunContext) Invocation() string            { return "inv" }
func (c *capRunContext) SessionID() string             { return "sess" }
func (c *capRunContext) RunPath() string               { return "agent" }
func (c *capRunContext) Workspace() contract.Workspace { return c.ws }
func (c *capRunContext) State() contract.StateManager  { return nil }
func (c *capRunContext) Channel() contract.Channel     { return nil }
func (c *capRunContext) Facts() protocol.RuntimeFacts  { return protocol.RuntimeFacts{} }
func (c *capRunContext) Policy() contract.Policy       { return contract.AllowAllEffects{} }
func (c *capRunContext) Sampler() contract.Sampler     { return nil }
func (c *capRunContext) Phase() contract.Phase         { return contract.PhaseRunning }
func (c *capRunContext) SetPhase(contract.Phase)       {}
func (c *capRunContext) RequestInput(context.Context, protocol.PendingInput) (protocol.Inbound, error) {
	return protocol.Inbound{}, contract.ErrInputUnavailable
}
func (c *capRunContext) Pending() (protocol.PendingInput, bool) {
	return protocol.PendingInput{}, false
}
func (c *capRunContext) Emit(_ context.Context, ev *protocol.Frame) bool { return true }

var _ contract.RunContext = (*capRunContext)(nil)

// TestEdit_RejectsWithoutWriteCaps proves the Write capability is checked at
// the tool entry: a workspace with Write=false must refuse the edit.
func TestEdit_RejectsWithoutWriteCaps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(dir, workspace.WithCaps(contract.Caps{Read: true, Write: false, Exec: false}))
	if err != nil {
		t.Fatal(err)
	}
	env := &capRunContext{ws: ws}
	et := newEditTool()
	_, err = et.Run(context.Background(), env, makeArgs(map[string]any{"path": "f.txt", "old_string": "x", "new_string": "y"}))
	if err == nil {
		t.Fatal("edit with Write=false must be rejected")
	}
	if !errors.Is(err, contract.ErrCapability) {
		t.Fatalf("err = %v, want contract.ErrCapability", err)
	}
}

// newEditTool resolves the standard-API tool instance.
func newEditTool() contract.Callable { return AllCallables()[0] }

func TestToolName(t *testing.T) {
	p := New()
	tools, err := p.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(tools))
	}
	if tools[0].Name() != "edit" {
		t.Errorf("expected name 'edit', got %q", tools[0].Name())
	}
}

// TestEdit_ReplacesUniqueString: a unique old_string is replaced in place and
// the result reports the replacement count and a fresh version fingerprint.
func TestEdit_ReplacesUniqueString(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "code.go")
	if err := os.WriteFile(path, []byte("package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	out, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path":       path,
		"old_string": "println(\"hi\")",
		"new_string": "println(\"bye\")",
	}))
	if err != nil {
		t.Fatal(err)
	}
	var tr toolutil.ToolResult
	if err := json.Unmarshal([]byte(out), &tr); err != nil {
		t.Fatal(err)
	}
	data, ok := tr.Data.(map[string]any)
	if !ok || data["replacements"].(float64) != 1 {
		t.Fatalf("expected replacements=1, got %+v", tr.Data)
	}
	if data["version"] == nil || data["version"] == "" {
		t.Fatalf("edit result must carry a version fingerprint, got %+v", tr.Data)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "println(\"bye\")") || strings.Contains(string(got), "println(\"hi\")") {
		t.Fatalf("unexpected content: %q", got)
	}
}

// TestEdit_NotFound: a missing old_string is rejected and leaves the file
// untouched.
func TestEdit_NotFound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "n.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	if _, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "absent", "new_string": "x",
	})); err == nil {
		t.Fatal("editing a missing old_string must fail")
	}
	if data, _ := os.ReadFile(path); string(data) != "hello" {
		t.Fatalf("failed edit must not mutate the file, got %q", data)
	}
}

// TestEdit_AmbiguousWithoutReplaceAll: multiple occurrences are rejected
// unless replace_all is set, so the edit cannot guess which one to touch.
func TestEdit_AmbiguousWithoutReplaceAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "amb.txt")
	if err := os.WriteFile(path, []byte("foo foo foo"), 0o644); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	if _, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "foo", "new_string": "bar",
	})); err == nil {
		t.Fatal("ambiguous edit must be rejected")
	}
	if data, _ := os.ReadFile(path); string(data) != "foo foo foo" {
		t.Fatalf("rejected edit must not mutate the file, got %q", data)
	}
}

// TestEdit_ReplaceAll: replace_all replaces every occurrence.
func TestEdit_ReplaceAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "all.txt")
	if err := os.WriteFile(path, []byte("foo foo foo"), 0o644); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	out, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "foo", "new_string": "bar", "replace_all": true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\"replacements\":3") {
		t.Fatalf("expected 3 replacements, got %s", out)
	}
	if data, _ := os.ReadFile(path); string(data) != "bar bar bar" {
		t.Fatalf("content = %q, want 'bar bar bar'", data)
	}
}

// TestEdit_Deletion: an empty new_string deletes the matched text.
func TestEdit_Deletion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "del.txt")
	if err := os.WriteFile(path, []byte("keep remove keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	if _, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": " remove", "new_string": "",
	})); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "keep keep" {
		t.Fatalf("content = %q, want 'keep keep'", data)
	}
}

// TestEdit_StaleVersionRejected: a mismatched expect_version rejects the edit
// and leaves the file untouched.
func TestEdit_StaleVersionRejected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "stale.txt")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	_, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "original", "new_string": "edited", "expect_version": "bogus",
	}))
	if err == nil {
		t.Fatal("stale edit must be rejected")
	}
	if !toolutil.IsStaleVersion(err) {
		t.Fatalf("stale error = %T %v, want StaleVersionError", err, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "original" {
		t.Fatalf("stale edit must not mutate the file, got %q", data)
	}
}

// TestEdit_FreshVersionAccepted: the fingerprint returned by read/write is
// accepted as expect_version.
func TestEdit_FreshVersionAccepted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fresh.txt")
	if err := os.WriteFile(path, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := toolutil.FileVersion(path)
	if err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	if _, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "before", "new_string": "after", "expect_version": v,
	})); err != nil {
		t.Fatalf("fresh-version edit = %v, want nil", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "after" {
		t.Fatalf("content = %q, want 'after'", data)
	}
}

// TestEdit_PreservesMode: editing must not reset an existing file's
// permission bits.
func TestEdit_PreservesMode(t *testing.T) {
	// Windows has no Unix permission bits: a file created with 0755 is reported
	// as 0666, so the assertion would test the operating system, not the tool.
	//
	// Windows 没有 Unix 权限位：以 0755 创建的文件被报为 0666，故断言等于在测操作系统，
	// 而非工具。
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix permission bits to preserve")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	if _, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "echo hi", "new_string": "echo bye",
	})); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %o, want 755 preserved", info.Mode().Perm())
	}
}

// TestEdit_RejectsIdenticalStrings: replacing a string with itself is a
// no-op the caller almost certainly did not intend.
func TestEdit_RejectsIdenticalStrings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "same.txt")
	if err := os.WriteFile(path, []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	if _, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "same", "new_string": "same",
	})); err == nil {
		t.Fatal("identical old_string/new_string must be rejected")
	}
}

// TestEdit_MissingFile: editing an absent file points the caller at write.
func TestEdit_MissingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ghost.txt")
	et := newEditTool()
	_, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "a", "new_string": "b",
	}))
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing file error = %v, want a not-found message", err)
	}
}

// TestEdit_MissingPath: an empty path fails at the entry contract.
func TestEdit_MissingPath(t *testing.T) {
	et := newEditTool()
	if _, err := et.Run(context.Background(), nil, `{"old_string":"a","new_string":"b"}`); err == nil {
		t.Fatal("empty path must be rejected")
	}
}

// TestEdit_MissingOldString: an empty old_string fails at the entry contract.
func TestEdit_MissingOldString(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	if _, err := et.Run(context.Background(), nil, makeArgs(map[string]any{"path": path, "new_string": "y"})); err == nil {
		t.Fatal("empty old_string must be rejected")
	}
}

// TestEdit_InvalidArgs: malformed JSON is rejected by the functools layer.
func TestEdit_InvalidArgs(t *testing.T) {
	et := newEditTool()
	if _, err := et.Run(context.Background(), nil, `{invalid json}`); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

// TestEdit_ReportsLineNumber: the result names the line of the first
// replacement so the caller can read back a small range instead of the file.
func TestEdit_ReportsLineNumber(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "loc.go")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	et := newEditTool()
	out, err := et.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "two", "new_string": "TWO",
	}))
	if err != nil {
		t.Fatal(err)
	}
	var tr toolutil.ToolResult
	if err := json.Unmarshal([]byte(out), &tr); err != nil {
		t.Fatal(err)
	}
	data := tr.Data.(map[string]any)
	if data["line"].(float64) != 2 {
		t.Fatalf("line = %v, want 2", data["line"])
	}
	if !strings.Contains(tr.Message, "line 2") {
		t.Fatalf("message = %q, want the line number", tr.Message)
	}
}

// TestEdit_BatchAppliesDisjointEdits: several replacements in one call are all
// matched against the original file, so neither can shift the other's match.
//
// TestEdit_BatchAppliesDisjointEdits：一次调用中的多个替换都匹配原始文件，
// 故彼此不会移动对方的匹配。
func TestEdit_BatchAppliesDisjointEdits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "batch.go")
	original := "package main\n\nvar a = 1\n\nvar b = 2\n\nfunc main() {}\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := newEditTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path,
		"edits": []map[string]string{
			{"old_string": "var a = 1", "new_string": "var a = 10"},
			{"old_string": "func main() {}", "new_string": "func main() { println(a) }"},
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	var tr toolutil.ToolResult
	if err := json.Unmarshal([]byte(out), &tr); err != nil {
		t.Fatal(err)
	}
	data := tr.Data.(map[string]any)
	if data["replacements"].(float64) != 2 || data["edits"].(float64) != 2 {
		t.Fatalf("data = %+v, want 2 replacements across 2 edits", data)
	}
	got, _ := os.ReadFile(path)
	want := "package main\n\nvar a = 10\n\nvar b = 2\n\nfunc main() { println(a) }\n"
	if string(got) != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
}

// TestEdit_BatchRejectsOverlap: overlapping edits are a caller mistake and
// must leave the file untouched rather than being applied in some order.
//
// TestEdit_BatchRejectsOverlap：重叠编辑是调用方错误，必须保持文件不变，而不是
// 按某种顺序应用。
func TestEdit_BatchRejectsOverlap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "overlap.txt")
	if err := os.WriteFile(path, []byte("abcdef"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := newEditTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path,
		"edits": []map[string]string{
			{"old_string": "abc", "new_string": "x"},
			{"old_string": "bcd", "new_string": "y"},
		},
	}))
	if err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("error = %v, want an overlap rejection", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "abcdef" {
		t.Fatalf("rejected batch must not mutate the file, got %q", data)
	}
}

// TestEdit_BatchRejectsAmbiguousEdit: the batch form never guesses which
// occurrence to replace.
//
// TestEdit_BatchRejectsAmbiguousEdit：批量形式绝不猜测要替换哪一处。
func TestEdit_BatchRejectsAmbiguousEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "amb.txt")
	if err := os.WriteFile(path, []byte("x x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := newEditTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path":  path,
		"edits": []map[string]string{{"old_string": "x", "new_string": "y"}},
	}))
	if err == nil || !strings.Contains(err.Error(), "occurs 2 times") {
		t.Fatalf("error = %v, want an ambiguity rejection", err)
	}
}

// TestEdit_RejectsMixedForms: naming both edits and old_string has no single
// meaning, so the entry rejects it instead of picking one.
//
// TestEdit_RejectsMixedForms：同时给出 edits 与 old_string 没有唯一含义，入口
// 直接拒绝而不是二选一。
func TestEdit_RejectsMixedForms(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mix.txt")
	if err := os.WriteFile(path, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := newEditTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path":       path,
		"old_string": "a",
		"new_string": "b",
		"edits":      []map[string]string{{"old_string": "a", "new_string": "c"}},
	}))
	if err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatalf("error = %v, want a mixed-form rejection", err)
	}
}

// TestEdit_CRLFFallbackUsesLFInput: a model that emits "\n" can still edit a
// CRLF file, and the inserted text keeps the file's line endings.
//
// TestEdit_CRLFFallbackUsesLFInput：只输出 "\n" 的模型仍能编辑 CRLF 文件，
// 且插入文本保持文件的行尾风格。
func TestEdit_CRLFFallbackUsesLFInput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "win.txt")
	if err := os.WriteFile(path, []byte("one\r\ntwo\r\nthree\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := newEditTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "one\ntwo", "new_string": "one\nTWO",
	})); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if want := "one\r\nTWO\r\nthree\r\n"; string(got) != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
}

// TestEdit_BatchCarriesVersionGuard: the batch form keeps gocel's
// read-before-edit guard.
//
// TestEdit_BatchCarriesVersionGuard：批量形式保留 gocel 的 read-before-edit 守卫。
func TestEdit_BatchCarriesVersionGuard(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "guard.txt")
	if err := os.WriteFile(path, []byte("a b"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := newEditTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path":           path,
		"expect_version": "bogus",
		"edits":          []map[string]string{{"old_string": "a", "new_string": "x"}},
	}))
	if err == nil || !toolutil.IsStaleVersion(err) {
		t.Fatalf("error = %v, want StaleVersionError", err)
	}
}

// TestEdit_ReplaceAllRejectsIdenticalStrings: replace_all is not a licence to
// "replace" a string with itself — that reports success without a change.
//
// TestEdit_ReplaceAllRejectsIdenticalStrings：replace_all 不能把"替换为自身"
// 当成功——那是一次没有变化的成功报告。
func TestEdit_ReplaceAllRejectsIdenticalStrings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "same.txt")
	if err := os.WriteFile(path, []byte("x x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := newEditTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "old_string": "x", "new_string": "x", "replace_all": true,
	}))
	if err == nil || !strings.Contains(err.Error(), "identical") {
		t.Fatalf("error = %v, want an identical-strings rejection", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "x x" {
		t.Fatalf("rejected edit must not mutate the file, got %q", data)
	}
}
