// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.audio.ogg.php) by James Heinrich.

package getid3

import (
	"bytes"
	"encoding/binary"
)

type oggPage struct {
	first   bool // first page of its stream
	serial  uint32
	granule int64 // -1 if no packet ends on this page
	lacing  []byte
	body    int64 // file offset
	next    int64
}

func (p *parser) oggPageAt(off int64) (pg oggPage, ok bool) {
	h := p.src.read(off, 27)
	if h == nil || !p.step() || string(h[:5]) != "OggS\x00" {
		return pg, false
	}
	pg.first = h[5]&2 != 0
	pg.granule = int64(binary.LittleEndian.Uint64(h[6:]))
	pg.serial = binary.LittleEndian.Uint32(h[14:])
	pg.body = off + 27 + int64(h[26])
	pg.next = pg.body
	if h[26] > 0 {
		if pg.lacing = p.src.read(off+27, int64(h[26])); pg.lacing == nil {
			return pg, false
		}
	}
	for _, n := range pg.lacing {
		pg.next += int64(n)
	}
	return pg, pg.next <= p.end
}

func (p *parser) parseOgg() {
	p.info.Format, p.info.MIMEType = "ogg", "audio/ogg"

	// The first pages of all streams come before anything else, and each holds
	// one identification header.
	var serial uint32
	var a AudioStream
	var preSkip int64
	off := p.start
	for {
		pg, ok := p.oggPageAt(off)
		if !ok || !pg.first {
			p.warn("no Vorbis or Opus stream in this Ogg file")
			return
		}
		b := p.src.read(pg.body, pg.next-pg.body)
		if len(b) >= 28 && string(b[:7]) == "\x01vorbis" {
			a = AudioStream{Codec: "vorbis", Channels: int(b[11]), SampleRate: int(le32At(b, 12)), BitrateMode: "vbr"}
		} else if len(b) >= 19 && string(b[:8]) == "OpusHead" {
			// Opus always decodes at 48 kHz, whatever the source used.
			a = AudioStream{Codec: "opus", Channels: int(b[9]), SampleRate: 48000, BitrateMode: "vbr"}
			preSkip = int64(le16At(b, 10))
			p.info.MIMEType = "audio/ogg; codecs=opus"
		}
		off = pg.next
		if a.Codec != "" {
			serial = pg.serial
			break
		}
	}
	if a.SampleRate == 0 {
		return
	}

	if c, ok := p.oggPacket(off, serial); !ok {
		p.warn("Ogg comment packet is damaged")
	} else if s, found := bytes.CutPrefix(c, []byte("OpusTags")); found {
		a.Encoder = p.parseVorbisComment(s)
	} else if s, found := bytes.CutPrefix(c, []byte("\x03vorbis")); found {
		a.Encoder = p.parseVorbisComment(s)
	}

	if g := p.lastGranule(serial); g > preSkip {
		p.info.Duration = seconds(float64(g-preSkip) / float64(a.SampleRate))
	} else {
		p.warn("cannot find the end of the Ogg stream")
	}
	p.info.Audio = append(p.info.Audio, a)
}

// oggPacket joins the first packet of a stream at or after off, which may be
// spread over many pages.
func (p *parser) oggPacket(off int64, serial uint32) ([]byte, bool) {
	var packet []byte
	for len(packet) < maxRead {
		pg, ok := p.oggPageAt(off)
		if !ok {
			return nil, false
		}
		off = pg.next
		if pg.serial != serial {
			continue
		}
		var n int64
		done := false
		for _, l := range pg.lacing {
			n += int64(l)
			if l < 255 {
				done = true
				break
			}
		}
		packet = append(packet, p.src.read(pg.body, n)...)
		if done {
			return packet, true
		}
	}
	return nil, false
}

// lastGranule searches backwards for the stream's final position.
func (p *parser) lastGranule(serial uint32) int64 {
	const span = 128 << 10 // two pages of the largest possible size
	from := max(p.start, p.end-span)
	b := p.src.read(from, p.end-from)
	for {
		i := bytes.LastIndex(b, []byte("OggS\x00"))
		if i < 0 {
			return 0
		}
		if h := b[i:]; len(h) >= 18 && binary.LittleEndian.Uint32(h[14:]) == serial {
			if g := int64(binary.LittleEndian.Uint64(h[6:])); g > 0 {
				return g
			}
		}
		b = b[:i]
	}
}
