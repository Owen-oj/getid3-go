// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.audio.ogg.php and module.audio.flac.php) by James Heinrich.

package getid3

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
)

// parseVorbisComment reads the comment block shared by FLAC, Vorbis and Opus
// and returns the vendor string, which names the encoder.
func (p *parser) parseVorbisComment(b []byte) (vendor string) {
	p.tags("vorbiscomment")
	v, _ := p.splitVorbisComment(b, p.vorbisComment)
	return utf8Text(v)
}

// splitVorbisComment calls f for each comment. It returns false if it had to
// give up before the end.
func (p *parser) splitVorbisComment(b []byte, f func(comment []byte)) (vendor []byte, ok bool) {
	c := cursor{b: b, order: binary.LittleEndian}
	vendor = c.take(c.u32())
	for n := c.u32(); n > 0 && !c.bad; n-- {
		if comment := c.take(c.u32()); !c.bad {
			f(comment)
		}
	}
	if c.bad {
		p.warn("Vorbis comment block is damaged")
	}
	return vendor, !c.bad
}

func (p *parser) vorbisComment(comment []byte) {
	key, value, ok := strings.Cut(string(comment), "=")
	if !ok {
		p.warn("ignored a Vorbis comment without a name")
		return
	}
	switch strings.ToUpper(key) {
	case "METADATA_BLOCK_PICTURE":
		if img, err := base64.StdEncoding.DecodeString(value); err == nil {
			p.parseFLACPicture(img)
		} else {
			p.warn("invalid picture in Vorbis comment: %v", err)
		}
	case "COVERART": // the older convention: bare image data
		if img, err := base64.StdEncoding.DecodeString(value); err == nil {
			p.addPicture(Picture{Type: pictureTypes[0], Data: img})
		}
	default:
		p.tags("vorbiscomment").add(key, utf8Text([]byte(value)))
	}
}

func (p *parser) parseFLACPicture(b []byte) {
	c := cursor{b: b, order: binary.BigEndian}
	kind := c.u32()
	mime, desc := c.take(c.u32()), c.take(c.u32())
	c.take(16) // dimensions, which are often wrong
	data := c.take(c.u32())
	if c.bad {
		p.warn("FLAC picture block is damaged")
		return
	}
	if string(mime) == "-->" { // a link, not a picture
		return
	}
	p.addPicture(Picture{MIMEType: utf8Text(mime), Type: pictureType(kind), Description: utf8Text(desc), Data: data})
}
