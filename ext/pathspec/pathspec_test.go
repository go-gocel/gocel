package pathspec_test

import (
	"path/filepath"
	"testing"

	"github.com/go-gocel/gocel/builtin/workspace"
	"github.com/go-gocel/gocel/contract"
	"github.com/go-gocel/gocel/ext/pathspec"
	"github.com/go-gocel/gocel/internal/mechanism"
)

// TestResolveIsIdentityWithoutWorkspace keeps bare tool calls (unit tests, no
// run) working: with no RunContext there is nothing to resolve against.
//
// TestResolveIsIdentityWithoutWorkspace 保证裸工具调用（单测、无运行）可用：
// 没有 RunContext 时无从解析。
func TestResolveIsIdentityWithoutWorkspace(t *testing.T) {
	got, err := pathspec.Resolve(nil, "./a.txt")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != "./a.txt" {
		t.Fatalf("Resolve = %q, want the input unchanged", got)
	}
}

// TestResolveJoinsToWorkspaceRoot pins the real path: a relative tool path
// becomes an absolute path under the workspace root.
//
// TestResolveJoinsToWorkspaceRoot 锁定真实路径：相对的工具路径变为工作区根下的
// 绝对路径。
func TestResolveJoinsToWorkspaceRoot(t *testing.T) {
	root := t.TempDir()
	ws, err := workspace.Open(root)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	env := mechanism.Assemble{}.NewRunContext(contract.RunContextSpec{
		SessionID:  "s",
		Invocation: "i",
		RunPath:    "agent",
		Workspace:  ws,
	})

	got, err := pathspec.Resolve(env, "sub/file.txt")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := filepath.Join(root, "sub", "file.txt")
	if got != want {
		t.Fatalf("Resolve = %q, want %q", got, want)
	}
}

// TestResolveStripsAtPrefix: models write "@path" mention syntax; the resolver
// drops the prefix before touching the workspace, like pi's built-in tools.
//
// TestResolveStripsAtPrefix：模型会写 "@path" 提及语法；解析器在触及工作区前
// 去掉前缀，与 pi 内置工具一致。
func TestResolveStripsAtPrefix(t *testing.T) {
	got, err := pathspec.Resolve(nil, "@a.txt")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != "a.txt" {
		t.Fatalf("Resolve = %q, want the @ prefix stripped", got)
	}

	root := t.TempDir()
	ws, err := workspace.Open(root)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	env := mechanism.Assemble{}.NewRunContext(contract.RunContextSpec{
		SessionID:  "s",
		Invocation: "i",
		RunPath:    "agent",
		Workspace:  ws,
	})
	got, err = pathspec.Resolve(env, "@sub/file.txt")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if want := filepath.Join(root, "sub", "file.txt"); got != want {
		t.Fatalf("Resolve = %q, want %q", got, want)
	}
}

// TestResolveLeavesBareAtAlone: "@" by itself is not a path prefix, so it is
// not turned into an empty path that would fail with a misleading message.
//
// TestResolveLeavesBareAtAlone："@" 本身不是路径前缀，不应变成空路径而报出
// 误导性错误。
func TestResolveLeavesBareAtAlone(t *testing.T) {
	got, err := pathspec.Resolve(nil, "@")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != "@" {
		t.Fatalf("Resolve = %q, want %q", got, "@")
	}
}
