package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func TestEditorReplaceAllKeepsSelectionScope(t *testing.T) {
	const before, selected, after = "前 cat kitten\n", "CAT\ncat", "\ncat kitten 后"
	for _, tc := range []struct {
		name         string
		preserve     bool
		grown, final string
	}{
		{"literal", false, "kitten\nkitten", "dog\ndog"},
		{"preserve case", true, "KITTEN\nkitten", "DOG\ndog"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, tt, d := openStatusFile(t, "words.txt", before+selected+after)
			d.edit.Select(len(before), len(before+selected))
			tt.Key(ui.Cmd, ui.KeyF)
			click(t, tt, loc.CmdFindInSelection())
			tt.Type("cat")
			click(t, tt, loc.SearchToggleReplace())
			tt.Key(0, ui.KeyTab)
			tt.Type("kitten")
			if tc.preserve {
				click(t, tt, loc.SearchPreserveCase())
			}
			click(t, tt, loc.SearchReplaceAll())
			if got := d.edit.Buffer.String(); got != before+tc.grown+after || !tt.Focused(loc.CmdReplace()) {
				t.Fatalf("first replacement = %q", got)
			}

			tt.Key(ui.Cmd, ui.KeyF)
			tt.Type("kitten")
			if n, index := d.edit.FindMatches(); n != 2 || index != 0 || d.edit.Selection().Start() != len(before) || !tt.Checked(loc.CmdFindInSelection()) {
				t.Fatalf("expected the first of 2 matches, got %d of %d at %v", index+1, n, d.edit.CursorPos())
			}
			starts := map[int]bool{}
			for range 2 {
				tt.Key(0, ui.KeyEnter)
				starts[d.edit.Selection().Start()] = true
			}
			if !starts[len(before)] || !starts[len(before+"kitten\n")] {
				t.Fatalf("Enter visited unexpected byte offsets: %v", starts)
			}
			tt.Key(0, ui.KeyTab)
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("dog")
			click(t, tt, loc.SearchReplaceAll())
			if got := d.edit.Buffer.String(); got != before+tc.final+after {
				t.Fatalf("second replacement = %q", got)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Key(ui.Cmd, ui.KeyZ)
			if got := d.edit.Buffer.String(); got != before+tc.grown+after {
				t.Fatalf("undo = %q", got)
			}
		})
	}
}

func TestEditorReplaceAllKeepsSeparateScopes(t *testing.T) {
	const first, gap, last = "x1 段", " x9 item9 段 ", "x345"
	_, tt, d := openStatusFile(t, "words.txt", first+gap+last)
	d.edit.SetSelections(
		editor.Selection{Head: len(first)},
		editor.Selection{Anchor: len(first + gap + last), Head: len(first + gap)},
	)
	d.edit.Run(editor.FindInSelection)
	tt.Frame()
	click(t, tt, loc.SearchRegex())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("x([0-9]+)")
	click(t, tt, loc.SearchToggleReplace())
	tt.Key(0, ui.KeyTab)
	tt.Type("item$1$1")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if got := d.edit.Buffer.String(); got != "item11 段"+gap+"item345345" {
		t.Fatalf("replacement crossed a selection boundary: %q", got)
	}
	for _, tc := range []struct {
		query string
		want  int
	}{{"item", 2}, {"段", 1}, {"item345345", 1}, {"item9", 0}} {
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type(tc.query)
		if n, _ := d.edit.FindMatches(); n != tc.want {
			t.Fatalf("got %d matches for %q, want %d", n, tc.query, tc.want)
		}
	}
}
