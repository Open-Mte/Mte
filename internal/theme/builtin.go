package theme

// Built-in themes are bundled from Microsoft Visual Studio Code's official
// built-in color theme extensions (MIT License, Copyright (c) Microsoft Corporation)
// into builtins.json.gz and loaded through the same JSON parser and derivation
// pipeline as user themes.

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

const (
	BuiltinLightID = "light"
	BuiltinDarkID  = "dark"
)

//go:embed builtins.json.gz
var builtinsGZ []byte

// builtinMetas mirrors the order and header metadata of builtins.json.gz so
// theme registries and pickers can list built-in themes without decompressing
// or parsing all 15 theme payloads at startup.
var builtinMetas = []Meta{
	{ID: "light", Name: "Light Modern", Type: TypeLight, IsDark: false, Builtin: true},
	{ID: "light-2026", Name: "Light 2026", Type: TypeLight, IsDark: false, Builtin: true},
	{ID: "quiet-light", Name: "Quiet Light", Type: TypeLight, IsDark: false, Builtin: true},
	{ID: "solarized-light", Name: "Solarized Light", Type: TypeLight, IsDark: false, Builtin: true},
	{ID: "dark", Name: "Dark Modern", Type: TypeDark, IsDark: true, Builtin: true},
	{ID: "dark-2026", Name: "Dark 2026", Type: TypeDark, IsDark: true, Builtin: true},
	{ID: "abyss", Name: "Abyss", Type: TypeDark, IsDark: true, Builtin: true},
	{ID: "kimbie-dark", Name: "Kimbie Dark", Type: TypeDark, IsDark: true, Builtin: true},
	{ID: "monokai", Name: "Monokai", Type: TypeDark, IsDark: true, Builtin: true},
	{ID: "monokai-dimmed", Name: "Monokai Dimmed", Type: TypeDark, IsDark: true, Builtin: true},
	{ID: "red", Name: "Red", Type: TypeDark, IsDark: true, Builtin: true},
	{ID: "solarized-dark", Name: "Solarized Dark", Type: TypeDark, IsDark: true, Builtin: true},
	{ID: "tomorrow-night-blue", Name: "Tomorrow Night Blue", Type: TypeDark, IsDark: true, Builtin: true},
	{ID: "hc-light", Name: "Default High Contrast Light", Type: TypeHCLight, IsDark: false, Builtin: true},
	{ID: "hc-black", Name: "Default High Contrast", Type: TypeHCDark, IsDark: true, Builtin: true},
}

var (
	builtinCacheMu sync.RWMutex
	builtinCache   = make(map[string]File)
)

func isBuiltinID(id string) bool {
	for _, m := range builtinMetas {
		if m.ID == id {
			return true
		}
	}
	return false
}

// loadBuiltin lazily decompresses builtins.json.gz and parses only the
// requested built-in theme ID, caching it for subsequent lookups.
func loadBuiltin(id string) (File, bool) {
	if !isBuiltinID(id) {
		return File{}, false
	}
	builtinCacheMu.RLock()
	if f, ok := builtinCache[id]; ok {
		builtinCacheMu.RUnlock()
		return f, true
	}
	builtinCacheMu.RUnlock()

	f, ok := decodeSingleBuiltin(id)
	if !ok {
		return File{}, false
	}
	builtinCacheMu.Lock()
	if existing, hit := builtinCache[id]; hit {
		builtinCacheMu.Unlock()
		return existing, true
	}
	builtinCache[id] = f
	builtinCacheMu.Unlock()
	return f, true
}

func decodeSingleBuiltin(wantID string) (File, bool) {
	zr, err := gzip.NewReader(bytes.NewReader(builtinsGZ))
	if err != nil {
		panic(fmt.Sprintf("theme: open embedded builtins: %v", err))
	}
	defer zr.Close()

	dec := json.NewDecoder(zr)
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('[') {
		panic(fmt.Sprintf("theme: invalid embedded builtins array: %v", err))
	}
	for dec.More() {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			panic(fmt.Sprintf("theme: decode embedded builtin entry: %v", err))
		}
		var header struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &header); err != nil {
			panic(fmt.Sprintf("theme: parse embedded builtin header: %v", err))
		}
		if header.ID != wantID {
			continue
		}
		var f File
		if err := json.Unmarshal(raw, &f); err != nil {
			panic(fmt.Sprintf("theme: parse embedded builtin %q: %v", wantID, err))
		}
		return f, true
	}
	return File{}, false
}

func decodeAllBuiltins() []File {
	zr, err := gzip.NewReader(bytes.NewReader(builtinsGZ))
	if err != nil {
		panic(fmt.Sprintf("theme: open embedded builtins: %v", err))
	}
	defer zr.Close()

	var list []File
	if err := json.NewDecoder(zr).Decode(&list); err != nil {
		panic(fmt.Sprintf("theme: parse embedded builtins: %v", err))
	}
	return list
}

// Builtins returns a copy of all built-in VS Code themes bundled with MTE.
func Builtins() []File {
	list := decodeAllBuiltins()
	builtinCacheMu.Lock()
	for _, f := range list {
		builtinCache[f.ID] = f
	}
	builtinCacheMu.Unlock()
	return list
}

// BuiltinLight returns the default built-in light theme (VS Code Light Modern).
func BuiltinLight() File {
	if f, ok := loadBuiltin(BuiltinLightID); ok {
		return f
	}
	return File{ID: BuiltinLightID, Name: "Light Modern", Type: TypeLight}
}

// BuiltinDark returns the default built-in dark theme (VS Code Dark Modern).
func BuiltinDark() File {
	if f, ok := loadBuiltin(BuiltinDarkID); ok {
		return f
	}
	return File{ID: BuiltinDarkID, Name: "Dark Modern", Type: TypeDark}
}
