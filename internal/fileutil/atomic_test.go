package fileutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomicAndBackup(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "state.json")

	if err := WriteFileAtomic(target, []byte(`{"v":1}`), 0o644); err != nil {
		t.Fatalf("first WriteFileAtomic failed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != `{"v":1}` {
		t.Fatalf("unexpected content: %q (err=%v)", string(got), err)
	}

	if err := WriteFileAtomicWithBackup(target, []byte(`{"v":2}`), 0o644, ".bak"); err != nil {
		t.Fatalf("WriteFileAtomicWithBackup failed: %v", err)
	}
	got2, err := os.ReadFile(target)
	if err != nil || string(got2) != `{"v":2}` {
		t.Fatalf("unexpected updated content: %q (err=%v)", string(got2), err)
	}
	bak, err := os.ReadFile(target + ".bak")
	if err != nil || string(bak) != `{"v":1}` {
		t.Fatalf("unexpected backup content: %q (err=%v)", string(bak), err)
	}

	// Ensure no leftover .tmp-* files remain.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected exactly 2 files (state.json + state.json.bak), got %d", len(entries))
	}
}
