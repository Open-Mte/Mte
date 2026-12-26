package app

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/settings"
	"mte/internal/textfile"
)

func sessionApp(t *testing.T, root string, store settings.Store, initial string) (*app, *ui.Tester, *ui.Context) {
	t.Helper()
	a := newConfiguredApp(root, store)
	a.session.busy = ui.NewSignal(false)
	var c *ui.Context
	tt := ui.NewTester(func() { c = ui.Current(); a.view() }, 1050, 680)
	t.Cleanup(func() {
		if v := tt.Untracked(); len(v) != 0 {
			t.Errorf("untracked %v", v)
		}
		if v := tt.StaticEffects(); len(v) != 0 {
			t.Errorf("static effects %v", v)
		}
		tt.Close()
		if done := a.session.pending; done != nil {
			<-done
		}
		a.prefs.wait()
	})
	c.Post(func() { a.resumeSession(initial) })
	tt.Frame()
	until(t, tt, func() bool { return !a.sessionBusy() })
	return a, tt, c
}

func closeSession(t *testing.T, a *app, tt *ui.Tester, c *ui.Context) {
	t.Helper()
	closed := false
	c.Post(func() { a.finishSession(func() { closed = true }) })
	tt.Frame()
	until(t, tt, func() bool { return closed })
}

func TestSessionRestoresSplitAndDrafts(t *testing.T) {
	root, store := t.TempDir(), settings.Store{Dir: t.TempDir()}
	const initial = "a\r\nb\nc\r"
	write(t, root, "test.txt", initial)
	a, tt, c := sessionApp(t, root, store, "")
	d := openPreferenceFile(t, a, tt, "test.txt")
	tt.Type("中文")
	c.Post(func() { a.togglePin(d); d.edit.Select(0, 6) })
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	right := a.current()
	if right == nil || d == right {
		t.Fatal("split not open")
	}
	c.Post(func() { right.edit.Select(7, 8); a.tabs.layout.Peek().percent.Set(37) })
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("draft body")
	closeSession(t, a, tt, c)
	checkBytes(t, d, initial)

	p := sessionPath(store, root)
	if st, err := os.Stat(p); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
		t.Fatal("private per-workspace session expected", st, err)
	}
	if other, err := readSession(store, t.TempDir()); err != nil || other != nil {
		t.Fatal("workspace bleed")
	}
	b, view, ctx := sessionApp(t, root, store, "")
	layout := b.tabs.layout.Peek()
	groups := layout.groups()
	if len(groups) != 2 || layout.stacked || layout.percent.Peek() != 37 || b.tabs.active.Peek() != groups[1] || groups[1].index.Peek() != 1 {
		t.Fatalf("lost split or focus: %v", view.Texts())
	}
	draft := b.current()
	if !draft.isUntitled() || !draft.modified() || draft.buffer.String() != "draft body" {
		t.Fatal("lost draft")
	}
	left, second := groups[0].current(), groups[1].tabs.Peek()[0]
	if !left.isPinned() || left.preview.Peek() || left.edit == second.edit || left.buffer != second.buffer || !left.modified() {
		t.Fatal("lost pin or shared text")
	}
	if left.edit.Selection() != (editor.Selection{Anchor: 0, Head: 6}) || second.edit.Selection() != (editor.Selection{Anchor: 7, Head: 8}) {
		t.Fatalf("selection %v %v", left.edit.Selection(), second.edit.Selection())
	}
	var buf bytes.Buffer
	if _, err := left.buffer.Snapshot().WriteTo(&buf); err != nil || buf.String() != "中文"+initial {
		t.Fatalf("line endings changed: %q %v", buf.String(), err)
	}
	ctx.Post(func() { b.save(left, nil) })
	view.Frame()
	until(t, view, func() bool { return !left.saving.Peek() })
	checkBytes(t, left, "中文"+initial)
	if second.modified() {
		t.Fatal("shared view remained dirty")
	}
}

func TestSessionConflictAndMissingFile(t *testing.T) {
	root, store := t.TempDir(), settings.Store{Dir: t.TempDir()}
	write(t, root, "a.txt", "before")
	write(t, root, "b.txt", "clean")
	a, tt, c := sessionApp(t, root, store, "")
	openPreferenceFile(t, a, tt, "a.txt")
	tt.Type("my ")
	openPreferenceFile(t, a, tt, "b.txt")
	closeSession(t, a, tt, c)
	write(t, root, "a.txt", "outside")
	if err := os.Remove(filepath.Join(root, "b.txt")); err != nil {
		t.Fatal(err)
	}
	b, view, _ := sessionApp(t, root, store, filepath.Join(root, "a.txt"))
	d := b.current()
	if len(b.tabs.Peek()) != 1 || d == nil || !d.modified() || d.buffer.String() != "my before" {
		t.Fatal("draft lost or duplicated", view.Texts())
	}
	if err := d.file.Save(d.buffer.Snapshot()); err != textfile.ErrChanged {
		t.Fatal("lost conflict protection", err)
	}
	checkBytes(t, d, "outside")
}

func TestSessionCheckpointAndDiscard(t *testing.T) {
	root, store := t.TempDir(), settings.Store{Dir: t.TempDir()}
	write(t, root, "note.txt", "hello")
	a, tt, _ := sessionApp(t, root, store, "")
	openPreferenceFile(t, a, tt, "note.txt")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Advance(2 * time.Second)
	if a.session.pending == nil {
		t.Fatal("no recovery checkpoint")
	}
	<-a.session.pending
	saved, err := readSession(store, root)
	if err != nil || saved == nil || len(saved.Files) != 1 || saved.Files[0].Draft == nil || *saved.Files[0].Draft != "" {
		t.Fatal("empty edit not backed up", err)
	}
	tt.DropFiles(ui.Point{X: 600, Y: 290}, t.TempDir())
	click(t, tt, "不保存")
	until(t, tt, func() bool { return !a.sessionBusy() })
	saved, err = readSession(store, root)
	if err != nil || saved == nil || saved.Files[0].Draft != nil {
		t.Fatal("discarded text recovered", err)
	}
}

func TestSessionCorruptBackupIsPreserved(t *testing.T) {
	root, store := t.TempDir(), settings.Store{Dir: t.TempDir()}
	p := sessionPath(store, root)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("bad session"), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt, c := sessionApp(t, root, store, "")
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("do not lose")
	closed := false
	c.Post(func() { a.finishSession(func() { closed = true }) })
	tt.Frame()
	if closed || !a.confirm.Peek() {
		t.Fatal("missing fallback save guard")
	}
	if raw, _ := os.ReadFile(p); string(raw) != "bad session" {
		t.Fatal("overwrote unreadable backup")
	}
}

func TestFileAndNavigationCommandBindings(t *testing.T) {
	a, tt := testApp(t, "")
	for _, spec := range fileAndNavigationKeys() {
		if !slices.Equal(spec.defaults, a.keys.peek(spec.id)) {
			t.Fatal(spec.id)
		}
		for _, h := range spec.defaults {
			for id, keys := range a.keys.current {
				if id != spec.id && sameKeyScope(id, spec.id) && slices.Contains(keys, h) {
					t.Errorf("binding %s collides: %s and %s", h, id, spec.id)
				}
			}
		}
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("new text file")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.current() != nil })
	tt.Type("sample")
	for _, q := range []string{"save as", "save all", "auto save", "pin editor"} {
		if items := a.availableCommands().filter(">" + q); len(items) == 0 || !strings.Contains(items[0].aliases, q) {
			t.Fatalf("missing %s command", q)
		}
	}
}

func TestSessionSwitchRestoresCleanTabsAndCurrentDisk(t *testing.T) {
	root, next, store := t.TempDir(), t.TempDir(), settings.Store{Dir: t.TempDir()}
	write(t, root, "one.txt", "first")
	write(t, root, "two.txt", "second")
	a, tt, c := sessionApp(t, root, store, "")
	first := openPreferenceFile(t, a, tt, "one.txt")
	tt.Key(ui.Cmd, ui.KeyS)
	second := openPreferenceFile(t, a, tt, "two.txt")
	c.Post(func() {
		a.togglePin(second)
		a.activate(a.tabs.active.Peek(), 1, 0, 0)
		first.edit.Select(1, 3)
	})
	tt.Frame()
	tt.DropFiles(ui.Point{X: 600, Y: 290}, next)
	until(t, tt, func() bool { return !a.sessionBusy() && a.root.Peek() == next })
	if len(a.tabs.Peek()) != 0 {
		t.Fatal("leaked previous workspace")
	}
	write(t, root, "one.txt", "fresh")
	tt.DropFiles(ui.Point{X: 600, Y: 290}, root)
	until(t, tt, func() bool { return !a.sessionBusy() && a.root.Peek() == root })
	docs := a.tabs.Peek()
	if len(docs) != 2 || !docs[0].isPinned() || a.current() != docs[1] || docs[1].modified() || docs[1].buffer.String() != "fresh" || docs[1].edit.SelectedText() != "re" {
		t.Fatal("lost order, focus, disk updates or selection", tt.Texts())
	}
}

func TestSessionWriteFailureFallsBackToPrompt(t *testing.T) {
	store := settings.Store{Dir: t.TempDir()}
	a, tt, c := sessionApp(t, t.TempDir(), store, "")
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Type("preserve me")
	if err := os.WriteFile(filepath.Join(store.Dir, "sessions"), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	closed := false
	c.Post(func() { a.finishSession(func() { closed = true }) })
	tt.Frame()
	until(t, tt, func() bool { return a.confirm.Peek() })
	click(t, tt, "取消")
	if closed || a.sessionBusy() || a.current().buffer.String() != "preserve me" || !a.current().modified() {
		t.Fatal("failed backup lost edits")
	}
}

func TestSessionRestoresPanelViewTabs(t *testing.T) {
	root, store := t.TempDir(), settings.Store{Dir: t.TempDir()}
	write(t, root, "note.txt", "hello")

	// Open a file tab alongside a docked panel view tab (e.g. gitTimeline),
	// close the session, and verify restore succeeds without invalid argument.
	a, tt, c := sessionApp(t, root, store, "")
	openPreferenceFile(t, a, tt, "note.txt")
	c.Post(func() {
		a.moveViewToEditor(viewGitTimeline, a.tabs.active.Peek(), dropCenter, 0)
	})
	tt.Frame()
	if cur := a.current(); cur == nil || cur.panelView != viewGitTimeline {
		t.Fatalf("expected active gitTimeline tab, got %+v", cur)
	}
	closeSession(t, a, tt, c)

	snap, err := readSession(store, root)
	if err != nil || snap == nil {
		t.Fatalf("readSession with panel view tab failed: snap=%+v err=%v", snap, err)
	}

	b, view, _ := sessionApp(t, root, store, "")
	if view.HasText("无法恢复上次的编辑会话") {
		t.Fatalf("unexpected restore error toast: %q", view.Texts())
	}
	tabs := b.tabs.Peek()
	if len(tabs) != 2 {
		t.Fatalf("expected 2 restored tabs (file + panel), got %d", len(tabs))
	}
	if cur := b.current(); cur == nil || cur.panelView != viewGitTimeline {
		t.Fatalf("expected restored active gitTimeline tab, got %+v", cur)
	}
}
