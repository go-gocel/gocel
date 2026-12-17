package mcp

import (
	"github.com/go-gocel/gocel/internal/tools"
	"github.com/go-gocel/gocel/internal/workspace"
	"io/fs"
	"testing"
)

// stubWorkspace is a Workspace that only knows its root.
//
// stubWorkspace 是只知道根的 Workspace。
type stubWorkspace struct{ root string }

func (w stubWorkspace) Root() string                       { return w.root }
func (w stubWorkspace) Resolve(p string) (string, error)   { return p, nil }
func (w stubWorkspace) ExecDir() string                    { return w.root }
func (w stubWorkspace) Contains(string) bool               { return true }
func (w stubWorkspace) Containment() workspace.Containment { return 0 }
func (w stubWorkspace) ReadFS() fs.FS                      { return nil }

// rootsRunCtx is a RunContext carrying only a workspace.
//
// rootsRunCtx 是只携带 workspace 的 RunContext。
type rootsRunCtx struct {
	tools.Run
	ws workspace.Workspace
}

func (r *rootsRunCtx) Workspace() workspace.Workspace { return r.ws }
func (*rootsRunCtx) Sampler() tools.Sampler           { return nil }

// TestRootsFromContext pins every shape that yields no roots: no run, no
// workspace, a relative root, an empty root. A root the host cannot state as
// an absolute path must not be advertised.
//
// TestRootsFromContext 固定所有不产生 roots 的形态：无运行、无 workspace、相对根、
// 空根。宿主无法以绝对路径陈述的根不得被声明。
func TestRootsFromContext(t *testing.T) {
	cases := []struct {
		name string
		ctx  *rootsRunCtx
	}{
		{"nil ctx", nil},
		{"nil ws", &rootsRunCtx{}},
		{"relative root", &rootsRunCtx{ws: stubWorkspace{"rel/dir"}}},
		{"empty root", &rootsRunCtx{ws: stubWorkspace{""}}},
	}
	for _, c := range cases {
		var ctx tools.Run
		if c.ctx != nil {
			ctx = c.ctx
		}
		if got := rootsFromContext(ctx); len(got) != 0 {
			t.Errorf("%s: %d roots, want none", c.name, len(got))
		}
	}
}

// TestModelNameFallsBack pins that a run with no sampler, or a sampler whose
// model does not name itself, reports "gocel" rather than a blank.
//
// TestModelNameFallsBack 固定：无 sampler 的运行、或模型不自报姓名的 sampler，
// 报告 "gocel" 而非空串。
func TestModelNameFallsBack(t *testing.T) {
	if got := modelName(nil); got != "gocel" {
		t.Errorf("nil ctx: %q", got)
	}
	if got := modelName(&rootsRunCtx{}); got != "gocel" {
		t.Errorf("nil sampler: %q", got)
	}
}
