package grep

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/internal/toolexec/utils"
)

// runGrep invokes the public tool surface and decodes the standard result.
func runGrep(t *testing.T, args map[string]any) (utils.ToolResult, string) {
	t.Helper()
	res, err := newGrepTool().Run(context.Background(), nil, makeArgs(args))
	if err != nil {
		t.Fatalf("grep run: %v", err)
	}
	var tr utils.ToolResult
	if err := json.Unmarshal([]byte(res), &tr); err != nil {
		t.Fatalf("decode result: %v (raw=%s)", err, res)
	}
	if tr.Status != "ok" {
		t.Fatalf("expected ok status, got %q (%s)", tr.Status, tr.Message)
	}
	return tr, outputOf(tr)
}

func outputOf(tr utils.ToolResult) string {
	data, _ := tr.Data.(map[string]any)
	out, _ := data["output"].(string)
	return out
}

func matchesOf(tr utils.ToolResult) int {
	data, _ := tr.Data.(map[string]any)
	n, _ := data["matches"].(float64)
	return int(n)
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGrep_InvertMatch(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "alpha\nbeta\ngamma\n")

	tr, out := runGrep(t, map[string]any{"pattern": "alpha|beta", "path": dir, "invert_match": true})
	if matchesOf(tr) != 1 {
		t.Fatalf("expected 1 inverted match, got %d (%s)", matchesOf(tr), out)
	}
	if strings.Contains(out, "alpha") || strings.Contains(out, "beta") {
		t.Errorf("inverted output must not contain matching lines: %q", out)
	}
	if !strings.Contains(out, "gamma") {
		t.Errorf("inverted output must contain non-matching line: %q", out)
	}
}

func TestGrep_WordMatch(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "cat\nconcatenate\ncat.\n")

	tr, out := runGrep(t, map[string]any{"pattern": "cat", "path": dir, "word_match": true})
	if matchesOf(tr) != 2 {
		t.Fatalf("expected 2 word matches, got %d (%s)", matchesOf(tr), out)
	}
	if strings.Contains(out, "concatenate") {
		t.Errorf("word match must not match substring: %q", out)
	}
}

func TestGrep_WholeLine(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "foo\nfoobar\nfoo bar\n")

	tr, out := runGrep(t, map[string]any{"pattern": "foo", "path": dir, "whole_line": true})
	if matchesOf(tr) != 1 {
		t.Fatalf("expected 1 whole-line match, got %d (%s)", matchesOf(tr), out)
	}
	if !strings.Contains(out, "foo\n") || strings.Contains(out, "foobar") {
		t.Errorf("whole-line output wrong: %q", out)
	}
}

func TestGrep_OnlyMatching(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "pre foo mid foo post\n")

	tr, out := runGrep(t, map[string]any{"pattern": "foo", "path": dir, "only_matching": true})
	if matchesOf(tr) != 1 {
		t.Fatalf("expected 1 matching line, got %d (%s)", matchesOf(tr), out)
	}
	if strings.Contains(out, "pre") || strings.Contains(out, "post") {
		t.Errorf("only-matching must print matched parts only: %q", out)
	}
	if strings.Count(out, "foo") < 2 {
		t.Errorf("expected both match parts printed: %q", out)
	}
}

func TestGrep_CountOnly(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "x\nx\nx\n")

	tr, out := runGrep(t, map[string]any{"pattern": "x", "path": dir, "count_only": true})
	if matchesOf(tr) != 3 {
		t.Fatalf("expected 3 matches, got %d (%s)", matchesOf(tr), out)
	}
	if !strings.Contains(out, "3") {
		t.Errorf("count output must include count: %q", out)
	}
}

func TestGrep_FilesWithMatches(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "hit.txt", "needle\n")
	writeFile(t, dir, "miss.txt", "hay\n")

	_, out := runGrep(t, map[string]any{"pattern": "needle", "path": dir, "files_with_matches": true})
	if !strings.Contains(out, "hit.txt") {
		t.Errorf("expected hit.txt in files-with-matches: %q", out)
	}
	if strings.Contains(out, "miss.txt") {
		t.Errorf("miss.txt must not appear: %q", out)
	}
}

func TestGrep_FilesWithoutMatches(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "hit.txt", "needle\n")
	writeFile(t, dir, "miss.txt", "hay\n")

	_, out := runGrep(t, map[string]any{"pattern": "needle", "path": dir, "files_without_matches": true})
	if !strings.Contains(out, "miss.txt") {
		t.Errorf("expected miss.txt in files-without-matches: %q", out)
	}
	if strings.Contains(out, "hit.txt") {
		t.Errorf("hit.txt must not appear: %q", out)
	}
}

func TestGrep_MultiplePatterns(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "foo\nbar\nbaz\n")

	tr, out := runGrep(t, map[string]any{"patterns": []string{"foo", "baz"}, "path": dir})
	if matchesOf(tr) != 2 {
		t.Fatalf("expected 2 matches from patterns, got %d (%s)", matchesOf(tr), out)
	}
}

func TestGrep_LiteralSpecialChars(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "a.b\naxb\n")

	tr, out := runGrep(t, map[string]any{"pattern": "a.b", "path": dir, "literal": true})
	if matchesOf(tr) != 1 {
		t.Fatalf("expected literal match only for a.b, got %d (%s)", matchesOf(tr), out)
	}
	if strings.Contains(out, "axb") {
		t.Errorf("literal mode must not treat '.' as wildcard: %q", out)
	}
}

func TestGrep_CaseModes(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "Hello\nhello\nHELLO\n")

	if tr, _ := runGrep(t, map[string]any{"pattern": "hello", "path": dir}); matchesOf(tr) != 3 {
		t.Errorf("smart case should ignore case for lowercase pattern, got %d", matchesOf(tr))
	}
	if tr, _ := runGrep(t, map[string]any{"pattern": "hello", "path": dir, "case": "sensitive"}); matchesOf(tr) != 1 {
		t.Errorf("sensitive case should match 1, got %d", matchesOf(tr))
	}
	if tr, _ := runGrep(t, map[string]any{"pattern": "HeLLo", "path": dir, "case": "insensitive"}); matchesOf(tr) != 3 {
		t.Errorf("insensitive case should match 3, got %d", matchesOf(tr))
	}
}

func TestGrep_MaxCountPerFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "x\nx\nx\nx\nx\n")

	tr, _ := runGrep(t, map[string]any{"pattern": "x", "path": dir, "max_count": 2})
	if matchesOf(tr) != 2 {
		t.Fatalf("expected max_count 2, got %d", matchesOf(tr))
	}
}

func TestGrep_ContextLines(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "one\ntwo\nMATCH\nfour\nfive\n")

	_, out := runGrep(t, map[string]any{"pattern": "MATCH", "path": dir, "before_context": 1, "after_context": 1})
	for _, want := range []string{"two", "MATCH", "four"} {
		if !strings.Contains(out, want) {
			t.Errorf("context output missing %q: %q", want, out)
		}
	}
	if strings.Contains(out, "one\n") || strings.Contains(out, "five\n") {
		t.Errorf("output must not include out-of-range context: %q", out)
	}
}

func TestGrep_ByteOffset(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "abc\ndef\n")

	_, out := runGrep(t, map[string]any{"pattern": "def", "path": dir, "byte_offset": true})
	if !strings.Contains(out, "4") {
		t.Errorf("expected byte offset 4 in output: %q", out)
	}
}

func TestGrep_IncludeGlob(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.go", "needle\n")
	writeFile(t, dir, "b.txt", "needle\n")

	tr, out := runGrep(t, map[string]any{"pattern": "needle", "path": dir, "include": "*.go"})
	if matchesOf(tr) != 1 {
		t.Fatalf("expected only go file searched, got %d (%s)", matchesOf(tr), out)
	}
	if strings.Contains(out, "b.txt") {
		t.Errorf("txt file must be excluded: %q", out)
	}
}

func TestGrep_LineNumbersDisabled(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "hello\n")

	_, out := runGrep(t, map[string]any{"pattern": "hello", "path": dir, "line_numbers": false})
	if strings.Contains(out, "1:") {
		t.Errorf("line numbers should be disabled: %q", out)
	}
}

func TestGrep_NoFilename(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "hello\n")

	_, out := runGrep(t, map[string]any{"pattern": "hello", "path": dir, "no_filename": true})
	if strings.Contains(out, "a.txt") {
		t.Errorf("filename should be suppressed: %q", out)
	}
}

func TestGrep_MaxResultsZeroIsUnlimited(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 0; i < 120; i++ {
		b.WriteString("x\n")
	}
	writeFile(t, dir, "a.txt", b.String())

	tr, _ := runGrep(t, map[string]any{"pattern": "x", "path": dir, "max_results": 0})
	if matchesOf(tr) != 120 {
		t.Fatalf("max_results=0 should be unlimited, got %d", matchesOf(tr))
	}
}

func TestGrep_InvalidCaseMode(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "x\n")
	if _, err := newGrepTool().Run(context.Background(), nil, makeArgs(map[string]any{"pattern": "x", "path": dir, "case": "bogus"})); err == nil {
		t.Error("expected error for invalid case mode")
	}
}
func TestGrep_RespectsGitignore(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".gitignore", "ignored.txt\n")
	writeFile(t, dir, "ignored.txt", "needle\n")
	writeFile(t, dir, "kept.txt", "needle\n")

	tr, out := runGrep(t, map[string]any{"pattern": "needle", "path": dir})
	if matchesOf(tr) != 1 || strings.Contains(out, "ignored.txt") {
		t.Fatalf("gitignore not respected: matches=%d out=%q", matchesOf(tr), out)
	}
	tr, out = runGrep(t, map[string]any{"pattern": "needle", "path": dir, "no_ignore": true})
	if matchesOf(tr) != 2 {
		t.Fatalf("no_ignore should search ignored files: matches=%d out=%q", matchesOf(tr), out)
	}
}

func TestGrep_HiddenFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".secret", "needle\n")
	writeFile(t, dir, "open.txt", "needle\n")

	tr, _ := runGrep(t, map[string]any{"pattern": "needle", "path": dir})
	if matchesOf(tr) != 1 {
		t.Fatalf("hidden files should be skipped by default, got %d", matchesOf(tr))
	}
	tr, _ = runGrep(t, map[string]any{"pattern": "needle", "path": dir, "hidden": true})
	if matchesOf(tr) != 2 {
		t.Fatalf("hidden=true should search hidden files, got %d", matchesOf(tr))
	}
}

func TestGrep_ExcludeGlob(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.go", "needle\n")
	writeFile(t, dir, "a_test.go", "needle\n")

	tr, out := runGrep(t, map[string]any{"pattern": "needle", "path": dir, "exclude": "*_test.go"})
	if matchesOf(tr) != 1 || strings.Contains(out, "a_test.go") {
		t.Fatalf("exclude glob wrong: matches=%d out=%q", matchesOf(tr), out)
	}
}

func TestGrep_MaxDepth(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "top.txt", "needle\n")
	writeFile(t, dir, "sub/deep.txt", "needle\n")

	tr, out := runGrep(t, map[string]any{"pattern": "needle", "path": dir, "max_depth": 1})
	if matchesOf(tr) != 1 || strings.Contains(out, "deep.txt") {
		t.Fatalf("max_depth=1 wrong: matches=%d out=%q", matchesOf(tr), out)
	}
}

func TestGrep_TypeFilter(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.go", "needle\n")
	writeFile(t, dir, "b.txt", "needle\n")

	tr, out := runGrep(t, map[string]any{"pattern": "needle", "path": dir, "type": "go"})
	if matchesOf(tr) != 1 || strings.Contains(out, "b.txt") {
		t.Fatalf("type filter wrong: matches=%d out=%q", matchesOf(tr), out)
	}
}

func TestGrep_TotalCapExact(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "x\nx\nx\n")
	writeFile(t, dir, "b.txt", "x\nx\nx\n")

	tr, _ := runGrep(t, map[string]any{"pattern": "x", "path": dir, "max_results": 4})
	if matchesOf(tr) != 4 {
		t.Fatalf("expected exact total cap of 4, got %d", matchesOf(tr))
	}
}

func TestGrep_OnlyMatchingMultiplePatterns(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "abc\n")

	_, out := runGrep(t, map[string]any{"patterns": []string{"ab", "bc"}, "path": dir, "only_matching": true})
	// Combined alternation scans left-to-right (grep semantics): "ab" wins,
	// then no further match after it.
	if strings.Count(out, "ab") != 1 || strings.Contains(out, "bc") {
		t.Fatalf("only_matching multi-pattern output wrong: %q", out)
	}
}

func TestGrep_WordMatchUnicode(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "café\ncat\n")

	tr, out := runGrep(t, map[string]any{"pattern": "caf", "path": dir, "word_match": true})
	if matchesOf(tr) != 0 {
		t.Fatalf("caf must not match inside café, got %d (%s)", matchesOf(tr), out)
	}
}

func TestGrep_FilesWithAndWithoutConflict(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "x\n")
	_, err := newGrepTool().Run(context.Background(), nil, makeArgs(map[string]any{
		"pattern": "x", "path": dir, "files_with_matches": true, "files_without_matches": true,
	}))
	if err == nil {
		t.Error("expected error for conflicting file-list modes")
	}
}
