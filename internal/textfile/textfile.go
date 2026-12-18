// Package textfile loads text documents and saves them without truncating
// the existing file or overwriting edits made outside the editor.
package textfile

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"

	"mte/internal/loc"
)

const maxBytes = 8 << 20

var (
	ErrChanged  = loc.Error(loc.FilesChangedOnDisk)
	errTooLarge = loc.Error(loc.FilesTooLarge)
	errNotText  = loc.Error(loc.FilesBinary)
)

type File struct {
	path string
	sum  [sha256.Size]byte
	enc  atomic.Pointer[Encoding]
	size int
}

// Encoding can be read by the status bar during a background save.
func (f *File) Encoding() Encoding { return *f.enc.Load() }

func (f *File) HasBOM() bool { return formats[f.Encoding()].prefix != "" }

// SameContent compares the last bytes read or saved, including the BOM and
// line endings. The caller must exclude concurrent saves.
func (f *File) SameContent(other *File) bool { return f.sum == other.sum }

// Relocate follows a successful move without losing the last saved checksum.
// The caller must exclude concurrent saves.
func (f *File) Relocate(path string) { f.path = path }

// Limit the serialized bytes, including the BOM and original line endings.
type text []byte

func (b *text) Write(p []byte) (int, error) {
	if len(p) > maxBytes-len(*b) {
		return 0, errTooLarge
	}
	*b = append(*b, p...)
	return len(p), nil
}

func read(path string, scratch text) (text, os.FileMode, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New(loc.FilesOnlyRegular())
	}
	if info.Size() > maxBytes {
		return nil, 0, errTooLarge
	}
	in, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer in.Close()
	current, err := in.Stat()
	if err != nil || !os.SameFile(info, current) {
		return nil, 0, ErrChanged
	}
	b := slices.Grow(scratch[:0], int(info.Size()))
	_, err = io.Copy(&b, in)
	return b, current.Mode().Perm(), err
}

// ReadBytes applies the same regular-file and size checks to text and images.
func ReadBytes(path string) ([]byte, error) {
	b, _, err := read(path, nil)
	if err != nil {
		return nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), err)
	}
	return b, nil
}

func Open(path string) (string, *File, error) {
	return OpenAs(path, "")
}

// OpenAs reads the file with a specified encoding. An empty choice means
// BOM detection with a strict UTF-8 fallback, never a guessed legacy code page.
func OpenAs(path string, enc Encoding) (string, *File, error) {
	return OpenPreferred(path, enc, "")
}

// OpenPreferred gives an explicit reopen request priority over a BOM.
// A saved preference is used only when neither one specifies the encoding.
func OpenPreferred(path string, enc, preferred Encoding) (string, *File, error) {
	b, err := ReadBytes(path)
	if err != nil {
		return "", nil, err
	}
	if enc == "" {
		enc = detect(b)
		if enc == UTF8 && preferred != "" {
			enc = preferred
		}
	}
	content, err := decode(b, enc)
	if err != nil {
		return "", nil, err
	}
	f := &File{path: path, sum: sha256.Sum256(b), size: len(b)}
	f.enc.Store(&enc)
	return content, f, nil
}

func (f *File) Save(src io.WriterTo) error {
	return f.SaveAs(src, f.Encoding())
}

// SaveAs changes the file's encoding only after the atomic replacement succeeds.
func (f *File) SaveAs(src io.WriterTo, enc Encoding) error {
	b := make(text, 0, f.size)
	if err := encode(&b, src, enc); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".mte-*")
	if err != nil {
		return fmt.Errorf("%s%w", loc.FilesCreateTempFailed(), err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := prepareReplacement(tmp, f.path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrChanged
		}
		return fmt.Errorf("%s%w", loc.FilesPermissionsFailed(), err)
	}
	if _, err := tmp.Write(b); err != nil {
		return fmt.Errorf("%s%w", loc.FilesWriteTempFailed(), err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("%s%w", loc.FilesWriteTempFailed(), err)
	}

	// Reuse the serialized buffer to check the original just before replacing
	// it. A change to the contents may leave both size and mtime unchanged.
	sum := sha256.Sum256(b)
	old, mode, err := read(f.path, b)
	if err != nil || sha256.Sum256(old) != f.sum {
		return ErrChanged
	}
	if mode&0222 == 0 {
		return errors.New(loc.FilesReadOnly())
	}
	if err := tmp.Chmod(mode); err != nil {
		return fmt.Errorf("%s%w", loc.FilesPermissionsFailed(), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("%s%w", loc.FilesCloseTempFailed(), err)
	}
	if err := os.Rename(tmp.Name(), f.path); err != nil {
		return fmt.Errorf("%s%w", loc.FilesReplaceFailed(), err)
	}
	f.sum, f.size = sum, len(b)
	f.enc.Store(&enc)
	return nil
}
