// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (getid3.php) by James Heinrich.

package getid3

import (
	"path/filepath"
	"strings"
)

// detect picks a parser from the first bytes after any ID3v2 tag. When nothing
// matches and assumeMP3 is set, MP3 is tried, because many encoders leave
// garbage in front of the audio.
func (p *parser) detect(assumeMP3 bool) func(*parser) {
	switch {
	case isMP3Frame(p.src.read(p.start, min(maxMP3Check, p.end-p.start))):
		return (*parser).parseMP3
	case assumeMP3 && p.findMP3(p.start, 1<<20) >= 0:
		return (*parser).parseMP3
	}
	return nil
}

func isMP3Name(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp3", ".mp2", ".mp1", ".mpa":
		return true
	}
	return false
}
