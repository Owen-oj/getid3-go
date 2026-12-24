// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.audio-video.quicktime.php) by James Heinrich.

package getid3

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
)

type mp4Track struct {
	id        int64
	handler   string
	language  string
	timescale int64
	chapters  []int64 // tracks this one uses for chapter titles or thumbnails

	audio AudioStream
	video VideoStream
	codec string

	samples, ticks, bytes    int64 // totals over all samples
	defaultTicks, defaultLen int64 // for fragments
}

// seconds is the length of the track's samples.
func (t *mp4Track) seconds() float64 {
	if t.timescale == 0 {
		return 0
	}
	return float64(t.ticks) / float64(t.timescale)
}

type mp4Parser struct {
	*parser
	tracks     []*mp4Track
	fragmented bool
	keys       []string // names for the numbered items of QuickTime metadata
}

// boxes calls f for each box between off and end.
func (p *parser) boxes(off, end int64, f func(id string, body, end int64)) {
	for off <= end-8 && p.step() {
		h := p.src.read(off, 8)
		if h == nil {
			return
		}
		size, id, body := be32At(h, 0), string(h[4:8]), off+8
		switch size {
		case 0: // to the end of the file, or a terminator inside user data
			if id == "\x00\x00\x00\x00" {
				return
			}
			size = end - off
		case 1:
			b := p.src.read(body, 8)
			if b == nil {
				return
			}
			body += 8
			size = int64(binary.BigEndian.Uint64(b))
		}
		if size < body-off {
			p.warn("invalid size of MP4 box %q at offset %d", id, off)
			return
		}
		if size > end-off {
			p.warn("MP4 box %q at offset %d is cut short", id, off)
			size = end - off
		}
		f(id, body, off+size)
		off += size
	}
}

func (p *parser) parseMP4() {
	m := &mp4Parser{parser: p}
	p.info.Format = "mov" // files older than MP4 have no ftyp box
	index := false
	p.boxes(p.start, p.end, func(id string, body, end int64) {
		switch id {
		case "ftyp":
			if b := p.src.read(body, 4); b != nil && string(b) != "qt  " {
				p.info.Format = "mp4"
			}
		case "moov":
			index = true
			m.moov(body, end)
		case "moof":
			m.fragmented = true
			p.boxes(body, end, func(id string, body, end int64) {
				if id == "traf" {
					m.traf(body, end)
				}
			})
		case "meta":
			m.meta(body, end)
		}
	})
	if !index {
		p.warn("no moov box, so nothing describes the streams; the recording may be incomplete")
	}
	m.addStreams()

	switch {
	case p.info.Format == "mov":
		p.info.MIMEType = "video/quicktime"
	case len(p.info.Video) == 0 && len(p.info.Audio) > 0:
		p.info.MIMEType = "audio/mp4"
	default:
		p.info.MIMEType = "video/mp4"
	}
}

func (m *mp4Parser) moov(body, end int64) {
	m.boxes(body, end, func(id string, body, end int64) {
		switch id {
		case "mvhd":
			if scale, length, _ := m.timeHeader(body, end); scale > 0 {
				m.info.Duration = seconds(length / float64(scale))
			}
		case "trak":
			if len(m.tracks) == 1000 { // each fragment searches this list
				return
			}
			t := &mp4Track{}
			m.trak(t, body, end)
			m.tracks = append(m.tracks, t)
		case "mvex":
			m.boxes(body, end, func(id string, body, end int64) {
				if b := m.src.read(body, 20); id == "trex" && b != nil && end-body >= 20 {
					if t := m.track(be32At(b, 4)); t != nil {
						t.defaultTicks, t.defaultLen = be32At(b, 12), be32At(b, 16)
					}
				}
			})
		case "udta":
			m.udta(body, end)
		case "meta":
			m.meta(body, end)
		case "cmov":
			m.warn("compressed QuickTime index is not supported")
		}
	})
}

// timeHeader reads the part mvhd and mdhd have in common. after is the offset
// of the field behind the duration.
func (m *mp4Parser) timeHeader(body, end int64) (scale int64, length float64, after int64) {
	b := m.src.readUpTo(body, min(32, end-body))
	switch {
	case len(b) >= 32 && b[0] == 1:
		if v := binary.BigEndian.Uint64(b[24:]); v != math.MaxUint64 {
			length = float64(v)
		}
		return be32At(b, 20), length, body + 32
	case len(b) >= 20 && b[0] == 0:
		if v := be32At(b, 16); v != math.MaxUint32 {
			length = float64(v)
		}
		return be32At(b, 12), length, body + 20
	}
	return 0, 0, end
}

func (m *mp4Parser) track(id int64) *mp4Track {
	for _, t := range m.tracks {
		if t.id == id {
			return t
		}
	}
	return nil
}

func (m *mp4Parser) trak(t *mp4Track, body, end int64) {
	m.boxes(body, end, func(id string, body, end int64) {
		switch id {
		case "tkhd":
			m.tkhd(t, m.src.readUpTo(body, min(96, end-body)))
		case "tref":
			m.boxes(body, end, func(id string, body, end int64) {
				if id == "chap" {
					for b := m.src.read(body, end-body); len(b) >= 4; b = b[4:] {
						t.chapters = append(t.chapters, be32At(b, 0))
					}
				}
			})
		case "mdia":
			m.boxes(body, end, func(id string, body, end int64) {
				switch id {
				case "mdhd":
					var after int64
					t.timescale, _, after = m.timeHeader(body, end)
					if b := m.src.read(after, 2); b != nil {
						t.language = mp4Language(be16At(b, 0))
					}
				case "hdlr":
					if b := m.src.read(body+8, 4); b != nil {
						t.handler = string(b)
					}
				case "minf":
					m.boxes(body, end, func(id string, body, end int64) {
						if id == "stbl" {
							m.stbl(t, body, end)
						}
					})
				}
			})
		}
	})
}

func (m *mp4Parser) tkhd(t *mp4Track, b []byte) {
	at := 0
	if len(b) > 0 && b[0] == 1 {
		at = 12 // 64-bit times
	}
	if len(b) < 84+at {
		return
	}
	idAt := 12
	if at > 0 {
		idAt = 20
	}
	t.id = be32At(b, idAt)
	b = b[at+40:]
	x, y := float64(int32(be32At(b, 0))), float64(int32(be32At(b, 4)))
	t.video.Rotation = (int(math.Round(math.Atan2(y, x)*180/math.Pi)) + 360) % 360
	t.video.DisplayWidth, t.video.DisplayHeight = be16At(b, 36), be16At(b, 40)
}

// mp4Language unpacks three five-bit letters. Smaller values are old Macintosh
// language numbers, which are left out.
func mp4Language(v int) string {
	if v < 0x400 || v == 0x7FFF {
		return ""
	}
	s := string([]byte{byte(v>>10&31) + 0x60, byte(v>>5&31) + 0x60, byte(v&31) + 0x60})
	if s == "und" {
		return ""
	}
	return s
}

func (m *mp4Parser) stbl(t *mp4Track, body, end int64) {
	m.boxes(body, end, func(id string, body, end int64) {
		switch id {
		case "stsd":
			first := true
			m.boxes(body+8, end, func(id string, body, end int64) {
				if first {
					m.sampleEntry(t, id, body, end)
				}
				first = false
			})
		case "stts":
			for b := m.src.read(body+8, end-body-8); len(b) >= 8; b = b[8:] {
				n := be32At(b, 0)
				t.samples += n
				t.ticks += n * be32At(b, 4)
			}
		case "stsz":
			h := m.src.read(body, 12)
			if h == nil {
				return
			}
			if size := be32At(h, 4); size > 0 {
				t.bytes += size * be32At(h, 8)
				return
			}
			for b := m.src.read(body+12, end-body-12); len(b) >= 4; b = b[4:] {
				t.bytes += be32At(b, 0)
			}
		}
	})
}

// traf adds the samples of one track fragment.
func (m *mp4Parser) traf(body, end int64) {
	var t *mp4Track
	var ticks, size int64
	m.boxes(body, end, func(id string, body, end int64) {
		switch id {
		case "tfhd":
			c := cursor{b: m.src.readUpTo(body, min(32, end-body)), order: binary.BigEndian}
			flags := c.u32()
			if t = m.track(c.u32()); t == nil {
				return
			}
			ticks, size = t.defaultTicks, t.defaultLen
			if flags&1 != 0 {
				c.take(8)
			}
			if flags&2 != 0 {
				c.take(4)
			}
			if flags&8 != 0 {
				ticks = c.u32()
			}
			if flags&16 != 0 {
				size = c.u32()
			}
		case "trun":
			if t == nil {
				return
			}
			c := cursor{b: m.src.read(body, end-body), order: binary.BigEndian}
			flags, n := c.u32(), c.u32()
			for _, bit := range []int64{1, 4} {
				if flags&bit != 0 {
					c.take(4)
				}
			}
			t.samples += n
			if flags&0x100 == 0 {
				t.ticks += n * ticks
			}
			if flags&0x200 == 0 {
				t.bytes += n * size
			}
			for ; flags&0xF00 != 0 && n > 0 && !c.bad; n-- {
				for bit := int64(0x100); bit <= 0x800; bit <<= 1 {
					if flags&bit == 0 {
						continue
					}
					switch v := c.u32(); bit {
					case 0x100:
						t.ticks += v
					case 0x200:
						t.bytes += v
					}
				}
			}
		}
	})
}

func (m *mp4Parser) sampleEntry(t *mp4Track, id string, body, end int64) {
	switch t.handler {
	case "vide":
		b := m.src.read(body, 78)
		if b == nil || end-body < 78 {
			return
		}
		t.video.Width, t.video.Height = be16At(b, 24), be16At(b, 26)
		m.boxes(body+78, end, func(child string, body, end int64) {
			switch child {
			case "sinf":
				id = m.originalFormat(id, body, end)
			case "esds":
				if o, _, _ := parseESDS(m.src.read(body, end-body)); mp4Objects[o] != "" {
					t.codec = mp4Objects[o]
				}
			}
		})
		if t.codec == "" || id != "mp4v" {
			t.codec = fourCC(id)
		}
	case "soun":
		m.audioEntry(t, id, body, end)
	default:
		if t.codec = mp4Subtitles[id]; t.codec == "" {
			t.codec = fourCC(id)
		}
	}
}

// originalFormat finds the codec of an encrypted stream.
func (m *mp4Parser) originalFormat(id string, body, end int64) string {
	m.boxes(body, end, func(child string, body, end int64) {
		if b := m.src.read(body, 4); child == "frma" && b != nil {
			id = string(b)
		}
	})
	return id
}

func (m *mp4Parser) audioEntry(t *mp4Track, id string, body, end int64) {
	b := m.src.readUpTo(body, min(64, end-body))
	if len(b) < 28 {
		return
	}
	a := &t.audio
	a.Channels, a.SampleRate = be16At(b, 16), be16At(b, 24)
	bits, children := be16At(b, 18), int64(28)
	var float, little bool
	switch version := be16At(b, 8); {
	case m.info.Format != "mov":
	case version == 1:
		children = 44
	case version == 2 && len(b) >= 56:
		children = 64
		a.SampleRate = toInt(math.Float64frombits(binary.BigEndian.Uint64(b[32:])))
		a.Channels = int(be32At(b, 40) & 0xFFFF)
		bits = int(be32At(b, 48) & 0xFFFF)
		float, little = b[55]&1 != 0, b[55]&2 == 0
	}

	object := 0
	var visit func(child string, body, end int64)
	visit = func(child string, body, end int64) {
		b := m.src.readUpTo(body, min(end-body, 4096))
		switch child {
		case "sinf":
			id = m.originalFormat(id, body, end)
		case "wave": // QuickTime puts the codec's boxes one level down
			m.boxes(body, end, func(child string, body, end int64) {
				if child != "wave" {
					visit(child, body, end)
				}
			})
		case "enda":
			little = len(b) >= 2 && b[1] == 1
		case "pcmC":
			if len(b) >= 6 {
				little, bits = b[4]&1 != 0, int(b[5])
			}
		case "esds":
			o, bitrate, config := parseESDS(b)
			object, a.Bitrate = o, bitrate
			if strings.HasPrefix(mp4Objects[o], "aac") {
				if rate, channels := parseAudioSpecificConfig(config); len(config) >= 2 && rate > 0 {
					a.SampleRate = rate
					if channels > 0 {
						a.Channels = channels
					}
				}
			}
		case "alac":
			if len(b) >= 28 {
				bits, a.Channels, a.SampleRate = int(b[9]), int(b[13]), int(be32At(b, 24))
			}
		case "dfLa":
			if len(b) >= 8 {
				parseStreamInfo(b[8:], a)
				bits = a.BitsPerSample
			}
		case "dOps":
			if len(b) >= 2 {
				a.Channels, a.SampleRate = int(b[1]), 48000
			}
		case "dac3":
			if len(b) >= 2 {
				a.Channels = ac3Channels(int(b[1]>>3&7), int(b[1]>>2&1))
			}
		case "dec3":
			if len(b) >= 4 {
				a.Channels = ac3Channels(int(b[3]>>1&7), int(b[3]&1))
			}
		}
	}
	m.boxes(body+children, end, visit)

	switch id {
	case "mp4a":
		if t.codec = mp4Objects[object]; t.codec == "" {
			t.codec = "aac"
		}
	case "sowt":
		t.codec = pcmCodec(false, false, bits)
	case "twos", "in24", "in32", "ipcm", "lpcm", "NONE":
		if n, err := strconv.Atoi(id[2:]); err == nil {
			bits = n
		}
		t.codec = pcmCodec(float, !little, bits)
	case "fl32", "fl64", "fpcm":
		if n, err := strconv.Atoi(id[2:]); err == nil {
			bits = n
		}
		t.codec = pcmCodec(true, !little, bits)
	default:
		if t.codec = mp4Audio[id]; t.codec == "" {
			t.codec = clean(strings.ToValidUTF8(id, "?"))
		}
	}
	a.Codec = t.codec
	a.setBits(bits)
}

func ac3Channels(mode, lfe int) int {
	return [8]int{2, 1, 2, 3, 3, 4, 4, 5}[mode] + lfe
}

// parseESDS reads the MPEG-4 decoder setup: object type, average bitrate and
// codec-specific data.
func parseESDS(b []byte) (object, bitrate int, config []byte) {
	c := cursor{b: b, order: binary.BigEndian}
	c.take(4) // version and flags
	for len(c.b) >= 2 {
		tag, size := c.take(1)[0], int64(0)
		for i := 0; i < 4; i++ {
			l := c.take(1)
			if l == nil {
				return object, bitrate, config
			}
			size = size<<7 | int64(l[0]&127)
			if l[0]&128 == 0 {
				break
			}
		}
		switch tag {
		case 3: // contains the others
			h := c.take(3)
			if h == nil {
				return object, bitrate, config
			}
			if h[2]&0x80 != 0 {
				c.take(2)
			}
			if h[2]&0x40 != 0 {
				if n := c.take(1); n != nil {
					c.take(int64(n[0]))
				}
			}
			if h[2]&0x20 != 0 {
				c.take(2)
			}
		case 4:
			if h := c.take(13); h != nil {
				object, bitrate = int(h[0]), int(be32At(h, 9))
			}
		case 5:
			return object, bitrate, c.take(min(size, int64(len(c.b))))
		default:
			c.take(size)
		}
	}
	return object, bitrate, config
}

// addStreams turns the collected tracks into streams.
func (m *mp4Parser) addStreams() {
	helpers := map[int64]bool{}
	var longest float64
	for _, t := range m.tracks {
		for _, id := range t.chapters {
			helpers[id] = true
		}
		longest = max(longest, t.seconds())
	}
	if m.fragmented || m.info.Duration == 0 {
		m.info.Duration = seconds(longest)
	}
	for _, t := range m.tracks {
		if t.codec == "" || helpers[t.id] {
			continue
		}
		bitrate := 0
		if s := t.seconds(); s > 0 {
			bitrate = toInt(float64(t.bytes) * 8 / s)
		}
		switch t.handler {
		case "vide":
			v := t.video
			v.Codec, v.Language, v.Bitrate = t.codec, t.language, bitrate
			if s := t.seconds(); s > 0 && t.samples > 0 {
				v.FrameRate = math.Round(float64(t.samples)/s*1000) / 1000
			}
			m.info.Video = append(m.info.Video, v)
		case "soun":
			a := t.audio
			a.Language = t.language
			if bitrate > 0 {
				a.Bitrate = bitrate
			}
			m.info.Audio = append(m.info.Audio, a)
		case "sbtl", "subt", "text", "clcp":
			m.info.Subtitles = append(m.info.Subtitles, SubtitleStream{Codec: t.codec, Language: t.language})
		}
	}
}

func (m *mp4Parser) udta(body, end int64) {
	m.boxes(body, end, func(id string, body, end int64) {
		if id == "meta" {
			m.meta(body, end)
			return
		}
		key := mp4Tags[id]
		if key == "" || id[0] != 0xA9 {
			return
		}
		// QuickTime text: length, language, characters
		if h := m.src.read(body, 4); h != nil {
			if n := int64(be16At(h, 0)); n <= end-body-4 {
				m.tags("quicktime").add(key, guessText(m.src.read(body+4, n)))
			}
		}
	})
}

func (m *mp4Parser) meta(body, end int64) {
	// MP4 has four bytes of version and flags here, QuickTime does not.
	if b := m.src.read(body, 8); b != nil && string(b[4:8]) != "hdlr" {
		body += 4
	}
	m.keys = nil
	m.boxes(body, end, func(id string, body, end int64) {
		switch id {
		case "keys":
			m.boxes(body+8, end, func(_ string, body, end int64) {
				key := string(m.src.read(body, min(end-body, 1024)))
				m.keys = append(m.keys, strings.TrimPrefix(key, "com.apple.quicktime."))
			})
		case "ilst":
			m.boxes(body, end, m.ilstItem)
		}
	})
}

func (m *mp4Parser) ilstItem(id string, body, end int64) {
	key := mp4Tags[id]
	if n := be32At([]byte(id), 0); n >= 1 && n <= int64(len(m.keys)) {
		key = m.keys[n-1]
	}
	tags := m.tags("quicktime")
	m.boxes(body, end, func(child string, body, end int64) {
		if child == "name" && id == "----" {
			key = utf8Text(m.src.read(body+4, min(end-body-4, 1024)))
			return
		}
		h := m.src.read(body, 8)
		if child != "data" || h == nil || end-body <= 8 {
			return
		}
		kind := be32At(h, 0) & 0xFFFFFF
		b := m.src.read(body+8, end-body-8)
		switch {
		case id == "covr" || kind == 13 || kind == 14 || kind == 27:
			m.addPicture(Picture{Type: pictureTypes[3], Data: b})
		case id == "trkn" || id == "disk":
			if len(b) >= 6 && be16At(b, 2) > 0 {
				s := strconv.Itoa(be16At(b, 2))
				if n := be16At(b, 4); n > 0 {
					s += "/" + strconv.Itoa(n)
				}
				tags.add(key, s)
			}
		case id == "gnre":
			if len(b) >= 2 && be16At(b, 0) > 0 {
				tags.add(key, genreName(strconv.Itoa(be16At(b, 0)-1)))
			}
		case kind == 21 || kind == 22 || kind == 0 && mp4Integers[id]:
			if len(b) <= 8 {
				tags.add(key, strconv.FormatUint(uintBE(b), 10))
			}
		case kind == 2:
			tags.add(key, utf16Text(b, binary.BigEndian))
		case kind <= 1 && key == "genre":
			for _, g := range strings.Split(utf8Text(b), ";") {
				tags.add(key, g)
			}
		case kind <= 1:
			tags.add(key, utf8Text(b))
		}
	})
}

var mp4Objects = map[int]string{
	0x20: "mpeg4", 0x40: "aac", 0x60: "mpeg2video", 0x61: "mpeg2video", 0x62: "mpeg2video", 0x63: "mpeg2video",
	0x64: "mpeg2video", 0x65: "mpeg2video", 0x66: "aac", 0x67: "aac", 0x68: "aac", 0x69: "mp3", 0x6A: "mpeg1video",
	0x6B: "mp3", 0x6C: "mjpeg", 0xA5: "ac3", 0xA6: "eac3", 0xA9: "dts", 0xAD: "opus", 0xDD: "vorbis",
}

var mp4Audio = map[string]string{
	"alac": "alac", "fLaC": "flac", "Opus": "opus", "ac-3": "ac3", "ec-3": "eac3", "ac-4": "ac4", ".mp3": "mp3",
	"ms\x00\x55": "mp3", "ms\x00\x02": "adpcm_ms", "ima4": "adpcm_ima_qt", "raw ": "pcm_u8", "ulaw": "pcm_mulaw",
	"alaw": "pcm_alaw", "samr": "amr_nb", "sawb": "amr_wb", "dtsc": "dts", "dtsh": "dts", "dtsl": "dts", "dtse": "dts",
	"mlpa": "truehd", "apac": "apple_apac",
}

var mp4Subtitles = map[string]string{
	"tx3g": "mov_text", "text": "mov_text", "wvtt": "webvtt", "stpp": "ttml", "c608": "eia_608", "c708": "eia_708",
}

// mp4Integers lists items that some writers store without a type.
var mp4Integers = map[string]bool{
	"tmpo": true, "cpil": true, "pgap": true, "pcst": true, "stik": true, "hdvd": true, "rtng": true, "tvsn": true, "tves": true,
}

var mp4Tags = map[string]string{
	"\xA9alb": "album", "\xA9ART": "artist", "\xA9art": "artist", "\xA9aut": "author", "\xA9cmt": "comment",
	"\xA9com": "comment", "\xA9cpy": "copyright", "\xA9day": "creation_date", "\xA9dir": "director", "\xA9enc": "encoded_by",
	"\xA9fmt": "format", "\xA9gen": "genre", "\xA9grp": "grouping", "\xA9hst": "host_computer", "\xA9inf": "information",
	"\xA9lyr": "lyrics", "\xA9mak": "make", "\xA9mod": "model", "\xA9nam": "title", "\xA9ope": "composer",
	"\xA9prd": "producer", "\xA9PRD": "product", "\xA9prf": "performers", "\xA9req": "system_requirements",
	"\xA9src": "source_credit", "\xA9swr": "software", "\xA9too": "encoding_tool", "\xA9trk": "track_number",
	"\xA9url": "url", "\xA9wrn": "warning", "\xA9wrt": "composer", "\xA9xyz": "location.iso6709",
	"aART": "album_artist", "apID": "purchase_account", "catg": "category", "covr": "picture", "cpil": "compilation",
	"cprt": "copyright", "desc": "description", "disk": "disc_number", "egid": "episode_guid", "gnre": "genre",
	"hdvd": "hd_video", "ldes": "description_long", "keyw": "keyword", "pcst": "podcast", "pgap": "gapless_playback",
	"purd": "purchase_date", "purl": "podcast_url", "rtng": "rating", "soaa": "sort_album_artist", "soal": "sort_album",
	"soar": "sort_artist", "soco": "sort_composer", "sonm": "sort_title", "sosn": "sort_show", "stik": "stik",
	"tmpo": "bpm", "trkn": "track_number", "tven": "tv_episode_id", "tves": "tv_episode", "tvnn": "tv_network_name",
	"tvsh": "tv_show_name", "tvsn": "tv_season",
}
