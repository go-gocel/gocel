package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type config struct {
	containment Containment
	execDir     string
}

// Option configures Open. The zero construction (no options) is the strictest
// path tier: ContainRoot. What the agent may do to the files is the policy's
// decision (admission.Policy), not the workspace's.
//
// Option 配置 Open。零构造（无选项）是最严路径档：ContainRoot。agent 能对文件做
// 什么由策略决定（admission.Policy），而非工作区。
type Option func(*config)

// WithContainment sets the path-containment policy.
//
// WithContainment 设置路径越界策略。
func WithContainment(c Containment) Option { return func(cfg *config) { cfg.containment = c } }

// WithExecDir sets the default execution directory (shell cwd). Relative
// values are resolved against the root.
//
// WithExecDir 设置默认执行目录（shell cwd）。相对值相对 root 解析。
func WithExecDir(dir string) Option { return func(cfg *config) { cfg.execDir = dir } }

// localWorkspace is the on-disk Workspace: an immutable path projection. Once
// Open returns, its values never change; a session that widens containment
// opens a new workspace for the next turn.
//
// localWorkspace 是磁盘上的 Workspace 实现：不可变的路径投影。Open 返回后取值不变；
// 放宽越界策略的会话为下一轮打开新工作区。
type localWorkspace struct {
	root        string // absolute, cleaned
	realRoot    string // root with symlinks resolved
	containment Containment
	execDir     string
	readFS      fs.FS
}

var _ Workspace = (*localWorkspace)(nil)

// Open creates a workspace rooted at root. The root must exist and be a
// directory; no options yields the strictest path tier (ContainRoot). Whether
// the agent may read, write or execute is decided by its Policy at the single
// admission point, not here.
//
// Open 创建以 root 为根的工作区。root 必须存在且为目录；无选项即最严路径档
// （ContainRoot）。agent 能否读、写、执行由其 Policy 在唯一准入点决定，而非在此。
func Open(root string, opts ...Option) (Workspace, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("workspace: root must not be empty")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	abs = filepath.Clean(abs)
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("workspace: root is not a directory")
	}
	realRoot, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}

	cfg := config{}
	for _, opt := range opts {
		opt(&cfg)
	}

	w := &localWorkspace{
		root:        abs,
		realRoot:    filepath.Clean(realRoot),
		containment: cfg.containment,
		execDir:     abs,
	}
	if cfg.execDir != "" {
		dir, err := w.Resolve(cfg.execDir)
		if err != nil {
			return nil, err
		}
		w.execDir = dir
	}
	w.readFS = &resolveFS{w: w}
	return w, nil
}

// Root returns the absolute, cleaned workspace root.
//
// Root 返回绝对、清理后的工作区根。
func (w *localWorkspace) Root() string { return w.root }

// Containment returns the workspace's path-containment policy.
//
// Containment 返回工作区的路径越界策略。
func (w *localWorkspace) Containment() Containment { return w.containment }

// Resolve turns a relative (or in-root absolute) path into an absolute path
// and enforces Containment. On ContainRoot it first normalizes "..", then
// verifies the realpath (symlinks resolved on the deepest existing ancestor)
// still lands inside the root; ContainNone skips the root check but still
// normalizes.
//
// Resolve 将相对（或 root 内绝对）路径转为绝对路径并强制 Containment。
// ContainRoot 下先归一 ".."，再校验 realpath（最深已存在祖先的符号链接被
// 解析）仍落在 root 内；ContainNone 跳过 root 校验但仍做归一。
func (w *localWorkspace) Resolve(rel string) (string, error) {
	if w == nil {
		return "", errors.New("workspace: nil workspace")
	}
	var abs string
	if filepath.IsAbs(rel) {
		abs = filepath.Clean(rel)
	} else {
		abs = filepath.Clean(filepath.Join(w.root, rel))
	}
	if w.containment == ContainNone {
		return abs, nil
	}
	if !pathWithin(w.root, abs) {
		return "", ErrEscape
	}
	// Realpath check: resolve symlinks on the deepest existing ancestor so a
	// symlink inside the root cannot point outside it.
	real, err := realpathExisting(abs)
	if err != nil {
		return "", err
	}
	if !pathWithin(w.realRoot, real) {
		return "", ErrEscape
	}
	return abs, nil
}

// Contains reports whether p is inside the root after normalization.
//
// Contains 报告 p 归一后是否落在 root 内。
func (w *localWorkspace) Contains(p string) bool {
	if w == nil {
		return false
	}
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(w.root, p)
	}
	return pathWithin(w.root, filepath.Clean(abs))
}

// ReadFS returns a read-only filesystem view gated by the Read capability.
// Every Open resolves through Resolve, so ContainRoot's symlink-escape check
// is enforced — a bare os.DirFS(root) would not be.
//
// ReadFS 返回受 Read 能力门控的只读文件系统视图。每次 Open 都经 Resolve，
// 因此 ContainRoot 的符号链接逃逸校验生效——裸 os.DirFS(root) 不会。
func (w *localWorkspace) ReadFS() fs.FS {
	return w.readFS
}

// ExecDir returns the default execution directory (shell cwd).
//
// ExecDir 返回默认执行目录（shell cwd）。
func (w *localWorkspace) ExecDir() string { return w.execDir }

// ── helpers ──────────────────────────────────────────────────────────────

// pathWithin reports whether child is root or nested under it, using
// path-component semantics (not a bare string prefix).
//
// pathWithin 报告 child 是否为 root 或嵌套其下，使用路径分量语义
// （而非裸字符串前缀）。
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

// realpathExisting resolves symlinks on the deepest existing ancestor of p.
// It does not require p itself to exist (writing a new file is legal), but
// every existing component is fully resolved.
//
// realpathExisting 解析 p 最深已存在祖先的符号链接。它不要求 p 本身存在
// （写新文件合法），但每个已存在分量都被完整解析。
func realpathExisting(p string) (string, error) {
	cur := p
	var tail []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p, nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
	real, err := filepath.EvalSymlinks(cur)
	if err != nil {
		return "", err
	}
	for i := len(tail) - 1; i >= 0; i-- {
		real = filepath.Join(real, tail[i])
	}
	return filepath.Clean(real), nil
}

// resolveFS is the fs.FS wrapper that routes every Open through Resolve.
//
// resolveFS 是让每次 Open 都经 Resolve 的 fs.FS 包装。
type resolveFS struct{ w *localWorkspace }

// Open implements fs.FS.
// Open 实现 fs.FS。
func (r *resolveFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	abs, err := r.w.Resolve(name)
	if err != nil {
		return nil, err
	}
	return os.Open(abs)
}

var _ fs.FS = (*resolveFS)(nil)
