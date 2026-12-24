package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/gitview"
	"mte/internal/loc"
)

func TestGitBlameInlineMultiCursorUncommittedStatusAndHover(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "notes.txt", "alpha\nbeta\ngamma\n")
	git("add", "notes.txt")
	git("commit", "-m", "feat: add alpha and gamma")

	write(t, root, "notes.txt", "alpha\nbeta changed\ngamma\n")
	git("add", "notes.txt")
	git("commit", "-m", "fix: update beta")

	// Modify line 3 in the working tree without committing it.
	write(t, root, "notes.txt", "alpha\nbeta changed\ngamma draft\n")

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return a.git.Peek() != nil && tt.HasExactText("notes.txt") })
	click(t, tt, "notes.txt")
	until(t, tt, func() bool {
		d := a.current()
		return d != nil && d.blame != nil && d.blame.Peek() != nil
	})
	tt.Frame()

	d := a.current()
	st := d.edit
	snap := d.buffer.Snapshot()

	// Default preference must be enabled.
	if a.prefs.get(gitBlameEnabled, workspaceScope) != "true" {
		t.Fatalf("gitBlameEnabled default = %q, want true", a.prefs.get(gitBlameEnabled, workspaceScope))
	}

	// Single cursor on committed line 0 -> status bar shows author + relative time.
	st.Select(0, 0)
	tt.Frame()
	if !tt.HasText("MTE Test (") {
		t.Fatalf("expected status bar blame on committed line 0")
	}

	// Verify inline inlay formatting for multi-cursor across committed + uncommitted lines.
	sels := []editor.Selection{
		{Anchor: snap.LineStart(0), Head: snap.LineStart(0)},
		{Anchor: snap.LineStart(1), Head: snap.LineStart(1)},
		{Anchor: snap.LineStart(2), Head: snap.LineStart(2)}, // uncommitted
	}
	inlays := buildBlameInlays(snap, sels, d.blame.Peek().result, time.Now())
	if len(inlays) != 2 {
		t.Fatalf("got %d inlays for 2 committed + 1 uncommitted cursor lines, want 2: %#v", len(inlays), inlays)
	}
	if inlays[0].Offset != snap.LineEnd(0) || !inlays[0].Trailing || inlays[0].Ellipsis != "…" ||
		!strings.Contains(inlays[0].Text, "feat: add alpha and gamma, MTE Test (") {
		t.Fatalf("unexpected line 0 inlay: %#v", inlays[0])
	}
	if inlays[1].Offset != snap.LineEnd(1) || !inlays[1].Trailing ||
		!strings.Contains(inlays[1].Text, "fix: update beta, MTE Test (") {
		t.Fatalf("unexpected line 1 inlay: %#v", inlays[1])
	}

	// Moving cursor to uncommitted line 2 hides status bar blame.
	st.Select(snap.LineStart(2), snap.LineStart(2))
	tt.Frame()
	if tt.HasText("MTE Test (") {
		t.Fatalf("uncommitted line should not show status bar blame")
	}

	// Hovering over the trailing blame on committed line 1 shows full commit details.
	st.Select(snap.LineStart(1), snap.LineStart(1))
	tt.Frame()
	if st.OnHover == nil {
		t.Fatal("expected st.OnHover to be registered when git blame is enabled")
	}
	st.OnHover(editor.HoverRequest{Offset: snap.LineEnd(1), Version: snap.Version()})
	tt.Frame()
	if !tt.HasText("fix: update beta") || !tt.HasExactText(loc.GitCopyCommitId()) || !tt.HasExactText(loc.GitBlameViewCommit()) {
		t.Fatalf("expected blame hover popup with commit details and actions")
	}

	// Clicking "View Commit Diff" opens the commit diff tab.
	click(t, tt, loc.GitBlameViewCommit())
	until(t, tt, func() bool {
		cur := a.current()
		return cur != nil && cur.diff != nil && cur.commit != nil && cur.commit.Subject == "fix: update beta"
	})

	// Return to notes.txt and verify disabling the preference clears blame.
	click(t, tt, "notes.txt")
	until(t, tt, func() bool {
		cur := a.current()
		return cur != nil && cur.diff == nil && cur.blame != nil && cur.blame.Peek() != nil
	})
	a.changePreference(workspaceScope, gitBlameEnabled, "false")
	tt.Frame()
	if cur := a.current(); cur.blame.Peek() != nil {
		t.Fatalf("expected blame cleared when preference is disabled")
	}
	if tt.HasText("MTE Test (") {
		t.Fatalf("expected status bar blame hidden when preference is disabled")
	}

	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("untracked signal reads: %v", got)
	}
	if got := tt.StaticEffects(); len(got) > 0 {
		t.Fatalf("static effects: %v", got)
	}
}

func TestGitBlameHidesAfterEditingLine(t *testing.T) {
	root, git := gitWorkspace(t)
	write(t, root, "edit.txt", "line one\nline two\n")
	git("add", "edit.txt")
	git("commit", "-m", "initial edit test")

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return a.git.Peek() != nil && tt.HasExactText("edit.txt") })
	click(t, tt, "edit.txt")
	until(t, tt, func() bool {
		d := a.current()
		return d != nil && d.blame != nil && d.blame.Peek() != nil
	})
	tt.Frame()

	d := a.current()
	d.edit.Select(0, 0)
	tt.Frame()
	if !tt.HasText("MTE Test (") {
		t.Fatal("expected initial blame on committed line 0")
	}

	// Edit line 0 -> becomes uncommitted; blame must clear immediately and stay hidden after debounce.
	verBefore := d.buffer.Version()
	tt.Type("x")
	tt.Frame()
	if d.buffer.Version() == verBefore {
		t.Fatal("expected edit to advance buffer version")
	}
	if tt.HasText("MTE Test (") {
		t.Fatal("expected stale blame hidden immediately after edit")
	}

	// Advance past debounce so debounced git blame runs against the edited buffer.
	tt.Advance(gitBlameDebounce + 100*time.Millisecond)
	until(t, tt, func() bool {
		data := d.blame.Peek()
		return data != nil && data.version == d.buffer.Version()
	})
	tt.Frame()

	// Line 0 is now uncommitted -> no blame.
	if tt.HasText("MTE Test (") {
		t.Fatal("edited line 0 must remain without blame")
	}
	// Line 1 is still committed -> moving cursor there restores blame.
	snap := d.buffer.Snapshot()
	d.edit.Select(snap.LineStart(1), snap.LineStart(1))
	tt.Frame()
	if !tt.HasText("MTE Test (") {
		t.Fatal("unmodified committed line 1 should still show blame")
	}
}

func TestFormatBlameHelpers(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	c := &gitview.BlameCommit{
		Hash:    "1234567890abcdef1234567890abcdef12345678",
		Author:  "ml",
		Date:    now.Add(-72 * time.Hour),
		Subject: "feat: demo",
	}
	if got := formatBlameStatus(c, now); !strings.HasPrefix(got, "ml (") || !strings.HasSuffix(got, ")") {
		t.Fatalf("unexpected status label: %q", got)
	}
	if got := formatBlameInline(c, now); !strings.HasPrefix(got, "    feat: demo, ml (") {
		t.Fatalf("unexpected inline label: %q", got)
	}
	if got := formatBlameTooltip(c, now); !strings.Contains(got, "feat: demo") || !strings.Contains(got, "1234567") {
		t.Fatalf("unexpected tooltip: %q", got)
	}
	if formatBlameStatus(nil, now) != "" || formatBlameInline(nil, now) != "" || formatBlameTooltip(nil, now) != "" {
		t.Fatal("nil commit should produce empty strings")
	}
}

func initTestRepoAt(t *testing.T, dir, author string) func(...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q in %s: %v, %s", args, dir, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	git("config", "user.name", author)
	git("config", "user.email", "test@example.invalid")
	return git
}

func TestGitBlameMultiRepositoryWorkspace(t *testing.T) {
	workspace := t.TempDir()
	repoA := filepath.Join(workspace, "repo-a")
	repoB := filepath.Join(workspace, "repo-b")

	gitA := initTestRepoAt(t, repoA, "Alice")
	write(t, repoA, "a.txt", "from repo a\n")
	gitA("add", "a.txt")
	gitA("commit", "-m", "feat: commit in repo A")

	gitB := initTestRepoAt(t, repoB, "Bob")
	write(t, repoB, "b.txt", "from repo b\n")
	gitB("add", "b.txt")
	gitB("commit", "-m", "feat: commit in repo B")

	// Workspace root itself is NOT a git repository and Source Control is never opened.
	a, tt := testApp(t, workspace)
	until(t, tt, func() bool { return tt.HasExactText("repo-a") && tt.HasExactText("repo-b") })
	if a.git.Peek() != nil {
		t.Fatalf("expected root workspace not to be a git repository")
	}

	// Open file in repo-a from the explorer.
	click(t, tt, "repo-a")
	until(t, tt, func() bool { return tt.HasExactText("a.txt") })
	click(t, tt, "a.txt")
	until(t, tt, func() bool {
		d := a.current()
		return d != nil && d.blame != nil && d.blame.Peek() != nil
	})
	tt.Frame()
	if !tt.HasText("Alice (") {
		t.Fatalf("expected status bar blame for repo-a")
	}
	dA := a.current()
	inlaysA := buildBlameInlays(dA.buffer.Snapshot(), dA.edit.Selections(), dA.blame.Peek().result, time.Now())
	if len(inlaysA) != 1 || !strings.Contains(inlaysA[0].Text, "feat: commit in repo A, Alice (") {
		t.Fatalf("unexpected repo-a inlays: %#v", inlaysA)
	}

	// Open file in repo-b while repo-a is still open.
	click(t, tt, "repo-b")
	until(t, tt, func() bool { return tt.HasExactText("b.txt") })
	click(t, tt, "b.txt")
	until(t, tt, func() bool {
		d := a.current()
		return d != nil && strings.HasSuffix(d.path, "b.txt") && d.blame != nil && d.blame.Peek() != nil
	})
	tt.Frame()
	if !tt.HasText("Bob (") {
		t.Fatalf("expected status bar blame for repo-b")
	}
	dB := a.current()
	inlaysB := buildBlameInlays(dB.buffer.Snapshot(), dB.edit.Selections(), dB.blame.Peek().result, time.Now())
	if len(inlaysB) != 1 || !strings.Contains(inlaysB[0].Text, "feat: commit in repo B, Bob (") {
		t.Fatalf("unexpected repo-b inlays: %#v", inlaysB)
	}

	// Hover + "View Commit Diff" works for repo-b even when workspace root is not a git repo.
	snapB := dB.buffer.Snapshot()
	dB.edit.OnHover(editor.HoverRequest{Offset: snapB.LineEnd(0), Version: snapB.Version()})
	tt.Frame()
	if !tt.HasExactText(loc.GitBlameViewCommit()) {
		t.Fatalf("expected View Commit Diff button in repo-b hover popup")
	}
	click(t, tt, loc.GitBlameViewCommit())
	until(t, tt, func() bool {
		cur := a.current()
		return cur != nil && cur.diff != nil && cur.commit != nil && cur.commit.Subject == "feat: commit in repo B"
	})

	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("untracked signal reads: %v", got)
	}
	if got := tt.StaticEffects(); len(got) > 0 {
		t.Fatalf("static effects: %v", got)
	}
}

func TestGitBlameStatusBarHoverCard(t *testing.T) {
	root, git := gitWorkspace(t)
	git("remote", "add", "origin", "https://github.com/Open-Mte/Mte.git")
	write(t, root, "notes.txt", "line1\nline2\n")
	git("add", "notes.txt")
	git("commit", "-m", "feat: initial notes")

	write(t, root, "notes.txt", "line1\nline2 updated\nline3\n")
	git("add", "notes.txt")
	git("commit", "-m", "feat(website): 新增性能实测展示区块", "-m", "extra blame body")
	hash := git("rev-parse", "HEAD")
	short := shortCommitHash(hash)

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return a.git.Peek() != nil && tt.HasExactText("notes.txt") })
	click(t, tt, "notes.txt")
	until(t, tt, func() bool {
		d := a.current()
		return d != nil && d.blame != nil && d.blame.Peek() != nil
	})
	d := a.current()
	snap := d.buffer.Snapshot()
	d.edit.Select(snap.LineStart(1), snap.LineStart(1))
	tt.Frame()

	blameLabel := formatBlameStatus(d.blame.Peek().result.CommitAt(1), time.Now())
	if err := tt.Hover(blameLabel); err != nil {
		t.Fatal(err)
	}
	tt.Advance(timelineHoverDelay + 50*time.Millisecond)

	until(t, tt, func() bool {
		return tt.HasExactText(short) && tt.HasExactText("在 GitHub 上打开") && tt.HasExactText("extra blame body")
	})
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "已更改 1 个文件") || !strings.Contains(joined, "行插入(+)") || !strings.Contains(joined, "行删除(-)") {
		t.Fatalf("missing diff stats in status blame hover card: %q", joined)
	}

	// Copy commit hash works from the status blame hover card.
	click(t, tt, short)
	if got := tt.Clipboard(); got != hash {
		t.Fatalf("copied hash = %q, want %q", got, hash)
	}

	// Background blame refresh returning a fresh BlameCommit pointer for the same
	// commit must NOT close/flicker the open status bar hover card.
	old := d.blame.Peek()
	refreshedCommit := *old.result.CommitAt(1)
	refreshedLines := append([]*gitview.BlameCommit(nil), old.result.Lines...)
	refreshedLines[1] = &refreshedCommit
	d.blame.Set(&gitBlameData{
		root:    old.root,
		path:    old.path,
		version: old.version,
		result:  &gitview.BlameResult{Lines: refreshedLines},
	})
	tt.Frame()
	if !tt.HasExactText(short) || !tt.HasExactText("在 GitHub 上打开") {
		t.Fatalf("status blame hover card closed on same-commit refresh: %q", tt.Texts())
	}

	// Clicking the gear button opens Settings focused on git.blame.enabled.
	click(t, tt, loc.Settings())
	until(t, tt, func() bool {
		return a.prefs.open.Peek() && a.prefs.dialog.query != nil && a.prefs.dialog.query.Peek() == gitBlameEnabled
	})

	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("untracked signal reads: %v", got)
	}
	if got := tt.StaticEffects(); len(got) > 0 {
		t.Fatalf("static effects: %v", got)
	}
}
