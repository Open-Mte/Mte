package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

// Keep the regular suite offline. Set MYGO_GHOSTTY_VT to the packaged
// library to exercise a real PTY, including the callbacks without a view.
func TestShellSession(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires /bin/sh and MYGO_GHOSTTY_VT")
	}
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ENV", "")
	root := filepath.Join(t.TempDir(), "mte workspace")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	a, tt := testApp(t, root)
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	until(t, tt, func() bool { return a.terminalFocused() })
	sh := a.terminals.active.Peek().terminalSession.(*shellSession)

	tt.Type(`printf '\033]2;MTE-test\007dir=%s\n' "${PWD##*/}"`)
	tt.Key(0, ui.KeyEnter)
	until(t, tt, func() bool {
		return tt.HasText("MTE-test") && strings.Contains(sh.term.Text(), "dir=mte workspace")
	})
	tt.Key(terminalFindMods(), ui.KeyF)
	if !tt.Focused(loc.FindInTerminal()) {
		t.Fatal("terminal find did not take focus")
	}
	tt.Type("dir=mte workspace")
	until(t, tt, func() bool { return tt.HasExactText("1/1") })
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused("Terminal") || sh.term.SearchStatus().Text != "" {
		t.Fatal("closing find must restore terminal input and clear highlights")
	}

	tt.Key(ui.Ctrl, ui.KeyBackquote)
	if a.terminals.visible.Peek() || sh.closed {
		t.Fatal("hiding the shell must preserve the program")
	}
	sh.term.Send([]byte("exit\r"))
	until(t, tt, func() bool { return sh.closed && a.terminals.active.Peek() == nil })
}
