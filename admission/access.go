package admission

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)


// Request is one effect an agent asks to produce, addressed at the resource
// it falls on. A single tool call yields one Request per effect the tool
// declares; the permission system judges each on its own.
//
// Request 是 agent 请求产生的一项作用，指向它所落的资源。一次工具调用按其声明的每个
// effect 各产生一个 Request；权限系统逐个裁决。
type Request struct {
	// Effect is the class of the effect asked for.
	// Effect 是所请求作用的类别。
	Effect Effect `json:"effect"`

	// Resource is what the effect falls on; NoResource when the effect has
	// no addressable target (a shell command, a computation).
	// Resource 是作用所落的对象；作用无可寻址目标时（shell 命令、纯计算）为
	// NoResource。
	Resource Resource `json:"resource,omitempty"`

	// Tool is the callable that would produce the effect.
	// Tool 是将产生该作用的可调用。
	Tool string `json:"tool"`

	// Args is the tool's raw JSON arguments, for a policy that needs more
	// than the resolved Resource.
	// Args 是工具的原始 JSON 参数，供需要比已解析 Resource 更多信息的策略使用。
	Args string `json:"args,omitempty"`
}

// Resource is what an effect falls on. It is compared against a Scope, never
// against another Resource: the question is always "is this inside that".
//
// Resource 是作用所落的对象。它只与 Scope 比较，不与另一个 Resource 比较：问题永远是
// 「这个是否在那个之内」。
type Resource interface {
	// InScope reports whether the resource lies within scope.
	// InScope 报告该资源是否落在 scope 之内。
	InScope(Scope) bool
}

// Path is a filesystem resource. It must be absolute and cleaned before it
// reaches the permission system: a scope comparison on a relative path is a
// comparison on nothing.
//
// Path 是文件系统资源。抵达权限系统前必须是已解析的绝对路径：对相对路径做范围比较
// 等于什么都没比较。

type NoResource struct{}

// InScope is always true: with no target there is nothing to be outside of.
//
// InScope 恒为真：没有目标，也就没有「之外」。
func (NoResource) InScope(Scope) bool { return true }

// Scope is a set of resources an effect may fall on. The zero scope admits
// every resource; it is the shape of "no restriction".
//
// Scope 是作用可落于其上的资源集合。零值 Scope 放行所有资源——它就是「无限制」
// 的形态。

