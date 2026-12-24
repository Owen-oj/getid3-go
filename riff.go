// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.audio-video.riff.php) by James Heinrich.

package getid3

import (
	"encoding/binary"
	"strings"
	"time"
)

type riffChunk struct {
	id         string
	body, size int64
}

func (c riffChunk) end() int64 { return c.body + c.size }

// riffChunks calls f for each chunk between off and end. Sizes that run past
// end are cut to fit and passed on with cut set.
func (p *parser) riffChunks(off, end int64, f func(c riffChunk, cut bool)) {
	for off <= end-8 && p.step() {
		h := p.src.read(off, 8)
		if h == nil {
			return
		}
		c := riffChunk{string(h[:4]), off + 8, le32At(h, 4)}
		for _, x := range h[:4] {
			if x < ' ' || x > '~' {
				p.warn("invalid RIFF chunk at offset %d", off)
				return
			}
		}
		if c.id == "data" && p.rf64Data > 0 {
			c.size = p.rf64Data
		}
		cut := c.size > end-c.body
		if cut {
			c.size = end - c.body
		}
		f(c, cut)
		off = c.end() + c.size&1
	}
}

// riffEnd returns where the outer chunk ends; writers that stream leave its
// size as zero or all ones.
func (p *parser) riffEnd() int64 {
	h := p.src.read(p.start, 8)
	if h == nil {
		return p.start
	}
	if size := le32At(h, 4); size > 0 && size < 1<<32-1 {
		return min(p.start+8+size, p.end)
	}
	return p.end
}

func (p *parser) parseWAV() {
	p.info.Format, p.info.MIMEType = "wav", "audio/wav"
	var a AudioStream
	var byteRate, samples, dataSize int64
	p.riffChunks(p.start+12, p.riffEnd(), func(c riffChunk, cut bool) {
		switch c.id {
		case "ds64": // RF64 keeps the real sizes here
			if b := p.src.read(c.body, 16); b != nil && c.size >= 16 {
				p.rf64Data = int64(binary.LittleEndian.Uint64(b[8:]))
				if p.rf64Data < 0 {
					p.rf64Data = 0
				}
			}
		case "fmt ":
			a, byteRate = parseWaveFormat(p.src.readUpTo(c.body, min(c.size, 40)))
		case "fact":
			if b := p.src.read(c.body, 4); b != nil && c.size >= 4 {
				samples = le32At(b, 0)
			}
		case "data":
			dataSize = c.size
			if h := p.src.read(c.body-4, 4); cut && h != nil && le32At(h, 0) != 1<<32-1 {
				p.warn("WAV audio data is cut short")
			}
		case "LIST":
			p.riffInfo(c)
		case "id3 ", "ID3 ":
			p.parseID3v2(c.body, c.end())
		}
	})
	if a.Codec == "" {
		return
	}
	switch {
	case byteRate > 0 && (samples == 0 || strings.HasPrefix(a.Codec, "pcm_")):
		p.info.Duration = seconds(float64(dataSize) / float64(byteRate))
	case samples > 0 && a.SampleRate > 0:
		p.info.Duration = seconds(float64(samples) / float64(a.SampleRate))
	}
	a.BitrateMode = "cbr"
	p.info.Audio = append(p.info.Audio, a)
}

// parseWaveFormat reads a WAVEFORMATEX structure.
func parseWaveFormat(b []byte) (a AudioStream, byteRate int64) {
	if len(b) < 14 {
		return a, 0
	}
	tag, bits := le16At(b, 0), 0
	if len(b) >= 16 {
		bits = le16At(b, 14)
	}
	if tag == 0xFFFE && len(b) >= 26 { // extensible: the real tag starts the GUID
		tag = le16At(b, 24)
	}
	a.Codec = waveCodec(tag, bits)
	a.Channels = le16At(b, 2)
	a.SampleRate = int(le32At(b, 4))
	byteRate = le32At(b, 8)
	a.Bitrate = int(byteRate * 8)
	a.setBits(bits)
	return a, byteRate
}

// riffInfo reads the tags of a LIST chunk of type INFO.
func (p *parser) riffInfo(list riffChunk) {
	if t := p.src.read(list.body, 4); string(t) != "INFO" || list.size < 4 {
		return
	}
	tags := p.tags("riff")
	p.riffChunks(list.body+4, list.end(), func(c riffChunk, _ bool) {
		if key := riffTags[c.id]; key != "" {
			tags.add(key, guessText(p.src.read(c.body, c.size)))
		}
	})
}

func (p *parser) parseAVI() {
	p.info.Format, p.info.MIMEType = "avi", "video/avi"
	var frames int64 // from the OpenDML header, which counts past the first 1 GB
	p.riffChunks(p.start+12, p.riffEnd(), func(c riffChunk, _ bool) {
		if c.id != "LIST" || c.size < 4 {
			return
		}
		switch string(p.src.read(c.body, 4)) {
		case "INFO":
			p.riffInfo(c)
		case "hdrl":
			p.riffChunks(c.body+4, c.end(), func(c riffChunk, _ bool) {
				if c.id != "LIST" || c.size < 4 {
					return
				}
				switch string(p.src.read(c.body, 4)) {
				case "strl":
					p.aviStream(c)
				case "odml":
					if b := p.src.read(c.body+4, 12); b != nil && string(b[:4]) == "dmlh" {
						frames = le32At(b, 8)
					}
				}
			})
		}
	})
	if len(p.info.Video) > 0 && p.info.Video[0].FrameRate > 0 {
		p.info.Duration = max(p.info.Duration, seconds(float64(frames)/p.info.Video[0].FrameRate))
	}
}

func (p *parser) aviStream(list riffChunk) {
	var head, format []byte
	var name string
	p.riffChunks(list.body+4, list.end(), func(c riffChunk, _ bool) {
		switch c.id {
		case "strh":
			head = p.src.readUpTo(c.body, min(c.size, 48))
		case "strf":
			format = p.src.readUpTo(c.body, min(c.size, 48))
		case "strn":
			name = guessText(p.src.read(c.body, c.size))
		}
	})
	if len(head) < 36 {
		p.warn("AVI stream without a header")
		return
	}
	var rate float64
	var length time.Duration
	if scale := le32At(head, 20); scale > 0 {
		rate = float64(le32At(head, 24)) / float64(scale)
	}
	if rate > 0 {
		length = seconds(float64(le32At(head, 32)) / rate)
	}
	switch string(head[:4]) {
	case "vids":
		v := VideoStream{FrameRate: rate, Name: name}
		var id string
		v.Width, v.Height, id = parseBitmapInfo(format)
		if v.Codec = fourCC(id); v.Codec == "" {
			v.Codec = fourCC(string(head[4:8]))
		}
		p.info.Video = append(p.info.Video, v)
	case "auds":
		a, _ := parseWaveFormat(format)
		a.Name = name
		p.info.Audio = append(p.info.Audio, a)
	case "txts":
		p.info.Subtitles = append(p.info.Subtitles, SubtitleStream{Codec: fourCC(string(head[4:8])), Name: name})
	default:
		return
	}
	p.info.Duration = max(p.info.Duration, length)
}

// parseBitmapInfo reads a BITMAPINFOHEADER.
func parseBitmapInfo(b []byte) (width, height int, codec string) {
	if len(b) < 20 {
		return 0, 0, ""
	}
	width, height = int(int32(le32At(b, 4))), int(int32(le32At(b, 8)))
	return max(width, -width), max(height, -height), string(b[16:20]) // negative means top-down
}

var riffTags = map[string]string{
	"IARL": "archivallocation", "IART": "artist", "ICDS": "costumedesigner", "ICMS": "commissionedby", "ICMT": "comment",
	"ICNT": "country", "ICOP": "copyright", "ICRD": "creationdate", "IDIM": "dimensions", "IDIT": "digitizationdate",
	"IDPI": "resolution", "IDST": "distributor", "IEDT": "editor", "IENG": "engineers", "IFRM": "totaltracks",
	"IGNR": "genre", "IKEY": "keywords", "ILGT": "lightness", "ILNG": "language", "IMED": "originalmedium",
	"IMUS": "composer", "INAM": "title", "IPDS": "productiondesigner", "IPLT": "palette", "IPRD": "product",
	"IPRO": "producer", "IPRT": "part", "IRTD": "rating", "ISBJ": "subject", "ISFT": "software",
	"ISGN": "secondarygenre", "ISHP": "sharpness", "ISRC": "sourcesupplier", "ISRF": "digitizationsource",
	"ISTD": "productionstudio", "ISTR": "starring", "ITCH": "encoded_by", "ITRK": "track_number", "IWEB": "url",
	"IWRI": "writer",
}
