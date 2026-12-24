// Scan walks a folder and writes a CSV catalogue of the media files in it,
// reading several files at once.
//
//	go run ./examples/scan ~/Music > catalogue.csv
package main

import (
	"encoding/csv"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/Owen-oj/getid3-go"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: scan folder")
	}

	paths := make(chan string)
	rows := make(chan []string)

	var workers sync.WaitGroup
	for range runtime.NumCPU() {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for path := range paths {
				info, err := getid3.AnalyzeFile(path)
				if errors.Is(err, getid3.ErrUnknownFormat) {
					continue // not a media file
				}
				if err != nil {
					log.Printf("%s: %v", path, err)
					continue
				}
				codec := info.AudioCodec()
				if info.IsVideo() {
					codec = info.VideoCodec()
				}
				rows <- []string{path, info.Title(), info.Artist(), info.Album(), info.Playtime(), info.Format, codec}
			}
		}()
	}
	go func() {
		workers.Wait()
		close(rows)
	}()
	go func() {
		defer close(paths)
		err := filepath.WalkDir(os.Args[1], func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				log.Print(err) // for example a folder we may not open
				return nil
			}
			if d.Type().IsRegular() {
				paths <- path
			}
			return nil
		})
		if err != nil {
			log.Print(err)
		}
	}()

	w := csv.NewWriter(os.Stdout)
	w.Write([]string{"path", "title", "artist", "album", "playtime", "format", "codec"})
	for row := range rows {
		w.Write(row)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		log.Fatal(err)
	}
}
