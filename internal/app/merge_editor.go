package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/textfile"
)

// Only the two inputs and optional ancestor are snapshots. Result is the
// file's live editor, so manual edits, split views, undo, and crash recovery
// never diverge from the document the user will actually stage.
type mergeEditor struct {
	root                    string
	change                  gitview.Change
	inputs                  *gitview.MergeInputs
	incoming, current, base *editor.State
	showBase                *ui.Signal[bool]
	checking                *ui.Signal[bool]
	manual                  *ui.Signal[bool]
	g                       *gitEditor
	left, right, result     ui.Element
}

func (a *app) openMerge(ch gitview.Change) {
	root := a.gitRoot()
	if root == "" || ch.Status != "U" || ch.Staged || a.scm.running.Peek() != "" || a.files.busy {
		return
	}
	workspace := a.root.Peek()
	m := &mergeEditor{root: root, change: ch, showBase: ui.NewSignal(false), checking: ui.NewSignal(false)}
	a.load(func(ctx context.Context) (*document, error) {
		ctx = a.gitContext(ctx)
		if root != workspace {
			ctx = gitview.AtRoot(ctx)
		}
		if err := checkGitTarget(ctx, workspace, root); err != nil {
			return nil, err
		}
		inputs, err := gitview.ReadMergeInputs(ctx, root, ch.Path)
		if err != nil {
			return nil, err
		}
		m.inputs = inputs
		return nil, nil
	}, func(_ *document, err error) {
		if root != a.gitRoot() || workspace != a.root.Peek() {
			return
		}
		if err != nil {
			ui.Current().Toast(err.Error())
			return
		}
		a.showFile(filepath.Join(root, ch.Path), fileOpen{pos: filePosition{line: 1}, merge: m})
	})
}

func (m *mergeEditor) mount(a *app, group *editorGroup, d *document) {
	g := &gitEditor{a: a, doc: d, root: m.root, change: m.change, preview: ui.NewSignal[*gitPeek](nil)}
	d.gitEdit, m.g = g, g
	m.manual = ui.NewSignal(false)
	ui.OnCleanup(func() {
		if d.gitEdit == g {
			d.gitEdit = nil
		}
		if m.g == g {
			m.g = nil
		}
	})
	g.watchConflicts()
	input := func(label, text string) *editor.State {
		b := editor.NewBuffer(text)
		b.SetLanguage(d.language.Peek())
		st := a.textEditor(d.path, b)
		st.ReadOnly, st.Label, st.Font, st.TabSize = true, label, d.edit.Font, d.edit.TabSize
		st.NoActiveLine = true
		st.Bindings = a.keys.editorKeys.text
		return st
	}
	m.incoming = input(loc.GitTheirs(), m.inputs.Incoming)
	m.current = input(loc.GitOurs(), m.inputs.Current)
	if m.inputs.HasBase {
		m.base = input(loc.MergeBase(), m.inputs.Base)
		m.incoming.DiffBase, m.current.DiffBase = m.base.Buffer, m.base.Buffer
	}
	m.toolbar()
	inputs := func() {
		ui.SplitPercent(ui.NewSignal[float32](50), func() {
			m.left = m.input(m.incoming, loc.GitAcceptIncoming(), keepIncoming, blue)
		}, func() {
			m.right = m.input(m.current, loc.GitAcceptCurrent(), keepCurrent, green)
		}).Reset(50).Gap(1).Style(fill, s.Background(line))
	}
	top := func() {
		ui.Column().Style(fill, s.Background(canvas)).Children(func() {
			inputs()
			if m.base != nil {
				ui.Show(m.showBase.Get, func() {
					ui.Column().Style(fill, s.Height(0)).Children(func() {
						ui.Text(loc.MergeBase()).Style(single, small, s.Padding(5, 10), s.Background(panelBG))
						editor.View(m.base).OnKey(m.key).Style(fill, s.Height(0))
					})
				})
			}
		})
	}
	result := func() {
		ui.Row().Style(fixedRow, s.Height(30), s.PaddingX(10), s.Gap(6), s.Background(panelBG), settingsRule).Children(func() {
			ui.Text(loc.MergeResult()).Style(single, s.FontWeight(s.Semibold))
			ui.Text(d.title()).Style(small, flex, single)
			gitTextButton(loc.GitAcceptBoth(), func() { m.accept(keepBoth) }).Disabled(m.noChoice)
		})
		m.result = editor.View(d.edit).OnKey(m.key).Style(fill, s.Height(0))
		group.editor = m.result
		a.watchEditorBlur(m.result, d)
		if a.tabs.active.Peek() == group {
			m.result.Focus()
		}
	}
	ui.SplitVerticalPercent(ui.NewSignal[float32](48), top, result).Reset(48).Gap(1).Style(fill, s.Height(0), s.Background(line))
	// Only reposition the inputs when the active conflict changes, not
	// when the user scrolls or moves within the same conflict.
	first := true
	ui.Watch(m.active, func(h activeConflict, _ activeConflict) {
		if h.scan == nil {
			return
		}
		if h.index < 0 {
			m.manual.Set(false)
			for _, st := range []*editor.State{m.incoming, m.current, m.base} {
				if st != nil {
					st.LineBackgrounds = nil
					st.Refresh()
				}
			}
			return
		}
		r := h.scan.regions[h.index]
		if first && d.edit.Cursor() == 0 {
			d.edit.GoTo(editor.Pos{Line: r.Start})
		}
		first = false
		incoming := highlightMergeInput(m.incoming, m.inputs.Incoming, h.scan.snapshot, r.Divider+1, r.End, themed("#e0edff", "#1b3554"))
		current := highlightMergeInput(m.current, m.inputs.Current, h.scan.snapshot, r.Start+1, r.CurrentEnd(), themed("#d6f3eb", "#163d35"))
		m.manual.Set(!incoming || !current)
		if m.base != nil {
			if r.Base >= 0 {
				highlightMergeInput(m.base, m.inputs.Base, h.scan.snapshot, r.Base+1, r.Divider, hover)
			} else {
				m.base.GoTo(editor.Pos{Line: min(r.Start, m.base.Buffer.LineCount()-1)})
			}
		}
	})
}

// A conflict can occur several times in the file. The same byte offset
// is not meaningful across Git stages, so locate the nearest matching run.
func highlightMergeInput(st *editor.State, text string, snap editor.Snapshot, start, end int, color s.Color) bool {
	fragment := strings.TrimSuffix(lineRange(snap, start, end), "\n")
	source := st.Buffer.Snapshot()
	line := min(start, source.LineCount()-1)
	st.LineBackgrounds = nil
	if start < end {
		best := source.Len() + 1
		for pos := 0; pos <= len(text); {
			at := strings.Index(text[pos:], fragment)
			if at < 0 {
				break
			}
			at += pos
			after := at + len(fragment)
			if (at == 0 || text[at-1] == '\n') && (after == len(text) || text[after] == '\n') {
				n := source.LineOf(at)
				if distance := max(n-start, start-n); distance < best {
					best, line = distance, n
				}
				if n >= start {
					break
				}
			}
			pos = at + 1
		}
		if best <= source.Len() {
			st.LineBackgrounds = []editor.LineBackground{{First: line, Last: line + end - start - 1, Color: color}}
		}
	}
	st.Refresh()
	st.GoTo(editor.Pos{Line: line})
	return start == end || len(st.LineBackgrounds) > 0
}

type activeConflict struct {
	scan  *conflictScan
	index int
}

func (m *mergeEditor) active() activeConflict {
	r := m.g.conflicts.Get()
	if r == nil || len(r.regions) == 0 {
		return activeConflict{r, -1}
	}
	line := m.g.doc.edit.CursorPos().Line
	i, _ := slices.BinarySearchFunc(r.regions, line, func(h gitview.Conflict, l int) int { return h.End - l })
	return activeConflict{r, min(i, len(r.regions)-1)}
}

func (m *mergeEditor) noChoice() bool {
	g := m.g
	return g == nil || m.active().index < 0 || m.manual.Get() || g.doc.saving.Get() || g.a.scm.busy() || m.checking.Get()
}

func (m *mergeEditor) accept(choice conflictChoice) {
	if m.g == nil || m.noChoice() {
		return
	}
	h := m.active()
	m.g.resolveConflict(h.scan.snapshot, h.scan.regions[h.index], choice)
	m.result.Focus()
}

func (m *mergeEditor) navigate(dir int) {
	if m.g == nil {
		return
	}
	h := m.active()
	if h.index < 0 {
		return
	}
	n := len(h.scan.regions)
	target := h.scan.regions[(h.index+dir+n)%n]
	m.g.doc.edit.GoTo(editor.Pos{Line: target.Start})
	m.result.Focus()
}

func (m *mergeEditor) toolbar() {
	g := m.g
	ui.Row().Style(fixedRow, s.Height(36), s.PaddingX(8), s.Gap(5), s.Background(panelBG), settingsRule).Children(func() {
		icon(gitIcon, 15).Style(s.TextColor(amber))
		ui.Text(func() string {
			h := m.active()
			if h.scan == nil {
				return loc.FilesLoading()
			}
			if h.scan.large {
				return loc.GitConflictManual()
			}
			if h.scan.broken {
				return loc.GitCheckMarkers()
			}
			if h.index < 0 {
				return loc.MergeResolved()
			}
			if m.manual.Get() {
				return loc.MergeManual()
			}
			return loc.MergeStatus(strconv.Itoa(h.index+1), strconv.Itoa(len(h.scan.regions)))
		}).Style(single, flex, small).Tooltip(g.doc.path)
		none := func() bool { return m.active().index < 0 }
		iconButton(navBackIcon, loc.GitPreviousConflict(), func() { m.navigate(-1) }).Disabled(none)
		iconButton(navForwardIcon, loc.GitNextConflict(), func() { m.navigate(1) }).Disabled(none)
		if m.base != nil {
			ui.DynamicOn(m.showBase.Get, func(shown bool) {
				label := loc.MergeShowBase()
				if shown {
					label = loc.MergeHideBase()
				}
				gitTextButton(label, func() { m.showBase.Set(!shown) })
			})
		}
		ui.Button(loc.MergeComplete()).Style(s.Height(26), s.FontSize(12)).Tooltip(g.a.keys.hint(loc.MergeComplete(), mergeCompleteID)).OnClick(m.complete).Disabled(m.blocked)
	})
}

func (m *mergeEditor) input(st *editor.State, label string, choice conflictChoice, color s.Color) ui.Element {
	ui.Row().Style(fixedRow, s.Height(30), s.PaddingX(10), s.Gap(6), s.Background(panelBG), settingsRule).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(color), s.NoShrink(true))
		ui.Text(st.Label).Style(single, flex, s.FontWeight(s.Semibold))
		gitTextButton(label, func() { m.accept(choice) }).Disabled(m.noChoice)
	})
	return editor.View(st).OnKey(m.key).Style(fill, s.Height(0))
}

func (m *mergeEditor) blocked() bool {
	g := m.g
	r := g.conflicts.Get()
	return r == nil || r.broken || r.large || len(r.regions) > 0 || g.doc.saving.Get() || g.a.scm.busy() || m.checking.Get()
}

// Complete Merge is explicit permission to stage just this resolution.
// Revalidate before saving and again before git add. A save callback is
// delivered only when this very buffer revision was written successfully.
func (m *mergeEditor) complete() {
	g := m.g
	if g == nil || m.blocked() {
		return
	}
	a, d, c := g.a, g.doc, ui.Current()
	if a.current() != d || a.gitRoot() != m.root || d.edit.ReadOnly || a.files.busy || composingText(a.tabs.viewsOf(d)) ||
		!pathutil.Same(d.path, filepath.Join(m.root, m.change.Path)) ||
		g.conflicts.Peek().snapshot.Version() != d.buffer.Version() {
		return
	}
	rev, file := revision(d), d.file
	sum := file.Fingerprint()
	m.checking.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := m.inputs.Check(ctx, m.root, m.change.Path, sum)
		c.Post(func() {
			m.checking.Set(false)
			if m.g != g || a.current() != d || m.root != a.gitRoot() || m.blocked() || d.file != file || revision(d) != rev || a.files.busy || composingText(a.tabs.viewsOf(d)) {
				return
			}
			if err != nil {
				if errors.Is(err, textfile.ErrChanged) {
					a.saveConflict(d)
				} else {
					c.Toast(err.Error())
				}
				return
			}
			stage := func() {
				if m.root != a.gitRoot() || d.merge.Peek() != m || d.file != file || d.modified() || d.saving.Peek() || revision(d) != rev {
					return
				}
				saved := file.Fingerprint()
				a.runGit(loc.MergeComplete(), false, func(ctx context.Context, root string) error {
					return m.inputs.StageResult(ctx, root, m.change, saved)
				}, func() {
					if d.merge.Peek() == m {
						d.merge.Set(nil)
					}
				})
			}
			if d.modified() {
				a.save(d, stage)
			} else {
				stage()
			}
		})
	}()
}
