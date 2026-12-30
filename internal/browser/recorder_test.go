package browser

import (
	"os"
	"testing"
	"time"
)

func TestDebugRecorderAutoRotation(t *testing.T) {
	tmp := t.TempDir()
	rec := NewDebugRecorder(tmp)
	rec.rotateInterval = 25 * time.Millisecond

	st1, err := rec.Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	rec.RecordClick(ClickEvent{URL: "https://game.granbluefantasy.jp/#mypage", Selector: ".btn-1"})

	time.Sleep(40 * time.Millisecond)

	rec.RecordClick(ClickEvent{URL: "https://game.granbluefantasy.jp/#quest", Selector: ".btn-2"})
	st2 := rec.Stop()

	if st1.SessionDir == st2.SessionDir {
		t.Fatalf("expected session directory to rotate, both were %s", st1.SessionDir)
	}

	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 rotated session directories, got %d", len(entries))
	}
}
