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
	"strconv"
	"unicode/utf8"

	"mte/internal/loc"
	"mte/internal/osutil"
	"mte/internal/pathutil"
)

type Values map[string]string

const FilesExclude = "files.exclude"
const HistoryExclude = "workbench.localHistory.exclude"
const Snippets = "editor.snippets"
const ColorCustomizations = "workbench.colorCustomizations"
const TokenColorCustomizations = "editor.tokenColorCustomizations"

// Preference layers use comparable strings, including JSON for structured
// values. A false pattern disables an inherited exclusion.
func ParseExclusions(value string) (map[string]bool, error) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(value), &raw); err != nil || raw == nil {
		return nil, errors.New(loc.ExcludeInvalidObject())
	}
	rules := make(map[string]bool, len(raw))
	for pattern, v := range raw {
		enabled, ok := v.(bool)
		if !ok {
			return nil, errors.New(loc.ExcludeInvalidObject())
		}
		rules[pattern] = enabled
	}
	return rules, nil
}

type Store struct{ Dir string }

const maxBytes = 64 << 10

var errTooLarge = loc.Error(loc.SettingsTooLarge)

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
	return s.workspacePath(pathutil.Spelling(abs))
}

func (s Store) workspacePath(abs string) string {
	name := fmt.Sprintf("%x.json", sha256.Sum256([]byte(abs)))
	return filepath.Join(s.Dir, "workspaces", name)
}

func (s Store) Load(root string) (Values, error) {
	path := s.Path(root)
	data, err := readData(path)
	// Previous versions hashed the spelling entered by the user.
	var legacy string
	if os.IsNotExist(err) && root != "" {
		if abs, e := filepath.Abs(root); e == nil && s.workspacePath(abs) != path {
			legacy = s.workspacePath(abs)
			data, err = readData(legacy)
		}
	}
	if os.IsNotExist(err) {
		return Values{}, nil
	}
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s%w", loc.SettingsMalformed(), err)
	}
	if raw == nil || !utf8.Valid(data) {
		return nil, errors.New(loc.SettingsObject())
	}
	values := make(Values, len(raw))
	for key, data := range raw {
		if key == Snippets {
			values[key] = string(data)
			continue
		}
		if key == ColorCustomizations || key == TokenColorCustomizations {
			var obj map[string]any
			if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
				return nil, errors.New(loc.SettingsObject())
			}
			canonical, _ := json.Marshal(obj)
			values[key] = string(canonical)
			continue
		}
		if key == LSPServers {
			servers, err := ParseLSPServers(string(data))
			if err != nil {
				return nil, err
			}
			if encoded := FormatLSPServers(servers); encoded != "" {
				values[key] = encoded
			}
			continue
		}
		if key == FormatOnSaveExclude {
			excludes, err := ParseFormatOnSaveExclude(string(data))
			if err != nil {
				return nil, err
			}
			if encoded := FormatFormatOnSaveExclude(excludes); encoded != "" {
				values[key] = encoded
			}
			continue
		}
		if key == FormatCommands {
			cmds, err := ParseFormatCommands(string(data))
			if err != nil {
				return nil, err
			}
			if encoded := FormatFormatCommands(cmds); encoded != "" {
				values[key] = encoded
			}
			continue
		}
		if key == FormatOnSave || key == FormatFixOnSave {
			var b bool
			if err := json.Unmarshal(data, &b); err == nil {
				values[key] = strconv.FormatBool(b)
				continue
			}
		}
		if key == FilesExclude || key == HistoryExclude {
			rules, err := ParseExclusions(string(data))
			if err != nil {
				return nil, err
			}
			canonical, _ := json.Marshal(rules)
			values[key] = string(canonical)
			continue
		}
		// Decoding into string directly would silently treat JSON null as "".
		var value *string
		if err := json.Unmarshal(data, &value); err != nil || value == nil {
			return nil, errors.New(loc.SettingsString(strconv.Quote(key)))
		}
		values[key] = *value
	}
	if legacy != "" {
		// Publish the validated settings without clobbering a concurrent
		// save. Later atomic replacements leave the old file untouched.
		// A read-only config directory must still allow the settings to load.
		_ = os.Link(legacy, path)
	}
	return values, nil
}

func readData(path string) ([]byte, error) {
	if path == "" {
		return nil, os.ErrInvalid
	}
	f, err := os.Open(path)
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
	return data, nil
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
	object := make(map[string]any, len(values))
	for k, v := range values {
		switch k {
		case FilesExclude, HistoryExclude:
			rules, err := ParseExclusions(v)
			if err != nil {
				return err
			}
			object[k] = rules
		case Snippets, ColorCustomizations, TokenColorCustomizations:
			object[k] = json.RawMessage(v)
		case LSPServers:
			servers, err := ParseLSPServers(v)
			if err != nil {
				return err
			}
			if len(servers) > 0 {
				object[k] = servers
			}
		case FormatOnSaveExclude:
			excludes, err := ParseFormatOnSaveExclude(v)
			if err != nil {
				return err
			}
			if len(excludes) > 0 {
				object[k] = excludes
			}
		case FormatCommands:
			cmds, err := ParseFormatCommands(v)
			if err != nil {
				return err
			}
			if len(cmds) > 0 {
				object[k] = cmds
			}
		default:
			object[k] = v
		}
	}
	return writeJSON(path, object)
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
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
	return osutil.ReplaceFile(tmp.Name(), path)
}
