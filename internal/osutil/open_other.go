//go:build !windows

package osutil

import "os"

// OpenReadShared opens path for read-only access. Outside Windows, standard
// os.Open already permits concurrent writers and atomic renames/unlinks.
func OpenReadShared(path string) (*os.File, error) {
	return os.Open(path)
}
