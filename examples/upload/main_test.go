package main

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestUpload(t *testing.T) {
	for file, want := range map[string]struct {
		status int
		body   string
	}{
		"mp4_rotated.mp4": {200, `"rotation":90`},
		"flac.flac":       {422, "no video"},
		"generate.sh":     {422, "not a video"},
	} {
		data, err := os.ReadFile("../../testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, _ := form.CreateFormFile("video", "clip.mp4")
		part.Write(data)
		form.Close()
		r := httptest.NewRequest("POST", "/upload", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		w := httptest.NewRecorder()
		upload(w, r)
		if w.Code != want.status || !strings.Contains(w.Body.String(), want.body) {
			t.Errorf("%s: %d %s", file, w.Code, w.Body)
		}
	}
}
