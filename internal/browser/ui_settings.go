package browser

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"

	"gbf-auto-runner/internal/fileutil"
)

// UISettings stores persistent WebView UI preferences such as page zoom, brightness, and completion notifications.
type UISettings struct {
	Zoom             float64 `json:"zoom"`
	Brightness       float64 `json:"brightness"`
	NotifyEnabled    bool    `json:"notifyEnabled"`
	NotifySound      bool    `json:"notifySound"`
	NotifyToast      bool    `json:"notifyToast"`
	NotifyBringFront bool    `json:"notifyBringFront"`
}

// DefaultUISettings returns default UI preferences (100% zoom, 100% brightness).
func DefaultUISettings() UISettings {
	return UISettings{
		Zoom:             1.0,
		Brightness:       1.0,
		NotifyEnabled:    false,
		NotifySound:      true,
		NotifyToast:      true,
		NotifyBringFront: false,
	}
}

// UISettingsStore persists UISettings to a JSON file on disk.
type UISettingsStore struct {
	mu       sync.RWMutex
	path     string
	settings UISettings
}

// NewUISettingsStore loads or initializes a UISettingsStore at path.
func NewUISettingsStore(path string) (*UISettingsStore, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve ui settings path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, fmt.Errorf("create ui settings dir: %w", err)
	}

	s := &UISettingsStore{
		path:     absPath,
		settings: DefaultUISettings(),
	}
	if raw, err := os.ReadFile(absPath); err == nil {
		loaded := DefaultUISettings()
		if err := json.Unmarshal(raw, &loaded); err == nil {
			s.settings = normalizeUISettings(loaded)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		_ = s.persistLocked()
	}
	return s, nil
}

// Get returns the current UI settings.
func (s *UISettingsStore) Get() UISettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

// SaveJSON parses, normalizes, and persists UI settings JSON.
func (s *UISettingsStore) SaveJSON(raw string) (UISettings, error) {
	in := s.Get()
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return UISettings{}, err
	}
	in = normalizeUISettings(in)
	s.mu.Lock()
	s.settings = in
	err := s.persistLocked()
	s.mu.Unlock()
	return in, err
}

func (s *UISettingsStore) persistLocked() error {
	raw, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFileAtomic(s.path, raw, 0o644)
}

func normalizeUISettings(in UISettings) UISettings {
	if in.Zoom <= 0 || math.IsNaN(in.Zoom) || math.IsInf(in.Zoom, 0) {
		in.Zoom = 1.0
	}
	if in.Zoom < 0.5 {
		in.Zoom = 0.5
	}
	if in.Zoom > 2.5 {
		in.Zoom = 2.5
	}
	in.Zoom = math.Round(in.Zoom*100) / 100

	if in.Brightness <= 0 || math.IsNaN(in.Brightness) || math.IsInf(in.Brightness, 0) {
		in.Brightness = 1.0
	}
	if in.Brightness < 0.2 {
		in.Brightness = 0.2
	}
	if in.Brightness > 1.5 {
		in.Brightness = 1.5
	}
	in.Brightness = math.Round(in.Brightness*100) / 100
	return in
}
