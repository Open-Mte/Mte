//go:build !windows

// Package osutil centralizes small cross-platform OS primitives (process window
// flags, atomic file replacement, environment merging, and executable lookup)
// so callers stay uniform across macOS, Linux, and Windows.
package osutil

import "os/exec"

// HideWindow is a no-op outside Windows.
func HideWindow(*exec.Cmd) {}
