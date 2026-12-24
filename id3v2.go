// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.tag.id3v2.php) by James Heinrich.

package getid3

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"regexp"
	"strings"
)

type id3v2Tag struct {
	version int
	size    int64  // bytes it takes up in the file, or 0 if there is no tag
	unsync  bool   // ID3v2.4 only: every frame is unsynchronised
	frames  []byte // nil if they could not be read
}

type id3v2Frame struct {
	id    string
	flags [2]byte
	data  []byte
}

// parseID3v2 reads an ID3v2 tag at off, which must end by limit, and returns
// the number of bytes it takes up, or 0 if there is no tag.
func (p *parser) parseID3v2(off, limit int64) int64 {
	t, _ := p.readID3v2(off, limit)
	if t.frames != nil {
		p.id3v2Frames(t)
	}
	return t.size
}

// readID3v2 finds the frames of a tag. ok is false if some could not be read.
func (p *parser) readID3v2(off, limit int64) (t id3v2Tag, ok bool) {
	h := p.src.read(off, 10)
	if h == nil || string(h[:3]) != "ID3" || h[3] < 2 || h[3] > 4 || h[6]|h[7]|h[8]|h[9] > 127 {
		return t, true
	}
	ok = true
	version, flags := int(h[3]), h[5]
	size := synchsafeInt(h[6:10])
	total := size + 10
	if version == 4 && flags&0x10 != 0 {
		total += 10 // footer
	}
	if total > limit-off {
		p.warn("ID3v2 tag of %d bytes runs past the end of the data", total)
		total = limit - off
		size = min(size, total-10)
		ok = false
	}
	t = id3v2Tag{version: version, size: total}
	if size <= 0 {
		return t, ok
	}
	if version == 2 && flags&0x40 != 0 {
		p.warn("compressed ID3v2.2 tag skipped")
		return t, false
	}
	b := p.src.read(off+10, size)
	if b == nil {
		p.warn("ID3v2 tag of %d bytes could not be read", size)
		return t, false
	}
	unsync := flags&0x80 != 0
	if unsync && version < 4 {
		b = deunsync(b)
	}
	if version > 2 && flags&0x40 != 0 && len(b) >= 4 { // extended header
		n := be32At(b, 0) + 4
		if version == 4 {
			n = synchsafeInt(b[:4])
		}
		if n > int64(len(b)) {
			p.warn("invalid ID3v2 extended header")
			return t, false
		}
		b = b[n:]
	}
	t.unsync, t.frames = unsync && version == 4, b
	return t, ok
}

func (p *parser) id3v2Frames(t id3v2Tag) {
	p.tags("id3v2")
	p.splitID3v2(t, func(f id3v2Frame) { p.id3v2Stored(t, f) })
}

func (p *parser) id3v2Stored(t id3v2Tag, f id3v2Frame) {
	data := f.data
	if t.version > 2 {
		data = p.id3v2Unpack(f.id, data, t.version, f.flags[1], t.unsync)
	}
	if len(data) > 0 {
		// iTunes also wrote "COM " and the like into v2.3 tags.
		p.id3v2Frame(p.tags("id3v2"), strings.TrimRight(f.id, " \x00"), data)
	}
}

// splitID3v2 calls f for each frame as it is stored. It returns false if it
// had to give up before the end.
func (p *parser) splitID3v2(t id3v2Tag, f func(id3v2Frame)) bool {
	b, version := t.frames, t.version
	idLen, headerLen := 4, 10
	if version == 2 {
		idLen, headerLen = 3, 6
	}
	for len(b) > headerLen && b[0] != 0 {
		id := string(b[:idLen])
		var size int64
		var flags [2]byte
		if version > 2 {
			flags = [2]byte{b[8], b[9]}
		}
		switch version {
		case 2:
			size = int64(uintBE(b[3:6]))
		case 3:
			size = be32At(b, 4)
		case 4:
			size = synchsafeInt(b[4:8])
			// Some versions of iTunes and Helium wrote plain sizes in v2.4.
			if plain := be32At(b, 4); plain != size && !frameAt(b, 10+size) && frameAt(b, 10+plain) {
				size = plain
			}
		}
		if !validFrameID(id) || size > int64(len(b)-headerLen) {
			p.warn("invalid ID3v2 frame %q of %d bytes; ignored the rest of the tag", id, size)
			return false
		}
		f(id3v2Frame{id, flags, b[headerLen : int64(headerLen)+size]})
		b = b[int64(headerLen)+size:]
	}
	return true
}

// id3v2Unpack undoes the per-frame grouping, compression and unsynchronisation
// of ID3v2.3 and ID3v2.4. It returns nil if the frame cannot be read.
func (p *parser) id3v2Unpack(id string, data []byte, version int, flags byte, unsync bool) []byte {
	var compressed, encrypted, grouped, hasLength bool
	if version == 3 {
		compressed, encrypted, grouped, unsync = flags&0x80 != 0, flags&0x40 != 0, flags&0x20 != 0, false
		hasLength = compressed
	} else {
		compressed, encrypted, grouped = flags&0x08 != 0, flags&0x04 != 0, flags&0x40 != 0
		hasLength, unsync = flags&0x01 != 0, unsync || flags&0x02 != 0
	}
	if encrypted {
		p.warn("encrypted ID3v2 frame %s skipped", id)
		return nil
	}
	skip := 0
	if grouped {
		skip++
	}
	if hasLength {
		skip += 4
	}
	if skip > len(data) {
		return nil
	}
	data = data[skip:]
	if unsync {
		data = deunsync(data)
	}
	if !compressed {
		return data
	}
	z, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		p.warn("cannot decompress ID3v2 frame %s: %v", id, err)
		return nil
	}
	// The budget covers the whole file, so many small bombs do not add up.
	out, err := io.ReadAll(io.LimitReader(z, maxPicture-p.inflated+1))
	p.inflated += int64(len(out))
	if err != nil || p.inflated > maxPicture {
		p.inflated = min(p.inflated, maxPicture)
		p.warn("cannot decompress ID3v2 frame %s", id)
		return nil
	}
	return out
}

func (p *parser) id3v2Frame(tags Tags, id string, data []byte) {
	enc, body := data[0], data[1:]
	switch id {
	case "TXXX", "TXX":
		if v := id3v2Strings(enc, body); len(v) > 1 {
			for _, s := range v[1:] {
				tags.add(v[0], s)
			}
		}
	case "COMM", "COM", "USLT", "ULT":
		if len(body) < 3 {
			return
		}
		desc, text := id3v2Cut(enc, body[3:])
		key, d := frameNames[id], id3v2Text(enc, desc)
		if strings.HasPrefix(d, "iTun") { // technical data such as iTunNORM
			key = d
		}
		tags.add(key, id3v2Text(enc, text))
	case "APIC", "PIC":
		p.id3v2Picture(id, enc, body)
	case "TCON", "TCO":
		for _, s := range id3v2Strings(enc, body) {
			for _, g := range splitGenres(s) {
				tags.add("genre", g)
			}
		}
	default:
		key := frameNames[id]
		switch {
		case key == "":
		case id[0] == 'T':
			for _, s := range id3v2Strings(enc, body) {
				tags.add(key, s)
			}
		case id[0] == 'W':
			tags.add(key, guessText(data))
		}
	}
}

func (p *parser) id3v2Picture(id string, enc byte, body []byte) {
	var mime string
	if id == "PIC" {
		if len(body) < 4 {
			return
		}
		mime, body = strings.ToLower(string(body[:3])), body[3:]
	} else {
		m, rest, ok := bytes.Cut(body, []byte{0})
		if !ok {
			return
		}
		mime, body = strings.ToLower(latin1(m)), rest
	}
	if len(body) == 0 || mime == "-->" { // a link, not a picture
		return
	}
	if mime != "" && !strings.Contains(mime, "/") {
		mime = "image/" + strings.Replace(mime, "jpg", "jpeg", 1)
	}
	desc, img := id3v2Cut(enc, body[1:])
	p.addPicture(Picture{MIMEType: mime, Type: pictureType(int64(body[0])), Description: id3v2Text(enc, desc), Data: img})
}

func synchsafeInt(b []byte) int64 {
	return int64(b[0]&127)<<21 | int64(b[1]&127)<<14 | int64(b[2]&127)<<7 | int64(b[3]&127)
}

func deunsync(b []byte) []byte { return bytes.ReplaceAll(b, []byte{0xFF, 0}, []byte{0xFF}) }

func validFrameID(id string) bool {
	for i := 0; i < len(id); i++ {
		c := id[i]
		last := i == len(id)-1 && i > 0
		if !(c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9' || last && (c == ' ' || c == 0)) {
			return false
		}
	}
	return true
}

// frameAt reports whether a frame, padding or the end of the tag is at i.
func frameAt(b []byte, i int64) bool {
	if i >= int64(len(b)) {
		return i == int64(len(b))
	}
	return b[i] == 0 || i+4 <= int64(len(b)) && validFrameID(string(b[i:i+4]))
}

// id3v2Cut splits b at the first terminator of the given encoding.
func id3v2Cut(enc byte, b []byte) (before, after []byte) {
	if enc != 1 && enc != 2 {
		before, after, _ = bytes.Cut(b, []byte{0})
		return before, after
	}
	for i := 0; i+1 < len(b); i += 2 {
		if b[i] == 0 && b[i+1] == 0 {
			return b[:i], b[i+2:]
		}
	}
	return b, nil
}

func id3v2Text(enc byte, b []byte) string {
	switch enc {
	case 1:
		return utf16Text(b, binary.LittleEndian)
	case 2:
		return utf16Text(b, binary.BigEndian)
	case 3:
		return utf8Text(b)
	}
	return clean(latin1(b))
}

// id3v2Strings decodes a list of terminated strings.
func id3v2Strings(enc byte, b []byte) []string {
	var out []string
	for len(b) > 0 {
		var s []byte
		s, b = id3v2Cut(enc, b)
		out = append(out, id3v2Text(enc, s))
	}
	return out
}

var genreRef = regexp.MustCompile(`^\((\d{1,3}|RX|CR)\)`)

// splitGenres handles ID3v2.3 references such as "(51)(39)" and "(4)Eurodisco".
func splitGenres(s string) []string {
	var out []string
	for {
		m := genreRef.FindStringSubmatch(s)
		if m == nil {
			break
		}
		out = append(out, genreName(m[1]))
		s = s[len(m[0]):]
	}
	return append(out, genreName(strings.Replace(s, "((", "(", 1)))
}

var pictureTypes = [...]string{
	"Other", "32x32 pixels 'file icon' (PNG only)", "Other file icon", "Cover (front)", "Cover (back)",
	"Leaflet page", "Media (e.g. label side of CD)", "Lead artist/lead performer/soloist", "Artist/performer",
	"Conductor", "Band/Orchestra", "Composer", "Lyricist/text writer", "Recording Location", "During recording",
	"During performance", "Movie/video screen capture", "A bright coloured fish", "Illustration",
	"Band/artist logotype", "Publisher/Studio logotype",
}

func pictureType(n int64) string {
	if n >= 0 && n < int64(len(pictureTypes)) {
		return pictureTypes[n]
	}
	return ""
}

var frameNames = map[string]string{
	"COM":  "comment",
	"COMM": "comment",
	"TAL":  "album",
	"TALB": "album",
	"TBP":  "bpm",
	"TBPM": "bpm",
	"TCM":  "composer",
	"TCMP": "part_of_a_compilation",
	"TCO":  "genre",
	"TCOM": "composer",
	"TCON": "genre",
	"TCOP": "copyright_message",
	"TCP":  "part_of_a_compilation",
	"TCR":  "copyright_message",
	"TDA":  "date",
	"TDAT": "date",
	"TDEN": "encoding_time",
	"TDLY": "playlist_delay",
	"TDOR": "original_release_time",
	"TDRC": "recording_time",
	"TDRL": "release_time",
	"TDTG": "tagging_time",
	"TDY":  "playlist_delay",
	"TEN":  "encoded_by",
	"TENC": "encoded_by",
	"TEXT": "lyricist",
	"TFEA": "featured_artist",
	"TFLT": "file_type",
	"TFT":  "file_type",
	"TIM":  "time",
	"TIME": "time",
	"TIPL": "involved_people_list",
	"TIT1": "content_group_description",
	"TIT2": "title",
	"TIT3": "subtitle",
	"TKE":  "initial_key",
	"TKEY": "initial_key",
	"TLA":  "language",
	"TLAN": "language",
	"TLE":  "length",
	"TLEN": "length",
	"TMCL": "musician_credits_list",
	"TMED": "media_type",
	"TMOO": "mood",
	"TMT":  "media_type",
	"TOA":  "original_artist",
	"TOAL": "original_album",
	"TOF":  "original_filename",
	"TOFN": "original_filename",
	"TOL":  "original_lyricist",
	"TOLY": "original_lyricist",
	"TOPE": "original_artist",
	"TOR":  "original_year",
	"TORY": "original_year",
	"TOT":  "original_album",
	"TOWN": "file_owner",
	"TP1":  "artist",
	"TP2":  "band",
	"TP3":  "conductor",
	"TP4":  "remixer",
	"TPA":  "part_of_a_set",
	"TPB":  "publisher",
	"TPE1": "artist",
	"TPE2": "band",
	"TPE3": "conductor",
	"TPE4": "remixer",
	"TPOS": "part_of_a_set",
	"TPRO": "produced_notice",
	"TPUB": "publisher",
	"TRC":  "isrc",
	"TRCK": "track_number",
	"TRD":  "recording_dates",
	"TRDA": "recording_dates",
	"TRK":  "track_number",
	"TRSN": "internet_radio_station_name",
	"TRSO": "internet_radio_station_owner",
	"TS2":  "album_artist_sort_order",
	"TSA":  "album_sort_order",
	"TSC":  "composer_sort_order",
	"TSI":  "size",
	"TSIZ": "size",
	"TSO2": "album_artist_sort_order",
	"TSOA": "album_sort_order",
	"TSOC": "composer_sort_order",
	"TSOP": "performer_sort_order",
	"TSOT": "title_sort_order",
	"TSP":  "performer_sort_order",
	"TSRC": "isrc",
	"TSS":  "encoder_settings",
	"TSSE": "encoder_settings",
	"TSST": "set_subtitle",
	"TST":  "title_sort_order",
	"TSTU": "recording_studio",
	"TT1":  "content_group_description",
	"TT2":  "title",
	"TT3":  "subtitle",
	"TXT":  "lyricist",
	"TYE":  "year",
	"TYER": "year",
	"ULT":  "unsynchronised_lyric",
	"USLT": "unsynchronised_lyric",
	"WAF":  "url_file",
	"WAR":  "url_artist",
	"WAS":  "url_source",
	"WCM":  "commercial_information",
	"WCOM": "commercial_information",
	"WCOP": "copyright",
	"WCP":  "copyright",
	"WOAF": "url_file",
	"WOAR": "url_artist",
	"WOAS": "url_source",
	"WORS": "url_station",
	"WPAY": "url_payment",
	"WPB":  "url_publisher",
	"WPUB": "url_publisher",
}
