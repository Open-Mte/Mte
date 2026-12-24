//go:build windows

package osutil

import "os"

func computeLoginEnv() []string {
	return os.Environ()
}
