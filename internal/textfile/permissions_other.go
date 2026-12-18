//go:build !windows

package textfile

import "os"

// CreateTemp starts at 0600. SaveAs applies the checked mode before rename.
func prepareReplacement(*os.File, string) error { return nil }
