package getid3_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"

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

// remoteFile reads parts of a file over HTTP. It works with any server that
// supports range requests, including presigned S3 URLs.
type remoteFile struct{ url string }

func (f remoteFile) get(from, to int64) (*http.Response, error) {
	req, err := http.NewRequest("GET", f.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusPartialContent {
		res.Body.Close()
		return nil, fmt.Errorf("range request: %s", res.Status)
	}
	return res, nil
}

func (f remoteFile) ReadAt(p []byte, off int64) (int, error) {
	res, err := f.get(off, off+int64(len(p))-1)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	return io.ReadFull(res.Body, p)
}

// Size asks for one byte, because a URL presigned for GET refuses HEAD.
func (f remoteFile) Size() (int64, error) {
	res, err := f.get(0, 0)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, total, _ := strings.Cut(res.Header.Get("Content-Range"), "/")
	return strconv.ParseInt(total, 10, 64)
}

// A remote file can be read without downloading all of it.
func ExampleAnalyze_remote() {
	server := httptest.NewServer(http.FileServer(http.Dir("testdata")))
	defer server.Close()

	file := remoteFile{server.URL + "/mp4_moov_end.mp4"}
	size, err := file.Size()
	if err != nil {
		log.Fatal(err)
	}
	info, err := getid3.Analyze(file, size)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(info.Title(), info.VideoCodec(), info.AudioCodec())
	// Output: Café ☕ Title h264 aac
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
