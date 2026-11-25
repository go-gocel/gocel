package toolutil

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// withoutUnixModes skips a test whose subject is a Unix permission bit:
// Windows has none, and Stat reports 0666 for a file created with 0755, so the
// assertion would test the operating system instead of the helper.
//
// withoutUnixModes 跳过主题为 Unix 权限位的测试：Windows 没有权限位，以 0755 创建的文件
// 会被 Stat 报为 0666，故断言等于在测操作系统而非辅助函数。
func withoutUnixModes(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix permission bits to preserve")
	}
}

// TestFilePerm_ExistingModeWins: an existing file's mode is preserved, and
// an absent file falls back to the caller's default.
func TestFilePerm_ExistingModeWins(t *testing.T) {
	withoutUnixModes(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "script.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FilePerm(path, 0o644); got != 0o755 {
		t.Fatalf("existing mode = %o, want 755", got)
	}
	absent := filepath.Join(dir, "absent.txt")
	if got := FilePerm(absent, 0o644); got != 0o644 {
		t.Fatalf("absent mode = %o, want fallback 644", got)
	}
}

// TestWriteFileAtomic_WritesAndOverwrites: the helper creates the file with
// the requested content and replaces existing content in place.
func TestWriteFileAtomic_WritesAndOverwrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := WriteFileAtomic(path, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "first" {
		t.Fatalf("content = %q, want first", data)
	}
	if err := WriteFileAtomic(path, []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "second" {
		t.Fatalf("content = %q, want second", data)
	}
	// No temporary files may survive a successful commit.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "a.txt" {
			t.Fatalf("stray temp file left behind: %q", e.Name())
		}
	}
}

// TestWriteFileAtomic_PreservesMode: the atomic replace carries the mode the
// caller passes (FilePerm supplies the existing one in real callers).
func TestWriteFileAtomic_PreservesMode(t *testing.T) {
	withoutUnixModes(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "keep.sh")
	if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(path, []byte("new"), FilePerm(path, 0o644)); err != nil {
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
