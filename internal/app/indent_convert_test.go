package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestConvertIndent(t *testing.T) {
	for _, tc := range []struct {
		name          string
		style         editor.IndentStyle
		width         int
		before, after string
	}{
		{"tabs", editor.IndentTabs, 4, "   x\n    y  \r\n      中文\t!\r  \t  z\n        ", "   x\n\ty  \r\n\t  中文\t!\r\t  z\n\t\t"},
		{"spaces", editor.IndentSpaces, 3, "\t x\r\n \t\t中文\t😀\r\t\n\n", "    x\r\n      中文\t😀\r   \n\n"},
		{"one column", editor.IndentSpaces, 1, "\t \tx", "   x"},
		{"aligned", editor.IndentTabs, 4, "\t  x\n \nno\tchange\n", "\t  x\n \nno\tchange\n"},
		{"empty", editor.IndentTabs, 2, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf := editor.NewBuffer(tc.before)
			st := &editor.State{Buffer: buf, Indent: editor.IndentDetect, TabSize: 8}
			target := editor.Indentation{Style: tc.style, Width: tc.width}
			check := func(want string) {
				t.Helper()
				var text strings.Builder
				if _, err := buf.WriteTo(&text); err != nil || text.String() != want {
					t.Fatalf("got %q, %v, want %q", text.String(), err, want)
				}
			}
			for range 2 {
				if err := convertIndent(st, target); err != nil {
					t.Fatal(err)
				}
				check(tc.after)
			}
			if st.Indent != editor.IndentDetect || st.TabSize != 8 {
				t.Fatal("editor options changed")
			}
			if buf.Undo() != (tc.before != tc.after) || buf.CanUndo() || buf.Modified() {
				t.Fatal("unexpected undo history")
			}
			check(tc.before)
			if buf.Redo() != (tc.before != tc.after) {
				t.Fatal("unexpected redo history")
			}
			check(tc.after)
		})
	}
}

func TestConvertIndentLargeFile(t *testing.T) {
	before := strings.Repeat("\tx\r\n\ty\n\tz\r", 1800)
	buf := editor.NewBuffer(before)
	st := &editor.State{Buffer: buf}
	st.Select(buf.Offset(editor.Pos{Line: 2345, Col: 1}), buf.Offset(editor.Pos{Line: 2346, Col: 2}))
	selected := st.SelectedText()
	if err := convertIndent(st, editor.Indentation{Style: editor.IndentSpaces, Width: 2}); err != nil {
		t.Fatal(err)
	}
	if got := st.SelectedText(); got != strings.ReplaceAll(selected, "\t", "  ") {
		t.Fatalf("lost selection %q", got)
	}
	var text strings.Builder
	if _, err := buf.WriteTo(&text); err != nil || text.String() != strings.ReplaceAll(before, "\t", "  ") {
		t.Fatal("lost lines or original endings", err)
	}
	if !buf.Undo() || buf.Modified() || st.SelectedText() != selected {
		t.Fatal("undo lost data or selection")
	}
}

func TestConvertIndentRejectsWithoutEditing(t *testing.T) {
	buf := editor.NewBuffer("\tx\n\ty")
	st := &editor.State{Buffer: buf}
	for _, target := range []editor.Indentation{
		{Style: editor.IndentSpaces, Width: 2048},
		{Style: editor.IndentTabs, Width: 0},
		{Style: editor.IndentAuto, Width: 2},
	} {
		if err := convertIndent(st, target); err == nil || buf.Modified() || buf.CanUndo() {
			t.Fatalf("not rejected atomically: %+v", target)
		}
	}
}

func TestConvertIndentAbove8MiB(t *testing.T) {
	buf := editor.NewBuffer("\tx\n" + strings.Repeat("\t", 1<<20))
	st := &editor.State{Buffer: buf}
	if err := convertIndent(st, editor.Indentation{Style: editor.IndentSpaces, Width: 8}); err != nil {
		t.Fatalf("expected >8 MiB indent conversion to succeed, got %v", err)
	}
	if got, want := buf.Len(), 8+2+(8<<20); got != want {
		t.Fatalf("converted len = %d, want %d", got, want)
	}
}
