package grep

import (
	"strings"
	"testing"
)

// grep and the find tool share one .gitignore implementation, so a path glob
// hides must be hidden by grep too — including grep's own ancestor-origin
// matching, dot-directories and negation.
//
// grep 与 find 工具共享同一份 .gitignore 实现，故 find 隐藏的路径 grep 也必须
// 隐藏——包括 grep 自身的祖先目录源匹配、点目录与取反。
func TestGrep_GitignoreHiddenTree(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".gitignore", "*.log\n/build/\n!keep.log\n")
	writeFile(t, dir, "keep.go", "needle\n")
	writeFile(t, dir, "keep.log", "needle\n")
	writeFile(t, dir, "drop.log", "needle\n")
	writeFile(t, dir, "sub/deep.log", "needle\n")
	writeFile(t, dir, ".cache/big.log", "needle\n")
	writeFile(t, dir, "build/out.go", "needle\n")

	tr, out := runGrep(t, map[string]any{"pattern": "needle", "path": dir, "hidden": true})
	if matchesOf(tr) != 2 || !strings.Contains(out, "keep.go") || !strings.Contains(out, "keep.log") {
		t.Fatalf("want keep.go and keep.log only, got matches=%d out=%q", matchesOf(tr), out)
	}
	for _, hidden := range []string{"drop.log", "deep.log", "big.log", "out.go"} {
		if strings.Contains(out, hidden) {
			t.Fatalf("gitignored %q leaked into output:\n%s", hidden, out)
		}
	}
}
