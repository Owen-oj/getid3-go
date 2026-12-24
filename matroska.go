// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.audio-video.matroska.php) by James Heinrich.

package getid3

import (
	"bytes"
	"math"
	"math/bits"
	"path"
	"strings"
)

const (
	idEBML        = 0x1A45DFA3
	idSegment     = 0x18538067
	idSeekHead    = 0x114D9B74
	idInfo        = 0x1549A966
	idTracks      = 0x1654AE6B
	idTags        = 0x1254C367
	idAttachments = 0x1941A469
	idCluster     = 0x1F43B675
)

type element struct {
	id        uint64
	body, end int64
	unknown   bool // size not stated; end is that of the parent
}

type mkvParser struct {
	*parser
	segment  element
	seeks    []mkvSeek
	visited  map[int64]bool // element bodies already read
	scale    float64        // seconds per timestamp unit
	trackIDs []uint64       // UIDs, in the order of streams
	streams  []func(bitrate int)
	bitrates map[uint64]int
	cluster  element // the first one
}

type mkvSeek struct {
	id  uint64
	off int64
}

// elementAt reads the header of the element at off.
func (p *parser) elementAt(off, end int64) (e element, ok bool) {
	b := p.src.readUpTo(off, min(12, end-off))
	if len(b) < 2 {
		return e, false
	}
	n := bits.LeadingZeros8(b[0]) + 1
	if n > 4 || len(b) <= n {
		return e, false
	}
	e.id = uintBE(b[:n])
	b = b[n:]
	size, m := vint(b)
	if m == 0 {
		return e, false
	}
	e.body = off + int64(n+m)
	if size == 1<<(7*m)-1 {
		e.unknown, e.end = true, end
	} else {
		e.end = e.body + int64(size)
	}
	return e, true
}

// vint decodes a variable-length integer and returns its length, or 0 if it is
// invalid.
func vint(b []byte) (v uint64, n int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n = bits.LeadingZeros8(b[0]) + 1
	if len(b) < n {
		return 0, 0
	}
	return uintBE(b[:n]) &^ (1 << (7 * n)), n
}

// elements calls f for each child element until f returns false.
func (p *parser) elements(off, end int64, f func(e element) bool) {
	for off < end && p.step() {
		e, ok := p.elementAt(off, end)
		if !ok {
			p.warn("invalid Matroska element at offset %d", off)
			return
		}
		if e.end > end {
			p.warn("Matroska element %X at offset %d is cut short", e.id, off)
			e.end = end
		}
		if !f(e) {
			return
		}
		off = e.end
	}
}

func (p *parser) elementUint(e element) uint64 {
	if e.end-e.body > 8 {
		return 0
	}
	return uintBE(p.src.read(e.body, e.end-e.body))
}

func (p *parser) elementFloat(e element) float64 {
	switch v := p.elementUint(e); e.end - e.body {
	case 4:
		return float64(math.Float32frombits(uint32(v)))
	case 8:
		return math.Float64frombits(v)
	}
	return 0
}

func (p *parser) elementText(e element) string {
	b, _, _ := bytes.Cut(p.src.read(e.body, e.end-e.body), []byte{0})
	return utf8Text(b)
}

func (p *parser) parseMatroska() {
	m := &mkvParser{parser: p, visited: map[int64]bool{}, scale: 0.001, bitrates: map[uint64]int{}}
	p.info.Format = "matroska"
	p.elements(p.start, p.end, func(e element) bool {
		switch e.id {
		case idEBML:
			p.elements(e.body, e.end, func(e element) bool {
				if e.id == 0x4282 && p.elementText(e) == "webm" {
					p.info.Format = "webm"
				}
				return true
			})
		case idSegment:
			m.segment = e
			m.parseSegment()
			return false
		}
		return true
	})
	for i, set := range m.streams {
		set(m.bitrates[m.trackIDs[i]])
	}
	kind := "video/"
	if len(p.info.Video) == 0 && len(p.info.Audio) > 0 {
		kind = "audio/"
	}
	p.info.MIMEType = kind + map[string]string{"webm": "webm", "matroska": "x-matroska"}[p.info.Format]
}

func (m *mkvParser) parseSegment() {
	m.elements(m.segment.body, m.segment.end, func(e element) bool {
		if e.id != idCluster {
			m.topLevel(e)
			return true
		}
		if m.cluster.id == 0 {
			m.cluster = e
		}
		// The seek table says where the rest is. Without one, step over the
		// clusters if their size allows it.
		return len(m.seeks) == 0 && !e.unknown
	})
	for i := 0; i < len(m.seeks) && i < 100; i++ { // topLevel may add more
		s := m.seeks[i]
		if e, ok := m.elementAt(s.off, m.segment.end); ok && e.id == s.id && e.end <= m.segment.end {
			m.topLevel(e)
		}
	}
	if m.info.Duration == 0 && m.cluster.id != 0 {
		m.durationFromClusters()
	}
}

func (m *mkvParser) topLevel(e element) {
	if m.visited[e.body] {
		return
	}
	m.visited[e.body] = true
	switch e.id {
	case idSeekHead:
		m.elements(e.body, e.end, func(e element) bool {
			if e.id == 0x4DBB {
				var s mkvSeek
				m.elements(e.body, e.end, func(e element) bool {
					switch e.id {
					case 0x53AB:
						s.id = m.elementUint(e)
					case 0x53AC:
						s.off = m.segment.body + int64(m.elementUint(e))
					}
					return true
				})
				switch s.id {
				case idSeekHead, idInfo, idTracks, idTags, idAttachments:
					m.seeks = append(m.seeks, s)
				}
			}
			return true
		})
	case idInfo:
		m.segmentInfo(e)
	case idTracks:
		m.elements(e.body, e.end, func(e element) bool {
			if e.id == 0xAE {
				m.track(e)
			}
			return true
		})
	case idTags:
		m.elements(e.body, e.end, func(e element) bool {
			if e.id == 0x7373 {
				m.tag(e)
			}
			return true
		})
	case idAttachments:
		m.elements(e.body, e.end, func(e element) bool {
			if e.id == 0x61A7 {
				m.attachment(e)
			}
			return true
		})
	}
}

func (m *mkvParser) segmentInfo(e element) {
	var length float64
	tags := m.tags("matroska")
	m.elements(e.body, e.end, func(e element) bool {
		switch e.id {
		case 0x2AD7B1:
			if ns := m.elementUint(e); ns > 0 {
				m.scale = float64(ns) / 1e9
			}
		case 0x4489:
			length = m.elementFloat(e)
		case 0x7BA9:
			tags.add("title", m.elementText(e))
		case 0x4D80:
			tags.add("muxingapp", m.elementText(e))
		case 0x5741:
			tags.add("writingapp", m.elementText(e))
		}
		return true
	})
	m.info.Duration = seconds(length * m.scale)
}

func (m *mkvParser) track(e element) {
	var kind, uid, displayUnit uint64
	var codecID, bcp47 string
	var private []byte
	var bitDepth int
	var v VideoStream
	var a AudioStream
	name, language := "", "eng" // the default the specification sets
	m.elements(e.body, e.end, func(e element) bool {
		switch e.id {
		case 0x73C5:
			uid = m.elementUint(e)
		case 0x83:
			kind = m.elementUint(e)
		case 0x536E:
			name = m.elementText(e)
		case 0x22B59C:
			language = m.elementText(e)
		case 0x22B59D:
			bcp47 = m.elementText(e)
		case 0x86:
			codecID = m.elementText(e)
		case 0x63A2:
			private = m.src.readUpTo(e.body, min(e.end-e.body, 4096))
		case 0x23E383:
			if ns := m.elementUint(e); ns > 0 {
				v.FrameRate = math.Round(1e12/float64(ns)) / 1000
			}
		case 0xE0:
			m.elements(e.body, e.end, func(e element) bool {
				n := m.elementUint(e)
				size := int(min(n, 1<<31-1))
				switch e.id {
				case 0xB0:
					v.Width = size
				case 0xBA:
					v.Height = size
				case 0x54B0:
					v.DisplayWidth = size
				case 0x54BA:
					v.DisplayHeight = size
				case 0x54B2:
					displayUnit = n
				}
				return true
			})
		case 0xE1:
			output := 0
			m.elements(e.body, e.end, func(e element) bool {
				switch e.id {
				case 0xB5:
					a.SampleRate = toInt(m.elementFloat(e))
				case 0x78B5: // differs for HE-AAC
					output = toInt(m.elementFloat(e))
				case 0x9F:
					a.Channels = int(min(m.elementUint(e), 1<<16))
				case 0x6264:
					bitDepth = int(min(m.elementUint(e), 1<<16))
				}
				return true
			})
			if output > 0 {
				a.SampleRate = output
			}
		}
		return true
	})
	if bcp47 != "" {
		language = bcp47
	}
	if language == "und" {
		language = ""
	}
	codec := mkvCodec(codecID, bitDepth)

	switch kind {
	case 1:
		if len(private) >= 8 {
			switch codecID {
			case "V_MS/VFW/FOURCC":
				_, _, id := parseBitmapInfo(private)
				codec = fourCC(id)
			case "V_QUICKTIME": // a sample description
				codec = fourCC(string(private[4:8]))
			}
		}
		if displayUnit != 0 && v.DisplayWidth > 0 && v.DisplayHeight > 0 { // a ratio, not pixels
			v.DisplayWidth, v.DisplayHeight = toInt(float64(v.Height)*float64(v.DisplayWidth)/float64(v.DisplayHeight)), v.Height
		}
		v.Codec, v.Language, v.Name = codec, language, name
		m.info.Video = append(m.info.Video, v)
		i := len(m.info.Video) - 1
		m.streams = append(m.streams, func(bitrate int) { m.info.Video[i].Bitrate = bitrate })
	case 2:
		if a.SampleRate == 0 {
			a.SampleRate = 8000 // defaults, like the language
		}
		if a.Channels == 0 {
			a.Channels = 1
		}
		switch {
		case codecID == "A_MS/ACM" && len(private) >= 2:
			w, _ := parseWaveFormat(private)
			codec = w.Codec
		case codec == "flac" && len(private) >= 8:
			parseStreamInfo(private[8:], &a)
			bitDepth = a.BitsPerSample
		}
		a.Codec, a.Language, a.Name = codec, language, name
		a.setBits(bitDepth)
		m.info.Audio = append(m.info.Audio, a)
		i := len(m.info.Audio) - 1
		pcm := 0
		if strings.HasPrefix(codec, "pcm_") {
			pcm = a.SampleRate * a.Channels * bitDepth
		}
		m.streams = append(m.streams, func(bitrate int) { m.info.Audio[i].Bitrate = max(bitrate, pcm) })
	case 17:
		m.info.Subtitles = append(m.info.Subtitles, SubtitleStream{Codec: codec, Language: language, Name: name})
		return
	default:
		return
	}
	m.trackIDs = append(m.trackIDs, uid)
}

func mkvCodec(id string, bits int) string {
	switch id {
	case "A_PCM/INT/LIT":
		return waveCodec(1, bits)
	case "A_PCM/INT/BIG":
		return pcmCodec(false, true, bits)
	case "A_PCM/FLOAT/IEEE":
		return pcmCodec(true, false, bits)
	}
	if c, ok := mkvCodecs[id]; ok {
		return c
	}
	for _, prefix := range []string{"A_AAC", "A_AC3", "A_DTS"} { // these have variants
		if strings.HasPrefix(id, prefix) {
			return mkvCodecs[prefix]
		}
	}
	return id
}

// tag reads one Tag element. Tags about a single track only supply its
// bitrate; those about chapters and attachments are skipped.
func (m *mkvParser) tag(e element) {
	var track, other uint64
	values := Tags{}
	m.elements(e.body, e.end, func(e element) bool {
		switch e.id {
		case 0x63C0:
			m.elements(e.body, e.end, func(e element) bool {
				switch e.id {
				case 0x63C5:
					track = m.elementUint(e)
				case 0x63C4, 0x63C6, 0x63C9:
					other = m.elementUint(e)
				}
				return true
			})
		case 0x67C8:
			var name, value string
			m.elements(e.body, e.end, func(e element) bool {
				switch e.id {
				case 0x45A3:
					name = m.elementText(e)
				case 0x4487:
					value = m.elementText(e)
				}
				return true
			})
			values.add(name, value)
		}
		return true
	})
	switch {
	case other != 0:
	case track != 0:
		bps := values.Get("bps")
		if bps == "" {
			bps = values.Get("bps-eng")
		}
		n := 0
		for _, c := range bps {
			if c < '0' || c > '9' || n > 1e12 {
				return
			}
			n = n*10 + int(c-'0')
		}
		m.bitrates[track] = n
	default:
		tags := m.tags("matroska")
		for k, vs := range values {
			for _, v := range vs {
				tags.add(k, v)
			}
		}
	}
}

func (m *mkvParser) attachment(e element) {
	var name, mime, desc string
	var data element
	m.elements(e.body, e.end, func(e element) bool {
		switch e.id {
		case 0x466E:
			name = m.elementText(e)
		case 0x4660:
			mime = m.elementText(e)
		case 0x467E:
			desc = m.elementText(e)
		case 0x465C:
			data = e
		}
		return true
	})
	if !strings.HasPrefix(mime, "image/") {
		return // usually a font
	}
	if data.end-data.body > maxPicture {
		m.warn("skipped a picture of %d bytes", data.end-data.body)
		return
	}
	kind := pictureTypes[0]
	switch base := strings.ToLower(strings.TrimSuffix(name, path.Ext(name))); base {
	case "cover", "cover_land", "small_cover", "small_cover_land": // names the specification sets
		kind = pictureTypes[3]
	}
	m.addPicture(Picture{MIMEType: mime, Type: kind, Description: desc, Data: m.src.read(data.body, data.end-data.body)})
}

// durationFromClusters handles live recordings, whose header was written
// before the length was known, by looking at the last cluster.
func (m *mkvParser) durationFromClusters() {
	first, _ := m.clusterTimes(m.cluster)
	const span = 1 << 20
	from := max(m.cluster.body, m.segment.end-span)
	b := m.src.read(from, m.segment.end-from)
	last := 0.0
	if len(b) == 0 || int64(len(b)) == m.segment.end-m.cluster.body {
		_, last = m.clusterTimes(m.cluster) // the first may be the only one
	}
	for tries := 0; len(b) > 0 && tries < 100; tries++ {
		i := bytes.LastIndex(b, []byte{0x1F, 0x43, 0xB6, 0x75})
		if i < 0 {
			break
		}
		if e, ok := m.elementAt(from+int64(i), m.segment.end); ok {
			e.end = min(e.end, m.segment.end)
			if _, t := m.clusterTimes(e); t > 0 {
				last = t
				break
			}
		}
		b = b[:i]
	}
	if m.info.Duration = seconds((last - first) * m.scale); m.info.Duration == 0 {
		m.warn("no duration in the header and none could be worked out")
	}
}

// clusterTimes returns when a cluster starts and when its last block ends, or
// starts if the block's length is not stated.
func (m *mkvParser) clusterTimes(c element) (first, last float64) {
	block := func(e element) float64 {
		b := m.src.readUpTo(e.body, min(10, e.end-e.body))
		if _, n := vint(b); n > 0 && len(b) >= n+2 {
			return first + float64(int16(be16At(b, n)))
		}
		return first
	}
	for off := c.body; off < c.end && m.step(); {
		e, ok := m.elementAt(off, c.end)
		if !ok || e.id > 0xFFFFFF { // the next cluster, if this one's size is unknown
			break
		}
		e.end = min(e.end, c.end)
		switch e.id {
		case 0xE7:
			first = float64(m.elementUint(e))
			last = max(last, first)
		case 0xA3:
			last = max(last, block(e))
		case 0xA0:
			var start, length float64
			m.elements(e.body, e.end, func(e element) bool {
				switch e.id {
				case 0xA1:
					start = block(e)
				case 0x9B:
					length = float64(m.elementUint(e))
				}
				return true
			})
			last = max(last, start+length)
		}
		off = e.end
	}
	return first, last
}

var mkvCodecs = map[string]string{
	"V_MPEG1": "mpeg1video", "V_MPEG2": "mpeg2video", "V_MPEG4/ISO/SP": "mpeg4", "V_MPEG4/ISO/ASP": "mpeg4",
	"V_MPEG4/ISO/AP": "mpeg4", "V_MPEG4/MS/V3": "msmpeg4v3", "V_MPEG4/ISO/AVC": "h264", "V_MPEGH/ISO/HEVC": "hevc",
	"V_MPEGI/ISO/VVC": "vvc", "V_VP8": "vp8", "V_VP9": "vp9", "V_AV1": "av1", "V_THEORA": "theora", "V_PRORES": "prores",
	"V_MJPEG": "mjpeg", "V_FFV1": "ffv1", "V_UNCOMPRESSED": "rawvideo",
	"A_AAC": "aac", "A_AC3": "ac3", "A_EAC3": "eac3", "A_DTS": "dts", "A_TRUEHD": "truehd", "A_MLP": "mlp", "A_FLAC": "flac",
	"A_ALAC": "alac", "A_OPUS": "opus", "A_VORBIS": "vorbis", "A_MPEG/L1": "mp1", "A_MPEG/L2": "mp2", "A_MPEG/L3": "mp3",
	"A_TTA1": "tta", "A_WAVPACK4": "wavpack",
	"S_TEXT/UTF8": "subrip", "S_TEXT/ASS": "ass", "S_TEXT/SSA": "ass", "S_ASS": "ass", "S_SSA": "ass", "S_TEXT/WEBVTT": "webvtt",
	"S_VOBSUB": "dvd_subtitle", "S_HDMV/PGS": "hdmv_pgs_subtitle", "S_HDMV/TEXTST": "hdmv_text_subtitle", "S_DVBSUB": "dvb_subtitle",
}
