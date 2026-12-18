package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func (s Store) searchHistoryPath(root string) string {
	return filepath.Join(s.Dir, "search", filepath.Base(s.Path(root)))
}

func (s Store) LoadSearchHistory(root string) ([]string, error) {
	if root == "" || s.Dir == "" {
		return nil, os.ErrInvalid
	}
	data, err := readData(s.searchHistoryPath(root))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var terms []string
	err = json.Unmarshal(data, &terms)
	return terms, err
}

func (s Store) SaveSearchHistory(root string, terms []string) error {
	if root == "" || s.Dir == "" {
		return os.ErrInvalid
	}
	return writeJSON(s.searchHistoryPath(root), terms)
}
