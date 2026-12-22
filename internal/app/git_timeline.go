package app

import (
	"context"
	"path"
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

const (
	historyPage    = 100
	historyNearEnd = 10
)

type timelineKind int

const (
	commitRow timelineKind = iota
	folderRow
	fileRow
	noteRow
)

// A comparison always names two immutable revisions. Only the root commit
// has no parent. All its child rows carry the same outgoing graph lanes.
type timelineRevision struct {
	commit *gitview.Commit
	parent string
	graph  *gitGraphRow
}

type timelineNode struct {
	*timelineRevision
	kind       timelineKind
	key, label string
	notice     func() string
	change     gitview.Change
	folders    []*timelineNode
	files      *ui.Signal[[]*timelineNode] // filled lazily for expanded commits
}

// Keep subjects and paths verbatim. Resolve notices in the current language
// even for rows retained across many history refreshes.
func (n *timelineNode) title() string {
	if n.notice != nil {
		return n.notice()
	}
	if n.kind == commitRow && n.label == "" {
		return loc.GitNoSubject()
	}
	return n.label
}

func (n *timelineNode) children() []*timelineNode {
	if n.kind == commitRow {
		return n.files.Get()
	}
	return n.folders
}

func newCommitRow(rev *timelineRevision) *timelineNode {
	c := rev.commit
	loading := &timelineNode{timelineRevision: rev, key: c.Hash + ":loading", kind: noteRow, notice: loc.GitReadingChanges}
	return &timelineNode{timelineRevision: rev, key: c.Hash, kind: commitRow,
		label: c.Subject, files: ui.NewSignalFunc([]*timelineNode{loading}, nil)}
}

func commitTree(rev *timelineRevision, changes []gitview.Change) ([]*timelineNode, []string) {
	var expand []string
	prefix := rev.commit.Hash + "/"
	rows := gitFileTree(changes, func(dir, label string, children []*timelineNode) *timelineNode {
		key := prefix + dir + "/"
		expand = append(expand, key)
		return &timelineNode{timelineRevision: rev, kind: folderRow, key: key, label: label,
			change: gitview.Change{Path: dir}, folders: children}
	}, func(ch gitview.Change) *timelineNode {
		return &timelineNode{timelineRevision: rev, kind: fileRow, key: prefix + ch.Path, label: path.Base(ch.Path), change: ch}
	})
	return rows, expand
}

type gitTimeline struct {
	app         *app
	status      func() *gitview.Status
	statusPeek  func() *gitview.Status
	root        string
	limit       *ui.Signal[int]
	rows        *ui.Signal[[]*timelineNode]
	selected    *ui.Signal[string]
	message     *ui.Signal[func() string]
	expanded    *ui.Set[string]
	tree        *ui.TreeElement[*timelineNode, string]
	more        bool
	loadedLimit int
}

func (a *app) newTimeline() *gitTimeline {
	return &gitTimeline{app: a, status: a.git.Get, statusPeek: a.git.Peek, root: a.gitRoot(), limit: ui.NewSignal(historyPage),
		rows: ui.NewSignalFunc([]*timelineNode{}, nil), selected: ui.NewSignal(""), message: ui.NewSignalFunc[func() string](nil, nil),
		expanded: ui.NewSet[string]()}
}

func (t *gitTimeline) watch() {
	type query struct {
		root   string
		status *gitview.Status
		all    bool
		limit  int
	}
	c := ui.Current()
	ui.Watch(func() query {
		return query{t.app.activeGitRoot(), t.app.git.Get(), t.app.scm.allBranches.Get(), t.limit.Get()}
	}, func(q, prev query) {
		if q.root != prev.root && prev.root != "" {
			// Reset pagination for the newly selected repository while keeping
			// the current rows on screen until its history arrives.
			t.more = false
			t.loadedLimit = 0
			if q.limit != historyPage {
				t.limit.Set(historyPage)
				return
			}
		}
		if q.status == nil {
			t.more = false
			t.loadedLimit = 0
			return
		}
		if q.all != prev.all && prev.status != nil && q.root == t.root {
			t.rows.Set(nil)
			t.expanded.Clear()
			t.selected.Set("")
			t.more = false
			t.loadedLimit = 0
		}
		if len(t.rows.Peek()) == 0 && t.message.Peek() == nil {
			t.message.Set(loc.GitReadingHistory)
		}
		scope := context.Background()
		if q.root != t.app.root.Peek() {
			scope = gitview.AtRoot(scope)
		}
		ctx, cancel := context.WithCancel(scope)
		ctx = t.app.gitContext(ctx)
		ui.OnCleanup(cancel)
		go func() {
			commits, more, err := gitview.History(ctx, q.root, q.all, q.limit)
			if ctx.Err() != nil {
				return
			}
			graph := buildGitGraph(commits)
			c.Post(func() {
				if ctx.Err() != nil || q.root != t.app.gitRoot() {
					return
				}
				switched := q.root != t.root
				t.root = q.root
				t.loadedLimit = q.limit
				if switched {
					t.expanded.Clear()
					t.selected.Set("")
				}
				switch {
				case err != nil:
					t.message.Set(func() string { return loc.GitHistoryFailed(err.Error()) })
				case len(commits) == 0:
					t.message.Set(loc.GitNoCommits)
				default:
					t.message.Set(nil)
				}
				t.apply(commits, graph, more, !switched)
				if switched && len(commits) > 0 && t.tree != nil {
					t.tree.ScrollTo(0, s.Start)
				}
			})
		}()
	})

	// Observe expansion rather than clicks, so keyboard navigation, disclosure
	// actions and mouse clicks all fetch the same set of commits.
	ui.WatchFunc(func() []*timelineNode {
		var open []*timelineNode
		for _, row := range t.rows.Get() {
			if row.kind == commitRow && t.expanded.Has(row.key) {
				open = append(open, row)
			}
		}
		return open
	}, func(open, _ []*timelineNode) {
		root := t.root
		if root == "" || root != t.app.gitRoot() {
			return
		}
		scope := context.Background()
		if root != t.app.root.Peek() {
			scope = gitview.AtRoot(scope)
		}
		ctx, cancel := context.WithCancel(scope)
		ctx = t.app.gitContext(ctx)
		ui.OnCleanup(cancel)
		var pending []*timelineNode
		for _, row := range open {
			if row.files.Peek()[0].kind == noteRow {
				pending = append(pending, row)
			}
		}
		if len(pending) == 0 {
			return
		}
		go func() {
			for _, row := range pending {
				files, err := gitview.CommitFiles(ctx, root, row.key, row.parent)
				if ctx.Err() != nil {
					return
				}
				nodes, expand := commitTree(row.timelineRevision, files)
				if len(nodes) == 0 {
					notice := loc.GitNoCommitFiles
					if err != nil {
						notice = func() string { return loc.GitCommitFilesFailed(err.Error()) }
					}
					nodes = []*timelineNode{{timelineRevision: row.timelineRevision, kind: noteRow, key: row.key + ":info", notice: notice}}
				}
				c.Post(func() {
					if ctx.Err() != nil || root != t.root {
						return
					}
					for _, key := range expand {
						t.expanded.Add(key)
					}
					row.files.Set(nodes)
				})
			}
		}()
	}, slices.Equal)
}

// Reuse unchanged rows and their file trees across status refreshes and
// pagination, so a save does not collapse the comparison being read.
func (t *gitTimeline) update(commits []gitview.Commit, graph []gitGraphRow, more bool) {
	t.apply(commits, graph, more, true)
}

func (t *gitTimeline) apply(commits []gitview.Commit, graph []gitGraphRow, more, reuse bool) {
	t.more = more
	var prior map[string]*timelineNode
	if reuse {
		prior = make(map[string]*timelineNode)
		for _, n := range t.rows.Peek() {
			prior[n.key] = n
		}
	}
	rows := make([]*timelineNode, 0, len(commits))
	for i := range commits {
		c := &commits[i]
		rev := &timelineRevision{commit: c, graph: &graph[i]}
		if len(c.Parents) != 0 {
			rev.parent = c.Parents[0]
		}
		if old := prior[c.Hash]; old != nil {
			if slices.Contains(c.Parents, old.parent) {
				rev.parent = old.parent
			}
			if reflect.DeepEqual(old.timelineRevision, rev) {
				rows = append(rows, old)
				continue
			}
		}
		rows = append(rows, newCommitRow(rev))
	}
	t.rows.Set(rows)
}

func (t *gitTimeline) compareParent(n *timelineNode, parent string) {
	if t.root != t.app.gitRoot() {
		return
	}
	rows := slices.Clone(t.rows.Peek())
	for i, row := range rows {
		if row.key == n.key {
			if parent != row.parent {
				rev := *row.timelineRevision
				rev.parent = parent
				rows[i] = newCommitRow(&rev)
				t.rows.Set(rows)
			}
			t.selected.Set(n.key)
			t.expanded.Add(n.key)
			return
		}
	}
}
