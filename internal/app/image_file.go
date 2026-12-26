package app

import (
	"bytes"
	"crypto/sha256"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"mte/internal/loc"
	"mte/internal/textfile"
	"mte/internal/workspace"
)

const (
	maxLocalImageBytes   = 64 << 20 // 64 MiB raw file cap for local/Git previews
	maxRemoteImageBytes  = 16 << 20 // 16 MiB cap for remote Markdown image responses
	maxDataURIImageBytes = 16 << 20 // 16 MiB cap for inline data: URI images
	maxImageDimension    = 16384    // Max single side in pixels
	maxImagePixels       = 64_000_000
)

type imagePreview struct {
	src           ui.ImageSource
	size          int
	width, height int
	sum           [sha256.Size]byte
}

func isSVG(path string) bool { return strings.EqualFold(filepath.Ext(path), ".svg") }

func isImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
		return true
	}
	return false
}

// isNonTextPreviewable reports whether path is a non-text file that MTE can
// preview directly instead of opening as a text diff.
func isNonTextPreviewable(path string) bool {
	return isImagePath(path) && !isSVG(path)
}

func readImage(path string) (*imagePreview, error) {
	data, err := textfile.ReadBoundedBytes(path, maxLocalImageBytes)
	if err != nil {
		return nil, err
	}
	return decodeImagePreview(path, data)
}

// Check parent directories as well for paths from a Markdown reference or
// a checkout that may have replaced a directory with a symlink.
func readWorkspaceImage(root, path string) (*imagePreview, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil, err
	}
	if err := workspace.CheckEntry(root, workspace.Entry{Path: rel}); err != nil {
		return nil, err
	}
	return readImage(path)
}

func imageDimensionsAllowed(w, h int) bool {
	if w <= 0 || h <= 0 || w > maxImageDimension || h > maxImageDimension {
		return false
	}
	return int64(w)*int64(h) <= maxImagePixels
}

func decodeImagePreview(path string, data []byte) (*imagePreview, error) {
	if len(data) == 0 || len(data) > maxLocalImageBytes {
		return nil, loc.Error(loc.FilesInvalidImage)
	}
	sum := sha256.Sum256(data)
	if isSVG(path) {
		svg, err := ui.ParseSVG(data)
		if err != nil {
			return nil, loc.Error(loc.FilesInvalidImage)
		}
		w, h := svg.Size()
		if w <= 0 || h <= 0 {
			return nil, loc.Error(loc.FilesInvalidImage)
		}
		return &imagePreview{svg, len(data), max(1, int(w+0.5)), max(1, int(h+0.5)), sum}, nil
	}

	// Inspect header dimensions before allocating full pixel buffers so
	// highly compressed decompression bombs are rejected cheaply.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !imageDimensionsAllowed(cfg.Width, cfg.Height) {
		return nil, loc.Error(loc.FilesInvalidImage)
	}

	bitmap, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil, loc.Error(loc.FilesInvalidImage)
	}
	w, h := bitmap.Size() // JPEG orientation can swap width and height.
	if !imageDimensionsAllowed(w, h) {
		return nil, loc.Error(loc.FilesInvalidImage)
	}
	return &imagePreview{bitmap, len(data), w, h, sum}, nil
}
