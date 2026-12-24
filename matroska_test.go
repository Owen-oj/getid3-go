package getid3

import (
	"encoding/binary"
	"math"
	"reflect"
	"testing"
)

// ebml builds an element with an eight-byte size.
func ebml(id int, body ...any) []byte {
	b := join(body...)
	raw := be32(id)
	for raw[0] == 0 {
		raw = raw[1:]
	}
	return join(raw, 1, make([]byte, 3), be32(len(b)), b)
}

func f64(v float64) []byte { return binary.BigEndian.AppendUint64(nil, math.Float64bits(v)) }

func mkvFile(docType string, segment ...any) []byte {
	return join(ebml(0x1A45DFA3, ebml(0x4282, docType)), ebml(0x18538067, segment...))
}

func simpleTag(name, value string) []byte {
	return ebml(0x67C8, ebml(0x45A3, name), ebml(0x4487, value))
}

func TestMatroskaMetadata(t *testing.T) {
	track := ebml(0x1654AE6B, ebml(0xAE,
		ebml(0xD7, 1), ebml(0x73C5, 77), ebml(0x83, 1), ebml(0x86, "V_MPEGH/ISO/HEVC"), ebml(0x536E, "Main"),
		ebml(0x22B59C, "eng"), ebml(0x22B59D, "en-GB"), ebml(0x23E383, be32(40000000)),
		ebml(0xE0, ebml(0xB0, be16(1440)), ebml(0xBA, be16(1080)), ebml(0x54B0, be16(1920)), ebml(0x54BA, be16(1080)))))
	info := analyzeBytes(t, mkvFile("matroska",
		ebml(0x1549A966, ebml(0x2AD7B1, be32(1000000)), ebml(0x4489, f64(2000)), ebml(0x7BA9, "Film")),
		track,
		ebml(0x1F43B675, ebml(0xE7, 0), ebml(0xA3, "\x81\x00\x00\x80data")),
		// no index at the front, so this is found by skipping the cluster
		ebml(0x1254C367,
			ebml(0x7373, ebml(0x63C0), simpleTag("DIRECTOR", "Someone"), simpleTag("DATE_RELEASED", "1999-01-02")),
			ebml(0x7373, ebml(0x63C0, ebml(0x63C5, 77)), simpleTag("BPS", "123456"), simpleTag("NUMBER_OF_FRAMES", "50"))),
	))
	want := Tags{"title": {"Film"}, "director": {"Someone"}, "date": {"1999-01-02"}, "year": {"1999"}}
	if !reflect.DeepEqual(info.Tags, want) {
		t.Errorf("tags = %q", info.Tags)
	}
	v := VideoStream{Codec: "hevc", Width: 1440, Height: 1080, DisplayWidth: 1920, DisplayHeight: 1080,
		FrameRate: 25, Bitrate: 123456, Language: "en-GB", Name: "Main"}
	if len(info.Video) != 1 || info.Video[0] != v || info.Duration.Seconds() != 2 {
		t.Errorf("%v, video = %+v", info.Duration, info.Video)
	}
}

// Browsers record WebM with unknown sizes and without a duration.
func TestWebMLiveRecording(t *testing.T) {
	unknown := join(1, "\xff\xff\xff\xff\xff\xff\xff")
	cluster := func(ms int) []byte {
		return join("\x1f\x43\xb6\x75", unknown, ebml(0xE7, be16(ms)), ebml(0xA3, "\x81\x00\x00\x80one"), ebml(0xA3, "\x81\x01\xf4\x80two"))
	}
	b := join(ebml(0x1A45DFA3, ebml(0x4282, "webm")), "\x18\x53\x80\x67", unknown,
		ebml(0x1549A966, ebml(0x2AD7B1, be32(1000000))),
		ebml(0x1654AE6B, ebml(0xAE, ebml(0xD7, 1), ebml(0x83, 2), ebml(0x86, "A_OPUS"), ebml(0xE1, ebml(0xB5, f64(48000)), ebml(0x9F, 1)))),
		cluster(100), cluster(1100), cluster(2100))
	info := analyzeBytes(t, b)
	if info.Duration.Seconds() != 2.5 || info.MIMEType != "audio/webm" || info.Audio[0].Codec != "opus" {
		t.Errorf("%v, %s, %+v", info.Duration, info.MIMEType, info.Audio)
	}
}

// A seek entry that points at the seek table must not loop.
func TestMatroskaSeekLoop(t *testing.T) {
	seek := ebml(0x114D9B74, ebml(0x4DBB, ebml(0x53AB, "\x11\x4d\x9b\x74"), ebml(0x53AC, 0)),
		ebml(0x4DBB, ebml(0x53AB, "\x12\x54\xc3\x67"), ebml(0x53AC, 0)))
	b := mkvFile("matroska", seek, ebml(0x1F43B675, ebml(0xE7, 0)))
	if _, err := Analyze(newReader(b), int64(len(b))); err != ErrMalformed {
		t.Errorf("err = %v", err)
	}
}
