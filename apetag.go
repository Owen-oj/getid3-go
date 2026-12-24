// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.tag.apetag.php) by James Heinrich.

package getid3

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// parseAPE reads an APEv1 or APEv2 tag at the end of the data.
func (p *parser) parseAPE() {
	f := p.src.read(p.end-32, 32)
	if f == nil || string(f[:8]) != "APETAGEX" {
		return
	}
	size, count, flags := le32At(f, 12), le32At(f, 16), le32At(f, 20) // size covers items and footer
	start := p.end - size
	if size < 32 || start < p.start {
		p.warn("invalid APE tag size %d", size)
		return
	}
	items := p.src.read(start, size-32)
	p.end = start
	if flags&(1<<31) != 0 && start-32 >= p.start {
		p.end -= 32 // header
	}

	tags := p.tags("ape")
	c := cursor{b: items, order: binary.LittleEndian}
	for ; count > 0 && len(c.b) > 0; count-- {
		n, itemFlags := c.u32(), c.u32()
		k, _, ok := bytes.Cut(c.b, []byte{0})
		if !ok {
			c.bad = true
			break
		}
		c.take(int64(len(k)) + 1)
		value := c.take(n)
		if c.bad {
			break
		}
		key := latin1(k)
		if kind, isArt := strings.CutPrefix(strings.ToLower(key), "cover art"); isArt {
			_, img, _ := bytes.Cut(value, []byte{0}) // file name, then data
			p.addPicture(Picture{Type: apePictureType(kind), Data: img})
			continue
		}
		if itemFlags>>1&3 != 0 { // binary data or an external link
			continue
		}
		for _, v := range bytes.Split(value, []byte{0}) {
			tags.add(key, guessText(v))
		}
	}
	if c.bad {
		p.warn("APE tag is damaged")
	}
}

func apePictureType(s string) string {
	switch strings.Trim(s, " ()") {
	case "front":
		return pictureTypes[3]
	case "back":
		return pictureTypes[4]
	}
	return pictureTypes[0]
}
