package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-gocel/gocel/contract"
)

type config struct {
	caps        contract.Caps
	containment contract.Containment
	execDir     string
}

// Option configures Open. The zero construction (no options) is the strictest
// tier: read-only + ContainRoot.
//
// Option 配置 Open。零构造（无选项）是最严档：只读 + ContainRoot。
type Option func(*config)

// WithCaps sets the file-capability projection.
//
// WithCaps 设置文件能力投影。
func WithCaps(c contract.Caps) Option { return func(cfg *config) { cfg.caps = c } }

// WithContainment sets the path-containment policy.
//
// WithContainment 设置路径越界策略。
func WithContainment(c contract.Containment) Option { return func(cfg *config) { cfg.containment = c } }

// WithExecDir sets the default execution directory (shell cwd). Relative
// values are resolved against the root.
//
// WithExecDir 设置默认执行目录（shell cwd）。相对值相对 root 解析。
func WithExecDir(dir string) Option { return func(cfg *config) { cfg.execDir = dir } }

// Workspace is an immutable path and capability projection. Once Open
// returns, its values never change; a session that widens permission opens a
// new workspace for the next turn.
//
// Workspace 是不可变的路径与能力投影。Open 返回后取值不变；放宽权限的会话
// 为下一轮打开新工作区。
type Workspace struct {
	root        string // absolute, cleaned
	realRoot    string // root with symlinks resolved
	caps        contract.Caps
	containment contract.Containment
	execDir     string
	readFS      fs.FS
}

var _ contract.Workspace = (*Workspace)(nil)

// Open creates a workspace rooted at root. The root must exist and be a
// directory; no options yields the strictest tier (read-only + ContainRoot).
// Read-only is enforced: the write, edit and terminal tools refuse to run
// under it. A host that wants the agent to change files or run commands asks
// for it explicitly: Open(dir, WithCaps(Caps{Read: true, Write: true, Exec: true})).
//
// Open 创建以 root 为根的工作区。root 必须存在且为目录；无选项即最严档
// （只读 + ContainRoot）。只读是被强制的：write、edit、terminal 工具在此之下拒绍运行。
// 要让 agent 改文件或跑命令的宿主必须显式声明：Open(dir, WithCaps(Caps{Read: true, Write: true, Exec: true}))。
func Open(root string, opts ...Option) (*Workspace, error) {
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

	cfg := config{caps: contract.Caps{Read: true}}
	for _, opt := range opts {
		opt(&cfg)
	}

	w := &Workspace{
		root:        abs,
		realRoot:    filepath.Clean(realRoot),
		caps:        cfg.caps,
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
func (w *Workspace) Root() string { return w.root }

// Caps returns the workspace's file-capability projection.
//
// Caps 返回工作区的文件能力投影。
func (w *Workspace) Caps() contract.Caps { return w.caps }

// Containment returns the workspace's path-containment policy.
//
// Containment 返回工作区的路径越界策略。
func (w *Workspace) Containment() contract.Containment { return w.containment }

// Resolve turns a relative (or in-root absolute) path into an absolute path
// and enforces Containment. On ContainRoot it first normalizes "..", then
// verifies the realpath (symlinks resolved on the deepest existing ancestor)
// still lands inside the root; ContainNone skips the root check but still
// normalizes.
//
// Resolve 将相对（或 root 内绝对）路径转为绝对路径并强制 Containment。
// ContainRoot 下先归一 ".."，再校验 realpath（最深已存在祖先的符号链接被
// 解析）仍落在 root 内；ContainNone 跳过 root 校验但仍做归一。
func (w *Workspace) Resolve(rel string) (string, error) {
	if w == nil {
		return "", errors.New("workspace: nil workspace")
	}
	var abs string
	if filepath.IsAbs(rel) {
		abs = filepath.Clean(rel)
	} else {
		abs = filepath.Clean(filepath.Join(w.root, rel))
	}
	if w.containment == contract.ContainNone {
		return abs, nil
	}
	if !pathWithin(w.root, abs) {
		return "", contract.ErrEscape
	}
	// Realpath check: resolve symlinks on the deepest existing ancestor so a
	// symlink inside the root cannot point outside it.
	real, err := realpathExisting(abs)
	if err != nil {
		return "", err
	}
	if !pathWithin(w.realRoot, real) {
		return "", contract.ErrEscape
	}
	return abs, nil
}

// Contains reports whether p is inside the root after normalization.
//
// Contains 报告 p 归一后是否落在 root 内。
func (w *Workspace) Contains(p string) bool {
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
func (w *Workspace) ReadFS() fs.FS {
	return w.readFS
}

// WriteFile writes data to rel, gated by the Write capability and resolved
// (and thus containment-checked) first.
//
// WriteFile 将 data 写入 rel，先受 Write 能力门控并 Resolve（因而经过越界
// 校验）。
func (w *Workspace) WriteFile(rel string, data []byte, perm fs.FileMode) error {
	if w == nil {
		return errors.New("workspace: nil workspace")
	}
	if !w.caps.Write {
		return contract.ErrCapability
	}
	abs, err := w.Resolve(rel)
	if err != nil {
		return err
	}
	return os.WriteFile(abs, data, perm)
}

// ExecDir returns the default execution directory (shell cwd).
//
// ExecDir 返回默认执行目录（shell cwd）。
func (w *Workspace) ExecDir() string { return w.execDir }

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
type resolveFS struct{ w *Workspace }

// Open implements fs.FS.
// Open 实现 fs.FS。
func (r *resolveFS) Open(name string) (fs.File, error) {
	if !r.w.caps.Read {
		return nil, contract.ErrCapability
	}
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
