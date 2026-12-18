package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGoToLinePicker(t *testing.T) {
	_, tt, d := openStatusFile(t, "lines.txt", strings.Repeat("\n", 215)+"中文测试")
	checkPrompt := func(hint string) {
		t.Helper()
		in := tt.TextInputState()
		if !tt.Focused("转到行或列") || in.Text != ":" || in.Start != 1 || in.End != 1 || !tt.HasExactText(hint) {
			t.Fatalf("expected caret after colon and %q, got %q [%d,%d] in %q", hint, in.Text, in.Start, in.End, tt.Texts())
		}
	}
	click(t, tt, "行 1，列 1")
	checkPrompt("键入要转到的行号(从 1 到 216)。")
	if box, ok := tt.Find("转到行或列"); !ok || box.Center().X != 525 || box.Y >= 74 {
		t.Fatalf("expected picker centered above the editor in a 1050-wide window, got %v", box)
	}
	tt.Type("216:3")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasExactText("行 216，列 3") || d.modified() {
		t.Fatalf("jump to a Unicode column failed: %q", tt.Texts())
	}

	// The range includes unsaved lines and the next prompt starts fresh.
	tt.Type("\n")
	tt.Key(ui.Ctrl, ui.KeyG)
	checkPrompt("键入要转到的行号(从 1 到 217)。")
	tt.Type("1")
	tt.Key(0, ui.KeyEscape)
	if tt.HasExactText("转到行或列") || !tt.HasExactText("行 217，列 1") || d.edit.Buffer.Line(216) != "测试" {
		t.Fatalf("cancel lost the cursor or pending edit: %q", tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.KeyG)
	tt.Type("218")
	tt.Key(0, ui.KeyEnter)
	if !tt.Focused("转到行或列") || !tt.HasExactText("键入要转到的行号(从 1 到 217)。") {
		t.Fatal("out-of-range jump should keep the picker open")
	}
	tt.Key(0, ui.KeyBackspace)
	click(t, tt, "转到第 21 行。")
	if !tt.HasExactText("行 21，列 1") {
		t.Fatal("clicking the proposed target did not jump")
	}
}
