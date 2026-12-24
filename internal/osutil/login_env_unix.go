//go:build !windows

package osutil

import (
	"bytes"
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func computeLoginEnv() []string {
	envMap := parseEnvSlice(os.Environ())
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
		if _, err := os.Stat(shell); err != nil {
			shell = "/bin/sh"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, shell, "-lc", "env -0").Output()
	if err == nil && len(out) > 0 {
		for entry := range bytes.SplitSeq(out, []byte{0}) {
			if k, v, ok := strings.Cut(string(entry), "="); ok && k != "" {
				envMap[k] = v
			}
		}
	}
	ensureCommonToolPaths(envMap)
	return formatEnvMap(envMap)
}

func ensureCommonToolPaths(envMap map[string]string) {
	home, _ := os.UserHomeDir()
	var extras []string
	if runtime.GOOS == "darwin" {
		extras = append(extras, "/opt/homebrew/bin", "/usr/local/bin")
	}
	if home != "" {
		extras = append(extras,
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".volta", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".fnm", "aliases", "default", "bin"),
			filepath.Join(home, ".asdf", "shims"),
			filepath.Join(home, ".local", "share", "mise", "shims"),
			filepath.Join(home, ".pyenv", "shims"),
			filepath.Join(home, ".local", "share", "pnpm"),
		)
		if runtime.GOOS == "darwin" {
			extras = append(extras, filepath.Join(home, "Library", "pnpm"))
		}
		if nvmBin := latestNVMNodeBin(home); nvmBin != "" {
			extras = append(extras, nvmBin)
		}
	}
	current := filepath.SplitList(envMap["PATH"])
	seen := make(map[string]bool, len(current))
	for _, p := range current {
		seen[p] = true
	}
	for _, extra := range extras {
		if !seen[extra] {
			if info, err := os.Stat(extra); err == nil && info.IsDir() {
				current = append(current, extra)
				seen[extra] = true
			}
		}
	}
	envMap["PATH"] = strings.Join(current, string(os.PathListSeparator))
}

// latestNVMNodeBin finds the default or newest installed Node bin directory
// under ~/.nvm/versions/node so GUI-launched macOS apps still find global npm
// language servers when nvm is initialized only in ~/.zshrc.
func latestNVMNodeBin(home string) string {
	nvmDir := filepath.Join(home, ".nvm")
	versionsDir := filepath.Join(nvmDir, "versions", "node")
	entries, err := os.ReadDir(versionsDir)
	if err != nil || len(entries) == 0 {
		return ""
	}
	// Check ~/.nvm/alias/default first.
	if raw, err := os.ReadFile(filepath.Join(nvmDir, "alias", "default")); err == nil {
		alias := strings.TrimSpace(string(raw))
		if alias != "" {
			if !strings.HasPrefix(alias, "v") && alias[0] >= '0' && alias[0] <= '9' {
				alias = "v" + alias
			}
			bestMatch := ""
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				name := e.Name()
				if name == alias || strings.HasPrefix(name, alias+".") {
					if bestMatch == "" || compareSemverDir(name, bestMatch) > 0 {
						bestMatch = name
					}
				}
			}
			if bestMatch != "" {
				cand := filepath.Join(versionsDir, bestMatch, "bin")
				if info, err := os.Stat(cand); err == nil && info.IsDir() {
					return cand
				}
			}
		}
	}
	best := ""
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		cand := filepath.Join(versionsDir, name, "bin")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			if best == "" || compareSemverDir(name, best) > 0 {
				best = name
			}
		}
	}
	if best == "" {
		return ""
	}
	return filepath.Join(versionsDir, best, "bin")
}

func compareSemverDir(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := range max(len(pa), len(pb)) {
		var va, vb int
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if c := cmp.Compare(va, vb); c != 0 {
			return c
		}
	}
	return strings.Compare(a, b)
}
