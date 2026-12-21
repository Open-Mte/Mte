package gitview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func discovered(t *testing.T, root string) map[string]Repository {
	t.Helper()
	repos, err := Discover(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]Repository, len(repos))
	for _, repo := range repos {
		if !filepath.IsAbs(repo.Path) || repo.Parent != "" && seen[repo.Parent].Path == "" || seen[repo.Path].Path != "" {
			t.Fatalf("invalid path, parent order or duplicate: %+v", repos)
		}
		seen[repo.Path] = repo
	}
	return seen
}

func TestDiscoverWorktrees(t *testing.T) {
	root, git, write := repository(t)
	if repos := discovered(t, root); len(repos) != 1 || repos[root].Branch != "main" || repos[root].Hash != "" {
		t.Fatalf("unborn checkout: %+v", repos)
	}
	write("src/main", "initial")
	git("add", ".")
	git("commit", "-m", "base")
	git("tag", "v1.2.3")
	linked := filepath.Join(t.TempDir(), "linked tree")
	detached := filepath.Join(root, ".worktrees", "预览 1")
	obsolete := filepath.Join(t.TempDir(), "pruned")
	git("worktree", "add", "-b", "topic/fix", linked)
	git("worktree", "add", "--detach", detached)
	git("worktree", "add", "--detach", obsolete)
	if err := os.RemoveAll(obsolete); err != nil {
		t.Fatal(err)
	}
	repos := discovered(t, root)
	if len(repos) != 3 || repos[root].Worktree || repos[root].Branch != "main" ||
		!repos[linked].Worktree || repos[linked].Parent != root || repos[linked].Branch != "topic/fix" ||
		!repos[detached].Worktree || repos[detached].Parent != root || !repos[detached].Detached || repos[detached].Tag != "v1.2.3" {
		t.Fatalf("missing, duplicate or pruned checkout: %+v", repos)
	}
	if hash, tag := DetachedHead(t.Context(), detached); hash != repos[detached].Hash || !commitID(hash) || tag != "v1.2.3" {
		t.Fatalf("detached metadata: %s %s", hash, tag)
	}
	fromLink := discovered(t, linked)
	if len(fromLink) != 3 || fromLink[linked].Parent != "" || !fromLink[linked].Worktree ||
		fromLink[root].Parent != linked || fromLink[root].Worktree || fromLink[detached].Parent != linked {
		t.Fatalf("linked workspace: %+v", fromLink)
	}
	src := filepath.Join(root, "src")
	fromSrc := discovered(t, src)
	if len(fromSrc) != 3 || fromSrc[src].Branch != "main" || fromSrc[root].Path != "" ||
		fromSrc[linked].Parent != src || fromSrc[detached].Parent != src {
		t.Fatalf("subdirectory escaped scope or hid linked worktrees: %+v", fromSrc)
	}
}

func TestDiscoverNestedAndSubmodule(t *testing.T) {
	root, git, write := repository(t)
	source, init, _ := repository(t)
	init("commit", "--allow-empty", "-m", "first")
	init("tag", "-a", "-m", "release", "v2.0")
	child := filepath.Join(root, "components", "ui")
	module := filepath.Join(root, "vendor", "runtime")
	inner := filepath.Join(child, "deeper", "sdk")
	git("init", "-b", "develop", child)
	git("init", "-b", "next", inner)
	git("-c", "protocol.file.allow=always", "submodule", "add", source, "vendor/runtime")
	git("-C", module, "switch", "--detach")
	git("commit", "-m", "register")
	write(".gitignore", "vendor/\n") // Already tracked gitlinks remain visible.
	repos := discovered(t, root)
	if len(repos) != 4 || repos[child].Parent != root || repos[child].Submodule || repos[child].Branch != "develop" ||
		repos[inner].Parent != child || repos[inner].Branch != "next" ||
		repos[module].Parent != root || !repos[module].Submodule || repos[module].Worktree || repos[module].Tag != "v2.0" {
		t.Fatalf("subrepositories: %+v", repos)
	}
	git("submodule", "deinit", "-f", "--", "vendor/runtime")
	if after := discovered(t, root); len(after) != 3 || after[module].Path != "" {
		t.Fatalf("uninitialized submodule offered: %+v", after)
	}
}

func TestDiscoverGitIgnore(t *testing.T) {
	root, git, write := repository(t)
	write(".gitignore", "/src/cache/\n/src/packages/*\n!/src/packages/keep/\n")
	write("src/.gitignore", "local-*/\n")
	write(".git/info/exclude", "private/\n")
	for _, name := range []string{
		"src/cache/ignored", "src/cache/ignored/deeper", "src/packages/skip",
		"src/packages/keep", "src/local-cache/repo", "src/private/ignored",
		"src/visible", "src/visible/inside", "src/visible/hidden", "src/visible/private",
	} {
		git("init", "-q", "-b", "main", filepath.Join(root, name))
	}
	write("src/visible/.gitignore", "hidden/\n")
	for _, start := range []string{root, filepath.Join(root, "src")} {
		repos := discovered(t, start)
		if len(repos) != 5 || repos[start].Path == "" {
			t.Fatalf("unexpected repositories from %s: %+v", start, repos)
		}
		for _, name := range []string{"src/packages/keep", "src/visible", "src/visible/inside", "src/visible/private"} {
			if repos[filepath.Join(root, name)].Path == "" {
				t.Fatalf("missing %q from %s: %+v", name, start, repos)
			}
		}
	}
	direct := filepath.Join(root, "src/cache/ignored")
	if repos := discovered(t, direct); len(repos) != 2 || repos[direct].Path == "" {
		t.Fatalf("hid explicitly opened checkout: %+v", repos)
	}
}

func TestDiscoverIgnoredWorktree(t *testing.T) {
	root, git, write := repository(t)
	git("commit", "--allow-empty", "-m", "base")
	hidden := filepath.Join(root, ".worktrees", "test worktree")
	outside := filepath.Join(t.TempDir(), ".worktrees", "test worktree")
	git("worktree", "add", "--detach", hidden)
	git("worktree", "add", "--detach", outside)
	write(".gitignore", ".worktrees/\n")
	if repos := discovered(t, root); len(repos) != 2 || !repos[outside].Worktree || repos[hidden].Path != "" {
		t.Fatalf("worktree list bypassed ignores: %+v", repos)
	}
	write(".gitignore", "")
	if repos := discovered(t, root); len(repos) != 3 || !repos[hidden].Worktree {
		t.Fatalf("refresh did not restore checkout: %+v", repos)
	}
}

func TestDiscoverRegisteredWorktreeInSkippedDirectory(t *testing.T) {
	root, git, write := repository(t)
	git("commit", "--allow-empty", "-m", "base")
	linked := filepath.Join(root, "build", "preview")
	git("worktree", "add", "--detach", linked)
	if repos := discovered(t, root); !repos[linked].Worktree {
		t.Fatalf("lost a registered worktree in an unscanned directory: %+v", repos)
	}
	write(".gitignore", "/build/\n")
	if repos := discovered(t, root); len(repos) != 1 || repos[linked].Path != "" {
		t.Fatalf("ignored worktree visible via worktree list: %+v", repos)
	}
}

func TestDiscoverWorkspaceAndLinks(t *testing.T) {
	other, git, _ := repository(t)
	root := t.TempDir()
	if repos := discovered(t, root); len(repos) != 0 {
		t.Fatalf("empty workspace: %+v", repos)
	}
	child := filepath.Join(root, "group", "repository")
	git("init", "-b", "inside", child)
	if err := os.WriteFile(filepath.Join(child, ".gitignore"), []byte("temp*/\n"), 0644); err != nil {
		t.Fatal(err)
	}
	temp := "temp with spaces"
	if runtime.GOOS != "windows" {
		temp += "\nand newline"
	}
	git("init", "-b", "ignored", filepath.Join(child, temp, "repo"))
	git("init", "-b", "ignored", filepath.Join(root, "node_modules", "ignored"))
	git("init", "-b", "hidden", filepath.Join(child, ".git", "hidden"))
	git("init", "--bare", filepath.Join(root, "bare.git"))
	if err := os.Symlink(other, filepath.Join(root, "link")); err != nil {
		t.Log(err)
	}
	if repos := discovered(t, root); len(repos) != 1 || repos[child].Branch != "inside" || repos[child].Parent != "" {
		t.Fatalf("unexpected workspace repositories: %+v", repos)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Discover(ctx, root); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

func TestWorktreePorcelain(t *testing.T) {
	name := "directory\nwith newline"
	if runtime.GOOS == "windows" {
		name = "path with spaces"
	}
	entries := parseWorktrees([]byte("worktree /bare\x00bare\x00\x00worktree " + name +
		"\x00HEAD 123\x00branch refs/heads/new\x00locked pinned\x00\x00worktree gone\x00prunable stale\x00\x00"))
	if len(entries) != 1 || !entries[0].Worktree || entries[0].Path != name || entries[0].Branch != "new" {
		t.Fatalf("incorrect -z parsing: %+v", entries)
	}
}

func TestIsCheckoutRoot(t *testing.T) {
	root, git, write := repository(t)
	ctx := t.Context()
	write("child/file", "ordinary")
	child := filepath.Join(root, "child")
	if IsCheckoutRoot(ctx, child) || !IsCheckoutRoot(ctx, root) {
		t.Fatal("did not distinguish a checkout root from a subdirectory")
	}
	git("init", "-b", "nested", child)
	if !IsCheckoutRoot(ctx, child) {
		t.Fatal("valid nested checkout rejected")
	}
	if err := os.Rename(filepath.Join(child, ".git"), filepath.Join(root, "former-git")); err != nil {
		t.Fatal(err)
	}
	if IsCheckoutRoot(ctx, child) {
		t.Fatal("selected the parent after a nested repository was removed")
	}
	if err := os.Symlink(filepath.Join(root, "former-git"), filepath.Join(child, ".git")); err == nil {
		if IsCheckoutRoot(ctx, child) || len(discovered(t, root)) != 1 {
			t.Fatal("followed a .git symlink")
		}
	}
}

func TestDiscoverIgnoresUnrelatedCheckoutAtStalePath(t *testing.T) {
	root, git, _ := repository(t)
	git("commit", "--allow-empty", "-m", "base")
	link := filepath.Join(t.TempDir(), "linked")
	git("worktree", "add", "-b", "topic", link)
	if err := os.Rename(link, link+"-moved"); err != nil {
		t.Fatal(err)
	}
	git("init", "-b", "unrelated", link)
	if repos := discovered(t, root); len(repos) != 1 || repos[root].Branch != "main" {
		t.Fatalf("mistook an unrelated checkout for a worktree: %+v", repos)
	}
}

func TestMaybeRepository(t *testing.T) {
	if MaybeRepository("") {
		t.Fatal("empty path reported as repository")
	}
	plain := t.TempDir()
	if MaybeRepository(plain) {
		t.Fatal("plain directory reported as repository")
	}
	root, git, write := repository(t)
	write("nested/dir/file.txt", "hello")
	git("add", ".")
	git("commit", "-m", "base")
	if !MaybeRepository(root) || !MaybeRepository(filepath.Join(root, "nested", "dir")) {
		t.Fatal("repository or nested directory not detected")
	}
	link := filepath.Join(t.TempDir(), "linked")
	git("worktree", "add", "-b", "wt", link)
	if !MaybeRepository(link) {
		t.Fatal("linked worktree with .git file not detected")
	}
	symDir := t.TempDir()
	if err := os.Symlink(filepath.Join(root, ".git"), filepath.Join(symDir, ".git")); err == nil {
		if MaybeRepository(symDir) {
			t.Fatal("followed a .git symlink")
		}
	}
}
