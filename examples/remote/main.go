// Remote reads a file over HTTP without downloading all of it. It works with
// any server that supports range requests, including presigned S3 URLs.
//
//	go run ./examples/remote https://example.com/film.mp4
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Owen-oj/getid3-go"
)

var client = &http.Client{Timeout: 30 * time.Second}

// remoteFile is an io.ReaderAt that turns each read into a range request.
type remoteFile struct {
	url  string
	read int64 // bytes fetched so far
}

func (f *remoteFile) get(from, to int64) (*http.Response, error) {
	req, err := http.NewRequest("GET", f.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusPartialContent {
		res.Body.Close()
		return nil, fmt.Errorf("the server did not honour a range request: %s", res.Status)
	}
	return res, nil
}

func (f *remoteFile) ReadAt(p []byte, off int64) (int, error) {
	res, err := f.get(off, off+int64(len(p))-1)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	n, err := io.ReadFull(res.Body, p)
	f.read += int64(n)
	return n, err
}

// size asks for one byte, because a URL presigned for GET refuses HEAD.
func (f *remoteFile) size() (int64, error) {
	res, err := f.get(0, 0)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, total, _ := strings.Cut(res.Header.Get("Content-Range"), "/")
	return strconv.ParseInt(total, 10, 64)
}

func analyze(url string) (*getid3.Info, *remoteFile, error) {
	f := &remoteFile{url: url}
	size, err := f.size()
	if err != nil {
		return nil, f, err
	}
	info, err := getid3.Analyze(f, size)
	return info, f, err
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: remote url")
	}
	info, f, err := analyze(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	// There is no file name to fall back on here, so Title may be empty.
	fmt.Printf("%s %q, %s\n", info.MIMEType, info.Title(), info.Playtime())
	fmt.Printf("fetched %d KiB of %s\n", f.read>>10, info.SizeForHumans())
}
