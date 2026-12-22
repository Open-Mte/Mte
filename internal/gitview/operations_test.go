package gitview

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestBranchCommitRemoteStashTagWorktreeOperations(t *testing.T) {
	root, git, write := repository(t)
	write("a.txt", "one\n")
	git("add", ".")
	git("commit", "-m", "initial")

	// Commit amend & undo.
	write("a.txt", "two\n")
	git("add", ".")
	git("commit", "-m", "second")
	if msg, err := LastCommitMessage(t.Context(), root); err != nil || msg != "second" {
		t.Fatalf("LastCommitMessage = %q, %v", msg, err)
	}
	if err := CommitAmend(t.Context(), root, "second amended"); err != nil {
		t.Fatal(err)
	}
	if msg, err := LastCommitMessage(t.Context(), root); err != nil || msg != "second amended" {
		t.Fatalf("after CommitAmend: %q, %v", msg, err)
	}
	if err := UndoLastCommit(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if msg, err := LastCommitMessage(t.Context(), root); err != nil || msg != "initial" {
		t.Fatalf("after UndoLastCommit: %q, %v", msg, err)
	}
	git("commit", "-m", "second restored")

	// Branch create, rename, merge, delete.
	if err := Switch(t.Context(), root, "feat", true); err != nil {
		t.Fatal(err)
	}
	if err := RenameBranch(t.Context(), root, "feature"); err != nil {
		t.Fatal(err)
	}
	write("b.txt", "feature\n")
	git("add", ".")
	git("commit", "-m", "feature commit")
	if err := Switch(t.Context(), root, "main", false); err != nil {
		t.Fatal(err)
	}
	if err := MergeBranch(t.Context(), root, "feature"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteBranch(t.Context(), root, "feature"); err != nil {
		t.Fatal(err)
	}
	branches, err := Branches(t.Context(), root)
	if err != nil || slices.Contains(branches, "feature") {
		t.Fatalf("deleted branch still present: %v %v", branches, err)
	}

	// Remote add & remove.
	if err := AddRemote(t.Context(), root, "upstream", "https://example.invalid/repo.git"); err != nil {
		t.Fatal(err)
	}
	remotes, err := Remotes(t.Context(), root)
	if err != nil || len(remotes) != 1 || remotes[0].Name != "upstream" {
		t.Fatalf("Remotes = %+v, %v", remotes, err)
	}
	if err := RemoveRemote(t.Context(), root, "upstream"); err != nil {
		t.Fatal(err)
	}
	if remotes, err := Remotes(t.Context(), root); err != nil || len(remotes) != 0 {
		t.Fatalf("after RemoveRemote = %+v, %v", remotes, err)
	}

	// Stash push (including untracked), apply, drop, pop.
	write("untracked.txt", "temp\n")
	if err := StashPush(t.Context(), root, "wip", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "untracked.txt")); !os.IsNotExist(err) {
		t.Fatalf("untracked file was not stashed: %v", err)
	}
	stashes, err := Stashes(t.Context(), root)
	if err != nil || len(stashes) != 1 || stashes[0].Ref != "stash@{0}" {
		t.Fatalf("Stashes = %+v, %v", stashes, err)
	}
	if err := StashApply(t.Context(), root, stashes[0].Ref); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "untracked.txt")); err != nil {
		t.Fatalf("StashApply did not restore file: %v", err)
	}
	if err := StashDrop(t.Context(), root, stashes[0].Ref); err != nil {
		t.Fatal(err)
	}
	if stashes, err := Stashes(t.Context(), root); err != nil || len(stashes) != 0 {
		t.Fatalf("after StashDrop = %+v, %v", stashes, err)
	}
	if err := StashPush(t.Context(), root, "wip2", true); err != nil {
		t.Fatal(err)
	}
	if err := StashPop(t.Context(), root, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "untracked.txt")); err != nil {
		t.Fatalf("StashPop did not restore file: %v", err)
	}
	_ = os.Remove(filepath.Join(root, "untracked.txt"))

	// Tags create & delete.
	if err := CreateTag(t.Context(), root, "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	tags, err := Tags(t.Context(), root)
	if err != nil || !slices.Contains(tags, "v1.0.0") {
		t.Fatalf("Tags = %v, %v", tags, err)
	}
	if err := DeleteTag(t.Context(), root, "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	if tags, err := Tags(t.Context(), root); err != nil || slices.Contains(tags, "v1.0.0") {
		t.Fatalf("after DeleteTag = %v, %v", tags, err)
	}

	// Worktree add, list, remove, prune.
	wt := filepath.Join(t.TempDir(), "wt-one")
	if err := AddWorktree(t.Context(), root, wt, "wt-branch"); err != nil {
		t.Fatal(err)
	}
	wts, err := Worktrees(t.Context(), root)
	if err != nil || len(wts) != 2 {
		t.Fatalf("Worktrees = %+v, %v", wts, err)
	}
	if err := RemoveWorktree(t.Context(), root, wt); err != nil {
		t.Fatal(err)
	}
	if err := PruneWorktrees(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if wts, err := Worktrees(t.Context(), root); err != nil || len(wts) != 1 {
		t.Fatalf("after RemoveWorktree = %+v, %v", wts, err)
	}

	// CheckoutRefs includes local branches, remote branches (with ahead/behind) and tags.
	bare := t.TempDir()
	git("init", "--bare", bare)
	git("remote", "add", "origin", bare)
	git("push", "-u", "origin", "main")
	write("ahead.txt", "ahead\n")
	git("add", ".")
	git("commit", "-m", "ahead commit")
	git("tag", "v2.0.0")
	refs, err := CheckoutRefs(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	var sawLocal, sawRemote, sawTag bool
	for _, r := range refs {
		switch {
		case r.Kind == RefLocalBranch && r.Name == "main":
			sawLocal = true
			if !r.Head || r.Ahead != 1 || r.Behind != 0 || r.Hash == "" || r.Author == "" || r.Subject != "ahead commit" || r.Date.IsZero() {
				t.Fatalf("unexpected local ref info: %+v", r)
			}
		case r.Kind == RefRemoteBranch && r.Name == "origin/main":
			sawRemote = true
		case r.Kind == RefTag && r.Name == "v2.0.0":
			sawTag = true
		}
	}
	if !sawLocal || !sawRemote || !sawTag {
		t.Fatalf("missing refs: local=%v remote=%v tag=%v refs=%+v", sawLocal, sawRemote, sawTag, refs)
	}
	if err := SwitchTag(t.Context(), root, "v2.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := SwitchRemote(t.Context(), root, "origin/main"); err != nil {
		t.Fatal(err)
	}
}
