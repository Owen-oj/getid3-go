package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRemote(t *testing.T) {
	server := httptest.NewServer(http.FileServer(http.Dir("../../testdata")))
	defer server.Close()
	info, _, err := analyze(server.URL + "/mp4_moov_end.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if info.Title() != "Café ☕ Title" || info.VideoCodec() != "h264" {
		t.Errorf("%s, %s", info.Title(), info.VideoCodec())
	}
	if _, _, err := analyze(server.URL + "/missing.mp4"); err == nil {
		t.Error("no error for a missing file")
	}
}
