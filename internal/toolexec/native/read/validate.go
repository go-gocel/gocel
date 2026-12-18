package read

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/go-gocel/gocel/internal/toolexec/utils"
)

// validateAndReadFile checks file existence, type, then reads and splits
// content, also returning the exact bytes for raw reads.
//
// validateAndReadFile 校验文件存在与类型后读取并切分行，同时返回精确内容
// 供 raw 读取使用。
func validateAndReadFile(path string) ([]string, string, int, error) {
	if err := validatePath(path); err != nil {
		return nil, "", 0, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", 0, fmt.Errorf("read: read: %w", err)
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines, string(data), len(lines), nil
}

// validatePath checks that the path exists, is not a directory, and is not a binary file.
func validatePath(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			if suggestion := findSimilarFile(path); suggestion != "" {
				return fmt.Errorf("read: file %q not found; did you mean %q", path, suggestion)
			}
			return fmt.Errorf("read: file %q not found", path)
		}
		return fmt.Errorf("read: stat: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("read: %q is a directory, not a file; use find (pattern \"*\") to list its contents", path)
	}
	if utils.IsBinaryFile(path) {
		return fmt.Errorf("read: %q appears to be a binary file; use terminal (ls -l) to check its size", path)
	}
	return nil
}

// findSimilarFile tries to find files close to the given path for "Did you mean?" suggestions
func findSimilarFile(path string) string {
	// Get the base name and dir
	base := strings.ToLower(filepath.Base(path))
	dir := filepath.Dir(path)

	// Remove extension variations for comparison
	baseName := strings.TrimSuffix(base, filepath.Ext(base))

	// Check parent directory for similar files
	entries, err := os.ReadDir(dir)
	if err != nil {
		// Try parent of parent
		parentDir := filepath.Dir(dir)
		entries, err = os.ReadDir(parentDir)
		if err != nil {
			return ""
		}
		dir = parentDir
	}

	// Score candidates by similarity
	type candidate struct {
		name  string
		score int
	}
	var candidates []candidate

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ename := strings.ToLower(e.Name())
		enameBase := strings.TrimSuffix(ename, filepath.Ext(ename))

		// Exact base match (different extension)
		if enameBase == baseName {
			return filepath.Join(dir, e.Name())
		}

		// Prefix/suffix match
		score := 0
		if strings.HasPrefix(enameBase, baseName) || strings.HasPrefix(baseName, enameBase) {
			score += 5
		}
		if strings.Contains(enameBase, baseName) || strings.Contains(baseName, enameBase) {
			score += 3
		}

		// Levenshtein-like: common prefix length
		common := 0
		minLen := len(enameBase)
		if len(baseName) < minLen {
			minLen = len(baseName)
		}
		for i := 0; i < minLen; i++ {
			if enameBase[i] == baseName[i] {
				common++
			} else {
				break
			}
		}
		if common >= 3 {
			score += common
		}

		if score > 0 {
			candidates = append(candidates, candidate{name: e.Name(), score: score})
		}
	}

	if len(candidates) == 0 {
		return ""
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})

	// Return best candidate if score is decent
	if candidates[0].score >= 3 {
		return filepath.Join(dir, candidates[0].name)
	}
	return ""
}
