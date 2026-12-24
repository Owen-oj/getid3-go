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
	tags := p.tags("vorbiscomment")
	c := cursor{b: b, order: binary.LittleEndian}
	vendor = utf8Text(c.take(c.u32()))
	for n := c.u32(); n > 0 && !c.bad; n-- {
		key, value, ok := strings.Cut(string(c.take(c.u32())), "=")
		if !ok {
			if !c.bad {
				p.warn("ignored a Vorbis comment without a name")
			}
			continue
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
			tags.add(key, utf8Text([]byte(value)))
		}
	}
	if c.bad {
		p.warn("Vorbis comment block is damaged")
	}
	return vendor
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
