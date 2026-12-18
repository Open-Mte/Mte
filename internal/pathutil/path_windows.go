package pathutil

import "path/filepath"

func diskPath(name string) string {
	// On Windows EvalSymlinks also looks up the spelling of every component
	// with FindFirstFile and normalizes the drive letter.
	actual, _ := filepath.EvalSymlinks(name)
	return actual
}
