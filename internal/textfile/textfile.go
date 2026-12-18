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
)

const maxBytes = 8 << 20

var (
	ErrChanged  = errors.New("磁盘上的文件已更改，请重新打开文件后再编辑")
	errTooLarge = errors.New("文件超过 8 MiB")
	errNotText  = errors.New("不支持包含空字符的二进制文件")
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
		return nil, 0, errors.New("仅支持普通文件，无法打开目录或符号链接")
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
	b, _, err := read(path, nil)
	if err != nil {
		return "", nil, fmt.Errorf("无法打开文件：%w", err)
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
		return fmt.Errorf("无法创建临时文件：%w", err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := tmp.Write(b); err != nil {
		return fmt.Errorf("无法写入临时文件：%w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("无法写入临时文件：%w", err)
	}

	// Reuse the serialized buffer to check the original just before replacing
	// it. A change to the contents may leave both size and mtime unchanged.
	sum := sha256.Sum256(b)
	old, mode, err := read(f.path, b)
	if err != nil || sha256.Sum256(old) != f.sum {
		return ErrChanged
	}
	if mode&0222 == 0 {
		return errors.New("文件为只读，无法保存")
	}
	if err := tmp.Chmod(mode); err != nil {
		return fmt.Errorf("无法保留文件权限：%w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("无法关闭临时文件：%w", err)
	}
	if err := os.Rename(tmp.Name(), f.path); err != nil {
		return fmt.Errorf("无法替换原文件：%w", err)
	}
	f.sum, f.size = sum, len(b)
	f.enc.Store(&enc)
	return nil
}
