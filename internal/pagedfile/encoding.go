package pagedfile

import (
	"bytes"
	"errors"
	"io"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/gogs/chardet"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

// Encoding identifies the character encoding of a text file, matching MTE's
// supported encoding set.
type Encoding string

const (
	// EncodingAuto requests automatic encoding detection from the initial file sample.
	EncodingAuto        Encoding = ""
	EncodingUTF8        Encoding = "UTF-8"
	EncodingUTF8BOM     Encoding = "UTF-8 BOM"
	EncodingUTF16LE     Encoding = "UTF-16 LE"
	EncodingUTF16BE     Encoding = "UTF-16 BE"
	EncodingGBK         Encoding = "GBK"
	EncodingGB18030     Encoding = "GB18030"
	EncodingBig5        Encoding = "Big5"
	EncodingWindows1252 Encoding = "Windows 1252"
)

// ErrUnsupportedEncoding is returned when an unknown Encoding is requested or
// when text cannot be encoded into the target encoding.
var ErrUnsupportedEncoding = errors.New("pagedfile: unsupported encoding")

const encodingDetectSampleBytes = 64 << 10

var (
	bomUTF8    = []byte{0xEF, 0xBB, 0xBF}
	bomUTF16LE = []byte{0xFF, 0xFE}
	bomUTF16BE = []byte{0xFE, 0xFF}
)

// BOM returns the canonical byte-order mark prefix for enc, or nil if none.
func (e Encoding) BOM() []byte {
	switch e {
	case EncodingUTF8BOM:
		return bomUTF8
	case EncodingUTF16LE:
		return bomUTF16LE
	case EncodingUTF16BE:
		return bomUTF16BE
	default:
		return nil
	}
}

// UnitBytes returns the minimum code-unit alignment in bytes (2 for UTF-16, 1 otherwise).
func (e Encoding) UnitBytes() int {
	if e == EncodingUTF16LE || e == EncodingUTF16BE {
		return 2
	}
	return 1
}

// IsUTF16 reports whether enc is UTF-16 LE or UTF-16 BE.
func (e Encoding) IsUTF16() bool {
	return e == EncodingUTF16LE || e == EncodingUTF16BE
}

// IsUTF8Like reports whether enc uses raw UTF-8 byte representation (with or without BOM).
func (e Encoding) IsUTF8Like() bool {
	return e == EncodingAuto || e == EncodingUTF8 || e == EncodingUTF8BOM
}

// IsMBCS reports whether enc is a variable-width East Asian MBCS (GBK, GB18030, Big5).
func (e Encoding) IsMBCS() bool {
	return e == EncodingGBK || e == EncodingGB18030 || e == EncodingBig5
}

func (e Encoding) codec() (encoding.Encoding, bool) {
	switch e {
	case EncodingAuto, EncodingUTF8, EncodingUTF8BOM:
		return nil, true
	case EncodingUTF16LE:
		return unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM), true
	case EncodingUTF16BE:
		return unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM), true
	case EncodingGBK:
		return simplifiedchinese.GBK, true
	case EncodingGB18030:
		return simplifiedchinese.GB18030, true
	case EncodingBig5:
		return traditionalchinese.Big5, true
	case EncodingWindows1252:
		return charmap.Windows1252, true
	default:
		return nil, false
	}
}

// Decode converts raw bytes in encoding e into UTF-8 bytes.
// Callers should strip any leading BOM before calling Decode if undesired.
func (e Encoding) Decode(raw []byte) ([]byte, error) {
	codec, ok := e.codec()
	if !ok {
		return nil, ErrUnsupportedEncoding
	}
	if codec == nil {
		return bytes.Clone(raw), nil
	}
	if len(raw) == 0 {
		return nil, nil
	}
	return codec.NewDecoder().Bytes(raw)
}

// DecodeString converts raw bytes in encoding e into a UTF-8 string.
func (e Encoding) DecodeString(raw []byte) (string, error) {
	codec, ok := e.codec()
	if !ok {
		return "", ErrUnsupportedEncoding
	}
	if codec == nil {
		return string(raw), nil
	}
	if len(raw) == 0 {
		return "", nil
	}
	b, err := codec.NewDecoder().Bytes(raw)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Encode converts UTF-8 bytes into raw bytes in encoding e (without prepending a BOM).
func (e Encoding) Encode(utf8Bytes []byte) ([]byte, error) {
	codec, ok := e.codec()
	if !ok {
		return nil, ErrUnsupportedEncoding
	}
	if codec == nil {
		return bytes.Clone(utf8Bytes), nil
	}
	if len(utf8Bytes) == 0 {
		return nil, nil
	}
	out, err := codec.NewEncoder().Bytes(utf8Bytes)
	if err != nil {
		return nil, ErrUnsupportedEncoding
	}
	return out, nil
}

// EncodeString converts a UTF-8 string into raw bytes in encoding e (without BOM).
func (e Encoding) EncodeString(s string) ([]byte, error) {
	return e.Encode([]byte(s))
}

// DetectBOMPrefix returns the length of e's BOM prefix present at the start of raw (0 if absent).
func (e Encoding) DetectBOMPrefix(raw []byte) int {
	bom := e.BOM()
	if len(bom) > 0 && bytes.HasPrefix(raw, bom) {
		return len(bom)
	}
	return 0
}

// DetectEncoding samples at most the first 64 KiB of src via ReadRawAt (never
// polluting the 64 KiB viewport LRU) and returns the detected Encoding and BOM
// byte length.
func DetectEncoding(src ByteSource) (Encoding, int, error) {
	if src == nil {
		return EncodingUTF8, 0, errors.New("pagedfile: nil source")
	}
	size := src.Size()
	if size == 0 {
		return EncodingUTF8, 0, nil
	}
	sampleLen := int(min(size, int64(encodingDetectSampleBytes)))
	buf := make([]byte, sampleLen)
	n, err := src.ReadRawAt(buf, 0)
	if err != nil && err != io.EOF {
		return EncodingUTF8, 0, err
	}
	enc, bomLen := DetectEncodingBytes(buf[:n], size > int64(n))
	return enc, bomLen, nil
}

// DetectEncodingBytes detects the encoding and BOM byte length from a file
// prefix sample. Set truncatedSample to true when sample is shorter than the
// full file so trailing partial multi-byte sequences at the sample cut are ignored.
func DetectEncodingBytes(sample []byte, truncatedSample bool) (Encoding, int) {
	if len(sample) == 0 {
		return EncodingUTF8, 0
	}
	// 1. Explicit BOM detection.
	if bytes.HasPrefix(sample, bomUTF8) {
		return EncodingUTF8BOM, len(bomUTF8)
	}
	if bytes.HasPrefix(sample, bomUTF16LE) {
		return EncodingUTF16LE, len(bomUTF16LE)
	}
	if bytes.HasPrefix(sample, bomUTF16BE) {
		return EncodingUTF16BE, len(bomUTF16BE)
	}

	// 2. BOM-less UTF-16 heuristic (NUL bytes strongly concentrated on odd or even offsets).
	if utf16Enc, ok := detectBOMlessUTF16(sample); ok {
		return utf16Enc, 0
	}

	// 3. Valid UTF-8 fast check (trim incomplete trailing sequence if sampled).
	utf8Sample := sample
	if truncatedSample {
		utf8Sample = trimIncompleteUTF8(utf8Sample)
	}
	if bytes.IndexByte(utf8Sample, 0) < 0 && utf8.Valid(utf8Sample) {
		return EncodingUTF8, 0
	}

	// If NUL bytes exist (and not UTF-16), treat as binary / raw UTF-8 passthrough.
	if bytes.IndexByte(sample, 0) >= 0 {
		return EncodingUTF8, 0
	}

	// 4. Statistical detection via chardet + strict round-trip validation on sample.
	results, _ := chardet.NewTextDetector().DetectAll(sample)
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Confidence != results[j].Confidence {
			return results[i].Confidence > results[j].Confidence
		}
		return charsetTieBreakRank(results[i].Charset) < charsetTieBreakRank(results[j].Charset)
	})
	var candidates []Encoding
	seen := make(map[Encoding]bool, 4)
	addCandidate := func(e Encoding) {
		if !seen[e] {
			seen[e] = true
			candidates = append(candidates, e)
		}
	}
	for _, r := range results {
		if r.Confidence < 15 {
			continue
		}
		switch normalizeCharsetName(r.Charset) {
		case "gb18030", "gbk", "gb2312":
			addCandidate(EncodingGBK)
			addCandidate(EncodingGB18030)
		case "big5":
			addCandidate(EncodingBig5)
		case "iso88591", "windows1252":
			addCandidate(EncodingWindows1252)
		}
	}
	// Fallback order for short non-UTF-8 samples where chardet has low confidence.
	addCandidate(EncodingGBK)
	addCandidate(EncodingGB18030)
	addCandidate(EncodingBig5)
	addCandidate(EncodingWindows1252)

	for _, cand := range candidates {
		check := sample
		if truncatedSample {
			check = cand.TrimTruncated(check)
		}
		if strictValidSample(check, cand) {
			return cand, 0
		}
	}
	return EncodingUTF8, 0
}

func detectBOMlessUTF16(sample []byte) (Encoding, bool) {
	n := len(sample) &^ 1
	if n < 8 {
		return EncodingAuto, false
	}
	var evenNul, oddNul int
	pairs := n / 2
	for i := 0; i < n; i += 2 {
		if sample[i] == 0 {
			evenNul++
		}
		if sample[i+1] == 0 {
			oddNul++
		}
	}
	// Require strong asymmetry: at least 25% of one lane is NUL and <=5% of the other.
	if oddNul*4 >= pairs && evenNul*20 <= pairs {
		return EncodingUTF16LE, true
	}
	if evenNul*4 >= pairs && oddNul*20 <= pairs {
		return EncodingUTF16BE, true
	}
	return EncodingAuto, false
}

func normalizeCharsetName(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func charsetTieBreakRank(charset string) int {
	switch normalizeCharsetName(charset) {
	case "gb18030", "gbk", "gb2312":
		return 1
	case "big5":
		return 2
	case "windows1252", "iso88591":
		return 3
	default:
		return 4
	}
}

func strictValidSample(sample []byte, enc Encoding) bool {
	if len(sample) == 0 {
		return true
	}
	if enc == EncodingGB18030 && !validGB18030Sample(sample) {
		return false
	}
	codec, ok := enc.codec()
	if !ok || codec == nil {
		return utf8.Valid(sample)
	}
	decoded, err := codec.NewDecoder().Bytes(sample)
	if err != nil {
		return false
	}
	// Reject if decoder inserted U+FFFD replacement characters.
	if bytes.Contains(decoded, []byte("\ufffd")) {
		return false
	}
	return true
}

func validGB18030Sample(b []byte) bool {
	for i := 0; i+1 < len(b); i++ {
		if b[i] <= 0x80 {
			continue
		}
		i++
		if b[i] < 0x40 {
			if b[i] < '0' || b[i] > '9' {
				return false
			}
			i += 2
		}
	}
	return true
}

// TrimTruncated strips any incomplete trailing character/code-unit sequence
// from raw after a byte-capped truncation, preserving valid character boundaries
// for UTF-8, UTF-16 LE/BE (including surrogate pairs), GBK, GB18030, and Big5.
func (e Encoding) TrimTruncated(raw []byte) []byte {
	if len(raw) == 0 {
		return raw
	}
	switch e {
	case EncodingAuto, EncodingUTF8, EncodingUTF8BOM:
		return trimIncompleteUTF8(raw)
	case EncodingWindows1252:
		return raw
	case EncodingUTF16LE, EncodingUTF16BE:
		n := len(raw) &^ 1
		if n < 2 {
			return raw[:0]
		}
		var last uint16
		if e == EncodingUTF16LE {
			last = uint16(raw[n-2]) | uint16(raw[n-1])<<8
		} else {
			last = uint16(raw[n-2])<<8 | uint16(raw[n-1])
		}
		// Strip trailing unpaired high surrogate (0xD800..0xDBFF).
		if last >= 0xD800 && last <= 0xDBFF {
			n -= 2
		}
		return raw[:n]
	case EncodingGBK, EncodingGB18030, EncodingBig5:
		return trimIncompleteMBCS(raw, e)
	default:
		return raw
	}
}

// CharLenAt returns the raw byte length of the character starting at raw[pos]
// for encoding e (returns 0 if raw[pos:] is incomplete at the end of raw).
func (e Encoding) CharLenAt(raw []byte, pos int) int {
	if pos < 0 || pos >= len(raw) {
		return 0
	}
	switch e {
	case EncodingAuto, EncodingUTF8, EncodingUTF8BOM:
		if !utf8.FullRune(raw[pos:]) {
			return 0
		}
		_, w := utf8.DecodeRune(raw[pos:])
		return max(1, w)
	case EncodingWindows1252:
		return 1
	case EncodingUTF16LE, EncodingUTF16BE:
		if pos+2 > len(raw) {
			return 0
		}
		var u uint16
		if e == EncodingUTF16LE {
			u = uint16(raw[pos]) | uint16(raw[pos+1])<<8
		} else {
			u = uint16(raw[pos])<<8 | uint16(raw[pos+1])
		}
		if u >= 0xD800 && u <= 0xDBFF {
			if pos+4 > len(raw) {
				return 0
			}
			var low uint16
			if e == EncodingUTF16LE {
				low = uint16(raw[pos+2]) | uint16(raw[pos+3])<<8
			} else {
				low = uint16(raw[pos+2])<<8 | uint16(raw[pos+3])
			}
			if low >= 0xDC00 && low <= 0xDFFF {
				return 4
			}
		}
		return 2
	case EncodingGBK, EncodingBig5:
		if raw[pos] < 0x80 {
			return 1
		}
		if pos+2 > len(raw) {
			return 0
		}
		return 2
	case EncodingGB18030:
		if raw[pos] < 0x80 {
			return 1
		}
		if pos+2 > len(raw) {
			return 0
		}
		b2 := raw[pos+1]
		if b2 >= 0x30 && b2 <= 0x39 {
			if pos+4 > len(raw) {
				return 0
			}
			return 4
		}
		return 2
	default:
		return 1
	}
}

// IsCharBoundary reports whether byte offset pos within raw is a valid
// character start boundary for encoding e.
//
// For GBK / GB18030 / Big5, every byte < 0x30 is mathematically guaranteed to
// be a standalone ASCII character (never a trail byte), so verification only
// scans back to the nearest byte < 0x30.
func (e Encoding) IsCharBoundary(raw []byte, pos int) bool {
	if pos <= 0 || pos >= len(raw) {
		return pos == 0 || pos == len(raw)
	}
	switch e {
	case EncodingAuto, EncodingUTF8, EncodingUTF8BOM:
		return utf8.RuneStart(raw[pos])
	case EncodingWindows1252:
		return true
	case EncodingUTF16LE, EncodingUTF16BE:
		if pos%2 != 0 {
			return false
		}
		// Ensure pos is not pointing at the low surrogate of a surrogate pair.
		var u uint16
		if e == EncodingUTF16LE {
			u = uint16(raw[pos]) | uint16(raw[pos+1])<<8
		} else {
			u = uint16(raw[pos])<<8 | uint16(raw[pos+1])
		}
		if u >= 0xDC00 && u <= 0xDFFF && pos >= 2 {
			var prev uint16
			if e == EncodingUTF16LE {
				prev = uint16(raw[pos-2]) | uint16(raw[pos-1])<<8
			} else {
				prev = uint16(raw[pos-2])<<8 | uint16(raw[pos-1])
			}
			if prev >= 0xD800 && prev <= 0xDBFF {
				return false
			}
		}
		return true
	case EncodingGBK, EncodingGB18030, EncodingBig5:
		// Walk backward to the nearest guaranteed boundary (byte < 0x30).
		anchor := pos
		for anchor > 0 && raw[anchor-1] >= 0x30 {
			anchor--
		}
		i := anchor
		for i < pos {
			w := e.CharLenAt(raw, i)
			if w <= 0 {
				return false
			}
			i += w
		}
		return i == pos
	default:
		return true
	}
}

// DecodeWithOffsetMap decodes raw bytes in encoding e into UTF-8 bytes and
// returns a parallel slice rawOffsets of length len(utf8Buf)+1 where
// rawOffsets[k] is the starting raw byte offset in raw corresponding to UTF-8
// byte k (and rawOffsets[len(utf8Buf)] == len(raw)).
//
// Used by filesearch to map UTF-8 regex / Unicode matches back to exact raw
// byte offsets in non-UTF-8 files.
func (e Encoding) DecodeWithOffsetMap(raw []byte) (utf8Buf []byte, rawOffsets []int) {
	if len(raw) == 0 {
		return nil, []int{0}
	}
	if e.IsUTF8Like() {
		rawOffsets = make([]int, len(raw)+1)
		for i := range raw {
			rawOffsets[i] = i
		}
		rawOffsets[len(raw)] = len(raw)
		return raw, rawOffsets
	}

	utf8Buf = make([]byte, 0, len(raw))
	rawOffsets = make([]int, 0, len(raw)+1)

	if e.IsUTF16() {
		bigEndian := e == EncodingUTF16BE
		i := 0
		for i+1 < len(raw) {
			var u uint16
			if bigEndian {
				u = uint16(raw[i])<<8 | uint16(raw[i+1])
			} else {
				u = uint16(raw[i]) | uint16(raw[i+1])<<8
			}
			startOff := i
			var r rune
			if u >= 0xD800 && u <= 0xDBFF && i+3 < len(raw) {
				var low uint16
				if bigEndian {
					low = uint16(raw[i+2])<<8 | uint16(raw[i+3])
				} else {
					low = uint16(raw[i+2]) | uint16(raw[i+3])<<8
				}
				if low >= 0xDC00 && low <= 0xDFFF {
					r = utf16.DecodeRune(rune(u), rune(low))
					i += 4
				} else {
					r = utf8.RuneError
					i += 2
				}
			} else {
				r = rune(u)
				if u >= 0xDC00 && u <= 0xDFFF {
					r = utf8.RuneError
				}
				i += 2
			}
			prevLen := len(utf8Buf)
			utf8Buf = utf8.AppendRune(utf8Buf, r)
			for k := prevLen; k < len(utf8Buf); k++ {
				rawOffsets = append(rawOffsets, startOff)
			}
		}
		rawOffsets = append(rawOffsets, i)
		return utf8Buf, rawOffsets
	}

	// Single-byte (Windows-1252) or MBCS (GBK / GB18030 / Big5).
	codec, ok := e.codec()
	if !ok || codec == nil {
		rawOffsets = make([]int, len(raw)+1)
		for i := range raw {
			rawOffsets[i] = i
		}
		rawOffsets[len(raw)] = len(raw)
		return raw, rawOffsets
	}
	dec := codec.NewDecoder()
	var tmp [8]byte
	i := 0
	for i < len(raw) {
		if raw[i] < 0x80 {
			utf8Buf = append(utf8Buf, raw[i])
			rawOffsets = append(rawOffsets, i)
			i++
			continue
		}
		w := e.CharLenAt(raw, i)
		if w <= 0 {
			// Incomplete trailing sequence at end of chunk: stop cleanly.
			break
		}
		dec.Reset()
		nDst, _, _ := dec.Transform(tmp[:], raw[i:i+w], true)
		if nDst == 0 {
			prevLen := len(utf8Buf)
			utf8Buf = utf8.AppendRune(utf8Buf, utf8.RuneError)
			for k := prevLen; k < len(utf8Buf); k++ {
				rawOffsets = append(rawOffsets, i)
			}
		} else {
			utf8Buf = append(utf8Buf, tmp[:nDst]...)
			for k := 0; k < nDst; k++ {
				rawOffsets = append(rawOffsets, i)
			}
		}
		i += w
	}
	rawOffsets = append(rawOffsets, i)
	return utf8Buf, rawOffsets
}

func trimIncompleteMBCS(raw []byte, enc Encoding) []byte {
	n := len(raw)
	// Walk back to the nearest guaranteed ASCII boundary (< 0x30).
	anchor := n
	for anchor > 0 && raw[anchor-1] >= 0x30 {
		anchor--
	}
	i := anchor
	for i < n {
		w := enc.CharLenAt(raw, i)
		if w <= 0 {
			return raw[:i]
		}
		i += w
	}
	return raw
}
