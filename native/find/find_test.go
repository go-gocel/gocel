package find

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/toolutil"
)

func newFindTool(t *testing.T) contract.Callable {
	t.Helper()
	return AllCallables()[0]
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// runFind invokes the tool and decodes the standard result envelope.
func runFind(t *testing.T, args map[string]any) toolutil.ToolResult {
	t.Helper()
	data, _ := json.Marshal(args)
	out, err := newFindTool(t).Run(context.Background(), nil, string(data))
	if err != nil {
		t.Fatalf("run find: %v", err)
	}
	var result toolutil.ToolResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("decode result %q: %v", out, err)
	}
	return result
}

func filesOf(t *testing.T, result toolutil.ToolResult) []string {
	t.Helper()
	data, ok := result.Data.(map[string]any)
	if !ok {
		t.Fatalf("result data has type %T, want object", result.Data)
	}
	raw, ok := data["files"].([]any)
	if !ok {
		t.Fatalf("result data.files has type %T, want array", data["files"])
	}
	files := make([]string, len(raw))
	for i, v := range raw {
		files[i] = v.(string)
	}
	return files
}

func TestToolName(t *testing.T) {
	p := New()
	tools, err := p.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name() != "find" {
		t.Fatalf("expected single tool named find, got %v", tools)
	}
}

// A bare pattern matches only the top level; recursion requires "**".
func TestFind_TopLevelPatternDoesNotRecurse(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.go"), "package a")
	writeFile(t, filepath.Join(dir, "sub", "b.go"), "package b")

	result := runFind(t, map[string]any{"pattern": "*.go", "path": dir})
	files := filesOf(t, result)
	if len(files) != 1 || filepath.Base(files[0]) != "a.go" {
		t.Fatalf("expected only top-level a.go, got %v", files)
	}
}

func TestFind_DoubleStarRecurses(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.go"), "package a")
	writeFile(t, filepath.Join(dir, "sub", "b.go"), "package b")
	writeFile(t, filepath.Join(dir, "sub", "deep", "c.go"), "package c")
	writeFile(t, filepath.Join(dir, "sub", "d.txt"), "text")

	result := runFind(t, map[string]any{"pattern": "**/*.go", "path": dir})
	if got := len(filesOf(t, result)); got != 3 {
		t.Fatalf("expected 3 go files, got %d: %v", got, filesOf(t, result))
	}
}

func TestFind_MissingPathIsEmptyNotError(t *testing.T) {
	result := runFind(t, map[string]any{"pattern": "**/*.go", "path": filepath.Join(t.TempDir(), "nope")})
	if got := len(filesOf(t, result)); got != 0 {
		t.Fatalf("expected no files, got %v", filesOf(t, result))
	}
	if result.Message != "find: no files matched" {
		t.Fatalf("unexpected message %q", result.Message)
	}
}

func TestFind_NoMatch(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.go"), "package a")

	result := runFind(t, map[string]any{"pattern": "*.xyz", "path": dir})
	files := filesOf(t, result)
	if len(files) != 0 {
		t.Fatalf("expected empty files, got %v", files)
	}
	data := result.Data.(map[string]any)
	if total, _ := data["total"].(float64); total != 0 {
		t.Fatalf("expected total 0, got %v", data["total"])
	}
}

func TestFind_InvalidArgs(t *testing.T) {
	if _, err := newFindTool(t).Run(context.Background(), nil, "not json"); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestFind_EmptyPattern(t *testing.T) {
	if _, err := newFindTool(t).Run(context.Background(), nil, `{"pattern":"  "}`); err == nil {
		t.Fatal("expected error for blank pattern")
	}
}

// .gitignore is honored by default; no_ignore bypasses it.
func TestFind_RespectsGitignore(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".gitignore"), "ignored.go\n")
	writeFile(t, filepath.Join(dir, "kept.go"), "package kept")
	writeFile(t, filepath.Join(dir, "ignored.go"), "package ignored")

	files := filesOf(t, runFind(t, map[string]any{"pattern": "**/*.go", "path": dir}))
	if len(files) != 1 || filepath.Base(files[0]) != "kept.go" {
		t.Fatalf("expected gitignore to hide ignored.go, got %v", files)
	}

	files = filesOf(t, runFind(t, map[string]any{"pattern": "**/*.go", "path": dir, "no_ignore": true}))
	if len(files) != 2 {
		t.Fatalf("expected no_ignore to return both files, got %v", files)
	}
}

// Negation re-includes a file excluded by an earlier rule.
func TestFind_GitignoreNegation(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".gitignore"), "*.log\n!keep.log\n")
	writeFile(t, filepath.Join(dir, "a.log"), "a")
	writeFile(t, filepath.Join(dir, "keep.log"), "keep")

	files := filesOf(t, runFind(t, map[string]any{"pattern": "*.log", "path": dir}))
	if len(files) != 1 || filepath.Base(files[0]) != "keep.log" {
		t.Fatalf("expected only keep.log, got %v", files)
	}
}

// A nested .gitignore applies to its own subtree only.
func TestFind_NestedGitignore(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "root.go"), "package root")
	writeFile(t, filepath.Join(dir, "sub", ".gitignore"), "secret.go\n")
	writeFile(t, filepath.Join(dir, "sub", "secret.go"), "package secret")
	writeFile(t, filepath.Join(dir, "sub", "public.go"), "package public")

	files := filesOf(t, runFind(t, map[string]any{"pattern": "**/*.go", "path": dir}))
	if got := len(files); got != 2 {
		t.Fatalf("expected 2 files, got %d: %v", got, files)
	}
	for _, f := range files {
		if filepath.Base(f) == "secret.go" {
			t.Fatalf("nested .gitignore rule was not applied: %v", files)
		}
	}
}

// Dotfiles and dot-directories are hidden unless requested.
func TestFind_HiddenFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "visible.yml"), "a: 1")
	writeFile(t, filepath.Join(dir, ".hidden", "config.yml"), "a: 2")

	files := filesOf(t, runFind(t, map[string]any{"pattern": "**/*.yml", "path": dir}))
	if len(files) != 1 || filepath.Base(files[0]) != "visible.yml" {
		t.Fatalf("expected only visible.yml, got %v", files)
	}

	files = filesOf(t, runFind(t, map[string]any{"pattern": "**/*.yml", "path": dir, "hidden": true}))
	if len(files) != 2 {
		t.Fatalf("expected hidden files when hidden=true, got %v", files)
	}
}

// Deprecated VCS/dependency directories are never traversed.
func TestFind_SkipsNoiseDirs(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".git", "config"), "[core]")
	writeFile(t, filepath.Join(dir, "node_modules", "pkg", "index.js"), "module")
	writeFile(t, filepath.Join(dir, "src", "main.go"), "package main")

	files := filesOf(t, runFind(t, map[string]any{"pattern": "**/*", "path": dir, "hidden": true, "no_ignore": true}))
	if len(files) != 1 || filepath.Base(files[0]) != "main.go" {
		t.Fatalf("expected only src/main.go, got %v", files)
	}
}

// Results are newest-first and capped by limit.
func TestFind_SortedNewestFirstAndCapped(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-time.Hour)
	for i, name := range []string{"a.go", "b.go", "c.go", "d.go", "e.go"} {
		p := filepath.Join(dir, name)
		writeFile(t, p, "package x")
		mod := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	result := runFind(t, map[string]any{"pattern": "*.go", "path": dir, "limit": 2})
	files := filesOf(t, result)
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %v", files)
	}
	if filepath.Base(files[0]) != "e.go" || filepath.Base(files[1]) != "d.go" {
		t.Fatalf("expected e.go then d.go, got %v", files)
	}
	data := result.Data.(map[string]any)
	if total, _ := data["total"].(float64); total != 5 {
		t.Fatalf("expected total 5, got %v", data["total"])
	}
	if truncated, _ := data["truncated"].(bool); !truncated {
		t.Fatal("expected truncated=true")
	}
}

func TestFind_NotTruncatedWithinLimit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.go"), "package a")

	data := runFind(t, map[string]any{"pattern": "*.go", "path": dir}).Data.(map[string]any)
	if truncated, _ := data["truncated"].(bool); truncated {
		t.Fatal("expected truncated=false when within limit")
	}
}

// A single-file path still matches, using its basename.
func TestFind_SingleFilePath(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "one.go")
	writeFile(t, file, "package one")

	if got := len(filesOf(t, runFind(t, map[string]any{"pattern": "*.go", "path": file}))); got != 1 {
		t.Fatalf("expected the file to match, got %d", got)
	}
	if got := len(filesOf(t, runFind(t, map[string]any{"pattern": "*.txt", "path": file}))); got != 0 {
		t.Fatalf("expected no match for *.txt, got %d", got)
	}
}
