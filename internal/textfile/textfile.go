// Package textfile loads text documents and saves them without truncating
// the existing file or overwriting edits made outside the editor.
package textfile

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"mte/internal/loc"
	"mte/internal/osutil"
	"mte/internal/workspace"
)

const (
	maxBytes            = 8 << 20
	streamChunkSize     = 64 << 10
	asyncDigestMinBytes = 1 << 20
)

var (
	ErrChanged  = loc.Error(loc.FilesChangedOnDisk)
	errTooLarge = loc.Error(loc.FilesTooLarge)
	errNotText  = loc.Error(loc.FilesBinary)
)

type File struct {
	path     string
	sum      [sha256.Size]byte
	sumReady chan struct{}
	enc      atomic.Pointer[Encoding]
	size     int64
}

// WaitDigest blocks until any asynchronous SHA-256 digest computation started
// during OpenPreferred has finished. It is safe to call on nil or already-hashed files.
func (f *File) WaitDigest() {
	if f != nil && f.sumReady != nil {
		<-f.sumReady
	}
}

func (f *File) digest() [sha256.Size]byte {
	f.WaitDigest()
	return f.sum
}

// Encoding can be read by the status bar during a background save.
func (f *File) Encoding() Encoding { return *f.enc.Load() }

func (f *File) HasBOM() bool { return formats[f.Encoding()].prefix != "" }

// SameContent compares the last bytes read or saved, including the BOM and
// line endings. The caller must exclude concurrent saves.
func (f *File) SameContent(other *File) bool { return f.digest() == other.digest() }

// Relocate follows a successful move without losing the last saved checksum.
// The caller must exclude concurrent saves.
func (f *File) Relocate(path string) { f.path = path }

// Bounded buffer for ReadBytes (images, local history, conflict checks).
type limitedBytes []byte

func (b *limitedBytes) Write(p []byte) (int, error) {
	if len(p) > maxBytes-len(*b) {
		return 0, errTooLarge
	}
	*b = append(*b, p...)
	return len(p), nil
}

func openRegular(path string) (*os.File, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New(loc.FilesOnlyRegular())
	}
	in, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	current, err := in.Stat()
	if err != nil || !os.SameFile(info, current) {
		in.Close()
		return nil, nil, ErrChanged
	}
	return in, current, nil
}

func readLimited(path string) ([]byte, os.FileMode, error) {
	in, current, err := openRegular(path)
	if err != nil {
		return nil, 0, err
	}
	defer in.Close()
	if current.Size() > maxBytes {
		return nil, 0, errTooLarge
	}
	b := make(limitedBytes, 0, int(current.Size()))
	_, err = io.Copy(&b, in)
	return b, current.Mode().Perm(), err
}

// ReadBytes reads a bounded regular file (up to 8 MiB) for previews and
// archived snapshots. Text documents use chunked streaming via Open.
func ReadBytes(path string) ([]byte, error) {
	b, _, err := readLimited(path)
	if err != nil {
		return nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), err)
	}
	return b, nil
}

// maxImageBytes caps single image preview reads to protect against OOM while
// accommodating large high-resolution assets.
const maxImageBytes = 64 << 20

// ReadBoundedBytes reads a regular file up to limit bytes.
func ReadBoundedBytes(path string, limit int64) ([]byte, error) {
	in, current, err := openRegular(path)
	if err != nil {
		return nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), err)
	}
	defer in.Close()
	if limit > 0 && current.Size() > limit {
		return nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), errTooLarge)
	}
	r := io.Reader(in)
	if limit > 0 {
		r = io.LimitReader(in, limit+1)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), err)
	}
	if limit > 0 && int64(len(b)) > limit {
		return nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), errTooLarge)
	}
	return b, nil
}

// ReadAllBytes reads a regular image file up to maxImageBytes.
func ReadAllBytes(path string) ([]byte, error) {
	return ReadBoundedBytes(path, maxImageBytes)
}

// SameDigest reports whether path is still a regular file with the given
// SHA-256 checksum, streaming without buffering the file in memory.
func SameDigest(path string, want [sha256.Size]byte) bool {
	sum, _, _, _, err := hashFile(path, -1)
	return err == nil && sum == want
}

type boundedBuffer struct {
	limit      int
	data       []byte
	overflowed bool
}

func newBoundedBuffer(limit int, hint int64) boundedBuffer {
	if limit < 0 {
		return boundedBuffer{overflowed: true}
	}
	if hint > int64(limit) {
		return boundedBuffer{overflowed: true}
	}
	capHint := max(0, int(hint))
	return boundedBuffer{limit: limit, data: make([]byte, 0, capHint)}
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if !b.overflowed {
		if len(p) > b.limit-len(b.data) {
			b.overflowed = true
			b.data = nil
		} else {
			b.data = append(b.data, p...)
		}
	}
	return len(p), nil
}

func hashFile(path string, captureLimit int) (sum [sha256.Size]byte, size int64, mode os.FileMode, captured []byte, err error) {
	in, current, err := openRegular(path)
	if err != nil {
		return sum, 0, 0, nil, err
	}
	defer in.Close()
	h := sha256.New()
	capBuf := newBoundedBuffer(captureLimit, current.Size())
	var w io.Writer = h
	if !capBuf.overflowed {
		w = io.MultiWriter(h, &capBuf)
	}
	size, err = io.CopyBuffer(w, in, make([]byte, streamChunkSize))
	if err != nil {
		return sum, 0, 0, nil, err
	}
	copy(sum[:], h.Sum(nil))
	if captureLimit >= 0 && !capBuf.overflowed {
		captured = capBuf.data
	}
	return sum, size, current.Mode().Perm(), captured, nil
}

// readFullChunk fills buf unless EOF or an error is reached, ensuring the
// first chunk always carries any full BOM before encoding detection runs.
func readFullChunk(r io.Reader, buf []byte) (int, bool, error) {
	n, err := io.ReadFull(r, buf)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return n, true, nil
	}
	return n, false, err
}

func hasAlignedUTF16NUL(chunk []byte, odd *bool, prev *byte) bool {
	i := 0
	if *odd {
		if len(chunk) == 0 {
			return false
		}
		if *prev == 0 && chunk[0] == 0 {
			return true
		}
		*odd = false
		i = 1
	}
	for i+1 < len(chunk) {
		if chunk[i] == 0 && chunk[i+1] == 0 {
			return true
		}
		i += 2
	}
	if i < len(chunk) {
		*odd = true
		*prev = chunk[i]
	}
	return false
}

func Open(path string) (string, *File, error) {
	return OpenAs(path, "")
}

// Untitled has an encoding but no backing file until a destination is chosen.
func Untitled(enc Encoding) *File {
	if enc == "" {
		enc = UTF8
	}
	f := &File{}
	f.enc.Store(&enc)
	return f
}

func (f *File) IsUntitled() bool { return f.path == "" }

// OpenAs reads the file with a specified encoding. An empty choice means
// BOM detection with a strict UTF-8 fallback, never a guessed legacy code page.
func OpenAs(path string, enc Encoding) (string, *File, error) {
	return OpenPreferred(path, enc, "")
}

// OpenPreferred gives an explicit reopen request priority over a BOM.
// A saved preference is used only when neither one specifies the encoding.
// Files are read in chunks so binary or invalid UTF-8 inputs fail fast
// before allocating space for the full document.
type asyncChunkHasher struct {
	in     chan []byte
	free   chan []byte
	done   chan struct{}
	closed bool
}

// newAsyncChunkHasher pipelines SHA-256 hashing of raw disk chunks on a
// background goroutine using a small recycled buffer ring (256 KiB) so large
// file loads never retain a duplicate copy of the entire file string/bytes.
func newAsyncChunkHasher(f *File) *asyncChunkHasher {
	const slots = 4
	done := make(chan struct{})
	f.sumReady = done
	ah := &asyncChunkHasher{
		in:   make(chan []byte, slots),
		free: make(chan []byte, slots),
		done: done,
	}
	for range slots {
		ah.free <- make([]byte, streamChunkSize)
	}
	go func() {
		defer close(done)
		h := sha256.New()
		for b := range ah.in {
			h.Write(b)
			ah.free <- b[:streamChunkSize]
		}
		copy(f.sum[:], h.Sum(nil))
	}()
	return ah
}

func (ah *asyncChunkHasher) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for off := 0; off < len(p); {
		buf := <-ah.free
		n := copy(buf, p[off:])
		ah.in <- buf[:n]
		off += n
	}
	return len(p), nil
}

func (ah *asyncChunkHasher) close() {
	if ah != nil && !ah.closed {
		ah.closed = true
		close(ah.in)
	}
}

func OpenPreferred(path string, enc, preferred Encoding) (string, *File, error) {
	in, current, err := openRegular(path)
	if err != nil {
		return "", nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), err)
	}
	defer in.Close()

	chunkBuf := make([]byte, streamChunkSize)
	n, eof, err := readFullChunk(in, chunkBuf)
	if err != nil {
		return "", nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), err)
	}
	first := chunkBuf[:n]
	if enc == "" {
		enc = detect(first)
		if enc == UTF8 && preferred != "" {
			enc = preferred
		}
	}
	format, ok := formats[enc]
	if !ok {
		return "", nil, ErrEncoding
	}

	asyncHash := current.Size() >= asyncDigestMinBytes
	var hasher io.Writer
	var shaHash interface {
		io.Writer
		Sum([]byte) []byte
	}
	var asyncFile *File
	var chunkHasher *asyncChunkHasher
	if asyncHash {
		asyncFile = &File{path: path}
		asyncFile.enc.Store(&enc)
		chunkHasher = newAsyncChunkHasher(asyncFile)
		defer chunkHasher.close()
		hasher = chunkHasher
	} else {
		shaHash = sha256.New()
		hasher = shaHash
	}
	var total int64

	if format.codec == nil {
		var out strings.Builder
		var pending [utf8.UTFMax]byte
		pendLen := 0
		grown := false
		firstChunk := true
		for {
			chunk := chunkBuf[:n]
			if len(chunk) > 0 {
				if hasher != nil {
					hasher.Write(chunk)
				}
				total += int64(len(chunk))
				data := chunk
				trimmed := 0
				if firstChunk {
					firstChunk = false
					if bytes.HasPrefix(data, []byte(bom)) {
						data = data[len(bom):]
						trimmed = len(bom)
					}
				}
				if bytes.IndexByte(data, 0) >= 0 {
					return "", nil, errNotText
				}
				if pendLen > 0 {
					take := min(len(data), utf8.UTFMax-pendLen)
					copy(pending[pendLen:], data[:take])
					merged := pending[:pendLen+take]
					if !utf8.FullRune(merged) {
						pendLen += take
						data = data[take:]
					} else {
						r, w := utf8.DecodeRune(merged)
						if r == utf8.RuneError && w == 1 {
							return "", nil, ErrEncoding
						}
						out.Write(pending[:w])
						data = data[w-pendLen:]
						pendLen = 0
					}
				}
				if len(data) > 0 {
					split := len(data)
					for i := 1; i <= utf8.UTFMax-1 && i <= len(data); i++ {
						if utf8.RuneStart(data[len(data)-i]) {
							if !utf8.FullRune(data[len(data)-i:]) {
								split = len(data) - i
							}
							break
						}
					}
					if !utf8.Valid(data[:split]) {
						return "", nil, ErrEncoding
					}
					if eof && split < len(data) {
						return "", nil, ErrEncoding
					}
					if !grown {
						grown = true
						want := int64(split)
						if !eof && current.Size()-int64(trimmed) > want {
							want = current.Size() - int64(trimmed)
						}
						if want > 0 && want <= math.MaxInt {
							out.Grow(int(want))
						}
					}
					out.Write(data[:split])
					pendLen = copy(pending[:], data[split:])
				}
			}
			if eof {
				break
			}
			n, eof, err = readFullChunk(in, chunkBuf)
			if err != nil {
				return "", nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), err)
			}
		}
		if pendLen > 0 {
			return "", nil, ErrEncoding
		}
		content := out.String()
		if asyncHash {
			asyncFile.size = total
			chunkHasher.close()
			return content, asyncFile, nil
		}
		var sum [sha256.Size]byte
		copy(sum[:], shaHash.Sum(nil))
		f := &File{path: path, sum: sum, size: total}
		f.enc.Store(&enc)
		return content, f, nil
	}

	isUTF16 := enc == UTF16LE || enc == UTF16BE
	if isUTF16 {
		if mark := detect(first); mark != UTF8 && mark != enc {
			return "", nil, ErrEncoding
		}
	}
	var utf16Odd bool
	var utf16Prev byte
	var raw []byte
	grown := false
	firstChunk := true
	for {
		chunk := chunkBuf[:n]
		if len(chunk) > 0 {
			if hasher != nil {
				hasher.Write(chunk)
			}
			total += int64(len(chunk))
			check := chunk
			if firstChunk {
				firstChunk = false
				if isUTF16 {
					check = bytes.TrimPrefix(check, []byte(format.prefix))
				}
			}
			if isUTF16 {
				if hasAlignedUTF16NUL(check, &utf16Odd, &utf16Prev) {
					return "", nil, errNotText
				}
			} else if bytes.IndexByte(check, 0) >= 0 {
				return "", nil, errNotText
			}
			if !grown {
				grown = true
				want := int64(len(chunk))
				if !eof && current.Size() > want {
					want = current.Size()
				}
				if want > 0 && want <= math.MaxInt {
					raw = make([]byte, 0, int(want))
				}
			}
			raw = append(raw, chunk...)
		}
		if eof {
			break
		}
		n, eof, err = readFullChunk(in, chunkBuf)
		if err != nil {
			return "", nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), err)
		}
	}
	content, err := decode(raw, enc)
	if err != nil {
		return "", nil, err
	}
	if asyncHash {
		asyncFile.size = total
		chunkHasher.close()
		return content, asyncFile, nil
	}
	var sum [sha256.Size]byte
	copy(sum[:], shaHash.Sum(nil))
	f := &File{path: path, sum: sum, size: total}
	f.enc.Store(&enc)
	return content, f, nil
}

func (f *File) Save(src io.WriterTo) error {
	return f.SaveAs(src, f.Encoding())
}

// SaveAs changes the file's encoding only after the atomic replacement succeeds.
func (f *File) SaveAs(src io.WriterTo, enc Encoding) error {
	_, err := f.SaveWithPrevious("", src, enc, nil)
	return err
}

// SaveTo writes to the destination approved in a native Save As dialog.
// A destination chosen over the original file must still match the revision
// we opened. Returning a separate File keeps the original intact on failure.
func (f *File) SaveTo(path string, src io.WriterTo, enc Encoding) (*File, error) {
	if path == "" {
		return nil, os.ErrInvalid
	}
	return f.SaveWithPrevious(path, src, enc, nil)
}

// SaveWithPrevious saves in place for an empty path. When requested, retain
// the exact bytes checked just before replacement, only on a successful save.
func (f *File) SaveWithPrevious(path string, src io.WriterTo, enc Encoding, previous *Version) (*File, error) {
	var history *HistoryCapture
	if previous != nil {
		history = &HistoryCapture{MaxSize: HistorySizeLimit}
	}
	saved, err := f.SaveWithHistory(path, src, enc, history)
	if err == nil && previous != nil {
		*previous = history.before
	}
	return saved, err
}

// SaveWithHistory captures both versions at the atomic save boundary. The
// exact saved bytes remain recoverable if the file is later deleted.
func (f *File) SaveWithHistory(path string, src io.WriterTo, enc Encoding, history *HistoryCapture) (*File, error) {
	if path == "" {
		if f.IsUntitled() {
			return nil, os.ErrInvalid
		}
		return f, f.write(src, enc, false, history)
	}
	dst := &File{path: path}
	_, err := os.Lstat(path)
	create := errors.Is(err, os.ErrNotExist)
	switch {
	case create:
	case err != nil:
		return nil, err
	case path == f.path:
		dst.sum, dst.size = f.digest(), f.size
		dst.enc.Store(f.enc.Load())
	default:
		oldSum, oldSize, _, _, err := hashFile(path, -1)
		if err != nil {
			return nil, fmt.Errorf("%s%w", loc.FilesOpenFailed(), err)
		}
		dst.sum, dst.size = oldSum, oldSize
	}
	if err := dst.write(src, enc, create, history); err != nil {
		return nil, err
	}
	return dst, nil
}

func (f *File) write(src io.WriterTo, enc Encoding, create bool, history *HistoryCapture) error {
	if _, ok := formats[enc]; !ok {
		return ErrEncoding
	}
	return f.replace(enc, create, history, func(w io.Writer) error {
		return encode(w, src, enc)
	})
}

type tempWriteError struct{ err error }

func (e tempWriteError) Error() string { return e.err.Error() }
func (e tempWriteError) Unwrap() error { return e.err }

type streamSaveWriter struct {
	bw      *bufio.Writer
	hasher  io.Writer
	capture *boundedBuffer
	written int64
}

func (w *streamSaveWriter) Write(p []byte) (int, error) {
	n, err := w.bw.Write(p)
	if n > 0 {
		w.hasher.Write(p[:n])
		w.capture.Write(p[:n])
		w.written += int64(n)
	}
	if err != nil {
		return n, tempWriteError{err}
	}
	return n, nil
}

func (f *File) replace(enc Encoding, create bool, history *HistoryCapture, writeBody func(io.Writer) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".mte-*")
	if err != nil {
		return fmt.Errorf("%s%w", loc.FilesCreateTempFailed(), err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if !create {
		if err := prepareReplacement(tmp, f.path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ErrChanged
			}
			return fmt.Errorf("%s%w", loc.FilesPermissionsFailed(), err)
		}
	}

	hasher := sha256.New()
	savedLimit := -1
	if history != nil {
		savedLimit = history.MaxSize
	}
	capSaved := newBoundedBuffer(savedLimit, min(f.size, int64(max(0, savedLimit))))
	bw := bufio.NewWriterSize(tmp, streamChunkSize)
	sw := &streamSaveWriter{bw: bw, hasher: hasher, capture: &capSaved}
	if err := writeBody(sw); err != nil {
		var twe tempWriteError
		if errors.As(err, &twe) {
			return fmt.Errorf("%s%w", loc.FilesWriteTempFailed(), twe.err)
		}
		return err
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("%s%w", loc.FilesWriteTempFailed(), err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("%s%w", loc.FilesWriteTempFailed(), err)
	}

	var sum [sha256.Size]byte
	copy(sum[:], hasher.Sum(nil))
	var prior, saved Version
	if history != nil && !capSaved.overflowed {
		saved = Version{path: f.path, encoding: enc, data: capSaved.data}
	}
	if !create {
		curSum := f.digest()
		priorLimit := -1
		if history != nil && sum != curSum {
			priorLimit = history.MaxSize
		}
		oldSum, _, mode, oldData, err := hashFile(f.path, priorLimit)
		if err != nil || oldSum != curSum {
			return ErrChanged
		}
		if mode&0222 == 0 {
			return errors.New(loc.FilesReadOnly())
		}
		if err := tmp.Chmod(mode); err != nil {
			return fmt.Errorf("%s%w", loc.FilesPermissionsFailed(), err)
		}
		if history != nil && sum != curSum && oldData != nil {
			format := detect(oldData)
			if known := f.enc.Load(); known != nil {
				format = *known
			}
			prior = Version{path: f.path, encoding: format, data: oldData}
		}
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("%s%w", loc.FilesCloseTempFailed(), err)
	}
	if create {
		// Publish the fully written file only if the name is still free.
		// Rename would silently replace a concurrently created file.
		err = workspace.PublishNew(tmp.Name(), f.path)
		if err != nil && !errors.Is(err, os.ErrExist) {
			// Some older filesystems support hard links but not an
			// exclusive rename. A link still never replaces a new entry.
			err = os.Link(tmp.Name(), f.path)
		}
	} else {
		err = osutil.ReplaceFile(tmp.Name(), f.path)
	}
	if err != nil {
		return fmt.Errorf("%s%w", loc.FilesReplaceFailed(), err)
	}
	if history != nil {
		history.before, history.after = prior, saved
	}
	f.WaitDigest()
	f.sum, f.sumReady, f.size = sum, nil, sw.written
	f.enc.Store(&enc)
	return nil
}
