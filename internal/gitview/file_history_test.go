package gitview

import (
	"path/filepath"
	"testing"
)

func TestFileHistoryLiteralPathAndPagination(t *testing.T) {
	dir, git, write := repository(t)
	for i, name := range []string{"[a].txt", "a.txt", "[a].txt"} {
		write("sub/"+name, string(rune('A'+i)))
		git("add", ".")
		git("commit", "-m", string(rune('A'+i)))
	}
	root := filepath.Join(dir, "sub")
	commits, more, err := FileHistory(t.Context(), root, "[a].txt", 1)
	if err != nil || !more || len(commits) != 1 || commits[0].Subject != "C" {
		t.Fatal(commits, more, err)
	}
	commits, more, err = FileHistory(t.Context(), root, "[a].txt", 10)
	if err != nil || more || len(commits) != 2 || commits[1].Subject != "A" {
		t.Fatal(commits, more, err)
	}
	for _, bad := range []string{"../bad", ".git/config", "."} {
		if _, _, err := FileHistory(t.Context(), root, bad, 10); err == nil {
			t.Fatal("bad path", bad)
		}
	}
}
