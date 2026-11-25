package shell

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

// shellSpec is the resolved command prefix for shell execution: an
// executable plus the arguments that introduce a command string
// (e.g. "bash", ["-c"] or "cmd.exe", ["/C"]).
//
// shellSpec 是 shell 执行的已解析命令前缀：可执行文件加上引入命令字符串
// 的参数（如 "bash", ["-c"] 或 "cmd.exe", ["/C"]）。
type shellSpec struct {
	name string
	args []string
}

// shellCandidate is one entry in a platform's shell preference chain.
//
// shellCandidate 是平台 shell 偏好链中的一项。
type shellCandidate struct {
	name string
	args []string
}

// shellEnv isolates the host queries the resolver performs, so the platform
// chains can be unit-tested without touching the real machine.
//
// shellEnv 隔离解析器执行的宿主查询，使平台候选链无需触碰真实机器即可
// 单元测试。
type shellEnv struct {
	goos     string
	getenv   func(string) string
	lookPath func(string) (string, error)
}

// osShellEnv binds the resolver to the real process environment.
//
// osShellEnv 把解析器绑定到真实进程环境。
func osShellEnv() shellEnv {
	return shellEnv{goos: runtime.GOOS, getenv: os.Getenv, lookPath: exec.LookPath}
}

var (
	defaultShellOnce  sync.Once
	defaultShellValue shellSpec
)

// defaultShell returns the process's resolved default shell. Detection runs
// once per process: installing a shell later does not change the running
// tool (explicit overrides remain available).
//
// defaultShell 返回进程解析出的默认 shell。每个进程只探测一次：运行中再
// 安装 shell 不会改变已运行的工具栏（仍可显式覆盖）。
func defaultShell() shellSpec {
	defaultShellOnce.Do(func() {
		defaultShellValue = detectDefaultShell(osShellEnv())
	})
	return defaultShellValue
}

// detectDefaultShell picks the first available shell from the platform
// chain. Apart from the injected shellEnv it is pure, so tests drive it with
// a fake host.
//
// detectDefaultShell 从平台候选链中选出第一个可用 shell。除注入的
// shellEnv 外它是纯函数，测试可用伪造宿主驱动。
func detectDefaultShell(env shellEnv) shellSpec {
	return firstAvailable(env, platformShellCandidates(env))
}

// firstAvailable returns the first candidate the host resolves to an
// executable, falling back to the POSIX baseline when none is present.
//
// firstAvailable 返回宿主可解析为可执行文件的第一项候选；都不存在时回退
// POSIX 基线。
func firstAvailable(env shellEnv, candidates []shellCandidate) shellSpec {
	for _, c := range candidates {
		if c.name == "" {
			continue
		}
		if _, err := env.lookPath(c.name); err == nil {
			return shellSpec(c)
		}
	}
	return shellSpec{name: "sh", args: []string{"-c"}}
}

// platformShellCandidates lists the preferred shells for the environment's
// platform, highest priority first.
//
// platformShellCandidates 按优先级列出环境平台偏好的 shell。
func platformShellCandidates(env shellEnv) []shellCandidate {
	if env.goos == "windows" {
		return windowsShellCandidates(env)
	}
	return unixShellCandidates(env)
}

// unixShellCandidates prefers the user's login shell ($SHELL) when it is a
// POSIX shell, then the POSIX baseline sh, then bash. Non-POSIX values such
// as /usr/sbin/nologin are ignored: every command would otherwise fail.
//
// unixShellCandidates 优先用户登录 shell（$SHELL，且为 POSIX shell 时），
// 其次 POSIX 基线 sh，最后 bash。/usr/sbin/nologin 之类的非 POSIX 值会被
// 忽略，否则每条命令都会失败。
func unixShellCandidates(env shellEnv) []shellCandidate {
	var candidates []shellCandidate
	if sh := strings.TrimSpace(env.getenv("SHELL")); isPosixShell(sh) {
		candidates = append(candidates, shellCandidate{name: sh, args: []string{"-c"}})
	}
	return append(candidates,
		shellCandidate{name: "sh", args: []string{"-c"}},
		shellCandidate{name: "bash", args: []string{"-c"}},
	)
}

// windowsShellCandidates prefers Git Bash (the POSIX dialect agents expect),
// then the native PowerShell, then cmd.exe. Git Bash is located through the
// standard install roots first, then derived from git.exe on PATH.
//
// windowsShellCandidates 优先 Git Bash（agent 期望的 POSIX 方言），其次是
// 原生 PowerShell，最后 cmd.exe。Git Bash 先查标准安装根目录，再由 PATH
// 上的 git.exe 推导。
func windowsShellCandidates(env shellEnv) []shellCandidate {
	var candidates []shellCandidate
	add := func(name string, args ...string) {
		if name == "" {
			return
		}
		for _, c := range candidates {
			if strings.EqualFold(c.name, name) {
				return
			}
		}
		candidates = append(candidates, shellCandidate{name: name, args: args})
	}

	// Git Bash at the standard Git for Windows install roots.
	for _, root := range []string{
		env.getenv("ProgramFiles"),
		env.getenv("ProgramW6432"),
		env.getenv("ProgramFiles(x86)"),
	} {
		if root != "" {
			add(windowsPath(root, "Git", "bin", "bash.exe"), "-c")
		}
	}
	if local := env.getenv("LOCALAPPDATA"); local != "" {
		add(windowsPath(local, "Programs", "Git", "bin", "bash.exe"), "-c")
	}

	// Git for Windows on PATH: <Git>\cmd\git.exe → <Git>\bin\bash.exe.
	if git, err := env.lookPath("git"); err == nil {
		if root := parentPath(parentPath(git)); root != "" {
			add(windowsPath(root, "bin", "bash.exe"), "-c")
			add(windowsPath(root, "usr", "bin", "bash.exe"), "-c")
		}
	}

	// Native fallbacks: modern pwsh, then Windows PowerShell, then cmd.exe.
	add("pwsh", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command")
	add("powershell", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command")
	if comspec := env.getenv("COMSPEC"); comspec != "" {
		add(comspec, "/C")
	}
	add("cmd", "/C")
	return candidates
}

// windowsPath joins path parts with the Windows separator. Windows accepts
// both separators, so this stays valid when a root carries forward slashes.
//
// windowsPath 用 Windows 分隔符拼接路径。Windows 接受两种分隔符，因此即使
// 根路径含正斜杠也依然有效。
func windowsPath(parts ...string) string {
	return strings.Join(parts, `\`)
}

// parentPath returns the parent of a path, treating both slash styles as
// separators. It also works on a foreign platform's path, which keeps the
// Windows chain testable from Unix.
//
// parentPath 返回路径的父目录，把两种斜杠都视为分隔符。它也能处理异平台
// 路径，从而使 Windows 候选链可在 Unix 上测试。
func parentPath(path string) string {
	path = strings.TrimRight(path, `/\`)
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		return path[:i]
	}
	return ""
}

// shellBaseName returns the lowercased executable name without its .exe
// suffix, handling both slash styles so a Windows path is understood on any
// host.
//
// shellBaseName 返回小写、去掉 .exe 后缀的可执行文件名，兼容两种斜杠，
// 使 Windows 路径在任意宿主上都能被识别。
func shellBaseName(name string) string {
	name = strings.TrimRight(name, `/\`)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return strings.TrimSuffix(strings.ToLower(name), ".exe")
}

// isPosixShell reports whether name (a path or bare command) names a
// POSIX-compatible shell. It keeps $SHELL from selecting a non-shell such as
// /usr/sbin/nologin, which would break every command.
//
// isPosixShell 判断 name（路径或裸命令）是否为 POSIX 兼容 shell。它防止
// $SHELL 选中 /usr/sbin/nologin 之类的非 shell，否则所有命令都会失败。
func isPosixShell(name string) bool {
	switch shellBaseName(name) {
	case "sh", "bash", "zsh", "dash", "ksh", "ksh93", "mksh", "ash", "yash":
		return true
	}
	return false
}

// defaultShellArgs returns the command-prefix arguments for a named shell
// when the caller provides none, so a Windows shell is never handed POSIX
// "-c".
//
// defaultShellArgs 在调用方未提供参数时，返回指定 shell 的命令前缀参数，
// 避免把 POSIX 的 "-c" 交给 Windows shell。
func defaultShellArgs(name string) []string {
	switch shellBaseName(name) {
	case "cmd":
		return []string{"/C"}
	case "pwsh", "powershell":
		return []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command"}
	default:
		return []string{"-c"}
	}
}

// shellDialect names the command dialect of a resolved shell, so the model
// knows whether it may write POSIX syntax.
//
// shellDialect 命名已解析 shell 的命令方言，让模型知道能否写 POSIX 语法。
func shellDialect(spec shellSpec) string {
	base := shellBaseName(spec.name)
	switch {
	case isPosixShell(spec.name):
		return "POSIX shell (" + base + ")"
	case base == "pwsh" || base == "powershell":
		return "PowerShell"
	case base == "cmd":
		return "cmd.exe"
	default:
		return base
	}
}

// resolveShell returns the effective shell for a call: the toolset option,
// then the platform-detected default. Per-call shell injection was removed
// with the socket; a call uses the toolset's configured shell.
//
// resolveShell 返回一次调用的有效 shell：工具集选项，其次是平台探测出的默认值。
// 随插座移除的还有逐调用 shell 注入；一次调用使用工具集配置的 shell。
func resolveShell(cfg *config) shellSpec {
	if cfg != nil && cfg.shellName != "" {
		return normalizedShell(shellSpec{name: cfg.shellName, args: cfg.shellArgs})
	}
	return defaultShell()
}

// normalizedShell fills in the argument prefix when the caller declared a
// shell name but no arguments.
//
// normalizedShell 在调用方声明了 shell 名但未给出参数时补全参数前缀。
func normalizedShell(spec shellSpec) shellSpec {
	if len(spec.args) == 0 {
		spec.args = defaultShellArgs(spec.name)
	}
	return spec
}
