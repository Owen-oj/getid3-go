package getid3

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// call returns the results of a method that takes no arguments.
func call(info *Info, method string) []any {
	var out []any
	for _, v := range reflect.ValueOf(info).MethodByName(method).Call(nil) {
		out = append(out, v.Interface())
	}
	return out
}

func TestAccessors(t *testing.T) {
	tests := map[string]map[string]any{
		"mkv.mkv": {
			"IsVideo": true, "IsAudio": false, "HasVideo": true, "HasAudio": true,
			"Title": "Café ☕ Title", "Artist": "The Artist", "Album": "An Album", "Year": "2024",
			"Genres": []string{"Rock"}, "TrackNumber": "3", "Comment": "A comment",
			"Playtime": "0:01", "SizeForHumans": "28.66 KiB",
			"VideoCodec": "h264", "VideoWidth": 160, "VideoHeight": 120, "FrameRate": 25.0, "VideoAspectRatio": "4:3",
			"AudioCodec": "aac", "SampleRate": 44100, "Channels": 1, "ChannelMode": "mono", "IsLossless": false, "BitsPerSample": 0,
			"HasArtwork": true, "ArtworkMIMEType": "image/png",
		},
		"mp4_rotated.mp4": {
			"Title":  "mp4_rotated.mp4", // no title tag
			"Artist": "", "VideoRotation": 90, "VideoWidth": 160, "VideoHeight": 120, "VideoBitrate": 21840, "AudioBitrate": 62498,
			"HasArtwork": false, "ArtworkMIMEType": "",
		},
		"flac.flac": {
			"IsAudio": true, "IsVideo": false, "HasVideo": false, "IsLossless": true, "BitsPerSample": 16,
			"BitrateMode": "vbr", "Encoder": "ffmpeg", "VideoCodec": "", "VideoAspectRatio": "",
			"Comment": "A comment", // stored as DESCRIPTION
		},
		"mp3_cbr.mp3": {
			"IsAudio": true, "AudioCodec": "mp3", "ChannelMode": "stereo", "BitrateMode": "cbr", "AudioBitrate": 128000, "Encoder": "Lavc63.24",
		},
	}
	for name, want := range tests {
		info, err := AnalyzeFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		for method, v := range want {
			if got := call(info, method)[0]; !reflect.DeepEqual(got, v) {
				t.Errorf("%s: %s() = %#v, want %#v", name, method, got, v)
			}
		}
		if w, h := info.VideoDimensions(); w != info.VideoWidth() || h != info.VideoHeight() {
			t.Errorf("%s: VideoDimensions() = %d, %d", name, w, h)
		}
		if info.HasArtwork() != (len(info.ArtworkData()) == 335) {
			t.Errorf("%s: %d bytes of artwork", name, len(info.ArtworkData()))
		}
	}
}

func TestTagAccessors(t *testing.T) {
	info := &Info{Tags: Tags{
		"album_artist": {"AA"}, "composer": {"C"}, "disc_number": {"2"}, "copyright": {"(c)"}, "lyrics": {"La"}, "bpm": {"120"},
		"description": {"D"}, "comment": {"First", "Second"},
	}}
	for method, want := range map[string]string{
		"AlbumArtist": "AA", "Composer": "C", "DiscNumber": "2", "Copyright": "(c)", "Lyrics": "La", "BPM": "120", "Comment": "First",
	} {
		if got := call(info, method)[0]; got != want {
			t.Errorf("%s() = %q, want %q", method, got, want)
		}
	}
}

// No method may panic when a file has no such track or tag, and all of them
// must then return a zero value.
func TestAccessorsOnEmptyInfo(t *testing.T) {
	info := &Info{}
	typ := reflect.TypeOf(info)
	if typ.NumMethod() < 35 {
		t.Fatalf("found only %d methods", typ.NumMethod())
	}
	for i := range typ.NumMethod() {
		name := typ.Method(i).Name
		for _, v := range call(info, name) {
			if name != "SizeForHumans" && !reflect.ValueOf(v).IsZero() {
				t.Errorf("%s() = %#v on an empty Info", name, v)
			}
		}
	}
}

func TestFormatting(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "", 200 * time.Millisecond: "0:00", 59600 * time.Millisecond: "1:00", time.Minute: "1:00",
		225 * time.Second: "3:45", time.Hour + 2*time.Minute + 3*time.Second: "1:02:03", 100 * time.Hour: "100:00:00",
	} {
		if got := (&Info{Duration: d}).Playtime(); got != want {
			t.Errorf("Playtime of %v = %q, want %q", d, got, want)
		}
	}
	for size, want := range map[int64]string{
		0: "0 B", 1023: "1023 B", 1024: "1.00 KiB", 4404019: "4.20 MiB", 3 << 30: "3.00 GiB", 1<<20 - 1: "1.00 MiB",
	} {
		if got := (&Info{Size: size}).SizeForHumans(); got != want {
			t.Errorf("SizeForHumans of %d = %q, want %q", size, got, want)
		}
	}
	for want, v := range map[string]VideoStream{
		"16:9": {Width: 1440, Height: 1080, DisplayWidth: 1920, DisplayHeight: 1080}, // non-square pixels
		"4:3":  {Width: 640, Height: 480},
		"":     {Width: 640},
	} {
		if got := (&Info{Video: []VideoStream{v}}).VideoAspectRatio(); got != want {
			t.Errorf("VideoAspectRatio = %q, want %q", got, want)
		}
	}
}

func TestArtworkPrefersFrontCover(t *testing.T) {
	info := &Info{Pictures: []Picture{
		{Type: "Cover (back)", MIMEType: "image/png", Data: []byte("back")},
		{Type: "Cover (front)", MIMEType: "image/jpeg", Data: []byte("front")},
	}}
	if string(info.ArtworkData()) != "front" || info.ArtworkMIMEType() != "image/jpeg" {
		t.Errorf("artwork = %q, %s", info.ArtworkData(), info.ArtworkMIMEType())
	}
	info.Pictures = info.Pictures[:1]
	if string(info.ArtworkData()) != "back" {
		t.Errorf("artwork = %q, want the only picture", info.ArtworkData())
	}
}

func TestAnalyzeUpload(t *testing.T) {
	sample, err := os.ReadFile("testdata/mp4_faststart.mp4")
	if err != nil {
		t.Fatal(err)
	}
	for _, memory := range []int64{1 << 20, 0} { // kept in memory, and spilled to disk
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, _ := w.CreateFormFile("video", "holiday.mp4")
		if _, err := io.Copy(part, bytes.NewReader(sample)); err != nil {
			t.Fatal(err)
		}
		w.Close()
		r := httptest.NewRequest("POST", "/", &body)
		r.Header.Set("Content-Type", w.FormDataContentType())
		if err := r.ParseMultipartForm(memory); err != nil {
			t.Fatal(err)
		}
		info, err := AnalyzeUpload(r.MultipartForm.File["video"][0])
		if err != nil {
			t.Fatal(err)
		}
		if info.Filename != "holiday.mp4" || info.Title() != "holiday.mp4" || info.VideoCodec() != "h264" || info.Size != int64(len(sample)) {
			t.Errorf("%s, %s, %d bytes", info.Filename, info.VideoCodec(), info.Size)
		}
		r.MultipartForm.RemoveAll()
	}
}
