package app

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
	"mte/internal/settings"
)

func TestDetectTerminalProfiles(t *testing.T) {
	t.Run("darwin prefers $SHELL path and adds login flag", func(t *testing.T) {
		files := map[string]bool{
			"/bin/bash":             true,
			"/opt/homebrew/bin/zsh": true,
			"/bin/zsh":              true,
			"/opt/homebrew/bin/fish": true,
			"/bin/sh":               true,
		}
		got := detectTerminalProfiles("darwin", "/opt/homebrew/bin/zsh", "", func(string) string { return "" },
			func(string) (string, error) { return "", errors.New("not found") },
			func(p string) bool { return files[p] },
		)
		wantIDs := []string{"bash", "zsh", "fish", "sh"}
		var ids []string
		for _, p := range got {
			ids = append(ids, p.id)
			if !slices.Equal(p.args, []string{"-l"}) {
				t.Fatalf("darwin profile %s args = %v, want [-l]", p.id, p.args)
			}
		}
		if !slices.Equal(ids, wantIDs) {
			t.Fatalf("detected darwin profiles = %v, want %v", ids, wantIDs)
		}
		if got[1].path != "/opt/homebrew/bin/zsh" {
			t.Fatalf("zsh path = %q, want $SHELL path /opt/homebrew/bin/zsh", got[1].path)
		}
		def := defaultTerminalProfile(got, "auto", "darwin", "/opt/homebrew/bin/zsh")
		if def.id != "zsh" {
			t.Fatalf("auto default = %q, want zsh", def.id)
		}
		pref := defaultTerminalProfile(got, "fish", "darwin", "/opt/homebrew/bin/zsh")
		if pref.id != "fish" {
			t.Fatalf("preferred default = %q, want fish", pref.id)
		}
	})

	t.Run("linux preserves custom $SHELL", func(t *testing.T) {
		files := map[string]bool{
			"/bin/bash":     true,
			"/bin/sh":       true,
			"/usr/bin/tcsh": true,
		}
		got := detectTerminalProfiles("linux", "/usr/bin/tcsh", "", func(string) string { return "" },
			func(string) (string, error) { return "", errors.New("not found") },
			func(p string) bool { return files[p] },
		)
		var ids []string
		for _, p := range got {
			ids = append(ids, p.id)
			if len(p.args) != 0 {
				t.Fatalf("linux profile %s args = %v, want empty", p.id, p.args)
			}
		}
		if !slices.Equal(ids, []string{"bash", "sh", "tcsh"}) {
			t.Fatalf("detected linux profiles = %v, want [bash sh tcsh]", ids)
		}
		def := defaultTerminalProfile(got, "auto", "linux", "/usr/bin/tcsh")
		if def.id != "tcsh" {
			t.Fatalf("auto default = %q, want tcsh", def.id)
		}
	})

	t.Run("windows detects PowerShell, cmd, Git Bash, and WSL", func(t *testing.T) {
		env := map[string]string{
			"ProgramFiles": `C:\Program Files`,
		}
		gitBash := filepath.Join(`C:\Program Files`, "Git", "bin", "bash.exe")
		got := detectTerminalProfiles("windows", "", `C:\Windows\System32\cmd.exe`,
			func(k string) string { return env[k] },
			func(name string) (string, error) {
				switch name {
				case "pwsh.exe":
					return `C:\Program Files\PowerShell\7\pwsh.exe`, nil
				case "powershell.exe":
					return `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, nil
				case "wsl.exe":
					return `C:\Windows\System32\wsl.exe`, nil
				}
				return "", errors.New("not found")
			},
			func(p string) bool {
				return p == `C:\Windows\System32\cmd.exe` || p == gitBash
			},
		)
		var ids []string
		for _, p := range got {
			ids = append(ids, p.id)
		}
		if !slices.Equal(ids, []string{"pwsh", "powershell", "cmd", "git-bash", "wsl"}) {
			t.Fatalf("detected windows profiles = %v", ids)
		}
		def := defaultTerminalProfile(got, "auto", "windows", "")
		if def.id != "pwsh" {
			t.Fatalf("windows auto default = %q, want pwsh", def.id)
		}
	})
}

func TestTerminalProfileMenuAndDefaultPersistence(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	profiles := []terminalProfile{
		{id: "bash", name: "bash", path: "/bin/bash", args: []string{"-l"}},
		{id: "zsh", name: "zsh", path: "/bin/zsh", args: []string{"-l"}},
		{id: "fish", name: "fish", path: "/opt/homebrew/bin/fish", args: []string{"-l"}},
	}

	setup := func() (*app, *ui.Tester, *[]*fakeTerminal) {
		a := newConfiguredApp(root, store)
		a.goos = "darwin"
		a.terminals.detectProfiles = func() []terminalProfile { return profiles }
		sessions := fakeTerminals(a)
		tt := ui.NewTester(a.view, 1050, 680)
		t.Cleanup(func() {
			if u := tt.Untracked(); len(u) > 0 {
				t.Errorf("untracked reads: %v", u)
			}
			if u := tt.StaticEffects(); len(u) > 0 {
				t.Errorf("static effects: %v", u)
			}
			tt.Close()
		})
		return a, tt, sessions
	}

	t.Setenv("SHELL", "/bin/zsh")
	a, tt, sessions := setup()
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	if len(*sessions) != 1 || (*sessions)[0].profile.id != "zsh" {
		t.Fatalf("initial terminal profile = %+v, want zsh", (*sessions)[0].profile)
	}

	// Launch a specific profile from the "+ v" dropdown.
	click(t, tt, loc.TerminalLaunchProfile())
	labels := openMenuLabels(tt)
	if !slices.Contains(labels, loc.TerminalProfileDefault("zsh")) || !slices.Contains(labels, "bash") || !slices.Contains(labels, "fish") {
		t.Fatalf("unexpected launch profile menu: %q", labels)
	}
	chooseMenuItem(t, tt, "bash")
	if len(*sessions) != 2 || (*sessions)[1].profile.id != "bash" || len(a.terminals.groups.Peek()) != 2 {
		t.Fatalf("expected new bash terminal in second group, got %d sessions (%+v)", len(*sessions), (*sessions)[1].profile)
	}

	// Split the active terminal with a chosen profile.
	click(t, tt, loc.TerminalLaunchProfile())
	chooseMenuItem(t, tt, loc.TerminalSplitWithProfile(), "fish")
	if len(*sessions) != 3 || (*sessions)[2].profile.id != "fish" || len(a.terminals.group().panes) != 2 {
		t.Fatalf("expected fish split in active group, got %+v", (*sessions)[2].profile)
	}

	// Select a new default profile and verify "+" uses it.
	click(t, tt, loc.TerminalLaunchProfile())
	chooseMenuItem(t, tt, loc.TerminalSelectDefaultProfile(), "fish")
	a.prefs.wait()
	click(t, tt, loc.NewTerminal())
	if len(*sessions) != 4 || (*sessions)[3].profile.id != "fish" {
		t.Fatalf("new default profile did not apply: %+v", (*sessions)[3].profile)
	}

	// Verify the default profile persists across app restart.
	_, tt2, sessions2 := setup()
	tt2.Key(ui.Ctrl, ui.KeyBackquote)
	if len(*sessions2) != 1 || (*sessions2)[0].profile.id != "fish" {
		t.Fatalf("persisted default profile did not survive restart: %+v", (*sessions2)[0].profile)
	}
}

func terminalRowButton(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	btn, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("missing terminal list button %q in %q", name, tt.Texts())
	}
	return btn
}

func hoverTerminalRow(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	btn := terminalRowButton(t, tt, name)
	tt.MoveTo(btn.Bounds.Center())
	return btn
}

func clickTerminalRow(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	btn := terminalRowButton(t, tt, name)
	tt.ClickAt(btn.Bounds.Center())
}

func TestTerminalSessionListResizeAndHoverActions(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	write(t, root, filepath.Join("sub", "a.txt"), "hello")
	a, tt := testApp(t, root)
	sessions := fakeTerminals(a)

	// Open first terminal in root, second terminal in sub directory.
	tt.Key(ui.Ctrl, ui.KeyBackquote)
	a.openTerminal(sub, false)
	tt.Frame()
	p := &a.terminals
	if len(p.groups.Peek()) != 2 || p.active.Peek().label() != "Shell 2" {
		t.Fatalf("expected 2 terminal groups with Shell 2 active, got %q", tt.Texts())
	}

	// Toolbar split/kill buttons are hidden while the right-side session list is visible.
	if tt.HasExactText(loc.SplitTerminal()) || tt.HasExactText(loc.KillTerminal()) {
		t.Fatal("split/kill buttons should only appear on hover when session list is visible")
	}

	// Drag the vertical divider between the terminal pane and the session list.
	termBounds := p.active.Peek().view.Bounds()
	startWidth := p.listWidth.Peek()
	divider := ui.Point{X: termBounds.X + termBounds.W + 1, Y: termBounds.Center().Y}
	tt.Drag(divider, ui.Point{X: divider.X - 60, Y: divider.Y})
	if got := p.listWidth.Peek(); got < startWidth+45 {
		t.Fatalf("dragging terminal list divider did not widen list: %v -> %v", startWidth, got)
	}

	// Hover the INACTIVE first row ("Shell 1") and verify hover buttons appear and fit inside the row.
	rowBtn := hoverTerminalRow(t, tt, "Shell 1").Bounds
	splitBtn, hasSplit := tt.Find(loc.SplitTerminal())
	killBtn, hasKill := tt.Find(loc.KillTerminal())
	if !hasSplit || !hasKill {
		t.Fatalf("hovering terminal row did not reveal split and kill buttons: split=%v kill=%v", hasSplit, hasKill)
	}
	if splitBtn.Center().Y != rowBtn.Center().Y || killBtn.Center().Y != rowBtn.Center().Y || killBtn.X <= splitBtn.X {
		t.Fatalf("hover action button layout invalid: row=%v split=%v kill=%v", rowBtn, splitBtn, killBtn)
	}

	// Clicking Split on the hovered inactive row splits THAT row's group in its own directory (root).
	click(t, tt, loc.SplitTerminal())
	if len(*sessions) != 3 || (*sessions)[2].dir != root {
		t.Fatalf("splitting hovered row used wrong directory: %q (want %q)", (*sessions)[2].dir, root)
	}
	if len(p.groups.Peek()) != 2 || len(p.groups.Peek()[0].panes) != 2 || p.active.Peek().label() != "Shell 3" {
		t.Fatalf("splitting hovered row did not insert into group 0: groups=%d g0=%d active=%s",
			len(p.groups.Peek()), len(p.groups.Peek()[0].panes), p.active.Peek().label())
	}

	// Moving hover out of the list hides the row action buttons.
	tt.MoveTo(p.active.Peek().view.Bounds().Center())
	if tt.HasExactText(loc.SplitTerminal()) || tt.HasExactText(loc.KillTerminal()) {
		t.Fatal("row action buttons remained visible after pointer left session list")
	}

	// Hover the inactive second group ("Shell 2") and kill it directly without switching first.
	hoverTerminalRow(t, tt, "Shell 2")
	click(t, tt, loc.KillTerminal())
	if (*sessions)[1].closed != 1 || len(p.groups.Peek()) != 1 || p.active.Peek().label() != "Shell 3" {
		t.Fatalf("killing hovered inactive row failed: closed=%d groups=%d active=%s",
			(*sessions)[1].closed, len(p.groups.Peek()), p.active.Peek().label())
	}
}

func TestShellSessionTitleUsesProfileType(t *testing.T) {
	sh := &shellSession{
		profileName: "zsh",
		title:       ui.NewSignal("user@host:~/Desktop/vibe-code/mte"),
	}
	if got := sh.Title(); got != "zsh" {
		t.Fatalf("shellSession.Title() = %q, want %q", got, "zsh")
	}
	sh.profileName = "bash"
	if got := sh.Title(); got != "bash" {
		t.Fatalf("shellSession.Title() = %q, want %q", got, "bash")
	}
}
