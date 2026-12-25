package skill

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/go-gocel/gocel/admission"
	"github.com/go-gocel/gocel/channel"
	"github.com/go-gocel/gocel/event"
	"github.com/go-gocel/gocel/extension"
	"github.com/go-gocel/gocel/internal/obs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-gocel/gocel/internal/extension/abi"
	"github.com/go-gocel/gocel/workspace"
)

func writeSkill(t *testing.T, root, dirName, name, desc, body string) {
	t.Helper()
	dir := filepath.Join(root, dirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + name + "\ndescription: " + desc + "\n---\n" + body
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func spec(t *testing.T, dirs ...string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"dirs": dirs})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCompilerExpandsSkills(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "pdf", "pdf-report", "Generate PDF reports", "Step 1.")
	writeSkill(t, root, "git", "git-workflow", "Commit workflow", "Sign commits.")
	// broken skill: no front matter — must be skipped, not poison the list
	if err := os.MkdirAll(filepath.Join(root, "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "broken", "SKILL.md"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	art, err := Compiler(context.Background(), nil, spec(t, root))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	if len(art.Callables) != 2 {
		t.Fatalf("Tools len = %d, want 2 (broken skipped)", len(art.Callables))
	}
	if art.Callables[0].Ext.Name != "git-workflow" || art.Callables[1].Ext.Name != "pdf-report" {
		t.Fatalf("tools not sorted by name: %+v", art.Callables)
	}
	if art.Callables[1].Ext.Description != "Generate PDF reports" {
		t.Fatalf("description = %q", art.Callables[1].Ext.Description)
	}
	if art.Callables[0].Ext.Source != extension.HostSkill {
		t.Fatalf("source = %q, want skill", art.Callables[0].Ext.Source)
	}
	if len(art.Callables[0].Ext.Effects) != 1 || art.Callables[0].Ext.Effects[0] != admission.EffectRead {
		t.Fatalf("effects = %v, want [read]", art.Callables[0].Ext.Effects)
	}
}

func TestInvokeReturnsInstructions(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "pdf", "pdf-report", "Generate PDF reports", "Step 1: collect data.")
	if err := os.WriteFile(filepath.Join(root, "pdf", "template.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	art, err := Compiler(context.Background(), nil, spec(t, root))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	out, err := art.Callables[0].Inv.Invoke(context.Background(), nil, "{}")
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if !strings.Contains(out, "Step 1: collect data.") {
		t.Fatalf("Invoke must return the skill body, got %q", out)
	}
	if !strings.Contains(out, "template.txt") {
		t.Fatalf("Invoke must list supporting files, got %q", out)
	}
}

// TestInvokeReadsLazily proves a manifest edited after compile is seen on the
// next call.
func TestInvokeReadsLazily(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "pdf", "pdf-report", "Generate PDF reports", "old body")
	art, err := Compiler(context.Background(), nil, spec(t, root))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	writeSkill(t, root, "pdf", "pdf-report", "Generate PDF reports", "new body")
	out, err := art.Callables[0].Inv.Invoke(context.Background(), nil, "{}")
	if err != nil {
		t.Fatalf("Invoke err = %v", err)
	}
	if !strings.Contains(out, "new body") {
		t.Fatalf("Invoke must read lazily, got %q", out)
	}
}

func TestCompilerRejectsNoDirs(t *testing.T) {
	if _, err := Compiler(context.Background(), nil, []byte(`{}`)); err == nil {
		t.Fatal("missing dirs must fail closed")
	}
}

func TestCompilerRejectsNoSkills(t *testing.T) {
	if _, err := Compiler(context.Background(), nil, spec(t, t.TempDir())); err == nil {
		t.Fatal("a root with no skills must fail closed")
	}
}

func TestCompilerSkipsDuplicateNames(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "a", "dup", "first", "body a")
	writeSkill(t, root, "b", "dup", "second", "body b")
	art, err := Compiler(context.Background(), nil, spec(t, root))
	if err != nil {
		t.Fatalf("Compiler err = %v", err)
	}
	if len(art.Callables) != 1 {
		t.Fatalf("Tools len = %d, want 1 (same skill name deduplicated)", len(art.Callables))
	}
}

var _ abi.ExtInvoker = (*invoker)(nil)

// runCtxWithWorkspace returns a RunContext whose workspace.Workspace is rooted at root.
// The compiler needs it to resolve relative skill roots, because a relative path
// is meaningless without the workspace it is relative to.
//
// runCtxWithWorkspace 返回 workspace.Workspace 以 root 为根的 RunContext。编译器需要它来
// 解析相对技能根目录：没有所相对的 workspace，相对路径没有意义。
func runCtxWithWorkspace(t *testing.T, root string) extension.Run {
	t.Helper()
	ws, err := workspace.Open(root,

		workspace.WithContainment(workspace.ContainRoot),
	)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	return newRunContext(nil, ws, nil)
}

// TestCompilerResolvesRootsAgainstWorkspace pins that a relative skill root is
// resolved against the run's workspace, not the process working directory. The
// process cwd is where the binary was launched, which has nothing to do with the
// workspace a run was given; resolving against it made a workspace's own skills
// unreachable unless the caller happened to launch from the right directory.
//
// TestCompilerResolvesRootsAgainstWorkspace 锁定相对技能根目录按运行的 workspace
// 解析，而非进程工作目录。进程 cwd 是二进制启动处，与运行被给定的 workspace 毫无
// 关系；按它解析会使 workspace 自己的技能无法访问，除非调用方恰好从对的目录启动。
func TestCompilerResolvesRootsAgainstWorkspace(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "pdf", "pdf-report", "Generate PDF reports", "Step 1.")

	// A relative root: "skills" resolves to <workspace>/skills.
	//
	// 相对根目录："skills" 解析到 <workspace>/skills。
	sub := filepath.Join(root, "skills")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, root, filepath.Join("skills", "pdf"), "pdf-report", "Generate PDF reports", "Step 1.")

	art, err := Compiler(context.Background(), runCtxWithWorkspace(t, root), spec(t, "skills"))
	if err != nil {
		t.Fatalf("Compiler(relative root) err = %v", err)
	}
	if len(art.Callables) != 1 || art.Callables[0].Ext.Name != "pdf-report" {
		t.Fatalf("callables = %+v, want the workspace's pdf-report", art.Callables)
	}
}

// TestCompilerRejectsRelativeRootWithoutWorkspace pins fail-closed behaviour: a
// relative root with no workspace to resolve it against cannot be honoured by
// guessing the process directory, so it is an error rather than a silent scan of
// wherever the process happens to be.
//
// TestCompilerRejectsRelativeRootWithoutWorkspace 锁定 fail-closed 行为：没有可
// 解析依据的 workspace 时，相对根目录不能靠猜进程目录来满足，故作为错误返回，而非
// 静默扫描进程恰好所在的目录。
func TestCompilerRejectsRelativeRootWithoutWorkspace(t *testing.T) {
	_, err := Compiler(context.Background(), nil, spec(t, "skills"))
	if err == nil {
		t.Fatal("Compiler(relative root, nil runCtx) succeeded, want an error")
	}
	// The reason matters: "no skills found" would mean the root was scanned and
	// came up empty, which is a different bug from refusing to guess a base.
	//
	// 理由很重要：「no skills found」意味着根目录被扫描过且为空，这与拒绝猜测基准
	// 目录是两个不同的缺陷。
	if !strings.Contains(err.Error(), "workspace") {
		t.Fatalf("err = %v, want it to name the missing workspace", err)
	}
}

// fakeRun is a extension.Run bound to a workspace only.
// fakeRun 是只绑定工作区的 extension.Run。
type fakeRun struct{ ws workspace.Workspace }

func (r fakeRun) Invocation() string                      { return "inv" }
func (r fakeRun) RunPath() string                         { return "agent" }
func (r fakeRun) Workspace() workspace.Workspace          { return r.ws }
func (r fakeRun) Emit(context.Context, *event.Frame) bool { return false }
func (r fakeRun) Channel() channel.Channel                { return nil }
func (r fakeRun) Sampler() extension.Sampler              { return nil }

func newRunContext(ch channel.Channel, ws workspace.Workspace, smp extension.Sampler) extension.Run {
	return fakeRun{ws: ws}
}

func TestSkillInvokeLogsThroughContext(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "pdf", "pdf-report", "Generate PDF reports", "Step 1.")
	art, err := Compiler(context.Background(), nil, spec(t, root))
	if err != nil {
		t.Fatalf("Compiler: %v", err)
	}
	var buf bytes.Buffer
	ctx := obs.ContextWithLogger(context.Background(), slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if _, err := art.Callables[0].Inv.Invoke(ctx, nil, "{}"); err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if !strings.Contains(buf.String(), "skill invoke finished") {
		t.Fatalf("skill diagnostics missing: %q", buf.String())
	}
}
