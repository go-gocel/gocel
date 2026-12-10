package find

import (
	"path/filepath"
	"testing"

	"github.com/go-gocel/gocel/tools/util"
)

func TestGitignoreRules(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".gitignore"), "*.log\n!keep.log\n/build/\n/root.go\ntrailing.go   \n")
	writeFile(t, filepath.Join(root, "keep.log"), "")
	writeFile(t, filepath.Join(root, "drop.log"), "")
	writeFile(t, filepath.Join(root, "root.go"), "")
	writeFile(t, filepath.Join(root, "trailing.go"), "")
	writeFile(t, filepath.Join(root, "sub", "deep.log"), "")
	writeFile(t, filepath.Join(root, "sub", ".gitignore"), "parent.go\n")
	writeFile(t, filepath.Join(root, "sub", "parent.go"), "")
	writeFile(t, filepath.Join(root, "sub", "child.go"), "")
	writeFile(t, filepath.Join(root, "sub", "nested", ".gitignore"), "*.tmp\n!keep.tmp\n")
	writeFile(t, filepath.Join(root, "sub", "nested", "x.tmp"), "")
	writeFile(t, filepath.Join(root, "sub", "nested", "keep.tmp"), "")
	writeFile(t, filepath.Join(root, "build", "out.go"), "")

	cases := []struct {
		name  string
		rules util.Gitignore
		file  string
		isDir bool
		want  bool
	}{
		{"deep base name matches", util.LoadGitignore(root), filepath.Join(root, "sub", "deep.log"), false, true},
		{"anchored root file", util.LoadGitignore(root), filepath.Join(root, "root.go"), false, true},
		{"anchored pattern is root-only", util.LoadGitignore(root), filepath.Join(root, "sub", "root.go"), false, false},
		{"dir-only rule skips files", util.LoadGitignore(root), filepath.Join(root, "build"), false, false},
		{"dir-only rule hits directories", util.LoadGitignore(root), filepath.Join(root, "build"), true, true},
		{"negation re-includes", util.LoadGitignore(root), filepath.Join(root, "keep.log"), false, false},
		{"trailing spaces trimmed", util.LoadGitignore(root), filepath.Join(root, "trailing.go"), false, true},
		{"nested overrides parent", util.LoadGitignore(root).Merge(util.LoadGitignore(filepath.Join(root, "sub"))), filepath.Join(root, "sub", "parent.go"), false, true},
		{"sibling scope untouched", util.LoadGitignore(root).Merge(util.LoadGitignore(filepath.Join(root, "sub"))), filepath.Join(root, "child.go"), false, false},
		{"nested negation re-includes", util.LoadGitignore(root).Merge(util.LoadGitignore(filepath.Join(root, "sub"))).Merge(util.LoadGitignore(filepath.Join(root, "sub", "nested"))), filepath.Join(root, "sub", "nested", "keep.tmp"), false, false},
	}
	for _, tc := range cases {
		if got := tc.rules.Ignored(tc.file, tc.isDir); got != tc.want {
			t.Errorf("%s: Ignored(%q, %v) = %v, want %v", tc.name, tc.file, tc.isDir, got, tc.want)
		}
	}
}
