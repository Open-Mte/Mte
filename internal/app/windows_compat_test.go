package app

import (
	"path/filepath"
	"testing"
)

func TestTSServerPackageDirFromWindowsDotBinCmd(t *testing.T) {
	ws := t.TempDir()
	pkgDir := filepath.Join(ws, "node_modules", tsServerProgram)
	write(t, pkgDir, "package.json", `{"name":"typescript-language-server"}`)
	cmdShim := filepath.Join(ws, "node_modules", ".bin", tsServerProgram+".cmd")
	write(t, filepath.Dir(cmdShim), filepath.Base(cmdShim), "@echo off\r\n")

	if got := tsServerPackageDir(cmdShim); got != pkgDir {
		t.Fatalf("tsServerPackageDir(%q) = %q, want %q", cmdShim, got, pkgDir)
	}
}
