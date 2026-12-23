package textfile

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func TestEncodingRoundTrips(t *testing.T) {
	for _, tc := range []struct {
		enc           Encoding
		content, disk string
		auto          bool
	}{
		{UTF8, "中\r\n", "中\r\n", true},
		{UTF8BOM, "中\r\n", bom + "中\r\n", true},
		{UTF16LE, "中😀\r\n", "\xff\xfe\x2d\x4e\x3d\xd8\x00\xde\r\x00\n\x00", true},
		{UTF16BE, "中😀\r\n", "\xfe\xff\x4e\x2d\xd8\x3d\xde\x00\x00\r\x00\n", true},
		{GBK, "中文\r\n", "\xd6\xd0\xce\xc4\r\n", false},
		{GB18030, "中:😀\n", "\xd6\xd0:\x94\x39\xfc\x36\n", false},
		{Big5, "中文\n", "\xa4\xa4\xa4\xe5\n", false},
		{Windows1252, "café €", "caf\xe9 \x80", false},
	} {
		t.Run(string(tc.enc), func(t *testing.T) {
			path := sample(t, "before")
			_, file, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := file.SaveAs(strings.NewReader(tc.content), tc.enc); err != nil {
				t.Fatal(err)
			}
			checkDisk(t, path, tc.disk)
			if file.Encoding() != tc.enc {
				t.Fatalf("saved encoding %s", file.Encoding())
			}
			if got, err := EncodedSize(strings.NewReader(tc.content), tc.enc); err != nil || got != len(tc.disk) {
				t.Fatalf("size %d, want %d, error %v", got, len(tc.disk), err)
			}
			text, reopened, err := Open(path)
			if !tc.auto {
				if !errors.Is(err, ErrEncoding) {
					t.Fatalf("expected explicit encoding choice, got %v", err)
				}
				text, reopened, err = OpenAs(path, tc.enc)
			}
			if err != nil || text != tc.content || reopened.Encoding() != tc.enc {
				t.Fatalf("reopen %q, %v, %v", text, reopened, err)
			}
			if err := reopened.Save(strings.NewReader(tc.content)); err != nil {
				t.Fatal(err)
			}
			checkDisk(t, path, tc.disk)
		})
	}
}

func TestUTF16(t *testing.T) {
	for _, enc := range []Encoding{UTF16LE, UTF16BE} {
		prefix := formats[enc].prefix
		path := sample(t, prefix)
		if text, file, err := Open(path); err != nil || text != "" || file.Encoding() != enc {
			t.Fatalf("empty UTF-16: %q, %v, %v", text, file, err)
		}
	}
	path := sample(t, "a\x00\xfd\xff")
	text, file, err := OpenAs(path, UTF16LE)
	if err != nil || text != "a\ufffd" {
		t.Fatalf("BOM-less UTF-16LE with literal U+FFFD: %q, %v", text, err)
	}
	if err := file.Save(strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
	checkDisk(t, path, "\xff\xfea\x00\xfd\xff")
}

func TestInvalidEncodedText(t *testing.T) {
	for _, tc := range []struct {
		enc Encoding
		raw string
	}{
		{UTF8, "\xc0"},
		{UTF8BOM, bom + "\x81"},
		{UTF16LE, "\xff\xfe\x00\xd8"},
		{UTF16BE, "\xfe\xff\xdc\x00"},
		{UTF16LE, "\x41"},
		{UTF16LE, "\xfe\xff"},
		{GBK, "\x81"},
		{GB18030, "\x81\x30\x81"},
		{GB18030, "\x81\x3a\x81\x30"},
		{Big5, "\xff"},
		{Windows1252, "\x81"},
		{"unknown", "test"},
	} {
		if _, _, err := OpenAs(sample(t, tc.raw), tc.enc); !errors.Is(err, ErrEncoding) {
			t.Errorf("%s accepted %x, got %v", tc.enc, tc.raw, err)
		}
	}
	for _, enc := range Encodings {
		if _, _, err := OpenAs(sample(t, "\x00\x00"), enc); !errors.Is(err, errNotText) {
			t.Errorf("%s binary input: %v", enc, err)
		}
	}
}

func TestSaveAsProtectsOriginal(t *testing.T) {
	path := sample(t, bom+"original")
	_, file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		enc  Encoding
		text string
	}{
		{GBK, "😀"},
		{Big5, "😀"},
		{Windows1252, "中文"},
		{GB18030, "x\x00"},
		{UTF16LE, "\xc2"},
		{"unknown", "a"},
	} {
		if _, err := EncodedSize(strings.NewReader(tc.text), tc.enc); err == nil {
			t.Errorf("size accepted invalid %s", tc.enc)
		}
		if err := file.SaveAs(strings.NewReader(tc.text), tc.enc); err == nil || file.Encoding() != UTF8BOM {
			t.Fatalf("save as %s: %v, encoding now %s", tc.enc, err, file.Encoding())
		}
		checkDisk(t, path, bom+"original")
	}
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := file.SaveAs(strings.NewReader("a"), GBK); !errors.Is(err, ErrChanged) || file.Encoding() != UTF8BOM {
		t.Fatalf("save conflict: %v, encoding now %s", err, file.Encoding())
	}
	checkDisk(t, path, "external")
}

type chunked string

func (s chunked) WriteTo(w io.Writer) (int64, error) {
	for i := 0; i < len(s); i++ {
		if _, err := w.Write([]byte{s[i]}); err != nil {
			return int64(i), err
		}
	}
	return int64(len(s)), nil
}

func TestSplitUTF8(t *testing.T) {
	n, err := EncodedSize(chunked("中文😀"), UTF16LE)
	if err != nil || n != 10 {
		t.Fatalf("UTF-16LE size %d, err %v", n, err)
	}
}

func TestLargeUTF16RoundTrip(t *testing.T) {
	// Over 8 MiB encoded in UTF-16BE (2 bytes per ASCII char + 2-byte BOM).
	content := strings.Repeat("a", maxBytes/2+1024)
	path := sample(t, "before")
	_, file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	wantLen := 2 + len(content)*2
	if got, err := EncodedSize(strings.NewReader(content), UTF16BE); err != nil || got != wantLen {
		t.Fatalf("UTF-16BE EncodedSize = %d, %v; want %d", got, err, wantLen)
	}
	if err := file.SaveAs(strings.NewReader(content), UTF16BE); err != nil {
		t.Fatalf("UTF-16BE SaveAs >8 MiB failed: %v", err)
	}
	reopened, _, err := Open(path)
	if err != nil || reopened != content {
		t.Fatalf("UTF-16BE Open >8 MiB: len=%d err=%v", len(reopened), err)
	}
}
