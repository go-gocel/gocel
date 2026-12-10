package admission

import (
	"context"
	"errors"

	"github.com/go-gocel/gocel/protocol"
)

// Policy is the run's permission source. Given one Request — an effect
// falling on a resource — it returns a Decision. It is pure: no I/O, no
// blocking, no state; the same request always yields the same verdict. It
// is the one place a call is judged; nothing downstream of it re-checks.
//
// Ask is a first-class verdict: the engine pauses for a human and admits the
// request only on approval. Deny carries a reason people can read.
//
// Policy 是运行的权限来源。给定一个 Request——落在某资源上的一项作用——它返回一个
// Decision。它是纯的：无 I/O、无阻塞、无状态；同一请求永远得到同一裁决。它是调用被
// 裁判的唯一场所；其下游没有任何再检查。
//
// Ask 是一等裁决：引擎为人暂停，仅在批准后放行请求。Deny 携带人可读的理由。
type Policy interface {
	Decide(req protocol.Request) protocol.Decision
}

// PolicyFunc adapts a function to Policy.
//
// PolicyFunc 把函数适配为 Policy。
type PolicyFunc func(protocol.Request) protocol.Decision

// Decide calls f.
// Decide 调用 f。
func (f PolicyFunc) Decide(req protocol.Request) protocol.Decision { return f(req) }

// Intersect returns a Policy admitting a request only when every given
// policy admits it: any Deny is Deny, else any Ask is Ask, else Allow. A nil
// side is skipped, so Intersect(host, user) composes the host's floor with
// the user's preference without either knowing about the other.
//
// Intersect 返回只在每个给定策略都放行时才放行的 Policy：任一 Deny 即 Deny，否则任一
// Ask 即 Ask，否则 Allow。nil 侧被跳过，故 Intersect(host, user) 把宿主的底线与用户
// 的偏好组合起来，二者互不知晓。
