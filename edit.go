// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package getid3

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// ErrCannotEdit means the file can be read, but its format cannot be edited.
var ErrCannotEdit = errors.New("getid3: only MP3 and FLAC files can be edited")

// Editor changes the tags and artwork of an MP3 or FLAC file. Get one from
// [Edit], say what to change, and call [Editor.Save].
//
// Only what is set or removed changes; all else in the file is kept. In every
// Set method an empty value removes the tag. Mistakes, such as a picture that
// is not an image, are reported by Save.
type Editor struct {
	path     string
	changes  changeSet
	art      []byte // new front cover
	clearArt bool
	err      error // the first mistake
}

// changeSet holds the new values by the key used in Info.Tags. No values means
// the tag is removed.
type changeSet map[string]change

type change struct {
	name   string // the key as the caller wrote it
	values []string
}

// Edit starts a change to the file at path. Nothing happens until Save.
func Edit(path string) *Editor { return &Editor{path: path, changes: changeSet{}} }

func (e *Editor) fail(format string, args ...any) {
	if e.err == nil {
		e.err = fmt.Errorf("getid3: "+format, args...)
	}
}

// Set replaces all values of a tag. Use the names of [Tags], such as "date" or
// "totaltracks", or any other name to store a tag of your own.
func (e *Editor) Set(key string, values ...string) *Editor {
	name := clean(key)
	valid := len(name) >= 2 && len(name) <= 255
	for _, r := range name { // the rules of Vorbis comments and APE tags
		valid = valid && r >= ' ' && r <= '}' && r != '='
	}
	if !valid {
		e.fail("invalid tag name %q", key)
		return e
	}
	key = commonKey(name)
	var kept []string
	for _, v := range values {
		if v = clean(v); !utf8.ValidString(v) || strings.Contains(v, "\x00") {
			e.fail("the value for %q is not valid text", name)
			return e
		}
		if key == "genre" {
			v = genreName(v)
		}
		if v != "" {
			kept = append(kept, v)
		}
	}
	if total := totalKeys[key]; total != "" && len(kept) > 0 {
		n, of, ok := strings.Cut(kept[0], "/")
		if ok {
			e.Set(total, of)
		}
		return e.set(key, name, n)
	}
	return e.set(key, name, kept...)
}

func (e *Editor) set(key, name string, values ...string) *Editor {
	if len(values) == 1 && values[0] == "" {
		values = nil
	}
	e.changes[key] = change{name, values}
	return e
}

// Remove removes tags.
func (e *Editor) Remove(keys ...string) *Editor {
	for _, k := range keys {
		e.Set(k)
	}
	return e
}

// SetTitle sets the title.
func (e *Editor) SetTitle(title string) *Editor { return e.Set("title", title) }

// SetArtist sets one or more artists.
func (e *Editor) SetArtist(artists ...string) *Editor { return e.Set("artist", artists...) }

// SetAlbum sets the album name.
func (e *Editor) SetAlbum(album string) *Editor { return e.Set("album", album) }

// SetAlbumArtist sets the artist credited for the whole album.
func (e *Editor) SetAlbumArtist(artist string) *Editor { return e.Set("album_artist", artist) }

// SetComposer sets one or more composers.
func (e *Editor) SetComposer(composers ...string) *Editor { return e.Set("composer", composers...) }

// SetYear sets the year of release, replacing a more precise date. Use
// Set("date", "1975-10-31") for a full date.
func (e *Editor) SetYear(year string) *Editor { return e.Set("date", year) }

// SetGenres sets one or more genres.
func (e *Editor) SetGenres(genres ...string) *Editor { return e.Set("genre", genres...) }

// SetTrackNumber sets the position on the album: "4", which keeps the total
// that is there, or "4/12".
func (e *Editor) SetTrackNumber(n string) *Editor { return e.Set("track_number", n) }

// SetDiscNumber sets the position in a set of discs: "1", which keeps the
// total that is there, or "1/2".
func (e *Editor) SetDiscNumber(n string) *Editor { return e.Set("disc_number", n) }

// SetComment sets the comment. If the file has a description instead, which
// Info.Comment then returns, that is replaced.
func (e *Editor) SetComment(comment string) *Editor { return e.Set("comment", comment) }

// SetLyrics sets the lyrics.
func (e *Editor) SetLyrics(lyrics string) *Editor { return e.Set("lyrics", lyrics) }

// SetCopyright sets the copyright notice.
func (e *Editor) SetCopyright(notice string) *Editor { return e.Set("copyright", notice) }

// SetBPM sets the tempo in beats per minute.
func (e *Editor) SetBPM(bpm string) *Editor { return e.Set("bpm", bpm) }

// SetArtwork makes image, the contents of a JPEG, PNG, GIF, BMP or WebP file,
// the front cover. Other pictures stay; call RemoveArtwork too to drop them.
func (e *Editor) SetArtwork(image []byte) *Editor {
	switch {
	case imageMIME(image) == "":
		e.fail("the artwork is not a JPEG, PNG, GIF, BMP or WebP image")
	case len(image) > maxPicture:
		e.fail("the artwork is larger than %d MiB", maxPicture>>20)
	}
	e.art = image
	return e
}

// RemoveArtwork removes all pictures, except one given to SetArtwork.
func (e *Editor) RemoveArtwork() *Editor {
	e.clearArt = true
	return e
}

// Save applies the changes. It writes a new file next to the original, reads
// it back to check that the changes are there and nothing else was lost, and
// only then puts it in the original's place. On any error the original is left
// as it was, including when its tags are too damaged to be edited safely.
//
// Every tag in the file is updated, so old values do not linger in an ID3v1 or
// APE tag. Hard links to the file keep the old contents.
func (e *Editor) Save() error {
	if e.err != nil {
		return e.err
	}
	path := e.path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	// Opened for writing to respect a read-only file, which a rename would not.
	src, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("getid3: %s is not a regular file", path)
	}
	before, err := analyze(src, st.Size(), path)
	if err != nil {
		return err
	}
	if before.Format != "mp3" && before.Format != "flac" {
		return ErrCannotEdit
	}
	changes := e.resolve(before.Tags)
	if e.check(before, before, changes) == nil {
		return nil // nothing to do
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".getid3-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails once it has been renamed
	defer tmp.Close()
	if err := e.write(tmp, src, st.Size(), before, changes); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	size, err := tmp.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	after, err := analyze(tmp, size, path)
	if err == nil {
		err = e.check(before, after, changes)
	}
	if err != nil {
		return fmt.Errorf("getid3: not saved, the new file did not pass the check: %w", err)
	}
	if err := errors.Join(tmp.Close(), src.Close(), os.Chmod(tmp.Name(), st.Mode().Perm())); err != nil {
		return err
	}
	if now, err := os.Stat(path); err != nil {
		return err
	} else if now.Size() != st.Size() || !now.ModTime().Equal(st.ModTime()) {
		return fmt.Errorf("getid3: not saved, %s was changed by another program", path)
	}
	return os.Rename(tmp.Name(), path)
}

// resolve adds the changes that follow from the ones asked for. ID3 and APE
// store a number and its total together, so when one changes, the other has to
// be written too.
func (e *Editor) resolve(before Tags) changeSet {
	c := maps.Clone(e.changes)
	for number, total := range totalKeys {
		for _, k := range [][2]string{{number, total}, {total, number}} {
			_, changed := c[k[0]]
			if _, ok := c[k[1]]; changed && !ok {
				c[k[1]] = change{k[1], before[k[1]][:min(1, len(before[k[1]]))]}
			}
		}
	}
	// A description that stands in for the comment, as in FLAC files made by
	// FFmpeg, makes way for the new comment.
	_, comment := c["comment"]
	if _, ok := c["description"]; comment && !ok && before.Get("comment") == "" && before.Get("description") != "" {
		c["description"] = change{name: "description"}
	}
	return c
}

// want returns the values a file should have for key after the change.
func (c changeSet) want(key string) []string {
	t := Tags{}
	for _, v := range c[key].values {
		mergeTag(t, "", key, v)
	}
	return t[key]
}

// removesPicture reports whether pic has to go.
func (e *Editor) removesPicture(pic Picture) bool {
	return e.clearArt || e.art != nil && pic.Type == pictureTypes[3]
}

// check compares the file before and after the change.
func (e *Editor) check(before, after *Info, c changeSet) error {
	// The bitrate of FLAC is an average that includes the size of the tags.
	streams := func(i *Info) []AudioStream {
		s := slices.Clone(i.Audio)
		for i := range s {
			s[i].Bitrate = 0
		}
		return s
	}
	if !slices.Equal(streams(before), streams(after)) || before.Duration != after.Duration {
		return errors.New("the audio is different")
	}
	for k, values := range before.Tags {
		if _, changed := c[k]; changed || k == "year" { // year follows from date
			continue
		}
		for _, v := range values {
			if !slices.Contains(after.Tags[k], v) {
				return fmt.Errorf("the value %q of %q is lost", v, k)
			}
		}
	}
	for k := range c {
		if want := c.want(k); !slices.Equal(after.Tags[k], want) {
			return fmt.Errorf("%q is %q instead of %q", k, after.Tags[k], want)
		}
	}
	pictures := 0
	for _, pic := range before.Pictures {
		if !e.removesPicture(pic) {
			pictures++
		}
	}
	if e.art != nil {
		pictures++
		if !bytes.Equal(after.ArtworkData(), e.art) {
			return errors.New("the artwork is different")
		}
	}
	if len(after.Pictures) != pictures {
		return fmt.Errorf("there are %d pictures instead of %d", len(after.Pictures), pictures)
	}
	return nil
}
