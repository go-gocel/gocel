package grep

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"strings"
)

// maxScanToken bounds a single line's length; longer lines are reported as a
// read error so the caller can skip the file rather than exhaust memory.
//
// maxScanToken 限制单行长度；更长的行作为读取错误上报，使调用方可跳过
// 该文件而非耗尽内存。
const maxScanToken = 4 * 1024 * 1024

// errStopSearch stops the line loop early (binary hit, or per-file cap
// reached); it is an internal control signal, never surfaced to callers.
//
// errStopSearch 提前结束逐行循环（命中二进制，或达到单文件上限）；它是
// 内部控制信号，绝不暴露给调用方。
var errStopSearch = errors.New("grep: stop search")

// lineMatch is one rendered output line.
// lineMatch 表示一行渲染输出。
type lineMatch struct {
	LineNum    int    `json:"line_number"`
	Line       string `json:"line"`
	Type       string `json:"type"` // match, before, after, separator
	ByteOffset int    `json:"byte_offset,omitempty"`
}

// fileMatches is the complete result of searching one file.
// fileMatches 是搜索单个文件的完整结果。
type fileMatches struct {
	Path    string      `json:"path"`
	Matches []lineMatch `json:"matches"`
	Count   int         `json:"count"` // matching lines, not rendered entries
	Binary  bool        `json:"binary,omitempty"`
}

// searchFile streams one file through the matcher and returns its
// context-annotated matches. It never loads the whole file: only the
// before-context window is buffered.
//
// searchFile 将单个文件流式送入匹配器并返回带上下文的匹配。它从不整文件
// 载入：只缓冲前置上下文窗口。
func searchFile(ctx context.Context, path string, o *grepOptions) (fileMatches, error) {
	f, err := os.Open(path)
	if err != nil {
		return fileMatches{Path: path}, err
	}
	defer f.Close()

	s := &fileSearcher{o: o, fm: fileMatches{Path: path}, ring: newContextRing(o.beforeCtx)}
	if err := s.run(ctx, f); err != nil {
		return fileMatches{Path: path}, err
	}
	s.fm.Count = s.matchLines
	return s.fm, nil
}

// fileSearcher holds the per-file streaming state machine.
// fileSearcher 持有单文件流式搜索的状态机。
type fileSearcher struct {
	o  *grepOptions
	fm fileMatches

	ring         contextRing
	pendingAfter int
	lastEmitted  int
	matchLines   int
	lineNum      int
	lineOffset   int
}

// run drives the scanner over r until EOF, an error, or an early stop.
//
// run 驱动扫描器遍历 r，直到 EOF、错误或提前停止。
func (s *fileSearcher) run(ctx context.Context, r io.Reader) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)
	for scanner.Scan() {
		if s.lineNum%1024 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.consume(scanner.Text()); err != nil {
			if errors.Is(err, errStopSearch) {
				return nil
			}
			return err
		}
	}
	return scanner.Err()
}

// consume processes one line: binary guard, match, context emission, and
// before-window buffering.
//
// consume 处理一行：二进制守卫、匹配、上下文输出与前置窗口缓冲。
func (s *fileSearcher) consume(text string) error {
	s.lineNum++
	offset := s.lineOffset
	s.lineOffset += len(text) + 1

	if !s.o.binary && strings.IndexByte(text, 0) >= 0 {
		s.fm.Binary = true
		return errStopSearch
	}

	spans, matched := s.evaluate(text)
	if matched && s.o.perFileMax > 0 && s.matchLines >= s.o.perFileMax {
		matched = false
	}
	if matched {
		s.emitMatch(text, offset, spans)
		s.matchLines++
		s.pendingAfter = s.o.afterCtx
		s.ring.reset()
		return nil
	}
	if s.pendingAfter > 0 {
		s.appendLine(s.lineNum, text, offset, "after")
		s.pendingAfter--
		return nil
	}
	if s.o.perFileMax > 0 && s.matchLines >= s.o.perFileMax {
		return errStopSearch
	}
	s.ring.push(lineRef{num: s.lineNum, offset: offset, text: text})
	return nil
}

// evaluate applies invert semantics on top of the matcher, yielding the
// spans to print and whether the line counts as a match.
//
// evaluate 在匹配器之上施加 invert 语义，给出待打印区间以及该行是否算
// 作匹配。
func (s *fileSearcher) evaluate(text string) ([][2]int, bool) {
	spans := s.o.matcher.matchSpans(text)
	matched := len(spans) > 0
	if !s.o.matcher.invert {
		return spans, matched
	}
	if !matched {
		// A non-matching line is the "match"; print it whole.
		return [][2]int{{0, len(text)}}, true
	}
	return nil, false
}

// emitMatch writes the before-window, the match (or its parts), and the
// group separator when a gap opened since the previous group.
//
// emitMatch 输出前置窗口、匹配（或其片段），以及与前一组之间出现间隔时
// 的分隔符。
func (s *fileSearcher) emitMatch(text string, offset int, spans [][2]int) {
	s.emitSeparator()
	s.ring.each(func(l lineRef) {
		if l.num > s.lastEmitted {
			s.appendLine(l.num, l.text, l.offset, "before")
		}
	})
	if s.o.onlyMatching {
		for _, sp := range spans {
			s.appendLine(s.lineNum, text[sp[0]:sp[1]], offset+sp[0], "match")
		}
	} else {
		s.appendLine(s.lineNum, text, offset, "match")
	}
}

// emitSeparator inserts "--" between non-adjacent match groups.
//
// emitSeparator 在不相邻的匹配组之间插入 "--"。
func (s *fileSearcher) emitSeparator() {
	groupStart := s.lineNum - s.o.beforeCtx
	if groupStart < 1 {
		groupStart = 1
	}
	if s.lastEmitted > 0 && groupStart > s.lastEmitted+1 {
		s.fm.Matches = append(s.fm.Matches, lineMatch{Type: "separator"})
	}
}

// appendLine records one rendered line, applying column truncation and
// keeping lastEmitted monotonic.
//
// appendLine 记录一行渲染输出，施加列截断并保持 lastEmitted 单调。
func (s *fileSearcher) appendLine(num int, text string, offset int, kind string) {
	if s.o.maxColumns > 0 && len(text) > s.o.maxColumns {
		text = text[:s.o.maxColumns] + "…"
	}
	lm := lineMatch{LineNum: num, Line: text, Type: kind}
	if s.o.byteOffset {
		lm.ByteOffset = offset
	}
	s.fm.Matches = append(s.fm.Matches, lm)
	if num > s.lastEmitted {
		s.lastEmitted = num
	}
}

// lineRef is a buffered line for before-context.
// lineRef 是用于前置上下文的缓冲行。
type lineRef struct {
	num    int
	offset int
	text   string
}

// contextRing keeps at most size trailing lines, oldest first.
// contextRing 最多保留 size 行尾随行，最旧在前。
type contextRing struct {
	lines []lineRef
	size  int
}

// newContextRing creates a ring of the given capacity.
//
// newContextRing 创建给定容量的环形缓冲。
func newContextRing(size int) contextRing {
	return contextRing{size: size}
}

// push appends a line, evicting the oldest beyond capacity.
//
// push 追加一行，超过容量时淘汰最旧行。
func (r *contextRing) push(l lineRef) {
	if r.size <= 0 {
		return
	}
	r.lines = append(r.lines, l)
	if len(r.lines) > r.size {
		r.lines = r.lines[1:]
	}
}

// each visits buffered lines oldest to newest.
//
// each 按最旧到最新访问缓冲行。
func (r *contextRing) each(fn func(lineRef)) {
	for _, l := range r.lines {
		fn(l)
	}
}

// reset drops all buffered lines after they have been emitted.
//
// reset 在缓冲行输出后清空它们。
func (r *contextRing) reset() {
	r.lines = r.lines[:0]
}
