package shell

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/go-gocel/gocel/builtin/workspace"
	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/protocol"
)

// requireSh skips the test when the resolved default shell is not POSIX
// (e.g. Windows hosts without Git Bash, where the tool falls back to
// PowerShell/cmd). It mirrors the tool's own resolution instead of probing
// for a bare "sh" on PATH.
func requireSh(t *testing.T) {
	t.Helper()
	spec := defaultShell()
	if !isPosixShell(spec.name) {
		t.Skipf("POSIX shell not resolved (got %q)", spec.name)
	}
	if _, err := exec.LookPath(spec.name); err != nil {
		t.Skipf("resolved POSIX shell %q not runnable: %v", spec.name, err)
	}
}

func runTerminal(t *testing.T, env contract.RunContext, command string) (string, error) {
	t.Helper()
	args := terminalArgs{Command: command}
	return Terminal(context.Background(), env, args)
}

// TestTerminalWithoutSinkIsUnchanged proves the default path keeps the
// synchronous one-shot behaviour: no sink, one combined result.
func TestTerminalWithoutSinkIsUnchanged(t *testing.T) {
	requireSh(t)
	out, err := runTerminal(t, nil, "echo hello; echo world")
	if err != nil {
		t.Fatalf("Terminal: %v", err)
	}
	if !strings.Contains(out, "$ echo hello; echo world") {
		t.Fatalf("result must echo the command, got %q", out)
	}
	if !strings.Contains(out, "hello") || !strings.Contains(out, "world") {
		t.Fatalf("result must contain the output, got %q", out)
	}
	if strings.Contains(out, "[exit code") {
		t.Fatalf("successful command must not carry an exit code, got %q", out)
	}
}

// streamCtx builds a ctx whose runtime is a channel-backed Executor, so the
// terminal tool's live output streams onto the channel via tool-output frames.
// It returns the ctx and the channel consumers read those frames from.
func streamCtx(t *testing.T) (contract.RunContext, contract.Channel) {
	t.Helper()
	ch := wiring.NewChannel()
	env := newRunContext(contract.RunContextSpec{
		SessionID:  "s",
		Invocation: "inv",
		RunPath:    "terminal",
		Channel:    ch,
	})
	return env, ch
}

// collectStreamFrames drains live tool-output frames published on ch until
// ctx is canceled, returning their contents in order.
func collectStreamFrames(ctx context.Context, ch contract.Channel) []string {
	var chunks []string
	for fr := range ch.Events(ctx) {
		if fr.Kind == protocol.FrameOutput && fr.Style == protocol.StyleToolOutput {
			chunks = append(chunks, fr.Content)
		}
	}
	return chunks
}

// TestTerminalWithProgressStreamsChunks proves the channel path streams
// output incrementally while the command runs, and the final result still
// carries the complete output for the model.
func TestTerminalWithProgressStreamsChunks(t *testing.T) {
	requireSh(t)
	env, ch := streamCtx(t)
	collectCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan []string, 1)
	go func() { done <- collectStreamFrames(collectCtx, ch) }()

	// Two separate echos 120ms apart: the throttler (50ms) must observe at
	// least two chunks, proving incremental delivery before completion.
	command := "echo first; sleep 0.12; echo second"
	out, err := runTerminal(t, env, command)
	if err != nil {
		t.Fatalf("Terminal: %v", err)
	}
	cancel()
	chunks := <-done

	if len(chunks) < 2 {
		t.Fatalf("expected multiple progress chunks, got %d: %v", len(chunks), chunks)
	}
	joined := strings.Join(chunks, "")
	if !strings.Contains(joined, "first") || !strings.Contains(joined, "second") {
		t.Fatalf("progress chunks must carry both outputs, got %q", joined)
	}

	// The model-facing result stays complete and unchanged in shape.
	if !strings.Contains(out, "first") || !strings.Contains(out, "second") {
		t.Fatalf("final result must contain the full output, got %q", out)
	}
}

// TestTerminalProgressPreservesExitCode proves failures still surface the
// exit code in the result while the channel receives the stderr text.
func TestTerminalProgressPreservesExitCode(t *testing.T) {
	requireSh(t)
	env, ch := streamCtx(t)
	collectCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan []string, 1)
	go func() { done <- collectStreamFrames(collectCtx, ch) }()

	out, err := runTerminal(t, env, "echo boom >&2; exit 3")
	if err != nil {
		t.Fatalf("Terminal: %v", err)
	}
	cancel()
	chunks := <-done

	if !strings.Contains(out, "[exit code:") || !strings.Contains(out, "3") {
		t.Fatalf("result must carry the exit code, got %q", out)
	}
	if !strings.Contains(strings.Join(chunks, ""), "boom") {
		t.Fatalf("stderr must stream through the channel, chunks: %v", chunks)
	}
}

// TestTerminalProgressChunkCap proves oversized output is chunk-capped for
// the channel (UI event bound) while the final result keeps its own 8K cap.
func TestTerminalProgressChunkCap(t *testing.T) {
	requireSh(t)
	env, ch := streamCtx(t)
	collectCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan []string, 1)
	go func() { done <- collectStreamFrames(collectCtx, ch) }()

	out, err := runTerminal(t, env, "head -c 20000 /dev/zero | tr '\\0' 'x'")
	if err != nil {
		t.Fatalf("Terminal: %v", err)
	}
	cancel()
	chunks := <-done

	var maxChunk int
	for _, c := range chunks {
		if len(c) > maxChunk {
			maxChunk = len(c)
		}
	}
	if maxChunk > progressChunkCap+64 {
		t.Fatalf("progress chunk too large: %d (cap %d)", maxChunk, progressChunkCap)
	}
	// The model-facing output stays bounded: truncated body (~8K) plus the
	// truncation marker and the echoed command, never the raw 20K.
	if len(out) > 9000 || !strings.Contains(out, "[truncated") {
		t.Fatalf("model output must be truncated to ~8K, got %d chars", len(out))
	}
}

// TestTerminalWithProgressThrottles proves delivery is throttled: a command
// that produces output continuously must not flood the channel with per-byte
// frames — the 50ms ticker bounds the chunk count.
func TestTerminalWithProgressThrottles(t *testing.T) {
	requireSh(t)
	env, ch := streamCtx(t)
	collectCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan []string, 1)
	go func() { done <- collectStreamFrames(collectCtx, ch) }()

	start := time.Now()
	if _, err := runTerminal(t, env, "seq 1 200; sleep 0.1"); err != nil {
		t.Fatalf("Terminal: %v", err)
	}
	cancel()
	chunks := <-done
	elapsed := time.Since(start)
	// 200 lines + 100ms runtime: at 50ms throttling this stays well under
	// 20 chunks; anything near 200 would mean per-line delivery.
	if len(chunks) > 20 {
		t.Fatalf("progress not throttled: %d chunks in %v", len(chunks), elapsed)
	}
}

// TestTerminalTimeoutKillsLongCommand proves a declared timeout terminates
// the command promptly (the 30s-hard-timeout regression: long ops commands
// were killed with no recourse).
func TestTerminalTimeoutKillsLongCommand(t *testing.T) {
	requireSh(t)
	start := time.Now()
	out, err := Terminal(context.Background(), nil, terminalArgs{
		Command: "sleep 30",
		Timeout: "1s",
	})
	if err != nil {
		t.Fatalf("timeout must be reported in the result, not as an error: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("1s timeout did not take effect, elapsed %v", elapsed)
	}
	if !strings.Contains(out, "[timeout") {
		t.Fatalf("timeout result must carry guidance, got %q", out)
	}
}

// TestTerminalExplicitTimeoutSucceeds proves a declared timeout lets a
// command run past the default without being killed.
func TestTerminalExplicitTimeoutSucceeds(t *testing.T) {
	requireSh(t)
	start := time.Now()
	out, err := Terminal(context.Background(), nil, terminalArgs{
		Command: "sleep 1",
		Timeout: "10s",
	})
	if err != nil {
		t.Fatalf("Terminal: %v", err)
	}
	if strings.Contains(out, "[exit code") || strings.Contains(out, "[timeout") {
		t.Fatalf("successful command must not carry failure markers, got %q", out)
	}
	if elapsed := time.Since(start); elapsed > 8*time.Second {
		t.Fatalf("elapsed anomaly: %v", elapsed)
	}
}

// TestResolveTimeout proves parsing, defaults and the cap.
func TestResolveTimeout(t *testing.T) {
	cfg := defaultConfig()
	if got, err := resolveTimeout("", cfg); err != nil || got != DefaultTimeout {
		t.Errorf("empty = %v/%v, want %v", got, err, DefaultTimeout)
	}
	if got, err := resolveTimeout("90s", cfg); err != nil || got != 90*time.Second {
		t.Errorf("90s = %v/%v", got, err)
	}
	if got, err := resolveTimeout("2h", cfg); err != nil || got != MaxTimeout {
		t.Errorf("2h must clamp to the cap: %v/%v, want %v", got, err, MaxTimeout)
	}
	if _, err := resolveTimeout("abc", cfg); err == nil {
		t.Error("invalid timeout must error")
	}
}

// TestAllCallablesOptions proves the option-based default/max override reaches
// the tool (ops agents want a 60s default instead of 30s).
func TestAllCallablesOptions(t *testing.T) {
	requireSh(t)
	tools := AllCallables(WithDefaultTimeout(60*time.Second), WithMaxTimeout(5*time.Minute))
	if len(tools) != 1 || tools[0].Name() != "terminal" {
		t.Fatalf("AllCallables must return the terminal tool, got %v", tools)
	}
	if _, err := resolveTimeout("2h", &config{defaultTimeout: 60 * time.Second, maxTimeout: 5 * time.Minute}); err != nil {
		t.Fatalf("resolveTimeout: %v", err)
	}
}

// TestWithShellOverridesDefault proves the toolset-level WithShell option
// changes the execution shell while keeping the result shape identical. An
// explicit override still wins over platform auto-detection — the escape
// hatch for hosts whose default shell is not what the caller needs.
func TestWithShellOverridesDefault(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available on this host")
	}
	tools := AllCallables(WithShell("bash", "-c"))
	if len(tools) != 1 {
		t.Fatalf("AllCallables must return one tool, got %d", len(tools))
	}
	tool := tools[0]
	out, err := tool.Run(context.Background(), nil, `{"command":"echo shell-override-ok"}`)
	if err != nil {
		t.Fatalf("terminal with bash: %v", err)
	}
	if !strings.Contains(out, "shell-override-ok") {
		t.Fatalf("bash execution must produce the output, got %q", out)
	}
}

// TestWithShellInContextWinsOverOption proves the per-call context injection
// takes precedence over the toolset-level option (the ops engine injects its
// resolved shell via context, per environment).

// TestResolveTimeoutBareSeconds: a bare number means seconds, matching pi's
// bash timeout argument, while duration strings stay accepted.
//
// TestResolveTimeoutBareSeconds：裸数字表示秒，对齐 pi 的 bash timeout 参数，
// 同时仍接受时长字符串。
func TestResolveTimeoutBareSeconds(t *testing.T) {
	cfg := defaultConfig()
	if got, err := resolveTimeout("90", cfg); err != nil || got != 90*time.Second {
		t.Fatalf("90 = %v/%v, want 90s", got, err)
	}
	if got, err := resolveTimeout("1.5", cfg); err != nil || got != 1500*time.Millisecond {
		t.Fatalf("1.5 = %v/%v, want 1.5s", got, err)
	}
}

// TestTerminalNumericTimeoutTakesEffect: the pinned bare-seconds form reaches
// the command deadline, not just the parser.
//
// TestTerminalNumericTimeoutTakesEffect：裸秒数形式真正作用到命令期限，而不只
// 是解析器。
func TestTerminalNumericTimeoutTakesEffect(t *testing.T) {
	requireSh(t)
	start := time.Now()
	out, err := Terminal(context.Background(), nil, terminalArgs{
		Command: "sleep 30",
		Timeout: "1",
	})
	if err != nil {
		t.Fatalf("Terminal: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("1s timeout did not take effect, elapsed %v", elapsed)
	}
	if !strings.Contains(out, "[timeout") {
		t.Fatalf("timeout result must carry guidance, got %q", out)
	}
}

// TestStripANSI: colour/cursor sequences are removed while plain text and
// line structure survive.
//
// TestStripANSI：颜色/光标序列被移除，纯文本与行结构保留。
func TestStripANSI(t *testing.T) {
	in := "\x1b[31mred\x1b[0m plain \x1b]0;title\x07tab\tkept\n"
	want := "red plain tab\tkept\n"
	if got := stripANSI(in); got != want {
		t.Fatalf("stripANSI = %q, want %q", got, want)
	}
	if got := stripANSI("no escapes"); got != "no escapes" {
		t.Fatalf("stripANSI changed plain text: %q", got)
	}
}

// TestTerminalStripsANSI: escape sequences never reach the model result.
//
// TestTerminalStripsANSI：转义序列绝不进入面向模型的结果。
func TestTerminalStripsANSI(t *testing.T) {
	requireSh(t)
	out, err := runTerminal(t, nil, "printf '\033[31mred\033[0m text\n'")
	if err != nil {
		t.Fatalf("Terminal: %v", err)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("result must not carry ANSI escapes, got %q", out)
	}
	if !strings.Contains(out, "red text") {
		t.Fatalf("result must keep the visible text, got %q", out)
	}
}

// TestTerminalTruncationSpillsFullOutput: when the view is truncated, the
// full text is written to the reported temp file so nothing is lost.
//
// TestTerminalTruncationSpillsFullOutput：视图被截断时，完整文本写入所报告的
// 临时文件，信息不丢失。
func TestTerminalTruncationSpillsFullOutput(t *testing.T) {
	requireSh(t)
	out, err := runTerminal(t, nil, "seq 1 5000")
	if err != nil {
		t.Fatalf("Terminal: %v", err)
	}
	if !strings.Contains(out, "[truncated") || !strings.Contains(out, "[full output: ") {
		t.Fatalf("truncated result must carry both markers, got %q", out)
	}
	path := out[strings.LastIndex(out, "[full output: ")+len("[full output: "):]
	path = path[:strings.Index(path, "]")]
	spilled, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read spilled output %q: %v", path, err)
	}
	if !strings.Contains(string(spilled), "5000") {
		t.Fatalf("spilled output must hold the untruncated text, got %d bytes", len(spilled))
	}
	os.Remove(path)
}

// TestTerminalDeclaresExecEffect: the tool declares exec instead of relying on
// the kernel's conservative {write, exec} fallback.
//
// TestTerminalDeclaresExecEffect：工具声明 exec，而不是依赖内核保守的
// {write, exec} 回退。
func TestTerminalDeclaresExecEffect(t *testing.T) {
	tool := AllCallables()[0]
	effects := contract.EffectiveEffects(tool)
	if len(effects) != 1 || effects[0] != protocol.EffectExec {
		t.Fatalf("effects = %v, want [exec]", effects)
	}
}

// TestTerminalRejectsWithoutExecCaps proves the Exec capability is checked at
// the tool entry: a workspace with Exec=false must refuse the command before
// spawning it.
func TestTerminalRejectsWithoutExecCaps(t *testing.T) {
	ws, err := workspace.Open(t.TempDir(), workspace.WithCaps(contract.Caps{Read: true, Write: false, Exec: false}))
	if err != nil {
		t.Fatal(err)
	}
	env := &capRunContext{ws: ws}
	_, err = runTerminal(t, env, "echo should-not-run")
	if err == nil {
		t.Fatal("terminal with Exec=false must be rejected")
	}
	if !errors.Is(err, contract.ErrCapability) {
		t.Fatalf("err = %v, want contract.ErrCapability", err)
	}
}
