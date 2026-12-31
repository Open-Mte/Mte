package pagedfile

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"mte/internal/osutil"
)

const defaultSaveBufferSize = 256 << 10

// SaveOptions controls SaveAtomic and Store.SaveAndReopen behavior.
type SaveOptions struct {
	// Expected, when non-nil and Valid, verifies that the target file has not
	// changed externally on disk before overwriting unless Force is true.
	Expected *Fingerprint
	// Force bypasses external modification checks.
	Force bool
	// Mode sets the file permission when creating a new file (defaults to 0o644
	// or the existing target file's permissions).
	Mode os.FileMode
	// BufferSize sets the bufio.Writer size (defaults to 256 KiB).
	BufferSize int
	// OnProgress is invoked periodically with total bytes written so far.
	OnProgress func(written int64)
}

// resolveSaveTarget follows symlinks when path already exists as a symlink so
// atomic renames update the target file instead of replacing the symlink itself.
func resolveSaveTarget(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return path, nil
		}
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		if os.IsNotExist(err) {
			// Dangling symlink: resolve relative link target directly.
			link, lerr := os.Readlink(path)
			if lerr != nil {
				return "", lerr
			}
			if !filepath.IsAbs(link) {
				link = filepath.Join(filepath.Dir(path), link)
			}
			return filepath.Clean(link), nil
		}
		return "", err
	}
	return resolved, nil
}

// stageTempFile verifies external changes, creates a sibling temporary file in
// target's directory, streams writeFn into it, syncs, and closes the temp file.
// On success the caller owns removing or renaming tmpPath.
func stageTempFile(ctx context.Context, target string, opts SaveOptions, writeFn func(w io.Writer) error) (tmpPath string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	mode := opts.Mode
	targetExisted := false
	if info, statErr := os.Stat(target); statErr == nil {
		targetExisted = true
		if mode == 0 {
			mode = info.Mode().Perm()
		}
		if !opts.Force && opts.Expected != nil && opts.Expected.Valid {
			if err := verifyUnchanged(target, *opts.Expected); err != nil {
				return "", err
			}
		}
	} else if !os.IsNotExist(statErr) {
		return "", statErr
	}
	if mode == 0 {
		mode = 0o644
	}

	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".mte-paged-*")
	if err != nil {
		return "", err
	}
	tmpPath = tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if targetExisted {
		if err := osutil.PreserveFileACL(tmp, target); err != nil {
			return "", err
		}
	}

	bufSize := opts.BufferSize
	if bufSize <= 0 {
		bufSize = defaultSaveBufferSize
	}
	cw := &contextProgressWriter{
		ctx:        ctx,
		dst:        tmp,
		onProgress: opts.OnProgress,
		step:       int64(bufSize),
	}
	bw := bufio.NewWriterSize(cw, bufSize)
	if err := writeFn(bw); err != nil {
		return "", err
	}
	if err := bw.Flush(); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if opts.OnProgress != nil && cw.written != cw.lastReport {
		opts.OnProgress(cw.written)
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Chmod(mode); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	cleanup = false
	return tmpPath, nil
}

// SaveAtomic streams content written by writeFn into a sibling temporary file,
// syncs it to disk, preserves file permissions and symlinks, and atomically
// renames it over path. It returns the resulting file Fingerprint.
func SaveAtomic(ctx context.Context, path string, opts SaveOptions, writeFn func(w io.Writer) error) (Fingerprint, error) {
	target, err := resolveSaveTarget(path)
	if err != nil {
		return Fingerprint{}, err
	}
	tmpPath, err := stageTempFile(ctx, target, opts, writeFn)
	if err != nil {
		return Fingerprint{}, err
	}
	if err := osutil.ReplaceFile(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return Fingerprint{}, err
	}
	return fingerprintFile(target)
}

// SaveAndReopen atomically saves new content over the Store's backing file in a
// cross-platform-safe way (including Windows, where replacing an open file
// requires releasing the read handle first):
//  1. Streams writeFn into a sibling temp file while the Store remains readable.
//  2. Closes the old file handle, atomically renames the temp file into place,
//     and immediately reopens the new file handle while invalidating stale cache pages.
//
// If Expected is nil in opts, the Store's current Fingerprint is used automatically.
func (s *Store) SaveAndReopen(ctx context.Context, opts SaveOptions, writeFn func(w io.Writer) error) (Fingerprint, error) {
	return s.saveAndReopenHooked(ctx, opts, writeFn, nil)
}

// saveAndReopenHooked executes SaveAndReopen with an optional commitHook invoked
// after the temp file is staged and closed, right around the atomic rename and
// reopen step. PieceTable uses this to verify no concurrent edits occurred
// during streaming write and reset atomically without holding locks during I/O.
func (s *Store) saveAndReopenHooked(
	ctx context.Context,
	opts SaveOptions,
	writeFn func(w io.Writer) error,
	commitHook func(commit func() (Fingerprint, error)) (Fingerprint, error),
) (Fingerprint, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return Fingerprint{}, ErrClosed
	}
	path := s.path
	curFP := s.fingerprint
	s.mu.Unlock()

	if path == "" {
		return Fingerprint{}, errors.New("pagedfile: SaveAndReopen requires a file-backed store")
	}
	if opts.Expected == nil && !opts.Force {
		opts.Expected = &curFP
	}
	target, err := resolveSaveTarget(path)
	if err != nil {
		return Fingerprint{}, err
	}
	tmpPath, err := stageTempFile(ctx, target, opts, writeFn)
	if err != nil {
		return Fingerprint{}, err
	}

	commit := func() (Fingerprint, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			_ = os.Remove(tmpPath)
			return Fingerprint{}, ErrClosed
		}
		if s.file != nil {
			_ = s.file.Close()
			s.file = nil
			s.reader = nil
		}
		if err := osutil.ReplaceFile(tmpPath, target); err != nil {
			_ = os.Remove(tmpPath)
			// Best-effort reopen of the previous file so Store stays usable;
			// if reopen also fails, mark Store closed to avoid nil dereferences.
			if f, rerr := osutil.OpenReadShared(path); rerr == nil {
				s.file = f
				s.reader = f
				s.generation++
				if info, serr := f.Stat(); serr == nil {
					s.fileInfo = info
					s.size = info.Size()
				}
			} else {
				s.closed = true
				s.clearCacheLocked()
			}
			return Fingerprint{}, err
		}
		f, err := osutil.OpenReadShared(path)
		if err != nil {
			s.closed = true
			s.clearCacheLocked()
			return Fingerprint{}, err
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			s.closed = true
			s.clearCacheLocked()
			return Fingerprint{}, err
		}
		fp, err := computeFingerprint(f, info.Size(), info.ModTime().UnixNano())
		if err != nil {
			_ = f.Close()
			s.closed = true
			s.clearCacheLocked()
			return Fingerprint{}, err
		}
		s.file = f
		s.reader = f
		s.fileInfo = info
		s.size = info.Size()
		s.fingerprint = fp
		s.clearCacheLocked()
		return fp, nil
	}

	if commitHook != nil {
		fp, err := commitHook(commit)
		if err != nil {
			_ = os.Remove(tmpPath)
		}
		return fp, err
	}
	return commit()
}

func fingerprintFile(path string) (Fingerprint, error) {
	f, err := osutil.OpenReadShared(path)
	if err != nil {
		return Fingerprint{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Fingerprint{}, err
	}
	return computeFingerprint(f, info.Size(), info.ModTime().UnixNano())
}

func verifyUnchanged(path string, expected Fingerprint) error {
	f, err := osutil.OpenReadShared(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() != expected.Size {
		return ErrExternalModified
	}
	// Always verify the lightweight 8 KiB head+tail sample so rapid same-size
	// external edits within a coarse Windows mtime tick are never missed.
	cur, err := computeFingerprint(f, info.Size(), info.ModTime().UnixNano())
	if err != nil {
		return err
	}
	if cur.HeadHash != expected.HeadHash || cur.TailHash != expected.TailHash {
		return ErrExternalModified
	}
	return nil
}

type contextProgressWriter struct {
	ctx        context.Context
	dst        io.Writer
	onProgress func(int64)
	step       int64
	written    int64
	lastReport int64
}

func (w *contextProgressWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := w.dst.Write(p)
	w.written += int64(n)
	if w.onProgress != nil && w.written-w.lastReport >= w.step {
		w.lastReport = w.written
		w.onProgress(w.written)
	}
	return n, err
}
