package grep

import (
	"context"
	"fmt"
	"os"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext"
	"github.com/go-gocel/gocel/ext/pathspec"
	"github.com/go-gocel/gocel/protocol"
)

// Provider is the tool provider that exposes the grep ext.
// Provider 是提供 grep 工具的工具提供者。

type Provider struct {
	tools []contract.Callable
}

// New creates a new grep provider.
// New 创建新的 grep 工具提供者。
func New() *Provider {
	p := &Provider{}
	p.tools = []contract.Callable{ext.MustFromFunc((&grepTool{}).call,
		ext.WithName("grep"),
		ext.WithDescription("Search file contents recursively, grep-style. Regex by default (literal for plain text). "+
			"Supports invert/word/whole-line matching, only-matching output, counts, file lists, context lines, "+
			"multiple patterns, byte offsets, case control, glob/type filters, and .gitignore."),
		ext.WithEffects(protocol.EffectRead),
		ext.WithSource(protocol.HostGo),
	)}
	return p
}

// Name returns the provider name (single-tool provider: registers unprefixed).
// Name 返回提供者名称（单工具提供者：注册时不加前缀）。
func (p *Provider) Name() string { return "grep" }

// ListTools returns the tools provided by this provider.
// ListTools 返回该提供者提供的工具列表。
func (p *Provider) ListTools(_ context.Context) ([]contract.Callable, error) {
	return p.tools, nil
}

// grepTool carries the search implementation; the tool surface itself is
// built by the standard functools API.
// grepTool 承载搜索实现；工具外观由规范 functools API 构建。
type grepTool struct{}

// grepArgs is the grep tool's input; schema derives from the tags.
// grepArgs 是 grep 工具的入参；schema 由 tag 自动推导。
type grepArgs struct {
	Pattern  string   `json:"pattern,omitempty" description:"Regex pattern to search for (RE2/ERE syntax; alternatives via |). Omit if patterns is set."`
	Patterns []string `json:"patterns,omitempty" description:"Additional regex patterns; a line matches if any pattern matches (like grep -e)."`
	Path     string   `json:"path,omitempty" description:"Directory or file to search (default: current directory)."`

	// Matching semantics.
	Literal    bool   `json:"literal,omitempty" description:"Treat patterns as literal text, not regex (grep -F)."`
	IgnoreCase bool   `json:"ignore_case,omitempty" description:"Case-insensitive search (grep -i)."`
	Case       string `json:"case,omitempty" description:"Case handling: \"smart\" (default: ignore case when every pattern is lowercase), \"sensitive\", or \"insensitive\"."`
	Invert     bool   `json:"invert_match,omitempty" description:"Select non-matching lines (grep -v)."`
	Word       bool   `json:"word_match,omitempty" description:"Match whole words only (grep -w)."`
	WholeLine  bool   `json:"whole_line,omitempty" description:"Match whole lines only (grep -x)."`

	// Output shape.
	OnlyMatching        bool  `json:"only_matching,omitempty" description:"Print only the matched parts of a line (grep -o)."`
	CountOnly           bool  `json:"count_only,omitempty" description:"Print only a count of matching lines per file (grep -c)."`
	FilesWithMatches    bool  `json:"files_with_matches,omitempty" description:"Print only names of files containing matches (grep -l)."`
	FilesWithoutMatches bool  `json:"files_without_matches,omitempty" description:"Print only names of files without matches (grep -L)."`
	NoFilename          bool  `json:"no_filename,omitempty" description:"Never print file names in output (grep -h)."`
	WithFilename        bool  `json:"with_filename,omitempty" description:"Always print file names in output (grep -H)."`
	LineNumbers         *bool `json:"line_numbers,omitempty" description:"Prefix each line with its line number (default true)."`
	ByteOffset          bool  `json:"byte_offset,omitempty" description:"Prefix each line with its byte offset (grep -b)."`
	MaxColumns          int   `json:"max_columns,omitempty" description:"Truncate displayed lines longer than this many bytes (0 = unlimited)."`

	// Context.
	Context   int `json:"context,omitempty" description:"Lines of context before and after each match (grep -C)."`
	BeforeCtx int `json:"before_context,omitempty" description:"Context lines before each match (grep -B)."`
	AfterCtx  int `json:"after_context,omitempty" description:"Context lines after each match (grep -A)."`

	// Limits.
	MaxResult *int `json:"max_results,omitempty" description:"Maximum matching lines to return in total (default 50; 0 = unlimited)."`
	MaxCount  int  `json:"max_count,omitempty" description:"Maximum matching lines per file (grep -m; 0 = unlimited)."`

	// File selection.
	Include  string `json:"include,omitempty" description:"Only search files whose path matches this glob (e.g. \"*.go\", \"src/**/*.ts\")."`
	Exclude  string `json:"exclude,omitempty" description:"Skip files whose path matches this glob."`
	Type     string `json:"type,omitempty" description:"Only search files of this language type (e.g. go, rs, py)."`
	NoIgnore bool   `json:"no_ignore,omitempty" description:"Search files ignored by .gitignore too."`
	Hidden   bool   `json:"hidden,omitempty" description:"Include hidden files and directories."`
	MaxDepth int    `json:"max_depth,omitempty" description:"Maximum directory depth (0 = unlimited)."`
	Binary   bool   `json:"binary,omitempty" description:"Search binary files as text (grep -a)."`
}

// call executes a grep search with the given args and returns matching lines.
// call 根据给定的参数执行 grep 搜索并返回匹配行。
func (t *grepTool) call(ctx context.Context, env contract.RunContext, args grepArgs) (string, error) {
	o, err := parseGrepArgs(&args)
	if err != nil {
		return "", err
	}
	target := o.path
	if target == "" {
		target = "."
	}
	target, err = pathspec.Resolve(env, target)
	if err != nil {
		return "", err
	}
	o.path = target
	info, err := os.Stat(target)
	if err != nil {
		return "", fmt.Errorf("grep: %w", err)
	}
	if !info.IsDir() {
		return t.grepSingleFile(ctx, o, target)
	}
	return t.grepDirectory(ctx, env, o, target)
}

// AllCallables returns all tools in this package.
// AllCallables 返回本包的全部工具。
func AllCallables() []contract.Callable {
	tools, _ := New().ListTools(context.Background())
	return tools
}

// Ext returns the grep capability as a native extension under its bare name.
// Ext 将 grep 能力作为原生扩展以裸名返回。
func Ext() contract.Extension {
	return contract.NewExtension(New().Name(), AllCallables(), nil)
}
