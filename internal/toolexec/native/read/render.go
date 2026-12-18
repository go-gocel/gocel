package read

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/go-gocel/gocel/internal/toolexec/utils"
)

// formatReadResult wraps content with the shared read metadata. The version
// fingerprint enables read-before-edit: write/edit accept it as
// expect_version and reject the change if the file moved on (DSH
// fs-observation-policy). Best-effort: a stat failure omits the field rather
// than failing the read.
//
// formatReadResult 用统一的 read 元数据包裹内容。版本指纹支撑
// read-before-edit：write/edit 以 expect_version 接收，文件被改动即拒绝。
// 尽力而为：stat 失败时省略该字段，而不是让读取失败。
func formatReadResult(path, content string, totalLines, start, end int, skeleton, raw bool, truncated bool, nextOffset int) string {
	meta := map[string]any{
		"path":        path,
		"total_lines": totalLines,
		"start_line":  start,
		"end_line":    end,
		"content":     content,
		"skeleton":    skeleton,
		"raw":         raw,
	}
	if truncated {
		meta["truncated"] = true
		meta["next_offset"] = nextOffset
	}
	if v, err := utils.FileVersion(path); err == nil {
		meta["version"] = v
	}
	mode := ""
	if raw {
		mode = " raw"
	}
	message := fmt.Sprintf("read %s (%d lines%s)", path, totalLines, mode)
	if truncated {
		message = fmt.Sprintf("read %s (%d lines%s, truncated at line %d — continue with offset=%d)",
			path, totalLines, mode, end, nextOffset)
	}
	return utils.FormatResult(message, meta)
}

// sectionBounds returns the 1-based inclusive line range renderSection shows
// for the given offset/limit (start > end means an out-of-range offset).
//
// sectionBounds 返回 renderSection 对给定 offset/limit 展示的 1 基闭区间
// （start > end 表示 offset 越界）。
func sectionBounds(offset, limit, totalLines int) (int, int) {
	start := offset
	if start < 1 {
		start = 1
	}
	end := totalLines
	if limit > 0 && start-1+limit < end {
		end = start - 1 + limit
	}
	return start, end
}

// joinLines returns the 1-based inclusive [start,end] slice of lines joined by
// newlines, re-appending the original trailing newline when the slice reaches
// the end of a file that had one — a raw tail stays copy-exact.
//
// joinLines 返回 1 基闭区间 [start,end] 的行以换行连接；当区间到达含有
// 尾随换行的文件末尾时补回该换行——raw 尾部保持可精确复制。
func joinLines(lines []string, raw string, start, end int) string {
	if start < 1 {
		start = 1
	}
	if end > len(lines) {
		end = len(lines)
	}
	if start > end {
		return ""
	}
	out := strings.Join(lines[start-1:end], "\n")
	if end == len(lines) && strings.HasSuffix(raw, "\n") {
		out += "\n"
	}
	return out
}

// maxReadBytes and maxReadLines bound one model-facing display read, mirroring
// pi's built-in read limits (DEFAULT_MAX_BYTES 50KB / DEFAULT_MAX_LINES 2000 in
// core/tools/truncate.ts). gocel keeps two LLM-facing strengths pi lacks — the
// skeleton view for large files and raw=true for the edit hand-off — so the
// caps only bound a display read that would otherwise flood the context.
//
// maxReadBytes 与 maxReadLines 限制一次面向模型的展示读取，对齐 pi 内置 read
// 的上限（core/tools/truncate.ts 的 50KB / 2000 行）。gocel 保留两项 pi 没有的
// 面向大模型优势——大文件骨架视图与供编辑交接的 raw=true——故上限只约束会
// 淹没上下文的展示读取。
const (
	maxReadBytes = 50 * 1024
	maxReadLines = 2000
)

// rendered is one model-facing read body plus where it stopped, so the caller
// can report truncation and the exact line to continue from.
//
// rendered 是一次面向模型的读取正文及停止位置，使调用方报告截断与继续的
// 确切行号。
type rendered struct {
	content    string
	truncated  bool
	nextOffset int
}

// formatFileOutput decides and renders the output strategy: section, skeleton, or full file.
func formatFileOutput(path string, offset, limit int, force bool, lines []string, totalLines int) rendered {
	if offset > 0 || limit > 0 {
		return renderSection(path, offset, limit, lines, totalLines)
	}
	if totalLines > skeletonThreshold && !force {
		return rendered{content: generateSkeleton(path, lines, totalLines)}
	}
	return renderFullFile(path, lines, totalLines)
}

// budgetEnd returns the last 1-based line that fits the read caps within
// [start,end], and whether the range was cut. At least one line always fits so
// an over-long first line yields content plus a continuation pointer instead
// of an empty body.
//
// budgetEnd 返回 [start,end] 内符合读取上限的最后一个 1 基行号，以及区间是否
// 被截断。至少一行总会保留，使超长首行得到正文加继续指针，而非空正文。
func budgetEnd(start, end int, lines []string) (int, bool) {
	bytes, count, last := 0, 0, start-1
	for i := start; i <= end; i++ {
		lineBytes := len(lines[i-1]) + 1
		if count > 0 && (bytes+lineBytes > maxReadBytes || count == maxReadLines) {
			return last, true
		}
		bytes += lineBytes
		count++
		last = i
	}
	return last, false
}

// renderSection outputs a specific line range of the file.
func renderSection(path string, offset, limit int, lines []string, totalLines int) rendered {
	start := offset
	if start < 1 {
		start = 1
	}
	end := totalLines
	if limit > 0 && start-1+limit < end {
		end = start - 1 + limit
	}
	if start > totalLines {
		return rendered{content: fmt.Sprintf("read: offset %d exceeds file length (%d lines)", offset, totalLines)}
	}
	shown, truncated := budgetEnd(start, end, lines)
	var b strings.Builder
	fmt.Fprintf(&b, "File: %s (%d total lines, showing lines %d-%d)\n\n", path, totalLines, start, shown)
	for i := start; i <= shown; i++ {
		b.WriteString(strconv.Itoa(i))
		b.WriteString("→")
		b.WriteString(lines[i-1])
		b.WriteByte('\n')
	}
	if truncated {
		fmt.Fprintf(&b, "\n[Showing lines %d-%d of %d. Use offset=%d to continue.]\n", start, shown, totalLines, shown+1)
	}
	return rendered{content: b.String(), truncated: truncated, nextOffset: shown + 1}
}

// renderFullFile outputs the entire file content with line numbers.
func renderFullFile(path string, lines []string, totalLines int) rendered {
	shown, truncated := budgetEnd(1, totalLines, lines)
	var b strings.Builder
	fmt.Fprintf(&b, "File: %s (%d lines)\n\n", path, totalLines)
	for i := 1; i <= shown; i++ {
		b.WriteString(strconv.Itoa(i))
		b.WriteString("→")
		b.WriteString(lines[i-1])
		b.WriteByte('\n')
	}
	if truncated {
		fmt.Fprintf(&b, "\n[Showing lines 1-%d of %d. Use offset=%d to continue.]\n", shown, totalLines, shown+1)
	}
	return rendered{content: b.String(), truncated: truncated, nextOffset: shown + 1}
}
