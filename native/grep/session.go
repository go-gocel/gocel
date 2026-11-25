package grep

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
	"github.com/go-gocel/gocel/toolutil"
)

// progressInterval bounds how often advisory progress frames are emitted
// during a directory search. It is a UI pacing knob, not correctness: the
// authoritative result always arrives via the return value.
//
// progressInterval 限制目录搜索期间建议性进度帧的发送频率。它是 UI 节奏旋钮，
// 非正确性：权威结果始终经返回值到达。
const progressInterval = 100 * time.Millisecond

// grepSession is the mutable state of one directory search: the walker
// fans files into a channel and a worker pool searches them concurrently.
//
// grepSession 是一次目录搜索的可变状态：遍历器把文件扇入通道，工作协程
// 池并发搜索它们。
type grepSession struct {
	o      *grepOptions
	root   string
	ignore *toolutil.Gitignore
	fileCh chan string

	mu          sync.Mutex
	results     []fileMatches
	globalCount int
	truncated   bool

	// env is the explicit run context used to publish advisory progress
	// frames; nil on a bare tool call, in which case the search collects
	// silently and the result return value stays authoritative.
	//
	// env 是用于发布建议性进度帧的显式运行上下文；裸调用时为 nil，此时搜索
	// 静默收集，返回值仍是权威。
	env contract.RunContext

	// progress throttle: progress frames are advisory UI deltas only, so they
	// are rate-limited to avoid flooding the channel on huge trees.
	//
	// 进度节流：进度帧仅是建议性 UI 增量，故限速以免在大目录树上刷爆通道。
	throttleMu sync.Mutex
	lastEmit   time.Time
}

// newGrepSession creates a session rooted at root.
//
// newGrepSession 创建以 root 为根的会话。
func newGrepSession(o *grepOptions, root string, workers int) *grepSession {
	s := &grepSession{o: o, root: root, fileCh: make(chan string, workers*4)}
	if !o.args.NoIgnore {
		ignore := toolutil.LoadGitignore(root)
		s.ignore = &ignore
	}
	return s
}

// walk is the filepath.WalkDir callback: it delegates to the directory and
// file filters and honors cancellation.
//
// walk 是 filepath.WalkDir 回调：委托给目录与文件过滤器，并响应取消。
func (s *grepSession) walk(ctx context.Context, path string, d os.DirEntry, err error) error {
	if err != nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if d.IsDir() {
		return s.filterDir(path, d)
	}
	return s.filterFile(ctx, path, d)
}

// filterDir decides whether to descend into a directory.
//
// filterDir 判断是否进入某个目录。
func (s *grepSession) filterDir(path string, d os.DirEntry) error {
	if path == s.root {
		return nil
	}
	name := d.Name()
	args := s.o.args
	if !args.Hidden && strings.HasPrefix(name, ".") {
		return filepath.SkipDir
	}
	if toolutil.IsSkippedDir(name) {
		return filepath.SkipDir
	}
	if s.ignore != nil {
		if s.ignore.Ignored(path, true) {
			return filepath.SkipDir
		}
	}
	if args.MaxDepth > 0 && relDepth(s.root, path) >= args.MaxDepth {
		return filepath.SkipDir
	}
	return nil
}

// filterFile applies every file-selection rule and enqueues survivors.
//
// filterFile 应用全部文件选择规则，并将幸存者入队。
func (s *grepSession) filterFile(ctx context.Context, path string, d os.DirEntry) error {
	args := s.o.args
	if !args.Hidden && strings.HasPrefix(d.Name(), ".") {
		return nil
	}
	if d.Type()&os.ModeSymlink != 0 {
		return nil
	}
	if !args.Binary && !toolutil.IsTextFile(path) {
		return nil
	}
	rel, err := filepath.Rel(s.root, path)
	if err != nil {
		return nil
	}
	if s.ignore != nil && s.ignore.Ignored(path, false) {
		return nil
	}
	if s.o.includeGlob != nil && !s.o.includeGlob.match(rel) {
		return nil
	}
	if s.o.excludeGlob != nil && s.o.excludeGlob.match(rel) {
		return nil
	}
	if s.o.typeFilter != nil && !s.o.typeFilter(path) {
		return nil
	}
	if args.MaxDepth > 0 && relDepth(s.root, path) > args.MaxDepth {
		return nil
	}
	select {
	case s.fileCh <- path:
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

// runWorker searches enqueued files until the channel closes or the cap is
// reached.
//
// runWorker 搜索入队文件，直到通道关闭或达到上限。
func (s *grepSession) runWorker(ctx context.Context, cancel context.CancelFunc) {
	for path := range s.fileCh {
		if ctx.Err() != nil || !s.claim() {
			return
		}
		fm, err := searchFile(ctx, path, s.o)
		if err != nil || !s.o.keepFile(fm) {
			continue
		}
		s.record(fm)
		s.emitProgress(ctx, path)
		if s.reachedCap() {
			cancel()
			return
		}
	}
}

// emitProgress publishes one advisory progress frame (files searched + total
// matches so far) to the execution channel, throttled so a large tree does
// not flood the UI. The authoritative result is still produced by collect;
// these frames never feed back into the model-facing result.
//
// emitProgress 向执行通道发布一条建议性进度帧（已搜文件数 + 累计匹配数），
// 并限速以免大目录树刷屏。权威结果仍由 collect 产出；这些帧绝不回喂面向模型
// 的结果。
func (s *grepSession) emitProgress(ctx context.Context, path string) {
	if s.env == nil {
		return
	}

	// Rate-limit: emit at most once per progressInterval; the final result
	// still arrives via the return value, so a dropped frame costs nothing.
	//
	// 限速：最多每 progressInterval 发一帧；最终结果仍经返回值到达，
	// 丢帧无成本。
	now := time.Now()
	s.throttleMu.Lock()
	if !s.lastEmit.IsZero() && now.Sub(s.lastEmit) < progressInterval {
		s.throttleMu.Unlock()
		return
	}
	s.lastEmit = now

	// Snapshot running totals under the result mutex.
	s.mu.Lock()
	files := len(s.results)
	matches := s.globalCount
	s.mu.Unlock()
	s.throttleMu.Unlock()

	msg := fmt.Sprintf("grep: searched %d files, %d matches (last: %s)", files, matches, path)
	s.env.Emit(ctx, protocol.StyledOutputFrame(msg, protocol.StyleToolOutput))
}

// claim reports whether the global cap still leaves room for another file.
//
// claim 判断全局上限是否仍留有余量再处理一个文件。
func (s *grepSession) claim() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o.totalMax <= 0 || s.globalCount < s.o.totalMax
}

// reachedCap reports whether the global cap has been met or exceeded.
//
// reachedCap 判断全局上限是否已达到或超过。
func (s *grepSession) reachedCap() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o.totalMax > 0 && s.globalCount >= s.o.totalMax
}

// record merges one file's result under the mutex and advances the unit
// counter (lines, or files for file-name modes).
//
// record 在互斥锁下合并单个文件的结果并推进计数单位（内容模式按行，
// 文件名模式按文件）。
func (s *grepSession) record(fm fileMatches) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.o.countsMatches() {
		s.globalCount += fm.Count
	} else {
		s.globalCount++
	}
	s.results = append(s.results, fm)
}

// collect sorts results by path and trims them to the global cap exactly at
// matching-line boundaries, preserving trailing context.
//
// collect 按路径排序结果，并在匹配行边界精确裁剪到全局上限，同时保留
// 尾随上下文。
func (s *grepSession) collect() ([]fileMatches, bool) {
	sort.Slice(s.results, func(i, j int) bool { return s.results[i].Path < s.results[j].Path })
	if s.o.totalMax <= 0 {
		return s.results, s.truncated
	}
	if !s.o.countsMatches() {
		if len(s.results) > s.o.totalMax {
			return s.results[:s.o.totalMax], true
		}
		return s.results, s.truncated
	}
	remaining := s.o.totalMax
	out := make([]fileMatches, 0, len(s.results))
	truncated := s.truncated
	for _, fm := range s.results {
		if remaining <= 0 {
			truncated = true
			break
		}
		fm2, used, cut := trimFileMatches(fm, remaining)
		if cut {
			truncated = true
		}
		out = append(out, fm2)
		remaining -= used
	}
	return out, truncated
}

// trimFileMatches keeps at most limit matching lines, dropping the group
// that would exceed it while keeping the previous group's trailing context.
//
// trimFileMatches 最多保留 limit 个匹配行，丢弃会超出的那一组，同时保留
// 上一组的尾随上下文。
func trimFileMatches(fm fileMatches, limit int) (fileMatches, int, bool) {
	if limit <= 0 {
		return fileMatches{Path: fm.Path}, 0, true
	}
	seen := make(map[int]bool)
	lines := 0
	for i, m := range fm.Matches {
		if m.Type != "match" || seen[m.LineNum] {
			continue
		}
		if lines == limit {
			cut := i
			for cut > 0 && (fm.Matches[cut-1].Type == "before" || fm.Matches[cut-1].Type == "separator") {
				cut--
			}
			trimmed := fm
			trimmed.Matches = fm.Matches[:cut]
			trimmed.Count = lines
			return trimmed, lines, true
		}
		seen[m.LineNum] = true
		lines++
	}
	trimmed := fm
	trimmed.Count = lines
	return trimmed, lines, lines < fm.Count
}

// grepDirectory walks a directory tree with worker-goroutine fan-out.
//
// grepDirectory 以工作协程扇出遍历目录树。
func (t *grepTool) grepDirectory(ctx context.Context, env contract.RunContext, o *grepOptions, root string) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	workers := toolutil.IOWorkers()
	s := newGrepSession(o, root, workers)
	s.env = env

	var walkWg sync.WaitGroup
	walkWg.Add(1)
	go func() {
		defer walkWg.Done()
		defer close(s.fileCh)
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			return s.walk(ctx, path, d, err)
		})
	}()

	var workerWg sync.WaitGroup
	for i := 0; i < workers; i++ {
		workerWg.Add(1)
		go func() {
			defer workerWg.Done()
			s.runWorker(ctx, cancel)
		}()
	}
	walkWg.Wait()
	workerWg.Wait()

	results, truncated := s.collect()
	return formatResults(results, o, o.showFilename(), truncated), nil
}

// relDepth returns the slash-segment depth of path relative to root.
//
// relDepth 返回 path 相对 root 的斜杠段深度。
func relDepth(root, path string) int {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." {
		return 0
	}
	return len(strings.Split(rel, string(filepath.Separator)))
}
