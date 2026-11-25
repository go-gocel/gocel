package toolutil

import "sync"

// fileLocks serializes the read-modify-write cycle of one path inside the
// process. It is package state on purpose: the two mutating tools (write,
// edit) are separate packages, and a shared queue is the only way to make
// "check version → mutate" atomic across them without a new kernel port.
//
// Reference: pi implements the same guarantee per path with its
// withFileMutationQueue (core/tools/file-mutation-queue.ts) — concurrent
// writes to one file must not interleave their read/write steps. gocel keeps
// the atomic write (a stronger guarantee) and adds the queue pi relies on.
//
// fileLocks 串行化进程内同一路径的读-改-写周期。它是有意的包级状态：两个
// 变更工具（write、edit）分属不同包，共享队列是让"校验版本 → 变更"跨二者
// 原子的唯一办法，无需新增内核端口。
//
// 参考：pi 用 core/tools/file-mutation-queue.ts 的 withFileMutationQueue
// 提供同一保证——同一文件的并发写入不得交错各自的读/写步骤。gocel 保留
// 原子写（更强的保证），并补上 pi 依赖的队列。
var fileLocks = struct {
	sync.Mutex
	locks map[string]*fileLock
}{locks: make(map[string]*fileLock)}

// fileLock is one path's mutex plus the number of holders (and waiters), so
// the map shrinks back to empty instead of growing with every path a long
// session touches.
//
// fileLock 是一个路径的互斥锁加持有者（含等待者）计数，使 map 能缩回空，
// 而不是随着长会话触及的路径无限增长。
type fileLock struct {
	mu   sync.Mutex
	refs int
}

// LockFile takes the per-path mutation lock and returns its release func.
// Callers hold it across the whole observe-then-mutate sequence (stat/version
// check, read, replace, write) so a concurrent writer cannot slip between the
// version check and the write.
//
// LockFile 取得按路径的变更锁并返回释放函数。调用方在整个"观察后变更"序列
// （stat/版本校验、读取、替换、写入）期间持有它，并发写者无法插入版本校验与
// 写入之间。
func LockFile(path string) func() {
	fileLocks.Lock()
	l, ok := fileLocks.locks[path]
	if !ok {
		l = &fileLock{}
		fileLocks.locks[path] = l
	}
	l.refs++
	fileLocks.Unlock()

	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		fileLocks.Lock()
		l.refs--
		if l.refs == 0 {
			delete(fileLocks.locks, path)
		}
		fileLocks.Unlock()
	}
}
