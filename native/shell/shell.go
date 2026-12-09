package shell

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext"
	"github.com/go-gocel/gocel/protocol"

	"github.com/go-gocel/gocel/toolutil"
)

const maxOutput = 8000

// progressChunkCap caps each streamed progress chunk (the model-facing
// output keeps its own 8K truncation; this only bounds UI event sizes).
const progressChunkCap = 8000

const (
	// DefaultTimeout is the per-command timeout used when the model declares
	// none. Ops/build/install workloads routinely exceed 30s; agents can
	// declare a longer timeout per call (see terminalArgs.Timeout).
	// DefaultTimeout 是模型未声明超时时使用的单命令超时。运维/构建/安装
	// 类任务经常超过 30s；代理可在每次调用时声明更长的超时（见
	// terminalArgs.Timeout）。
	DefaultTimeout = 30 * time.Second
	// MaxTimeout caps a declared timeout: a single synchronous terminal call
	// must not run longer than this.
	// MaxTimeout 是声明超时的上限：单次同步 terminal 调用不得超过此值。
	MaxTimeout = 10 * time.Minute
	// waitDelay bounds how long Wait blocks after cancellation when a
	// grandchild process still holds the output pipes (the shell spawns
	// children that inherit the pipes; without WaitDelay Wait would hang
	// until the grandchild exits).
	waitDelay = 5 * time.Second
)

// config is the per-toolset shell configuration (AllCallables options).
// shellName/shellArgs stay empty unless WithShell declares an override;
// empty means "use the platform-detected default".
//
// config 是每个工具栏的 shell 配置（AllCallables 选项）。除非 WithShell 声明
// 覆盖，否则 shellName/shellArgs 为空；为空表示"使用平台探测出的默认值"。
type config struct {
	defaultTimeout time.Duration
	maxTimeout     time.Duration
	shellName      string
	shellArgs      []string
}

func defaultConfig() *config {
	return &config{defaultTimeout: DefaultTimeout, maxTimeout: MaxTimeout}
}

// Option configures the shell toolset returned by AllCallables.
// Option 配置 AllCallables 返回的 shell 工具集。
type Option func(*config)

// WithDefaultTimeout sets the timeout used when the model declares none
// (e.g. ops agents want 60s, coding agents keep the 30s default).
// WithDefaultTimeout 设置模型未声明超时时的默认超时（例如运维代理想要
// 60s，编码代理保持 30s 默认值）。
func WithDefaultTimeout(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.defaultTimeout = d
		}
	}
}

// WithMaxTimeout caps a declared timeout; values above it are clamped.
// WithMaxTimeout 设置声明超时的上限；超过上限的值会被截断。
func WithMaxTimeout(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.maxTimeout = d
		}
	}
}

// WithShell overrides the shell used to execute commands (name plus the
// argument prefix that runs a command, e.g. "bash", "-c"). When omitted,
// the tool detects the platform default: $SHELL/sh on Unix, Git Bash then
// PowerShell then cmd.exe on Windows. Empty args are inferred from the
// shell name, so WithShell("cmd.exe") gets /C, not a POSIX -c.
//
// WithShell 覆盖执行命令所用的 shell（命令名 + 执行参数前缀，
// 如 "bash", "-c"）。省略时工具会探测平台默认值：Unix 上是
// $SHELL/sh，Windows 上是 Git Bash → PowerShell → cmd.exe。空参数由
// shell 名推导，因此 WithShell("cmd.exe") 得到 /C 而非 POSIX 的 -c。
func WithShell(name string, args ...string) Option {
	return func(c *config) {
		if strings.TrimSpace(name) == "" {
			return
		}
		c.shellName = name
		c.shellArgs = append([]string{}, args...)
		if len(c.shellArgs) == 0 {
			c.shellArgs = defaultShellArgs(name)
		}
	}
}

// workDir is gone: the working directory is the turn's
// Workspace.ExecDir(), read from the explicit RunContext the tool receives.

// progressPublisher publishes live stdout/stderr chunks as renderable
// tool-output frames on the execution's channel. It is the streaming path's
// single publish point: there is no context-injected sink bypass — output
// converges on the channel like every other producer.
//
// progressPublisher 将实时 stdout/stderr 块作为可渲染工具输出帧发布到执行通道。
// 它是流式路径的唯一发布点：没有 context 注入的 sink 旁路——输出与其他生产
// 者一样收敛到通道。
type progressPublisher struct {
	ctx context.Context
	env contract.RunContext
}

// emit publishes one throttled chunk as a tool-output frame. The full combined
// stdout/stderr is still collected separately for the model-facing result;
// these frames are advisory UI deltas only.
//
// emit 将一个节流后的块作为工具输出帧发布。完整合并输出仍单独收集用于面向模型
// 的结果；这些帧仅是建议性的 UI 增量。
func (p *progressPublisher) emit(chunk string) {
	if p.env == nil || chunk == "" {
		return
	}
	p.env.Emit(p.ctx, protocol.StyledOutputFrame(chunk, protocol.StyleToolOutput))
}

func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	half := maxLen / 2
	head := string(runes[:half])
	tail := string(runes[len(runes)-half:])
	return head + fmt.Sprintf("\n... [truncated %d chars] ...\n", len(runes)-maxLen) + tail
}

// formatResult renders the model-facing tool output: the echoed command, the
// (8K-truncated, head+tail kept) combined output and the exit code on
// failure. Timeouts get a dedicated marker with guidance instead of a raw
// kill error.
//
// Reference: pi's built-in bash truncates its view and keeps the untruncated
// text in a temp file, reporting that path (core/tools/bash.js,
// full_output_path), and strips ANSI before accumulating output. gocel keeps
// the head+tail view (both the first error and the final status matter to an
// agent) while adopting the spill file, ANSI stripping, and numeric exit
// code.
//
// formatResult 渲染面向模型的工具输出：回显命令、（8K 截断、保留头+尾的）
// 合并输出，以及失败时的退出码。超时得到带指引的专用标记，而非赤裸的 kill
// 错误。
//
// 参考：pi 的内置 bash 截断其视图并把未截断文本留在临时文件并报告该路径
// （core/tools/bash.js 的 full_output_path），且在累加前剥离 ANSI。gocel 保留
// 头+尾视图（首个错误与最终状态对 agent 都重要），同时采纳落盘文件、ANSI 剥离
// 与数字退出码。
func formatResult(command string, output []byte, err error, timeoutErr error) string {
	var result strings.Builder

	// Echo the command. Multi-line commands get "> " continuation prefixes
	// so the output is not confused with the command text.
	if command != "" {
		fmt.Fprintf(&result, "$ %s\n", strings.ReplaceAll(stripANSI(command), "\n", "\n> "))
	}

	outStr := stripANSI(string(output))
	truncated := len(outStr) > maxOutput
	spillPath := ""
	if truncated {
		outStr = truncate(outStr, maxOutput)
		spillPath = spillOutput(string(output))
	}
	fmt.Fprint(&result, outStr)
	if spillPath != "" {
		fmt.Fprintf(&result, "\n[full output: %s]", spillPath)
	} else if truncated {
		fmt.Fprint(&result, "\n[output truncated; full output unavailable]")
	}

	if err != nil {
		if errors.Is(timeoutErr, context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			fmt.Fprintf(&result, "\n[timeout: command exceeded its declared timeout and was terminated. Declare a longer timeout argument (capped at %s)]", MaxTimeout)
		} else if code := exitCode(err); code >= 0 {
			fmt.Fprintf(&result, "\n[exit code: %d]", code)
		} else {
			// Not an exit status (start failure, killed by signal): keep the
			// reason instead of an opaque -1. Collapse newlines so the
			// reason can't break the single-line [...] marker.
			fmt.Fprintf(&result, "\n[exit code: %s]", strings.ReplaceAll(err.Error(), "\n", " "))
		}
	}
	return result.String()
}

// exitCode extracts the numeric exit status of a failed command, or -1 when
// the failure was not an exit status (start error, killed process).
//
// exitCode 提取失败命令的数字退出码；失败不是退出状态（启动错误、进程被杀）
// 时返回 -1。
func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}

// spillOutput writes the untruncated output to a temp file and returns its
// path. Best-effort: when the write fails the caller keeps the truncated text
// and omits the pointer rather than claiming a file that is not there.
//
// spillOutput 把未截断输出写入临时文件并返回路径。尽力而为：写入失败时调用方
// 保留截断文本并省略指针，而不是宣称一个并不存在的文件。
func spillOutput(output string) string {
	f, err := os.CreateTemp("", "gocel-terminal-*.log")
	if err != nil {
		return ""
	}
	path := f.Name()
	if _, err := f.WriteString(output); err != nil {
		f.Close()
		os.Remove(path)
		return ""
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return ""
	}
	return path
}

// ── terminal ──

type terminalArgs struct {
	Command string `json:"command" description:"Shell command to execute."`
	Dir     string `json:"dir,omitempty" description:"Working directory relative to project root. Default: project root."`
	// Timeout is the per-command timeout in seconds ("90") or as a duration
	// ("90s", "5m"); empty = default.
	Timeout string `json:"timeout,omitempty" description:"Command timeout: seconds (\"90\") or a duration (\"90s\", \"5m\"). Default 30s, capped at 10m. Declare it for commands expected to run long (builds, installs, migrations)."`
}

// progressWriter collects the full output for the model while keeping the
// not-yet-sent delta for the progress sink. Safe for concurrent use: the
// command writes from its own goroutine, the throttler reads from another.
type progressWriter struct {
	mu      sync.Mutex
	total   bytes.Buffer
	pending bytes.Buffer
}

// Write appends the chunk to the collected output and the pending delta.
// Write 把数据块追加到已收集输出与待发送增量中。
func (w *progressWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.total.Write(p)
	w.pending.Write(p)
	return len(p), nil
}

// flush returns the pending delta and resets it.
func (w *progressWriter) flush() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.pending.String()
	w.pending.Reset()
	return s
}

// output returns the complete collected output.
func (w *progressWriter) output() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.total.Bytes()
}

// streamOutput runs the command with a live output stream: stdout/stderr are
// forwarded to the channel in throttled chunks (tool-output frames) while the
// full output is collected for the model-facing result.
//
// streamOutput 以实时输出流运行命令：stdout/stderr 以节流块（工具输出帧）
// 转发到通道，同时收集完整输出用于面向模型的结果。
func streamOutput(ctx context.Context, cmd *exec.Cmd, em *progressPublisher) ([]byte, error) {
	out := &progressWriter{}
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			// The command is bound to a timeout context; cancellation kills
			// the process. WaitDelay (set by the caller) bounds how long Wait
			// may linger on grandchild-held pipes.
			err := <-done
			flushProgress(em, out)
			return out.output(), err
		case err := <-done:
			flushProgress(em, out)
			return out.output(), err
		case <-ticker.C:
			flushProgress(em, out)
		}
	}
}

// flushProgress sends the pending delta to the channel, capped per chunk.
// flushProgress 将待发送增量发到通道，每块有上限。
func flushProgress(em *progressPublisher, out *progressWriter) {
	chunk := out.flush()
	if chunk == "" {
		return
	}
	if len(chunk) > progressChunkCap {
		chunk = truncate(chunk, progressChunkCap)
	}
	em.emit(chunk)
}

// resolveTimeout resolves the per-call timeout: empty = config default,
// non-positive = default, above the cap = clamped to the cap. A bare number
// is seconds (pi's bash takes timeout in seconds), while a duration string
// stays accepted for gocel callers.
//
// resolveTimeout 解析单次调用超时：空 = 配置默认，非正 = 默认，超上限 = 截到
// 上限。裸数字为秒（pi 的 bash 以秒为 timeout），同时仍接受时长字符串以兼容
// gocel 调用方。
func resolveTimeout(declared string, cfg *config) (time.Duration, error) {
	if strings.TrimSpace(declared) == "" {
		return cfg.defaultTimeout, nil
	}
	trimmed := strings.TrimSpace(declared)
	var d time.Duration
	if secs, perr := strconv.ParseFloat(trimmed, 64); perr == nil {
		d = time.Duration(secs * float64(time.Second))
	} else {
		var err error
		d, err = time.ParseDuration(trimmed)
		if err != nil {
			return 0, fmt.Errorf("invalid timeout %q (use seconds like \"90\" or a duration like \"90s\"/\"5m\")", declared)
		}
	}
	if d <= 0 {
		return cfg.defaultTimeout, nil
	}
	if d > cfg.maxTimeout {
		d = cfg.maxTimeout
	}
	return d, nil
}

func terminalWithConfig(ctx context.Context, env contract.RunContext, args terminalArgs, cfg *config) (string, error) {
	if env != nil && env.Workspace() != nil && !env.Workspace().Caps().Exec {
		return "", fmt.Errorf("%w: terminal", contract.ErrCapability)
	}

	wd := "."
	if env != nil && env.Workspace() != nil {
		wd = env.Workspace().ExecDir()
	}
	cmdDir := wd
	if args.Dir != "" {
		cmdDir = filepath.Join(wd, args.Dir)
	}

	timeout, err := resolveTimeout(args.Timeout, cfg)
	if err != nil {
		return "", err
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	spec := resolveShell(cfg)
	cmd := exec.CommandContext(timeoutCtx, spec.name, append(append([]string{}, spec.args...), args.Command)...)
	toolutil.HideWindow(cmd) // no cmd window flash on Windows desktop apps
	cmd.Dir = cmdDir
	// Grandchildren (sh → sleep, sh → pipelines) inherit the output pipes:
	// after cancellation, Wait must not hang until they exit on their own.
	cmd.WaitDelay = waitDelay

	var output []byte
	if env != nil {
		output, err = streamOutput(timeoutCtx, cmd, &progressPublisher{ctx: ctx, env: env})
	} else {
		// Default path: synchronous collection, unchanged behaviour.
		output, err = cmd.CombinedOutput()
	}
	return formatResult(args.Command, output, err, timeoutCtx.Err()), nil
}

// Terminal executes a shell command with the default timeout policy
// (DefaultTimeout / MaxTimeout). Kept as a plain function for direct callers
// and tests; AllCallables exposes the option-based variant.
// Terminal 以默认超时策略（DefaultTimeout / MaxTimeout）执行 shell 命令。
// 保留为普通函数供直接调用方和测试使用；AllCallables 暴露基于选项的变体。
func Terminal(ctx context.Context, env contract.RunContext, args terminalArgs) (string, error) {
	return terminalWithConfig(ctx, env, args, defaultConfig())
}

// AllCallables returns all shell tools (currently the parameterized terminal).
// AllCallables 返回全部 shell 工具（当前为参数化 terminal）。
func AllCallables(opts ...Option) []contract.Callable {
	cfg := defaultConfig()
	for _, o := range opts {
		o(cfg)
	}
	return []contract.Callable{terminalTool(cfg)}
}

// Ext returns the shell capability as a native extension under its bare name.
// The extension is named after its package; the callable it exposes is named
// "terminal".
//
// Ext 将 shell 能力作为原生扩展以裸名返回。扩展以包命名；它暴露的可调用
// 名为 "terminal"。
func Ext(opts ...Option) contract.Extension {
	return contract.NewExtension("shell", AllCallables(opts...), nil)
}

func terminalTool(cfg *config) contract.Callable {
	dialect := shellDialect(resolveShell(cfg))
	return ext.MustFromFunc(
		func(ctx context.Context, env contract.RunContext, args terminalArgs) (string, error) {
			return terminalWithConfig(ctx, env, args, cfg)
		},
		ext.WithName("terminal"),
		ext.WithDescription(fmt.Sprintf("Execute a shell command in the working directory (builds, tests, installs, ops inspection...). Only this tool runs commands: don't invent wrappers. Commands run through %s. Default timeout %s; long commands must declare the timeout argument (capped at %s), as seconds or a duration. Output is truncated to 8K chars (head and tail, ANSI stripped); the full output is saved to a temp file whose path is reported when truncation happens.", dialect, cfg.defaultTimeout, cfg.maxTimeout)),
		// Exec is the honest declaration: the tool runs programs. Without it the
		// kernel falls back to the conservative {write, exec} pair, which makes a
		// pure command tool look like it also mutates files.
		//
		// Exec 是诚实的声明：该工具运行程序。不声明时内核回退到保守的
		// {write, exec}，会让纯命令工具看起来也会改文件。
		ext.WithEffects(protocol.EffectExec),
	)
}
