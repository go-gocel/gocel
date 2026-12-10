package admission

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

type Path string

// InScope reports whether p lies under one of the scope's paths. A scope with
// no paths admits every path.
//
// InScope 报告 p 是否位于 scope 的某条路径之下。无路径的 scope 放行所有路径。
func (p Path) InScope(s Scope) bool {
	if s.Paths == nil {
		return true
	}
	for _, root := range s.Paths {
		if pathWithin(string(root), string(p)) {
			return true
		}
	}
	return false
}

// pathWithin reports whether child is root or nested under it, by path
// components rather than string prefix so that /a/bc is not under /a/b.
// The same semantics as builtin/workspace's containment check.
//
// pathWithin 报告 child 是否为 root 或嵌套于其下——按路径分量而非字符串前缀判定，
// 故 /a/bc 不在 /a/b 之下。与 builtin/workspace 的越界判定语义相同。
func pathWithin(root, child string) bool {
	if child == root {
		return true
	}
	rel, err := filepath.Rel(root, child)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Hostname is a network resource: a hostname without scheme or port. (It is
// not protocol.Host, which names where a tool's code came from.)
//
// Hostname 是网络资源：不带 scheme 与端口的主机名。（它不是 protocol.Host——后者
// 命名工具代码的来源。）

func containsPath(all []Path, p Path) bool {
	for _, x := range all {
		if x == p {
			return true
		}
	}
	return false
}

// DecisionKind is the verdict on a Request.
//
// DecisionKind 是对一个 Request 的裁决。

