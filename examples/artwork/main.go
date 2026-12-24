// Artwork saves the cover of a file as an image. It does not overwrite.
//
//	go run ./examples/artwork song.mp3 cover
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/Owen-oj/getid3-go"
)

var extensions = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp", "image/bmp": ".bmp",
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 3 {
		log.Fatal("usage: artwork file output-name")
	}
	info, err := getid3.AnalyzeFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	if !info.HasArtwork() {
		log.Fatal("this file has no artwork")
	}
	ext, ok := extensions[info.ArtworkMIMEType()]
	if !ok {
		log.Fatalf("unexpected image type %q", info.ArtworkMIMEType())
	}

	name := os.Args[2] + ext
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := f.Write(info.ArtworkData()); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("saved %s (%d bytes)\n", name, len(info.ArtworkData()))
}
