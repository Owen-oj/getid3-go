package getid3

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"os"
	"reflect"
	"strings"
	"testing"
)

func synchsafe(n int) []byte {
	return []byte{byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}
}

func be32(n int) []byte { return binary.BigEndian.AppendUint32(nil, uint32(n)) }
func le32(n int) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(n)) }

func join(parts ...any) []byte {
	var b []byte
	for _, p := range parts {
		switch p := p.(type) {
		case string:
			b = append(b, p...)
		case []byte:
			b = append(b, p...)
		case int:
			b = append(b, byte(p))
		}
	}
	return b
}

func id3v2(version, flags int, frames []byte) []byte {
	return join("ID3", version, 0, flags, synchsafe(len(frames)), frames)
}

func frame(id string, flags int, body []byte) []byte { // ID3v2.4
	return join(id, synchsafe(len(body)), 0, flags, body)
}

// plainMP3 is an MP3 with no tags at all.
func plainMP3(t testing.TB) []byte {
	b, err := os.ReadFile("testdata/mp3_vbr_noxing.mp3")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }

func analyzeBytes(t *testing.T, b []byte) *Info {
	t.Helper()
	info, err := Analyze(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestID3v2(t *testing.T) {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write([]byte("\x00Squeezed"))
	w.Close()

	long := strings.Repeat("x", 200) // synchsafe and plain sizes differ above 127
	tests := []struct {
		name string
		tag  []byte
		want Tags
	}{
		{"v2.2", id3v2(2, 0, join("TT2", 0, 0, 6, "\x00Hello", "TRK", 0, 0, 5, "\x004/9", 0)),
			Tags{"title": {"Hello"}, "track_number": {"4"}, "totaltracks": {"9"}}},
		{"v2.3 genre references", id3v2(3, 0, join("TCON", be32(14), 0, 0, "\x00(17)(4)Custom")),
			Tags{"genre": {"Rock", "Disco", "Custom"}}},
		{"v2.3 iTunes three-letter frame", id3v2(3, 0, join("TT2 ", be32(3), 0, 0, "\x00Hi")),
			Tags{"title": {"Hi"}}},
		{"UTF-16LE with BOM", id3v2(3, 0, join("TIT2", be32(7), 0, 0, "\x01\xff\xfe\xe9\x00\x0b\x26")),
			Tags{"title": {"é☋"}}},
		{"UTF-16BE", id3v2(4, 0, frame("TIT2", 0, join("\x02\x00\xe9\x26\x0b"))),
			Tags{"title": {"é☋"}}},
		{"multiple values", id3v2(4, 0, frame("TPE1", 0, []byte("\x03One\x00Two\x00"))),
			Tags{"artist": {"One", "Two"}}},
		{"TXXX", id3v2(4, 0, frame("TXXX", 0, []byte("\x03REPLAYGAIN_TRACK_GAIN\x00-6.5 dB"))),
			Tags{"replaygain_track_gain": {"-6.5 dB"}}},
		{"COMM and USLT", id3v2(4, 0, join(frame("COMM", 0, []byte("\x00eng\x00Nice")), frame("USLT", 0, []byte("\x00eng\x00La la")),
			frame("COMM", 0, []byte("\x00engiTunNORM\x00 0000")))),
			Tags{"comment": {"Nice"}, "lyrics": {"La la"}, "itunnorm": {"0000"}}},
		{"unsynchronised", id3v2(3, 0x80, join("TIT2", be32(3), 0, 0, "\x00\xff\x00A")),
			Tags{"title": {"ÿA"}}},
		{"v2.4 with plain sizes", id3v2(4, 0, join("TIT2", be32(201), 0, 0, 0, long, "TPE1", be32(2), 0, 0, 0, "A")),
			Tags{"title": {long}, "artist": {"A"}}},
		{"compressed", id3v2(4, 0, frame("TIT2", 0x09, join(synchsafe(9), z.Bytes()))),
			Tags{"title": {"Squeezed"}}},
		{"extended header", id3v2(3, 0x40, join(be32(6), make([]byte, 6), "TIT2", be32(3), 0, 0, "\x00Hi")),
			Tags{"title": {"Hi"}}},
		{"padding", id3v2(4, 0, join(frame("TIT2", 0, []byte("\x00Hi")), make([]byte, 50))),
			Tags{"title": {"Hi"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := analyzeBytes(t, append(tt.tag, plainMP3(t)...))
			if !reflect.DeepEqual(info.Tags, tt.want) {
				t.Errorf("tags = %q, want %q (warnings %q)", info.Tags, tt.want, info.Warnings)
			}
			if info.DataOffset != int64(len(tt.tag)) {
				t.Errorf("DataOffset = %d, want %d", info.DataOffset, len(tt.tag))
			}
		})
	}
}

func TestID3v2Picture(t *testing.T) {
	png := "\x89PNG\r\n\x1a\nrest"
	tag := id3v2(2, 0, join("PIC", 0, 0, 6+len(png), "\x00PNG\x03\x00", png))
	info := analyzeBytes(t, append(tag, plainMP3(t)...))
	want := []Picture{{MIMEType: "image/png", Type: "Cover (front)", Data: []byte(png)}}
	if !reflect.DeepEqual(info.Pictures, want) {
		t.Errorf("pictures = %+v", info.Pictures)
	}
}

func apeItem(key, value string, flags int) []byte {
	return join(le32(len(value)), le32(flags), key, 0, value)
}

func TestAPEAndID3v1(t *testing.T) {
	items := join(
		apeItem("Title", "A title that is longer than thirty characters", 0),
		apeItem("Artist", "One\x00Two", 0),
		apeItem("Track", "7/8", 0),
		apeItem("Cover Art (Front)", "front.jpg\x00\xff\xd8\xffdata", 2),
	)
	footer := join("APETAGEX", le32(2000), le32(len(items)+32), le32(4), le32(0), make([]byte, 8))
	v1 := make([]byte, 128)
	copy(v1, "TAG"+"A title that is longer than th")
	copy(v1[33:], "Other")
	copy(v1[93:], "1999")
	v1[126], v1[127] = 7, 17

	audio := plainMP3(t)
	info := analyzeBytes(t, join(audio, items, footer, v1))
	want := Tags{
		"title":  {"A title that is longer than thirty characters"}, // truncated ID3v1 copy dropped
		"artist": {"One", "Two", "Other"},
		"date":   {"1999"}, "year": {"1999"}, "genre": {"Rock"},
		"track_number": {"7"}, "totaltracks": {"8"},
	}
	if !reflect.DeepEqual(info.Tags, want) {
		t.Errorf("tags = %q, want %q", info.Tags, want)
	}
	if info.DataEnd != int64(len(audio)) {
		t.Errorf("DataEnd = %d, want %d", info.DataEnd, len(audio))
	}
	if len(info.Pictures) != 1 || info.Pictures[0].MIMEType != "image/jpeg" || info.Pictures[0].Type != "Cover (front)" {
		t.Errorf("pictures = %+v", info.Pictures)
	}
}

func TestMP3JunkBeforeAudio(t *testing.T) {
	b := append(bytes.Repeat([]byte{0, 0xff, 0x12}, 500), plainMP3(t)...)
	path := t.TempDir() + "/junk.mp3"
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := AnalyzeFile(path) // recognised by its extension
	if err != nil {
		t.Fatal(err)
	}
	if info.DataOffset != 1500 || len(info.Warnings) != 1 {
		t.Errorf("DataOffset = %d, warnings = %q", info.DataOffset, info.Warnings)
	}
}

func TestVBRI(t *testing.T) {
	b := plainMP3(t)
	first := make([]byte, 417) // 128 kbps, 44.1 kHz, stereo
	copy(first, "\xff\xfb\x90\x00")
	copy(first[36:], join("VBRI", 0, 1, 0, 0, 0, 0, be32(50000), be32(100)))
	info := analyzeBytes(t, append(first, b...))
	want := 100 * 1152.0 / 44100
	if a := info.Audio[0]; !near(info.Duration.Seconds(), want, 0.001) || a.BitrateMode != "vbr" {
		t.Errorf("duration = %v, want %v; %+v", info.Duration.Seconds(), want, a)
	}
}

func TestID3v23SplitDate(t *testing.T) {
	f := func(id, v string) []byte { return join(id, be32(len(v)+1), 0, 0, 0, v) }
	info := analyzeBytes(t, append(id3v2(3, 0, join(f("TYER", "1975"), f("TDAT", "3110"))), plainMP3(t)...))
	want := Tags{"date": {"1975-10-31"}, "year": {"1975"}} // TDAT is day, then month
	if !reflect.DeepEqual(info.Tags, want) {
		t.Errorf("tags = %q, want %q", info.Tags, want)
	}
	if got := info.TagsBySource["id3v2"]; got.Get("date") != "3110" || got.Get("year") != "1975" {
		t.Errorf("TagsBySource changed: %q", got)
	}
}
