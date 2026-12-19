package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
	"mte/internal/textfile"
)

func waitHistoryComparison(t *testing.T, tt *ui.Tester, a *app, previous *historyComparison) *historyComparison {
	t.Helper()
	until(t, tt, func() bool {
		p := a.localHistory.Peek()
		return p != nil && p != previous && (p.diff.Peek() != nil || p.failure.Peek() != "")
	})
	p := a.localHistory.Peek()
	if p.failure.Peek() != "" {
		t.Fatal(p.failure.Peek())
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, p.title()); !ok || !tt.HasExactText(loc.LocalHistoryTitle(p.doc.title())) || p.diff.Peek().Editable {
		t.Fatal("missing read-only history comparison tab", tt.Texts())
	}
	return p
}

func TestLocalHistorySelectRestoreAndUndo(t *testing.T) {
	root := t.TempDir()
	const original = "\ufeffone\r\ntwo\n"
	write(t, root, "notes.txt", original)
	a, tt, c := preferenceApp(t, root, settings.Store{Dir: t.TempDir()})
	d := openPreferenceFile(t, a, tt, "notes.txt")
	tt.Type("first ")
	c.Post(func() { a.saveEncoded(d, textfile.UTF8, nil) })
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	tt.Type("second ")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	checkBytes(t, d, "first second one\r\ntwo\n")
	tt.Key(ui.Cmd, ui.KeyBackslash)
	view := a.current()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Type("local history")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool { return a.picker.Peek() != nil && a.picker.Peek().title == loc.HistoryEntryPicker() })
	if len(a.picker.Peek().items) != 2 {
		t.Fatal("expected two older versions", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	p := waitHistoryComparison(t, tt, a, nil)
	if p.doc != view || p.group != a.tabs.active.Peek() || a.current() != view || p.preview.version.Encoding() != textfile.UTF8BOM || p.diff.Peek().New != view.buffer {
		t.Fatal("wrong version or split", tt.Texts())
	}
	if !a.workbenchReady(false) || tt.HasExactText(loc.Cancel()) {
		t.Fatal("history opened a modal before restore")
	}
	tt.Resize(740, 430)
	click(t, tt, loc.LocalHistoryRestore())
	until(t, tt, func() bool { return a.historyUI.restore.Peek() == p })
	if a.workbenchReady(false) || !tt.HasText(loc.LocalHistoryPrevious()+" · UTF-8 BOM ·") || !tt.HasText(loc.LocalHistoryCurrent()+" · UTF-8 ·") {
		t.Fatal("confirmation does not describe both versions", tt.Texts())
	}
	checkBytes(t, d, "first second one\r\ntwo\n")
	click(t, tt, loc.Cancel())
	if a.localHistory.Peek() != p || a.historyUI.restore.Peek() != nil || view.saving.Peek() {
		t.Fatal("cancel discarded the comparison or wrote a file")
	}
	click(t, tt, loc.LocalHistoryRestore())
	click(t, tt, loc.HistoryRestore())
	until(t, tt, func() bool { return a.localHistory.Peek() == nil && !view.saving.Peek() })
	checkBytes(t, d, original)
	if d.modified() || view.encoding.Peek() != textfile.UTF8BOM || d.buffer.String() != "one\ntwo\n" || !d.buffer.MixedLineEndings() {
		t.Fatal("restore did not update both views", tt.Texts())
	}
	entries, err := textfile.LocalHistory(a.historyDirectory(), d.path)
	if err != nil || len(entries) != 3 {
		t.Fatal(entries, err)
	}
	if _, s, err := entries[0].Read(); err != nil || s != "first second one\r\ntwo\n" {
		t.Fatal("missing pre-restore version", s, err)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if !view.modified() || d.buffer.String() != "first second one\ntwo\n" {
		t.Fatal("restore must be undoable", d.buffer.String(), tt.Texts())
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestLocalHistoryDirtyDiskAndDisabled(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	write(t, root, "note.txt", "disk")
	a, tt, c := preferenceApp(t, root, settings.Store{Dir: dir})
	d := openPreferenceFile(t, a, tt, "note.txt")
	c.Post(func() { a.showLocalHistory(d) })
	until(t, tt, func() bool { return tt.HasText(loc.LocalHistoryEmpty()) })
	if a.localHistory.Peek() != nil || a.picker.Peek() != nil {
		t.Fatal("empty history opened a comparison")
	}
	tt.Type("new ")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.modified() && !d.saving.Peek() })
	tt.Type("draft ")
	open := func() *historyComparison {
		c.Post(func() { a.showLocalHistory(d) })
		until(t, tt, func() bool { return a.picker.Peek() != nil && a.picker.Peek().title == loc.HistoryEntryPicker() })
		tt.Key(0, ui.KeyEnter)
		return waitHistoryComparison(t, tt, a, nil)
	}
	draft := d.buffer.String()
	p := open()
	if !d.modified() || p.diff.Peek().New.String() != draft || ui.Untrack(p.blocked) != loc.LocalHistoryDirty() {
		t.Fatal("draft was not shown or was restorable", tt.Texts())
	}
	if btn, ok := tt.AccessByRole(ui.RoleButton, loc.LocalHistoryRestore()); !ok || !btn.Disabled {
		t.Fatal("dirty file was restorable", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if a.localHistory.Peek() != nil || a.current() != d {
		t.Fatal("close should dismiss just the comparison")
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.modified() {
		t.Fatal("closing comparison should restore focus")
	}
	open()
	write(t, root, "note.txt", "external")
	click(t, tt, loc.LocalHistoryRestore())
	click(t, tt, loc.HistoryRestore())
	until(t, tt, func() bool { return !d.saving.Peek() && tt.HasText(loc.LocalHistoryStale()) })
	checkBytes(t, d, "external")
	c.Post(func() { a.changePreference(userScope, localHistoryEnabled, "false") })
	tt.Frame()
	if a.canShowLocalHistory(d) || a.historyDirectory() != "" {
		t.Fatal("local history still enabled")
	}
	// Exactly the pre-edit baseline and the last successful save. A failed
	// restore must not add either a third entry or a duplicate baseline.
	if files, err := os.ReadDir(filepath.Join(dir, "local-history")); err != nil || len(files) != 2 {
		t.Fatal("failed restore created history", files, err)
	}
}

func TestHistoryTimelineMixedSourcesAndCompare(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "tracked.txt", "before\n")
	git("add", ".")
	git("commit", "-m", "first tracked commit")
	write(t, root, "other.txt", "other")
	git("add", ".")
	git("commit", "-m", "different file")
	a, tt, _ := preferenceApp(t, root, settings.Store{Dir: t.TempDir()})
	d := openPreferenceFile(t, a, tt, "tracked.txt")
	tt.Type("saved ")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.modified() && !d.saving.Peek() && a.git.Peek() != nil })
	if tt.HasExactText("first tracked commit") {
		t.Fatal("collapsed timeline mounted")
	}
	click(t, tt, loc.GitTimeline())
	until(t, tt, func() bool { return tt.HasExactText(loc.HistorySaved()) && tt.HasExactText("first tracked commit") })
	local, hasLocal := tt.AccessNamed(loc.HistorySaved())
	gitEntry, hasGit := tt.AccessNamed("first tracked commit")
	if tt.HasExactText("different file") || !hasLocal || !hasGit || !strings.Contains(local.Description, loc.HistorySource()) || !strings.Contains(gitEntry.Description, loc.HistoryGitSource()) {
		t.Fatal("wrong chronology/source", tt.Texts())
	}
	versions, err := textfile.TimelineHistory(a.historyDirectory(), d.path)
	if err != nil || len(versions) == 0 {
		t.Fatal("missing local versions", err)
	}
	if stamp, ok := tt.Find(versions[0].Time.Local().Format("01-02 15:04")); !ok || !local.Bounds.Contains(stamp.Center()) || stamp.X < local.Bounds.X+local.Bounds.W/2 {
		t.Fatalf("timestamp must share the row with the save label: %v, %v", stamp, local.Bounds)
	}
	click(t, tt, loc.HistoryFilter())
	if err := tt.ChooseMenuItem(loc.HistoryGitSource()); err != nil {
		t.Fatal(err)
	}
	until(t, tt, func() bool { return !tt.HasExactText("first tracked commit") && tt.HasExactText(loc.HistoryBefore()) })
	click(t, tt, loc.HistoryBefore())
	p := waitHistoryComparison(t, tt, a, nil)
	if p.diff.Peek().Old.String() != "before\n" || p.diff.Peek().New.String() != "saved before\n" || !tt.HasExactText(loc.HistorySaved()) {
		t.Fatal("wrong comparison", tt.Texts())
	}
	click(t, tt, loc.HistorySaved())
	p = waitHistoryComparison(t, tt, a, p)
	if p.diff.Peek().Old.String() != "saved before\n" || a.current() != d || len(a.tabs.Peek()) != 1 {
		t.Fatal("switching history entries changed the source")
	}
	explorerMenu(t, tt, loc.HistoryBefore())
	chooseExplorerItem(t, tt, loc.HistoryCompareFile())
	p = waitHistoryComparison(t, tt, a, p)
	if p.diff.Peek().Old.String() != "before\n" {
		t.Fatal("context comparison opened the wrong entry")
	}
	explorerMenu(t, tt, loc.HistoryBefore())
	chooseExplorerItem(t, tt, loc.LocalHistoryRestore())
	until(t, tt, func() bool { return a.historyUI.restore.Peek() != nil })
	checkBytes(t, d, "saved before\n")
	tt.Key(0, ui.KeyEscape)
	if a.historyUI.restore.Peek() != nil || a.localHistory.Peek() == nil {
		t.Fatal("cancel must return to preview")
	}
	click(t, tt, loc.HistoryFilter())
	if err := tt.ChooseMenuItem(loc.HistoryGitSource()); err != nil {
		t.Fatal(err)
	}
	until(t, tt, func() bool { return tt.HasExactText("first tracked commit") })
	click(t, tt, "first tracked commit")
	until(t, tt, func() bool { return a.current() != nil && a.current().commit != nil })
	if a.current().diff.New.String() != "before\n" || a.localHistory.Peek() != nil {
		t.Fatal(a.current().diff.New.String())
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestLocalHistoryFollowsActiveSplit(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.txt", "before")
	a, tt, _ := preferenceApp(t, root, settings.Store{Dir: t.TempDir()})
	d := openPreferenceFile(t, a, tt, "notes.txt")
	tt.Type("saved ")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.modified() && !d.saving.Peek() })
	source := a.tabs.active.Peek()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	other := a.tabs.active.Peek()
	click(t, tt, loc.GitTimeline())
	until(t, tt, func() bool { return tt.HasExactText(loc.HistoryBefore()) })
	click(t, tt, loc.HistoryBefore())
	p := waitHistoryComparison(t, tt, a, nil)
	if p.group != other || p.doc != other.current() || p.doc == d {
		t.Fatal("timeline jumped to the first editor group")
	}
	tt.ClickAt(source.editor.Bounds().Center())
	if a.localHistory.Peek() != nil || a.tabs.active.Peek() != source || a.current() != d {
		t.Fatal("switching groups left an inactive comparison")
	}
	checkBytes(t, d, "saved before")
}

func TestHistoryRecoveredFromKeyboard(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	write(t, root, "lost.txt", "original\r\n")
	a, tt, _ := preferenceApp(t, root, store)
	d := openPreferenceFile(t, a, tt, "lost.txt")
	tt.Type("saved ")
	tt.Key(ui.Cmd, ui.KeyS)
	until(t, tt, func() bool { return !d.saving.Peek() && !d.modified() })
	tt.Key(ui.Cmd, ui.KeyW)
	if err := os.Remove(d.path); err != nil {
		t.Fatal(err)
	}
	b, tt2, _ := preferenceApp(t, root, store)
	if len(b.keys.peek("workbench.action.localHistory.restoreViaPicker")) != 0 {
		t.Fatal("unexpected default keybinding")
	}
	open := func() {
		tt2.Key(ui.Cmd|ui.Shift, ui.KeyP)
		tt2.Type("find entry to restore")
		tt2.Key(0, ui.KeyEnter)
		until(t, tt2, func() bool { return b.picker.Peek() != nil && b.picker.Peek().title == loc.HistoryFilePicker() })
	}
	open()
	tt2.Key(0, ui.KeyEscape)
	until(t, tt2, func() bool { return b.picker.Peek() == nil })
	open()
	tt2.Type("lost")
	tt2.Key(0, ui.KeyEnter)
	until(t, tt2, func() bool { return b.picker.Peek() != nil && b.picker.Peek().title == loc.HistoryEntryPicker() })
	tt2.Key(0, ui.KeyDown)
	tt2.Key(0, ui.KeyUp)
	tt2.Key(0, ui.KeyEnter)
	until(t, tt2, func() bool { return b.historyUI.recover.Peek() != nil })
	if _, err := os.Lstat(d.path); !os.IsNotExist(err) {
		t.Fatal("created before confirmation", err)
	}
	click(t, tt2, loc.HistoryRestore())
	until(t, tt2, func() bool { return b.current() != nil && !b.files.busy })
	checkBytes(t, b.current(), "saved original\r\n")
	if len(tt2.Untracked()) > 0 || len(tt2.StaticEffects()) > 0 {
		t.Fatal(tt2.Untracked(), tt2.StaticEffects())
	}
}

func TestLocalHistoryPreferencesAndExclusions(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	if err := store.Save("", settings.Values{localHistoryExclude: `{"**/*.secret":true}`}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(root, settings.Values{localHistorySize: "512", localHistoryCount: "5", localHistoryWindow: "0", localHistoryExclude: `{"folder/ignored":true}`}); err != nil {
		t.Fatal(err)
	}
	a, _, _ := preferenceApp(t, root, store)
	p := a.captureHistory(filepath.Join(root, "note.txt"))
	if p == nil || p.MaxSize != 512<<10 || p.MaxEntries != 5 || p.MergeWindow != 0 {
		t.Fatal(p)
	}
	for _, f := range []string{"doc.secret", "folder/ignored", "folder/doc.secret", ".git/config"} {
		if a.captureHistory(filepath.Join(root, f)) != nil {
			t.Fatal("missed exclusion", f)
		}
	}
}

func TestLocalHistoryNumericPreferences(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	if err := store.Save("", settings.Values{localHistorySize: "4097", localHistoryCount: "oops", localHistoryWindow: "-1"}); err != nil {
		t.Fatal(err)
	}
	a, tt, c := preferenceApp(t, root, store)
	if a.pref(localHistorySize) != "256" || a.pref(localHistoryCount) != "50" || a.pref(localHistoryWindow) != "10" {
		t.Fatal("invalid settings should fall back to defaults")
	}
	c.Post(func() { a.openSettingsAt(localHistoryCount) })
	tt.Frame()
	box, ok := tt.AccessByRole(ui.RoleGroup, loc.LocalHistoryCount())
	if !ok {
		t.Fatal("missing history count input", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: box.Bounds.X + 20, Y: box.Bounds.Center().Y})
	for _, tc := range []struct{ value, want string }{
		{"1", "1"}, {"513", "1"}, {"512", "512"}, {"0", "512"}, {"bad", "512"}, {"73", "73"},
	} {
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(tc.value)
		if actual := a.pref(localHistoryCount); actual != tc.want {
			t.Fatalf("%q: got %s, want %s", tc.value, actual, tc.want)
		}
	}
	a.prefs.wait()
	if got := newConfiguredApp(root, store).pref(localHistoryCount); got != "73" {
		t.Fatal("did not persist custom count", got)
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}
