package app

import (
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/bmp"

	"mte/internal/loc"
)

func TestReadImageFormats(t *testing.T) {
	root := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for _, name := range []string{"photo.PNG", "photo.jpg", "photo.Jpeg", "photo.gif", "photo.bmp", "photo.WebP", "photo.SVG"} {
		var data bytes.Buffer
		var err error
		switch filepath.Ext(name) {
		case ".PNG":
			err = png.Encode(&data, img)
		case ".jpg", ".Jpeg":
			err = jpeg.Encode(&data, img, nil)
		case ".gif":
			err = gif.Encode(&data, img, nil)
		case ".bmp":
			err = bmp.Encode(&data, img)
		case ".WebP":
			// Lossless WebP with a single transparent color.
			data.WriteString("RIFF\x14\x00\x00\x00WEBPVP8L\x08\x00\x00\x00\x2f\x02\x40\x00\x10\x88\x88\x08")
		case ".SVG":
			data.WriteString(`<svg viewBox="0 0 3 2"><rect width="3" height="2"/></svg>`)
		}
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, name)
		if !isImagePath(path) {
			t.Errorf("unrecognized extension for %q", name)
		}
		if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := readImage(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		w, h := ui.ImageSize(got.src)
		if got.size != data.Len() || got.width != 3 || got.height != 2 || w != 3 || h != 2 {
			t.Errorf("%s: preview %+v, source %g × %g", name, got, w, h)
		}
	}
	if isImagePath("image.png.md") || isImagePath("image.svg/readme") {
		t.Error("recognized a non-image file")
	}
}

func TestImagePreviewRejectsInvalidAndAllowsLargeFiles(t *testing.T) {
	for _, tc := range []struct{ name, data, want string }{
		{"invalid.png", "not a PNG", loc.FilesInvalidImage()},
		{"invalid.svg", "<svg>", loc.FilesInvalidImage()},
		{"incomplete.gif", "GIF89a\x01\x00\x01\x00\x00\x00\x00", loc.FilesInvalidImage()},
	} {
		if got, err := decodeImagePreview(tc.name, []byte(tc.data)); got != nil || err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, %v, want %q", tc.name, got, err, tc.want)
		}
	}

	// Images larger than 8 MiB are allowed without a file size cap.
	var data bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	data.Write(make([]byte, 8<<20+1024))
	path := filepath.Join(t.TempDir(), "large.png")
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readImage(path)
	if err != nil {
		t.Fatalf("large image preview failed: %v", err)
	}
	if got.width != 3 || got.height != 2 || got.size != data.Len() {
		t.Fatalf("large image preview = %+v", got)
	}
}
