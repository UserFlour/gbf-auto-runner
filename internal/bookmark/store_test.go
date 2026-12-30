package bookmark

import (
	"path/filepath"
	"testing"
)

func TestStoreLifecycleAndCompat(t *testing.T) {
	tmp := t.TempDir()
	storePath := filepath.Join(tmp, "bookmarks.json")

	s, err := NewStore(storePath)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	snap := s.Snapshot()
	if len(snap.Data) != len(DefaultItems()) {
		t.Fatalf("expected %d default items, got %d", len(DefaultItems()), len(snap.Data))
	}
	if snap.Config.Position != "left" || snap.Config.Size != 2 {
		t.Fatalf("unexpected default config: %+v", snap.Config)
	}

	// Import a custom JSON matching Tampermonkey GBF-Bookmark-Config.json format.
	raw := `{
		"data": [
			{"name": "测试子项", "url": "#quest/supporter/1/1", "index": 5, "parent": 12, "background": "#ff0000"},
			{"name": "首页", "url": "#mypage", "index": 1, "background": "#297fc8"}
		],
		"config": {
			"position": "right",
			"hideDelay": -1,
			"animation": false,
			"margin": 8,
			"size": 3,
			"align": "center",
			"mixed": "no"
		}
	}`
	if err := s.SaveJSON(raw); err != nil {
		t.Fatalf("SaveJSON failed: %v", err)
	}

	// Reload from disk to verify persistence & sorting.
	s2, err := NewStore(storePath)
	if err != nil {
		t.Fatalf("reload NewStore failed: %v", err)
	}
	snap2 := s2.Snapshot()
	if len(snap2.Data) != 2 {
		t.Fatalf("expected 2 items after reload, got %d", len(snap2.Data))
	}
	if snap2.Data[0].Name != "首页" || snap2.Data[1].Name != "测试子项" {
		t.Fatalf("unexpected sort order: %+v", snap2.Data)
	}
	if snap2.Config.Position != "right" || snap2.Config.HideDelay != -1 || snap2.Config.Size != 3 {
		t.Fatalf("unexpected reloaded config: %+v", snap2.Config)
	}
}
