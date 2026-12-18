package toolexec

import (
	"errors"
	"testing"
)

// TestStopRunErrorStringsUseThePackageName: the sentinel and the no-reason
// fallback must agree. A tool that reads the message should not see the name
// of a package that no longer exists.
//
// 哨兵错误与无理由回退文案必须一致。读取消息的调用方不应看到一个已不存在的包名。
func TestStopRunErrorStringsUseThePackageName(t *testing.T) {
	if got := ErrStopRun.Error(); got != "toolexec: run stopped" {
		t.Errorf("ErrStopRun = %q", got)
	}
	if got := StopRun("").Error(); got != ErrStopRun.Error() {
		t.Errorf("StopRun(%q).Error() = %q, want %q", "", got, ErrStopRun.Error())
	}
	if got := StopRun("because").Error(); got != "runtime: run stopped: because" {
		t.Errorf("StopRun(because).Error() = %q", got)
	}
}

// TestStopRunMatchesSentinel: errors.Is is how the kernel recognises a stop;
// the string must not be the only carrier.
//
// errors.Is 是内核识别 stop 的方式；不能只有字符串承载它。
func TestStopRunMatchesSentinel(t *testing.T) {
	if !errors.Is(StopRun("x"), ErrStopRun) {
		t.Fatal("errors.Is(StopRun, ErrStopRun) = false")
	}
	if errors.Is(errors.New("x"), ErrStopRun) {
		t.Fatal("an unrelated error must not match")
	}
}
