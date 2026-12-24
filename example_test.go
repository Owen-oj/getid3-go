package getid3_test

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/Owen-oj/getid3-go"
)

func ExampleAnalyzeFile() {
	info, err := getid3.AnalyzeFile("testdata/mkv.mkv")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(info.Format, info.Duration)
	fmt.Println(info.Tags.Get("title"), "by", info.Tags.Get("artist"))
	for _, v := range info.Video {
		fmt.Printf("video: %s %dx%d at %g fps\n", v.Codec, v.Width, v.Height, v.FrameRate)
	}
	for _, a := range info.Audio {
		fmt.Printf("audio: %s %d Hz (%s)\n", a.Codec, a.SampleRate, a.Language)
	}
	// Output:
	// matroska 1.023s
	// Café ☕ Title by The Artist
	// video: h264 160x120 at 25 fps
	// audio: aac 44100 Hz (eng)
	// audio: flac 48000 Hz (fra)
}

// Analyze takes any io.ReaderAt, such as an upload held in memory.
func ExampleAnalyze() {
	upload, err := os.ReadFile("testdata/generate.sh")
	if err != nil {
		log.Fatal(err)
	}
	_, err = getid3.Analyze(bytes.NewReader(upload), int64(len(upload)))
	if errors.Is(err, getid3.ErrUnknownFormat) {
		fmt.Println("not a media file")
	}
	// Output: not a media file
}
