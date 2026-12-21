package lsp

import "testing"

func TestPositionRoundTripEncodings(t *testing.T) {
	text := "a😀b\r\n中文\n"
	for _, tc := range []struct {
		encoding PositionEncoding
		position Position
		offset   int
	}{
		{PositionEncodingUTF8, Position{Line: 0, Character: 5}, 5},
		{PositionEncodingUTF16, Position{Line: 0, Character: 3}, 5},
		{PositionEncodingUTF32, Position{Line: 0, Character: 2}, 5},
		{PositionEncodingUTF16, Position{Line: 1, Character: 2}, 14},
	} {
		got, err := PositionToOffset(text, tc.position, tc.encoding)
		if err != nil {
			t.Fatalf("%s %v: %v", tc.encoding, tc.position, err)
		}
		if got != tc.offset {
			t.Fatalf("%s %v = %d, want %d", tc.encoding, tc.position, got, tc.offset)
		}
		back, err := OffsetToPosition(text, tc.offset, tc.encoding)
		if err != nil {
			t.Fatal(err)
		}
		if back != tc.position {
			t.Fatalf("%s offset %d = %v, want %v", tc.encoding, tc.offset, back, tc.position)
		}
	}
}

func TestPositionRejectsInvalidValues(t *testing.T) {
	if _, err := OffsetToPosition("abc", 4, PositionEncodingUTF16); err == nil {
		t.Fatal("out-of-range offset accepted")
	}
	if _, err := OffsetToPosition("😀", 2, PositionEncodingUTF16); err == nil {
		t.Fatal("mid-rune byte offset accepted")
	}
	if _, err := PositionToOffset("😀", Position{Character: 1}, PositionEncodingUTF16); err == nil {
		t.Fatal("surrogate-splitting position accepted")
	}
	if _, err := PositionToOffset("abc", Position{Line: 2}, PositionEncodingUTF8); err == nil {
		t.Fatal("out-of-range line accepted")
	}
}

func TestPositionClampsCharacterPastLineEnd(t *testing.T) {
	text := "ab\r\ncd\n"
	for _, enc := range []PositionEncoding{PositionEncodingUTF8, PositionEncodingUTF16, PositionEncodingUTF32} {
		got, err := PositionToOffset(text, Position{Line: 0, Character: 9999}, enc)
		if err != nil {
			t.Fatalf("%s clamp line 0: %v", enc, err)
		}
		if got != 2 {
			t.Fatalf("%s clamp line 0 = %d, want 2", enc, got)
		}
		got, err = PositionToOffset(text, Position{Line: 1, Character: 9999}, enc)
		if err != nil {
			t.Fatalf("%s clamp line 1: %v", enc, err)
		}
		if got != 6 {
			t.Fatalf("%s clamp line 1 = %d, want 6", enc, got)
		}
	}
}

func TestLineIndexMatchesStandaloneFunctions(t *testing.T) {
	text := "a😀b\r\n中文\nlast"
	idx, err := NewLineIndex(text)
	if err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{0, 1, 5, 6, 8, 11, 14, 15, len(text)} {
		for _, enc := range []PositionEncoding{PositionEncodingUTF8, PositionEncodingUTF16, PositionEncodingUTF32} {
			want, err := OffsetToPosition(text, offset, enc)
			if err != nil {
				t.Fatalf("OffsetToPosition(%d, %s): %v", offset, enc, err)
			}
			got, err := idx.OffsetToPosition(offset, enc)
			if err != nil {
				t.Fatalf("idx.OffsetToPosition(%d, %s): %v", offset, enc, err)
			}
			if got != want {
				t.Fatalf("offset %d (%s): got %v, want %v", offset, enc, got, want)
			}
			back, err := idx.PositionToOffset(got, enc)
			if err != nil {
				t.Fatalf("idx.PositionToOffset(%v, %s): %v", got, enc, err)
			}
			if back != offset {
				t.Fatalf("round trip %d (%s): got %d", offset, enc, back)
			}
		}
	}
	if _, err := idx.OffsetToPosition(2, PositionEncodingUTF16); err == nil {
		t.Fatal("LineIndex accepted mid-rune offset")
	}
	if got, err := idx.PositionToOffset(Position{Line: 0, Character: 100}, PositionEncodingUTF16); err != nil || got != 6 {
		t.Fatalf("LineIndex EOL clamp = (%d, %v), want (6, nil)", got, err)
	}
}
