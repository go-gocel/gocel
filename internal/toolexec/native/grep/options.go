package grep

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/go-gocel/gocel/internal/toolexec/utils"
)

// defaultMaxResults is the total cap applied when max_results is omitted.
// defaultMaxResults 是未提供 max_results 时的全局上限。
const defaultMaxResults = 50

// grepOptions is the fully-normalized configuration of one grep run:
// validated args, the compiled matcher, context windows, limits, and the
// file-selection filters.
//
// grepOptions 是一次 grep 运行的完整归一化配置：校验后的入参、编译好的
// 匹配器、上下文窗口、限制以及文件选择过滤器。
type grepOptions struct {
	args     *grepArgs
	path     string
	patterns []string
	matcher  *lineMatcher

	beforeCtx  int
	afterCtx   int
	perFileMax int
	totalMax   int // 0 = unlimited
	maxColumns int

	lineNumbers  bool
	byteOffset   bool
	onlyMatching bool
	binary       bool

	countOnly           bool
	filesWithMatches    bool
	filesWithoutMatches bool
	noFilename          bool
	withFilename        bool

	includeGlob *globMatcher
	excludeGlob *globMatcher
	typeFilter  func(string) bool
}

// parseGrepArgs validates the tool arguments and normalizes every option.
// The JSON decoding is the standard functools layer's job; this only
// normalizes and never mutates raw input.
//
// parseGrepArgs 校验入参并归一化所有选项。JSON 解码由规范 functools 层
// 负责，这里只做归一化，绝不修改原始输入。
func parseGrepArgs(args *grepArgs) (*grepOptions, error) {
	patterns := collectPatterns(args)
	if len(patterns) == 0 {
		return nil, fmt.Errorf("grep: pattern is required")
	}
	if args.FilesWithMatches && args.FilesWithoutMatches {
		return nil, fmt.Errorf("grep: files_with_matches and files_without_matches are mutually exclusive")
	}

	ignoreCase, err := resolveCase(args, patterns)
	if err != nil {
		return nil, err
	}

	matcher, err := compileMatcher(patterns, matcherFlags{
		literal:    args.Literal,
		ignoreCase: ignoreCase,
		word:       args.Word,
		wholeLine:  args.WholeLine,
		invert:     args.Invert,
	})
	if err != nil {
		return nil, err
	}

	totalMax, err := totalLimit(args.MaxResult)
	if err != nil {
		return nil, err
	}

	before, after := contextWindow(args)
	perFileMax := args.MaxCount
	if perFileMax < 0 {
		perFileMax = 0
	}

	o := &grepOptions{
		args:                args,
		path:                args.Path,
		patterns:            patterns,
		matcher:             matcher,
		beforeCtx:           before,
		afterCtx:            after,
		perFileMax:          perFileMax,
		totalMax:            totalMax,
		maxColumns:          args.MaxColumns,
		lineNumbers:         args.LineNumbers == nil || *args.LineNumbers,
		byteOffset:          args.ByteOffset,
		onlyMatching:        args.OnlyMatching,
		binary:              args.Binary,
		countOnly:           args.CountOnly,
		filesWithMatches:    args.FilesWithMatches,
		filesWithoutMatches: args.FilesWithoutMatches,
		noFilename:          args.NoFilename,
		withFilename:        args.WithFilename,
	}
	if args.Include != "" {
		o.includeGlob = newGlobMatcher(args.Include)
	}
	if args.Exclude != "" {
		o.excludeGlob = newGlobMatcher(args.Exclude)
	}
	if args.Type != "" {
		o.typeFilter = extensionFilter(args.Type)
	}
	return o, nil
}

// collectPatterns merges the singular pattern with the patterns list,
// dropping empty entries but preserving order.
//
// collectPatterns 合并单数 pattern 与 patterns 列表，丢弃空项但保持顺序。
func collectPatterns(args *grepArgs) []string {
	patterns := make([]string, 0, 1+len(args.Patterns))
	if args.Pattern != "" {
		patterns = append(patterns, args.Pattern)
	}
	for _, p := range args.Patterns {
		if p != "" {
			patterns = append(patterns, p)
		}
	}
	return patterns
}

// resolveCase resolves the effective case sensitivity. Explicit "case"
// wins; otherwise ignore_case forces insensitive; otherwise smart-case
// ignores case only when every pattern is lowercase.
//
// resolveCase 解析生效的大小写策略。显式 case 优先；否则 ignore_case
// 强制不敏感；否则智能大小写仅在所有模式均为小写时不敏感。
func resolveCase(args *grepArgs, patterns []string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(args.Case)) {
	case "sensitive":
		return false, nil
	case "insensitive":
		return true, nil
	case "smart":
		return allLower(patterns), nil
	case "":
		if args.IgnoreCase {
			return true, nil
		}
		return allLower(patterns), nil
	default:
		return false, fmt.Errorf("grep: invalid case mode %q (want smart, sensitive, or insensitive)", args.Case)
	}
}

// allLower reports whether no pattern contains an uppercase letter.
//
// allLower 判断所有模式是否都不含大写字母。
func allLower(patterns []string) bool {
	for _, p := range patterns {
		if p != strings.ToLower(p) {
			return false
		}
	}
	return true
}

// contextWindow normalizes the -A/-B/-C context window.
//
// contextWindow 归一化 -A/-B/-C 上下文窗口。
func contextWindow(args *grepArgs) (before, after int) {
	before, after = args.BeforeCtx, args.AfterCtx
	if args.Context > 0 {
		if before == 0 {
			before = args.Context
		}
		if after == 0 {
			after = args.Context
		}
	}
	if before < 0 {
		before = 0
	}
	if after < 0 {
		after = 0
	}
	return before, after
}

// totalLimit resolves max_results: nil = default cap, 0 = unlimited,
// negative = contract violation.
//
// totalLimit 解析 max_results：nil 用默认上限，0 表示无限，负数视为
// 契约违约。
func totalLimit(v *int) (int, error) {
	if v == nil {
		return defaultMaxResults, nil
	}
	if *v < 0 {
		return 0, fmt.Errorf("grep: max_results must be >= 0")
	}
	return *v, nil
}

// extensionFilter builds a predicate over a language type name.
//
// extensionFilter 构建按语言类型名过滤的谓词。
func extensionFilter(typeName string) func(string) bool {
	extSet := utils.TypeExts(typeName)
	return func(path string) bool {
		return extSet[strings.ToLower(filepath.Ext(path))]
	}
}

// countsMatches reports whether the run emits per-line content (as opposed
// to file-name lists, where the cap counts files).
//
// countsMatches 判断本次运行是否按行输出内容（而非仅文件名列表——那种
// 模式下上限按文件数计）。
func (o *grepOptions) countsMatches() bool {
	return !o.filesWithMatches && !o.filesWithoutMatches
}

// keepFile reports whether a searched file contributes a result.
//
// keepFile 判断被搜索的文件是否产生结果。
func (o *grepOptions) keepFile(fm fileMatches) bool {
	if o.filesWithoutMatches {
		return fm.Count == 0
	}
	return fm.Count > 0
}

// showFilename reports whether file names are rendered for directory
// searches.
//
// showFilename 判断目录搜索时是否渲染文件名。
func (o *grepOptions) showFilename() bool {
	return !o.noFilename
}

// patternLabel renders the patterns for human-readable messages.
//
// patternLabel 渲染模式列表用于人类可读的消息。
func (o *grepOptions) patternLabel() string {
	if len(o.patterns) == 1 {
		return fmt.Sprintf("%q", o.patterns[0])
	}
	quoted := make([]string, len(o.patterns))
	for i, p := range o.patterns {
		quoted[i] = fmt.Sprintf("%q", p)
	}
	return strings.Join(quoted, ", ")
}

// modeName names the output mode for result metadata.
//
// modeName 为结果元数据命名输出模式。
func (o *grepOptions) modeName() string {
	switch {
	case o.filesWithMatches:
		return "files_with_matches"
	case o.filesWithoutMatches:
		return "files_without_matches"
	case o.countOnly:
		return "count"
	default:
		return "content"
	}
}

// globMatcher matches a glob against either the full slash path or the
// base name, giving "*.go" and "src/**/*.ts" consistent behavior.
//
// globMatcher 将 glob 同时匹配完整斜杠路径与基名，使 "*.go" 与
// "src/**/*.ts" 行为一致。
type globMatcher struct {
	pattern string
}

// newGlobMatcher creates a matcher for pattern.
//
// newGlobMatcher 为 pattern 创建匹配器。
func newGlobMatcher(pattern string) *globMatcher {
	return &globMatcher{pattern: filepath.ToSlash(pattern)}
}

// match reports whether path satisfies the glob.
//
// match 判断 path 是否满足该 glob。
func (g *globMatcher) match(path string) bool {
	path = filepath.ToSlash(path)
	if utils.GlobMatch(g.pattern, path) {
		return true
	}
	return utils.GlobMatch(g.pattern, filepath.Base(path))
}
