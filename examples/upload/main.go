// Upload is a web server that accepts a video of up to one minute and answers
// with its details as JSON.
//
//	go run ./examples/upload
//	curl -F video=@holiday.mp4 localhost:8080/upload
package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/Owen-oj/getid3-go"
)

const (
	maxSize   = 200 << 20
	maxLength = time.Minute
)

func upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSize)
	file, header, err := r.FormFile("video")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "the file is too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "send a file in the field \"video\"", http.StatusBadRequest)
		return
	}
	defer file.Close()

	// This looks at the content, so a renamed file does not get through.
	info, err := getid3.AnalyzeUpload(header)
	switch {
	case errors.Is(err, getid3.ErrUnknownFormat), errors.Is(err, getid3.ErrMalformed):
		http.Error(w, "this is not a video we can read", http.StatusUnprocessableEntity)
		return
	case err != nil:
		log.Print(err)
		http.Error(w, "could not read the upload", http.StatusInternalServerError)
		return
	case !info.IsVideo():
		http.Error(w, "this file has no video", http.StatusUnprocessableEntity)
		return
	case info.Duration == 0 || info.Duration > maxLength:
		http.Error(w, "the video must be at most one minute long", http.StatusUnprocessableEntity)
		return
	}

	// To keep the file, choose a name yourself: info.Filename and
	// info.Title() come from the client.
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"seconds":  info.Duration.Seconds(),
		"codec":    info.VideoCodec(),
		"width":    info.VideoWidth(),
		"height":   info.VideoHeight(),
		"rotation": info.VideoRotation(),
	})
}

func main() {
	http.HandleFunc("POST /upload", upload)
	log.Print("listening on http://localhost:8080")
	log.Fatal(http.ListenAndServe("localhost:8080", nil))
}
