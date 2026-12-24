// Tracks lists every audio, video and subtitle track of a file, and every tag.
//
//	go run ./examples/tracks film.mkv
package main

import (
	"fmt"
	"log"
	"os"
	"sort"
	"strings"

	"github.com/Owen-oj/getid3-go"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: tracks file")
	}
	info, err := getid3.AnalyzeFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}

	for i, v := range info.Video {
		fmt.Printf("video %d:    %s, %dx%d\n", i+1, v.Codec, v.Width, v.Height)
	}
	for i, a := range info.Audio {
		fmt.Printf("audio %d:    %s, %d channels, language %q %s\n", i+1, a.Codec, a.Channels, a.Language, a.Name)
	}
	for i, s := range info.Subtitles {
		fmt.Printf("subtitle %d: %s, language %q %s\n", i+1, s.Codec, s.Language, s.Name)
	}

	// Tags merges all sources and can hold several values per key.
	// TagsBySource has the same data split by tag format.
	keys := make([]string, 0, len(info.Tags))
	for k := range info.Tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%s: %s\n", k, strings.Join(info.Tags[k], "; "))
	}
}
