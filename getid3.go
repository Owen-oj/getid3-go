// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (getid3.php and getid3.lib.php) by James Heinrich.

// Package getid3 reads tags, cover art and stream details from audio and video
// files, and edits the tags of MP3 and FLAC files. It is a Go port of the most
// useful parts of the getID3 PHP library.
//
// Damaged files yield as much as can be recovered, with problems listed in
// [Info.Warnings]. It is safe to use on untrusted input.
package getid3

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrUnknownFormat means the input is not in a supported format.
	ErrUnknownFormat = errors.New("getid3: unknown or unsupported file format")
	// ErrMalformed means the format was recognised but no audio or video
	// stream could be read. The accompanying Info holds whatever was found.
	ErrMalformed = errors.New("getid3: no readable audio or video stream")
)

// Info describes a media file. Zero values mean "not known".
type Info struct {
	// Filename is the base name of the file, if there is one. For uploads it is
	// whatever the client sent.
	Filename string        `json:"filename,omitempty"`
	Format   string        `json:"format"` // mp3, flac, ogg, wav, aac, mp4, mov, matroska, webm or avi
	MIMEType string        `json:"mime_type"`
	Size     int64         `json:"size"`
	Duration time.Duration `json:"duration"` // nanoseconds in JSON
	Bitrate  int           `json:"bitrate"`  // whole file without ID3 and APE tags, in bits per second

	// DataOffset and DataEnd bound the file once leading and trailing ID3 and
	// APE tags are removed.
	DataOffset int64 `json:"data_offset"`
	DataEnd    int64 `json:"data_end"`

	Audio     []AudioStream    `json:"audio,omitempty"`
	Video     []VideoStream    `json:"video,omitempty"`
	Subtitles []SubtitleStream `json:"subtitles,omitempty"`

	// Tags combines all sources under common key names; see [Tags].
	Tags Tags `json:"tags,omitempty"`
	// TagsBySource holds the tags of each source under getID3's own key names.
	// Sources are id3v2, id3v1, ape, vorbiscomment, quicktime, riff and matroska.
	TagsBySource map[string]Tags `json:"tags_by_source,omitempty"`
	Pictures     []Picture       `json:"pictures,omitempty"`

	// Warnings lists recoverable problems found in the file.
	Warnings []string `json:"warnings,omitempty"`
}

// AudioStream describes one audio track. Codec uses FFmpeg's names, such as
// mp3, aac, opus or pcm_s16le; an unrecognised codec keeps its raw identifier.
type AudioStream struct {
	Codec         string `json:"codec"`
	SampleRate    int    `json:"sample_rate"`
	Channels      int    `json:"channels"`
	BitsPerSample int    `json:"bits_per_sample,omitempty"` // lossless codecs only
	Bitrate       int    `json:"bitrate,omitempty"`
	BitrateMode   string `json:"bitrate_mode,omitempty"` // cbr or vbr
	Lossless      bool   `json:"lossless"`
	Encoder       string `json:"encoder,omitempty"`
	Language      string `json:"language,omitempty"`
	Name          string `json:"name,omitempty"`
}

// VideoStream describes one video track. Codec uses FFmpeg's names, such as
// h264, hevc, vp9 or av1.
type VideoStream struct {
	Codec         string  `json:"codec"`
	Width         int     `json:"width"` // as stored, before rotation
	Height        int     `json:"height"`
	DisplayWidth  int     `json:"display_width,omitempty"` // after pixel aspect ratio, before rotation
	DisplayHeight int     `json:"display_height,omitempty"`
	FrameRate     float64 `json:"frame_rate,omitempty"` // average
	Rotation      int     `json:"rotation,omitempty"`   // clockwise degrees to turn the picture for display
	Bitrate       int     `json:"bitrate,omitempty"`
	Language      string  `json:"language,omitempty"`
	Name          string  `json:"name,omitempty"`
}

// SubtitleStream describes one subtitle track.
type SubtitleStream struct {
	Codec    string `json:"codec"`
	Language string `json:"language,omitempty"`
	Name     string `json:"name,omitempty"`
}

// Picture is an embedded image, usually cover art.
type Picture struct {
	MIMEType    string `json:"mime_type"`
	Type        string `json:"type,omitempty"` // for example "Cover (front)"
	Description string `json:"description,omitempty"`
	Data        []byte `json:"data"`
}

// Tags maps a lower-case key to its values. In [Info.Tags] the common keys are
// title, artist, album, album_artist, composer, genre, date, year,
// track_number, totaltracks, disc_number, totaldiscs, comment, lyrics and
// copyright. Anything else keeps the name its source gave it.
type Tags map[string][]string

// Get returns the first value for key, or "" if there is none.
func (t Tags) Get(key string) string {
	if v := t[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

const maxValues = 1000 // per key; keeps the search for duplicates cheap

func (t Tags) add(key, value string) {
	key, value = strings.ToLower(clean(key)), clean(value)
	if key != "" && value != "" && len(t[key]) < maxValues && !slices.Contains(t[key], value) {
		t[key] = append(t[key], value)
	}
}

// AnalyzeFile reads the metadata of the file at path.
func AnalyzeFile(path string) (*Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return analyze(f, st.Size(), path)
}

// AnalyzeUpload reads the metadata of a file posted to a web server, as found
// in http.Request.MultipartForm or returned by http.Request.FormFile.
//
// The name comes from the client, so do not use Info.Filename, or Info.Title,
// which falls back to it, to build a path.
func AnalyzeUpload(file *multipart.FileHeader) (*Info, error) {
	f, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return analyze(f, file.Size, file.Filename)
}

// Analyze reads the metadata of the size bytes in r. Only the parts that hold
// metadata are read, so r can be backed by HTTP or object storage ranges.
//
// If err is ErrMalformed or an I/O error, info may still hold partial results.
func Analyze(r io.ReaderAt, size int64) (info *Info, err error) {
	return analyze(r, size, "")
}

// parser is the state shared by the format parsers. Tags at the ends of the
// file are already excluded from start and end.
type parser struct {
	src        *source
	info       *Info
	start, end int64
	sources    []string // tag sources in the order they were found
	inflated   int64    // bytes decompressed so far
	rf64Data   int64    // real size of the data chunk in RF64 files
	steps      int      // boxes, chunks and elements visited so far
}

// step reports whether another container element may be visited. Real files
// stay far below the limit; crafted ones could otherwise make us visit the
// same data over and over.
func (p *parser) step() bool {
	const limit = 5_000_000
	if p.steps++; p.steps == limit {
		p.warn("gave up after %d elements", limit)
	}
	return p.steps < limit
}

func analyze(r io.ReaderAt, size int64, name string) (*Info, error) {
	p := &parser{
		src:  &source{r: r, size: size},
		info: &Info{Size: size},
		end:  size,
	}
	if name != "" {
		p.info.Filename = filepath.Base(name)
	}
	p.start += p.parseID3v2(0, size)
	hadID3 := p.start > 0
	p.parseID3v1()
	p.parseAPE()
	p.info.DataOffset, p.info.DataEnd = p.start, p.end

	parse := p.detect(hadID3 || isMP3Name(name))
	if p.src.err == nil && parse == nil {
		return nil, ErrUnknownFormat
	}
	if parse != nil {
		parse(p)
	}
	p.mergeTags()
	p.finish()

	if p.src.err != nil {
		return p.info, fmt.Errorf("getid3: %w", p.src.err)
	}
	if len(p.info.Audio)+len(p.info.Video) == 0 {
		return p.info, ErrMalformed
	}
	return p.info, nil
}

func (p *parser) warn(format string, args ...any) {
	if len(p.info.Warnings) < 100 {
		p.info.Warnings = append(p.info.Warnings, fmt.Sprintf(format, args...))
	}
}

// tags returns the tag set of a source, creating it if needed.
func (p *parser) tags(source string) Tags {
	if p.info.TagsBySource == nil {
		p.info.TagsBySource = map[string]Tags{}
	}
	t := p.info.TagsBySource[source]
	if t == nil {
		t = Tags{}
		p.info.TagsBySource[source] = t
		p.sources = append(p.sources, source)
	}
	return t
}

func (p *parser) addPicture(pic Picture) {
	if len(pic.Data) == 0 {
		return
	}
	if len(pic.Data) > maxPicture {
		p.warn("skipped a picture of %d bytes", len(pic.Data))
		return
	}
	if m := imageMIME(pic.Data); m != "" {
		pic.MIMEType = m // what tags claim is often wrong
	}
	pic.Data = slices.Clone(pic.Data)
	p.info.Pictures = append(p.info.Pictures, pic)
}

// commonKeys maps the names sources use to the ones in Info.Tags.
var commonKeys = map[string]string{
	"tracknumber": "track_number", "track": "track_number", "part_number": "track_number", "part": "track_number",
	"tracktotal": "totaltracks", "total_tracks": "totaltracks", "total_parts": "totaltracks",
	"discnumber": "disc_number", "disc": "disc_number", "disk": "disc_number", "part_of_a_set": "disc_number",
	"disctotal": "totaldiscs", "total_discs": "totaldiscs",
	"albumartist": "album_artist", "album artist": "album_artist", "band": "album_artist",
	"year": "date", "creation_date": "date", "creationdate": "date", "recording_time": "date", "date_released": "date",
	"unsynchronised_lyric": "lyrics", "unsyncedlyrics": "lyrics",
	"copyright_message": "copyright", "product": "album",
}

func (p *parser) mergeTags() {
	// ID3v1 and RIFF fields are often cut short or badly encoded, so better
	// sources get to go first.
	last := func(s string) int { return slices.Index([]string{"riff", "id3v1"}, s) }
	slices.SortStableFunc(p.sources, func(a, b string) int { return last(a) - last(b) })

	merged := Tags{}
	for _, src := range p.sources {
		set := p.info.TagsBySource[src]
		if len(set) == 0 {
			delete(p.info.TagsBySource, src)
			continue
		}
		if src == "id3v2" {
			set = joinDate(set)
		}
		keys := make([]string, 0, len(set))
		for k := range set {
			keys = append(keys, k)
		}
		slices.Sort(keys) // several keys may map to one; keep the result stable
		for _, k := range keys {
			for _, v := range set[k] {
				mergeTag(merged, src, k, v)
			}
		}
	}
	if y := merged.Get("date"); len(y) >= 4 {
		if _, err := strconv.ParseUint(y[:4], 10, 16); err == nil {
			merged.add("year", y[:4])
		}
	}
	if len(merged) > 0 {
		p.info.Tags = merged
	}
}

// totalKeys pairs a number with the key of its total, which some formats store
// together as "4/12".
var totalKeys = map[string]string{"track_number": "totaltracks", "disc_number": "totaldiscs"}

// commonKey returns the name Info.Tags uses for key.
func commonKey(key string) string {
	key = strings.ToLower(clean(key))
	if k, ok := commonKeys[key]; ok {
		return k
	}
	return key
}

func mergeTag(merged Tags, src, key, value string) {
	key = commonKey(key)
	if total := totalKeys[key]; total != "" {
		n, of, ok := strings.Cut(value, "/")
		if ok {
			mergeTag(merged, src, total, of)
		}
		value = trimZeros(n)
	}
	if len(merged[key]) >= maxValues {
		return
	}
	for i, old := range merged[key] {
		if src == "id3v1" && (strings.HasPrefix(old, value) || strings.HasPrefix(lossyCopy(old), value)) {
			return
		}
		if len(old) > 10 && strings.HasPrefix(value, old) {
			merged[key][i] = value // the earlier one was cut short
			return
		}
	}
	merged.add(key, value)
}

// joinDate combines the year of ID3v2.3 with its separate "DDMM" date frame.
func joinDate(set Tags) Tags {
	y, d := set.Get("year"), set.Get("date")
	if len(y) != 4 || len(d) != 4 || d == y {
		return set
	}
	full := y + "-" + d[2:] + "-" + d[:2]
	if _, err := time.Parse(time.DateOnly, full); err != nil {
		return set
	}
	set = maps.Clone(set) // TagsBySource keeps the original
	set["year"], set["date"] = []string{full}, set["date"][1:]
	return set
}

func trimZeros(s string) string {
	s = clean(s)
	if t := strings.TrimLeft(s, "0"); t != "" {
		return t
	}
	return s
}

// lossyCopy is what taggers leave in a 30-byte ID3v1 field when the text does
// not fit Latin-1.
func lossyCopy(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n++; n > 30 {
			break
		}
		if r > 0xFF {
			r = '?'
		}
		b.WriteRune(r)
	}
	return clean(b.String())
}

// finish works out whichever of duration and bitrate can be derived.
func (p *parser) finish() {
	info := p.info
	bits := float64(p.end-p.start) * 8
	if info.Duration < 0 {
		info.Duration = 0
	}
	if info.Bitrate == 0 && info.Duration > 0 {
		info.Bitrate = toInt(bits / info.Duration.Seconds())
	}
	for i := range info.Video {
		if v := &info.Video[i]; v.DisplayWidth == 0 || v.DisplayHeight == 0 {
			v.DisplayWidth, v.DisplayHeight = v.Width, v.Height
		}
	}
	// With one stream of each kind, whatever is not accounted for belongs to
	// the stream whose bitrate is missing.
	switch a, v := info.Audio, info.Video; {
	case len(a) == 1 && len(v) == 0 && a[0].Bitrate == 0:
		a[0].Bitrate = info.Bitrate
	case len(a) == 0 && len(v) == 1 && v[0].Bitrate == 0:
		v[0].Bitrate = info.Bitrate
	case len(a) == 1 && len(v) == 1 && v[0].Bitrate == 0 && a[0].Bitrate > 0:
		v[0].Bitrate = max(0, info.Bitrate-a[0].Bitrate)
	}
}

// seconds converts to a Duration, treating nonsense as unknown.
func seconds(s float64) time.Duration {
	if !(s > 0 && s < 1e9) {
		return 0
	}
	return time.Duration(s * float64(time.Second))
}

// toInt converts a computed rate, treating nonsense as unknown.
func toInt(f float64) int {
	if !(f > 0 && f < 1e12) {
		return 0
	}
	return int(f + 0.5)
}
