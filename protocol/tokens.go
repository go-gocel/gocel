package protocol

import "unicode/utf8"

// EstimateTokens provides a rough token estimation for messages.
// Uses ~4 chars per token for ASCII, ~1 char per token for CJK as a conservative estimate.
// EstimateTokens 对消息做粗略的 token 估算：保守估计 ASCII 约 4 字符/token、
// CJK 约 1 字符/token。
func EstimateTokens(msgs []*Message) int {
	var total int
	for _, m := range msgs {
		if m == nil {
			continue
		}
		if len(m.ContentParts) > 0 {
			for _, p := range m.ContentParts {
				switch p.Type {
				case ContentTypeText:
					total += weightedRuneCount(p.Text)
				case ContentTypeImageURL:
					total += weightedRuneCount(p.ImageURL) + 50 // URL overhead
				case ContentTypeImageData:
					total += len(p.ImageData.Data) / 4 // rough base64 → token
				default:
					total += 50
				}
			}
		} else {
			total += weightedRuneCount(m.Content)
		}
		total += weightedRuneCount(m.ReasoningContent)
		for _, tc := range m.ToolCalls {
			total += weightedRuneCount(tc.Function.Name) + weightedRuneCount(tc.Function.Arguments)
		}
		total += 12 // per-message overhead
	}
	if total == 0 {
		return 0
	}
	return total / 4
}

// weightedRuneCount estimates effective characters accounting for CJK density.
// CJK characters (CJK Unified Ideographs U+4E00–U+9FFF, plus extensions)
// typically consume more token budget; we weight them at 4× to compensate.
func weightedRuneCount(s string) int {
	total := utf8.RuneCountInString(s)
	// For every CJK rune, add 3 extra to the numerator
	// (1 base + 3 extra = 4 weight, so each CJK char ≈ ~1 token after /4)
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			total += 3
		}
	}
	return total
}
