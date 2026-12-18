//go:build !windows

package gitview

import "os/exec"

func configureGitProcess(*exec.Cmd) {}
