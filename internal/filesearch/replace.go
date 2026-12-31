package filesearch

import (
	"context"
	"errors"
	"io"
	"time"

	"mte/internal/pagedfile"
)

// ReplaceOptions controls streaming ReplaceAll execution.
type ReplaceOptions struct {
	ChunkSize       int           // Reusable scan buffer size (default 256 KiB).
	MaxReplacements int64         // Optional cap on replacements (<= 0 means unlimited).
	ExpandTemplate  bool          // For ModeRegex, expand $1 / ${name} capture templates.
	BatchInterval   time.Duration // Minimum interval between progress callbacks (default 50ms).
	OnProgress      func(ReplaceProgress)
}

func (o ReplaceOptions) normalized() ReplaceOptions {
	if o.ChunkSize <= 0 {
		o.ChunkSize = DefaultScanChunkSize
	}
	if o.BatchInterval <= 0 {
		o.BatchInterval = DefaultBatchInterval
	}
	return o
}

// ReplaceProgress reports streaming replacement progress for UI status/progress bars.
type ReplaceProgress struct {
	Replacements int64
	BytesRead    int64
	BytesWritten int64
	TotalBytes   int64
	Done         bool
}

// ReplaceResult summarizes a completed ReplaceAll stream.
type ReplaceResult struct {
	Replacements int64
	BytesRead    int64
	BytesWritten int64
	Capped       bool
}

// ReplaceAll streams src through a single reusable scan buffer (bypassing the
// 64 KiB viewport LRU) and writes the replaced byte stream directly into w.
//
// Intended to compose directly with pagedfile.SaveAtomic or Store.SaveAndReopen
// so GB-scale global find-and-replace executes in O(1) memory even across
// millions of replacements.
func ReplaceAll(
	ctx context.Context,
	src Source,
	m *Matcher,
	replacement []byte,
	w io.Writer,
	opts ReplaceOptions,
) (ReplaceResult, error) {
	if src == nil || m == nil || w == nil {
		return ReplaceResult{}, errors.New("filesearch: nil source, matcher, or writer")
	}
	opts = opts.normalized()
	size := src.Size()
	var res ReplaceResult
	if size == 0 {
		if opts.OnProgress != nil {
			opts.OnProgress(ReplaceProgress{Done: true})
		}
		return res, nil
	}

	overlap := m.OverlapBytes()
	const wordCtx = 4
	tailGuard := overlap + wordCtx
	chunkSize := max(opts.ChunkSize, tailGuard+wordCtx+64)
	buf := make([]byte, chunkSize)
	var scratch []byte
	enc := m.Encoding()
	utf16Mode := enc.IsUTF16()

	// For non-UTF-8 encodings without regex template expansion, pre-encode the
	// UTF-8 replacement bytes once up front for zero overhead per match.
	encodedReplacement := replacement
	if !enc.IsUTF8Like() && !(opts.ExpandTemplate && m.Mode() == ModeRegex) {
		var encErr error
		encodedReplacement, encErr = enc.Encode(replacement)
		if encErr != nil {
			return ReplaceResult{}, encErr
		}
	}

	emitFrom := int64(0)
	writtenUpTo := int64(0)
	contentStart := int64(0)
	lastReport := time.Now()

	// Preserve leading BOM verbatim when replacing on BOM-prefixed encodings so
	// anchors like (?m)^ match cleanly at content start rather than before BOM.
	if len(enc.BOM()) > 0 && size >= int64(len(enc.BOM())) {
		var bomBuf [4]byte
		bomLen := len(enc.BOM())
		if bn, berr := src.ReadScanAt(bomBuf[:bomLen], 0); (berr == nil || berr == io.EOF) && bn == bomLen {
			if foundBOM := enc.DetectBOMPrefix(bomBuf[:bn]); foundBOM > 0 {
				n, werr := w.Write(bomBuf[:foundBOM])
				res.BytesWritten += int64(n)
				if werr != nil {
					return res, werr
				}
				contentStart = int64(foundBOM)
				emitFrom = contentStart
				writtenUpTo = contentStart
				res.BytesRead = contentStart
			}
		}
	}

	writeBytes := func(p []byte) error {
		if len(p) == 0 {
			return nil
		}
		n, err := w.Write(p)
		res.BytesWritten += int64(n)
		return err
	}

	for emitFrom < size {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		readOff := max(contentStart, emitFrom-wordCtx)
		if utf16Mode {
			readOff &^= 1
		}
		want := int64(len(buf))
		if rem := size - readOff; want > rem {
			want = rem
		}
		n, err := src.ReadScanAt(buf[:want], readOff)
		if err != nil && err != io.EOF {
			return res, err
		}
		if n == 0 {
			break
		}

		minLocal := int(emitFrom - readOff)
		chunkEnd := readOff + int64(n)
		maxLocal := n
		if chunkEnd < size {
			maxLocal = chooseForwardChunkCut(buf[:n], minLocal, tailGuard, wordCtx, m.LineAligned(), enc)
		}

		localWritten := int(writtenUpTo - readOff)
		var writeErr error
		hitCap := false

		m.ForEach(buf[:n], minLocal, maxLocal, &scratch, func(s, e int) bool {
			if s < localWritten {
				return true
			}
			if opts.MaxReplacements > 0 && res.Replacements >= opts.MaxReplacements {
				hitCap = true
				return false
			}
			if err := writeBytes(buf[localWritten:s]); err != nil {
				writeErr = err
				return false
			}
			rep := encodedReplacement
			if opts.ExpandTemplate && m.Mode() == ModeRegex {
				var expErr error
				rep, expErr = m.expandReplacement(buf[:n], s, e, replacement)
				if expErr != nil {
					writeErr = expErr
					return false
				}
			}
			if err := writeBytes(rep); err != nil {
				writeErr = err
				return false
			}
			localWritten = e
			writtenUpTo = readOff + int64(e)
			res.Replacements++
			return true
		})
		if writeErr != nil {
			return res, writeErr
		}

		if hitCap {
			res.Capped = true
			// Flush remainder of current chunk and copy the rest of src verbatim.
			if localWritten < n {
				if err := writeBytes(buf[localWritten:n]); err != nil {
					return res, err
				}
			}
			writtenUpTo = chunkEnd
			res.BytesRead = chunkEnd
			for writtenUpTo < size {
				if err := ctx.Err(); err != nil {
					return res, err
				}
				remWant := int64(len(buf))
				if rem := size - writtenUpTo; remWant > rem {
					remWant = rem
				}
				cn, cerr := src.ReadScanAt(buf[:remWant], writtenUpTo)
				if cn > 0 {
					if err := writeBytes(buf[:cn]); err != nil {
						return res, err
					}
					writtenUpTo += int64(cn)
					res.BytesRead = writtenUpTo
				}
				if cerr != nil && cerr != io.EOF {
					return res, cerr
				}
				if cn == 0 {
					break
				}
			}
			break
		}

		if chunkEnd >= size {
			if localWritten < n {
				if err := writeBytes(buf[localWritten:n]); err != nil {
					return res, err
				}
			}
			writtenUpTo = chunkEnd
			res.BytesRead = chunkEnd
			emitFrom = size
		} else {
			nextEmit := readOff + int64(maxLocal)
			if nextEmit <= emitFrom {
				nextEmit = emitFrom + int64(enc.UnitBytes())
			}
			if writtenUpTo < nextEmit {
				flushTo := int(nextEmit - readOff)
				if err := writeBytes(buf[localWritten:flushTo]); err != nil {
					return res, err
				}
				writtenUpTo = nextEmit
			}
			res.BytesRead = writtenUpTo
			emitFrom = writtenUpTo
		}

		if opts.OnProgress != nil && time.Since(lastReport) >= opts.BatchInterval {
			lastReport = time.Now()
			opts.OnProgress(ReplaceProgress{
				Replacements: res.Replacements,
				BytesRead:    res.BytesRead,
				BytesWritten: res.BytesWritten,
				TotalBytes:   size,
			})
		}
	}

	if opts.OnProgress != nil {
		opts.OnProgress(ReplaceProgress{
			Replacements: res.Replacements,
			BytesRead:    res.BytesRead,
			BytesWritten: res.BytesWritten,
			TotalBytes:   size,
			Done:         true,
		})
	}
	return res, nil
}

// ReplaceAllInDocument streams ReplaceAll over doc into an atomic sibling temp
// file via doc.SaveTransformed, then reopens the backing file, resets
// PieceTable, and rebuilds the initial SparseIndex viewport.
//
// Call doc.StartBackgroundIndex afterwards if !doc.IndexProgress().Complete.
func ReplaceAllInDocument(
	ctx context.Context,
	doc *pagedfile.Document,
	m *Matcher,
	replacement []byte,
	saveOpts pagedfile.SaveOptions,
	replaceOpts ReplaceOptions,
) (ReplaceResult, pagedfile.Fingerprint, error) {
	if doc == nil || m == nil {
		return ReplaceResult{}, pagedfile.Fingerprint{}, errors.New("filesearch: nil document or matcher")
	}
	var res ReplaceResult
	fp, err := doc.SaveTransformed(ctx, saveOpts, func(w io.Writer) error {
		var rerr error
		res, rerr = ReplaceAll(ctx, DocumentSource(doc), m, replacement, w, replaceOpts)
		return rerr
	})
	return res, fp, err
}
