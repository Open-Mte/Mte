package app

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
	"mte/internal/textfile"
)

const gitBlameDebounce = 250 * time.Millisecond

type gitBlameData struct {
	root    string
	path    string
	version uint64
	result  *gitview.BlameResult
}

type gitBlameOwner struct{}

func (a *app) bindGitBlame(d *document) {
	if d.isUntitled() || d.blame == nil {
		return
	}
	type target struct {
		ready bool
		path  string
	}
	smallFile := ui.NewMemo(func() bool {
		d.contentVersion()
		return gitview.CanCompareLines(d.buffer.Len(), d.buffer.LineCount())
	})
	ui.DynamicOn(func() target {
		if a.prefs.get(gitBlameEnabled, workspaceScope) != "true" || !smallFile.Get() || d.path == "" {
			return target{}
		}
		if enc := d.encoding.Get(); enc != textfile.UTF8 && enc != textfile.UTF8BOM {
			return target{}
		}
		return target{ready: true, path: d.path}
	}, func(t target) {
		if !t.ready {
			return
		}
		owner := &gitBlameOwner{}
		d.blameOwner = owner
		c := ui.Current()
		ui.OnCleanup(func() {
			if d.blameOwner == owner {
				d.blameOwner = nil
				d.blame.Set(nil)
				d.setBlameInlays(nil)
			}
		})

		type query struct {
			status      *gitview.Status
			version     uint64
			treeRefresh int
		}
		var cancelRun context.CancelFunc
		var cancelTimer func()
		stopPending := func() {
			if cancelTimer != nil {
				cancelTimer()
				cancelTimer = nil
			}
			if cancelRun != nil {
				cancelRun()
				cancelRun = nil
			}
		}
		ui.OnCleanup(stopPending)

		initialized := false
		ui.Watch(func() query {
			return query{a.git.Get(), d.contentVersion(), a.treeRefresh.Get()}
		}, func(q, prev query) {
			stopPending()
			start := func() {
				if d.blameOwner != owner {
					return
				}
				snap := d.buffer.Snapshot()
				ver := snap.Version()
				ctx, cancel := context.WithCancel(context.Background())
				ctx = a.gitContext(ctx)
				cancelRun = cancel
				go func() {
					repoRoot, rel, ok := gitview.BlameTarget(t.path)
					if !ok {
						if ctx.Err() != nil {
							return
						}
						c.Post(func() {
							if ctx.Err() != nil || d.blameOwner != owner || d.buffer.Version() != ver {
								return
							}
							d.blame.Set(nil)
						})
						return
					}
					res, err := gitview.Blame(gitview.AtRoot(ctx), repoRoot, rel, snapshotBytes(snap))
					if ctx.Err() != nil {
						return
					}
					c.Post(func() {
						if ctx.Err() != nil || d.blameOwner != owner || d.buffer.Version() != ver {
							return
						}
						if err != nil {
							d.blame.Set(nil)
							return
						}
						d.blame.Set(&gitBlameData{root: repoRoot, path: rel, version: ver, result: res})
					})
				}()
			}
			debounce := initialized && (q.version != prev.version || (q.treeRefresh != prev.treeRefresh && q.status == prev.status))
			initialized = true
			if debounce {
				cancelTimer = c.After(gitBlameDebounce, start)
				return
			}
			start()
		})

		var prevInlays []editor.Inlay
		ui.Effect(func() {
			data := d.blame.Get()
			ver := d.contentVersion()
			sels := d.edit.Selections()
			var inlays []editor.Inlay
			if data != nil && data.result != nil && data.version == ver && len(sels) > 0 {
				snap := d.buffer.Snapshot()
				if snap.Version() == ver {
					inlays = buildBlameInlaysWithColor(snap, sels, data.result, time.Now(), a.palette().blameInlay)
				}
			}
			if slices.Equal(prevInlays, inlays) {
				return
			}
			prevInlays = inlays
			d.setBlameInlays(inlays)
		})
	})
}

func buildBlameInlays(snap editor.Snapshot, sels []editor.Selection, result *gitview.BlameResult, now time.Time) []editor.Inlay {
	return buildBlameInlaysWithColor(snap, sels, result, now, defaultPaletteFor(mygo.ThemeSystem).blameInlay)
}

func buildBlameInlaysWithColor(snap editor.Snapshot, sels []editor.Selection, result *gitview.BlameResult, now time.Time, color s.Color) []editor.Inlay {
	if result == nil || len(sels) == 0 {
		return nil
	}
	lines := make([]int, 0, len(sels))
	for _, sel := range sels {
		lines = append(lines, snap.LineOf(sel.Head))
	}
	slices.Sort(lines)
	lines = slices.Compact(lines)

	var inlays []editor.Inlay
	for _, line := range lines {
		commit := result.CommitAt(line)
		if commit == nil {
			continue
		}
		text := formatBlameInline(commit, now)
		if text == "" {
			continue
		}
		inlays = append(inlays, editor.Inlay{
			Offset:   snap.LineEnd(line),
			Text:     text,
			Trailing: true,
			Ellipsis: "…",
			Color:    color,
		})
	}
	return inlays
}

func formatBlameStatus(c *gitview.BlameCommit, now time.Time) string {
	if c == nil {
		return ""
	}
	author := strings.TrimSpace(c.Author)
	ago := formatRelativeTime(c.Date, now)
	switch {
	case author != "" && ago != "":
		return author + " (" + ago + ")"
	case author != "":
		return author
	default:
		return ago
	}
}

func formatBlameInline(c *gitview.BlameCommit, now time.Time) string {
	if c == nil {
		return ""
	}
	subject := strings.TrimSpace(c.Subject)
	who := formatBlameStatus(c, now)
	switch {
	case subject != "" && who != "":
		return "    " + subject + ", " + who
	case subject != "":
		return "    " + subject
	case who != "":
		return "    " + who
	default:
		return ""
	}
}

func formatBlameTooltip(c *gitview.BlameCommit, now time.Time) string {
	if c == nil {
		return ""
	}
	var parts []string
	if subject := strings.TrimSpace(c.Subject); subject != "" {
		parts = append(parts, subject)
	}
	var meta []string
	if h := shortCommitHash(c.Hash); h != "" {
		meta = append(meta, h)
	}
	if who := formatBlameStatus(c, now); who != "" {
		meta = append(meta, who)
	}
	if len(meta) > 0 {
		parts = append(parts, strings.Join(meta, " · "))
	}
	return strings.Join(parts, "\n")
}

func (a *app) showBlameHover(d *document, req editor.HoverRequest) bool {
	if d == nil || d.blame == nil || d.edit == nil {
		return false
	}
	data := d.blame.Peek()
	if data == nil || data.result == nil || data.version != req.Version {
		return false
	}
	snap := d.edit.Buffer.Snapshot()
	if snap.Version() != req.Version || req.Offset < 0 || req.Offset > snap.Len() {
		return false
	}
	line := snap.LineOf(req.Offset)
	if req.Offset != snap.LineEnd(line) {
		return false
	}
	onCursorLine := false
	for _, sel := range ui.Untrack(d.edit.Selections) {
		if snap.LineOf(sel.Head) == line {
			onCursorLine = true
			break
		}
	}
	if !onCursorLine {
		return false
	}
	commit := data.result.CommitAt(line)
	if commit == nil {
		return false
	}
	hc := d.ensureHoverController()
	byPointer := hc.isPointerHover(d, req.Offset)
	d.showManagedHover(req.Offset, req.Offset, "", func() {
		a.renderBlameHover(d, commit, data.root, data.path)
	}, byPointer, true)
	return true
}

func (a *app) renderBlameHover(d *document, c *gitview.BlameCommit, root, fallbackPath string) {
	detailSig, remoteSig := a.loadCommitHoverData(root, c.Hash, "", nil)
	var viewCommit func()
	if _, _, ok := blameCommitTarget(c, fallbackPath); ok && root != "" {
		viewCommit = func() { a.openBlameCommit(c, root, fallbackPath) }
	}
	a.renderCommitHoverCardBody(commitHoverCardSpec{
		hash:   c.Hash,
		author: c.Author,
		date:   c.Date,
		title: func() string {
			return cmp.Or(strings.TrimSpace(c.Subject), loc.GitNoSubject())
		},
		detail:       detailSig,
		remote:       remoteSig,
		closeCard:    func() { d.hideManagedHover() },
		viewCommit:   viewCommit,
		openSettings: func() { a.openSettingsAt(gitBlameEnabled) },
	})
}

func blameCommitTarget(c *gitview.BlameCommit, fallbackPath string) (string, gitview.Change, bool) {
	if c == nil || c.Hash == "" {
		return "", gitview.Change{}, false
	}
	path := cmp.Or(c.Filename, fallbackPath)
	if path == "" {
		return "", gitview.Change{}, false
	}
	if c.PreviousHash == "" {
		return "", gitview.Change{Path: path, Status: "A"}, true
	}
	oldPath := c.PreviousPath
	if oldPath == path {
		oldPath = ""
	}
	return c.PreviousHash, gitview.Change{Path: path, OldPath: oldPath, Status: "M"}, true
}

func (a *app) openBlameCommit(c *gitview.BlameCommit, root, fallbackPath string) {
	if c == nil || root == "" {
		return
	}
	parent, ch, ok := blameCommitTarget(c, fallbackPath)
	if !ok {
		return
	}
	a.loadDiff(&document{
		change: ch,
		commit: &gitview.Commit{
			Hash:    c.Hash,
			Subject: c.Subject,
			Author:  c.Author,
			Date:    c.Date,
		},
		parent:   parent,
		repoRoot: root,
	})
}

func (a *app) statusBlame(d *document) {
	if d == nil || d.blame == nil || d.edit == nil {
		return
	}
	type statusCommit struct {
		commit *gitview.BlameCommit
		root   string
		path   string
	}
	current := ui.NewMemo(func() statusCommit {
		data := d.blame.Get()
		ver := d.contentVersion()
		if data == nil || data.result == nil || data.version != ver {
			return statusCommit{}
		}
		c := data.result.CommitAt(d.edit.CursorPos().Line)
		if c == nil {
			return statusCommit{}
		}
		return statusCommit{commit: c, root: data.root, path: data.path}
	})
	currentKey := ui.NewMemo(func() string {
		sc := current.Get()
		if sc.commit == nil {
			return ""
		}
		return sc.root + ":" + sc.commit.Hash
	})
	ui.Show(func() bool { return currentKey.Get() != "" }, func() {
		open := ui.NewSignal(false)
		var cancelPrefetch func()
		stopPrefetch := func() {
			if cancelPrefetch != nil {
				cancelPrefetch()
				cancelPrefetch = nil
			}
		}
		ui.OnCleanup(stopPrefetch)
		ui.Watch(currentKey.Get, func(_, _ string) {
			stopPrefetch()
			open.Set(false)
		})
		btn := ui.ButtonBase().Style(a.themeStyle(tpStatusAction), s.NoShrink(false), s.MinWidth(0), s.MaxWidth(220)).
			Label(func() string { return formatBlameStatus(current.Get().commit, time.Now()) }).
			KeepFocus().
			OnHover(func(in bool) {
				stopPrefetch()
				if !in {
					return
				}
				c := ui.Current()
				cancelPrefetch = c.After(timelineHoverPrefetchDelay, func() {
					cancelPrefetch = nil
					if sc := current.Peek(); sc.commit != nil {
						a.prefetchCommitHoverData(sc.root, sc.commit.Hash, "")
					}
				})
			}).
			OnClick(func() {
				open.Set(false)
				sc := current.Peek()
				if sc.commit != nil {
					a.openBlameCommit(sc.commit, sc.root, sc.path)
				}
			}).Children(func() {
			icon(gitCommitIcon, 13)
			ui.Text(func() string { return formatBlameStatus(current.Get().commit, time.Now()) }).Style(single)
		})
		ui.PreviewCardBase(btn, func(panel ui.Element) {
			sc := current.Peek()
			if sc.commit == nil {
				panel.Hidden(true)
				return
			}
			c := sc.commit
			detailSig, remoteSig := a.loadCommitHoverData(sc.root, c.Hash, "", nil)
			renderCommitHoverCardPanel(panel, btn, func() {
				a.renderCommitHoverCardBody(commitHoverCardSpec{
					hash:   c.Hash,
					author: c.Author,
					date:   c.Date,
					title: func() string {
						return cmp.Or(strings.TrimSpace(c.Subject), loc.GitNoSubject())
					},
					detail:       detailSig,
					remote:       remoteSig,
					closeCard:    func() { open.Set(false) },
					openSettings: func() { a.openSettingsAt(gitBlameEnabled) },
				})
			})
		}, ui.PreviewCardOptions{
			Placement:  ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 0},
			Delay:      timelineHoverDelay,
			CloseDelay: timelineHoverCloseDelay,
			Open:       open,
		})
	})
}
