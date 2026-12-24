package getid3

import (
	"encoding/binary"
	"reflect"
	"testing"
)

func box(id string, body ...any) []byte {
	b := join(body...)
	return join(be32(len(b)+8), id, b)
}

func be16(n int) []byte { return binary.BigEndian.AppendUint16(nil, uint16(n)) }

func mp4Data(kind int, value any) []byte { return box("data", be32(kind), be32(0), value) }

// trakBox builds a track with one second of nothing in it.
func trakBox(id int, handler string, entry []byte, extra ...any) []byte {
	return box("trak",
		box("tkhd", be32(0), be32(0), be32(0), be32(id), make([]byte, 68)),
		join(extra...),
		box("mdia",
			box("mdhd", be32(0), be32(0), be32(0), be32(1000), be32(1000), be16(0x55C4), be16(0)),
			box("hdlr", be32(0), be32(0), handler, make([]byte, 13)),
			box("minf", box("stbl", box("stsd", be32(0), be32(1), entry)))))
}

func audioBox(id string, channels, bits, rate int, children ...any) []byte {
	return box(id, make([]byte, 16), be16(channels), be16(bits), be32(0), be16(rate), be16(0), join(children...))
}

func mp4File(brand string, moov ...any) []byte {
	return join(box("ftyp", brand, be32(0)), box("moov", box("mvhd", be32(0), be32(0), be32(0), be32(1000), be32(2500), make([]byte, 80)), join(moov...)))
}

func TestMP4Tags(t *testing.T) {
	ilst := box("ilst",
		box("\xa9nam", mp4Data(1, "Title")),
		box("aART", mp4Data(1, "Band")),
		box("gnre", mp4Data(0, be16(18))),
		box("trkn", mp4Data(0, join(be16(0), be16(4), be16(11), be16(0)))),
		box("disk", mp4Data(0, join(be16(0), be16(1), be16(2)))),
		box("tmpo", mp4Data(21, be16(128))),
		box("cpil", mp4Data(21, 1)),
		box("covr", mp4Data(13, "\xff\xd8\xffone"), mp4Data(14, "\x89PNG\r\n\x1a\ntwo")),
		box("----", box("mean", be32(0), "com.apple.iTunes"), box("name", be32(0), "MusicBrainz Track Id"), mp4Data(1, "abc")),
	)
	b := mp4File("M4A ", trakBox(1, "soun", audioBox("alac", 2, 24, 48000)),
		box("udta", box("meta", be32(0), box("hdlr", make([]byte, 25)), ilst)))
	info := analyzeBytes(t, b)
	want := Tags{
		"title": {"Title"}, "album_artist": {"Band"}, "genre": {"Rock"}, "track_number": {"4"}, "totaltracks": {"11"},
		"disc_number": {"1"}, "totaldiscs": {"2"}, "bpm": {"128"}, "compilation": {"1"}, "musicbrainz track id": {"abc"},
	}
	if !reflect.DeepEqual(info.Tags, want) {
		t.Errorf("tags = %q", info.Tags)
	}
	if len(info.Pictures) != 2 || info.Pictures[1].MIMEType != "image/png" {
		t.Errorf("pictures = %+v", info.Pictures)
	}
	if info.MIMEType != "audio/mp4" || info.Duration.Seconds() != 2.5 {
		t.Errorf("%s, %v", info.MIMEType, info.Duration)
	}
	if a := info.Audio[0]; a.Codec != "alac" || !a.Lossless || a.BitsPerSample != 24 || a.SampleRate != 48000 {
		t.Errorf("audio = %+v", a)
	}
}

func TestQuickTimeMetadata(t *testing.T) {
	keys := box("keys", be32(0), be32(2), box("mdta", "com.apple.quicktime.make"), box("mdta", "com.apple.quicktime.creationdate"))
	values := box("ilst", join(be32(8+21), be32(1), mp4Data(1, "Apple")), join(be32(8+26), be32(2), mp4Data(1, "2024-05-06")))
	b := mp4File("qt  ",
		trakBox(1, "soun", audioBox("sowt", 1, 16, 8000)),
		trakBox(2, "soun", audioBox("lpcm", 1, 16, 8000), box("tref", box("chap", be32(3)))),
		trakBox(3, "text", box("text", make([]byte, 40))), // chapter titles, not subtitles
		box("meta", box("hdlr", make([]byte, 25)), keys, values),
		box("udta", box("\xa9mod", be16(6), be16(0x55C4), "iPhone")))
	// a 64-bit media box in front, as cameras write it
	b = join(b[:16], be32(1), "mdat", make([]byte, 7), 100, make([]byte, 84), b[16:])
	info := analyzeBytes(t, b)
	want := Tags{"make": {"Apple"}, "model": {"iPhone"}, "date": {"2024-05-06"}, "year": {"2024"}}
	if info.Format != "mov" || !reflect.DeepEqual(info.Tags, want) {
		t.Errorf("%s: tags = %q", info.Format, info.Tags)
	}
	if len(info.Audio) != 2 || info.Audio[0].Codec != "pcm_s16le" || len(info.Subtitles) != 0 {
		t.Errorf("audio = %+v, subtitles = %+v", info.Audio, info.Subtitles)
	}
}

func TestMP4WithoutIndex(t *testing.T) {
	b := join(box("ftyp", "isom", be32(0)), be32(5000), "mdat", make([]byte, 500)) // recording was interrupted
	info, err := Analyze(newReader(b), int64(len(b)))
	if err != ErrMalformed || info == nil || info.Format != "mp4" || len(info.Warnings) == 0 {
		t.Errorf("info = %+v, err = %v", info, err)
	}
}
