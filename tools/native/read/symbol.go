package read

import (
	"fmt"
	"path/filepath"
	"strings"
)

// symbolRange locates the 1-based inclusive line range of the named
// function/type/method body. The caller decides whether to render it with
// line numbers (display) or verbatim (raw).
//
// symbolRange 定位指定函数/类型/方法体的 1 基闭区间。由调用方决定带行号
// 渲染（display）还是原样返回（raw）。
func symbolRange(path, symbol string, lines []string) (int, int, error) {
	defLine := findDefinition(path, symbol, lines)
	if defLine == -1 {
		return 0, 0, fmt.Errorf("read: symbol %q not found in %s", symbol, path)
	}

	braceStart := -1
	for j := defLine; j < len(lines); j++ {
		if strings.Contains(lines[j], "{") {
			braceStart = j
			break
		}
	}
	if braceStart == -1 {
		// Single-line definition (e.g. Go type alias, const).
		return defLine + 1, defLine + 1, nil
	}

	depth := 0
	bodyEnd := braceStart
	for j := braceStart; j < len(lines); j++ {
		for _, ch := range lines[j] {
			if ch == '{' {
				depth++
			} else if ch == '}' {
				depth--
			}
		}
		if depth == 0 {
			bodyEnd = j
			break
		}
	}
	if depth != 0 {
		bodyEnd = len(lines) - 1
	}

	// Keep the blank separators directly above the definition in view.
	bodyStart := defLine
	for bodyStart > 0 && strings.TrimSpace(lines[bodyStart-1]) == "" {
		bodyStart--
	}
	return bodyStart + 1, bodyEnd + 1, nil
}

// findDefinition returns the index of the first line that both contains the
// symbol name and looks like a definition for the file's language.
//
// findDefinition 返回首个既包含符号名、又符合该语言定义写法的行下标。
func findDefinition(path, symbol string, lines []string) int {
	symLower := strings.ToLower(symbol)
	ext := strings.ToLower(filepath.Ext(path))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.Contains(strings.ToLower(trimmed), symLower) {
			continue
		}
		if isDefinitionLine(trimmed, ext) {
			return i
		}
	}
	return -1
}

// isDefinitionLine reports whether the trimmed line is a definition header
// for the given language extension.
//
// isDefinitionLine 判断去空白后的行是否为给定语言扩展名下的定义头。
func isDefinitionLine(trimmed, ext string) bool {
	switch ext {
	case ".go":
		return strings.HasPrefix(trimmed, "func ") || strings.HasPrefix(trimmed, "func (") ||
			strings.HasPrefix(trimmed, "type ")
	case ".rs":
		return strings.HasPrefix(trimmed, "fn ") || strings.HasPrefix(trimmed, "pub fn ") ||
			strings.HasPrefix(trimmed, "struct ") || strings.HasPrefix(trimmed, "pub struct ") ||
			strings.HasPrefix(trimmed, "enum ") || strings.HasPrefix(trimmed, "pub enum ") ||
			strings.HasPrefix(trimmed, "trait ") || strings.HasPrefix(trimmed, "pub trait ") ||
			strings.HasPrefix(trimmed, "impl")
	case ".py":
		return strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "class ")
	case ".ts", ".tsx", ".js", ".jsx":
		if strings.HasPrefix(trimmed, "function ") || strings.HasPrefix(trimmed, "async function ") ||
			strings.HasPrefix(trimmed, "class ") || strings.HasPrefix(trimmed, "interface ") {
			return true
		}
		return strings.HasPrefix(trimmed, "const ") && strings.Contains(trimmed, "=>")
	case ".java", ".kt", ".kts", ".swift":
		if (strings.HasPrefix(trimmed, "public ") || strings.HasPrefix(trimmed, "private ") ||
			strings.HasPrefix(trimmed, "protected ") || strings.HasPrefix(trimmed, "internal ") ||
			strings.HasPrefix(trimmed, "fun ") || strings.HasPrefix(trimmed, "func ")) &&
			strings.Contains(trimmed, "(") {
			return true
		}
		return strings.HasPrefix(trimmed, "class ") || strings.HasPrefix(trimmed, "interface ") ||
			strings.HasPrefix(trimmed, "enum ") || strings.HasPrefix(trimmed, "struct ")
	default:
		for _, prefix := range []string{"func ", "def ", "class ", "fn ", "function ", "sub ", "struct "} {
			if strings.HasPrefix(trimmed, prefix) {
				return true
			}
		}
		return false
	}
}
