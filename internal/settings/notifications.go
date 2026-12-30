package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// NotificationState stores application-level notification preferences
// (global Do Not Disturb mode and per-source silenced list), aligned with
// VS Code's Application-scoped notification storage.
type NotificationState struct {
	Version         int      `json:"version,omitempty"`
	DoNotDisturb    bool     `json:"doNotDisturb,omitempty"`
	SilencedSources []string `json:"silencedSources,omitempty"`
}

func (st NotificationState) Clone() NotificationState {
	return NotificationState{
		Version:         st.Version,
		DoNotDisturb:    st.DoNotDisturb,
		SilencedSources: slices.Clone(st.SilencedSources),
	}
}

func (st NotificationState) SilencedMap() map[string]bool {
	out := make(map[string]bool, len(st.SilencedSources))
	for _, src := range st.SilencedSources {
		src = strings.TrimSpace(src)
		if src != "" {
			out[src] = true
		}
	}
	return out
}

func normalizeNotificationState(st NotificationState) NotificationState {
	st.Version = 1
	if len(st.SilencedSources) == 0 {
		st.SilencedSources = nil
		return st
	}
	seen := make(map[string]bool, len(st.SilencedSources))
	cleaned := make([]string, 0, len(st.SilencedSources))
	for _, src := range st.SilencedSources {
		src = strings.TrimSpace(src)
		if src == "" || seen[src] {
			continue
		}
		seen[src] = true
		cleaned = append(cleaned, src)
	}
	slices.Sort(cleaned)
	st.SilencedSources = cleaned
	return st
}

func (s Store) notificationStatePath() string {
	dir := s.Base().Dir
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "notifications.json")
}

// LoadNotificationState reads the saved application-level notification state.
func (s Store) LoadNotificationState() (NotificationState, error) {
	path := s.notificationStatePath()
	if path == "" {
		return NotificationState{}, nil
	}
	data, err := readData(path)
	if os.IsNotExist(err) {
		return NotificationState{}, nil
	}
	if err != nil {
		return NotificationState{}, err
	}
	var st NotificationState
	if err := json.Unmarshal(data, &st); err != nil {
		return NotificationState{}, err
	}
	return normalizeNotificationState(st), nil
}

// SaveNotificationState atomically persists application-level notification
// preferences into the app config directory.
func (s Store) SaveNotificationState(st NotificationState) error {
	path := s.notificationStatePath()
	if path == "" {
		return nil
	}
	return writeJSON(path, normalizeNotificationState(st))
}
