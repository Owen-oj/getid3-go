// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (getid3.php) by James Heinrich.

package getid3

import (
	"bytes"
	"path/filepath"
	"strings"
)

// detect picks a parser from the first bytes after any ID3v2 tag. When nothing
// matches and assumeMP3 is set, MP3 is tried, because many encoders leave
// garbage in front of the audio.
func (p *parser) detect(assumeMP3 bool) func(*parser) {
	b := p.src.read(p.start, min(maxMP3Check, p.end-p.start))
	has := func(at int, magic string) bool {
		return len(b) >= at && bytes.HasPrefix(b[at:], []byte(magic))
	}
	switch {
	case has(0, "fLaC"):
		return (*parser).parseFLAC
	case has(0, "OggS"):
		return (*parser).parseOgg
	case has(8, "WAVE") && (has(0, "RIFF") || has(0, "RF64") || has(0, "BW64")):
		return (*parser).parseWAV
	case has(0, "RIFF") && has(8, "AVI "):
		return (*parser).parseAVI
	case has(0, "\x1A\x45\xDF\xA3"):
		return (*parser).parseMatroska
	case len(b) >= 8 && mp4First[string(b[4:8])]:
		return (*parser).parseMP4
	case isADTS(b):
		return (*parser).parseAAC
	case isMP3Frame(b), assumeMP3 && p.findMP3(p.start, 1<<20) >= 0:
		return (*parser).parseMP3
	}
	return nil
}

// mp4First lists the boxes an MP4 or QuickTime file may start with.
var mp4First = map[string]bool{
	"ftyp": true, "styp": true, "moov": true, "moof": true, "mdat": true,
	"free": true, "skip": true, "wide": true, "pnot": true,
}

func isMP3Name(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp3", ".mp2", ".mp1", ".mpa":
		return true
	}
	return false
}
