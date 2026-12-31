package filesearch

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"mte/internal/pagedfile"
)

// MatchMode selects how a Query matches bytes.
type MatchMode uint8

const (
	// ModeLiteral matches a literal UTF-8 text string.
	ModeLiteral MatchMode = iota
	// ModeRegex matches a Go (RE2) regular expression.
	ModeRegex
	// ModeBytes matches an exact raw byte sequence (for Hex editors).
	ModeBytes
)

var (
	// ErrEmptyPattern is returned when compiling a Query with an empty pattern.
	ErrEmptyPattern = errors.New("filesearch: empty search pattern")
	// ErrInvalidPattern is returned when a regex or hex byte pattern is invalid.
	ErrInvalidPattern = errors.New("filesearch: invalid search pattern")
)

// Query describes what to search for.
type Query struct {
	Mode          MatchMode
	Pattern       string             // Used by ModeLiteral and ModeRegex (always UTF-8).
	Bytes         []byte             // Used by ModeBytes.
	CaseSensitive bool               // Applies to ModeLiteral and ModeRegex.
	WholeWord     bool               // Applies to ModeLiteral and ModeRegex.
	Encoding      pagedfile.Encoding // Optional file encoding (default UTF-8; ignored by ModeBytes).
}

// ParseHexPattern parses a whitespace-separated or compact hexadecimal string
// such as "DE AD BE EF" or "deadbeef" into raw bytes for ModeBytes.
func ParseHexPattern(s string) ([]byte, error) {
	var clean strings.Builder
	clean.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '_' || c == '-' {
			continue
		}
		clean.WriteByte(c)
	}
	str := clean.String()
	if str == "" {
		return nil, ErrEmptyPattern
	}
	if len(str)%2 != 0 {
		return nil, fmt.Errorf("%w: odd number of hex digits", ErrInvalidPattern)
	}
	out, err := hex.DecodeString(str)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidPattern, err)
	}
	return out, nil
}

// Matcher is a compiled, immutable search matcher safe for concurrent use
// across goroutines (callers supply their own reusable scratch slice).
type Matcher struct {
	mode          MatchMode
	enc           pagedfile.Encoding
	caseSensitive bool
	wholeWord     bool

	// Exact or ASCII-folded literal needle for SIMD bytes.Index fast path.
	needle       []byte
	asciiFold    bool
	decodeChunk  bool // True when non-UTF-8 chunk must be decoded to UTF-8 with offset map.
	minOverlap   int
	re           *regexp.Regexp
	reCont       *regexp.Regexp // Continuation regex consuming 1 real preceding rune when pos > 0.
	lineAligned  bool           // True for single-line regexes (or non-UTF-8 decoded queries) to align chunk cuts on '\n'.
	prefilter    []byte
	prefilterLow bool
}

// Compile validates and compiles q into a Matcher.
func Compile(q Query) (*Matcher, error) {
	enc := q.Encoding
	if enc == pagedfile.EncodingAuto {
		enc = pagedfile.EncodingUTF8
	}
	m := &Matcher{
		mode:          q.Mode,
		enc:           enc,
		caseSensitive: q.CaseSensitive,
		wholeWord:     q.WholeWord,
	}
	switch q.Mode {
	case ModeBytes:
		if len(q.Bytes) == 0 {
			return nil, ErrEmptyPattern
		}
		m.enc = pagedfile.EncodingUTF8
		m.needle = bytes.Clone(q.Bytes)
		m.caseSensitive = true
		m.wholeWord = false
		return m, nil

	case ModeLiteral:
		if q.Pattern == "" {
			return nil, ErrEmptyPattern
		}
		if enc.IsUTF8Like() {
			if q.CaseSensitive {
				m.needle = []byte(q.Pattern)
				return m, nil
			}
			if isASCIIString(q.Pattern) {
				m.needle = asciiLowerBytes([]byte(q.Pattern))
				m.asciiFold = true
				return m, nil
			}
			re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(q.Pattern))
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrInvalidPattern, err)
			}
			m.re = re
			// Non-ASCII case-insensitive literals may expand/contract slightly under
			// Unicode folding; guarantee overlap covers the full pattern length.
			m.minOverlap = max(256, len(q.Pattern)*2)
			return m, nil
		}

		// Non-UTF-8 literal encoding path:
		if q.CaseSensitive {
			rawNeedle, err := enc.EncodeString(q.Pattern)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrInvalidPattern, err)
			}
			m.needle = rawNeedle
			m.lineAligned = !strings.ContainsRune(q.Pattern, '\n')
			return m, nil
		}
		// Case-insensitive literal on non-UTF-8: decode chunks to UTF-8 with offset map.
		re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(q.Pattern))
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidPattern, err)
		}
		m.re = re
		m.decodeChunk = true
		m.lineAligned = !strings.ContainsRune(q.Pattern, '\n')
		m.minOverlap = max(256, len(q.Pattern)*4)
		return m, nil

	case ModeRegex:
		if q.Pattern == "" {
			return nil, ErrEmptyPattern
		}
		expr := q.Pattern
		if !q.CaseSensitive {
			expr = "(?i)" + expr
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidPattern, err)
		}
		m.re = re
		m.decodeChunk = !enc.IsUTF8Like()
		parsed, err := syntax.Parse(expr, syntax.Perl)
		if err == nil {
			if hasStartBoundaryOp(parsed) {
				if cont, cerr := regexp.Compile("(?s:.)((?:" + parsed.String() + "))"); cerr == nil {
					m.reCont = cont
				}
			}
			m.lineAligned = !canMatchNewline(parsed)
			m.prefilter, m.prefilterLow = extractLiteralPrefilterParsed(parsed)
		}
		if m.decodeChunk {
			m.minOverlap = 512
		}
		return m, nil

	default:
		return nil, fmt.Errorf("%w: unknown match mode %d", ErrInvalidPattern, q.Mode)
	}
}

// Mode returns the compiled MatchMode.
func (m *Matcher) Mode() MatchMode { return m.mode }

// Encoding returns the file encoding targeted by this Matcher.
func (m *Matcher) Encoding() pagedfile.Encoding { return m.enc }

// LineAligned reports whether chunked scanning can safely align chunk boundaries
// on '\n' so single-line regex matches of any length are never split across chunks.
func (m *Matcher) LineAligned() bool { return m.lineAligned }

// OverlapBytes returns how many trailing bytes should overlap between adjacent
// fixed-size byte chunks so matches spanning a chunk boundary are not missed.
func (m *Matcher) OverlapBytes() int {
	if len(m.needle) > 0 {
		return max(0, len(m.needle)-1)
	}
	if m.minOverlap > 0 {
		return m.minOverlap
	}
	return 256
}

// expandReplacement expands regex capture templates ($1, ${name}) for match
// [s, e) in data when the matcher is ModeRegex; for non-UTF-8 encodings,
// decodes the matched span to UTF-8, expands the template, and re-encodes the
// result into m.enc bytes.
func (m *Matcher) expandReplacement(data []byte, s, e int, template []byte) ([]byte, error) {
	if m.mode != ModeRegex || m.re == nil {
		if !m.enc.IsUTF8Like() {
			return m.enc.Encode(template)
		}
		return template, nil
	}
	if m.enc.IsUTF8Like() {
		if s > 0 && m.reCont != nil {
			prev := prevRuneStart(data, s)
			if sub := m.reCont.FindSubmatchIndex(data[prev:e]); len(sub) >= 4 && sub[2] >= 0 {
				return m.re.Expand(nil, template, data[prev:e], sub[2:]), nil
			}
		}
		if sub := m.re.FindSubmatchIndex(data[s:e]); len(sub) >= 2 {
			return m.re.Expand(nil, template, data[s:e], sub), nil
		}
		return template, nil
	}

	// Non-UTF-8 regex template expansion: decode match (plus 1 preceding char
	// for boundary anchors when available) to UTF-8, expand, then encode to m.enc.
	decodeFrom := s
	if s > 0 && m.reCont != nil {
		decodeFrom = prevEncodedCharStart(data, s, m.enc)
	}
	uBuf, rawOffs := m.enc.DecodeWithOffsetMap(data[decodeFrom:e])
	var expanded []byte
	if decodeFrom < s && m.reCont != nil {
		if sub := m.reCont.FindSubmatchIndex(uBuf); len(sub) >= 4 && sub[2] >= 0 {
			expanded = m.re.Expand(nil, template, uBuf, sub[2:])
		}
	}
	if expanded == nil {
		uStart := rawToUTF8Offset(rawOffs, s-decodeFrom)
		if uStart <= len(uBuf) {
			if sub := m.re.FindSubmatchIndex(uBuf[uStart:]); len(sub) >= 2 {
				expanded = m.re.Expand(nil, template, uBuf[uStart:], sub)
			}
		}
	}
	if expanded == nil {
		expanded = template
	}
	return m.enc.Encode(expanded)
}

// Contains reports whether data contains at least one match.
// scratch may be reused across calls to keep ASCII case-insensitive scanning
// completely zero-allocation.
func (m *Matcher) Contains(data []byte, scratch *[]byte) bool {
	found := false
	m.ForEach(data, 0, len(data), scratch, func(_, _ int) bool {
		found = true
		return false
	})
	return found
}

// ForEach visits every non-overlapping match in data whose start offset lies
// within [minStart, maxStart), invoking fn(start, end) with byte indices local
// to data. Returning false from fn stops scanning early.
//
// Passing the full chunk in data while constraining [minStart, maxStart) ensures
// WholeWord checks can inspect neighboring runes on either side of chunk cuts.
func (m *Matcher) ForEach(data []byte, minStart, maxStart int, scratch *[]byte, fn func(start, end int) bool) {
	if len(data) == 0 || minStart >= maxStart {
		return
	}
	if minStart < 0 {
		minStart = 0
	}
	if maxStart > len(data) {
		maxStart = len(data)
	}

	// Fast path 1: exact bytes / case-sensitive literal via SIMD bytes.Index
	// (works for both UTF-8 and non-UTF-8 encoded needles with boundary checks).
	if len(m.needle) > 0 && !m.asciiFold {
		nlen := len(m.needle)
		needBoundary := !m.enc.IsUTF8Like()
		pos := minStart
		for pos < maxStart && pos+nlen <= len(data) {
			rel := bytes.Index(data[pos:], m.needle)
			if rel < 0 {
				return
			}
			s := pos + rel
			if s >= maxStart {
				return
			}
			if needBoundary && !m.enc.IsCharBoundary(data, s) {
				pos = s + 1
				continue
			}
			e := s + nlen
			if !m.wholeWord || isEncodedWholeWordMatch(data, s, e, m.enc) {
				if !fn(s, e) {
					return
				}
				pos = e
			} else {
				pos = s + 1
			}
		}
		return
	}

	// Fast path 2: ASCII case-insensitive literal via reusable lowercase scratch buffer (UTF-8).
	if len(m.needle) > 0 && m.asciiFold {
		lower := foldASCIIInto(scratch, data)
		nlen := len(m.needle)
		pos := minStart
		for pos < maxStart && pos+nlen <= len(lower) {
			rel := bytes.Index(lower[pos:], m.needle)
			if rel < 0 {
				return
			}
			s := pos + rel
			if s >= maxStart {
				return
			}
			e := s + nlen
			if !m.wholeWord || isWholeWordMatch(data, s, e) {
				if !fn(s, e) {
					return
				}
				pos = e
			} else {
				pos = s + 1
			}
		}
		return
	}

	if m.re == nil {
		return
	}

	// Non-UTF-8 decoded path (regex or case-insensitive literal on GBK / UTF-16 / Big5 / Win1252).
	if m.decodeChunk {
		decodeFrom := 0
		if minStart > 0 {
			decodeFrom = prevEncodedCharStart(data, minStart, m.enc)
		}
		uBuf, rawOffs := m.enc.DecodeWithOffsetMap(data[decodeFrom:])
		if len(uBuf) == 0 {
			return
		}
		uMin := rawToUTF8Offset(rawOffs, minStart-decodeFrom)
		uMax := rawToUTF8Offset(rawOffs, maxStart-decodeFrom)
		if uMax > len(uBuf) {
			uMax = len(uBuf)
		}
		if uMin >= uMax {
			return
		}
		m.forEachRegexUTF8(uBuf, uMin, uMax, scratch, func(us, ue int) bool {
			rawS := decodeFrom + rawOffs[us]
			rawE := decodeFrom + rawOffs[ue]
			if rawS < minStart || rawS >= maxStart {
				return true
			}
			return fn(rawS, rawE)
		})
		return
	}

	// Standard UTF-8 regex / Unicode case-insensitive path.
	m.forEachRegexUTF8(data, minStart, maxStart, scratch, fn)
}

func (m *Matcher) forEachRegexUTF8(data []byte, minStart, maxStart int, scratch *[]byte, fn func(start, end int) bool) {
	if len(m.prefilter) > 0 {
		hay := data
		if m.prefilterLow {
			hay = foldASCIIInto(scratch, data)
		}
		if !bytes.Contains(hay, m.prefilter) {
			return
		}
	}

	pos := minStart
	for pos < maxStart {
		var s, e int
		if pos > 0 && m.reCont != nil {
			prev := prevRuneStart(data, pos)
			loc := m.reCont.FindSubmatchIndex(data[prev:])
			if loc == nil || loc[2] < 0 {
				return
			}
			s = prev + loc[2]
			e = prev + loc[3]
		} else {
			loc := m.re.FindIndex(data[pos:])
			if loc == nil {
				return
			}
			s = pos + loc[0]
			e = pos + loc[1]
		}
		if s >= maxStart {
			return
		}
		if !m.wholeWord || isWholeWordMatch(data, s, e) {
			if !fn(s, e) {
				return
			}
			if e > s {
				pos = e
			} else {
				// Advance past zero-width match at s by one UTF-8 rune.
				_, w := utf8.DecodeRune(data[s:])
				pos = s + max(1, w)
			}
		} else {
			_, w := utf8.DecodeRune(data[s:])
			pos = s + max(1, w)
		}
	}
}

func prevRuneStart(data []byte, pos int) int {
	if pos <= 0 {
		return 0
	}
	_, w := utf8.DecodeLastRune(data[:pos])
	if w <= 0 {
		return pos - 1
	}
	return pos - w
}

// prevEncodedCharStart steps backward by 1 full character in encoding enc
// starting from a valid character boundary pos (used for boundary context).
func prevEncodedCharStart(data []byte, pos int, enc pagedfile.Encoding) int {
	if pos <= 0 {
		return 0
	}
	if enc.IsUTF8Like() {
		return prevRuneStart(data, pos)
	}
	if enc == pagedfile.EncodingWindows1252 {
		return pos - 1
	}
	if enc.IsUTF16() {
		p := (pos - 2) &^ 1
		if p < 0 {
			return 0
		}
		// If data[p:p+2] is a low surrogate preceded by a high surrogate, step back 2 more bytes.
		if p >= 2 && !enc.IsCharBoundary(data, p) {
			p -= 2
		}
		return max(0, p)
	}
	// MBCS (GBK / GB18030 / Big5): walk back to the nearest guaranteed ASCII
	// anchor (< 0x30) and step forward to find the exact character preceding pos.
	anchor := pos
	for anchor > 0 && data[anchor-1] >= 0x30 {
		anchor--
	}
	if anchor == pos && anchor > 0 {
		return pos - 1
	}
	prev := anchor
	i := anchor
	for i < pos {
		prev = i
		w := enc.CharLenAt(data, i)
		if w <= 0 {
			return max(0, pos-1)
		}
		i += w
	}
	return prev
}

func rawToUTF8Offset(rawOffs []int, rawPos int) int {
	return sort.Search(len(rawOffs), func(i int) bool {
		return rawOffs[i] >= rawPos
	})
}

func isEncodedWholeWordMatch(data []byte, start, end int, enc pagedfile.Encoding) bool {
	if enc.IsUTF8Like() {
		return isWholeWordMatch(data, start, end)
	}
	if start > 0 {
		prev := prevEncodedCharStart(data, start, enc)
		if prev < start {
			if dec, err := enc.Decode(data[prev:start]); err == nil && len(dec) > 0 {
				r, _ := utf8.DecodeLastRune(dec)
				if isWordRune(r) {
					return false
				}
			}
		}
	}
	if end < len(data) {
		w := enc.CharLenAt(data, end)
		if w > 0 && end+w <= len(data) {
			if dec, err := enc.Decode(data[end : end+w]); err == nil && len(dec) > 0 {
				r, _ := utf8.DecodeRune(dec)
				if isWordRune(r) {
					return false
				}
			}
		}
	}
	return true
}

func hasStartBoundaryOp(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	switch re.Op {
	case syntax.OpBeginLine, syntax.OpBeginText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return true
	}
	for _, sub := range re.Sub {
		if hasStartBoundaryOp(sub) {
			return true
		}
	}
	return false
}

// canMatchNewline conservatively reports whether a parsed RE2 AST can consume '\n'.
func canMatchNewline(re *syntax.Regexp) bool {
	if re == nil {
		return false
	}
	switch re.Op {
	case syntax.OpAnyChar:
		return true
	case syntax.OpLiteral:
		for _, r := range re.Rune {
			if r == '\n' {
				return true
			}
		}
		return false
	case syntax.OpCharClass:
		for i := 0; i+1 < len(re.Rune); i += 2 {
			if re.Rune[i] <= '\n' && '\n' <= re.Rune[i+1] {
				return true
			}
		}
		return false
	}
	for _, sub := range re.Sub {
		if canMatchNewline(sub) {
			return true
		}
	}
	return false
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiLowerBytes(src []byte) []byte {
	out := make([]byte, len(src))
	for i, b := range src {
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		out[i] = b
	}
	return out
}

func foldASCIIInto(scratch *[]byte, src []byte) []byte {
	var buf []byte
	if scratch != nil {
		buf = *scratch
	}
	if cap(buf) < len(src) {
		buf = make([]byte, len(src))
	} else {
		buf = buf[:len(src)]
	}
	for i, b := range src {
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		buf[i] = b
	}
	if scratch != nil {
		*scratch = buf
	}
	return buf
}

func isWholeWordMatch(data []byte, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRune(data[:start])
		if isWordRune(r) {
			return false
		}
	}
	if end < len(data) {
		r, _ := utf8.DecodeRune(data[end:])
		if isWordRune(r) {
			return false
		}
	}
	return true
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// extractLiteralPrefilterParsed inspects a parsed RE2 AST to extract the
// longest guaranteed literal substring (if any) so chunks without it are
// skipped via SIMD bytes.Contains before invoking regexp.Regexp.
func extractLiteralPrefilterParsed(re *syntax.Regexp) (lit []byte, foldASCII bool) {
	if re == nil {
		return nil, false
	}
	re = re.Simplify()
	best, bestFold := findRequiredLiteral(re)
	if len(best) < 2 {
		return nil, false
	}
	return best, bestFold
}

func findRequiredLiteral(re *syntax.Regexp) ([]byte, bool) {
	switch re.Op {
	case syntax.OpLiteral:
		if len(re.Rune) == 0 {
			return nil, false
		}
		fold := re.Flags&syntax.FoldCase != 0
		s := string(re.Rune)
		if fold {
			if !isASCIIString(s) {
				return nil, false
			}
			return asciiLowerBytes([]byte(s)), true
		}
		return []byte(s), false
	case syntax.OpCapture:
		if len(re.Sub) == 1 {
			return findRequiredLiteral(re.Sub[0])
		}
	case syntax.OpPlus:
		if len(re.Sub) == 1 {
			return findRequiredLiteral(re.Sub[0])
		}
	case syntax.OpRepeat:
		if re.Min >= 1 && len(re.Sub) == 1 {
			return findRequiredLiteral(re.Sub[0])
		}
	case syntax.OpConcat:
		var best []byte
		bestFold := false
		for _, sub := range re.Sub {
			lit, fold := findRequiredLiteral(sub)
			if len(lit) > len(best) {
				best, bestFold = lit, fold
			}
		}
		return best, bestFold
	}
	return nil, false
}
