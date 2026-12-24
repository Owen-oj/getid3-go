// Edit sets the title of an MP3 or FLAC file, and its cover if one is given.
// Everything else in the file stays as it is.
//
//	go run ./examples/edit song.mp3 "New title" cover.jpg
package main

import (
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/Owen-oj/getid3-go"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 3 && len(os.Args) != 4 {
		log.Fatal("usage: edit file title [cover]")
	}
	path := os.Args[1]

	edit := getid3.Edit(path).SetTitle(os.Args[2])
	if len(os.Args) == 4 {
		cover, err := os.ReadFile(os.Args[3])
		if err != nil {
			log.Fatal(err)
		}
		edit.SetArtwork(cover)
	}
	// Nothing is written until Save, and if it fails the file is unchanged.
	if err := edit.Save(); errors.Is(err, getid3.ErrCannotEdit) {
		log.Fatal("this example only works with MP3 and FLAC files")
	} else if err != nil {
		log.Fatal(err)
	}

	info, err := getid3.AnalyzeFile(path)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s by %s, artwork: %t\n", info.Title(), info.Artist(), info.HasArtwork())
}
