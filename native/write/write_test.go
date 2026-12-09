package write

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

// TestWriteFile_RejectsWithoutWriteCaps proves the Write capability is checked
// at the tool entry: a workspace with Write=false must refuse the write.
func TestWriteFile_RejectsWithoutWriteCaps(t *testing.T) {
	ws, err := workspace.Open(t.TempDir(), workspace.WithCaps(contract.Caps{Read: true, Write: false, Exec: false}))
	if err != nil {
		t.Fatal(err)
	}
	env := &capRunContext{ws: ws}
	wt := newWriteTool()
	_, err = wt.Run(context.Background(), env, makeArgs(map[string]any{"path": "f.txt", "content": "x"}))
	if err == nil {
		t.Fatal("write with Write=false must be rejected")
	}
	if !errors.Is(err, contract.ErrCapability) {
		t.Fatalf("err = %v, want contract.ErrCapability", err)
	}
}

// newWriteTool resolves the standard-API tool instance.
func newWriteTool() contract.Callable { return AllCallables()[0] }

func TestToolName(t *testing.T) {
	p := New()
	tools, err := p.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(tools))
	}
	if tools[0].Name() != "write" {
		t.Errorf("expected name 'write', got %q", tools[0].Name())
	}
}

// TestWriteFile_ReturnsVersionFingerprint: a successful write reports the
// file's version fingerprint so a later guarded edit can verify freshness.
func TestWriteFile_ReturnsVersionFingerprint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "v.txt")
	wt := newWriteTool()
	result, err := wt.Run(context.Background(), nil, makeArgs(map[string]any{"path": path, "content": "v1"}))
	if err != nil {
		t.Fatal(err)
	}
	var tr toolutil.ToolResult
	if err := json.Unmarshal([]byte(result), &tr); err != nil {
		t.Fatal(err)
	}
	data, ok := tr.Data.(map[string]any)
	if !ok || data["version"] == nil || data["version"] == "" {
		t.Fatalf("write result must carry a version fingerprint, got %+v", tr.Data)
	}
}

// TestWriteFile_StaleVersionRejected: writing with an expect_version that
// no longer matches rejects the write and leaves the file untouched.
func TestWriteFile_StaleVersionRejected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.txt")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	wt := newWriteTool()

	// Fresh expectation: the write succeeds and reports the new version.
	out, err := wt.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "content": "edited", "expect_version": "bogus",
	}))
	if err == nil {
		t.Fatalf("stale write = nil (%s), want rejection", out)
	}
	if !toolutil.IsStaleVersion(err) {
		t.Fatalf("stale error = %T %v, want StaleVersionError", err, err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "original" {
		t.Fatalf("stale write must not mutate the file, got %q", string(data))
	}
}

// TestWriteFile_CreateIfAbsent: the create_if_absent guard refuses to
// clobber an existing file.
func TestWriteFile_CreateIfAbsent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c.txt")
	if err := os.WriteFile(path, []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	wt := newWriteTool()
	if _, err := wt.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": path, "content": "new", "create_if_absent": true,
	})); err == nil {
		t.Fatal("create_if_absent on an existing file must be rejected")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "existing" {
		t.Fatalf("create_if_absent must not mutate the file, got %q", string(data))
	}
	// On an absent file it creates normally.
	absent := filepath.Join(dir, "absent.txt")
	if _, err := wt.Run(context.Background(), nil, makeArgs(map[string]any{
		"path": absent, "content": "new", "create_if_absent": true,
	})); err != nil {
		t.Fatalf("create_if_absent on an absent file = %v, want nil", err)
	}
}

// TestWriteFile_PreservesMode: overwriting must not reset an existing
// file's permission bits (an executable stays executable).
func TestWriteFile_PreservesMode(t *testing.T) {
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
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	wt := newWriteTool()
	if _, err := wt.Run(context.Background(), nil, makeArgs(map[string]any{"path": path, "content": "#!/bin/sh\necho hi\n"})); err != nil {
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

// TestWriteFile_OverwriteKeepsNoTempFiles: an atomic write cleans up its
// temporary file after committing.
func TestWriteFile_OverwriteKeepsNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clean.txt")
	wt := newWriteTool()
	for i := 0; i < 3; i++ {
		if _, err := wt.Run(context.Background(), nil, makeArgs(map[string]any{"path": path, "content": "v"})); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "clean.txt" {
		t.Fatalf("unexpected directory contents: %+v", entries)
	}
}

func TestWriteFile_CreatesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	args := makeArgs(map[string]any{"path": path, "content": "hello world"})

	wt := newWriteTool()
	result, err := wt.Run(context.Background(), nil, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var tr toolutil.ToolResult
	if err := json.Unmarshal([]byte(result), &tr); err != nil {
		t.Fatalf("failed to unmarshal result: %v", err)
	}
	if tr.Status != "ok" {
		t.Errorf("expected status 'ok', got %q", tr.Status)
	}
	if !strings.Contains(tr.Message, "written to") || !strings.Contains(tr.Message, "11") {
		t.Errorf("unexpected message: %q", tr.Message)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if string(data) != "hello world" {
		t.Errorf("expected 'hello world', got %q", string(data))
	}
}

func TestWriteFile_CreatesParentDirs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "nested", "test.txt")
	args := makeArgs(map[string]any{"path": path, "content": "nested"})

	wt := newWriteTool()
	_, err := wt.Run(context.Background(), nil, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Errorf("file was not created at nested path")
	}
}

func TestWriteFile_EmptyContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.txt")
	args := makeArgs(map[string]any{"path": path, "content": ""})

	wt := newWriteTool()
	_, err := wt.Run(context.Background(), nil, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if len(data) != 0 {
		t.Errorf("expected empty file, got %d bytes", len(data))
	}
}

func TestWriteFile_InvalidArgs(t *testing.T) {
	wt := newWriteTool()
	_, err := wt.Run(context.Background(), nil, `{invalid json}`)
	if err == nil {
		t.Error("expected error for invalid JSON, got nil")
	}
}

func TestWriteFile_MissingPath(t *testing.T) {
	wt := newWriteTool()
	_, err := wt.Run(context.Background(), nil, `{"content":"hello"}`)
	if err == nil {
		t.Error("expected error for missing path, got nil")
	}
}

// TestWriteFile_VersionGuardIsAtomicUnderConcurrency: two writers that both
// observed the same version must not both pass the guard. The per-path lock
// makes "check → write" one step; without it both could read the same
// fingerprint and overwrite each other.
//
// TestWriteFile_VersionGuardIsAtomicUnderConcurrency：两个都观察到同一版本的
// 写者不得同时通过守卫。按路径的锁使"校验 → 写入"成为一步；没有它两者可能读到
// 相同指纹并互相覆盖。
func TestWriteFile_VersionGuardIsAtomicUnderConcurrency(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "race.txt")
	if err := os.WriteFile(path, []byte("v0"), 0o644); err != nil {
		t.Fatal(err)
	}
	version, err := toolutil.FileVersion(path)
	if err != nil {
		t.Fatal(err)
	}

	wt := newWriteTool()
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, content := range []string{"v1", "v2"} {
		go func(content string) {
			<-start
			_, err := wt.Run(context.Background(), nil, makeArgs(map[string]any{
				"path": path, "content": content, "expect_version": version,
			}))
			results <- err
		}(content)
	}
	close(start)

	ok, stale := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		switch {
		case err == nil:
			ok++
		case toolutil.IsStaleVersion(err):
			stale++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok != 1 || stale != 1 {
		t.Fatalf("ok=%d stale=%d, want exactly one write admitted and one rejected", ok, stale)
	}
}
