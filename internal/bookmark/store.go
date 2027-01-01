package bookmark

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gbf-auto-runner/internal/fileutil"
)

// Item represents a single GBF bookmark entry (compatible with gbf-bookmark JSON schema).
type Item struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	Background string `json:"background,omitempty"`
	Color      string `json:"color,omitempty"`
	Index      int    `json:"index"`
	Parent     int    `json:"parent,omitempty"`
}

// Config controls the bookmark sidebar appearance and auto-hide behavior.
type Config struct {
	Position  string `json:"position"`  // "left" | "right"
	HideDelay int    `json:"hideDelay"` // >0 seconds, 0 auto-hide, -1 keep edge, -2 full
	Animation bool   `json:"animation"`
	Margin    int    `json:"margin"`
	Size      int    `json:"size"`  // 1=large, 2=medium, 3=small
	Align     string `json:"align"` // "left" | "center" | "right"
	Mixed     string `json:"mixed"` // "yes" | "no"
}

// Snapshot matches the import/export format of GBF-Bookmark-Config.json.
type Snapshot struct {
	Data   []Item `json:"data"`
	Config Config `json:"config"`
}

// DefaultConfig returns the default bookmark sidebar configuration.
func DefaultConfig() Config {
	return Config{
		Position:  "left",
		HideDelay: 10,
		Animation: true,
		Margin:    4,
		Size:      2,
		Align:     "left",
		Mixed:     "yes",
	}
}

// DefaultItems returns the built-in GBF bookmark list.
func DefaultItems() []Item {
	return []Item{
		{URL: "#mypage", Name: "首页", Index: 3, Background: "#297fc8"},
		{URL: "#coopraid", Name: "共斗", Index: 4, Background: "#ffeb3b"},
		{URL: "#quest/assist/unclaimed", Name: "未确认", Index: 5, Background: "#8dc3dd"},
		{URL: "#quest/assist", Name: "副本列表", Index: 7, Background: "#c96883"},
		{URL: "#quest/assist/event", Name: "活动副本", Index: 8, Background: "#297fc8", Parent: 0},
		{URL: "#quest/fate", Name: "Fate", Index: 9, Background: "#efb983"},
		{URL: "#sidestory", Name: "SIDE STORY", Index: 10, Background: "#eee3c8"},
		{URL: "#arcarum2", Name: "塔罗首页", Index: 11, Background: "#259a80", Parent: 0},
		{URL: "none", Name: "收藏的任务", Index: 12, Background: "#b51e22", Parent: 0},
		{URL: "back", Name: "后退", Index: 16, Background: "#FFEB3B"},
		{URL: "reload", Name: "刷新", Index: 18, Background: "#de3a7c"},
		{Name: "欧罗巴", URL: "#quest/supporter/303161/1/0/523", Background: "#efcdce", Index: 9, Parent: 12},
		{Name: "军神", URL: "#quest/supporter/303181/1/0/525", Background: "#20a48f", Index: 10, Parent: 12},
		{Name: "湿婆", URL: "#quest/supporter/303151/1/0/522", Background: "#731dc9", Index: 11, Parent: 12},
		{Name: "神盾", URL: "#quest/supporter/303171/1/0/524", Background: "#d51330", Index: 12, Parent: 12},
		{Name: "梅塔特隆", URL: "#quest/supporter/303191/1/0/526", Background: "#f8fdfe", Index: 13, Parent: 12},
		{Name: "阿凡达", URL: "#quest/supporter/303221/1/0/527", Background: "#400040", Index: 14, Parent: 12},
	}
}

// Store manages thread-safe bookmark persistence on disk.
type Store struct {
	mu   sync.RWMutex
	path string
	snap Snapshot
}

// NewStore opens or initializes a bookmark JSON file at path.
func NewStore(path string) (*Store, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve bookmark path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, fmt.Errorf("create bookmark dir: %w", err)
	}

	s := &Store{
		path: absPath,
		snap: Snapshot{
			Data:   DefaultItems(),
			Config: DefaultConfig(),
		},
	}

	if raw, err := os.ReadFile(absPath); err == nil {
		var loaded Snapshot
		if err := json.Unmarshal(raw, &loaded); err == nil {
			if len(loaded.Data) > 0 {
				s.snap.Data = normalizeItems(loaded.Data)
			}
			s.snap.Config = normalizeConfig(loaded.Config)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		_ = s.persistLocked()
	}

	return s, nil
}

// Snapshot returns a deep copy of the current bookmarks and config.
func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make([]Item, len(s.snap.Data))
	copy(cp, s.snap.Data)
	return Snapshot{
		Data:   cp,
		Config: s.snap.Config,
	}
}

// Save replaces the current snapshot and writes it to disk.
func (s *Store) Save(snap Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap = Snapshot{
		Data:   normalizeItems(snap.Data),
		Config: normalizeConfig(snap.Config),
	}
	return s.persistLocked()
}

// SaveJSON parses a Snapshot JSON payload, validates it, and persists it.
func (s *Store) SaveJSON(raw string) error {
	var snap Snapshot
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		return fmt.Errorf("invalid bookmark JSON: %w", err)
	}
	return s.Save(snap)
}

// ExportTo writes the current snapshot in GBF-Bookmark-Config.json format to outPath.
func (s *Store) ExportTo(outPath string) (string, error) {
	s.mu.RLock()
	snap := s.snap
	s.mu.RUnlock()

	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		return "", err
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return "", err
	}
	if err := fileutil.WriteFileAtomic(absOut, raw, 0o644); err != nil {
		return "", err
	}
	return absOut, nil
}

func (s *Store) persistLocked() error {
	raw, err := json.MarshalIndent(s.snap, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(s.path, raw, 0o644)
}

func normalizeItems(items []Item) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		it.URL = strings.TrimSpace(it.URL)
		if it.URL == "" {
			continue
		}
		it.Name = strings.TrimSpace(it.Name)
		if it.Name == "" {
			it.Name = strings.TrimPrefix(it.URL, "#")
		}
		if it.Background == "" {
			it.Background = "#297fc8"
		}
		if it.Index < 1 {
			it.Index = 1
		}
		if it.Index > 100 {
			it.Index = 100
		}
		if it.Parent < 0 {
			it.Parent = 0
		}
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool {
		pi := out[i].Parent*100 + out[i].Index
		pj := out[j].Parent*100 + out[j].Index
		return pi < pj
	})
	return out
}

func normalizeConfig(cfg Config) Config {
	def := DefaultConfig()
	if cfg.Position != "left" && cfg.Position != "right" {
		cfg.Position = def.Position
	}
	if cfg.HideDelay < -2 || cfg.HideDelay > 60 {
		cfg.HideDelay = def.HideDelay
	}
	if cfg.Margin < 0 {
		cfg.Margin = 0
	}
	if cfg.Margin > 100 {
		cfg.Margin = 100
	}
	if cfg.Size < 1 || cfg.Size > 3 {
		cfg.Size = def.Size
	}
	if cfg.Align != "left" && cfg.Align != "center" && cfg.Align != "right" {
		cfg.Align = def.Align
	}
	if cfg.Mixed != "yes" && cfg.Mixed != "no" {
		cfg.Mixed = def.Mixed
	}
	return cfg
}
