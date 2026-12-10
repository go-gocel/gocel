package shell

import "strings"

// stripANSI removes terminal escape sequences from command output before it
// reaches the model. Colors and cursor movement are noise in a text result:
// they cost tokens and can break a model's line-oriented reading of stack
// traces.
//
// Reference: pi strips ANSI from built-in shell output the same way before
// accumulating it (core/tools/bash.js / renderers/bash.js). gocel strips only
// the model-facing text; progress frames stay untouched because a chunk may
// split an escape sequence, which is harmless in a UI delta but would corrupt
// the final text if applied per chunk.
//
// stripANSI 在命令输出到达模型前去掉终端转义序列。颜色与光标移动在文本结果里
// 是噪声：既耗 token，也会破坏模型按行阅读栈回溯。
//
// 参考：pi 同样在内置 shell 输出进入累加器前剥离 ANSI
// （core/tools/bash.js / renderers/bash.js）。gocel 只剥离面向模型的文本；
// 进度帧不动，因为一个块可能切开转义序列——对 UI 增量无害，但逐块处理会破坏
// 最终文本。
func stripANSI(s string) string {
	if !strings.ContainsRune(s, 0x1b) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != 0x1b {
			b.WriteByte(c)
			continue
		}
		if i+1 >= len(s) {
			break
		}
		switch s[i+1] {
		case '[': // CSI: parameter/intermediate bytes, then a final byte @-~
			i += 2
			for i < len(s) && s[i] >= 0x20 && s[i] <= 0x3f {
				i++
			}
			// i now indexes the final byte (or the end); the loop's i++ skips it.
		case ']': // OSC: terminated by BEL or ST (ESC \)
			i += 2
			for i < len(s) && s[i] != 0x07 {
				if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
					i++
					break
				}
				i++
			}
		default: // two-byte escape (e.g. ESC c)
			i++
		}
	}
	return b.String()
}
