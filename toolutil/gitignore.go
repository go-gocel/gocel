package toolutil

import (
	"os"
	"path/filepath"
	"strings"
)

// Gitignore is a parsed .gitignore: an ordered rule list where the last
// matching rule wins, git's own precedence. It is the single implementation
// shared by the file-locating tools, so a path the glob tool hides is a path
// the grep tool hides too.
//
// The zero value ignores nothing and is ready to use.
//
// Gitignore 是解析后的 .gitignore：有序规则列表，最后匹配的规则胜出，即 git
// 自身的优先级。它是定位文件的工具共享的唯一实现，使 glob 隐藏的路径 grep
// 也同样隐藏。
//
// 零值不忽略任何内容，可直接使用。
type Gitignore struct {
	rules []gitignoreRule
}

// gitignoreRule is one normalized pattern line, anchored at the directory
// whose .gitignore produced it.
//
// gitignoreRule 是一条归一化后的模式行，锚定于产出它的 .gitignore 所在目录。
type gitignoreRule struct {
	base     string // directory holding the .gitignore
	pattern  string // slash pattern without leading "!" or trailing "/"
	negate   bool   // leading "!" re-includes a match
	dirOnly  bool   // trailing "/" restricts the rule to directories
	anchored bool   // a slash inside the pattern anchors it to base
}

// ParseGitignore parses gitignore content whose rules are anchored at base.
//
// ParseGitignore 解析 gitignore 内容，规则锚定于 base。
func ParseGitignore(base, content string) Gitignore {
	var rules []gitignoreRule
	for _, line := range strings.Split(content, "\n") {
		if rule, ok := parseGitignoreLine(base, line); ok {
			rules = append(rules, rule)
		}
	}
	return Gitignore{rules: rules}
}

// LoadGitignore parses dir/.gitignore. A missing or unreadable file yields an
// empty matcher: no .gitignore means nothing is ignored.
//
// LoadGitignore 解析 dir/.gitignore。文件缺失或不可读时返回空匹配器：
// 没有 .gitignore 即不忽略任何内容。
func LoadGitignore(dir string) Gitignore {
	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		return Gitignore{}
	}
	return ParseGitignore(dir, string(data))
}

// Merge appends other's rules after g's. Depth order is precedence order: the
// caller merges parent before child, so a nested .gitignore can override its
// parent.
//
// Merge 把 other 的规则追加在 g 之后。深度序即优先级序：调用方先父后子地合并，
// 使嵌套 .gitignore 可以覆盖其父级。
func (g Gitignore) Merge(other Gitignore) Gitignore {
	if len(other.rules) == 0 {
		return g
	}
	merged := make([]gitignoreRule, 0, len(g.rules)+len(other.rules))
	merged = append(merged, g.rules...)
	merged = append(merged, other.rules...)
	return Gitignore{rules: merged}
}

// Ignored reports whether path, a path under the rules' base directory, is
// ignored; isDir marks a directory.
//
// Ignored 判断 rules 基准目录下的 path 是否被忽略；isDir 标记是否为目录。
func (g Gitignore) Ignored(path string, isDir bool) bool {
	ignored := false
	for _, rule := range g.rules {
		if rule.dirOnly && !isDir {
			continue
		}
		rel, ok := rule.relativeTo(path)
		if !ok {
			continue
		}
		if rule.matches(rel) {
			ignored = !rule.negate
		}
	}
	return ignored
}

// parseGitignoreLine parses one gitignore line, reporting false for blanks,
// comments and escaped comments.
//
// parseGitignoreLine 解析单行 gitignore；空行、注释与转义注释返回 false。
func parseGitignoreLine(base, line string) (gitignoreRule, bool) {
	line = trimTrailingSpaces(strings.TrimRight(line, "\r"))
	if line == "" || strings.HasPrefix(line, "#") {
		return gitignoreRule{}, false
	}

	rule := gitignoreRule{base: base}
	switch {
	case strings.HasPrefix(line, "!"):
		rule.negate = true
		line = line[1:]
	case strings.HasPrefix(line, `\#`), strings.HasPrefix(line, `\!`):
		line = line[1:]
	}
	if strings.HasPrefix(line, "/") {
		rule.anchored = true
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		rule.dirOnly = true
		line = strings.TrimSuffix(line, "/")
	}
	if line == "" {
		return gitignoreRule{}, false
	}
	if strings.Contains(line, "/") {
		rule.anchored = true
	}
	rule.pattern = line
	return rule, true
}

// trimTrailingSpaces drops unescaped trailing spaces, matching gitignore's
// rule that a backslash-escaped space is significant.
//
// trimTrailingSpaces 去除未转义的尾部空格，符合 gitignore 中反斜杠转义
// 空格具有意义的规则。
func trimTrailingSpaces(line string) string {
	end := len(line)
	for end > 0 && line[end-1] == ' ' {
		backslashes := 0
		for i := end - 2; i >= 0 && line[i] == '\\'; i-- {
			backslashes++
		}
		if backslashes%2 == 1 {
			break
		}
		end--
	}
	return line[:end]
}

// relativeTo returns path relative to the rule's base directory, or false
// when path is not under that base.
//
// relativeTo 返回 path 相对规则基准目录的路径；当 path 不在该基准之下时
// 返回 false。
func (rule gitignoreRule) relativeTo(path string) (string, bool) {
	rel, err := filepath.Rel(rule.base, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// matches reports whether rel (relative to the rule's base) is covered.
// Unanchored patterns match at any depth; anchored patterns match from base.
//
// matches 判断相对规则基准的 rel 是否命中。非锚定模式匹配任意深度；
// 锚定模式从基准处开始匹配。
func (rule gitignoreRule) matches(rel string) bool {
	if rule.anchored {
		return GlobMatch(rule.pattern, rel)
	}
	return GlobMatch("**/"+rule.pattern, rel)
}
