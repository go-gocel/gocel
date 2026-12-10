package admission

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

type Hostname string

// InScope reports whether h is one of the scope's hostnames. A scope with no
// hostnames admits every host.
//
// InScope 报告 h 是否为 scope 的主机名之一。无主机名的 scope 放行所有主机。
func (h Hostname) InScope(s Scope) bool {
	if s.Hostnames == nil {
		return true
	}
	for _, want := range s.Hostnames {
		if string(h) == string(want) {
			return true
		}
	}
	return false
}

// NoResource is the resource of an effect with no addressable target.
//
// NoResource 是无可寻址目标的作用的资源。

