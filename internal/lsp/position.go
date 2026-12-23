package lsp

import (
	"errors"
	"fmt"
	"sort"
	"unicode/utf16"
	"unicode/utf8"
)

// PositionEncoding is the character encoding used by LSP positions.
type PositionEncoding string

const (
	PositionEncodingUTF8  PositionEncoding = "utf-8"
	PositionEncodingUTF16 PositionEncoding = "utf-16"
	PositionEncodingUTF32 PositionEncoding = "utf-32"
)

type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

func (e PositionEncoding) valid() bool {
	return e == PositionEncodingUTF8 || e == PositionEncodingUTF16 || e == PositionEncodingUTF32
}

// LineIndex precomputes line boundaries for a UTF-8 document so batch
// conversions avoid repeatedly scanning the full text.
type LineIndex struct {
	text   string
	starts []int
	ends   []int
}

// NewLineIndex validates text as UTF-8 and indexes all line boundaries.
func NewLineIndex(text string) (*LineIndex, error) {
	if !utf8.ValidString(text) {
		return nil, errors.New("text is not valid UTF-8")
	}
	idx := &LineIndex{text: text}
	start := 0
	for i := 0; i <= len(text); i++ {
		if i == len(text) || text[i] == '\n' {
			end := i
			if end > start && text[end-1] == '\r' {
				end--
			}
			idx.starts = append(idx.starts, start)
			idx.ends = append(idx.ends, end)
			start = i + 1
		}
	}
	return idx, nil
}

// OffsetToPosition converts a byte offset in the indexed text to an LSP position.
func (idx *LineIndex) OffsetToPosition(offset int, encoding PositionEncoding) (Position, error) {
	if !encoding.valid() {
		return Position{}, fmt.Errorf("unsupported LSP position encoding %q", encoding)
	}
	if offset < 0 || offset > len(idx.text) {
		return Position{}, errors.New("text offset is out of range")
	}
	if offset > 0 && offset < len(idx.text) && !utf8.RuneStart(idx.text[offset]) {
		return Position{}, errors.New("text offset splits a UTF-8 rune")
	}
	line := sort.Search(len(idx.starts), func(i int) bool { return idx.starts[i] > offset }) - 1
	start, end := idx.starts[line], idx.ends[line]
	if offset > end {
		offset = end
	}
	return Position{Line: line, Character: characterWidth(idx.text[start:offset], encoding)}, nil
}

// PositionToOffset converts an LSP position to a byte offset in the indexed
// text. Per the LSP specification, a character past the end of a line clamps
// to the end of that line.
func (idx *LineIndex) PositionToOffset(position Position, encoding PositionEncoding) (int, error) {
	if !encoding.valid() {
		return 0, fmt.Errorf("unsupported LSP position encoding %q", encoding)
	}
	if position.Line < 0 || position.Character < 0 {
		return 0, errors.New("LSP position is negative")
	}
	if position.Line >= len(idx.starts) {
		return 0, errors.New("LSP line is out of range")
	}
	return linePositionToOffset(idx.text, idx.starts[position.Line], idx.ends[position.Line], position.Character, encoding)
}

// OffsetToPosition converts a byte offset in text to an LSP position.
func OffsetToPosition(text string, offset int, encoding PositionEncoding) (Position, error) {
	if !encoding.valid() {
		return Position{}, fmt.Errorf("unsupported LSP position encoding %q", encoding)
	}
	if offset < 0 || offset > len(text) {
		return Position{}, errors.New("text offset is out of range")
	}
	if !utf8.ValidString(text) {
		return Position{}, errors.New("text is not valid UTF-8")
	}
	if offset > 0 && offset < len(text) && !utf8.RuneStart(text[offset]) {
		return Position{}, errors.New("text offset splits a UTF-8 rune")
	}
	line, start, end := lineAtOffset(text, offset)
	if offset > end {
		offset = end
	}
	return Position{Line: line, Character: characterWidth(text[start:offset], encoding)}, nil
}

// PositionToOffset converts an LSP position to a byte offset in text. Per the
// LSP specification, a character past the end of a line clamps to the end of
// that line.
func PositionToOffset(text string, position Position, encoding PositionEncoding) (int, error) {
	if !encoding.valid() {
		return 0, fmt.Errorf("unsupported LSP position encoding %q", encoding)
	}
	if position.Line < 0 || position.Character < 0 {
		return 0, errors.New("LSP position is negative")
	}
	if !utf8.ValidString(text) {
		return 0, errors.New("text is not valid UTF-8")
	}
	start, end, ok := lineRange(text, position.Line)
	if !ok {
		return 0, errors.New("LSP line is out of range")
	}
	return linePositionToOffset(text, start, end, position.Character, encoding)
}

func linePositionToOffset(text string, start, end, character int, encoding PositionEncoding) (int, error) {
	line := text[start:end]
	width := 0
	for i, r := range line {
		if width == character {
			return start + i, nil
		}
		n := runeWidth(r, encoding)
		if width+n > character {
			return 0, errors.New("LSP character splits a rune")
		}
		width += n
	}
	// Character is at or past the end of the line; LSP clamps to line end.
	return end, nil
}

func lineAtOffset(text string, offset int) (line, start, end int) {
	line, start = 0, 0
	for i := 0; i < offset; i++ {
		if text[i] == '\n' {
			line++
			start = i + 1
		}
	}
	end = len(text)
	for i := offset; i < len(text); i++ {
		if text[i] == '\n' {
			end = i
			break
		}
	}
	if end > start && text[end-1] == '\r' {
		end--
	}
	return line, start, end
}

func lineRange(text string, wanted int) (start, end int, ok bool) {
	line, start := 0, 0
	for i := 0; i <= len(text); i++ {
		if i == len(text) || text[i] == '\n' {
			end = i
			if end > start && text[end-1] == '\r' {
				end--
			}
			if line == wanted {
				return start, end, true
			}
			line++
			start = i + 1
		}
	}
	return 0, 0, false
}

// CharacterWidth returns the LSP column width of a single-line UTF-8 prefix
// in the requested position encoding.
func CharacterWidth(text string, encoding PositionEncoding) int {
	return characterWidth(text, encoding)
}

func characterWidth(text string, encoding PositionEncoding) int {
	width := 0
	for _, r := range text {
		width += runeWidth(r, encoding)
	}
	return width
}

func runeWidth(r rune, encoding PositionEncoding) int {
	switch encoding {
	case PositionEncodingUTF8:
		return utf8.RuneLen(r)
	case PositionEncodingUTF16:
		return len(utf16.Encode([]rune{r}))
	case PositionEncodingUTF32:
		return 1
	default:
		return 0
	}
}
