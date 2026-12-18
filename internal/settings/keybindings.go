package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"mte/internal/loc"
)

// Only user overrides live here. An empty list explicitly unbinds the command.
type Keybindings map[string][]string

func (s Store) LoadKeybindings() (Keybindings, error) {
	if s.Dir == "" {
		return Keybindings{}, nil
	}
	data, err := readData(filepath.Join(s.Dir, "keybindings.json"))
	if os.IsNotExist(err) {
		return Keybindings{}, nil
	}
	if err != nil {
		return nil, err
	}
	var keys Keybindings
	if err := json.Unmarshal(data, &keys); err != nil || keys == nil {
		return nil, errors.New(loc.KeyInvalidFile())
	}
	return keys, nil
}

func (s Store) SaveKeybindings(keys Keybindings) error {
	if s.Dir == "" {
		return os.ErrInvalid
	}
	return writeJSON(filepath.Join(s.Dir, "keybindings.json"), keys)
}
