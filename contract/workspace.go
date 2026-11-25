package contract

import (
	"errors"
	"io/fs"
)

// Caps is the workspace file-capability projection: read, write and execute
// permissions the session derives from its own policy.
//
// Caps 是工作区文件能力投影：读、写、执行权限，由会话据自身策略派生。
type Caps struct {
	Read  bool
	Write bool
	Exec  bool
}

// Containment is the path-containment policy of a workspace.
//
// Containment 是工作区的路径越界策略。
type Containment int

const (
	// ContainRoot allows paths inside the root only (default, fail-closed).
	// ContainRoot 仅允许 root 内路径（默认，fail-closed）。
	ContainRoot Containment = iota
	// ContainNone allows paths anywhere (danger-full-access).
	// ContainNone 允许任意路径（danger-full-access）。
	ContainNone
)

// Workspace is the single, immutable source of root, path-resolution and
// capability facts bound to one turn. It is the port every workspace
// implementation satisfies: the default one in builtin/workspace, and any
// other a host supplies.
//
// Workspace 是一次 turn 绑定的根、路径解析与能力事实的单一不可变来源。
// 它是每个工作区实现都满足的端口：builtin/workspace 中的默认实现，以及宿主
// 提供的任何其他实现。
type Workspace interface {
	// Root returns the absolute workspace root.
	// Root 返回工作区的绝对根。
	Root() string

	// Resolve turns a relative (or in-root absolute) path into an absolute
	// path and enforces the containment policy.
	// Resolve 将相对（或 root 内绝对）路径转为绝对路径，并强制越界策略。
	Resolve(rel string) (string, error)

	// ExecDir returns the default directory for shell commands.
	// ExecDir 返回 shell 命令的默认目录。
	ExecDir() string

	// Caps returns the workspace file-capability projection.
	// Caps 返回工作区的文件能力投影。
	Caps() Caps

	// Containment returns the workspace path-containment policy.
	// Containment 返回工作区的路径越界策略。
	Containment() Containment

	// Contains reports whether p falls inside the root after normalisation.
	// Contains 报告 p 归一后是否落在 root 内。
	Contains(p string) bool

	// ReadFS returns a read-only filesystem view gated by the Read capability.
	// ReadFS 返回受 Read 能力门控的只读文件系统视图。
	ReadFS() fs.FS
}

// ErrEscape reports a path that escapes a ContainRoot workspace.
//
// ErrEscape 报告逃离 ContainRoot 工作区的路径。
var ErrEscape = errors.New("workspace: path escapes root")

// ErrCapability reports an operation denied by the workspace Caps.
//
// ErrCapability 报告被工作区 Caps 拒绝的操作。
var ErrCapability = errors.New("workspace: operation not permitted by caps")
