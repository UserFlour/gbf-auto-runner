package tarou

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestTarouLocalServerGuestStorageAndStats(t *testing.T) {
	tmp := t.TempDir()
	srv, err := NewServer(tmp)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	defer srv.Close()

	client := &http.Client{Transport: &http.Transport{Proxy: nil}}

	// 1. Verify sidePanel HTML has shim & guest CSS injected, and background.js exposes __tarouHandleExpress.
	res, err := client.Get(srv.SidePanelURL())
	if err != nil {
		t.Fatalf("GET sidePanel failed: %v", err)
	}
	htmlBytes, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if !strings.Contains(string(htmlBytes), "/__tarou_shim.js") || !strings.Contains(string(htmlBytes), "__tarou-local-guest-style") {
		t.Fatalf("expected sidePanel HTML to contain injected shim & guest CSS")
	}

	bgRes, err := client.Get(srv.BaseURL() + "/background.js")
	if err != nil {
		t.Fatalf("GET background.js failed: %v", err)
	}
	bgBytes, _ := io.ReadAll(bgRes.Body)
	_ = bgRes.Body.Close()
	if !strings.Contains(string(bgBytes), "__tarouHandleExpress") {
		t.Fatalf("expected background.js to expose __tarouHandleExpress")
	}

	// Verify underscore-prefixed Vite chunks are embedded (requires //go:embed all:static).
	for _, assetPath := range []string{
		"/assets/_getPrototype-gDdH9GdO.js",
		"/assets/_baseIteratee-BCftuYmx.js",
		"/assets/_plugin-vue_export-helper-BDNMzG2s.js",
	} {
		aRes, err := client.Get(srv.BaseURL() + assetPath)
		if err != nil {
			t.Fatalf("GET %s failed: %v", assetPath, err)
		}
		_ = aRes.Body.Close()
		if aRes.StatusCode != http.StatusOK {
			t.Fatalf("expected HTTP 200 for %s, got %d", assetPath, aRes.StatusCode)
		}
	}

	// 2. Verify storage auto-syncs local guest token & player UID.
	setBody, _ := json.Marshal(map[string]any{
		"op": "set",
		"items": map[string]string{
			"userInfo": `{"uid":"24527266","name":"饼"}`,
		},
	})
	stRes, err := client.Post(srv.BaseURL()+"/__tarou_local/storage", "application/json", bytes.NewReader(setBody))
	if err != nil {
		t.Fatalf("POST storage failed: %v", err)
	}
	_ = stRes.Body.Close()

	getRes, err := client.Get(srv.BaseURL() + "/__tarou_local/storage")
	if err != nil {
		t.Fatalf("GET storage failed: %v", err)
	}
	var stMap map[string]string
	_ = json.NewDecoder(getRes.Body).Decode(&stMap)
	_ = getRes.Body.Close()

	if stMap["token"] != "local-guest" {
		t.Fatalf("expected token=local-guest, got %q", stMap["token"])
	}
	if !strings.Contains(stMap["accountInfo"], `"24527266"`) {
		t.Fatalf("expected accountInfo to sync player uid 24527266, got %s", stMap["accountInfo"])
	}

	// 3. Verify local drop statistics (PBHL 301061: 3 battles, 2 blue chests, FFJ dropped on 1st blue chest, 1 blue chest since).
	drops := []DropRecord{
		{
			BattleID:  "1001",
			QuestID:   "301061",
			QuestName: "Proto Bahamut",
			Timestamp: 1798600000000,
			Reward:    []Treasure{{Box: "11", Key: "17_20004", Count: 1}},
		},
		{
			BattleID:  "1002",
			QuestID:   "301061",
			QuestName: "Proto Bahamut",
			Timestamp: 1798600100000,
			Reward:    []Treasure{{Box: "2", Key: "10_100", Count: 1}}, // No blue chest
		},
		{
			BattleID:  "1003",
			QuestID:   "301061",
			QuestName: "Proto Bahamut",
			Timestamp: 1798600200000,
			Reward:    []Treasure{{Box: "11", Key: "10_59", Count: 1}}, // Blue chest, no FFJ
		},
	}
	dropPayload, _ := json.Marshal(drops)
	dRes, err := client.Post(srv.BaseURL()+"/__tarou_api/multiDrop", "application/json", bytes.NewReader(dropPayload))
	if err != nil {
		t.Fatalf("POST /multiDrop failed: %v", err)
	}
	_ = dRes.Body.Close()

	qPayload, _ := json.Marshal([]string{"301061"})
	sRes, err := client.Post(srv.BaseURL()+"/__tarou_api/stat", "application/json", bytes.NewReader(qPayload))
	if err != nil {
		t.Fatalf("POST /stat failed: %v", err)
	}
	var statResp struct {
		Data []QuestStat `json:"data"`
	}
	_ = json.NewDecoder(sRes.Body).Decode(&statResp)
	_ = sRes.Body.Close()

	if len(statResp.Data) != 1 {
		t.Fatalf("expected 1 quest stat, got %d", len(statResp.Data))
	}
	qs := statResp.Data[0]
	if qs.Total != 3 || qs.BlueChest != 2 || qs.TargetItemCount != 1 || qs.LastDropTake != 1 || qs.LastDropCount != 1 {
		t.Fatalf("unexpected PBHL stat: %+v", qs)
	}

	// 4. Verify local build upsert & query (including npcFilter).
	buildBody, _ := json.Marshal(StoredBuild{
		QuestID:  "301061",
		RaidID:   "1003",
		UserName: "饼",
		Turn:     4,
		IsSolo:   false,
		Deck: map[string]any{
			"leader": map[string]any{"masterId": "100"},
			"npcs": []any{
				map[string]any{"masterId": "3040001000"},
				map[string]any{"id": 3040002000},
			},
		},
		Detail: map[string]any{"actionQueue": []any{}},
	})
	bRes, err := client.Post(srv.BaseURL()+"/__tarou_api/build/upsert", "application/json", bytes.NewReader(buildBody))
	if err != nil {
		t.Fatalf("POST /build/upsert failed: %v", err)
	}
	_ = bRes.Body.Close()

	lBody, _ := json.Marshal(map[string]any{"questId": "301061", "npcFilter": []int{3040001000}})
	lRes, err := client.Post(srv.BaseURL()+"/__tarou_api/build/list", "application/json", bytes.NewReader(lBody))
	if err != nil {
		t.Fatalf("POST /build/list failed: %v", err)
	}
	var listResp struct {
		Data struct {
			Total int              `json:"total"`
			List  []map[string]any `json:"list"`
		} `json:"data"`
	}
	_ = json.NewDecoder(lRes.Body).Decode(&listResp)
	_ = lRes.Body.Close()
	if listResp.Data.Total != 1 {
		t.Fatalf("expected 1 stored local build matching npcFilter, got %d", listResp.Data.Total)
	}

	missBody, _ := json.Marshal(map[string]any{"questId": "301061", "npcFilter": []int{9999999}})
	missRes, err := client.Post(srv.BaseURL()+"/__tarou_api/build/list", "application/json", bytes.NewReader(missBody))
	if err != nil {
		t.Fatalf("POST /build/list (miss) failed: %v", err)
	}
	var missResp struct {
		Data struct {
			Total int `json:"total"`
		} `json:"data"`
	}
	_ = json.NewDecoder(missRes.Body).Decode(&missResp)
	_ = missRes.Body.Close()
	if missResp.Data.Total != 0 {
		t.Fatalf("expected 0 builds for unmatched npcFilter, got %d", missResp.Data.Total)
	}
}
