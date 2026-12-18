package grep

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-gocel/gocel/internal/toolexec/utils"
)

// formatResults renders the collected matches and wraps them in the standard
// tool result envelope.
//
// formatResults 渲染收集到的匹配，并包装为标准工具结果信封。
func formatResults(results []fileMatches, o *grepOptions, withNames, truncated bool) string {
	if len(results) == 0 && !o.filesWithoutMatches {
		return noMatchResult(o)
	}

	total := 0
	for _, fm := range results {
		total += fm.Count
	}
	data := map[string]any{
		"matches": total,
		"files":   len(results),
		"output":  renderResults(results, o, withNames),
		"mode":    o.modeName(),
	}
	if truncated {
		data["truncated"] = true
	}
	return utils.FormatResult(resultMessage(o, total, len(results)), data)
}

// grepSingleFile searches one explicit file path.
//
// grepSingleFile 搜索单个显式文件路径。
func (t *grepTool) grepSingleFile(ctx context.Context, o *grepOptions, path string) (string, error) {
	fm, err := searchFile(ctx, path, o)
	if err != nil {
		return "", fmt.Errorf("grep: %w", err)
	}
	results := make([]fileMatches, 0, 1)
	if o.keepFile(fm) {
		results = append(results, fm)
	}
	// Like grep, a single explicit file prints no name header unless -H.
	return formatResults(results, o, o.withFilename && !o.noFilename, false), nil
}

// noMatchResult is the honest zero-hit answer.
//
// noMatchResult 是诚实的零命中答案。
func noMatchResult(o *grepOptions) string {
	return utils.FormatResult(
		fmt.Sprintf("grep: no matches found for %s", o.patternLabel()),
		map[string]any{
			"matches": 0,
			"files":   0,
			"output":  "",
			"mode":    o.modeName(),
		})
}

// resultMessage renders the human-readable summary.
//
// resultMessage 渲染人类可读的摘要。
func resultMessage(o *grepOptions, total, files int) string {
	switch o.modeName() {
	case "files_with_matches":
		return fmt.Sprintf("%d files with matches", files)
	case "files_without_matches":
		return fmt.Sprintf("%d files without matches", files)
	case "count":
		return fmt.Sprintf("counted %d matches in %d files", total, files)
	default:
		return fmt.Sprintf("found %d matches in %d files", total, files)
	}
}

// renderResults dispatches on the output mode.
//
// renderResults 按输出模式分派。
func renderResults(results []fileMatches, o *grepOptions, withNames bool) string {
	var b strings.Builder
	switch {
	case o.filesWithMatches, o.filesWithoutMatches:
		for _, fm := range results {
			b.WriteString(fm.Path)
			b.WriteByte('\n')
		}
	case o.countOnly:
		for _, fm := range results {
			fmt.Fprintf(&b, "%s:%d\n", fm.Path, fm.Count)
		}
	default:
		for i, fm := range results {
			if i > 0 && withNames {
				b.WriteByte('\n')
			}
			renderFile(&b, fm, o, withNames)
		}
	}
	return b.String()
}

// renderFile renders one file's matches with optional name header.
//
// renderFile 渲染单个文件的匹配，带可选文件名头。
func renderFile(b *strings.Builder, fm fileMatches, o *grepOptions, withNames bool) {
	if withNames {
		b.WriteString(fm.Path)
		b.WriteString(":\n")
	}
	for _, m := range fm.Matches {
		if m.Type == "separator" {
			b.WriteString("--\n")
			continue
		}
		b.WriteString(entryPrefix(m, o))
		b.WriteString(m.Line)
		b.WriteByte('\n')
	}
}

// entryPrefix renders the optional byte-offset and line-number prefixes.
//
// entryPrefix 渲染可选的字节偏移与行号前缀。
func entryPrefix(m lineMatch, o *grepOptions) string {
	var b strings.Builder
	if o.byteOffset {
		fmt.Fprintf(&b, "%d:", m.ByteOffset)
	}
	if o.lineNumbers {
		sep := ":"
		switch m.Type {
		case "before":
			sep = "-"
		case "after":
			sep = ">"
		}
		fmt.Fprintf(&b, "%d%s", m.LineNum, sep)
	}
	return b.String()
}
