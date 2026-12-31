package pagedfile

import "bytes"

// NewLineSplitterForEncoding returns the appropriate line RecordSplitter factory
// for enc (SIMD UTF-8/MBCS LineSplitter for 1-byte encodings, 2-byte aligned
// UTF16LineSplitter for UTF-16 LE / BE).
func NewLineSplitterForEncoding(enc Encoding) func() RecordSplitter {
	switch enc {
	case EncodingUTF16LE:
		return NewUTF16LineSplitter(false)
	case EncodingUTF16BE:
		return NewUTF16LineSplitter(true)
	default:
		return NewLineSplitter
	}
}

// NewCSVRecordSplitterForEncoding returns a quote-aware CSV RecordSplitter
// factory for enc and single-byte ASCII delimiter delim (defaults to ',').
func NewCSVRecordSplitterForEncoding(enc Encoding, delim byte) func() RecordSplitter {
	if delim == 0 {
		delim = ','
	}
	switch enc {
	case EncodingUTF16LE:
		return NewUTF16CSVRecordSplitter(false, delim)
	case EncodingUTF16BE:
		return NewUTF16CSVRecordSplitter(true, delim)
	default:
		return NewDelimitedCSVRecordSplitter(delim)
	}
}

// UTF16LineSplitter splits records on 2-byte aligned UTF-16 '\n' (0x000A),
// immune to false splits when a CJK or other BMP character happens to contain
// byte 0x0A (such as '上' = U+4E0A). Preserves odd-byte boundary state across
// arbitrary chunk sizes and sparse checkpoints.
type UTF16LineSplitter struct {
	bigEndian  bool
	hasPending bool
	pending    byte
}

// NewUTF16LineSplitter creates a UTF-16 line splitter factory (bigEndian=false
// for UTF-16 LE, bigEndian=true for UTF-16 BE).
func NewUTF16LineSplitter(bigEndian bool) func() RecordSplitter {
	return func() RecordSplitter { return &UTF16LineSplitter{bigEndian: bigEndian} }
}

func (u *UTF16LineSplitter) Scan(baseOff int64, chunk []byte, onRecord func(endOff int64) bool) {
	if len(chunk) == 0 {
		return
	}
	i := 0
	if u.hasPending {
		var code uint16
		if u.bigEndian {
			code = uint16(u.pending)<<8 | uint16(chunk[0])
		} else {
			code = uint16(u.pending) | uint16(chunk[0])<<8
		}
		u.hasPending = false
		u.pending = 0
		i = 1
		if code == '\n' {
			if !onRecord(baseOff + 1) {
				return
			}
		}
	}

	// SIMD fast path: jump directly to 0x0A bytes and verify 2-byte alignment
	// plus 0x00 partner byte.
	for i+1 < len(chunk) {
		rel := bytes.IndexByte(chunk[i:], '\n')
		if rel < 0 {
			// Skip all remaining complete pairs; save trailing odd byte if any.
			rem := len(chunk) - i
			if rem%2 == 1 {
				u.hasPending = true
				u.pending = chunk[len(chunk)-1]
			}
			return
		}
		pos := i + rel
		if !u.bigEndian {
			// UTF-16 LE: '\n' is [0x0A, 0x00] on an even offset relative to i.
			if (pos-i)%2 == 0 {
				if pos+1 >= len(chunk) {
					u.hasPending = true
					u.pending = chunk[pos]
					return
				}
				if chunk[pos+1] == 0x00 {
					end := pos + 2
					if !onRecord(baseOff + int64(end)) {
						return
					}
					i = end
					continue
				}
				i = pos + 2
				continue
			}
			// 0x0A appeared in the high byte of a non-LF code unit (e.g. U+0Axx).
			i = pos + 1
		} else {
			// UTF-16 BE: '\n' is [0x00, 0x0A] where 0x0A is at an odd offset relative to i.
			if (pos-i)%2 == 1 {
				if chunk[pos-1] == 0x00 {
					end := pos + 1
					if !onRecord(baseOff + int64(end)) {
						return
					}
					i = end
					continue
				}
				i = pos + 1
				continue
			}
			// 0x0A appeared in the high byte; advance past this 2-byte code unit.
			if pos+1 >= len(chunk) {
				u.hasPending = true
				u.pending = chunk[pos]
				return
			}
			i = pos + 2
		}
	}

	if i < len(chunk) {
		u.hasPending = true
		u.pending = chunk[i]
	}
}

func (u *UTF16LineSplitter) Snapshot() uint64 {
	if !u.hasPending {
		return 0
	}
	return 1 | (uint64(u.pending) << 1)
}

func (u *UTF16LineSplitter) Restore(state uint64) {
	u.hasPending = state&1 != 0
	u.pending = byte((state >> 1) & 0xFF)
}

// UTF16CSVRecordSplitter splits RFC 4180 CSV records in UTF-16 LE/BE on
// unquoted 2-byte aligned '\n' (0x000A), preserving quote, field-boundary, and
// odd-byte state across chunks and sparse checkpoints.
type UTF16CSVRecordSplitter struct {
	bigEndian       bool
	delim           uint16
	inQuote         bool
	notAtFieldStart bool
	justClosedQuote bool
	hasPending      bool
	pending         byte
}

// NewUTF16CSVRecordSplitter creates a UTF-16 quote-aware CSV splitter factory.
func NewUTF16CSVRecordSplitter(bigEndian bool, delim byte) func() RecordSplitter {
	if delim == 0 {
		delim = ','
	}
	return func() RecordSplitter {
		return &UTF16CSVRecordSplitter{
			bigEndian: bigEndian,
			delim:     uint16(delim),
		}
	}
}

func (c *UTF16CSVRecordSplitter) Scan(baseOff int64, chunk []byte, onRecord func(endOff int64) bool) {
	if len(chunk) == 0 {
		return
	}
	delim := c.delim
	if delim == 0 {
		delim = ','
	}

	stepUnit := func(u uint16, endOff int64) bool {
		if c.inQuote {
			if u == '"' {
				c.inQuote = false
				c.justClosedQuote = true
				c.notAtFieldStart = true
			}
			return true
		}
		if c.justClosedQuote {
			c.justClosedQuote = false
			switch u {
			case '"':
				c.inQuote = true
			case delim:
				c.notAtFieldStart = false
			case '\n':
				c.notAtFieldStart = false
				return onRecord(endOff)
			case '\r':
			default:
				c.notAtFieldStart = true
			}
			return true
		}
		if !c.notAtFieldStart {
			switch u {
			case '"':
				c.inQuote = true
				c.notAtFieldStart = true
			case delim, '\r':
			case '\n':
				return onRecord(endOff)
			default:
				c.notAtFieldStart = true
			}
			return true
		}
		switch u {
		case delim:
			c.notAtFieldStart = false
		case '\n':
			c.notAtFieldStart = false
			return onRecord(endOff)
		}
		return true
	}

	i := 0
	if c.hasPending {
		var u uint16
		if c.bigEndian {
			u = uint16(c.pending)<<8 | uint16(chunk[0])
		} else {
			u = uint16(c.pending) | uint16(chunk[0])<<8
		}
		c.hasPending = false
		c.pending = 0
		i = 1
		if !stepUnit(u, baseOff+1) {
			return
		}
	}

	for i+1 < len(chunk) {
		var u uint16
		if c.bigEndian {
			u = uint16(chunk[i])<<8 | uint16(chunk[i+1])
		} else {
			u = uint16(chunk[i]) | uint16(chunk[i+1])<<8
		}
		i += 2
		if !stepUnit(u, baseOff+int64(i)) {
			return
		}
	}

	if i < len(chunk) {
		c.hasPending = true
		c.pending = chunk[i]
	}
}

func (c *UTF16CSVRecordSplitter) Snapshot() uint64 {
	var st uint64
	if c.inQuote {
		st |= 1
	}
	if c.notAtFieldStart {
		st |= 2
	}
	if c.justClosedQuote {
		st |= 4
	}
	if c.hasPending {
		st |= 8 | (uint64(c.pending) << 4)
	}
	return st
}

func (c *UTF16CSVRecordSplitter) Restore(state uint64) {
	c.inQuote = state&1 != 0
	c.notAtFieldStart = state&2 != 0
	c.justClosedQuote = state&4 != 0
	c.hasPending = state&8 != 0
	c.pending = byte((state >> 4) & 0xFF)
}
