package textfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"

	"mte/internal/loc"
)

type Encoding string

const (
	UTF8        Encoding = "UTF-8"
	UTF8BOM     Encoding = "UTF-8 BOM"
	UTF16LE     Encoding = "UTF-16 LE"
	UTF16BE     Encoding = "UTF-16 BE"
	GBK         Encoding = "GBK"
	GB18030     Encoding = "GB18030"
	Big5        Encoding = "Big5"
	Windows1252 Encoding = "Windows 1252"

	bom = "\xef\xbb\xbf"
)

var Encodings = []Encoding{UTF8, UTF8BOM, UTF16LE, UTF16BE, GBK, GB18030, Big5, Windows1252}

var ErrEncoding = loc.Error(loc.FilesEncodingMismatch)

// Handle the BOM separately so decoding never silently changes byte order.
var formats = map[Encoding]struct {
	prefix string
	codec  encoding.Encoding
}{
	UTF8:        {"", nil},
	UTF8BOM:     {bom, nil},
	UTF16LE:     {"\xff\xfe", unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM)},
	UTF16BE:     {"\xfe\xff", unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM)},
	GBK:         {"", simplifiedchinese.GBK},
	GB18030:     {"", simplifiedchinese.GB18030},
	Big5:        {"", traditionalchinese.Big5},
	Windows1252: {"", charmap.Windows1252},
}

func detect(b []byte) Encoding {
	for _, enc := range []Encoding{UTF8BOM, UTF16LE, UTF16BE} {
		if bytes.HasPrefix(b, []byte(formats[enc].prefix)) {
			return enc
		}
	}
	return UTF8
}

// x/text v0.43 accepts 0x3a–0x3f as the first digit of a GB18030
// four-byte sequence. Check that position before decoding, skipping whole
// characters so punctuation after a two-byte character remains valid.
func validGB18030Digits(b []byte) bool {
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

func decode(b []byte, enc Encoding) (string, error) {
	format, ok := formats[enc]
	if !ok {
		return "", ErrEncoding
	}
	if enc != UTF16LE && enc != UTF16BE && bytes.IndexByte(b, 0) >= 0 {
		return "", errNotText
	}
	if format.codec == nil {
		if !utf8.Valid(b) {
			return "", ErrEncoding
		}
		return string(bytes.TrimPrefix(b, []byte(bom))), nil
	}
	if enc == UTF16LE || enc == UTF16BE {
		if mark := detect(b); mark != UTF8 && mark != enc {
			return "", ErrEncoding
		}
		b = bytes.TrimPrefix(b, []byte(format.prefix))
	}
	if enc == GB18030 && !validGB18030Digits(b) {
		return "", ErrEncoding
	}
	decoded, err := format.codec.NewDecoder().Bytes(b)
	if err != nil {
		return "", ErrEncoding
	}
	// x/text decoders insert U+FFFD for invalid sequences. A real U+FFFD
	// in a Unicode document is valid and round-trips to the original bytes.
	if bytes.Contains(decoded, []byte("\ufffd")) {
		back, err := format.codec.NewEncoder().Bytes(decoded)
		if err != nil || !bytes.Equal(b, back) {
			return "", ErrEncoding
		}
	}
	if bytes.IndexByte(decoded, 0) >= 0 {
		return "", errNotText
	}
	return string(decoded), nil
}

type nonBinary struct{ dst io.Writer }

func (w nonBinary) Write(p []byte) (int, error) {
	if bytes.IndexByte(p, 0) >= 0 {
		return 0, errNotText
	}
	return w.dst.Write(p)
}

func encode(dst io.Writer, src io.WriterTo, enc Encoding) error {
	format, ok := formats[enc]
	if !ok {
		return ErrEncoding
	}
	if _, err := io.WriteString(dst, format.prefix); err != nil {
		return err
	}
	tr := encoding.UTF8Validator
	if format.codec != nil {
		tr = transform.Chain(tr, format.codec.NewEncoder())
	}
	w := transform.NewWriter(dst, tr)
	_, err := src.WriteTo(nonBinary{w})
	if err == nil {
		err = w.Close()
	}
	var unsupported interface{ Replacement() byte }
	if errors.As(err, &unsupported) {
		return errors.New(loc.FilesEncodingUnsupported(string(enc)))
	}
	if errors.Is(err, encoding.ErrInvalidUTF8) {
		return errors.New(loc.FilesInvalidUtf8())
	}
	if err != nil {
		return fmt.Errorf("%s%w", loc.FilesEncodeFailed(string(enc)), err)
	}
	return nil
}

type byteCount int

func (n *byteCount) Write(p []byte) (int, error) {
	if len(p) > maxBytes-int(*n) {
		return 0, errTooLarge
	}
	*n += byteCount(len(p))
	return len(p), nil
}

// EncodedSize streams the exact saved representation, including prefix and
// line endings, without allocating a second copy of the document.
func EncodedSize(src io.WriterTo, enc Encoding) (int, error) {
	var size byteCount
	if err := encode(&size, src, enc); err != nil {
		return 0, err
	}
	return int(size), nil
}
