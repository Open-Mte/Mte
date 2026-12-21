package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type RecentPath struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir,omitempty"`
}

// Keep LastDir even if opening many files pushes it out of Recent.
type History struct {
	LastDir string       `json:"lastDir"`
	Windows []string     `json:"windows,omitempty"`
	Recent  []RecentPath `json:"recent"`
}

func (s Store) LoadHistory() (History, error) {
	if s.Dir == "" {
		return History{}, nil
	}
	data, err := readData(filepath.Join(s.Dir, "history.json"))
	if os.IsNotExist(err) {
		return History{}, nil
	}
	if err != nil {
		return History{}, err
	}
	var h History
	if err := json.Unmarshal(data, &h); err != nil {
		return History{}, err
	}
	return h, nil
}

func (s Store) SaveHistory(h History) error {
	if s.Dir == "" {
		return os.ErrInvalid
	}
	return writeJSON(filepath.Join(s.Dir, "history.json"), h)
}
