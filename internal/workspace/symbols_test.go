package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/symbols"
)

func TestWalkSymbolsPositions(t *testing.T) {
	root := t.TempDir()
	goFile := filepath.Join("src", "a.go")
	write(t, root, goFile, "\ufeffpackage p\r\ntype T struct { 左, Right int }\rfunc (t T) Start() {}\n")
	write(t, root, "view.ts", "\ufeff/*🍃*/ export class View {\r\n\tstart() {}\r}\n")
	write(t, root, "worker", "#!/usr/bin/env python3\ndef main(): pass\n")
	hit := func(path, name, kind, parent string, line int, prefix string) SymbolMatch {
		return SymbolMatch{
			Path: path, DisplayColumn: 1 + utf8.RuneCountInString(prefix),
			Symbol: symbols.Symbol{Name: name, Kind: kind, Container: parent, Line: line, Column: len(prefix)},
		}
	}
	want := []SymbolMatch{
		hit(goFile, "T", "struct", "", 1, "type "),
		hit(goFile, "左", "field", "T", 1, "type T struct { "),
		hit(goFile, "Right", "field", "T", 1, "type T struct { 左, "),
		hit(goFile, "Start", "method", "T", 2, "func (t T) "),
		hit("view.ts", "View", "class", "", 0, "/*🍃*/ export class "),
		hit("view.ts", "start", "method", "View", 1, "\t"),
		hit("worker", "main", "function", "", 1, "def "),
	}
	var batches [][]SymbolMatch
	err := WalkSymbols(t.Context(), root, nil, nil, func(batch []SymbolMatch) {
		batches = append(batches, batch)
	})
	if err != nil || len(batches) != 3 || !slices.Equal(slices.Concat(batches...), want) {
		t.Fatalf("got %+v, %v, want %+v", batches, err, want)
	}
}

func TestWalkSymbolsLongLine(t *testing.T) {
	root := t.TempDir()
	prefix := `{"first":"` + strings.Repeat("🌱中", 5000) + `","中文":0,"`
	write(t, root, "data.json", prefix+`last":1}`)
	var hits []SymbolMatch
	err := WalkSymbols(t.Context(), root, nil, nil, func(batch []SymbolMatch) { hits = batch })
	if err != nil || len(hits) != 3 || hits[2].Name != "last" || hits[2].Column != len(prefix) ||
		hits[2].DisplayColumn != utf8.RuneCountInString(prefix)+1 {
		t.Fatalf("long line: %+v, %v", hits, err)
	}
}

func TestWalkSymbolsOverlaysAndExclusions(t *testing.T) {
	root := t.TempDir()
	draft := filepath.Join("src", "draft.go")
	excluded := filepath.Join("tmp", "ignored.go")
	for _, name := range []string{draft, excluded, "plain.go", ".git/private.go", "node_modules/lib.go", "large.go"} {
		write(t, root, name, "package p\nfunc Disk() {}")
	}
	if err := os.Truncate(filepath.Join(root, "large.go"), maxBytes+1); err != nil {
		t.Fatal(err)
	}
	write(t, root, "binary.py", "def test(): pass\n\x00")
	write(t, root, "invalid.go", "package p\nfunc Invalid() {}\n\xff")
	write(t, root, "tmp/keep.go", "package p\nfunc Keep() {}")
	rules, err := CompileExclusions(append(DefaultSearchExclusions(), "tmp/", "!tmp/keep.go"))
	if err != nil {
		t.Fatal(err)
	}
	edit := SymbolBuffer{editor.NewBuffer("\nclass Draft:\n  pass").Snapshot(), editor.LanguageNamed("Python")}
	buffers := map[string]SymbolBuffer{
		draft: edit, excluded: edit, "../outside.go": edit,
		"plain.go": {Snapshot: editor.NewBuffer("func Plain() {}").Snapshot()},
	}
	var got []string
	err = WalkSymbols(t.Context(), root, rules, buffers, func(batch []SymbolMatch) {
		for _, hit := range batch {
			got = append(got, filepath.ToSlash(hit.Path)+":"+hit.Name)
		}
	})
	if err != nil || !slices.Equal(got, []string{"src/draft.go:Draft", "tmp/keep.go:Keep"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestWalkSymbolsCancellation(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"a.go", "b.go"} {
		write(t, root, path, "package p\nfunc Start() {}")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	err := WalkSymbols(ctx, root, nil, nil, func(batch []SymbolMatch) {
		calls++
		cancel()
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("canceled scan: %d callbacks, %v", calls, err)
	}
	err = WalkSymbols(ctx, "missing", nil, nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled scan: %v", err)
	}
}
