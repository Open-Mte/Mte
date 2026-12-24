package osutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindExecutableCandidateWindowsPrefersCmdOverPosixShim(t *testing.T) {
	dir := t.TempDir()
	shim := filepath.Join(dir, "typescript-language-server")
	cmdWrapper := shim + ".cmd"
	if err := os.WriteFile(shim, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := findExecutableCandidateForOS(shim, "windows"); ok {
		t.Fatalf("Windows must not select extensionless POSIX shim: got %q", got)
	}
	if err := os.WriteFile(cmdWrapper, []byte("@echo off\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := findExecutableCandidateForOS(shim, "windows"); !ok || got != cmdWrapper {
		t.Fatalf("findExecutableCandidateForOS(windows) = (%q, %v), want (%q, true)", got, ok, cmdWrapper)
	}
	exeWrapper := shim + ".exe"
	if err := os.WriteFile(exeWrapper, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := findExecutableCandidateForOS(shim, "windows"); !ok || got != exeWrapper {
		t.Fatalf("findExecutableCandidateForOS(windows) with .exe = (%q, %v), want (%q, true)", got, ok, exeWrapper)
	}
	if got, ok := findExecutableCandidateForOS(cmdWrapper, "windows"); !ok || got != cmdWrapper {
		t.Fatalf("explicit .cmd = (%q, %v), want (%q, true)", got, ok, cmdWrapper)
	}
}

func TestMergeEnvWindowsCaseInsensitiveOverride(t *testing.T) {
	base := []string{`Path=C:\Windows\System32`, "FOO=1"}
	merged := mergeEnvForOS(base, map[string]string{"PATH": `C:\Tools;C:\Windows\System32`}, "windows")
	pathCount := 0
	for _, entry := range merged {
		k, v, _ := strings.Cut(entry, "=")
		if strings.EqualFold(k, "PATH") {
			pathCount++
			if v != `C:\Tools;C:\Windows\System32` {
				t.Fatalf("unexpected PATH value: %q", v)
			}
		}
	}
	if pathCount != 1 {
		t.Fatalf("expected single PATH entry on Windows, got %d in %v", pathCount, merged)
	}
	if got := PathValue(base); got != `C:\Windows\System32` {
		t.Fatalf("PathValue(Path=...) = %q", got)
	}
}
