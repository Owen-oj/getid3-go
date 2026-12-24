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

type apeTag struct {
	footer []byte // nil if there is no tag
	header bool
	items  []apeEntry
}

type apeEntry struct {
	flags int64
	key   string
	value []byte
}

// parseAPE reads an APEv1 or APEv2 tag at the end of the data.
func (p *parser) parseAPE() {
	t, _ := p.readAPE()
	if t.footer != nil {
		p.tags("ape")
	}
	for _, it := range t.items {
		p.apeItem(it)
	}
}

// readAPE finds the items of a tag and moves p.end in front of it. ok is false
// if some could not be read.
func (p *parser) readAPE() (t apeTag, ok bool) {
	f := p.src.read(p.end-32, 32)
	if f == nil || string(f[:8]) != "APETAGEX" {
		return t, true
	}
	size, count, flags := le32At(f, 12), le32At(f, 16), le32At(f, 20) // size covers items and footer
	start := p.end - size
	if size < 32 || start < p.start {
		p.warn("invalid APE tag size %d", size)
		return t, false
	}
	t.footer = f
	items := p.src.read(start, size-32)
	p.end = start
	if flags&(1<<31) != 0 && start-32 >= p.start {
		p.end -= 32
		t.header = true
	}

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
		t.items = append(t.items, apeEntry{itemFlags, latin1(k), value})
	}
	if c.bad {
		p.warn("APE tag is damaged")
	}
	return t, !c.bad && (items != nil || size == 32)
}

func (p *parser) apeItem(it apeEntry) {
	if kind, isArt := strings.CutPrefix(strings.ToLower(it.key), "cover art"); isArt {
		_, img, _ := bytes.Cut(it.value, []byte{0}) // file name, then data
		p.addPicture(Picture{Type: apePictureType(kind), Data: img})
		return
	}
	if it.flags>>1&3 != 0 { // binary data or an external link
		return
	}
	for _, v := range bytes.Split(it.value, []byte{0}) {
		p.tags("ape").add(it.key, guessText(v))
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
