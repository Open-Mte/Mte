package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mte/internal/workspace"
)

func TestQuickOpenSwitchModes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.txt", "title\n正文内容")
	write(t, root, "pkg/service.go", "package service")
	a, tt := testApp(t, root)
	tt.SetLocale("zh-Hans")
	d := openPreferenceFile(t, a, tt, "notes.txt")
	tt.Type("draft ")
	checkFiles := func() {
		t.Helper()
		if !tt.Focused("搜索文件名或路径") || tt.TextInputState().Text != "" || a.panel.Peek() != explorer {
			t.Fatalf("expected empty file picker without changing sidebar: %q", tt.Texts())
		}
	}

	click(t, tt, "快速打开")
	checkFiles()
	tt.Type(":")
	tt.Advance(150 * time.Millisecond)
	if !tt.Focused("转到行或列") || tt.TextInputState().Text != ":" || !tt.HasExactText("键入要转到的行号(从 1 到 2)。") {
		t.Fatalf("colon did not switch to line navigation: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyBackspace)
	checkFiles()
	tt.Type(":2:3")
	tt.Key(0, ui.KeyEnter)
	if a.current() != d || !tt.HasExactText("行 2，列 3") {
		t.Fatalf("file picker failed to jump within the current buffer: %q", tt.Texts())
	}

	click(t, tt, "行 2，列 3")
	tt.Key(0, ui.KeyBackspace)
	checkFiles()
	tt.Type("service")
	until(t, tt, func() bool { return tt.HasText("1 条结果") && tt.HasExactText("service.go") })
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "service.go" })
	if len(a.tabs.Peek()) != 2 || !d.modified() || d.edit.Buffer.String() != "draft title\n正文内容" {
		t.Fatal("opening the result discarded the unsaved buffer")
	}

	tt.Key(ui.Cmd, ui.KeyP)
	checkFiles()
	tt.Key(0, ui.KeyEscape)
	if tt.Focused("搜索文件名或路径") || a.current() == nil || a.current().title() != "service.go" {
		t.Fatal("cancelling quick open changed the active tab")
	}
}

func TestQuickOpenFilePositionAndActions(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/handler.go", "package demo\n中文字符\n")
	write(t, root, "tests/handler.go", "package test\n")
	a, tt := testApp(t, root)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type(":")
	if !tt.HasText("请先打开文件") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyBackspace)
	click(t, tt, "转到文件")
	if tt.HasExactText("转到文件") || !tt.Focused("搜索文件名或路径") {
		t.Fatal(tt.Texts())
	}
	publish := holdQuickIndex(t, a, tt)
	tt.Type("src/handler.go:2:3")
	// Enter before the worker returns must open only the latest search.
	tt.Key(0, ui.KeyEnter)
	publish()
	until(t, tt, func() bool { return tt.HasExactText("行 2，列 3") })
	if a.relative(a.current().path) != filepath.Join("src", "handler.go") {
		t.Fatal(a.current().path)
	}
	tt.Key(ui.Cmd, ui.KeyP)
	if !tt.HasExactText("最近打开") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "转到行或列")
	tt.Type("1")
	if tt.TextInputState().Text != ":1" {
		t.Fatal(tt.TextInputState().Text)
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("行 1，列 1") {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("handler")
	until(t, tt, func() bool { return tt.HasExactText("2 条结果") })
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.relative(a.current().path) == filepath.Join("tests", "handler.go") })
}

// Hold back the snapshot until the test publishes it. A warm search can
// finish in the input frame, so timing the worker cannot force a pending Enter.
func holdQuickIndex(t *testing.T, a *app, tt *ui.Tester) func() {
	t.Helper()
	until(t, tt, func() bool { return a.quick.cancelIndex == nil && a.quick.index.Peek().files != nil })
	ready := a.quick.index.Peek()
	a.quick.index.Set(quickIndexResult{})
	return func() { a.quick.index.Set(ready) }
}

func TestQuickOpenCancelPending(t *testing.T) {
	root := t.TempDir()
	write(t, root, "other.txt", "other")
	write(t, root, "current.txt", "line one\nline two")
	a, tt := testApp(t, root)
	d := openPreferenceFile(t, a, tt, "current.txt")
	tt.Key(ui.Cmd, ui.KeyP)
	publish := holdQuickIndex(t, a, tt)
	tt.Type("other")
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(":2")
	publish()
	tt.Key(0, ui.KeyEnter)
	if a.current() != d || !tt.HasExactText("行 2，列 1") || a.loading.Peek() {
		t.Fatal("a cancelled file search interrupted the jump", tt.Texts())
	}
}

func TestQuickOpenWarmTypingAndRefresh(t *testing.T) {
	root := t.TempDir()
	write(t, root, "pkg/green.txt", "")
	write(t, root, "pkg/go.txt", "")
	a, tt := testApp(t, root)
	until(t, tt, func() bool { return a.quick.index.Peek().files != nil })
	tt.Key(ui.Cmd, ui.KeyP)
	until(t, tt, func() bool { return a.quick.cancelIndex == nil })
	snapshot := a.quick.index.Peek()
	// Each edit must produce the right result in the input frame without
	// advancing the timer or waiting for a new directory walk.
	for _, step := range []struct{ text, hint string }{
		{"g", "2 条结果"}, {"o", "1 条结果"}, {"z", "没有匹配的文件"},
	} {
		tt.Type(step.text)
		if !tt.HasExactText(step.hint) || tt.HasExactText("正在搜索…") ||
			a.quick.index.Peek() != snapshot || a.quick.cancelIndex != nil {
			t.Fatalf("after %q: %q", step.text, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyBackspace)
	if !tt.HasExactText("go.txt") || tt.HasExactText("green.txt") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	write(t, root, "pkg/go-new.txt", "")
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("go")
	until(t, tt, func() bool { return tt.HasExactText("go-new.txt") && tt.HasExactText("2 条结果") })
	tt.Key(0, ui.KeyEscape)

	next := t.TempDir()
	write(t, next, "src/go-next.txt", "")
	tt.DropFiles(ui.Point{X: 500, Y: 300}, next)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("go")
	until(t, tt, func() bool { return tt.HasExactText("go-next.txt") && tt.HasExactText("1 条结果") })
	if tt.HasExactText("go-new.txt") {
		t.Fatal("stale results after switching workspaces", tt.Texts())
	}
}

func TestQuickOpenSelectionOnIndexUpdate(t *testing.T) {
	for _, tc := range []struct {
		navigate bool
		want     string
	}{{false, "go"}, {true, "go-b.txt"}} {
		t.Run(tc.want, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "pkg/go-a.txt", "")
			write(t, root, "pkg/go-b.txt", "")
			a, tt := testApp(t, root)
			tt.Key(ui.Cmd, ui.KeyP)
			tt.Type("go")
			until(t, tt, func() bool { return a.quick.cancelIndex == nil && tt.HasExactText("2 条结果") })
			if tc.navigate {
				tt.Key(0, ui.KeyDown)
			}
			// An external change adds a better result after the cached hits.
			write(t, root, "pkg/go", "")
			fresh, err := workspace.NewQuickIndex(t.Context(), root)
			if err != nil {
				t.Fatal(err)
			}
			a.quick.index.Set(quickIndexResult{files: fresh})
			until(t, tt, func() bool { return tt.HasExactText("3 条结果") })
			tt.Key(0, ui.KeyEnter)
			until(t, tt, func() bool { return a.current() != nil })
			if got := a.current().title(); got != tc.want {
				t.Fatalf("opened %q, want %q", got, tc.want)
			}
		})
	}
}
