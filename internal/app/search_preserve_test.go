package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func TestSidebarPreserveCaseReplaceAll(t *testing.T) {
	for _, tc := range []struct{ locale, toggle string }{
		{"zh-Hans", "保留大小写"},
		{"en", "Preserve Case"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			root := t.TempDir()
			const first, second = "Cat\ncat", "cat CAT"
			write(t, root, "a.txt", first)
			write(t, root, "b.txt", second)
			a, tt := testApp(t, root)
			tt.SetLocale(tc.locale)
			defer tt.SetLocale("")
			d := openPreferenceFile(t, a, tt, "a.txt")
			tt.Type("CAT\n")
			tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
			click(t, tt, loc.SearchToggleReplace())
			tt.Type("cat")
			waitSearch(t, tt, loc.SearchCount(2, 5))
			click(t, tt, loc.CmdReplace())
			tt.Type("dog")

			// A preview joins the struck-out original and its proposed replacement.
			if tt.Checked(tc.toggle) || !tt.HasExactText("CATdog") || !tt.HasExactText("Catdog") {
				t.Fatal("unexpected initial preview", tt.Texts())
			}
			click(t, tt, tc.toggle)
			if !tt.Checked(tc.toggle) || !tt.HasExactText("CATDOG") || !tt.HasExactText("CatDog") ||
				!tt.HasExactText("catdog") || a.searchOptions.replace.Peek() != "dog" {
				t.Fatal("preview did not follow the individual matches", tt.Texts())
			}
			tt.Key(searchOptionModifier(), ui.KeyP)
			if !tt.HasExactText("CATdog") || tt.HasExactText("CATDOG") {
				t.Fatal("turning off Preserve Case did not restore the literal preview", tt.Texts())
			}
			click(t, tt, tc.toggle)
			click(t, tt, loc.SearchReplaceAll())
			waitReplacementReady(t, tt)
			if a.searchOptions.confirm.Peek() == nil || a.searchOptions.preview.Peek() != nil || !tt.HasText(loc.SearchConfirmWith(2, 5, "dog")) ||
				d.edit.Buffer.String() != "CAT\n"+first || len(a.tabs.Peek()) != 1 {
				t.Fatal("replacement changed documents before confirmation", tt.Texts())
			}
			click(t, tt, loc.CmdReplace())
			until(t, tt, func() bool { return len(a.tabs.Peek()) == 2 && !a.searchOptions.busy.Peek() })
			waitSearch(t, tt, loc.SearchNoHits())
			b := a.current()
			if b == nil || b.title() != "b.txt" || !d.modified() || !b.modified() ||
				d.edit.Buffer.String() != "DOG\nDog\ndog" || b.edit.Buffer.String() != "dog DOG" {
				t.Fatal("replacement disagreed with preview", tt.Texts())
			}
			checkBytes(t, d, first)
			checkBytes(t, b, second)

			// Each file undoes the batch in one step, preserving older edits.
			tt.Key(ui.Cmd, ui.KeyZ)
			waitSearch(t, tt, loc.SearchCount(1, 2))
			click(t, tt, "a.txt")
			tt.Key(ui.Cmd, ui.KeyZ)
			waitSearch(t, tt, loc.SearchCount(2, 5))
			if b.modified() || b.edit.Buffer.String() != second || !d.modified() || d.edit.Buffer.String() != "CAT\n"+first {
				t.Fatal("undo lost the pre-existing draft or left replacement edits")
			}
		})
	}
}
