//go:build windows

package osutil

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// ReplaceFile atomically moves src over dst, retrying briefly on Windows
// transient sharing/access lock errors caused by antivirus, indexers, or
// short-lived readers.
func ReplaceFile(src, dst string) error {
	var err error
	for attempt := range 10 {
		err = os.Rename(src, dst)
		if !isTransientReplaceErr(err) || attempt == 9 {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return err
}

func isTransientReplaceErr(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
