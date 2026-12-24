// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package getid3

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	windowSize = 32 << 10 // read-ahead, so small sequential reads stay cheap
	maxRead    = 64 << 20 // largest single element we are willing to load
	maxPicture = 32 << 20
)

// source reads from the input with every access checked against its size.
// Parsers never handle errors themselves: a range that is out of bounds yields
// nil, and the first real I/O error is kept in err for Analyze to return.
type source struct {
	r      io.ReaderAt
	size   int64
	err    error
	window []byte
	at     int64 // file offset of window
}

// read returns exactly n bytes at off, or nil if they are not all there.
// Callers must not modify the result.
func (s *source) read(off, n int64) []byte {
	if s.err != nil || off < 0 || n <= 0 || n > maxRead || off > s.size-n {
		return nil
	}
	if n >= windowSize {
		return s.fetch(off, n)
	}
	if off < s.at || off+n > s.at+int64(len(s.window)) {
		s.window, s.at = s.fetch(off, min(windowSize, s.size-off)), off
		if int64(len(s.window)) < n {
			return nil
		}
	}
	i := off - s.at
	return s.window[i : i+n : i+n]
}

// readUpTo is read for when fewer bytes will do.
func (s *source) readUpTo(off, n int64) []byte {
	return s.read(off, min(n, s.size-off))
}

func (s *source) fetch(off, n int64) []byte {
	b := make([]byte, n)
	got, err := s.r.ReadAt(b, off)
	if got == len(b) {
		return b
	}
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		s.err = err
	}
	return nil
}

// cursor walks an in-memory block. Reading past the end sets bad and yields
// zero values, so callers check once at the end.
type cursor struct {
	b     []byte
	order binary.ByteOrder
	bad   bool
}

func (c *cursor) take(n int64) []byte {
	if n < 0 || n > int64(len(c.b)) {
		c.bad, c.b = true, nil
		return nil
	}
	out := c.b[:n:n]
	c.b = c.b[n:]
	return out
}

func (c *cursor) u32() int64 {
	b := c.take(4)
	if b == nil {
		return 0
	}
	return int64(c.order.Uint32(b))
}

// uintBE decodes a big-endian integer of up to eight bytes.
func uintBE(b []byte) uint64 {
	var v uint64
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	return v
}

func be16At(b []byte, i int) int { return int(binary.BigEndian.Uint16(b[i:])) }
func le16At(b []byte, i int) int { return int(binary.LittleEndian.Uint16(b[i:])) }

func be32At(b []byte, i int) int64 { return int64(binary.BigEndian.Uint32(b[i:])) }
func le32At(b []byte, i int) int64 { return int64(binary.LittleEndian.Uint32(b[i:])) }
