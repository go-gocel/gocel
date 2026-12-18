package agent

import (
	"time"

	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/toolexec/native/edit"
	"github.com/go-gocel/gocel/internal/toolexec/native/find"
	"github.com/go-gocel/gocel/internal/toolexec/native/grep"
	"github.com/go-gocel/gocel/internal/toolexec/native/read"
	"github.com/go-gocel/gocel/internal/toolexec/native/shell"
	"github.com/go-gocel/gocel/internal/toolexec/native/write"
)

// ── Bundled tools ─────────────────────────────────────────────────────────
//
// The framework installs no tool on its own. These functions fold the
// bundled tool sets into named extensions the caller passes to
// WithExtension; each set is one extension so it can be added, withheld or
// replaced as a unit. A tool the framework does not bundle is a Callable the
// caller defines and folds the same way.
//
// 框架不自行安装任何工具。这些函数把内置工具集折成命名的扩展，由调用方传给
// WithExtension；每个工具集是一个扩展，可作为整体添加、保留或替换。框架未内置
// 的工具就是调用方自定义的 Callable，以同样方式折叠。

// FileSystem bundles the file tools: read, write, edit, grep and find. They
// act inside the agent's workspace and declare their effects so the policy
// judges every call.
//
// FileSystem 捆绑文件工具：read、write、edit、grep、find。它们在 agent 的工作区内
// 操作，并声明各自的副作用，使策略能裁判每次调用。
func FileSystem() extension.Extension {
	callables := append(append(append(append(
		read.Tools(),
		write.Tools()...),
		edit.Tools()...),
		grep.Tools()...),
		find.Tools()...)
	return extension.NewExtension("filesystem", callables, nil)
}

// ShellOption configures the bundled shell tool.
//
// ShellOption 配置内置的 shell 工具。
type ShellOption func(*shellConfig)

// shellConfig records the public options as plain values; Shell turns them
// into the tool's own options at construction, so no internal type appears
// in a public signature.
//
// shellConfig 以纯值记录公开选项；Shell 在构造时把它们转成工具自己的选项，使公开
// 签名中不出现任何 internal 类型。
type shellConfig struct {
	defaultTimeout time.Duration
	maxTimeout     time.Duration
	shellName      string
	shellArgs      []string
}

// ShellWithDefaultTimeout sets the timeout used when the model declares none.
//
// ShellWithDefaultTimeout 设置模型未声明超时时使用的超时。
func ShellWithDefaultTimeout(d time.Duration) ShellOption {
	return func(c *shellConfig) { c.defaultTimeout = d }
}

// ShellWithMaxTimeout caps the timeout the model may declare.
//
// ShellWithMaxTimeout 限制模型可声明的最大超时。
func ShellWithMaxTimeout(d time.Duration) ShellOption {
	return func(c *shellConfig) { c.maxTimeout = d }
}

// ShellWithShell selects the shell binary and its fixed leading arguments.
// Empty uses the platform default.
//
// ShellWithShell 选择 shell 可执行文件及其固定的前置参数。为空时使用平台默认。
func ShellWithShell(name string, args ...string) ShellOption {
	return func(c *shellConfig) { c.shellName, c.shellArgs = name, args }
}

// Shell bundles the shell tool. It runs commands in the workspace's exec
// directory and declares the exec effect, so a policy sees every command.
//
// Shell 捆绑 shell 工具。它在工作区的执行目录中运行命令，并声明 exec 副作用，
// 使策略能看见每条命令。
func Shell(opts ...ShellOption) extension.Extension {
	var cfg shellConfig
	for _, o := range opts {
		o(&cfg)
	}
	var toolOpts []shell.Option
	if cfg.defaultTimeout > 0 {
		toolOpts = append(toolOpts, shell.WithDefaultTimeout(cfg.defaultTimeout))
	}
	if cfg.maxTimeout > 0 {
		toolOpts = append(toolOpts, shell.WithMaxTimeout(cfg.maxTimeout))
	}
	if cfg.shellName != "" {
		toolOpts = append(toolOpts, shell.WithShell(cfg.shellName, cfg.shellArgs...))
	}
	return extension.NewExtension("shell", shell.Tools(toolOpts...), nil)
}
