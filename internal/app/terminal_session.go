package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

type shellSession struct {
	app         *app
	term        *terminal.Terminal
	dir         string
	profileName string
	title       *ui.Signal[string]
	closed      bool
	finding     *ui.Signal[bool]
	focusFind   bool
	query       *ui.Signal[string]
	matches     *ui.Signal[terminal.SearchStatus]
	input       *ui.TextInputElement
}

func terminalTheme(t *terminal.Theme, workbench *ui.Theme) *terminal.Theme {
	t.Foreground, t.Background = workbench.Text, workbench.Background
	t.Selection = workbench.Selection
	return t
}

func (a *app) startTerminal(dir string, profile terminalProfile, onExit func()) (terminalSession, error) {
	c := ui.Current()
	sh := &shellSession{
		app:         a,
		dir:         dir,
		profileName: profile.name,
		title:       ui.NewSignal(""), finding: ui.NewSignal(false),
		query: ui.NewSignal(""), matches: ui.NewSignal(terminal.SearchStatus{}),
	}
	var cmd []string
	if profile.path != "" {
		if runtime.GOOS == "windows" || profile.path != strings.TrimSpace(os.Getenv("SHELL")) {
			cmd = profile.command()
		}
	}
	// MyGo selects the platform's login shell and uses home for an empty dir.
	// The callbacks belong to the session, even while it has no mounted view.
	term, err := terminal.New(terminal.Options{
		Command: cmd, Dir: dir, ShellIntegration: true, NoExitMessage: true,
		Font: terminal.Font{Size: codeFont.Size}, Padding: terminal.Padding{X: 10, Y: 6},
		Theme:     terminalTheme(terminal.LightTheme(), lightUI),
		DarkTheme: terminalTheme(terminal.DarkTheme(), darkUI),
		OnTitle: func(title string) {
			c.Post(func() { sh.title.Set(strings.TrimSpace(title)) })
		},
		OnExit: func(code int) {
			c.Post(func() {
				if sh.closed {
					return
				}
				// PTY startup can fail after New, once the first view is sized.
				if code == -1 {
					c.Toast(loc.TerminalFailed(strings.TrimSpace(sh.term.Text())))
				}
				onExit()
			})
		},
		OnKey:    a.terminalKey,
		OnSearch: sh.matches.Set,
		OpenLink: func(link string) bool { return a.openTerminalLink(sh.Dir(), link) },
	})
	if err != nil {
		return nil, err
	}
	sh.term = term
	return sh, nil
}

// startCommandTerminal runs a one-shot command (such as installing a language
// server) in an integrated terminal pane, keeping its output visible after
// exit and reporting the process exit code on the UI thread.
func (a *app) startCommandTerminal(dir, title string, command, env []string, onExit func(int)) (terminalSession, error) {
	c := ui.Current()
	sh := &shellSession{
		app:         a,
		dir:         dir,
		profileName: title,
		title:       ui.NewSignal(title), finding: ui.NewSignal(false),
		query: ui.NewSignal(""), matches: ui.NewSignal(terminal.SearchStatus{}),
	}
	term, err := terminal.New(terminal.Options{
		Command: command, Dir: dir, Env: env, ShellIntegration: false, NoExitMessage: false,
		Font: terminal.Font{Size: codeFont.Size}, Padding: terminal.Padding{X: 10, Y: 6},
		Theme:     terminalTheme(terminal.LightTheme(), lightUI),
		DarkTheme: terminalTheme(terminal.DarkTheme(), darkUI),
		OnExit: func(code int) {
			c.Post(func() {
				if sh.closed {
					return
				}
				if onExit != nil {
					onExit(code)
				}
			})
		},
		OnKey:    a.terminalKey,
		OnSearch: sh.matches.Set,
		OpenLink: func(link string) bool { return a.openTerminalLink(sh.Dir(), link) },
	})
	if err != nil {
		return nil, err
	}
	sh.term = term
	return sh, nil
}

func terminalFindMods() ui.Modifiers {
	if ui.Cmd == ui.Super {
		return ui.Cmd
	}
	return ui.Ctrl | ui.Shift // Ctrl+F belongs to the shell.
}

func (sh *shellSession) Title() string {
	if sh.profileName != "" {
		return sh.profileName
	}
	if runtime.GOOS == "windows" {
		return "Shell"
	}
	if shell := os.Getenv("SHELL"); shell != "" {
		return filepath.Base(shell)
	}
	if runtime.GOOS == "darwin" {
		return "zsh"
	}
	return "sh"
}

func (sh *shellSession) Dir() string {
	if dir := terminalLocalPath(sh.term.Dir()); filepath.IsAbs(dir) {
		return dir
	}
	return sh.dir
}

func (sh *shellSession) Close() {
	sh.closed = true
	sh.term.Close()
}

func (sh *shellSession) Clear() { sh.term.ClearScreen() }

func (sh *shellSession) View() ui.Element {
	view := terminal.View(sh.term)
	ui.Show(sh.finding.Get, func() { sh.findBar(view) })
	return view
}

func (sh *shellSession) Find() {
	if sh.finding.Peek() && sh.input != nil && sh.input.Valid() {
		sh.focusQuery()
		return
	}
	sh.focusFind = true
	sh.finding.Set(true)
}

func (sh *shellSession) focusQuery() {
	sh.input.Focus()
	sh.input.SetTextSelection(0, utf8.RuneCountInString(sh.query.Peek()))
}

func (sh *shellSession) findBar(view ui.Element) {
	closeBar := func() {
		sh.finding.Set(false)
		sh.term.EndSearch()
		view.Focus()
	}
	ui.Watch(sh.query.Get, func(text, _ string) { sh.term.Search(text) })
	ui.Row().Style(fixedRow, s.Position(s.Absolute), s.Top(0), s.Right(0), s.Width(335),
		s.MaxWidth(s.Fill), s.Padding(3, 4), s.Gap(2), s.Radius(0, 0, 5, 5),
		s.Background(panelBG), s.BorderWidth(1), s.BorderColor(pickBorder),
		s.Shadow(s.BoxShadow{Y: 3, Blur: 10, Color: s.RGBA(0, 0, 0, .23)})).Children(func() {
		ui.Row().Style(searchFieldStyle, flex, s.Width(0)).Children(func() {
			sh.input = searchField(sh.query, loc.FindInTerminal(), loc.CmdFind).Search().OnTextKey(func(k ui.TextKey) bool {
				switch {
				case k.Key == ui.KeyEscape:
					closeBar()
				case sh.app.scopedKey(ui.KeyEvent{Key: k.Key, Mods: k.Mods}, map[string]func(){"terminal.find": sh.focusQuery}):
				case k.Key == ui.KeyEnter && k.Mods == 0:
					sh.term.SearchNext()
				case k.Key == ui.KeyEnter && k.Mods == ui.Shift:
					sh.term.SearchPrevious()
				default:
					return false
				}
				return true
			})
			// Restoring a group also mounts search bars of inactive panes.
			if sh.focusFind {
				sh.focusFind = false
				sh.focusQuery()
			}
		})
		disabled := func() bool { return sh.matches.Get().Total == 0 }
		ui.Text(func() string {
			m := sh.matches.Get()
			if m.Total > 0 {
				return loc.EditorFindCount(strconv.Itoa(m.Selected), strconv.Itoa(m.Total))
			}
			if m.Text != "" && !m.Searching {
				return loc.EditorFindEmpty()
			}
			return ""
		}).Role(ui.RoleStatus).Style(single, s.FontSize(12), s.MaxWidth(s.Percent(22)), s.When(disabled, s.TextColor(red)))
		iconButton(findPreviousIcon, loc.CmdFindPrevious(), sh.term.SearchPrevious).Style(findButtonStyle).Disabled(disabled)
		iconButton(findNextIcon, loc.CmdFindNext(), sh.term.SearchNext).Style(findButtonStyle).Disabled(disabled)
		iconButton(closeIcon, loc.Close(), closeBar).Style(findButtonStyle)
	})
}
