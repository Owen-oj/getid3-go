package getid3_test

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/Owen-oj/getid3-go"
)

func ExampleAnalyzeFile() {
	info, err := getid3.AnalyzeFile("testdata/mkv.mkv")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(info.Title(), "by", info.Artist())
	fmt.Println(info.Playtime(), info.SizeForHumans(), info.MIMEType)
	if info.IsVideo() {
		w, h := info.VideoDimensions()
		fmt.Printf("%s, %dx%d (%s) at %g fps\n", info.VideoCodec(), w, h, info.VideoAspectRatio(), info.FrameRate())
	}
	// Files with several tracks list them all.
	for _, a := range info.Audio {
		fmt.Printf("%s, %d Hz, %s\n", a.Codec, a.SampleRate, a.Language)
	}
	// Output:
	// Café ☕ Title by The Artist
	// 0:01 28.66 KiB video/x-matroska
	// h264, 160x120 (4:3) at 25 fps
	// aac, 44100 Hz, eng
	// flac, 48000 Hz, fra
}

// Analyze takes any io.ReaderAt, such as a file held in memory.
func ExampleAnalyze() {
	data, err := os.ReadFile("testdata/generate.sh")
	if err != nil {
		log.Fatal(err)
	}
	_, err = getid3.Analyze(bytes.NewReader(data), int64(len(data)))
	if errors.Is(err, getid3.ErrUnknownFormat) {
		fmt.Println("not a media file")
	}
	// Output: not a media file
}

func ExampleAnalyzeUpload() {
	http.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		_, header, err := r.FormFile("video")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		info, err := getid3.AnalyzeUpload(header)
		if err != nil || !info.IsVideo() {
			http.Error(w, "please upload a video", http.StatusUnprocessableEntity)
			return
		}
		fmt.Fprintln(w, info.Playtime(), info.VideoCodec())
	})
}
