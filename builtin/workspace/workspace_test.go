package workspace

import (
	"github.com/go-gocel/gocel/contract"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenStrictDefaults(t *testing.T) {
	ws, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !ws.Caps().Read || ws.Caps().Write || ws.Caps().Exec {
		t.Fatalf("default caps = %+v, want read-only", ws.Caps())
	}
	if ws.Containment() != contract.ContainRoot {
		t.Fatalf("default containment = %v, want contract.ContainRoot", ws.Containment())
	}
}

func TestResolveEnforcesRoot(t *testing.T) {
	root := t.TempDir()
	ws, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Resolve("../escape"); err == nil {
		t.Fatal("expected escape to be rejected")
	}
	p, err := ws.Resolve("sub/file.txt")
	if err != nil {
		t.Fatalf("resolve in-root: %v", err)
	}
	if !filepath.IsAbs(p) || !ws.Contains(p) {
		t.Fatalf("resolved path %q not within root", p)
	}
}

func TestSymlinkEscapeRejected(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	ws, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Resolve("link/evil"); err == nil {
		t.Fatal("expected symlink escape to be rejected")
	}
}

func TestContainNoneAllowsOutside(t *testing.T) {
	root := t.TempDir()
	ws, err := Open(root, WithContainment(contract.ContainNone))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Resolve("../outside"); err != nil {
		t.Fatalf("contract.ContainNone should allow outside paths: %v", err)
	}
}

func TestWriteFileRespectsCaps(t *testing.T) {
	root := t.TempDir()
	ro, _ := Open(root)
	if err := ro.WriteFile("a.txt", []byte("x"), 0o644); err == nil {
		t.Fatal("read-only workspace must reject writes")
	}
	rw, _ := Open(root, WithCaps(contract.Caps{Read: true, Write: true}))
	if err := rw.WriteFile("a.txt", []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestReadFSReads(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, _ := Open(root, WithCaps(contract.Caps{Read: true}))
	b, err := fs.ReadFile(ws.ReadFS(), "f.txt")
	if err != nil {
		t.Fatalf("ReadFS: %v", err)
	}
	if string(b) != "hello" {
		t.Fatalf("got %q", b)
	}
}

func TestReadFSDeniedWithoutRead(t *testing.T) {
	root := t.TempDir()
	ws, _ := Open(root)
	_, err := fs.ReadFile(ws.ReadFS(), "f.txt")
	if err == nil {
		t.Fatal("expected read to be denied when Read cap is false")
	}
}
