package find

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/tools/callable"
	"github.com/go-gocel/gocel/workspace/pathspec"
	"github.com/go-gocel/gocel/protocol"
	"github.com/go-gocel/gocel/tools/utils"
)

// defaultLimit bounds the result set so a broad pattern cannot flood the
// agent's context window when the caller omits limit.
//
// defaultLimit 限制结果数量，避免调用方省略 limit 时宽泛模式淹没 agent 的
// 上下文窗口。
const defaultLimit = 100

// Tools returns the find tool.
// Tools 返回 find 工具。
func Tools() []contract.Callable {
	return []contract.Callable{callable.MustFromFunc((&findTool{}).call,
		callable.WithName("find"),
		callable.WithDescription("Find files by glob pattern relative to a directory. Use \"**\" to recurse across directories (e.g. \"**/*.go\", \"src/**/*.ts\"). Results are newest-first by modification time; .gitignore is respected by default. Use limit to cap the result count."),
		callable.WithEffects(protocol.EffectRead),
		callable.WithSource(protocol.HostGo),
	)}
}

// Ext returns the find capability as a native extension under its bare name.
// Ext 将 find 能力作为原生扩展以裸名返回。
func Ext() contract.Extension {
	return contract.NewExtension("find", Tools(), nil)
}

// findTool carries the search implementation; the tool surface itself is
// built by the standard functools API.
//
// findTool 承载搜索实现；工具外观由规范 functools API 构建。
type findTool struct{}

// findArgs is the find tool's input; the schema derives from the tags.
//
// findArgs 是 find 工具的入参；schema 由 tag 自动推导。
type findArgs struct {
	Pattern  string `json:"pattern" description:"Glob pattern relative to path (e.g. \"**/*.go\", \"src/**/*.ts\")"`
	Path     string `json:"path,omitempty" description:"Base directory to search in (default: current directory)"`
	Limit    int    `json:"limit,omitempty" description:"Maximum number of results (default 100)"`
	Hidden   bool   `json:"hidden,omitempty" description:"Include hidden files and directories (default false)"`
	NoIgnore bool   `json:"no_ignore,omitempty" description:"Do not respect .gitignore (default false)"`
}

// call normalizes the args, runs the search, and renders the result.
//
// call 归一化入参，执行搜索，并渲染结果。
func (t *findTool) call(ctx context.Context, env contract.RunContext, args findArgs) (string, error) {
	opts, err := normalizeArgs(&args)
	if err != nil {
		return "", err
	}
	root, err := pathspec.Resolve(env, opts.root)
	if err != nil {
		return "", err
	}
	opts.root = root
	matches, err := runSearch(ctx, env, opts)
	if err != nil {
		return "", err
	}
	return formatMatches(opts, matches), nil
}

// normalizeArgs validates the tool arguments at the system boundary and
// fills in defaults. This is the only place that judges raw input.
//
// normalizeArgs 在系统入口校验入参并补全默认值；这里是唯一判断原始输入
// 合法性的地方。
func normalizeArgs(args *findArgs) (*findOptions, error) {
	pattern := strings.TrimSpace(args.Pattern)
	if pattern == "" {
		return nil, fmt.Errorf("find: pattern is required")
	}
	root := args.Path
	if root == "" {
		root = "."
	}
	limit := args.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	return &findOptions{
		pattern:  filepath.ToSlash(strings.TrimPrefix(pattern, "./")),
		root:     filepath.Clean(root),
		hidden:   args.Hidden,
		noIgnore: args.NoIgnore,
		limit:    limit,
	}, nil
}

// formatMatches orders matches newest-first, caps them at the limit, and
// renders the standard JSON tool result.
//
// formatMatches 将匹配项按修改时间由新到旧排序，按上限截断，并渲染标准的
// JSON 工具结果。
func formatMatches(opts *findOptions, matches []fileMatch) string {
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].modTime.Equal(matches[j].modTime) {
			return matches[i].path < matches[j].path
		}
		return matches[i].modTime.After(matches[j].modTime)
	})

	total := len(matches)
	truncated := total > opts.limit
	if truncated {
		matches = matches[:opts.limit]
	}
	files := make([]string, len(matches))
	for i, m := range matches {
		files[i] = m.path
	}

	if total == 0 {
		return utils.FormatResult("find: no files matched", map[string]any{
			"files":     []string{},
			"total":     0,
			"truncated": false,
		})
	}

	message := fmt.Sprintf("find: found %d files", total)
	if truncated {
		message = fmt.Sprintf("find: found %d files, showing the %d most recent", total, opts.limit)
	}
	return utils.FormatResult(message, map[string]any{
		"files":     files,
		"total":     total,
		"truncated": truncated,
	})
}
