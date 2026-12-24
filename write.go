// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package getid3

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// write copies the file in r to w with the changes applied. Whatever is not
// affected by them is copied as it is stored, understood or not.
func (e *Editor) write(w io.Writer, r io.ReaderAt, size int64, before *Info, c changeSet) error {
	p := &parser{src: &source{r: r, size: size}, info: &Info{}, end: size}
	damaged := func() error {
		if p.src.err != nil {
			return p.src.err
		}
		return fmt.Errorf("getid3: not saved, the existing tags are damaged: %s", strings.Join(p.info.Warnings, "; "))
	}

	tag, ok := p.readID3v2(0, size)
	if !ok {
		return damaged()
	}
	p.start = tag.size
	p.parseID3v1()
	v1 := p.src.read(p.end, size-p.end)
	ape, ok := p.readAPE()
	if !ok {
		return damaged()
	}

	head, ok, err := e.editID3v2(p, tag, before, c)
	if err != nil {
		return err
	}
	start := p.start
	if ok && before.Format == "flac" {
		var meta []byte
		if meta, start, ok, err = e.editFLAC(p, c); err != nil {
			return err
		}
		head = append(head, meta...)
	}
	if !ok || p.src.err != nil {
		return damaged()
	}

	if _, err := w.Write(head); err != nil {
		return err
	}
	if n, err := io.Copy(w, io.NewSectionReader(r, start, p.end-start)); err != nil {
		return err
	} else if n != p.end-start {
		return io.ErrUnexpectedEOF
	}
	_, err = w.Write(append(e.editAPE(ape, c), editID3v1(v1, c)...))
	return err
}

// replaces reports whether a stored item makes way for the changes. read
// parses the item, so this always agrees with what Analyze reports.
func (e *Editor) replaces(c changeSet, read func(*parser)) bool {
	p := &parser{info: &Info{}}
	read(p)
	for src, set := range p.info.TagsBySource {
		found := Tags{}
		for k, values := range set {
			for _, v := range values {
				mergeTag(found, src, k, v)
			}
		}
		for k := range found {
			if _, ok := c[k]; ok {
				return true
			}
		}
	}
	return slices.ContainsFunc(p.info.Pictures, e.removesPicture)
}

// sorted lists the keys that get a value, in a stable order.
func (c changeSet) sorted() []string {
	var keys []string
	for k, ch := range c {
		if len(ch.values) > 0 {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// slashed returns c with numbers and their totals combined as "4/12".
func (c changeSet) slashed() changeSet {
	c = maps.Clone(c)
	for number, total := range totalKeys {
		if of := c[total].values; len(of) > 0 {
			n := strings.Join(c[number].values, "")
			c[number] = change{number, []string{n + "/" + of[0]}}
		}
		delete(c, total)
	}
	return c
}

// editID3v2 returns the new tag. An MP3 file gets one if it had none.
func (e *Editor) editID3v2(p *parser, tag id3v2Tag, before *Info, c changeSet) (out []byte, ok bool, err error) {
	isMP3 := before.Format == "mp3"
	if tag.size == 0 {
		if !isMP3 || len(c.sorted()) == 0 && e.art == nil {
			return nil, true, nil
		}
		// Players that find an ID3v2 tag may ignore the others, so it has to
		// say what they say.
		tag.version = 4
		c = maps.Clone(c)
		for k, v := range before.Tags {
			if _, changed := c[k]; !changed && k != "year" {
				c[k] = change{k, v}
			}
		}
	}

	var frames []id3v2Frame
	c2 := c.slashed()
	for _, k := range c2.sorted() {
		frames = append(frames, newID3v2Frames(tag.version, k, c2[k])...)
	}
	ok = p.splitID3v2(tag, func(f id3v2Frame) {
		if !e.replaces(c, func(p *parser) { p.id3v2Stored(tag, f) }) {
			if tag.unsync {
				f.flags[1] |= 2 // was stated for the whole tag
			}
			frames = append(frames, f)
		}
	})
	if !ok {
		return nil, false, nil
	}
	if e.art != nil && isMP3 {
		mime := imageMIME(e.art)
		f := id3v2Frame{id: "APIC", data: []byte("\x00" + mime + "\x00\x03\x00")}
		if tag.version == 2 {
			kind := strings.ToUpper(strings.Replace(strings.TrimPrefix(mime, "image/"), "jpeg", "jpg", 1))
			f = id3v2Frame{id: "PIC", data: []byte("\x00" + kind[:3] + "\x03\x00")}
		}
		f.data = append(f.data, e.art...)
		frames = append(frames, f)
	}
	if len(frames) == 0 {
		return nil, true, nil
	}

	out = []byte{'I', 'D', '3', byte(tag.version), 0, 0, 0, 0, 0, 0}
	for _, f := range frames {
		n := len(f.data)
		out = append(out, f.id...)
		switch tag.version {
		case 2:
			if n >= 1<<24 {
				return nil, true, errors.New("getid3: too large for an ID3v2.2 tag")
			}
			out = append(out, byte(n>>16), byte(n>>8), byte(n))
		case 3:
			out = binary.BigEndian.AppendUint32(out, uint32(n))
			out = append(out, f.flags[:]...)
		case 4:
			out = append(out, synchsafeBytes(n)...)
			out = append(out, f.flags[:]...)
		}
		out = append(out, f.data...)
	}
	out = append(out, make([]byte, 1024)...) // room for other programs to edit in place
	if len(out) > maxRead {
		return nil, true, errors.New("getid3: too large for an ID3v2 tag")
	}
	copy(out[6:], synchsafeBytes(len(out)-10))
	return out, true, nil
}

func synchsafeBytes(n int) []byte {
	return []byte{byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}
}

func newID3v2Frames(version int, key string, c change) []id3v2Frame {
	pick := func(v22, later string) string {
		if version == 2 {
			return v22
		}
		return later
	}
	text := func(id string, values ...string) id3v2Frame {
		return id3v2Frame{id: id, data: id3v2Encode(version, "", values)}
	}
	switch key {
	case "comment", "lyrics":
		id := pick("COM", "COMM")
		if key == "lyrics" {
			id = pick("ULT", "USLT")
		}
		var out []id3v2Frame
		for _, v := range c.values {
			out = append(out, id3v2Frame{id: id, data: id3v2Encode(version, "eng", []string{"", v})})
		}
		return out
	case "date":
		if version == 4 {
			return []id3v2Frame{text("TDRC", c.values...)}
		}
		if d, err := time.Parse(time.DateOnly, c.values[0]); err == nil && len(c.values) == 1 {
			return []id3v2Frame{text(pick("TYE", "TYER"), d.Format("2006")), text(pick("TDA", "TDAT"), d.Format("0201"))}
		}
		return []id3v2Frame{text(pick("TYE", "TYER"), c.values...)}
	case "genre":
		values := slices.Clone(c.values)
		for i, v := range values {
			if strings.HasPrefix(v, "(") {
				values[i] = "(" + v // or it could be taken for a reference such as "(17)"
			}
		}
		return []id3v2Frame{text(pick("TCO", "TCON"), values...)}
	}
	best := ""
	for id, name := range frameNames {
		if id[0] == 'T' && len(id) == len(pick("TT2", "TIT2")) && commonKey(name) == key && (best == "" || id < best) {
			best = id
		}
	}
	if best != "" {
		return []id3v2Frame{text(best, c.values...)}
	}
	return []id3v2Frame{text(pick("TXX", "TXXX"), append([]string{c.name}, c.values...)...)}
}

// id3v2Encode returns the encoding byte, the language and the terminated
// strings of a frame. ASCII is stored as such, for the sake of old players.
func id3v2Encode(version int, language string, values []string) []byte {
	enc := byte(0)
	if strings.ContainsFunc(strings.Join(values, ""), func(r rune) bool { return r >= utf8.RuneSelf }) {
		enc = 1 // UTF-16
		if version == 4 {
			enc = 3 // UTF-8
		}
	}
	out := append([]byte{enc}, language...)
	for i, v := range values {
		if enc != 1 {
			if i > 0 {
				out = append(out, 0)
			}
			out = append(out, v...)
			continue
		}
		if i > 0 {
			out = append(out, 0, 0)
		}
		out = append(out, 0xFF, 0xFE)
		for _, u := range utf16.Encode([]rune(v)) {
			out = binary.LittleEndian.AppendUint16(out, u)
		}
	}
	return out
}

// editID3v1 updates an ID3v1 tag, if there is one, as far as it has room.
func editID3v1(b []byte, c changeSet) []byte {
	if len(b) != 128 {
		return nil
	}
	b = bytes.Clone(b)
	set := func(key string, field []byte) {
		ch, ok := c[key]
		if !ok {
			return
		}
		clear(field)
		if len(ch.values) == 0 {
			return
		}
		var text []byte
		for _, r := range ch.values[0] {
			if r > 0xFF {
				r = '?'
			}
			text = append(text, byte(r))
		}
		text = text[:min(len(text), len(field))]
		if guessText(text) != clean(latin1(text)) {
			return // would be mistaken for UTF-8
		}
		copy(field, text)
	}
	set("title", b[3:33])
	set("artist", b[33:63])
	set("album", b[63:93])
	set("date", b[93:97])
	if _, ok := c["comment"]; ok {
		if b[125] != 0 { // no track number, but a long comment
			b[125], b[126] = 0, 0
		}
		set("comment", b[97:125])
	}
	if ch, ok := c["track_number"]; ok && b[125] == 0 {
		b[126] = 0
		if len(ch.values) > 0 {
			if n, err := strconv.ParseUint(clean(ch.values[0]), 10, 8); err == nil {
				b[126] = byte(n)
			}
		}
	}
	if ch, ok := c["genre"]; ok {
		b[127] = 255
		if len(ch.values) > 0 {
			if i := slices.Index(genres[:], ch.values[0]); i >= 0 {
				b[127] = byte(i)
			}
		}
	}
	return b
}

// apeNames and vorbisNames give the usual spelling of the common keys.
var apeNames = map[string]string{
	"title": "Title", "artist": "Artist", "album": "Album", "album_artist": "Album Artist", "composer": "Composer",
	"genre": "Genre", "date": "Year", "track_number": "Track", "disc_number": "Disc", "comment": "Comment",
	"lyrics": "Lyrics", "copyright": "Copyright",
}

var vorbisNames = map[string]string{
	"album_artist": "ALBUMARTIST", "track_number": "TRACKNUMBER", "totaltracks": "TRACKTOTAL",
	"disc_number": "DISCNUMBER", "totaldiscs": "DISCTOTAL",
}

// editAPE updates an APE tag, if there is one.
func (e *Editor) editAPE(t apeTag, c changeSet) []byte {
	if t.footer == nil {
		return nil
	}
	var items []byte
	count := 0
	add := func(it apeEntry) {
		items = binary.LittleEndian.AppendUint32(items, uint32(len(it.value)))
		items = binary.LittleEndian.AppendUint32(items, uint32(it.flags))
		items = append(append(append(items, it.key...), 0), it.value...)
		count++
	}
	names := maps.Clone(apeNames)
	for _, it := range t.items {
		if !e.replaces(c, func(p *parser) { p.apeItem(it) }) {
			add(it)
		} else if k := commonKey(it.key); k != "" {
			names[k] = it.key
		}
	}
	c = c.slashed()
	for _, k := range c.sorted() {
		name := names[k]
		if name == "" {
			name = c[k].name
		}
		add(apeEntry{key: name, value: []byte(strings.Join(c[k].values, "\x00"))})
	}
	if count == 0 {
		return nil
	}

	const isHeader, hasHeader = 1 << 29, 1 << 31
	end := bytes.Clone(t.footer)
	flags := uint32(le32At(end, 20)) &^ (isHeader | hasHeader)
	if t.header {
		flags |= hasHeader
	}
	binary.LittleEndian.PutUint32(end[12:], uint32(len(items)+32))
	binary.LittleEndian.PutUint32(end[16:], uint32(count))
	binary.LittleEndian.PutUint32(end[20:], flags)
	var out []byte
	if t.header {
		out = bytes.Clone(end)
		binary.LittleEndian.PutUint32(out[20:], flags|isHeader)
	}
	return append(append(out, items...), end...)
}

type flacBlock struct {
	kind byte
	data []byte
}

// editFLAC returns the new "fLaC" marker and metadata blocks, and the offset
// at which the audio starts.
func (e *Editor) editFLAC(p *parser, c changeSet) (out []byte, audio int64, ok bool, err error) {
	var blocks []flacBlock
	comments := -1 // index of the block that gets the new comments
	names := maps.Clone(vorbisNames)
	off := p.start + 4
	for last := false; !last; {
		h := p.src.read(off, 4)
		if h == nil || h[0]&127 == 127 {
			p.warn("invalid FLAC metadata block at offset %d", off)
			return nil, 0, false, nil
		}
		last = h[0]&128 != 0
		b := flacBlock{kind: h[0] & 127}
		size := int64(uintBE(h[1:4]))
		b.data = p.src.read(off+4, size)
		if off += 4 + size; off > p.end || size > 0 && b.data == nil {
			p.warn("FLAC metadata ends early")
			return nil, 0, false, nil
		}
		switch b.kind {
		case 4:
			if b.data, ok = e.keptComments(p, b.data, names, c); !ok {
				return nil, 0, false, nil
			}
			if comments < 0 {
				comments = len(blocks)
			}
		case 6:
			if e.replaces(c, func(p *parser) { p.parseFLACPicture(b.data) }) {
				continue
			}
		}
		blocks = append(blocks, b)
	}

	if len(c.sorted()) > 0 {
		if comments < 0 {
			comments = min(1, len(blocks)) // STREAMINFO has to come first
			blocks = slices.Insert(blocks, comments, flacBlock{4, make([]byte, 8)})
		}
		blocks[comments].data = addComments(blocks[comments].data, names, c)
	}
	if e.art != nil {
		var b []byte
		u32 := func(n int) { b = binary.BigEndian.AppendUint32(b, uint32(n)) }
		mime := imageMIME(e.art)
		u32(3) // front cover
		u32(len(mime))
		b = append(b, mime...)
		b = append(b, make([]byte, 4+16)...) // no description; dimensions not stated
		u32(len(e.art))
		b = append(b, e.art...)
		at := len(blocks)
		for at > 1 && blocks[at-1].kind == 1 { // padding belongs at the end
			at--
		}
		blocks = slices.Insert(blocks, at, flacBlock{6, b})
	}

	out = []byte("fLaC")
	for i, b := range blocks {
		n := len(b.data)
		if n >= 1<<24 {
			return nil, 0, true, errors.New("getid3: tags or artwork too large for a FLAC file, which allows 16 MiB each")
		}
		kind := b.kind
		if i == len(blocks)-1 {
			kind |= 128
		}
		out = append(append(out, kind, byte(n>>16), byte(n>>8), byte(n)), b.data...)
	}
	return out, off, true, nil
}

// keptComments returns a comment block without the comments that are to be
// replaced, whose names it records.
func (e *Editor) keptComments(p *parser, b []byte, names map[string]string, c changeSet) (out []byte, ok bool) {
	var kept []byte
	count := 0
	vendor, ok := p.splitVorbisComment(b, func(comment []byte) {
		if e.replaces(c, func(p *parser) { p.vorbisComment(comment) }) {
			name, _, _ := strings.Cut(string(comment), "=")
			names[commonKey(name)] = name
			return
		}
		kept = binary.LittleEndian.AppendUint32(kept, uint32(len(comment)))
		kept = append(kept, comment...)
		count++
	})
	out = binary.LittleEndian.AppendUint32(nil, uint32(len(vendor)))
	out = append(out, vendor...)
	out = binary.LittleEndian.AppendUint32(out, uint32(count))
	return append(out, kept...), ok
}

// addComments adds the new comments to a block made by keptComments.
func addComments(b []byte, names map[string]string, c changeSet) []byte {
	at := 4 + le32At(b, 0) // of the number of comments
	count := le32At(b, int(at))
	for _, k := range c.sorted() {
		name := names[k]
		if name == "" {
			name = strings.ToUpper(c[k].name)
		}
		for _, v := range c[k].values {
			b = binary.LittleEndian.AppendUint32(b, uint32(len(name)+1+len(v)))
			b = append(append(append(b, name...), '='), v...)
			count++
		}
	}
	binary.LittleEndian.PutUint32(b[at:], uint32(count))
	return b
}
