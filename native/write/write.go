package write

import (
	"context"
	"fmt"
	"github.com/go-gocel/gocel/protocol"
	"os"
	"path/filepath"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext"
	"github.com/go-gocel/gocel/ext/pathspec"
	"github.com/go-gocel/gocel/toolutil"
)

// Provider supplies the file-writing ext.
//
// Provider 提供文件写入工具。

type Provider struct {
	tools []contract.Callable
}

// New creates a write provider.
//
// New 创建写文件 provider。
func New() *Provider {
	p := &Provider{}
	p.tools = []contract.Callable{ext.MustFromFunc(p.call,
		ext.WithName("write"),
		ext.WithDescription("Write content to a file, creating parent directories if needed. Use this for full-file writes; prefer edit for surgical changes. Pass expect_version from a read to reject overwriting a file changed since that read."),
		ext.WithEffects(protocol.EffectWrite),
		ext.WithSource(protocol.HostGo),
	)}
	return p
}

// Name returns the provider name (single-tool provider: registers unprefixed).
// Name 返回提供者名称（单工具提供者：注册时不加前缀）。
func (p *Provider) Name() string { return "write" }

// ListTools returns the provider's tools.
//
// ListTools 返回该 provider 提供的工具列表。
func (p *Provider) ListTools(_ context.Context) ([]contract.Callable, error) {
	return p.tools, nil
}

// writeArgs is the write tool's input: the schema is derived from the tags.
// writeArgs 是 write 工具的入参：schema 由 tag 自动推导。
type writeArgs struct {
	Path           string `json:"path" description:"Path to the file"`
	Content        string `json:"content" description:"Content to write"`
	CreateBackup   bool   `json:"create_backup,omitempty" description:"Create .bak backup before overwriting (default false)"`
	ExpectVersion  string `json:"expect_version,omitempty" description:"Version fingerprint from a prior read of this path. When set, the write is rejected if the file changed since that read (stale version) — prevents blind overwrites of externally modified files."`
	CreateIfAbsent bool   `json:"create_if_absent,omitempty" description:"Only create the file when it does not exist; reject when it already does (default false)."`
}

// call writes the content to the file, honoring the version guard, backup,
// and create-if-absent options.
//
// call 把内容写入文件，并遵循版本校验、备份与 create_if_absent 选项。
func (p *Provider) call(ctx context.Context, env contract.RunContext, args writeArgs) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	default:
	}

	if env != nil && env.Workspace() != nil && !env.Workspace().Caps().Write {
		return "", fmt.Errorf("%w: write", contract.ErrCapability)
	}

	if args.Path == "" {
		return "", fmt.Errorf("write: path is required")
	}
	abs, err := pathspec.Resolve(env, args.Path)
	if err != nil {
		return "", err
	}
	args.Path = abs

	// Serialize the observe-then-mutate window per path. The version check and
	// the write must be one step: a concurrent writer that slips between them
	// would turn the guard into a false "fresh" verdict. pi pairs its version
	// checks with withFileMutationQueue (core/tools/file-mutation-queue.ts);
	// gocel keeps the atomic write on top of the same queue.
	//
	// 按路径串行化"观察后变更"窗口。版本校验与写入必须是一步：插入其间的并发
	// 写者会把守卫变成虚假的"新鲜"结论。pi 用 withFileMutationQueue
	// （core/tools/file-mutation-queue.ts）配合版本校验；gocel 在同一队列之上
	// 保留原子写。
	unlock := toolutil.LockFile(abs)
	defer unlock()

	// Version guard (DSH fs-observation-policy semantics): a stale-version
	// expectation rejects the write before any mutation — the file changed
	// since the caller's read.
	if args.ExpectVersion != "" {
		if err := toolutil.CheckVersion(args.Path, args.ExpectVersion); err != nil {
			return "", err
		}
	}
	// createIfAbsent guard: the write must not clobber an existing file.
	if args.CreateIfAbsent {
		if _, err := os.Stat(args.Path); err == nil {
			return "", fmt.Errorf("write: %q already exists and create_if_absent is set", args.Path)
		}
	}

	// Backup existing file if requested
	backupPath := ""
	if args.CreateBackup {
		if _, err := os.Stat(args.Path); err == nil {
			backupPath = args.Path + ".bak"
			if err := copyFile(args.Path, backupPath); err != nil {
				return "", fmt.Errorf("write: create backup: %w", err)
			}
		}
	}

	dir := filepath.Dir(args.Path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("write: create dir: %w", err)
	}
	// Atomic write: a failed write never truncates the existing file, and the
	// new content inherits its mode instead of resetting it to 0644.
	if err := toolutil.WriteFileAtomic(args.Path, []byte(args.Content), toolutil.FilePerm(args.Path, toolutil.DefaultPerm())); err != nil {
		return "", fmt.Errorf("write: %w", err)
	}
	data := map[string]any{
		"path": args.Path,
		"size": len(args.Content),
	}
	if backupPath != "" {
		data["backup"] = backupPath
	}
	if v, err := toolutil.FileVersion(args.Path); err == nil {
		data["version"] = v
	}
	return toolutil.FormatResult(fmt.Sprintf("written to %s (%d bytes)", args.Path, len(args.Content)), data), nil
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return toolutil.WriteFileAtomic(dst, data, toolutil.FilePerm(src, toolutil.DefaultPerm()))
}

// AllCallables returns all tools in this package.
//
// AllCallables 返回本包的全部工具。
func AllCallables() []contract.Callable {
	tools, _ := New().ListTools(context.Background())
	return tools
}

// Ext returns the write capability as a native extension under its bare name.
// Ext 将 write 能力作为原生扩展以裸名返回。
func Ext() contract.Extension {
	return contract.NewExtension(New().Name(), AllCallables(), nil)
}
