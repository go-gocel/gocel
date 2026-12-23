package read

import (
	"fmt"
	"path/filepath"
	"strings"
)

const skeletonThreshold = maxReadLines // show skeleton above the default display line cap
const maxSkeletonLines = 100  // max lines in skeleton representation

// generateSkeleton creates a structural overview of the file
func generateSkeleton(path string, lines []string, totalLines int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "File: %s (%d lines, showing skeleton — use offset/limit or force=true to read specific sections)\n\n", path, totalLines)

	ext := strings.ToLower(filepath.Ext(path))
	sections := collectSections(lines, ext)

	if len(sections) == 0 {
		return fallbackSkeleton(lines, totalLines, &b)
	}

	renderSkeleton(&b, path, totalLines, sections)
	return b.String()
}

// section represents a single structural element in the skeleton view.
type section struct {
	lineNum int
	text    string
	kind    string // "import", "func", "type", "struct", "interface", etc.
}

// collectSections scans lines and returns structural elements for the given file extension.
func collectSections(lines []string, ext string) []section {
	handlers := map[string]func(string, int, string) *section{
		".go":   collectGoSection,
		".rs":   collectRustSection,
		".py":   collectPythonSection,
		".ts":   collectTSSection,
		".tsx":  collectTSSection,
		".js":   collectTSSection,
		".jsx":  collectTSSection,
		".java": collectJavaSection,
	}

	handler := handlers[ext]
	if handler != nil {
		return collectWithHandler(lines, handler)
	}
	return collectGenericSections(lines)
}

// collectWithHandler runs the given handler on each line and collects non-nil results.
func collectWithHandler(lines []string, fn func(string, int, string) *section) []section {
	var sections []section
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if s := fn(trimmed, i, lines[i]); s != nil {
			sections = append(sections, *s)
		}
	}
	return sections
}

func collectGoSection(trimmed string, _ int, _ string) *section {
	switch {
	case strings.HasPrefix(trimmed, "func ") || strings.HasPrefix(trimmed, "func ("):
		return &section{kind: "func", text: trimmed}
	case strings.HasPrefix(trimmed, "type "):
		return &section{kind: "type", text: trimmed}
	case strings.HasPrefix(trimmed, "import") && trimmed != "import (":
		return &section{kind: "import", text: trimmed}
	}
	return nil
}

func collectRustSection(trimmed string, _ int, line string) *section {
	switch {
	case strings.HasPrefix(trimmed, "fn "):
		return &section{kind: "func", text: trimmed}
	case strings.HasPrefix(trimmed, "struct "):
		return &section{kind: "struct", text: trimmed}
	case strings.HasPrefix(trimmed, "enum "):
		return &section{kind: "enum", text: trimmed}
	case strings.HasPrefix(trimmed, "impl"):
		return &section{kind: "impl", text: trimmed}
	case strings.HasPrefix(trimmed, "trait "):
		return &section{kind: "trait", text: trimmed}
	case strings.HasPrefix(trimmed, "use "):
		return &section{kind: "import", text: trimmed}
	case strings.HasPrefix(trimmed, "mod "):
		return &section{kind: "mod", text: trimmed}
	case strings.HasPrefix(trimmed, "pub ") && (strings.Contains(trimmed, " fn ") || strings.Contains(trimmed, " struct ") || strings.Contains(trimmed, " enum ") || strings.Contains(trimmed, " trait ") || strings.Contains(trimmed, " type ")):
		return &section{kind: "pub", text: trimmed}
	}
	return nil
}

func collectPythonSection(trimmed string, _ int, _ string) *section {
	switch {
	case strings.HasPrefix(trimmed, "def "):
		return &section{kind: "def", text: trimmed}
	case strings.HasPrefix(trimmed, "class "):
		return &section{kind: "class", text: trimmed}
	case strings.HasPrefix(trimmed, "import ") || strings.HasPrefix(trimmed, "from "):
		return &section{kind: "import", text: trimmed}
	}
	return nil
}

func collectTSSection(trimmed string, _ int, _ string) *section {
	switch {
	case strings.HasPrefix(trimmed, "function ") || strings.HasPrefix(trimmed, "async function "):
		return &section{kind: "func", text: trimmed}
	case strings.HasPrefix(trimmed, "class "):
		return &section{kind: "class", text: trimmed}
	case strings.HasPrefix(trimmed, "interface "):
		return &section{kind: "interface", text: trimmed}
	case strings.HasPrefix(trimmed, "type ") && strings.Contains(trimmed, "="):
		return &section{kind: "type", text: trimmed}
	case strings.HasPrefix(trimmed, "export "):
		return &section{kind: "export", text: trimmed}
	case strings.HasPrefix(trimmed, "import "):
		return &section{kind: "import", text: trimmed}
	case strings.HasPrefix(trimmed, "const ") && strings.Contains(trimmed, "=>"):
		return &section{kind: "func", text: trimmed}
	}
	return nil
}

func collectJavaSection(trimmed string, _ int, _ string) *section {
	if strings.HasPrefix(trimmed, "public ") || strings.HasPrefix(trimmed, "private ") || strings.HasPrefix(trimmed, "protected ") {
		if strings.Contains(trimmed, "(") && strings.Contains(trimmed, ")") {
			return &section{kind: "func", text: trimmed}
		} else if strings.Contains(trimmed, " class ") || strings.Contains(trimmed, " interface ") || strings.Contains(trimmed, " enum ") {
			return &section{kind: "type", text: trimmed}
		}
	} else if strings.HasPrefix(trimmed, "class ") || strings.HasPrefix(trimmed, "interface ") {
		return &section{kind: "type", text: trimmed}
	} else if strings.HasPrefix(trimmed, "import ") {
		return &section{kind: "import", text: trimmed}
	}
	return nil
}

func collectGenericSections(lines []string) []section {
	var sections []section
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "func") || strings.HasPrefix(trimmed, "def ") ||
			strings.HasPrefix(trimmed, "class ") || strings.HasPrefix(trimmed, "type ") ||
			strings.HasPrefix(trimmed, "struct ") || strings.HasPrefix(trimmed, "interface ") ||
			strings.HasPrefix(trimmed, "enum ") || strings.HasPrefix(trimmed, "trait ") ||
			strings.HasPrefix(trimmed, "impl ") || strings.HasPrefix(trimmed, "import ") ||
			strings.HasPrefix(trimmed, "package ") || strings.HasPrefix(trimmed, "export ") ||
			strings.HasPrefix(trimmed, "module ") || strings.HasPrefix(trimmed, "namespace ") ||
			strings.HasPrefix(trimmed, "#include") || strings.HasPrefix(trimmed, "#define") ||
			strings.HasPrefix(trimmed, "using ") || strings.HasPrefix(trimmed, "# ") ||
			strings.HasPrefix(trimmed, "// ") {
			kind := "section"
			for _, prefix := range []string{"func", "def ", "class", "struct", "interface", "enum", "trait", "impl", "type"} {
				if strings.HasPrefix(trimmed, prefix) {
					kind = "decl"
					break
				}
			}
			if strings.HasPrefix(trimmed, "import ") || strings.HasPrefix(trimmed, "using ") ||
				strings.HasPrefix(trimmed, "#include") || strings.HasPrefix(trimmed, "package ") {
				kind = "import"
			}
			sections = append(sections, section{lineNum: i + 1, text: trimmed, kind: kind})
		}
	}
	return sections
}

// fallbackSkeleton renders every Nth line when no structural elements are found.
func fallbackSkeleton(lines []string, totalLines int, b *strings.Builder) string {
	step := totalLines / maxSkeletonLines
	if step < 1 {
		step = 1
	}
	fmt.Fprintf(b, "[No structural elements detected — showing every %dth line]\n", step)
	for i := 0; i < totalLines; i += step {
		fmt.Fprintf(b, "  %d→ %s\n", i+1, lines[i])
	}
	return b.String()
}

// renderSkeleton writes the structural overview including summary counts and element list.
func renderSkeleton(b *strings.Builder, path string, totalLines int, sections []section) {
	lineCount := len(sections)
	if lineCount > maxSkeletonLines {
		lineCount = maxSkeletonLines
		fmt.Fprintf(b, "[Showing first %d of %d structural elements — use offset/limit to read specific sections]\n", maxSkeletonLines, len(sections))
	}

	// Summary by kind
	kindCounts := make(map[string]int)
	for _, s := range sections {
		kindCounts[s.kind]++
	}
	kindNames := map[string]string{
		"func": "functions", "def": "functions", "class": "classes",
		"struct": "structs", "interface": "interfaces", "enum": "enums",
		"trait": "traits", "impl": "impl blocks", "mod": "modules",
		"type": "types", "import": "imports", "export": "exports",
		"pub": "pub items", "section": "sections", "decl": "declarations",
	}
	var summaryParts []string
	for kind, count := range kindCounts {
		name := kindNames[kind]
		if name == "" {
			name = kind
		}
		summaryParts = append(summaryParts, fmt.Sprintf("%d %s", count, name))
	}
	fmt.Fprintf(b, "Summary: %s\n\n", strings.Join(summaryParts, ", "))

	for i := 0; i < lineCount && i < len(sections); i++ {
		s := sections[i]
		fmt.Fprintf(b, "  %d| [%s] %s\n", s.lineNum, s.kind, s.text)
	}

	if len(sections) > maxSkeletonLines {
		fmt.Fprintf(b, "\n... and %d more structural elements. Use offset/limit to read sections of interest.\n", len(sections)-maxSkeletonLines)
	}
	fmt.Fprintf(b, "\nTo read a specific section, use: read(path=%q, offset=<line>, limit=<count>); add raw=true for edit-ready text.", path)
}
