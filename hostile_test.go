package getid3

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// These inputs are small but would take minutes if any parser did quadratic
// work on them.
func TestHostileInputIsFast(t *testing.T) {
	many := func(n int, f func(i int) []byte) []byte {
		var b bytes.Buffer
		for i := range n {
			b.Write(f(i))
		}
		return b.Bytes()
	}
	comments := make([]string, 500_000)
	for i := range comments {
		comments[i] = "A=" + strconv.Itoa(i)
	}
	flac, err := os.ReadFile("testdata/flac.flac")
	if err != nil {
		t.Fatal(err)
	}
	vc := vorbisComment("", comments...)

	inputs := map[string][]byte{
		"tag values": join("fLaC", flac[4:42], 4, be32(len(vc))[1:], vc),
		"mp4 tracks": join(
			mp4File("isom", many(200_000, func(int) []byte { return box("trak") }),
				trakBox(1, "soun", audioBox("alac", 2, 16, 8000), box("tref", box("chap", make([]byte, 400_000))))),
			many(100_000, func(int) []byte { return box("moof", box("traf", box("tfhd", be32(0), be32(1)))) })),
		"seek targets": func() []byte {
			const n = 2000
			seeks := func(at int) []byte {
				return ebml(0x114D9B74, many(n, func(i int) []byte {
					return ebml(0x4DBB, ebml(0x53AB, "\x12\x54\xc3\x67"), ebml(0x53AC, be32(at+i*21)))
				}))
			}
			// nested Tags elements, each of which skips to the same long tail
			tail := many(400_000, func(int) []byte { return []byte{0xEC, 0x80} })
			nested := make([]byte, 0, n*21)
			for i := range n {
				rest := (n - 1 - i) * 21
				nested = append(nested, join("\x12\x54\xc3\x67", 1, 0, 0, 0, be32(9+rest+len(tail)), 0xEC, 1, 0, 0, 0, be32(rest))...)
			}
			return mkvFile("webm", seeks(len(seeks(0))), nested, tail)
		}(),
		"cluster markers": func() []byte {
			empty := many(200_000, func(int) []byte { return []byte{0xEC, 0x80} })
			const n = 20_000
			return mkvFile("webm", many(n, func(i int) []byte {
				// a cluster of unknown size whose first child jumps to the filler
				jump := (n - 1 - i) * 21
				return join("\x1f\x43\xb6\x75", 1, "\xff\xff\xff\xff\xff\xff\xff", 0xEC, 1, 0, 0, 0, be32(jump))
			}), empty)
		}(),
	}
	for name, b := range inputs {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			_, err := Analyze(bytes.NewReader(b), int64(len(b)))
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("took %v for %d bytes (%v)", d, len(b), err)
			} else {
				t.Logf("%v for %d bytes (%v)", d, len(b), err)
			}
		})
	}
}

// Every sample must survive being cut off anywhere.
func TestTruncated(t *testing.T) {
	for name := range samples {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		for n := 0; n < len(b); n += 1 + len(b)/400 {
			_, err := Analyze(bytes.NewReader(b[:n]), int64(n))
			if err != nil && !errors.Is(err, ErrMalformed) && !errors.Is(err, ErrUnknownFormat) {
				t.Errorf("%s cut to %d bytes: %v", name, n, err)
			}
		}
		// the caller claims more than the reader has
		if _, err := Analyze(bytes.NewReader(b[:len(b)/2]), int64(len(b))); errors.Is(err, io.EOF) {
			t.Errorf("%s with a wrong size: %v", name, err)
		}
	}
}

func FuzzAnalyze(f *testing.F) {
	for name := range samples {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		info, err := Analyze(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return
		}
		if info.Duration < 0 || info.Bitrate < 0 || info.DataOffset > info.DataEnd {
			t.Errorf("impossible values: %+v", info)
		}
	})
}
