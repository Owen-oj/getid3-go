package getid3

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	jpegData = "\xff\xd8\xffnew front cover"
	pngData  = "\x89PNG\r\n\x1a\nold picture"
)

func tempFile(t testing.TB, name string, b []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFile(t testing.TB, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// edited saves b under name, applies edit and returns the new contents.
func edited(t *testing.T, name string, b []byte, edit func(*Editor)) ([]byte, *Info) {
	t.Helper()
	path := tempFile(t, name, b)
	e := Edit(path)
	edit(e)
	if err := e.Save(); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Errorf("left temporary files behind: %v", files)
	}
	info, err := AnalyzeFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return readFile(t, path), info
}

// audioOf returns the bytes no edit may change.
func audioOf(t *testing.T, b []byte) []byte {
	t.Helper()
	info := analyzeBytes(t, b)
	b = b[info.DataOffset:info.DataEnd]
	if info.Format == "flac" {
		for b = b[4:]; ; {
			last, n := b[0]&128 != 0, 4+int(uintBE(b[1:4]))
			if b = b[n:]; last {
				break
			}
		}
	}
	return b
}

func TestEditEverything(t *testing.T) {
	for _, name := range []string{"mp3_cbr.mp3", "mp3_vbr.mp3", "mp3_vbr_noxing.mp3", "mp3_mpeg2_mono.mp3", "flac.flac"} {
		t.Run(name, func(t *testing.T) {
			before := readFile(t, "testdata/"+name)
			after, info := edited(t, name, before, func(e *Editor) {
				e.SetTitle("Tïtle ☕ 𝄞").SetArtist("One", "Two").SetAlbum("Album").SetAlbumArtist("Various").
					SetComposer("Comp").SetYear("1975").SetGenres("Rock", "My Genre").SetTrackNumber("4/12").
					SetDiscNumber("1").SetComment("Line one\nLine two").SetLyrics("La ☕").SetCopyright("© Me").
					SetBPM("120").Set("MusicBrainz Album Id", "abc").SetArtwork([]byte(jpegData))
			})
			want := Tags{
				"title": {"Tïtle ☕ 𝄞"}, "artist": {"One", "Two"}, "album": {"Album"}, "album_artist": {"Various"},
				"composer": {"Comp"}, "date": {"1975"}, "year": {"1975"}, "genre": {"Rock", "My Genre"},
				"track_number": {"4"}, "totaltracks": {"12"}, "disc_number": {"1"}, "comment": {"Line one\nLine two"},
				"lyrics": {"La ☕"}, "copyright": {"© Me"}, "bpm": {"120"}, "musicbrainz album id": {"abc"},
			}
			for k, v := range want {
				if !slices.Equal(info.Tags[k], v) {
					t.Errorf("%s = %q, want %q", k, info.Tags[k], v)
				}
			}
			if string(info.ArtworkData()) != jpegData || info.ArtworkMIMEType() != "image/jpeg" {
				t.Errorf("artwork = %q", info.ArtworkData())
			}
			if len(info.Warnings) > 0 {
				t.Errorf("warnings: %q", info.Warnings)
			}
			if !bytes.Equal(audioOf(t, before), audioOf(t, after)) {
				t.Error("audio data changed")
			}

			// Editing again must not lose or duplicate anything.
			_, again := edited(t, name, after, func(e *Editor) { e.SetTitle("Second") })
			want = info.Tags
			want["title"] = []string{"Second"}
			if !reflect.DeepEqual(again.Tags, want) || !reflect.DeepEqual(again.Pictures, info.Pictures) {
				t.Errorf("after a second edit: %q", again.Tags)
			}
			keys := []string{}
			for k := range again.Tags {
				keys = append(keys, k)
			}
			clean, none := edited(t, name, after, func(e *Editor) { e.Remove(keys...).RemoveArtwork() })
			if len(none.Tags) > 0 || none.HasArtwork() {
				t.Errorf("after removing everything: %q", none.Tags)
			}
			if !bytes.Equal(audioOf(t, before), audioOf(t, clean)) {
				t.Error("audio data changed")
			}
		})
	}
}

// ID3v2 tags keep their version, and frames we know nothing about survive.
func TestEditKeepsID3v2Frames(t *testing.T) {
	audio := plainMP3(t)
	f23 := func(id string, flags int, body string) []byte { return join(id, be32(len(body)), 0, flags, body) }
	f22 := func(id, body string) []byte { return join(id, 0, 0, len(body), body) }
	tests := []struct {
		name string
		tag  []byte
		keep string // bytes that must still be there
		new  string
	}{
		{"v2.2", id3v2(2, 0, join(f22("TT2", "\x00Old"), f22("XYZ", "data"), f22("TP1", "\x00Artist"))),
			"XYZ\x00\x00\x04data", "TT2\x00\x00\x04\x00New"},
		{"v2.3", id3v2(3, 0, join(f23("TIT2", 0, "\x00Old"), f23("PRIV", 0x20, "Gowner\x00\x01\x02"), f23("TPE1", 0, "\x00Artist"))),
			"PRIV\x00\x00\x00\x09\x00\x20Gowner\x00\x01\x02", "TIT2\x00\x00\x00\x04\x00\x00\x00New"},
		{"v2.3 unsynchronised", id3v2(3, 0x80, join(f23("TIT2", 0, "\x00Old"), f23("PRIV", 0, "o\x00\xff"), "\x00", f23("TPE1", 0, "\x00Artist"))),
			"PRIV\x00\x00\x00\x03\x00\x00o\x00\xffTPE1", "TIT2\x00\x00\x00\x04\x00\x00\x00New"},
		{"v2.4", id3v2(4, 0, join(frame("TIT2", 0, []byte("\x03Old")), frame("PRIV", 0, []byte("o\x00data")), frame("TPE1", 0, []byte("\x03Artist")))),
			"PRIV\x00\x00\x00\x06\x00\x00o\x00data", "TIT2\x00\x00\x00\x04\x00\x00\x00New"},
		{"v2.4 unsynchronised", id3v2(4, 0x80, join(frame("TIT2", 0, []byte("\x03Old")), frame("PRIV", 0, []byte("o\x00\xff\x00")), frame("TPE1", 0, []byte("\x03Artist")))),
			"PRIV\x00\x00\x00\x04\x00\x02o\x00\xff\x00", "TIT2\x00\x00\x00\x04\x00\x00\x00New"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, info := edited(t, "a.mp3", join(tt.tag, audio), func(e *Editor) { e.SetTitle("New") })
			if b[3] != tt.tag[3] {
				t.Errorf("version changed from %d to %d", tt.tag[3], b[3])
			}
			for _, s := range []string{tt.keep, tt.new} {
				if !bytes.Contains(b, []byte(s)) {
					t.Errorf("%q missing from %q", s, b[:min(200, len(b))])
				}
			}
			if info.Title() != "New" || info.Artist() != "Artist" || len(info.Warnings) > 0 {
				t.Errorf("tags = %q, warnings = %q", info.Tags, info.Warnings)
			}
			if !bytes.HasSuffix(b, audio) {
				t.Error("audio data changed")
			}
		})
	}
}

func TestEditOldID3Versions(t *testing.T) {
	for v := 2; v <= 4; v++ {
		var tag []byte
		if v == 2 {
			tag = id3v2(2, 0, join("TT2", 0, 0, 2, "\x00x", "TYE", 0, 0, 5, "\x001960", "TDA", 0, 0, 5, "\x003110"))
		} else {
			tag = id3v2(v, 0, join("TIT2", be32(2), 0, 0, "\x00x"))
		}
		_, info := edited(t, "a.mp3", join(tag, plainMP3(t)), func(e *Editor) {
			e.Set("date", "1999-02-28").SetTitle("☕").SetComment("ü").Set("Mood Ring", "blue").SetArtwork([]byte(jpegData))
		})
		want := Tags{"title": {"☕"}, "date": {"1999-02-28"}, "year": {"1999"}, "comment": {"ü"}, "mood ring": {"blue"}}
		if !reflect.DeepEqual(info.Tags, want) || info.ArtworkMIMEType() != "image/jpeg" {
			t.Errorf("v2.%d: %q %s", v, info.Tags, info.ArtworkMIMEType())
		}
	}
}

// Old copies of a changed value in other tags would contradict the new one.
func TestEditUpdatesEveryTag(t *testing.T) {
	items := join(apeItem("Title", "Old", 0), apeItem("Track", "7/8", 0), apeItem("Mp3gain_Undo", "+1", 0),
		apeItem("Cover Art (Front)", "a.png\x00"+pngData, 2), apeItem("Blob", "\x01\x02", 2))
	ape := join(items, "APETAGEX", le32(2000), le32(len(items)+32), le32(5), le32(0), make([]byte, 8))
	v1 := make([]byte, 128)
	copy(v1, "TAGOld")
	copy(v1[33:], "Only in ID3v1")
	copy(v1[97:], "A comment")
	v1[126], v1[127] = 7, 17
	in := join(plainMP3(t), ape, v1)

	b, info := edited(t, "a.mp3", in, func(e *Editor) {
		e.SetTitle("A new title, longer than ID3v1 can hold ☕").SetTrackNumber("9").Remove("genre", "comment").SetArtwork([]byte(jpegData))
	})
	want := Tags{"title": {"A new title, longer than ID3v1 can hold ☕"}, "artist": {"Only in ID3v1"},
		"track_number": {"9"}, "totaltracks": {"8"}, "mp3gain_undo": {"+1"}}
	if !reflect.DeepEqual(info.Tags, want) {
		t.Errorf("tags = %q, want %q", info.Tags, want)
	}
	if len(info.Pictures) != 1 || string(info.ArtworkData()) != jpegData {
		t.Errorf("pictures = %+v", info.Pictures)
	}
	if got := info.TagsBySource["ape"]; got.Get("title") != want.Get("title") || got.Get("track") != "9/8" {
		t.Errorf("ape = %q", got)
	}
	if got := info.TagsBySource["id3v1"]; got.Get("title") != "A new title, longer than ID3v1" || got.Get("track_number") != "9" {
		t.Errorf("id3v1 = %q", got)
	}
	// Players that find an ID3v2 tag may ignore the others.
	if got := info.TagsBySource["id3v2"]; got.Get("artist") != "Only in ID3v1" {
		t.Errorf("id3v2 = %q", got)
	}
	if !bytes.Contains(b, []byte("Blob\x00\x01\x02")) {
		t.Error("binary APE item lost")
	}
}

func TestEditTrackKeepsTotal(t *testing.T) {
	tag := id3v2(4, 0, join(frame("TRCK", 0, []byte("\x034/12")), frame("TPOS", 0, []byte("\x031/2"))))
	_, info := edited(t, "a.mp3", join(tag, plainMP3(t)), func(e *Editor) { e.SetTrackNumber("5").Set("totaldiscs", "3") })
	want := Tags{"track_number": {"5"}, "totaltracks": {"12"}, "disc_number": {"1"}, "totaldiscs": {"3"}}
	if !reflect.DeepEqual(info.Tags, want) {
		t.Errorf("tags = %q", info.Tags)
	}
}

func TestEditArtworkKeepsOtherPictures(t *testing.T) {
	apic := func(kind int, img string) []byte { return frame("APIC", 0, join("\x00image/png\x00", kind, 0, img)) }
	mp3 := join(id3v2(4, 0, join(apic(3, pngData+"front"), apic(4, pngData+"back"))), plainMP3(t))
	flac := readFile(t, "testdata/flac.flac")
	flac, _ = edited(t, "a.flac", flac, func(e *Editor) { e.RemoveArtwork() })
	block := func(kind int, img string) []byte {
		p := flacPicture(kind, "image/png", "", []byte(img))
		return join(6, 0, 0, len(p), p)
	}
	at := 4 + 4 + 34 // after STREAMINFO
	flac = join(flac[:at], block(3, pngData+"front"), block(4, pngData+"back"), flac[at:])

	for name, b := range map[string][]byte{"a.mp3": mp3, "a.flac": flac} {
		_, info := edited(t, name, b, func(e *Editor) { e.SetArtwork([]byte(jpegData)) })
		if len(info.Pictures) != 2 || string(info.ArtworkData()) != jpegData {
			t.Errorf("%s: pictures = %+v", name, info.Pictures)
		}
		_, info = edited(t, name, b, func(e *Editor) { e.RemoveArtwork() })
		if info.HasArtwork() {
			t.Errorf("%s: artwork still there", name)
		}
		_, info = edited(t, name, b, func(e *Editor) { e.RemoveArtwork().SetArtwork([]byte(jpegData)) })
		if len(info.Pictures) != 1 || string(info.ArtworkData()) != jpegData {
			t.Errorf("%s: pictures = %+v", name, info.Pictures)
		}
	}
}

func TestEditFLACKeepsTheRest(t *testing.T) {
	orig := readFile(t, "testdata/flac.flac")
	audio := audioOf(t, orig)
	comments := vorbisComment("the vendor", "Title=Old", "Custom Key=Kept", "no equals sign", "TOTALTRACKS=9", "tracknumber=03")
	app := []byte("ABCDapplication data")
	in := join(orig[:4], orig[4:4+4+34], 2, 0, 0, len(app), app, 4, 0, 0, len(comments), comments, 0x81, 0, 0, 7, make([]byte, 7), audio)

	b, info := edited(t, "a.flac", in, func(e *Editor) { e.SetTitle("New").SetTrackNumber("4") })
	for _, s := range []string{"the vendor", "Custom Key=Kept", "no equals sign", "TOTALTRACKS=9", "tracknumber=4", "Title=New", string(app)} {
		if !bytes.Contains(b, []byte(s)) {
			t.Errorf("%q is gone", s)
		}
	}
	if len(info.Tags["title"]) != 1 || info.Encoder() != "the vendor" || !bytes.HasSuffix(b, audio) {
		t.Errorf("tags = %q, encoder = %q", info.Tags, info.Encoder())
	}
}

// Whatever goes wrong, the file must stay exactly as it was.
func TestEditRefuses(t *testing.T) {
	mp3, flac := plainMP3(t), readFile(t, "testdata/flac.flac")
	damaged := id3v2(4, 0, join(frame("TIT2", 0, []byte("\x03Old")), "????", make([]byte, 6), "lost"))
	title := func(e *Editor) { e.SetTitle("New") }
	tests := []struct {
		name string
		b    []byte
		edit func(*Editor)
		want error
	}{
		{"a.ogg", readFile(t, "testdata/vorbis.ogg"), title, ErrCannotEdit},
		{"a.mp4", readFile(t, "testdata/mp4_faststart.mp4"), title, ErrCannotEdit},
		{"damaged.mp3", join(damaged, mp3), title, nil},
		{"cut.flac", flac[:60], title, nil},
		{"unknown.bin", []byte("not a media file"), title, ErrUnknownFormat},
		{"art.mp3", mp3, func(e *Editor) { e.SetArtwork([]byte("not an image")) }, nil},
		{"key.flac", flac, func(e *Editor) { e.Set("a=b", "c") }, nil},
		{"empty-key.flac", flac, func(e *Editor) { e.Remove("") }, nil},
		{"nul.mp3", mp3, func(e *Editor) { e.SetTitle("a\x00b") }, nil},
		{"utf8.mp3", mp3, func(e *Editor) { e.SetTitle("a\xffb") }, nil},
		{"huge.flac", flac, func(e *Editor) { e.SetArtwork(join(jpegData, make([]byte, 1<<24))) }, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tempFile(t, tt.name, tt.b)
			e := Edit(path)
			tt.edit(e)
			err := e.Save()
			if err == nil || tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if !bytes.Equal(readFile(t, path), tt.b) {
				t.Error("file changed")
			}
			if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
				t.Errorf("left temporary files behind: %v", files)
			}
		})
	}
	if err := Edit("does-not-exist.mp3").SetTitle("x").Save(); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
}

func TestEditFilePermissions(t *testing.T) {
	path := tempFile(t, "a.mp3", plainMP3(t))
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() != 0 { // root may write to anything
		if err := Edit(path).SetTitle("x").Save(); !errors.Is(err, os.ErrPermission) {
			t.Errorf("read-only file: err = %v", err)
		}
	}
	os.Chmod(path, 0o640)
	link := filepath.Join(t.TempDir(), "link.mp3")
	if err := os.Symlink(path, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := Edit(link).SetTitle("x").Save(); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("link was replaced by a file")
	}
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v", st.Mode())
	}
	if info, _ := AnalyzeFile(path); info.Title() != "x" {
		t.Error("the file behind the link was not changed")
	}
}

// Comment falls back to the description, which is where FFmpeg puts the comment
// of a FLAC file, so an old one must not reappear.
func TestEditCommentStoredAsDescription(t *testing.T) {
	in := readFile(t, "testdata/flac.flac")
	if info := analyzeBytes(t, in); info.Tags.Get("comment") != "" || info.Comment() == "" {
		t.Fatalf("sample has changed: %q", info.Tags)
	}
	for _, comment := range []string{"New", ""} {
		_, info := edited(t, "a.flac", in, func(e *Editor) { e.SetComment(comment) })
		if info.Comment() != comment || info.Tags.Get("description") != "" {
			t.Errorf("comment = %q, want %q; tags = %q", info.Comment(), comment, info.Tags)
		}
	}
	// With both present, or when asked for, the description is its own tag.
	_, info := edited(t, "a.flac", in, func(e *Editor) { e.SetComment("New").Set("description", "Mine") })
	if info.Comment() != "New" || info.Tags.Get("description") != "Mine" {
		t.Errorf("tags = %q", info.Tags)
	}
}

func TestEditWithoutChanges(t *testing.T) {
	in := plainMP3(t)
	if b, _ := edited(t, "a.mp3", in, func(*Editor) {}); !bytes.Equal(b, in) {
		t.Error("file changed")
	}
	if b, _ := edited(t, "a.mp3", in, func(e *Editor) { e.Remove("title") }); !bytes.Equal(b, in) {
		t.Error("removing nothing added a tag")
	}
}

// The last line of defence: a result that lost something is never saved.
func TestEditCheck(t *testing.T) {
	base := func() *Info {
		return &Info{Audio: []AudioStream{{Codec: "mp3"}}, Duration: 5, Tags: Tags{"artist": {"A"}, "title": {"New"}}}
	}
	changes := changeSet{"title": {"title", []string{"New"}}}
	e := &Editor{}
	if err := e.check(base(), base(), changes); err != nil {
		t.Errorf("good result refused: %v", err)
	}
	for name, spoil := range map[string]func(*Info){
		"lost tag":         func(i *Info) { delete(i.Tags, "artist") },
		"wrong value":      func(i *Info) { i.Tags["title"] = []string{"New", "Old"} },
		"other duration":   func(i *Info) { i.Duration = 4 },
		"other codec":      func(i *Info) { i.Audio[0].Codec = "aac" },
		"unwanted artwork": func(i *Info) { i.Pictures = []Picture{{}} },
	} {
		after := base()
		spoil(after)
		if e.check(base(), after, changes) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Many tiny items must not make an edit crawl.
func TestEditHostileInputIsFast(t *testing.T) {
	flac := readFile(t, "testdata/flac.flac")
	comments := join(le32(0), le32(400_000), make([]byte, 4*400_000))
	n := len(comments)
	files := map[string][]byte{
		"a.mp3":  join(id3v2(4, 0, bytes.Repeat(frame("TIT2", 0, []byte("\x00")), 200_000)), plainMP3(t)),
		"a.flac": join(flac[:42], 4, n>>16, n>>8, n, comments, flac[42:]),
	}
	for name, b := range files {
		start := time.Now()
		err := Edit(tempFile(t, name, b)).SetArtist("x").Save()
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s took %v", name, d)
		} else {
			t.Logf("%s: %v, %v", name, d, err)
		}
	}
}

func FuzzEdit(f *testing.F) {
	for _, name := range []string{"mp3_cbr.mp3", "mp3_vbr_noxing.mp3", "flac.flac"} {
		b := readFile(f, "testdata/"+name)
		f.Add(b, "title", "Value ☕")
		f.Add(b, "date", "1999-01-02")
		f.Add(join(id3v2(3, 0, join("TIT2", be32(3), 0, 0, "\x00Hi")), b, "TAG", make([]byte, 125)), "genre", "(17)x")
	}
	f.Fuzz(func(t *testing.T, b []byte, key, value string) {
		before, err := Analyze(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return
		}
		e := Edit("").Set(key, value).SetArtwork([]byte(jpegData))
		if e.err != nil {
			return
		}
		var out bytes.Buffer
		changes := e.resolve(before.Tags)
		if e.write(&out, bytes.NewReader(b), int64(len(b)), before, changes) != nil {
			return
		}
		after, err := Analyze(bytes.NewReader(out.Bytes()), int64(out.Len()))
		if err != nil || e.check(before, after, changes) != nil {
			return // Save would refuse
		}
		if got, want := after.DataEnd-after.DataOffset, before.DataEnd-before.DataOffset; before.Format == "mp3" && got != want {
			t.Errorf("%d bytes of audio, had %d", got, want)
		}
		if strings.Contains(after.Tags.Get(commonKey(key)), "\x00") {
			t.Error("NUL in a value")
		}
	})
}
