// Basic prints the main facts about one file, and shows how to handle errors.
//
//	go run ./examples/basic song.mp3
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/Owen-oj/getid3-go"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: basic file")
	}

	info, err := getid3.AnalyzeFile(os.Args[1])
	switch {
	case errors.Is(err, getid3.ErrUnknownFormat):
		log.Fatal("this is not a supported media file")
	case errors.Is(err, getid3.ErrMalformed):
		// info still holds whatever could be read, such as tags
		log.Println("the file is damaged; no audio or video could be read")
	case err != nil:
		log.Fatal(err)
	}

	fmt.Println("Title:   ", info.Title())
	fmt.Println("Artist:  ", info.Artist())
	fmt.Println("Album:   ", info.Album())
	fmt.Println("Year:    ", info.Year())
	fmt.Println("Genres:  ", strings.Join(info.Genres(), ", "))
	fmt.Println("Playtime:", info.Playtime())
	fmt.Println("Size:    ", info.SizeForHumans())
	fmt.Println("Type:    ", info.MIMEType)

	if info.HasAudio() {
		fmt.Printf("Audio:    %s, %d Hz, %d channels, %d kbps\n",
			info.AudioCodec(), info.SampleRate(), info.Channels(), info.AudioBitrate()/1000)
	}
	if info.HasVideo() {
		fmt.Printf("Video:    %s, %dx%d (%s), %g fps, rotated %d degrees\n",
			info.VideoCodec(), info.VideoWidth(), info.VideoHeight(), info.VideoAspectRatio(), info.FrameRate(), info.VideoRotation())
	}

	// Problems that did not stop the file from being read.
	for _, w := range info.Warnings {
		fmt.Println("Warning: ", w)
	}
}
