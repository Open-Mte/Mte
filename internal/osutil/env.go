package osutil

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// MergeEnv returns a sorted copy of base with overrides applied.
// On Windows, variable names are matched case-insensitively so overriding
// "PATH" replaces an existing "Path" entry rather than producing duplicates.
func MergeEnv(base []string, overrides map[string]string) []string {
	return mergeEnvForOS(base, overrides, runtime.GOOS)
}

func mergeEnvForOS(base []string, overrides map[string]string, goos string) []string {
	if len(overrides) == 0 {
		return slices.Clone(base)
	}
	m := parseEnvSlice(base)
	if goos == "windows" {
		for k, v := range overrides {
			for existing := range m {
				if strings.EqualFold(existing, k) && existing != k {
					delete(m, existing)
				}
			}
			m[k] = v
		}
	} else {
		maps.Copy(m, overrides)
	}
	return formatEnvMap(m)
}

// PathValue returns the PATH value from env (matching case-insensitively for
// Windows "Path"), falling back to the current process's PATH.
func PathValue(env []string) string {
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok && strings.EqualFold(k, "PATH") {
			return v
		}
	}
	return os.Getenv("PATH")
}

func parseEnvSlice(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok && k != "" {
			m[k] = v
		}
	}
	return m
}

func formatEnvMap(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+m[k])
	}
	return out
}

// FindExecutableCandidate resolves cand as an executable file for the current
// OS. On Windows, extensionless paths probe .exe/.cmd/.bat/.com instead of
// matching POSIX shell shims placed beside them by npm/pnpm/yarn.
func FindExecutableCandidate(cand string) (string, bool) {
	return findExecutableCandidateForOS(cand, runtime.GOOS)
}

func findExecutableCandidateForOS(cand, goos string) (string, bool) {
	if goos == "windows" {
		if filepath.Ext(cand) != "" && isExecutableFileForOS(cand, goos) {
			return filepath.Clean(cand), true
		}
		for _, ext := range []string{".exe", ".cmd", ".bat", ".com"} {
			if isExecutableFileForOS(cand+ext, goos) {
				return filepath.Clean(cand + ext), true
			}
		}
		return "", false
	}
	if isExecutableFileForOS(cand, goos) {
		return filepath.Clean(cand), true
	}
	return "", false
}

// IsExecutableFile reports whether path exists, is not a directory, and is
// executable on the current OS.
func IsExecutableFile(path string) bool {
	return isExecutableFileForOS(path, runtime.GOOS)
}

func isExecutableFileForOS(path, goos string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if goos == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}
