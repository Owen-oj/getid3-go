// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.audio.aac.php) by James Heinrich.

package getid3

var aacRates = [16]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// aacChannels maps a channel configuration to a channel count.
func aacChannels(config int) int {
	switch {
	case config == 7 || config == 12 || config == 14:
		return 8
	case config == 11:
		return 7
	case config < 7:
		return config
	}
	return 0
}

type adtsFrame struct {
	rate, channels, blocks int
	size                   int64
}

func parseADTSHeader(b []byte) (f adtsFrame, ok bool) {
	if len(b) < 7 || b[0] != 0xFF || b[1]&0xF6 != 0xF0 {
		return f, false
	}
	f.rate = aacRates[b[2]>>2&15]
	f.channels = aacChannels(int(b[2]&1)<<2 | int(b[3]>>6))
	f.size = int64(b[3]&3)<<11 | int64(b[4])<<3 | int64(b[5]>>5)
	f.blocks = int(b[6]&3) + 1
	return f, f.rate > 0 && f.size >= 7
}

// isADTS reports whether b starts with an AAC frame that is followed by
// another one or by the end of the data.
func isADTS(b []byte) bool {
	f, ok := parseADTSHeader(b)
	if !ok || f.size > int64(len(b)) {
		return false
	}
	b = b[f.size:]
	g, ok := parseADTSHeader(b)
	return len(b) < 7 || ok && g.rate == f.rate
}

func (p *parser) parseAAC() {
	p.info.Format, p.info.MIMEType = "aac", "audio/aac"
	first, ok := parseADTSHeader(p.src.read(p.start, 7))
	if !ok {
		return
	}
	// ponytail: long files are extrapolated like MP3 without a VBR header.
	const maxFrames = 50000
	off, frames, blocks := p.start, 0, 0
	for ; off <= p.end-7 && frames < maxFrames; frames++ {
		f, ok := parseADTSHeader(p.src.read(off, 7))
		if !ok {
			p.warn("no AAC frame at offset %d", off)
			break
		}
		blocks += f.blocks
		off += f.size
	}
	secs := float64(blocks) * 1024 / float64(first.rate)
	if frames == maxFrames && off < p.end {
		secs *= float64(p.end-p.start) / float64(off-p.start)
	}
	p.info.Duration = seconds(secs)
	p.info.Audio = append(p.info.Audio, AudioStream{
		Codec: "aac", SampleRate: first.rate, Channels: first.channels, BitrateMode: "vbr",
	})
}

// parseAudioSpecificConfig reads the AAC setup data found in MP4 and Matroska.
// The rate is the output rate when the file declares HE-AAC up front.
func parseAudioSpecificConfig(b []byte) (rate, channels int) {
	pos := 0
	bits := func(n int) (v int) {
		for ; n > 0; n-- {
			v <<= 1
			if pos/8 < len(b) {
				v |= int(b[pos/8] >> (7 - pos%8) & 1)
			}
			pos++
		}
		return v
	}
	object := func() int {
		if t := bits(5); t != 31 {
			return t
		}
		return 32 + bits(6)
	}
	frequency := func() int {
		if i := bits(4); i != 15 {
			return aacRates[i]
		}
		return bits(24)
	}
	t := object()
	rate, channels = frequency(), aacChannels(bits(4))
	if t == 5 || t == 29 { // SBR, and SBR with parametric stereo
		rate = frequency()
		if t == 29 && channels == 1 {
			channels = 2
		}
	}
	return rate, channels
}
