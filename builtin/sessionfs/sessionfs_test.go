package sessionfs_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gocel/gocel/builtin/sessionfs"
	"github.com/go-gocel/gocel/protocol"
)

func TestOpenRejectsEmptyDir(t *testing.T) {
	if _, err := sessionfs.Open[protocol.SessionContent]("  "); err == nil {
		t.Fatal("want error for an empty directory, got nil")
	}
}

// TestSaveLoadRoundTrip proves the conversation survives the round trip whole:
// transcript, checkpoint and timestamps.
//
// TestSaveLoadRoundTrip 证明对话完整往返：轨迹、检查点与时间戳。
func TestSaveLoadRoundTrip(t *testing.T) {
	store := open[protocol.SessionContent](t)

	rec := protocol.NewSessionContent()
	rec.Messages = []*protocol.Message{
		protocol.NewUserMessage("hello"),
		protocol.NewAssistantMessage("hi"),
	}
	rec.Compaction = &protocol.Compaction{Summary: "earlier rounds", FirstKept: 1}
	if err := store.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := store.Load(rec.ID)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.Messages) != 2 || got.Messages[0].Content != "hello" {
		t.Fatalf("messages lost: %+v", got.Messages)
	}
	if got.Compaction == nil || got.Compaction.FirstKept != 1 {
		t.Errorf("checkpoint lost: %+v", got.Compaction)
	}
	if !got.CreatedAt.Equal(rec.CreatedAt) || !got.UpdatedAt.Equal(rec.UpdatedAt) {
		t.Errorf("timestamps changed: %v/%v -> %v/%v", rec.CreatedAt, rec.UpdatedAt, got.CreatedAt, got.UpdatedAt)
	}
}

// TestListIsNewestFirst verifies the listing order a picker relies on.
//
// TestListIsNewestFirst 验证选择器所依赖的列表顺序。
func TestListIsNewestFirst(t *testing.T) {
	store := open[protocol.SessionContent](t)

	older := protocol.NewSessionContent()
	older.UpdatedAt = time.Now().Add(-time.Hour)
	newer := protocol.NewSessionContent()
	newer.UpdatedAt = time.Now()

	for _, rec := range []*protocol.SessionContent{older, newer} {
		if err := store.Save(rec); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}

	got, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("List returned %d records, want 2", len(got))
	}
	if got[0].ID != newer.ID || got[1].ID != older.ID {
		t.Errorf("order: want newest first, got %q then %q", got[0].ID, got[1].ID)
	}
}

func TestLoadMissingReportsNotFound(t *testing.T) {
	store := open[protocol.SessionContent](t)
	if _, err := store.Load("nope"); !errors.Is(err, protocol.ErrSessionNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestDeleteReportsExistence(t *testing.T) {
	store := open[protocol.SessionContent](t)
	rec := protocol.NewSessionContent()
	if err := store.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}

	deleted, err := store.Delete(rec.ID)
	if err != nil || !deleted {
		t.Fatalf("Delete: deleted=%v err=%v", deleted, err)
	}
	if _, err := store.Load(rec.ID); !errors.Is(err, protocol.ErrSessionNotFound) {
		t.Errorf("Load after delete: want ErrNotFound, got %v", err)
	}
	deleted, err = store.Delete(rec.ID)
	if err != nil || deleted {
		t.Errorf("second Delete: deleted=%v err=%v", deleted, err)
	}
}

// TestHostileIDStaysInsideTheStore proves an id cannot address a path outside
// the store directory: the document is written inside it, found again by the
// same id, and nothing else appears.
//
// TestHostileIDStaysInsideTheStore 证明 id 无法指向 store 目录之外的路径：文档写在
// 目录之内、用同一 id 仍能找到，且没有别的东西出现。
func TestHostileIDStaysInsideTheStore(t *testing.T) {
	dir := t.TempDir()
	store, err := sessionfs.Open[protocol.SessionContent](dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	for _, bad := range []string{"..", "../evil", "a/b", `a\b`} {
		rec := protocol.NewSessionContent()
		rec.ID = bad
		if err := store.Save(rec); err != nil {
			t.Fatalf("Save(%q): %v", bad, err)
		}
		if _, err := store.Load(bad); err != nil {
			t.Fatalf("Load(%q): %v", bad, err)
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			t.Fatalf("a hostile id created a directory: %s", e.Name())
		}
		if filepath.Ext(e.Name()) != ".json" {
			t.Errorf("unexpected file in the store: %s", e.Name())
		}
	}
	if parent := filepath.Dir(dir); parent != "" {
		if _, err := os.Stat(filepath.Join(parent, "evil.json")); err == nil {
			t.Fatal("a hostile id escaped the store directory")
		}
	}
}

// TestListSkipsUnparseableFile proves one damaged document does not hide the
// rest of the store.
//
// TestListSkipsUnparseableFile 证明一个损坏文档不会遮蔽 store 其余部分。
func TestListSkipsUnparseableFile(t *testing.T) {
	dir := t.TempDir()
	store, err := sessionfs.Open[protocol.SessionContent](dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	rec := protocol.NewSessionContent()
	if err := store.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write broken file: %v", err)
	}

	got, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 1 || got[0].ID != rec.ID {
		t.Fatalf("List: want the single good record, got %d records", len(got))
	}
}

func TestSaveRejectsRecordWithoutID(t *testing.T) {
	store := open[protocol.SessionContent](t)
	rec := protocol.NewSessionContent()
	rec.ID = " "
	if err := store.Save(rec); err == nil {
		t.Fatal("want error for a record with no id, got nil")
	}
}

// note is a host record: it embeds the canonical conversation and adds one fact
// of its own. It compiles because Content's accessors are promoted, which is the
// whole point of the port being narrow.
//
// note 是宿主记录：嵌入规范对话并加一个自有事实。它能编译，是因为 Content 的访问器被
// 提升——这正是端口之所以窄的全部意义。
type note struct {
	protocol.SessionContent
	Owner string `json:"owner"`
}

// TestAHostRecordRoundTrips proves a record type this package has never seen
// persists and reads back with its own field intact.
//
// TestAHostRecordRoundTrips 证明本包从未见过的记录类型能持久化并原样读回自带字段。
func TestAHostRecordRoundTrips(t *testing.T) {
	store := open[note](t)

	rec := note{SessionContent: *protocol.NewSessionContent(), Owner: "alice"}
	rec.Messages = []*protocol.Message{protocol.NewUserMessage("hi")}
	if err := store.Save(&rec); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := store.Load(rec.ID)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Owner != "alice" {
		t.Errorf("owner: want alice, got %q", got.Owner)
	}
	if len(got.Messages) != 1 {
		t.Errorf("messages: want 1, got %d", len(got.Messages))
	}
}

// open builds a store over a fresh directory.
//
// open 在一个全新目录上构建 store。
func open[T protocol.SessionRecord](t *testing.T) *sessionfs.Store[T] {
	t.Helper()
	store, err := sessionfs.Open[T](t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return store
}
