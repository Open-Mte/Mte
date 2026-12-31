package app

import (
	"context"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
	"mte/internal/workspace"
)

type quickOpenState struct {
	open    *ui.Signal[bool]
	jump    *ui.Signal[*editor.GoToLineBar]
	recent  []string
	initial string
	input   *ui.TextInputElement

	index                *ui.Signal[quickIndexResult]
	cancelIndex          context.CancelFunc
	exclusions           *workspace.Exclusions
	useIgnoreFiles       bool
	useGlobalIgnoreFiles bool
}

type quickIndexResult struct {
	files *workspace.QuickIndex
	issue string
}

func newQuickOpenState() quickOpenState {
	return quickOpenState{
		open: ui.NewSignal(false), jump: ui.NewSignal[*editor.GoToLineBar](nil),
		index: ui.NewSignal(quickIndexResult{}),
	}
}

func (a *app) setModalHost(host *auxWindow) {
	if a.modalHost != nil {
		a.modalHost.Set(host)
	}
}

func (a *app) isModalHost(host *auxWindow) bool {
	if a.modalHost == nil {
		return host == nil
	}
	return a.modalHost.Get() == host
}

func (a *app) quickOpen() {
	a.setModalHost(a.focusedAux)
	a.quick.open.Set(true)
}

func (a *app) quickMode(prefix string) {
	q := &a.quick
	if q.open.Peek() && q.input != nil {
		q.input.ReplaceText(0, math.MaxInt, prefix).SetTextSelection(len(prefix), len(prefix))
		q.input.Focus()
		return
	}
	q.initial = prefix
	a.quickOpen()
}

func (a *app) showCommands() { a.quickMode(">") }

func (q *quickOpenState) stopIndex() {
	if q.cancelIndex != nil {
		q.cancelIndex()
		q.cancelIndex = nil
	}
}

// A new workspace or a known path change invalidates even an in-flight scan.
// Rebuild immediately only while Quick Open is visible; otherwise defer the
// directory walk until the user opens Quick Open so large repositories avoid
// eager startup scans and unused QuickIndex memory.
func (q *quickOpenState) resetIndex(root string) {
	q.stopIndex()
	q.index.Set(quickIndexResult{})
	if q.open.Peek() {
		q.loadIndex(root)
	}
}

// Build outside the query lifetime so typing, closing or switching modes never
// restarts a walk. On reopen, keep the previous snapshot usable while checking
// for changes made outside the editor.
func (q *quickOpenState) loadIndex(root string) {
	if root == "" || q.cancelIndex != nil {
		return
	}
	if q.index.Peek().issue != "" {
		q.index.Set(quickIndexResult{})
	}
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	q.cancelIndex = cancel
	opts := workspace.SearchOptions{
		Exclusions:           q.exclusions,
		UseIgnoreFiles:       q.useIgnoreFiles,
		UseGlobalIgnoreFiles: q.useGlobalIgnoreFiles,
	}
	go func() {
		files, err := workspace.NewQuickIndexForSearch(ctx, root, opts)
		result := quickIndexResult{files: files}
		if err != nil {
			result.issue = err.Error()
		}
		c.Post(func() {
			if ctx.Err() == nil {
				q.stopIndex()
				q.index.Set(result)
			}
		})
	}()
}

// The native command handles both Ctrl+G and the status bar, including
// navigation on the active side of a diff. It supplies the preview session
// to the same input that searches for files.
func (a *app) renderGoToLine(_ ui.Element, g *editor.GoToLineBar) {
	a.quick.jump.Set(g)
	a.quickOpen()
	ui.OnCleanup(func() {
		if a.quick.jump.Peek() == g {
			a.quick.jump.Set(nil)
			a.quick.open.Set(false)
		}
	})
}

func (q *quickOpenState) cancelJump() {
	if g := q.jump.Peek(); g != nil {
		q.jump.Set(nil)
		g.Close()
	}
}

func (a *app) quickOpenView() {
	q := &a.quick
	type scope struct {
		root                 string
		exclusions           *workspace.Exclusions
		useIgnoreFiles       bool
		useGlobalIgnoreFiles bool
	}
	ui.Watch(func() scope {
		return scope{
			a.root.Get(),
			a.prefs.searchExclusions.Get(),
			a.prefs.get(searchUseIgnoreFiles, workspaceScope) == "true",
			a.prefs.get(searchUseGlobalIgnoreFiles, workspaceScope) == "true",
		}
	}, func(next, prev scope) {
		if next.root != prev.root {
			q.open.Set(false)
		}
		q.exclusions = next.exclusions
		q.useIgnoreFiles = next.useIgnoreFiles
		q.useGlobalIgnoreFiles = next.useGlobalIgnoreFiles
		q.resetIndex(next.root)
		ui.OnCleanup(q.stopIndex)
	})
	ui.Watch(a.current, func(d, _ *document) {
		if d == nil || d.diff != nil || d.isUntitled() {
			return
		}
		if i := slices.Index(q.recent, d.path); i >= 0 {
			q.recent = slices.Delete(q.recent, i, i+1)
		}
		q.recent = slices.Insert(q.recent[:min(19, len(q.recent))], 0, d.path)
	})
	a.quickOpenDialogFor(nil)
	ui.Watch(q.open.Get, func(open, _ bool) {
		if !open {
			q.cancelJump()
		}
	})
}

func (a *app) quickOpenDialogFor(host *auxWindow) {
	q := &a.quick
	localOpen := ui.NewSignal(false)
	ui.Watch(func() bool {
		return q.open.Get() && a.isModalHost(host)
	}, func(on, _ bool) {
		localOpen.Set(on)
	})
	ui.Watch(localOpen.Get, func(on, was bool) {
		if !on && was && q.open.Peek() && (a.modalHost == nil || a.modalHost.Peek() == host) {
			q.open.Set(false)
		}
	})
	quickPickPanel(localOpen, loc.QuickOpenFile(), func() {
		initial := q.initial
		q.initial = ""
		if q.jump.Peek() != nil {
			initial = ":"
		}
		query := ui.NewSignal(initial)
		mode := ui.NewMemo(func() string {
			text := query.Get()
			if text != "" && strings.IndexByte(":@#>%", text[0]) >= 0 {
				return text[:1]
			}
			return ""
		})
		var input *ui.TextInputElement
		ui.Box().Style(pickInputBox).Children(func() {
			input = ui.TextInputBase(query).Placeholder(loc.QuickPlaceholder()).InputMethod(func() bool {
				return mode.Get() != ":"
			})
			q.input = input
			ui.OnCleanup(func() { q.input = nil })
			input.OnKey(func(k ui.KeyEvent) bool {
				actions := map[string]func(){"workbench.commands": a.showCommands}
				if mode.Peek() == "" {
					actions["editor.goToLine"] = func() { a.quickMode(":") }
				}
				return !input.Composing() && a.scopedKey(k, actions)
			})
			input.Label(func() string {
				switch mode.Get() {
				case ":":
					return loc.QuickJump()
				case "@":
					return loc.QuickSearchSymbols()
				case "#":
					return loc.QuickSearchWorkspaceSymbols()
				case ">":
					return loc.QuickSearchCommands()
				case "%":
					return loc.QuickSearchContent()
				}
				return loc.QuickSearchFiles()
			}).Style(a.themeStyle(tpPickInput)).FocusRing(false).Focus()
			input.SetTextSelection(len(initial), len(initial))
		})
		checkedFiles := false
		ui.Watch(mode.Get, func(prefix, _ string) {
			if prefix == "" && !checkedFiles {
				q.loadIndex(a.root.Peek())
				checkedFiles = true
			}
		})
		ui.DynamicOn(mode.Get, func(prefix string) {
			switch prefix {
			case ":":
				a.startJump()
				a.jumpInput(query, input)
			case "@":
				a.startJump()
				a.symbolInput(query, input)
			default:
				q.cancelJump()
				input.Focus() // Closing a native preview returns focus to the editor.
				switch prefix {
				case ">":
					a.commandInput(query, input)
				case "%":
					a.textInput(query, input)
				case "#":
					a.workspaceSymbolInput(query, input)
				default:
					a.fileInput(query, input)
				}
			}
		})
	})
}

func (a *app) startJump() {
	q := &a.quick
	if q.jump.Peek() == nil {
		if d := ui.Untrack(a.current); d != nil && !ui.Untrack(d.showingPreview) {
			if d.edit != nil {
				d.edit.Run(editor.GoToLine)
			} else if d.diff != nil {
				d.diff.Run(editor.GoToLine)
			}
		}
	}
}

func (q *quickOpenState) acceptJump() {
	if g := q.jump.Peek(); g != nil && g.Text().Peek() != "" {
		q.jump.Set(nil)
		q.open.Set(false)
		g.Go()
	}
}

func (a *app) jumpInput(query *ui.Signal[string], input *ui.TextInputElement) {
	q := &a.quick
	input.OnSubmit(q.acceptJump).OnTextKey(nil)
	hint := ui.NewSignal(loc.QuickJumpNoFile())
	ui.DynamicOn(q.jump.Get, func(g *editor.GoToLineBar) {
		if g == nil {
			return
		}
		ui.Watch(query.Get, func(text, _ string) {
			target, message := lineTarget(text, g.Cursor().Line+1, g.LineCount())
			g.Text().Set(target)
			hint.Set(message)
		})
	})
	ui.Box().Style(s.Width(s.Fill), pickListPad, s.NoShrink(true)).Children(func() {
		ui.ButtonBase().KeepFocus().OnClick(q.acceptJump).Style(fixedRow, s.Height(24), s.Width(s.Fill),
			s.Justify(s.Start), s.PaddingX(8), s.Radius(3), s.FontSize(13), a.themeStyle(tpListActiveSel)).
			Children(func() { ui.Text(hint).Role(ui.RoleStatus).Style(single) })
	})
}

type fileChoice struct {
	id, hint string
	section  bool
}

// Actions have stable, non-path keys; file rows always use absolute paths.
const (
	filesAction           = "files"
	lineAction            = "line"
	symbolAction          = "symbol"
	workspaceSymbolAction = "workspaceSymbol"
	commandAction         = "command"
	textAction            = "text"
)

var quickActions = map[string]struct {
	prefix string
	label  func() string
}{
	filesAction:           {"", loc.QuickFiles},
	lineAction:            {":", loc.QuickJump},
	symbolAction:          {"@", loc.QuickSymbol},
	workspaceSymbolAction: {"#", loc.QuickWorkspaceSymbol},
	commandAction:         {">", loc.QuickCommands},
	textAction:            {"%", loc.QuickText},
}

// Only the filename participates in the search. Typing a position does
// not restart the search or change the selected result.
func splitFileQuery(query string) (string, int, int) {
	name, suffix, ok := strings.Cut(strings.TrimSpace(query), ":")
	if !ok || suffix == "" {
		return name, 0, 0
	}
	row, col, _ := strings.Cut(suffix, ":")
	n, err := strconv.Atoi(row)
	c, colErr := strconv.Atoi(col)
	if err != nil || n < 1 || col != "" && (colErr != nil || c < 1) {
		return query, 0, 0
	}
	return name, n, c
}

func (a *app) fileInput(query *ui.Signal[string], input *ui.TextInputElement) {
	q := &a.quick
	c := ui.Current()
	root := a.root.Peek()
	files := ui.NewSignalFunc([]fileChoice(nil), slices.Equal)
	selected := ui.NewSignal("")
	message := ui.NewSignal("")
	fileOnly := ui.NewSignal(false)
	var pending, submitWhenReady, navigated bool
	accept := func(id string) {
		if id == "" {
			return
		}
		if action, ok := quickActions[id]; ok {
			if id == filesAction {
				fileOnly.Set(true)
				input.Focus()
			} else {
				a.quickMode(action.prefix)
			}
			return
		}
		_, line, col := splitFileQuery(query.Peek())
		q.open.Set(false)
		a.openFileAt(id, line, col)
	}
	key := func(row fileChoice) string { return row.id }
	var list *ui.ListElement[fileChoice, string]
	input.OnSubmit(func() {
		if pending {
			submitWhenReady = true
			return
		}
		accept(selected.Peek())
	}).OnTextKey(func(k ui.TextKey) bool {
		if !pending && movePick(k, files.Peek(), key, selected, list) {
			navigated = selected.Peek() != ""
			return true
		}
		return false
	})
	list = ui.List(files, key, func(row fileChoice, r ui.ListRow) {
		r.Element().Style(a.listRowStyle(r.Selected)).OnClick(func() {
			if !pending {
				accept(row.id)
			}
		})
		if action, ok := quickActions[row.id]; ok {
			ui.Text(action.label())
			if action.prefix != "" {
				ui.Text(action.prefix).Style(s.TextColor(muted))
			}
			ui.Box().Style(flex)
			for _, key := range strings.Fields(row.hint) {
				ui.Text(key).Style(s.FontSize(11), s.Radius(3), s.Padding(1, 5), s.Background(s.Palette.SurfaceHover),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			}
			return
		}
		r.Element().Tooltip(row.id)
		if row.section {
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(1), s.Background(pickBorder))
		}
		a.fileMark(row.id)
		ui.Text(filepath.Base(row.id)).Style(single, s.MaxWidth(s.Percent(58)))
		dir := filepath.Dir(a.relative(row.id))
		if dir == "." {
			dir = ""
		}
		ui.Text(dir).Style(single, flex, s.FontSize(12), s.TextColor(muted))
		if row.hint != "" {
			ui.Text(row.hint).Style(s.FontSize(11), s.NoShrink(true))
		}
	}).Select(selected).KeepFocus().SelectionColor(s.Transparent).SelectionTextColor(ink).
		RowStyle(s.Of(pickRowLayout, s.Gap(6))).
		RowHeight(24).RowLabel(func(r fileChoice) string {
		if action, ok := quickActions[r.id]; ok {
			return action.label()
		}
		return a.relative(r.id)
	}).Label(loc.QuickResults())
	size := c.Size()
	list.ScrollbarStyle(pickScrollbar).Style(s.Width(s.Fill),
		s.When(func() bool { return len(files.Get()) > 0 }, pickListPad),
		s.Height(func() float32 {
			n := len(files.Get())
			if n == 0 {
				return 0
			}
			return min(24*float32(min(16, n))+8, max(0, size.Get().Height-pickPanelTop-80))
		}))
	ui.Show(func() bool { return message.Get() != "" }, func() {
		ui.Show(func() bool { return len(files.Get()) == 0 }, func() {
			a.pickEmptyRow(message.Get)
		}, func() {
			ui.Text(message).Role(ui.RoleStatus).Style(single, small, s.Padding(3, 10))
		})
	})
	showRows := func(rows []fileChoice) {
		files.Set(rows)
		// A refresh can promote a new exact match. Only keep a selection the
		// user made explicitly, and only while that file still exists.
		id := selected.Peek()
		if navigated && slices.ContainsFunc(rows, func(row fileChoice) bool { return row.id == id }) {
			return
		}
		navigated = false
		if len(rows) == 0 {
			selected.Set("")
			return
		}
		selected.Set(rows[0].id)
		list.ScrollTo(0, s.Start)
	}
	type request struct {
		name       string
		filesOnly  bool
		exclusions *workspace.Exclusions
	}
	ui.Watch(func() request {
		name, _, _ := splitFileQuery(query.Get())
		return request{name, fileOnly.Get(), a.prefs.searchExclusions.Get()}
	}, func(req, _ request) {
		var base []fileChoice
		if req.name == "" {
			if !req.filesOnly {
				base = append(base, fileChoice{id: filesAction, hint: a.keys.text("workbench.quickOpen")},
					fileChoice{id: commandAction, hint: a.keys.text("workbench.commands")}, fileChoice{id: textAction},
					fileChoice{id: lineAction, hint: a.keys.text("editor.goToLine")}, fileChoice{id: symbolAction},
					fileChoice{id: workspaceSymbolAction})
			}
			// Filter only the displayed workspace paths. Keep history intact
			// for a later rule change and for files opened outside the root.
			first := len(base)
			for _, path := range q.recent {
				if rel := a.relative(path); filepath.IsLocal(rel) && req.exclusions.Hidden(rel, false) {
					continue
				}
				item := fileChoice{id: path}
				if len(base) == first {
					item.hint, item.section = loc.QuickRecent(), true
				}
				base = append(base, item)
			}
		}
		message.Set("")
		submitWhenReady, navigated = false, false
		// Leave the previous list in place until its replacement arrives, but
		// never let a quick Enter or click accept a result for the old query.
		pending = len(base) == 0 && root != ""
		if req.name == "" || root == "" {
			showRows(base)
		}
		if root == "" {
			message.Set(loc.QuickNoFolder())
			return
		}
		// Index updates rerun only the current query. A queued Enter belongs
		// to the query, not to the snapshot that happened to be ready.
		ui.Watch(q.index.Get, func(index, _ quickIndexResult) {
			if index.files == nil {
				showRows(base)
				pending = len(base) == 0 && index.issue == ""
				message.Set(index.issue)
				if pending {
					message.Set(loc.QuickSearching())
				} else {
					submitWhenReady = false
				}
				return
			}
			searchQuickFiles(index.files, req.name, func(paths []string, more bool) {
				rows := q.fileRows(root, req.name, base, paths, more)
				showRows(rows)
				// Report a cached miss immediately. A refresh may still find a
				// newly created file, so keep a queued Enter until it finishes.
				pending = len(rows) == 0 && q.cancelIndex != nil
				if len(rows) == 0 {
					if !pending {
						submitWhenReady = false
					}
					message.Set(loc.QuickNoFiles())
					return
				}
				message.Set("")
				if submitWhenReady {
					accept(selected.Peek())
				}
			})
		})
	})
}

func (q *quickOpenState) fileRows(root, name string, base []fileChoice, paths []string, more bool) []fileChoice {
	rows := make([]fileChoice, len(base), len(base)+len(paths))
	copy(rows, base)
	for _, path := range paths {
		abs := filepath.Join(root, path)
		if name == "" && slices.Contains(q.recent, abs) {
			continue
		}
		item := fileChoice{id: abs}
		if len(rows) == len(base) {
			switch {
			case name == "":
				item.hint, item.section = loc.QuickWorkspaceFiles(), true
			case more:
				item.hint = loc.QuickFirstResults(strconv.Itoa(resultLimit))
			default:
				item.hint = loc.QuickResultCount(len(paths))
			}
		}
		rows = append(rows, item)
	}
	return rows
}

// A new query, switching to line mode, and closing the popup all dispose
// this watch. Stale searches must not select or open a file.
func searchQuickFiles(index *workspace.QuickIndex, name string, done func([]string, bool)) {
	// Small in-memory queries can update the list in the input frame. An
	// empty query stops after resultLimit+1 paths even on a large index.
	const inlineLimit = 10_000
	if name == "" || index.Len() <= inlineLimit {
		paths, more, _ := index.Search(context.Background(), name, resultLimit)
		done(paths, more)
		return
	}
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	go func() {
		paths, more, err := index.Search(ctx, name, resultLimit)
		if err != nil {
			return // cancelled
		}
		c.Post(func() {
			if ctx.Err() == nil {
				done(paths, more)
			}
		})
	}()
}
