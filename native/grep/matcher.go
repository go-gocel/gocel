package grep

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// matcherFlags carries the matching-semantics switches used to compile
// one run's patterns.
//
// matcherFlags 携带编译一次运行所有模式所用的匹配语义开关。
type matcherFlags struct {
	literal    bool
	ignoreCase bool
	word       bool
	wholeLine  bool
	invert     bool
}

// lineMatcher decides whether a line matches and, for only-matching output,
// where the matches are. All patterns are combined into a single alternation
// so non-overlapping scanning matches grep's left-to-right semantics.
//
// lineMatcher 判定一行是否匹配，并在 only-matching 输出时给出匹配区间。
// 所有模式合并为单个选择表达式，使不重叠扫描与 grep 的从左到右语义一致。
type lineMatcher struct {
	re     *regexp.Regexp
	word   bool
	whole  bool
	invert bool
}

// compileMatcher compiles every pattern into the matcher. Patterns are
// normalized as literal quoting, optional per-pattern word wrapping, then
// joined with |, then whole-line anchoring and case folding. A single
// unparseable pattern fails the whole run (contract at the entry point).
//
// compileMatcher 将所有模式编译进匹配器。模式按字面量化、可选的逐模式
// 单词包裹归一化，再用 | 连接，最后整行锚定与大小写折叠。任一模式无法
// 解析都会让整次运行失败（入口处契约）。
func compileMatcher(patterns []string, flags matcherFlags) (*lineMatcher, error) {
	m := &lineMatcher{word: flags.word && !flags.wholeLine, whole: flags.wholeLine, invert: flags.invert}

	bodies := make([]string, 0, len(patterns))
	for _, p := range patterns {
		body := p
		if flags.literal {
			body = regexp.QuoteMeta(body)
		}
		if m.word && hasWordEdges(body) {
			// \b is zero-width, so reported spans still cover the body.
			body = `\b(?:` + body + `)\b`
		}
		bodies = append(bodies, "(?:"+body+")")
	}

	combined := strings.Join(bodies, "|")
	if m.whole {
		combined = "^(?:" + combined + ")$"
	}
	if flags.ignoreCase {
		combined = "(?i)" + combined
	}

	re, err := regexp.Compile(combined)
	if err != nil {
		return nil, fmt.Errorf("grep: invalid pattern: %w", err)
	}
	m.re = re
	return m, nil
}

// matchSpans returns the non-overlapping match spans of line, or nil when
// the line does not match. Whole-line mode reports the full line.
//
// matchSpans 返回 line 上互不重叠的匹配区间；不匹配时返回 nil。整行模式
// 返回整行区间。
func (m *lineMatcher) matchSpans(line string) [][2]int {
	if m.whole {
		if m.re.MatchString(line) {
			return [][2]int{{0, len(line)}}
		}
		return nil
	}
	locs := m.re.FindAllStringIndex(line, -1)
	if len(locs) == 0 {
		return nil
	}
	spans := make([][2]int, 0, len(locs))
	for _, loc := range locs {
		if !m.word || wordBoundary(line, loc[0], loc[1]) {
			spans = append(spans, [2]int{loc[0], loc[1]})
		}
	}
	if len(spans) == 0 {
		return nil
	}
	return spans
}

// hasWordEdges reports whether the pattern body begins and ends with a word
// character, i.e. whether wrapping it in \b preserves grep -w semantics.
//
// hasWordEdges 判断模式体是否以单词字符开头和结尾，即用 \b 包裹能否
// 保持 grep -w 语义。
func hasWordEdges(body string) bool {
	if body == "" {
		return false
	}
	return isWordByte(body[0]) && isWordByte(body[len(body)-1])
}

// isWordByte reports whether b is an ASCII word constituent, used only as a
// cheap decision for word wrapping.
//
// isWordByte 判断 b 是否为 ASCII 单词字符，仅用于是否包裹单词边界的
// 廉价判断。
func isWordByte(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// wordBoundary reports whether span [start,end) is surrounded by non-word
// runes, the exact boundary check behind grep -w. It is Unicode-aware, so a
// UTF-8 letter adjacent to the match still counts as a word constituent.
//
// wordBoundary 判断区间 [start,end) 两侧是否均为非单词 rune，即 grep -w
// 背后的精确边界检查。它识别 Unicode，因此紧邻匹配的 UTF-8 字母仍算作
// 单词字符。
func wordBoundary(line string, start, end int) bool {
	if start > 0 {
		if r, _ := utf8.DecodeLastRuneInString(line[:start]); isWordRune(r) {
			return false
		}
	}
	if end < len(line) {
		if r, _ := utf8.DecodeRuneInString(line[end:]); isWordRune(r) {
			return false
		}
	}
	return true
}

// isWordRune reports whether r is a word constituent (letter, digit, or
// underscore).
//
// isWordRune 判断 r 是否为单词字符（字母、数字或下划线）。
func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
