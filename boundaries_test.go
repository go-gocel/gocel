package gocel_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestModuleBoundaries pins the dependency rules of the module tree: who may
// import whom. It parses every non-test source file and fails on each import
// that crosses a forbidden edge, so a future "just this once" cannot bring
// the tangle back silently.
//
// TestModuleBoundaries 固定模块树的依赖规则：谁能 import 谁。它解析每个非测试源文件，
// 每条越界的 import 都失败，使日后的"就这一次"无法悄悄把缠绕带回来。
func TestModuleBoundaries(t *testing.T) {
	const root = "github.com/go-gocel/gocel/"

	area := func(path string) string { // "tools/native/read" -> "tools"
		return strings.SplitN(strings.TrimPrefix(path, root), "/", 2)[0]
	}

	// Leaves import only the standard library and other leaves.
	leaves := map[string]bool{
		"model": true, "model/transport": true, "channel": true, "admission": true,
		"input": true, "workspace": true, "workspace/pathspec": true, "session": true,
		"event": true, "tools/funcspec": true, "tools/utils": true,
		"loop/step": true, "loop/registry": true, "loop/state": true,
		"loop/conversation": true, "loop/ports": true,
	}
	// The areas a non-leaf area may import, besides its own area.
	mayImport := map[string][]string{
		"tools":     {"model", "workspace", "admission", "channel", "event", "session"},
		"extension": {"tools", "event", "channel", "admission", "model", "session", "input", "workspace"},
		"window":    {"model", "session", "loop/conversation"},
		"turn":      {"event", "model", "session", "loop/conversation", "loop/react"},
		"loop":      {"model", "channel", "admission", "input", "workspace", "session", "event", "tools", "extension"},
		"agent":     {"loop", "model", "tools", "extension", "admission", "input", "workspace", "channel", "event", "session", "bundle"},
		"bundle":    {"tools", "extension", "model", "admission"},
		"gocel":     {"agent", "bundle", "extension/dsl", "turn"},
	}
	// Inside loop: the subpackages may import one another's leaves, never up
	// the chain react <- exec <- (hooks, runctx).
	forbiddenInLoop := map[string][]string{
		"loop/react":  {"loop/exec"},
		"loop/exec":   {"loop/react"},
		"loop/hooks":  {"loop/exec", "loop/react", "loop/runctx"},
		"loop/runctx": {"loop/exec", "loop/react", "loop/hooks"},
	}

	allowed := func(from, to string) bool {
		if area(from) == area(to) {
			return true
		}
		if leaves[from] && !strings.HasPrefix(from, "loop/") {
			return leaves[to]
		}
		if strings.HasPrefix(from, "loop/") {
			if strings.HasPrefix(to, "loop/") {
				for _, bad := range forbiddenInLoop[from] {
					if to == bad {
						return false
					}
				}
				return true
			}
			for _, a := range mayImport["loop"] {
				if area(to) == a {
					return true
				}
			}
			return false
		}
		for _, a := range mayImport[area(from)] {
			if to == a || area(to) == a {
				return true
			}
		}
		return false
	}

	seen := map[string]bool{}
	var violations []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "tmp" || d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		pkg := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(path)), "./")
		if pkg == "." {
			pkg = "gocel"
		}
		for _, imp := range f.Imports {
			to := strings.TrimPrefix(strings.Trim(imp.Path.Value, `"`), root)
			if !strings.HasPrefix(imp.Path.Value, `"`+root) || allowed(pkg, to) {
				continue
			}
			if !seen[pkg+" -> "+to] {
				seen[pkg+" -> "+to] = true
				violations = append(violations, pkg+" -> "+to)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(violations)
	for _, v := range violations {
		t.Errorf("forbidden import: %s", v)
	}
}
