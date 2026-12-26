//go:build unix

package app

import (
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"mte/internal/lsp"
)

func TestSecurityFileReadersSkipFIFOWithoutBlocking(t *testing.T) {
	dir := t.TempDir()
	fifoPkg := filepath.Join(dir, "package.json")
	if err := syscall.Mkfifo(fifoPkg, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	fifoPy := filepath.Join(dir, "pyproject.toml")
	if err := syscall.Mkfifo(fifoPy, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	fifoPeek := filepath.Join(dir, "peek.go")
	if err := syscall.Mkfifo(fifoPeek, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	fifoCargo := filepath.Join(dir, "Cargo.toml")
	if err := syscall.Mkfifo(fifoCargo, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}

	done := make(chan struct{})
	var step atomic.Value
	go func() {
		defer close(done)
		step.Store("packageJSONHasKey")
		if packageJSONHasKey(fifoPkg, "prettier") {
			t.Error("packageJSONHasKey unexpectedly returned true for FIFO")
		}
		step.Store("fileContainsText")
		if fileContainsText(fifoPy, "[tool.ruff]") {
			t.Error("fileContainsText unexpectedly returned true for FIFO")
		}
		step.Store("projectDependsOnVue")
		if projectDependsOnVue(dir) {
			t.Error("projectDependsOnVue unexpectedly returned true for FIFO")
		}
		step.Store("cargoWorkspaceExcludes")
		if _, isWS := cargoWorkspaceExcludes(dir); isWS {
			t.Error("cargoWorkspaceExcludes unexpectedly returned true for FIFO")
		}
		step.Store("buildLSPPeekLocations")
		locs, preloaded := buildLSPPeekLocations([]lsp.Location{{
			URI:   lsp.FileURI(fifoPeek),
			Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}},
		}}, lsp.PositionEncodingUTF16, nil, nil, newLSPPeekBufferCache())
		if len(locs) != 1 || locs[0].hasOffsets || len(preloaded) != 0 {
			t.Errorf("buildLSPPeekLocations on FIFO = (%+v, len=%d), want skipped preload", locs, len(preloaded))
		}
		step.Store("done")
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("file readers or LSP peek blocked on FIFO special file at step=%v", step.Load())
	}
}
