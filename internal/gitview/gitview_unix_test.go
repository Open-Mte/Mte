//go:build unix

package gitview

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestIsRebasingSkipsFIFOGitFile(t *testing.T) {
	root := t.TempDir()
	fifo := filepath.Join(root, ".git")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}

	done := make(chan bool, 1)
	go func() {
		done <- isRebasing(root)
	}()

	select {
	case got := <-done:
		if got {
			t.Fatal("FIFO .git file must return rebasing=false")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("isRebasing blocked on FIFO .git file")
	}
}
