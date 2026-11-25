package toolutil

import (
	"sync"
	"testing"
)

// TestLockFile_SerializesSamePath proves the per-path mutex is exclusive: an
// unlocked second holder would interleave and the counter would lose updates.
//
// TestLockFile_SerializesSamePath 证明按路径互斥排他：若第二个持有者未被
// 阻塞就会交错，计数将丢失更新。
func TestLockFile_SerializesSamePath(t *testing.T) {
	const workers = 32
	var wg sync.WaitGroup
	var counter int
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := LockFile("same.txt")
			defer unlock()
			counter++ // read-modify-write without its own lock
		}()
	}
	wg.Wait()
	if counter != workers {
		t.Fatalf("counter = %d, want %d (lock did not serialize)", counter, workers)
	}
}

// TestLockFile_DifferentPathsDoNotBlock proves the lock is per path: holding
// a.txt must not stop b.txt from proceeding.
//
// TestLockFile_DifferentPathsDoNotBlock 证明锁按路径区分：持有 a.txt 不得
// 阻止 b.txt 继续。
func TestLockFile_DifferentPathsDoNotBlock(t *testing.T) {
	unlockA := LockFile("a.txt")
	defer unlockA()

	acquired := make(chan struct{})
	go func() {
		unlockB := LockFile("b.txt")
		close(acquired)
		unlockB()
	}()
	<-acquired
}

// TestLockFile_ReleasesItsEntry proves the map does not grow with every path
// a session touches: the last release removes the entry.
//
// TestLockFile_ReleasesItsEntry 证明 map 不随会话触及的路径增长：最后一次
// 释放会删除条目。
func TestLockFile_ReleasesItsEntry(t *testing.T) {
	unlock := LockFile("gone.txt")
	unlock()

	fileLocks.Lock()
	defer fileLocks.Unlock()
	if _, ok := fileLocks.locks["gone.txt"]; ok {
		t.Fatal("lock entry must be removed after the last release")
	}
}
