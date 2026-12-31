package textfile

import (
	"os"

	"mte/internal/osutil"
)

func supportsACL(file *os.File) bool {
	return osutil.SupportsFileACL(file)
}

// Chmod on Windows only changes the read-only bit. Apply the original
// file's access list before writing any content into the replacement.
func prepareReplacement(tmp *os.File, original string) error {
	return osutil.PreserveFileACL(tmp, original)
}
