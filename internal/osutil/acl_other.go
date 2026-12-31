//go:build !windows

package osutil

import "os"

// SupportsFileACL is false outside Windows where POSIX mode bits apply.
func SupportsFileACL(*os.File) bool { return false }

// PreserveFileACL is a no-op outside Windows; callers apply POSIX mode bits via Chmod.
func PreserveFileACL(*os.File, string) error { return nil }
