package getid3

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"os"
	"strings"
	"testing"
)

func vorbisComment(vendor string, comments ...string) []byte {
	b := join(le32(len(vendor)), vendor, le32(len(comments)))
	for _, c := range comments {
		b = append(append(b, le32(len(c))...), c...)
	}
	return b
}

// oggPages splits packets into pages, starting a new page for each packet.
func oggPages(serial int, granule uint64, packets ...[]byte) []byte {
	var out []byte
	seq := 0
	for _, pkt := range packets {
		lacing := bytes.Repeat([]byte{255}, len(pkt)/255)
		lacing = append(lacing, byte(len(pkt)%255))
		cont := 0
		for len(lacing) > 0 {
			n := min(255, len(lacing))
			size := 0
			for _, l := range lacing[:n] {
				size += int(l)
			}
			flags := cont
			if seq == 0 {
				flags = 2
			}
			out = join(out, "OggS", 0, flags, binary.LittleEndian.AppendUint64(nil, granule),
				le32(serial), le32(seq), le32(0), n, lacing[:n], pkt[:size])
			lacing, pkt = lacing[n:], pkt[size:]
			cont, seq = 1, seq+1
		}
	}
	return out
}

func flacPicture(kind int, mime, desc string, data []byte) []byte {
	return join(be32(kind), be32(len(mime)), mime, be32(len(desc)), desc, make([]byte, 16), be32(len(data)), data)
}

// A cover larger than one Ogg page is where getID3 gives up.
func TestOggCommentsAcrossPages(t *testing.T) {
	cover := join("\xff\xd8\xff", bytes.Repeat([]byte("cover"), 40000))
	head := join("OpusHead", 1, 2, 0x38, 1, le32(44100), 0, 0, 0) // pre-skip 312
	tags := join("OpusTags", vorbisComment("enc 1.0", "TITLE=Big", "ARTIST=A", "artist=B", "broken", "TRACKTOTAL=5",
		"METADATA_BLOCK_PICTURE="+base64.StdEncoding.EncodeToString(flacPicture(3, "image/jpeg", "d", cover))))
	other := oggPages(9, 1, []byte("some other stream"))
	b := join(other, oggPages(7, 0, head), other, oggPages(7, 0, tags), oggPages(7, 312+96000, make([]byte, 100)))

	info := analyzeBytes(t, b)
	if info.Duration.Seconds() != 2 {
		t.Errorf("duration = %v, want 2s", info.Duration)
	}
	if a := info.Audio[0]; a.Codec != "opus" || a.Channels != 2 || a.SampleRate != 48000 || a.Encoder != "enc 1.0" {
		t.Errorf("audio = %+v", a)
	}
	if info.Tags.Get("title") != "Big" || len(info.Tags["artist"]) != 2 || info.Tags.Get("totaltracks") != "5" {
		t.Errorf("tags = %q", info.Tags)
	}
	if len(info.Pictures) != 1 || !bytes.Equal(info.Pictures[0].Data, cover) || info.Pictures[0].Type != "Cover (front)" {
		t.Errorf("got %d pictures", len(info.Pictures))
	}
}

func TestFLACBehindID3(t *testing.T) {
	flac, err := os.ReadFile("testdata/flac.flac")
	if err != nil {
		t.Fatal(err)
	}
	info := analyzeBytes(t, append(id3v2(4, 0, frame("TPE1", 0, []byte("\x03From ID3"))), flac...))
	if info.Format != "flac" || info.Tags.Get("artist") != "From ID3" || info.Tags["artist"][1] != "The Artist" {
		t.Errorf("%s: %q", info.Format, info.Tags)
	}
	a := info.Audio[0]
	if !a.Lossless || a.BitsPerSample != 16 || !strings.HasPrefix(a.Encoder, "ffmpeg") {
		t.Errorf("audio = %+v", a)
	}
}
