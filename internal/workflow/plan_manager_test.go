package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPlanManagerFoldersAndLegacyCompat(t *testing.T) {
	tmp := t.TempDir()
	planPath := filepath.Join(tmp, "plan.json")

	// Write a legacy array-format plan.json and verify it upgrades cleanly.
	legacy := `[
		{"id":"angel_halo","name":"星本疾走","questUrl":"https://game.granbluefantasy.jp/#quest/supporter/510031/5","enabled":true,"count":3}
	]`
	if err := os.WriteFile(planPath, []byte(legacy), 0o644); err != nil {
		t.Fatalf("write legacy failed: %v", err)
	}

	m, err := NewPlanManager(nil, planPath)
	if err != nil {
		t.Fatalf("NewPlanManager failed: %v", err)
	}

	doc := PlanDocument{
		Folders: []FolderConfig{
			{ID: "f1", Name: "日常多人本", Collapsed: false},
			{ID: "f2", Name: "高难本", Collapsed: true},
		},
		Tasks: []TaskConfig{
			{ID: "t_folder", Name: "大巴", QuestURL: "#quest/supporter/301061/1/0/59", Enabled: true, Count: 3, FolderID: "f1"},
			{ID: "t_root", Name: "星本疾走", QuestURL: "#quest/supporter/510031/5", Enabled: true, Count: 2, FolderID: ""},
			{ID: "t_orphan", Name: "孤儿任务", QuestURL: "#quest/supporter/1/1", Enabled: true, Count: 1, FolderID: "deleted_folder"},
		},
	}
	raw, _ := json.Marshal(doc)
	if _, err := m.SaveTasksJSON(string(raw)); err != nil {
		t.Fatalf("SaveTasksJSON failed: %v", err)
	}

	// Reload and verify orphan task returned to root, and visual queue orders ungrouped tasks first.
	m2, err := NewPlanManager(nil, planPath)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	gotRaw, _ := m2.GetTasksJSON()
	var got PlanDocument
	if err := json.Unmarshal([]byte(gotRaw), &got); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(got.Folders) != 2 || len(got.Tasks) != 3 {
		t.Fatalf("unexpected counts: folders=%d tasks=%d", len(got.Folders), len(got.Tasks))
	}
	if got.Tasks[2].FolderID != "" {
		t.Fatalf("expected deleted folder task to return to root, got %q", got.Tasks[2].FolderID)
	}

	q := buildVisualQueue(got)
	if len(q) != 3 || q[0].Name != "星本疾走" || q[1].Name != "孤儿任务" || q[2].Name != "大巴" {
		t.Fatalf("unexpected visual queue order: %+v", q)
	}
}
