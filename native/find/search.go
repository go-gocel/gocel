package find

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
	"github.com/go-gocel/gocel/toolutil"
)

// progressInterval bounds how often advisory progress frames are emitted
// during a walk. It is a UI pacing knob only: the authoritative result still
// arrives via runSearch's return value, so a dropped frame costs nothing.
//
// progressInterval 限制遍历期间建议性进度帧的发送频率。它只是 UI 节奏旋钮：
// 权威结果仍经 runSearch 的返回值到达，丢帧无成本。
const progressInterval = 100 * time.Millisecond

// findOptions is the normalized, validated configuration of one search.
//
// findOptions 是一次搜索的已归一化、已校验配置。
type findOptions struct {
	pattern  string // slash pattern relative to root
	root     string // base directory (or file) to search
	hidden   bool   // include dotfiles/dotdirs
	noIgnore bool   // ignore .gitignore rules
	limit    int    // hard cap on returned paths
}

// fileMatch is one matched file with the metadata used for ordering.
//
// fileMatch 是一个匹配文件，附带用于排序的元数据。
type fileMatch struct {
	path    string
	modTime time.Time
}

// searchState is the mutable accumulator of one traversal.
//
// searchState 是一次遍历的可变累加器。
type searchState struct {
	opts    *findOptions
	matches []fileMatch

	// Streaming progress: env is nil on a bare call, and the timestamp
	// throttles frames. Access is single-goroutine (the walk is not
	// concurrent), so no mutex is needed.
	//
	// 流式进度：裸调用时 env 为 nil，时间戳用于限速。访问是单协程的（遍历
	// 非并发），故无需互斥锁。
	env      contract.RunContext
	visited  int
	lastEmit time.Time
}

// runSearch walks root and returns every file whose path relative to root
// matches the pattern. A missing root is an honest empty result, not an error.
//
// runSearch 遍历 root，返回相对路径匹配 pattern 的每个文件。root 不存在
// 时返回诚实的空结果，而不是错误。
func runSearch(ctx context.Context, env contract.RunContext, opts *findOptions) ([]fileMatch, error) {
	info, err := os.Stat(opts.root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("find: %w", err)
	}
	if !info.IsDir() {
		if toolutil.GlobMatch(opts.pattern, filepath.Base(opts.root)) {
			return []fileMatch{{path: opts.root, modTime: info.ModTime()}}, nil
		}
		return nil, nil
	}

	state := &searchState{opts: opts, env: env}
	if err := state.walkDir(ctx, opts.root, toolutil.Gitignore{}); err != nil {
		return nil, err
	}
	return state.matches, nil
}

// walkDir descends dir, threading the inherited .gitignore rules down the
// tree. Unreadable directories are skipped rather than failing the search.
//
// walkDir 向下遍历 dir，并把继承的 .gitignore 规则沿树传递。不可读的
// 目录被跳过，而不是让整次搜索失败。
func (s *searchState) walkDir(ctx context.Context, dir string, rules toolutil.Gitignore) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.opts.noIgnore {
		rules = rules.Merge(toolutil.LoadGitignore(dir))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if err := s.visit(ctx, dir, entry, rules); err != nil {
			return err
		}
	}
	return nil
}

// visit applies the hidden, skip-dir, .gitignore, and pattern filters to one
// directory entry, recursing into accepted directories.
//
// visit 对单个目录项应用隐藏、跳过目录、.gitignore 与模式过滤，并对接受
// 的目录递归。
func (s *searchState) visit(ctx context.Context, dir string, entry os.DirEntry, rules toolutil.Gitignore) error {
	// Count every entry (kept or filtered) and publish throttled progress.
	// 计入每个目录项（保留或过滤）并发布限速进度。
	s.visited++
	s.emitProgress(ctx, filepath.Join(dir, entry.Name()))

	name := entry.Name()
	if !s.opts.hidden && strings.HasPrefix(name, ".") {
		return nil
	}

	full := filepath.Join(dir, name)

	if entry.IsDir() {
		if toolutil.IsSkippedDir(name) {
			return nil
		}
		if !s.opts.noIgnore && rules.Ignored(full, true) {
			return nil
		}
		return s.walkDir(ctx, full, rules)
	}

	if !s.opts.noIgnore && rules.Ignored(full, false) {
		return nil
	}
	if !toolutil.GlobMatch(s.opts.pattern, relSlash(s.opts.root, full)) {
		return nil
	}
	info, err := entry.Info()
	if err != nil {
		return nil
	}
	s.matches = append(s.matches, fileMatch{path: full, modTime: info.ModTime()})
	return nil
}

// emitProgress publishes one advisory progress frame (entries walked +
// matches found) to the execution channel, rate-limited so a large tree
// cannot flood the stream. The authoritative result still arrives via the
// return value; these frames are never fed back to the model as the result.
//
// emitProgress 向执行通道发布一条建议性进度帧（已遍历项数 + 累计匹配数），
// 并限速以免大目录树刷屏。权威结果仍经返回值到达；这些帧绝不作为结果回喂
// 模型。
func (s *searchState) emitProgress(ctx context.Context, path string) {
	if s.env == nil {
		return
	}
	now := time.Now()
	if !s.lastEmit.IsZero() && now.Sub(s.lastEmit) < progressInterval {
		return
	}
	s.lastEmit = now
	msg := fmt.Sprintf("find: walked %d entries, %d matches (last: %s)", s.visited, len(s.matches), path)
	s.env.Emit(ctx, protocol.StyledOutputFrame(msg, protocol.StyleToolOutput))
}

// relSlash returns full relative to root using forward slashes, the form the
// shared GlobMatch expects.
//
// relSlash 返回 full 相对 root 的路径并使用正斜杠，即共享 GlobMatch 期望
// 的形式。
func relSlash(root, full string) string {
	rel, err := filepath.Rel(root, full)
	if err != nil {
		return filepath.ToSlash(full)
	}
	return filepath.ToSlash(rel)
}
