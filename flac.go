// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.audio.flac.php) by James Heinrich.

package getid3

func (p *parser) parseFLAC() {
	p.info.Format, p.info.MIMEType = "flac", "audio/flac"
	a := AudioStream{Codec: "flac", Lossless: true, BitrateMode: "vbr"}
	found := false
	off, last := p.start+4, false
	for !last {
		h := p.src.read(off, 4)
		if h == nil {
			p.warn("FLAC metadata ends early")
			break
		}
		kind, size := h[0]&127, int64(uintBE(h[1:4]))
		last = h[0]&128 != 0
		off += 4
		switch kind {
		case 0:
			var samples uint64
			samples, found = parseStreamInfo(p.src.read(off, size), &a)
			if samples > 0 {
				p.info.Duration = seconds(float64(samples) / float64(a.SampleRate))
			} else if found {
				p.warn("FLAC stream does not state its length")
			}
		case 4:
			if b := p.src.read(off, size); b != nil {
				a.Encoder = p.parseVorbisComment(b)
			}
		case 6:
			if b := p.src.read(off, size); b != nil {
				p.parseFLACPicture(b)
			}
		case 127:
			p.warn("invalid FLAC metadata block at offset %d", off-4)
			last = true
		}
		off += size
	}
	if found {
		p.info.Audio = append(p.info.Audio, a)
	}
}

// parseStreamInfo reads a STREAMINFO block. The sample count is 0 if the
// encoder did not know it.
func parseStreamInfo(b []byte, a *AudioStream) (samples uint64, ok bool) {
	if len(b) < 18 {
		return 0, false
	}
	v := uintBE(b[10:18]) // 20 bits rate, 3 channels, 5 bit depth, 36 samples
	if v>>44 == 0 {
		return 0, false
	}
	a.SampleRate = int(v >> 44)
	a.Channels = int(v>>41&7) + 1
	a.BitsPerSample = int(v>>36&31) + 1
	return v & (1<<36 - 1), true
}
