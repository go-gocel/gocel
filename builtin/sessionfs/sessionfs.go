package sessionfs

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/go-gocel/gocel/protocol"
)

// Store is a directory of session documents. One mutex serializes every
// read-modify-write, so concurrent connections never corrupt a file.
//
// T is the record a host persists; it carries whatever facts that host needs
// and satisfies protocol.SessionRecord so the store can key and order it.
//
// Store 是会话文档的目录。单个互斥锁串行化每次读-改-写，使并发连接绝不破坏文件。
//
// T 是宿主所持久化的记录；它携带该宿主所需的任何事实，并满足 protocol.SessionRecord，使
// store 能为它定键与排序。
type Store[T protocol.SessionRecord] struct {
	dir string
	mu  sync.Mutex
}

// Open returns a store rooted at dir, creating it if needed. An empty dir is a
// configuration error, never a silent default.
//
// Open 返回以 dir 为根的 store，必要时创建。空 dir 是配置错误，绝不静默取默认。
func Open[T protocol.SessionRecord](dir string) (*Store[T], error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("sessionfs: store directory must not be empty")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("sessionfs: create store dir: %w", err)
	}
	return &Store[T]{dir: dir}, nil
}

// Dir returns the store's root directory.
//
// Dir 返回 store 的根目录。
func (s *Store[T]) Dir() string { return s.dir }

// Load returns the record filed under id, or protocol.ErrSessionNotFound.
//
// Load 返回以 id 归档的记录，或 protocol.ErrSessionNotFound。
func (s *Store[T]) Load(id string) (*T, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	b, err := os.ReadFile(s.path(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, protocol.ErrSessionNotFound
		}
		return nil, fmt.Errorf("sessionfs: read %s: %w", id, err)
	}
	var rec T
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, fmt.Errorf("sessionfs: parse %s: %w", id, err)
	}
	return &rec, nil
}

// Save writes rec atomically, creating the store directory as needed. A record
// with no id is rejected at the entry: without a key it has no file, and a
// silent default would file unrelated conversations together.
//
// Save 原子写入 rec，必要时创建 store 目录。无 id 的记录在入口即被拒：没有键就没有
// 文件，而静默取默认会把互不相关的对话归到一处。
func (s *Store[T]) Save(rec *T) error {
	if rec == nil {
		return errors.New("sessionfs: nil record")
	}
	id := (*rec).SessionID()
	if strings.TrimSpace(id) == "" {
		return errors.New("sessionfs: record has no id")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("sessionfs: encode %s: %w", id, err)
	}
	if err := writeFileAtomic(s.path(id), b); err != nil {
		return fmt.Errorf("sessionfs: %w", err)
	}
	return nil
}

// Delete removes the record filed under id, reporting whether it existed.
//
// Delete 删除以 id 归档的记录，并报告它是否存在。
func (s *Store[T]) Delete(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.Remove(s.path(id)); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("sessionfs: delete %s: %w", id, err)
	}
	return true, nil
}

// List returns every record in the store, newest-updated first. A document that
// cannot be read or parsed is skipped rather than failing the whole listing: one
// damaged file must not hide every other conversation.
//
// List 返回 store 中全部记录，按最近更新降序。无法读取或解析的文档被跳过而非让整个
// 列表失败：一个损坏的文件不得遮蔽其余所有对话。
func (s *Store[T]) List() ([]*T, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("sessionfs: list %s: %w", s.dir, err)
	}
	out := make([]*T, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		var rec T
		if err := json.Unmarshal(b, &rec); err != nil {
			continue
		}
		out = append(out, &rec)
	}
	sort.Slice(out, func(i, j int) bool {
		return (*out[i]).SessionUpdatedAt().After((*out[j]).SessionUpdatedAt())
	})
	return out, nil
}

// path is the on-disk file for one record id.
//
// path 是一条记录 id 在磁盘上的文件。
func (s *Store[T]) path(id string) string {
	return filepath.Join(s.dir, safeSegment(id)+".json")
}

// safeSegment escapes a name for use as a single path segment. PathEscape
// encodes slashes; the explicit dot checks close the ".." traversal case
// (PathEscape leaves dots alone). Empty or dot-only names map to "default".
//
// safeSegment 把名称转义为单个路径段。PathEscape 编码斜杠；显式的点检查堵住 ".."
// 穿越（PathEscape 不处理点）。空或纯点名映射为 "default"。
func safeSegment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "." || s == ".." {
		return "default"
	}
	return url.PathEscape(s)
}

// writeFileAtomic writes data to path atomically: a sibling temp file is
// flushed and then renamed into place, so a crash never leaves a half-written
// file. Missing parent directories are created with 0700.
//
// writeFileAtomic 原子写入 data 到 path：先写同目录临时文件再 rename 就位，崩溃绝不
// 留下半写文件。缺失的父目录以 0700 创建。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".session-*.tmp")
	if err != nil {
		return fmt.Errorf("temp file: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
