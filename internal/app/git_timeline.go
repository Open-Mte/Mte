package app

import (
	"context"
	"path"
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

const historyPage = 100

type timelineKind int

const (
	commitRow timelineKind = iota
	folderRow
	fileRow
	noteRow
	moreRow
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
	app      *app
	root     string
	rootOnly bool
	limit    *ui.Signal[int]
	rows     *ui.Signal[[]*timelineNode]
	selected *ui.Signal[string]
	message  *ui.Signal[func() string]
	expanded *ui.Set[string]
	tree     *ui.TreeElement[*timelineNode, string]
}

func (a *app) newTimeline() *gitTimeline {
	return &gitTimeline{app: a, root: a.gitRoot(), rootOnly: a.gitRoot() != a.root.Peek(), limit: ui.NewSignal(historyPage),
		rows: ui.NewSignalFunc([]*timelineNode{}, nil), selected: ui.NewSignal(""), message: ui.NewSignalFunc[func() string](nil, nil),
		expanded: ui.NewSet[string]()}
}

func (t *gitTimeline) watch() {
	scope := context.Background()
	if t.rootOnly {
		scope = gitview.AtRoot(scope)
	}
	type query struct {
		status *gitview.Status
		all    bool
		limit  int
	}
	c := ui.Current()
	ui.Watch(func() query {
		return query{t.app.git.Get(), t.app.scm.allBranches.Get(), t.limit.Get()}
	}, func(q, prev query) {
		if q.status == nil {
			return
		}
		if q.all != prev.all && prev.status != nil {
			t.rows.Set(nil)
			t.expanded.Clear()
			t.selected.Set("")
		}
		if len(t.rows.Peek()) == 0 {
			t.message.Set(loc.GitReadingHistory)
		}
		ctx, cancel := context.WithCancel(scope)
		ctx = t.app.gitContext(ctx)
		ui.OnCleanup(cancel)
		go func() {
			commits, more, err := gitview.History(ctx, t.root, q.all, q.limit)
			if ctx.Err() != nil {
				return
			}
			graph := buildGitGraph(commits)
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				switch {
				case err != nil:
					t.message.Set(func() string { return loc.GitHistoryFailed(err.Error()) })
				case len(commits) == 0:
					t.message.Set(loc.GitNoCommits)
				default:
					t.message.Set(nil)
				}
				t.update(commits, graph, more)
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
				files, err := gitview.CommitFiles(ctx, t.root, row.key, row.parent)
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
					if ctx.Err() != nil {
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
	prior := make(map[string]*timelineNode)
	for _, n := range t.rows.Peek() {
		prior[n.key] = n
	}
	rows := make([]*timelineNode, 0, len(commits)+1)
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
	if more {
		rows = append(rows, &timelineNode{kind: moreRow, key: "more", notice: loc.GitLoadMoreRow})
	}
	t.rows.Set(rows)
}

func (t *gitTimeline) compareParent(n *timelineNode, parent string) {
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
