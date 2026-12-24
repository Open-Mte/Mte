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
	"io"
	"sync"
)

const (
	BuiltinLightID = "light"
	BuiltinDarkID  = "dark"
)

//go:embed builtins.json.gz
var builtinsGZ []byte

var (
	builtinsOnce sync.Once
	builtinsList []File
)

func loadBuiltins() []File {
	builtinsOnce.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(builtinsGZ))
		if err != nil {
			panic(fmt.Sprintf("theme: open embedded builtins: %v", err))
		}
		defer zr.Close()
		raw, err := io.ReadAll(zr)
		if err != nil {
			panic(fmt.Sprintf("theme: decompress embedded builtins: %v", err))
		}
		var list []File
		if err := json.Unmarshal(raw, &list); err != nil {
			panic(fmt.Sprintf("theme: parse embedded builtins: %v", err))
		}
		builtinsList = list
	})
	return builtinsList
}

// Builtins returns a copy of all built-in VS Code themes bundled with MTE.
func Builtins() []File {
	src := loadBuiltins()
	out := make([]File, len(src))
	copy(out, src)
	return out
}

// BuiltinLight returns the default built-in light theme (VS Code Light Modern).
func BuiltinLight() File {
	for _, f := range loadBuiltins() {
		if f.ID == BuiltinLightID {
			return f
		}
	}
	return File{ID: BuiltinLightID, Name: "Light Modern", Type: TypeLight}
}

// BuiltinDark returns the default built-in dark theme (VS Code Dark Modern).
func BuiltinDark() File {
	for _, f := range loadBuiltins() {
		if f.ID == BuiltinDarkID {
			return f
		}
	}
	return File{ID: BuiltinDarkID, Name: "Dark Modern", Type: TypeDark}
}
