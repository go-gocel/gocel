package host

import (
	"strings"
)

// SanitizeName maps an arbitrary tool name onto the LLM function-name
// character set [a-zA-Z0-9_-], replacing any other rune with '_'. It is the
// single source of the rule, shared by the MCP and skill hosts so a remote or
// authored name is normalized identically before it reaches the kernel.
//
// A host keeps the original name for its own wire call; only the exposed name
// is sanitized.
//
// SanitizeName 把任意工具名映射到 LLM 函数名字符集 [a-zA-Z0-9_-]，其余 rune
// 替换为 '_'。它是规则的单一来源，被 MCP 与 skill 宿主共享，使远程或编写出的
// 名字在抵达内核前以相同方式规范化。
//
// 宿主为自己的线上调用保留原名；只有对外暴露的名字被净化。
func SanitizeName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}
