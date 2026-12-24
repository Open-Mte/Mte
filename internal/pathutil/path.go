// Package pathutil keeps filesystem spelling consistent at the editor boundary.
package pathutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Fold is a lookup hint, never a file identity. Git may report composed
// Unicode names even when the filesystem returns decomposed names.
func Fold(name string) string { return strings.ToLower(norm.NFC.String(name)) }

// Contains reports whether path equals parent or lies inside parent.
// On Windows, slashes are normalized and comparison is case-insensitive.
func Contains(path, parent string) bool {
	return containsForOS(path, parent, runtime.GOOS)
}

func containsForOS(path, parent, goos string) bool {
	if parent == "" {
		return false
	}
	sep := byte(filepath.Separator)
	if goos == "windows" {
		sep = '\\'
		path = strings.ToLower(strings.ReplaceAll(path, "/", `\`))
		parent = strings.ToLower(strings.ReplaceAll(parent, "/", `\`))
	}
	if !strings.HasPrefix(path, parent) {
		return false
	}
	// Volume roots already end with a separator.
	return len(path) == len(parent) || parent[len(parent)-1] == sep || path[len(parent)] == sep
}

// Same reports whether two clean paths are alternate spellings of the same
// entry. Never assume case sensitivity from GOOS: volumes can differ, even
// between two directories in the same workspace.
func Same(a, b string) bool {
	if a == b {
		return true
	}
	if Fold(a) != Fold(b) || !sameFile(a, b) {
		return false
	}
	// Two distinct hard links can have the same file ID. Saving replaces
	// just one directory entry, so keep their buffers independent.
	left, right := diskPath(a), diskPath(b)
	return left == "" || right == "" || left == right
}

func sameFile(a, b string) bool {
	x, err := os.Lstat(a)
	if err != nil {
		return false
	}
	y, err := os.Lstat(b)
	return err == nil && os.SameFile(x, y)
}

// Spelling returns the directory entry names for an existing absolute path.
// Keep the user's route through symlinked parents (e.g. /var on macOS) and
// never turn a symlink to a document into an editable regular file.
func Spelling(name string) string {
	if name == "" {
		return ""
	}
	name = filepath.Clean(name)
	if !filepath.IsAbs(name) {
		return name
	}
	actual := diskPath(name)
	if actual == "" || actual == name {
		return name
	}
	sep := string(filepath.Separator)
	parts, disk := strings.Split(name, sep), strings.Split(actual, sep)
	for i, j := len(parts)-1, len(disk)-1; i >= 0 && j >= 0; i, j = i-1, j-1 {
		if parts[i] != disk[j] && Fold(parts[i]) != Fold(disk[j]) {
			break
		}
		parts[i] = disk[j]
	}
	if candidate := strings.Join(parts, sep); name == candidate || sameFile(name, candidate) {
		return candidate
	}
	return name
}
