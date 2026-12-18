package main

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// MyGo handles Cmd/Ctrl+click and normalizes printed locations to
// path:line:column. Leave ordinary URLs to the terminal's default handler.
func (a *app) openTerminalLink(dir, link string) bool {
	if a.pref(terminalLinksEnabled) != "true" {
		return false
	}
	path, line, column := terminalFileLink(dir, link)
	if path == "" {
		return false
	}
	a.openFileAt(path, line, column)
	return true
}

// Both OSC 7 and file URLs can give Windows paths as /C:/dir/file.
func terminalLocalPath(path string) string {
	if rest, ok := strings.CutPrefix(path, "/"); ok && filepath.VolumeName(rest) != "" {
		path = rest
	}
	return filepath.FromSlash(path)
}

func terminalFileLink(dir, link string) (string, int, int) {
	if strings.HasPrefix(link, "file://") {
		u, err := url.Parse(link)
		if err != nil || u.User != nil || u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return "", 0, 0
		}
		link = terminalLocalPath(u.Path)
		if !filepath.IsAbs(link) {
			return "", 0, 0
		}
	}
	// Keep the colon of a Windows drive out of the position parser.
	volume := filepath.VolumeName(link)
	name, line, col := splitFileQuery(link[len(volume):])
	if name == "" || strings.ContainsAny(name, ":\x00\r\n") {
		return "", 0, 0
	}
	path := filepath.FromSlash(volume + name)
	if !filepath.IsAbs(path) {
		// An empty launch directory defaults to home in terminal.New.
		rest, home := strings.CutPrefix(path, filepath.FromSlash("~/"))
		if home || dir == "" {
			dir, _ = os.UserHomeDir()
		}
		if !filepath.IsAbs(dir) {
			return "", 0, 0
		}
		path = filepath.Join(dir, rest)
	}
	return filepath.Clean(path), line, col
}
