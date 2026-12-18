// Package settings stores user and per-workspace preferences outside projects.
package settings

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

type Values map[string]string

type Store struct{ Dir string }

const maxBytes = 64 << 10

var errTooLarge = errors.New("设置文件超过 64 KiB")

func Default() (Store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return Store{}, err
	}
	return Store{Dir: filepath.Join(dir, "MTE")}, nil
}

// Path returns the user file for an empty root and a workspace file otherwise.
func (s Store) Path(root string) string {
	if s.Dir == "" {
		return ""
	}
	if root == "" {
		return filepath.Join(s.Dir, "settings.json")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	name := fmt.Sprintf("%x.json", sha256.Sum256([]byte(abs)))
	return filepath.Join(s.Dir, "workspaces", name)
}

func (s Store) Load(root string) (Values, error) {
	path := s.Path(root)
	if path == "" {
		return nil, os.ErrInvalid
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return Values{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, errTooLarge
	}
	// Decoding into string directly would silently treat JSON null as "".
	var raw map[string]*string
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("设置文件格式错误：%w", err)
	}
	if raw == nil || !utf8.Valid(data) {
		return nil, errors.New("设置文件必须是 UTF-8 JSON 对象")
	}
	values := make(Values, len(raw))
	for key, value := range raw {
		if value == nil {
			return nil, fmt.Errorf("设置项 %q 必须是字符串", key)
		}
		values[key] = *value
	}
	return values, nil
}

func (s Store) Save(root string, values Values) error {
	path := s.Path(root)
	if path == "" {
		return os.ErrInvalid
	}
	if len(values) == 0 {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return nil
		} else if err != nil {
			return err
		}
		values = Values{}
	}
	data, err := json.MarshalIndent(values, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxBytes {
		return errTooLarge
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// CreateTemp uses 0600. Keep the replacement on the same filesystem.
	tmp, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
