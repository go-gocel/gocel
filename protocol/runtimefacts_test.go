package protocol

import (
	"testing"
	"time"
)
func TestNoticeFrame(t *testing.T) {
	n := &Notice{Kind: "shell", ID: "shell-3", Status: "completed", Label: "go test", At: time.Now()}
	ev := NoticeFrame(n)
	if ev.Kind != FrameMark {
		t.Fatalf("NoticeFrame kind = %v, want FrameMark", ev.Kind)
	}
	if ev.Mark != MarkNotice {
		t.Fatalf("NoticeFrame mark = %v, want MarkNotice", ev.Mark)
	}
	if ev.Notice != n {
		t.Fatal("NoticeFrame must carry the notice payload")
	}
	if ev.Notice.At.IsZero() {
		t.Fatal("Notice.At must be settable for ordering/dedup")
	}
}
