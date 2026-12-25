package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenLogWriterDefaultsToStderr(t *testing.T) {
	t.Setenv("GOCEL_LOG_FILE", "")
	w, closeFn, err := openLogWriter()
	if err != nil {
		t.Fatalf("openLogWriter: %v", err)
	}
	defer closeFn()
	if w != os.Stderr {
		t.Fatalf("writer = %T, want os.Stderr", w)
	}
}

func TestOpenLogWriterWritesSlogToFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gocel.log")
	t.Setenv("GOCEL_LOG_FILE", path)
	w, closeFn, err := openLogWriter()
	if err != nil {
		t.Fatalf("openLogWriter: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo}))
	logger.Warn("hello", "k", "v")
	closeFn()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(b), "hello") || !strings.Contains(string(b), "k=v") {
		t.Fatalf("file content = %q, want hello and k=v", b)
	}
}
