// Package pathspec resolves a tool-supplied path against the run's workspace.
//
// A tool never joins paths by hand: it names what the model asked for and this
// package turns that into an absolute path inside the run's Workspace,
// enforcing containment. Resolution is per-turn state (the workspace comes from
// the RunContext), so the package holds no state of its own.
//
// Package pathspec 按运行的 Workspace 解析工具提供的路径。
//
// 工具从不手工拼接路径：它只给出模型所要求的名称，由本包转换为该运行 Workspace
// 内的绝对路径并强制越界策略。解析是逐轮状态（Workspace 来自 RunContext），故
// 本包不持有自身状态。
package pathspec

import (
	"github.com/go-gocel/gocel/internal/workspace"
	"strings"
)

// Resolve turns a tool-supplied path into an absolute path through the turn's
// Workspace, enforcing containment. When no env/workspace is bound (a bare tool
// call in a test), the path is returned unchanged.
//
// Resolve 经 turn 的 Workspace 把工具提供的路径转为绝对路径并强制越界策略。
// 未绑定 env/workspace（测试中的裸调用）时原样返回。
//
// A leading "@" is dropped before resolution: models routinely write "@src/a.go"
// (mention syntax) and pi's built-in tools strip the same prefix in
// core/tools/path-utils.js, so the convention is shared rather than re-learned
// per tool. A bare "@" is not a path prefix and is left untouched.
//
// 解析前去掉前导 "@"：模型常写 "@src/a.go"（提及语法），pi 的内置工具在
// core/tools/path-utils.js 中剥掉同样前缀，故该约定在工具间共享，无需逐工具
// 重新学习。单独的 "@" 不是路径前缀，原样保留。
func Resolve(env Run, p string) (string, error) {
	// Only a prefix before a real path is mention syntax; a bare "@" stays.
	// 只有真实路径前的 "@" 才是提及语法；单独的 "@" 保留。
	if len(p) > 1 {
		p = strings.TrimPrefix(p, "@")
	}
	if env == nil {
		return p, nil
	}
	ws := env.Workspace()
	if ws == nil {
		return p, nil
	}
	return ws.Resolve(p)
}

// Run is what path resolution needs from the turn: its Workspace. It is
// declared here, at the consumer, so a tool's path helper never depends on
// the kernel's run context.
//
// Run 是路径解析对一轮运行所需的全部：它的工作区。它声明在消费侧，使工具的
// 路径辅助永远不依赖内核的运行环境。
type Run interface {
	Workspace() workspace.Workspace
}
