//go:build (!darwin && !windows && !linux) || ios || android

package pathutil

func diskPath(name string) string { return name }
