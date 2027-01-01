package tarou

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gbf-auto-runner/internal/fileutil"
)

//go:embed all:static
var embeddedStatic embed.FS

type sseEvent struct {
	ID   uint64
	Kind string // "ajax" | "ws"
	Data string
}

// Server hosts the embedded Tarou 4.1.0 UI and background parser on 127.0.0.1,
// persisting all local guest statistics (storage.json, drops.json, builds.json) on disk.
type Server struct {
	dataDir     string
	storagePath string
	dropsPath   string
	buildsPath  string

	mu      sync.RWMutex
	storage map[string]string
	drops   []DropRecord
	builds  []StoredBuild

	evMu        sync.Mutex
	nextEventID uint64
	eventRing   []sseEvent
	subscribers map[chan sseEvent]struct{}

	ln      net.Listener
	httpSrv *http.Server
	baseURL string
	static  fs.FS
}

// NewServer initializes and starts the local Tarou HTTP server on an available 127.0.0.1 port.
func NewServer(dataDir string) (*Server, error) {
	if dataDir == "" {
		dataDir = filepath.Join("data", "tarou")
	}
	absDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve tarou data dir: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create tarou data dir: %w", err)
	}

	subFS, err := fs.Sub(embeddedStatic, "static")
	if err != nil {
		return nil, fmt.Errorf("open embedded tarou assets: %w", err)
	}

	s := &Server{
		dataDir:     absDir,
		storagePath: filepath.Join(absDir, "storage.json"),
		dropsPath:   filepath.Join(absDir, "drops.json"),
		buildsPath:  filepath.Join(absDir, "builds.json"),
		storage:     make(map[string]string),
		drops:       []DropRecord{},
		builds:      []StoredBuild{},
		subscribers: make(map[chan sseEvent]struct{}),
		static:      subFS,
	}
	s.loadDiskState()
	s.ensureLocalGuestSessionLocked()
	_ = s.persistStorageLocked()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen tarou local server: %w", err)
	}
	s.ln = ln
	s.baseURL = fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)

	mux := http.NewServeMux()
	mux.HandleFunc("/__tarou_shim.js", s.handleShimJS)
	mux.HandleFunc("/__tarou_bg.html", s.handleBgHTML)
	mux.HandleFunc("/background.js", s.handleBackgroundJS)
	mux.HandleFunc("/__tarou_local/storage", s.handleLocalStorage)
	mux.HandleFunc("/__tarou_local/ingest", s.handleLocalIngest)
	mux.HandleFunc("/__tarou_local/events", s.handleSSEEvents)
	mux.HandleFunc("/__tarou_api/", s.handleLocalAPI)
	mux.HandleFunc("/", s.handleStatic)

	s.httpSrv = &http.Server{
		Handler: s.withCORS(mux),
	}
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()

	return s, nil
}

// BaseURL returns the localhost base URL (e.g. "http://127.0.0.1:54321").
func (s *Server) BaseURL() string {
	if s == nil {
		return ""
	}
	return s.baseURL
}

// SidePanelURL returns the URL of Tarou's main 360px side panel UI.
func (s *Server) SidePanelURL() string {
	if s == nil {
		return ""
	}
	return s.baseURL + "/src/views/sidePanel/main.html?1"
}

// BackgroundURL returns the URL of the hidden background parser iframe.
func (s *Server) BackgroundURL() string {
	if s == nil {
		return ""
	}
	return s.baseURL + "/__tarou_bg.html"
}

// Close shuts down the local Tarou HTTP server cleanly.
func (s *Server) Close() error {
	if s == nil || s.httpSrv == nil {
		return nil
	}
	return s.httpSrv.Close()
}

// PushAjax broadcasts a captured GBF Ajax event ({ url, requestData, responseData }) to Tarou's parser.
func (s *Server) PushAjax(payloadJSON string) {
	if s == nil || strings.TrimSpace(payloadJSON) == "" {
		return
	}
	s.publishEvent("ajax", payloadJSON)
}

// PushWebSocketFrame broadcasts a GBF raid Socket.IO frame ("42[...]") to Tarou's live battle tracker.
func (s *Server) PushWebSocketFrame(payloadData string) {
	if s == nil || !strings.HasPrefix(payloadData, "42") {
		return
	}
	s.publishEvent("ws", payloadData)
}

func (s *Server) publishEvent(kind, data string) {
	s.evMu.Lock()
	s.nextEventID++
	ev := sseEvent{
		ID:   s.nextEventID,
		Kind: kind,
		Data: data,
	}
	s.eventRing = append(s.eventRing, ev)
	if len(s.eventRing) > 160 {
		s.eventRing = append([]sseEvent(nil), s.eventRing[len(s.eventRing)-160:]...)
	}
	for ch := range s.subscribers {
		select {
		case ch <- ev:
		default:
		}
	}
	s.evMu.Unlock()
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) loadDiskState() {
	if raw, err := os.ReadFile(s.storagePath); err == nil {
		var m map[string]string
		if json.Unmarshal(raw, &m) == nil && m != nil {
			s.storage = m
		}
	}
	if raw, err := os.ReadFile(s.dropsPath); err == nil {
		var list []DropRecord
		if json.Unmarshal(raw, &list) == nil && list != nil {
			s.drops = list
		}
	}
	if raw, err := os.ReadFile(s.buildsPath); err == nil {
		var list []StoredBuild
		if json.Unmarshal(raw, &list) == nil && list != nil {
			s.builds = list
		}
	}
}

func (s *Server) currentPlayerUIDLocked() string {
	raw := s.storage["userInfo"]
	if raw == "" {
		return ""
	}
	var u struct {
		UID string `json:"uid"`
	}
	if json.Unmarshal([]byte(raw), &u) == nil {
		return strings.TrimSpace(u.UID)
	}
	return ""
}

// ensureLocalGuestSessionLocked keeps a purely local guest session active in storage
// with uid synced to the active GBF player UID so local drop/build/heatmap stats work seamlessly.
func (s *Server) ensureLocalGuestSessionLocked() map[string]string {
	synced := make(map[string]string)
	if s.storage["token"] != "local-guest" {
		s.storage["token"] = "local-guest"
		synced["token"] = "local-guest"
	}
	if s.storage["accountToken"] != "local-guest" {
		s.storage["accountToken"] = "local-guest"
		synced["accountToken"] = "local-guest"
	}
	if s.storage["obTabId"] == "" || s.storage["obTabId"] == "0" {
		s.storage["obTabId"] = "1"
		synced["obTabId"] = "1"
	}

	uid := s.currentPlayerUIDLocked()
	accObj := map[string]any{
		"account":      "游客模式（本地统计）",
		"accountToken": "local-guest",
		"uid":          uid,
		"expireTime":   int64(4102444800),
	}
	if b, err := json.Marshal(accObj); err == nil {
		accStr := string(b)
		if s.storage["accountInfo"] != accStr {
			s.storage["accountInfo"] = accStr
			synced["accountInfo"] = accStr
		}
	}
	return synced
}

func (s *Server) persistStorageLocked() error {
	raw, err := json.MarshalIndent(s.storage, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(s.storagePath, raw, 0o644)
}

func (s *Server) persistDropsLocked() error {
	raw, err := json.MarshalIndent(s.drops, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomicWithBackup(s.dropsPath, raw, 0o644, ".bak")
}

func (s *Server) persistBuildsLocked() error {
	raw, err := json.MarshalIndent(s.builds, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(s.buildsPath, raw, 0o644)
}

func (s *Server) handleShimJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, tarouShimJS)
}

func (s *Server) handleBgHTML(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, tarouBackgroundHTML)
}

func (s *Server) handleLocalIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16*1024*1024))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.PushAjax(string(raw))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = io.WriteString(w, `{"ok":true}`)
}

func (s *Server) handleBackgroundJS(w http.ResponseWriter, _ *http.Request) {
	raw, err := fs.ReadFile(s.static, "background.js")
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	src := string(raw)
	// Strip sourceMappingURL comment and expose Jf (express parser entry) on globalThis.
	if idx := strings.LastIndex(src, "//# sourceMappingURL="); idx >= 0 {
		src = src[:idx]
	}
	src += "\n;globalThis.__tarouHandleExpress = typeof Jf === 'function' ? Jf : null;\n"

	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, src)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if clean == "" {
		clean = "src/views/sidePanel/main.html"
	}

	raw, err := fs.ReadFile(s.static, clean)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	ext := strings.ToLower(path.Ext(clean))
	if ext == ".html" {
		html := string(raw)
		inject := `<script src="/__tarou_shim.js"></script>` + tarouGuestCSS
		if strings.Contains(html, "<head>") {
			html = strings.Replace(html, "<head>", "<head>\n    "+inject, 1)
		} else {
			html = inject + html
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, html)
		return
	}

	switch ext {
	case ".js", ".mjs":
		src := string(raw)
		if idx := strings.LastIndex(src, "//# sourceMappingURL="); idx >= 0 {
			src = src[:idx]
		}
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		_, _ = io.WriteString(w, src)
		return
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".woff2":
		w.Header().Set("Content-Type", "font/woff2")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	default:
		if ct := mime.TypeByExtension(ext); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
	}
	_, _ = w.Write(raw)
}

func (s *Server) handleLocalStorage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	if r.Method == http.MethodGet {
		s.mu.RLock()
		raw, _ := json.Marshal(s.storage)
		s.mu.RUnlock()
		_, _ = w.Write(raw)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Op    string            `json:"op"`
		Items map[string]string `json:"items"`
		Keys  []string          `json:"keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	switch req.Op {
	case "set":
		for k, v := range req.Items {
			if (k == "token" || k == "accountToken") && v == "" {
				continue
			}
			s.storage[k] = v
		}
	case "remove":
		for _, k := range req.Keys {
			if k == "token" || k == "accountToken" || k == "accountInfo" {
				continue
			}
			delete(s.storage, k)
		}
	case "clear":
		for k := range s.storage {
			if k == "token" || k == "accountToken" || k == "accountInfo" {
				continue
			}
			delete(s.storage, k)
		}
	}
	synced := s.ensureLocalGuestSessionLocked()
	_ = s.persistStorageLocked()
	s.mu.Unlock()

	resp, _ := json.Marshal(map[string]any{
		"ok":     true,
		"synced": synced,
	})
	_, _ = w.Write(resp)
}

func (s *Server) handleSSEEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	var lastID uint64
	if rawID := r.Header.Get("Last-Event-ID"); rawID != "" {
		lastID, _ = strconv.ParseUint(rawID, 10, 64)
	} else if qID := r.URL.Query().Get("since"); qID != "" {
		lastID, _ = strconv.ParseUint(qID, 10, 64)
	}

	ch := make(chan sseEvent, 64)
	s.evMu.Lock()
	var backlog []sseEvent
	for _, ev := range s.eventRing {
		if ev.ID > lastID {
			backlog = append(backlog, ev)
		}
	}
	s.subscribers[ch] = struct{}{}
	s.evMu.Unlock()

	defer func() {
		s.evMu.Lock()
		delete(s.subscribers, ch)
		s.evMu.Unlock()
	}()

	writeEv := func(ev sseEvent) error {
		singleLine := strings.ReplaceAll(strings.ReplaceAll(ev.Data, "\r", ""), "\n", " ")
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, ev.Kind, singleLine); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	// Send initial comment so EventSource marks open immediately.
	_, _ = io.WriteString(w, ": connected\n\n")
	flusher.Flush()

	for _, ev := range backlog {
		if writeEv(ev) != nil {
			return
		}
	}

	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			if writeEv(ev) != nil {
				return
			}
		case <-keepAlive.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleLocalAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	sub := strings.TrimPrefix(r.URL.Path, "/__tarou_api")

	switch sub {
	case "/user/info", "/user/auth", "/user/redeem":
		s.mu.RLock()
		uid := s.currentPlayerUIDLocked()
		s.mu.RUnlock()
		writeJSON(w, map[string]any{
			"data": map[string]any{
				"token":        "local-guest",
				"account":      "游客模式（本地统计）",
				"accountToken": "local-guest",
				"uid":          uid,
				"expireTime":   int64(4102444800),
			},
		})

	case "/config/get":
		// Return empty remote config so Tarou's config sync never overwrites local settings.
		writeJSON(w, map[string]any{"data": map[string]any{}})

	case "/config/set", "/startJson":
		writeJSON(w, map[string]any{"data": true})

	case "/multiDrop":
		var incoming []DropRecord
		if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.upsertDrops(incoming)
		writeJSON(w, map[string]any{"data": true})

	case "/quest":
		s.mu.RLock()
		cat := buildQuestCatalog(s.drops)
		s.mu.RUnlock()
		writeJSON(w, map[string]any{"data": cat})

	case "/stat":
		var questIDs []string
		if err := json.NewDecoder(r.Body).Decode(&questIDs); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.RLock()
		stats := computeQuestStats(s.drops, questIDs)
		s.mu.RUnlock()
		writeJSON(w, map[string]any{"data": stats})

	case "/stat/heatmap":
		s.mu.RLock()
		hm := computeRaidHeatmap(s.drops, time.Now())
		s.mu.RUnlock()
		writeJSON(w, map[string]any{"data": hm})

	case "/build/upsert":
		var in StoredBuild
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		key := s.upsertBuild(in)
		writeJSON(w, map[string]any{"key": key, "data": map[string]any{"key": key}})

	case "/build/list":
		var q struct {
			QuestID   any   `json:"questId"`
			IsSolo    bool  `json:"isSolo"`
			NoReload  bool  `json:"noReload"`
			NpcFilter []int `json:"npcFilter"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		list := s.queryBuilds(fmt.Sprint(q.QuestID), q.IsSolo, q.NoReload, q.NpcFilter)
		writeJSON(w, map[string]any{
			"data": map[string]any{
				"list":  list,
				"total": len(list),
			},
		})

	case "/build/detail":
		key := r.URL.Query().Get("key")
		b, ok := s.findBuild(key)
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeJSON(w, map[string]any{
			"data": map[string]any{
				"deck":   b.Deck,
				"detail": b.Detail,
			},
		})

	default:
		writeJSON(w, map[string]any{"data": map[string]any{}})
	}
}

func (s *Server) upsertDrops(incoming []DropRecord) {
	if len(incoming) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	idxByBattle := make(map[string]int, len(s.drops))
	for i, d := range s.drops {
		if d.BattleID != "" {
			idxByBattle[d.BattleID] = i
		}
	}

	// Also attempt to resolve missing questId from battleMemo in storage if available.
	memoQuestByBattle := make(map[string]string)
	if rawMemo := s.storage["battleMemo"]; rawMemo != "" {
		var memos []struct {
			BattleID string `json:"battleId"`
			QuestID  string `json:"questId"`
		}
		if json.Unmarshal([]byte(rawMemo), &memos) == nil {
			for _, m := range memos {
				if m.BattleID != "" && m.QuestID != "" {
					memoQuestByBattle[m.BattleID] = m.QuestID
				}
			}
		}
	}

	for _, in := range incoming {
		in.BattleID = strings.TrimSpace(in.BattleID)
		if in.BattleID == "" {
			continue
		}
		if in.QuestID == "" {
			in.QuestID = memoQuestByBattle[in.BattleID]
		}
		if in.Timestamp <= 0 {
			in.Timestamp = time.Now().UnixMilli()
		}
		if existingIdx, exists := idxByBattle[in.BattleID]; exists {
			prev := s.drops[existingIdx]
			if in.QuestID == "" {
				in.QuestID = prev.QuestID
			}
			if in.QuestName == "" {
				in.QuestName = prev.QuestName
			}
			if len(in.Reward) == 0 {
				in.Reward = prev.Reward
			}
			s.drops[existingIdx] = in
		} else {
			idxByBattle[in.BattleID] = len(s.drops)
			s.drops = append(s.drops, in)
		}
	}
	_ = s.persistDropsLocked()
}

func (s *Server) upsertBuild(in StoredBuild) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	qid := strings.TrimSpace(fmt.Sprint(in.QuestID))
	rid := strings.TrimSpace(fmt.Sprint(in.RaidID))
	if in.Key == "" {
		if rid != "" && rid != "<nil>" {
			in.Key = fmt.Sprintf("local-%s-%s", qid, rid)
		} else {
			in.Key = fmt.Sprintf("local-%s-%d", qid, time.Now().UnixMilli())
		}
	}
	if in.CreateTime <= 0 {
		in.CreateTime = time.Now().UnixMilli()
	}

	replaced := false
	for i, existing := range s.builds {
		if existing.Key == in.Key {
			s.builds[i] = in
			replaced = true
			break
		}
	}
	if !replaced {
		// Prepend newest first, cap at 300 local builds.
		s.builds = append([]StoredBuild{in}, s.builds...)
		if len(s.builds) > 300 {
			s.builds = s.builds[:300]
		}
	}
	_ = s.persistBuildsLocked()
	return in.Key
}

func (s *Server) queryBuilds(questID string, onlySolo, onlyNoReload bool, npcFilter []int) []map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	questID = strings.TrimSpace(questID)
	if questID == "<nil>" {
		questID = ""
	}
	out := make([]map[string]any, 0, len(s.builds))
	for _, b := range s.builds {
		bQID := strings.TrimSpace(fmt.Sprint(b.QuestID))
		if questID != "" && bQID != questID {
			continue
		}
		if onlySolo && !b.IsSolo {
			continue
		}
		if onlyNoReload && !b.NoReload {
			continue
		}
		npcs := []any{}
		var leader any
		if b.Deck != nil {
			if l, ok := b.Deck["leader"]; ok {
				leader = l
			}
			if n, ok := b.Deck["npcs"].([]any); ok {
				npcs = n
			}
		}
		if len(npcFilter) > 0 && !matchesNPCFilter(npcs, npcFilter) {
			continue
		}
		out = append(out, map[string]any{
			"key":        b.Key,
			"partyKey":   b.PartyKey,
			"userName":   b.UserName,
			"questId":    b.QuestID,
			"raidId":     b.RaidID,
			"bossImage":  b.BossImage,
			"turn":       b.Turn,
			"createTime": b.CreateTime,
			"realTime":   b.RealTime,
			"realSpeed":  b.RealSpeed,
			"point":      b.Point,
			"damage":     b.Damage,
			"isSolo":     b.IsSolo,
			"noReload":   b.NoReload,
			"leader":     leader,
			"npcs":       npcs,
		})
	}
	return out
}

func matchesNPCFilter(npcs []any, filter []int) bool {
	present := make(map[int]bool, len(npcs))
	for _, item := range npcs {
		switch v := item.(type) {
		case float64:
			present[int(v)] = true
		case int:
			present[v] = true
		case string:
			if id, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				present[id] = true
			}
		case map[string]any:
			for _, key := range []string{"id", "masterId", "paramId"} {
				raw, ok := v[key]
				if !ok || raw == nil {
					continue
				}
				switch rv := raw.(type) {
				case float64:
					present[int(rv)] = true
				case int:
					present[rv] = true
				case string:
					if id, err := strconv.Atoi(strings.TrimSpace(rv)); err == nil {
						present[id] = true
					}
				}
			}
		}
	}
	for _, need := range filter {
		if need > 0 && !present[need] {
			return false
		}
	}
	return true
}

func (s *Server) findBuild(key string) (StoredBuild, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, b := range s.builds {
		if b.Key == key {
			return b, true
		}
	}
	return StoredBuild{}, false
}

func writeJSON(w http.ResponseWriter, v any) {
	raw, _ := json.Marshal(v)
	_, _ = w.Write(raw)
}
