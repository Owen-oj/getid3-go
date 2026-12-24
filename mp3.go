// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.audio.mp3.php) by James Heinrich.

package getid3

import (
	"bytes"
	"strings"
)

var mpegBitrates = [2][4][16]int{ // [low sampling rate][layer][index], kbit/s
	{
		{},
		{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448},
		{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
		{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},
	},
	{
		{},
		{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},
		{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
		{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
	},
}

type mpegFrame struct {
	version    int // 1, 2, or 25 for MPEG-2.5
	layer      int
	bitrate    int // bits per second
	sampleRate int
	channels   int
	samples    int
	size       int64
}

// parseMPEGHeader decodes a frame header. Free-format frames, which do not
// state their bitrate, are not supported.
func parseMPEGHeader(b []byte) (f mpegFrame, ok bool) {
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return f, false
	}
	version, layer := b[1]>>3&3, b[1]>>1&3
	rate, sr := b[2]>>4, b[2]>>2&3
	if version == 1 || layer == 0 || rate == 0 || rate == 15 || sr == 3 || b[3]&3 == 2 {
		return f, false
	}
	f.layer = 4 - int(layer)
	f.sampleRate = [3]int{44100, 48000, 32000}[sr]
	low := 1
	switch version {
	case 3:
		f.version, low = 1, 0
	case 2:
		f.version = 2
		f.sampleRate /= 2
	case 0:
		f.version = 25
		f.sampleRate /= 4
	}
	f.bitrate = mpegBitrates[low][f.layer][rate] * 1000
	f.channels = 2
	if b[3]>>6 == 3 {
		f.channels = 1
	}
	pad := int64(b[2] >> 1 & 1)
	switch {
	case f.layer == 1:
		f.samples = 384
		f.size = (int64(12*f.bitrate/f.sampleRate) + pad) * 4
	case f.layer == 3 && low == 1:
		f.samples = 576
		f.size = int64(72*f.bitrate/f.sampleRate) + pad
	default:
		f.samples = 1152
		f.size = int64(144*f.bitrate/f.sampleRate) + pad
	}
	return f, true
}

func (f mpegFrame) follows(g mpegFrame) bool {
	return f.version == g.version && f.layer == g.layer && f.sampleRate == g.sampleRate
}

func (p *parser) mpegFrameAt(off int64) (mpegFrame, bool) {
	if off > p.end-4 {
		return mpegFrame{}, false
	}
	return parseMPEGHeader(p.src.read(off, 4))
}

// maxMP3Check is enough for the three frames isMP3Frame looks at.
const maxMP3Check = 12 << 10

// isMP3Frame reports whether b starts with an MPEG audio frame. It requires
// two more matching frames after the first, unless the data ends, because the
// four header bytes alone match far too easily.
func isMP3Frame(b []byte) bool {
	first, ok := parseMPEGHeader(b)
	if !ok || first.size > int64(len(b)) {
		return false
	}
	b = b[first.size:]
	for i := 0; i < 2 && len(b) >= 4; i++ {
		f, ok := parseMPEGHeader(b)
		if !ok || !f.follows(first) {
			return false
		}
		b = b[min(f.size, int64(len(b))):]
	}
	return true
}

// findMP3 returns the offset of the first frame within limit bytes, or -1.
func (p *parser) findMP3(from, limit int64) int64 {
	const step = 16 << 10
	for off := from; off < min(from+limit, p.end); off += step {
		b := p.src.read(off, min(step+maxMP3Check, p.end-off))
		for i := 0; i < min(step, len(b)); i++ {
			n := bytes.IndexByte(b[i:], 0xFF)
			if n < 0 {
				break
			}
			i += n
			if isMP3Frame(b[i:]) {
				return off + int64(i)
			}
		}
	}
	return -1
}

func (p *parser) parseMP3() {
	p.info.Format, p.info.MIMEType = "mp3", "audio/mpeg"
	start := p.findMP3(p.start, 1<<20)
	if start < 0 {
		return
	}
	if start > p.start {
		p.warn("%d bytes of unknown data before the first MP3 frame", start-p.start)
		p.start, p.info.DataOffset = start, start
	}
	first, _ := p.mpegFrameAt(start)
	a := AudioStream{
		Codec:       [4]string{"", "mp1", "mp2", "mp3"}[first.layer],
		SampleRate:  first.sampleRate,
		Channels:    first.channels,
		BitrateMode: "cbr",
	}
	audio := p.end - start
	samples, vbrHeader := p.mp3Header(start, first, &a)
	if vbrHeader {
		audio -= first.size // the header frame carries no audio
	}
	if samples == 0 {
		samples, a.BitrateMode = p.countMP3Frames(start+boolInt(vbrHeader)*first.size, first)
	}
	secs := samples / float64(first.sampleRate)
	p.info.Duration = seconds(secs)
	if a.BitrateMode == "cbr" {
		a.Bitrate = first.bitrate
	} else if secs > 0 {
		a.Bitrate = toInt(float64(audio) * 8 / secs)
	}
	p.info.Audio = append(p.info.Audio, a)
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// mp3Header reads the Xing, Info or VBRI header an encoder may leave in the
// first frame. It returns the number of samples, or 0 if that is not stated.
func (p *parser) mp3Header(off int64, f mpegFrame, a *AudioStream) (samples float64, found bool) {
	b := p.src.readUpTo(off, min(f.size, p.end-off))
	if len(b) >= 54 && string(b[36:40]) == "VBRI" {
		a.BitrateMode = "vbr"
		return float64(be32At(b, 50)) * float64(f.samples), true
	}
	at := 4 + 32 // the header sits after the side information
	switch {
	case f.version == 1 && f.channels == 1, f.version != 1 && f.channels == 2:
		at = 4 + 17
	case f.version != 1:
		at = 4 + 9
	}
	if len(b) < at+8 {
		return 0, false
	}
	switch string(b[at : at+4]) {
	case "Xing":
		a.BitrateMode = "vbr"
	case "Info": // what LAME writes for constant bitrate
	default:
		return 0, false
	}
	flags := be32At(b, at+4)
	at += 8
	var frames float64
	for bit, size := range [4]int{4, 4, 100, 4} { // frames, bytes, seek table, quality
		if flags&(1<<bit) == 0 {
			continue
		}
		if bit == 0 && len(b) >= at+4 {
			frames = float64(be32At(b, at))
		}
		at += size
	}
	samples = frames * float64(f.samples)
	if len(b) < at+24 {
		return samples, true
	}
	encoder := clean(strings.ToValidUTF8(string(b[at:at+9]), ""))
	if !strings.HasPrefix(encoder, "LAME") && !strings.HasPrefix(encoder, "Lav") {
		return samples, true
	}
	a.Encoder = encoder
	// Drop the silence the encoder added at both ends.
	delay, padding := int(b[at+21])<<4|int(b[at+22])>>4, int(b[at+22]&15)<<8|int(b[at+23])
	if gap := float64(delay + padding); gap < samples {
		samples -= gap
	}
	return samples, true
}

// countMP3Frames walks the frames of a file that has no header saying how many
// there are.
func (p *parser) countMP3Frames(off int64, first mpegFrame) (samples float64, mode string) {
	// ponytail: files beyond 50000 frames (about 20 minutes) are extrapolated,
	// as getID3 does, instead of reading all of a long recording.
	const maxFrames = 50000
	mode = "cbr"
	begin, frames := off, 0
	for off < p.end-4 && frames < maxFrames {
		f, ok := p.mpegFrameAt(off)
		if !ok || !f.follows(first) {
			next := p.findMP3(off+1, 64<<10)
			if next < 0 {
				if p.end-off > first.size {
					p.warn("no MP3 frames after offset %d", off)
				}
				break
			}
			p.warn("skipped %d bytes of damaged MP3 data at offset %d", next-off, off)
			off = next
			if f, ok = p.mpegFrameAt(off); !ok || !f.follows(first) {
				p.warn("MP3 stream changes format at offset %d", off)
				break
			}
		}
		if f.bitrate != first.bitrate {
			mode = "vbr"
		}
		frames++
		off += f.size
	}
	samples = float64(frames) * float64(first.samples)
	if frames == maxFrames && off < p.end {
		samples *= float64(p.end-begin) / float64(off-begin)
	}
	return samples, mode
}
