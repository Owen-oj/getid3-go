package getid3

import (
	"encoding/binary"
	"testing"
)

func le16(n int) []byte { return binary.LittleEndian.AppendUint16(nil, uint16(n)) }

func chunk(id string, body []byte) []byte {
	b := join(id, le32(len(body)), body)
	if len(body)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func waveFormat(tag, channels, rate, bits int) []byte {
	align := channels * bits / 8
	return join(le16(tag), le16(channels), le32(rate), le32(rate*align), le16(align), le16(bits))
}

func TestWAV(t *testing.T) {
	pcm := make([]byte, 32000) // one second at 8 kHz, stereo, 16 bits
	ext := join(waveFormat(0xFFFE, 2, 8000, 16), le16(22), le16(16), le32(3), le16(1), make([]byte, 14))
	t.Run("ID3 chunk and extensible format", func(t *testing.T) {
		info := analyzeBytes(t, chunk("RIFF", join("WAVE", chunk("fmt ", ext), chunk("data", pcm),
			chunk("LIST", join("INFO", chunk("IART", []byte("Caf\xe9\x00")))),
			chunk("id3 ", id3v2(3, 0, join("TIT2", be32(3), 0, 0, "\x00Hi"))))))
		if info.Tags.Get("title") != "Hi" || info.Tags.Get("artist") != "Café" {
			t.Errorf("tags = %q", info.Tags)
		}
		a := info.Audio[0]
		if a.Codec != "pcm_s16le" || a.Channels != 2 || a.BitsPerSample != 16 || !a.Lossless || info.Duration.Seconds() != 1 {
			t.Errorf("%v, %+v", info.Duration, a)
		}
	})
	t.Run("streamed, sizes unknown", func(t *testing.T) {
		b := join("RIFF", le32(-1), "WAVE", chunk("fmt ", waveFormat(1, 2, 8000, 16)), "data", le32(-1), pcm)
		info := analyzeBytes(t, b)
		if info.Duration.Seconds() != 1 || len(info.Warnings) != 0 {
			t.Errorf("duration = %v, warnings = %q", info.Duration, info.Warnings)
		}
	})
	t.Run("cut short", func(t *testing.T) {
		b := chunk("RIFF", join("WAVE", chunk("fmt ", waveFormat(1, 2, 8000, 16)), chunk("data", pcm)))
		info := analyzeBytes(t, b[:len(b)-16000])
		if info.Duration.Seconds() != 0.5 || len(info.Warnings) != 1 {
			t.Errorf("duration = %v, warnings = %q", info.Duration, info.Warnings)
		}
	})
}
