package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// WorkbenchLayout stores the user's docked view placement across containers.
type WorkbenchLayout struct {
	Version      int                 `json:"version"`
	Zones        map[string][]string `json:"zones,omitempty"`
	ZoneModes    map[string]string   `json:"zoneModes,omitempty"`
	BottomActive string              `json:"bottomActive,omitempty"`
	RightActive  string              `json:"rightActive,omitempty"`
	RightVisible bool                `json:"rightVisible,omitempty"`
	RightWidth   float32             `json:"rightWidth,omitempty"`
}

func (s Store) layoutPath() string {
	if s.Dir == "" {
		return ""
	}
	return filepath.Join(s.Dir, "workbench_layout.json")
}

// LoadWorkbenchLayout reads the saved dock layout, returning nil when none exists.
func (s Store) LoadWorkbenchLayout() (*WorkbenchLayout, error) {
	path := s.layoutPath()
	if path == "" {
		return nil, nil
	}
	data, err := readData(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var layout WorkbenchLayout
	if err := json.Unmarshal(data, &layout); err != nil {
		return nil, err
	}
	return &layout, nil
}

// SaveWorkbenchLayout atomically persists the dock layout in the config directory.
func (s Store) SaveWorkbenchLayout(layout WorkbenchLayout) error {
	path := s.layoutPath()
	if path == "" {
		return nil
	}
	layout.Version = 1
	return writeJSON(path, layout)
}
