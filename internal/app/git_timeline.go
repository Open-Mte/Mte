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

type commitDetailKey struct {
	root, hash, parent string
}

type timelineCommitDetail struct {
	loaded  bool
	ok      bool
	details gitview.CommitDetails
}

type commitCardCache struct {
	details       map[commitDetailKey]timelineCommitDetail
	detailInFly   map[commitDetailKey]bool
	detailWaiters map[commitDetailKey][]func(timelineCommitDetail)
	remotes       map[string][]gitview.Remote
	remoteInFly   map[string]bool
	remoteWaiters map[string][]func([]gitview.Remote)
}

func (c *commitCardCache) detail(key commitDetailKey) timelineCommitDetail {
	if c.details == nil {
		return timelineCommitDetail{}
	}
	return c.details[key]
}

const (
	commitDetailCacheMax = 64
	commitRemoteCacheMax = 8
	commitBodyCacheMax   = 4 << 10
)

func (c *commitCardCache) cacheDetail(key commitDetailKey, detail timelineCommitDetail) {
	if c.details == nil {
		c.details = make(map[commitDetailKey]timelineCommitDetail)
	}
	if len(c.details) >= commitDetailCacheMax {
		clear(c.details)
	}
	if len(detail.details.Body) > commitBodyCacheMax {
		cut := commitBodyCacheMax
		for cut > 0 && (detail.details.Body[cut]&0xc0) == 0x80 {
			cut--
		}
		detail.details.Body = detail.details.Body[:cut] + "…"
	}
	c.details[key] = detail
}

func (c *commitCardCache) finishDetail(key commitDetailKey, detail timelineCommitDetail) {
	delete(c.detailInFly, key)
	if detail.ok {
		c.cacheDetail(key, detail)
	}
	waiters := c.detailWaiters[key]
	delete(c.detailWaiters, key)
	for _, fn := range waiters {
		fn(detail)
	}
}

func (c *commitCardCache) addDetailWaiter(key commitDetailKey, fn func(timelineCommitDetail)) {
	if c.detailWaiters == nil {
		c.detailWaiters = make(map[commitDetailKey][]func(timelineCommitDetail))
	}
	c.detailWaiters[key] = append(c.detailWaiters[key], fn)
}

func (c *commitCardCache) remotesFor(root string) ([]gitview.Remote, bool) {
	if c.remotes == nil {
		return nil, false
	}
	remotes, ok := c.remotes[root]
	return remotes, ok
}

func (c *commitCardCache) cacheRemotes(root string, remotes []gitview.Remote) {
	if c.remotes == nil {
		c.remotes = make(map[string][]gitview.Remote)
	}
	if len(c.remotes) >= commitRemoteCacheMax {
		clear(c.remotes)
	}
	c.remotes[root] = remotes
}

func (c *commitCardCache) finishRemotes(root string, remotes []gitview.Remote, ok bool) {
	delete(c.remoteInFly, root)
	if ok {
		c.cacheRemotes(root, remotes)
	}
	waiters := c.remoteWaiters[root]
	delete(c.remoteWaiters, root)
	if ok {
		for _, fn := range waiters {
			fn(remotes)
		}
	}
}

func (c *commitCardCache) addRemoteWaiter(root string, fn func([]gitview.Remote)) {
	if c.remoteWaiters == nil {
		c.remoteWaiters = make(map[string][]func([]gitview.Remote))
	}
	c.remoteWaiters[root] = append(c.remoteWaiters[root], fn)
}

func (c *commitCardCache) invalidateRemotes(root string) {
	if c.remotes == nil {
		return
	}
	delete(c.remotes, root)
}

type timelineHoverTarget struct {
	node       *timelineNode
	el         ui.Element
	place      ui.Placement
	pointerX   float32
	hasPointer bool
}

type gitTimeline struct {
	app               *app
	status            func() *gitview.Status
	statusPeek        func() *gitview.Status
	root              string
	limit             *ui.Signal[int]
	rows              *ui.Signal[[]*timelineNode]
	selected          *ui.Signal[string]
	message           *ui.Signal[func() string]
	expanded          *ui.Set[string]
	tree              *ui.TreeElement[*timelineNode, string]
	hoverPlace        *ui.Memo[ui.Placement]
	hovered           *ui.Signal[timelineHoverTarget]
	hoverRowNode      *timelineNode
	hoverRowEl        ui.Element
	hoverPointerX     float32
	hoverPointerValid bool
	hoverInCard       bool
	hoverPrefetchStop func()
	hoverOpenStop     func()
	hoverCloseStop    func()
	hoverFollowStop   func()
	more              bool
	loadedLimit       int
}

func (a *app) newTimeline() *gitTimeline {
	return &gitTimeline{app: a, status: a.git.Get, statusPeek: a.git.Peek, root: a.gitRoot(), limit: ui.NewSignal(historyPage),
		rows: ui.NewSignalFunc([]*timelineNode{}, nil), selected: ui.NewSignal(""), message: ui.NewSignalFunc[func() string](nil, nil),
		expanded: ui.NewSet[string](), hovered: ui.NewSignal(timelineHoverTarget{})}
}

func (t *gitTimeline) cancelHoverTimers() {
	if t.hoverPrefetchStop != nil {
		t.hoverPrefetchStop()
		t.hoverPrefetchStop = nil
	}
	if t.hoverOpenStop != nil {
		t.hoverOpenStop()
		t.hoverOpenStop = nil
	}
	if t.hoverCloseStop != nil {
		t.hoverCloseStop()
		t.hoverCloseStop = nil
	}
	if t.hoverFollowStop != nil {
		t.hoverFollowStop()
		t.hoverFollowStop = nil
	}
}

func (t *gitTimeline) closeHover() {
	t.cancelHoverTimers()
	t.hoverRowNode = nil
	t.hoverRowEl = ui.Element{}
	t.hoverInCard = false
	if t.hovered != nil && t.hovered.Peek().node != nil {
		t.hovered.Set(timelineHoverTarget{})
	}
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
					t.closeHover()
					clear(t.app.commitCards.details)
					t.app.commitCards.invalidateRemotes(q.root)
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
