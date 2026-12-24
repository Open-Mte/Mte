package lsp

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// FileURI converts a local filesystem path into a canonical file:// URI.
func FileURI(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return fileURIForOS(path, runtime.GOOS)
}

func fileURIForOS(path, goos string) string {
	if path == "" {
		return ""
	}
	if goos == "windows" {
		slashed := strings.ReplaceAll(path, `\`, "/")
		// Windows UNC paths (\\server\share\dir\file) use the server as the URI host.
		if strings.HasPrefix(slashed, "//") {
			rest := strings.TrimPrefix(slashed, "//")
			if host, sharePath, ok := strings.Cut(rest, "/"); ok && host != "" {
				u := url.URL{Scheme: "file", Host: host, Path: "/" + sharePath}
				return u.String()
			}
		}
		if !strings.HasPrefix(slashed, "/") {
			slashed = "/" + slashed
		}
		u := url.URL{Scheme: "file", Path: slashed}
		return u.String()
	}
	slashed := filepath.ToSlash(filepath.Clean(path))
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}

// URIPath converts a file:// URI into a clean local filesystem path.
func URIPath(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return "", false
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		if runtime.GOOS == "windows" {
			return filepath.Clean(`\\` + u.Host + filepath.FromSlash(u.Path)), true
		}
		return "", false
	}
	p := u.Path
	if p == "" {
		return "", false
	}
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.Clean(filepath.FromSlash(p)), true
}
