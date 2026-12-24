// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package getid3

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

func latin1(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// guessText decodes text whose format has no encoding field. Such fields are
// Latin-1 on paper, but most software now writes UTF-8 into them.
func guessText(b []byte) string {
	b, _, _ = bytes.Cut(b, []byte{0})
	if utf8.Valid(b) {
		return clean(string(b))
	}
	return clean(latin1(b))
}

func utf8Text(b []byte) string {
	return clean(strings.ToValidUTF8(string(b), "\uFFFD"))
}

// utf16Text decodes UTF-16, using order when there is no byte order mark.
func utf16Text(b []byte, order binary.ByteOrder) string {
	if len(b) >= 2 {
		switch {
		case b[0] == 0xFF && b[1] == 0xFE:
			b, order = b[2:], binary.LittleEndian
		case b[0] == 0xFE && b[1] == 0xFF:
			b, order = b[2:], binary.BigEndian
		}
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[2*i:])
	}
	return clean(string(utf16.Decode(u)))
}

func clean(s string) string { return strings.Trim(s, " \r\n\t\x00") }

// imageMIME identifies the image types used for cover art.
func imageMIME(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\xFF\xD8\xFF")):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1A\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte("GIF8")):
		return "image/gif"
	case bytes.HasPrefix(b, []byte("BM")):
		return "image/bmp"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}
