package shell

import (
	"os/exec"
	"testing"
)

// fakeShellEnv builds a shellEnv backed by in-memory maps, so the platform
// chains resolve without touching the real machine. resolve maps a command
// name to the path lookPath returns when it is available.
//
// fakeShellEnv 用内存映射构建 shellEnv，使平台候选链无需触碰真实机器即可
// 解析。resolve 把命令名映射到可用时 lookPath 返回的路径。
func fakeShellEnv(goos string, vars map[string]string, resolve map[string]string) shellEnv {
	return shellEnv{
		goos:   goos,
		getenv: func(k string) string { return vars[k] },
		lookPath: func(name string) (string, error) {
			if p, ok := resolve[name]; ok {
				return p, nil
			}
			return "", exec.ErrNotFound
		},
	}
}

func candidateNames(candidates []shellCandidate) []string {
	names := make([]string, len(candidates))
	for i, c := range candidates {
		names[i] = c.name
	}
	return names
}

// TestFirstAvailablePicksFirstResolvable proves the chain stops at the
// highest-priority candidate the host can actually run.
func TestFirstAvailablePicksFirstResolvable(t *testing.T) {
	env := fakeShellEnv("linux", nil, map[string]string{"bash": "bash", "/bin/zsh": "/bin/zsh"})
	got := firstAvailable(env, []shellCandidate{
		{name: "/bin/zsh", args: []string{"-c"}},
		{name: "bash", args: []string{"-c"}},
	})
	if got.name != "/bin/zsh" {
		t.Fatalf("first resolvable candidate must win, got %q", got.name)
	}
}

// TestFirstAvailableFallsBackToSh proves the conservative POSIX baseline is
// returned when nothing in the chain resolves.
func TestFirstAvailableFallsBackToSh(t *testing.T) {
	env := fakeShellEnv("linux", nil, nil)
	got := firstAvailable(env, []shellCandidate{{name: "bash", args: []string{"-c"}}})
	if got.name != "sh" || len(got.args) != 1 || got.args[0] != "-c" {
		t.Fatalf("fallback must be sh -c, got %+v", got)
	}
}

// TestUnixCandidatesPreferPosixShellEnv proves a valid $SHELL wins over the
// sh/bash baseline.
func TestUnixCandidatesPreferPosixShellEnv(t *testing.T) {
	env := fakeShellEnv("linux", map[string]string{"SHELL": "/bin/zsh"},
		map[string]string{"/bin/zsh": "/bin/zsh", "sh": "sh"})
	got := detectDefaultShell(env)
	if got.name != "/bin/zsh" || got.args[0] != "-c" {
		t.Fatalf("$SHELL must win, got %+v", got)
	}
}

// TestUnixCandidatesIgnoreNonPosixShellEnv proves a non-shell $SHELL such as
// nologin is rejected in favor of the POSIX baseline.
func TestUnixCandidatesIgnoreNonPosixShellEnv(t *testing.T) {
	env := fakeShellEnv("linux",
		map[string]string{"SHELL": "/usr/sbin/nologin"},
		map[string]string{"/usr/sbin/nologin": "/usr/sbin/nologin", "sh": "sh"})
	got := detectDefaultShell(env)
	if got.name != "sh" {
		t.Fatalf("non-POSIX $SHELL must be ignored, got %q", got.name)
	}
}

// TestUnixCandidatesFallBackToSh proves the order is $SHELL, sh, bash.
func TestUnixCandidatesFallBackToSh(t *testing.T) {
	env := fakeShellEnv("linux", nil, map[string]string{"sh": "sh", "bash": "bash"})
	got := detectDefaultShell(env)
	if got.name != "sh" {
		t.Fatalf("expected sh baseline, got %q", got.name)
	}
	if names := candidateNames(unixShellCandidates(env)); len(names) != 2 || names[1] != "bash" {
		t.Fatalf("expected sh then bash, got %v", names)
	}
}

// TestWindowsCandidatesPreferGitBashInstallLocation proves Git Bash in a
// standard install root beats the native shells.
func TestWindowsCandidatesPreferGitBashInstallLocation(t *testing.T) {
	bash := `C:\Program Files\Git\bin\bash.exe`
	env := fakeShellEnv("windows",
		map[string]string{"ProgramFiles": `C:\Program Files`},
		map[string]string{bash: bash, "powershell": "powershell", "cmd": "cmd"})
	got := detectDefaultShell(env)
	if got.name != bash {
		t.Fatalf("Git Bash must win, got %q", got.name)
	}
	if len(got.args) != 1 || got.args[0] != "-c" {
		t.Fatalf("Git Bash must use -c, got %v", got.args)
	}
}

// TestWindowsCandidatesDeriveGitBashFromGitOnPath proves a custom Git
// install discovered through git.exe still yields its sibling bash.exe.
func TestWindowsCandidatesDeriveGitBashFromGitOnPath(t *testing.T) {
	bash := `C:\Tools\Git\bin\bash.exe`
	env := fakeShellEnv("windows", nil, map[string]string{
		"git":  `C:\Tools\Git\cmd\git.exe`,
		bash:   bash,
		"cmd":  "cmd",
		"pwsh": "pwsh",
	})
	got := detectDefaultShell(env)
	if got.name != bash {
		t.Fatalf("derived Git Bash must win, got %q", got.name)
	}
}

// TestWindowsCandidatesFallBackToPowerShell proves that with no Git Bash the
// native PowerShell is chosen before cmd.
func TestWindowsCandidatesFallBackToPowerShell(t *testing.T) {
	env := fakeShellEnv("windows", nil, map[string]string{"powershell": "powershell", "cmd": "cmd"})
	got := detectDefaultShell(env)
	if got.name != "powershell" {
		t.Fatalf("PowerShell must win the native fallback, got %q", got.name)
	}
	if last := got.args[len(got.args)-1]; last != "-Command" {
		t.Fatalf("PowerShell must use -Command, got %v", got.args)
	}
}

// TestWindowsCandidatesFallBackToCmd proves cmd.exe is the last resort and
// honors COMSPEC.
func TestWindowsCandidatesFallBackToCmd(t *testing.T) {
	comspec := `C:\Windows\System32\cmd.exe`
	env := fakeShellEnv("windows",
		map[string]string{"COMSPEC": comspec},
		map[string]string{comspec: comspec})
	got := detectDefaultShell(env)
	if got.name != comspec {
		t.Fatalf("cmd.exe must be the last resort, got %q", got.name)
	}
	if len(got.args) != 1 || got.args[0] != "/C" {
		t.Fatalf("cmd.exe must use /C, got %v", got.args)
	}
}

// TestWindowsCandidatesOrder proves Git Bash is ranked above every native
// shell even when all are available.
func TestWindowsCandidatesOrder(t *testing.T) {
	bash := `C:\Program Files\Git\bin\bash.exe`
	env := fakeShellEnv("windows",
		map[string]string{"ProgramFiles": `C:\Program Files`},
		map[string]string{bash: bash, "pwsh": "pwsh", "powershell": "powershell", "cmd": "cmd"})
	names := candidateNames(windowsShellCandidates(env))
	if len(names) == 0 || names[0] != bash {
		t.Fatalf("Git Bash must rank first, got %v", names)
	}
	pwshIdx, powershellIdx, cmdIdx := -1, -1, -1
	for i, n := range names {
		switch n {
		case "pwsh":
			pwshIdx = i
		case "powershell":
			powershellIdx = i
		case "cmd":
			cmdIdx = i
		}
	}
	if !(pwshIdx < powershellIdx && powershellIdx < cmdIdx) {
		t.Fatalf("native order must be pwsh < powershell < cmd, got %v", names)
	}
}

// TestShellBaseName proves the basename helper understands both slash styles
// and strips the .exe suffix.
func TestShellBaseName(t *testing.T) {
	cases := map[string]string{
		"/bin/zsh":                          "zsh",
		`C:\Program Files\Git\bin\bash.exe`: "bash",
		"pwsh":                              "pwsh",
		`C:\Windows\System32\cmd.exe`:       "cmd",
		"":                                  "",
	}
	for in, want := range cases {
		if got := shellBaseName(in); got != want {
			t.Errorf("shellBaseName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestIsPosixShell proves only POSIX-compatible shells pass the $SHELL guard.
func TestIsPosixShell(t *testing.T) {
	posix := []string{"sh", "bash", "/bin/zsh", "dash", "ksh", `C:\Program Files\Git\bin\bash.exe`}
	for _, name := range posix {
		if !isPosixShell(name) {
			t.Errorf("isPosixShell(%q) = false, want true", name)
		}
	}
	nonPosix := []string{"", "/usr/sbin/nologin", "fish", "cmd", "pwsh", "powershell"}
	for _, name := range nonPosix {
		if isPosixShell(name) {
			t.Errorf("isPosixShell(%q) = true, want false", name)
		}
	}
}

// TestDefaultShellArgs proves a named shell without explicit args gets the
// right command prefix for its dialect.
func TestDefaultShellArgs(t *testing.T) {
	if got := defaultShellArgs("bash"); len(got) != 1 || got[0] != "-c" {
		t.Errorf("bash args = %v, want -c", got)
	}
	if got := defaultShellArgs("cmd.exe"); len(got) != 1 || got[0] != "/C" {
		t.Errorf("cmd args = %v, want /C", got)
	}
	if got := defaultShellArgs("powershell"); len(got) == 0 || got[len(got)-1] != "-Command" {
		t.Errorf("powershell args = %v, want -Command tail", got)
	}
}

// TestShellDialect proves the model-facing dialect name is accurate.
func TestShellDialect(t *testing.T) {
	cases := []struct {
		spec shellSpec
		want string
	}{
		{shellSpec{name: "/bin/bash"}, "POSIX shell (bash)"},
		{shellSpec{name: `C:\Windows\System32\cmd.exe`}, "cmd.exe"},
		{shellSpec{name: "pwsh"}, "PowerShell"},
		{shellSpec{name: "powershell"}, "PowerShell"},
	}
	for _, c := range cases {
		if got := shellDialect(c.spec); got != c.want {
			t.Errorf("shellDialect(%q) = %q, want %q", c.spec.name, got, c.want)
		}
	}
}

// TestResolveShellPrecedence proves the toolset option beats the platform
// default; per-call shell injection was removed with the socket.
func TestResolveShellPrecedence(t *testing.T) {
	cfg := &config{shellName: "zsh", shellArgs: []string{"-c"}}
	if got := resolveShell(cfg); got.name != "zsh" {
		t.Fatalf("toolset option must win over default, got %q", got.name)
	}
	if got := resolveShell(defaultConfig()); got.name != defaultShell().name {
		t.Fatalf("default must be the platform-detected shell, got %q", got.name)
	}
}

// TestResolveShellInfersArgs proves a named shell with no declared args gets
// its dialect prefix, not a POSIX -c.
func TestResolveShellInfersArgs(t *testing.T) {
	cfg := defaultConfig()
	WithShell("cmd.exe")(cfg)
	if got := resolveShell(cfg); got.name != "cmd.exe" || len(got.args) != 1 || got.args[0] != "/C" {
		t.Fatalf("cmd.exe must infer /C, got %+v", got)
	}

	cfg = defaultConfig()
	WithShell("powershell")(cfg)
	if got := resolveShell(cfg); len(got.args) == 0 || got.args[len(got.args)-1] != "-Command" {
		t.Fatalf("powershell must infer -Command, got %v", got.args)
	}
}

// TestDefaultShellOnHost proves the real host resolves a runnable shell, so
// the tool never falls through to an unrunnable prefix here.
func TestDefaultShellOnHost(t *testing.T) {
	spec := defaultShell()
	if spec.name == "" {
		t.Fatal("default shell name must not be empty")
	}
	if len(spec.args) == 0 {
		t.Fatalf("default shell %q must carry args", spec.name)
	}
	if _, err := exec.LookPath(spec.name); err != nil {
		t.Fatalf("default shell %q is not runnable: %v", spec.name, err)
	}
}
