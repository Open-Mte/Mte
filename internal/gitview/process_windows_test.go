package gitview

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsGitProcess(t *testing.T) {
	t.Setenv("Git_Dir", "other")
	t.Setenv("git_index_file", "alternate")
	cmd := command(t.Context(), t.TempDir(), "status")
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatal("git.exe would open a console")
	}
	for _, pair := range cmd.Env {
		key, _, _ := strings.Cut(pair, "=")
		if strings.EqualFold(key, "GIT_DIR") || strings.EqualFold(key, "GIT_INDEX_FILE") {
			t.Fatalf("inherited %q", key)
		}
	}
}
