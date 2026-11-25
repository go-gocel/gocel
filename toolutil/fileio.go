package toolutil

import (
	"os"
	"path/filepath"
)

// FilePerm returns the permission bits to apply when writing path: the
// existing file's permission when it exists, otherwise fallback. Replacing
// a file must not silently change its mode — an executable script rewritten
// as a plain file is a bug.
//
// FilePerm 返回写入 path 时应使用的权限位：文件已存在时沿用其权限，
// 否则用 fallback。替换文件不得悄悄改变其模式——把可执行脚本改写成
// 普通文件就是 bug。
func FilePerm(path string, fallback os.FileMode) os.FileMode {
	if info, err := os.Stat(path); err == nil {
		return info.Mode().Perm()
	}
	return fallback
}

// WriteFileAtomic writes data to path atomically: it writes to a temporary
// file in the same directory, then renames it over the destination. A write
// that fails partway (full disk, killed process) leaves the original file
// intact instead of truncated or half-written; the final rename is atomic
// on POSIX filesystems.
//
// WriteFileAtomic 原子地把 data 写入 path：先写同目录临时文件，再 rename
// 覆盖目标。写到一半失败（磁盘满、进程被杀）时原文件保持完整，而非被
// 截断或写坏；最后的 rename 在 POSIX 文件系统上是原子的。
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	// Best-effort cleanup on every failure path; cleared once committed.
	defer func() {
		if tmpName != "" {
			os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	tmpName = "" // committed: nothing left to clean up
	return nil
}
