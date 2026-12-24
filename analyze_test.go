package getid3

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// samples lists every file in testdata with the format we expect. Streams are
// checked against ffprobe; tags, pictures and rotation against getID3.
var samples = map[string]string{
	"mp3_cbr.mp3":        "mp3",
	"mp3_vbr.mp3":        "mp3",
	"mp3_vbr_noxing.mp3": "mp3",
	"mp3_mpeg2_mono.mp3": "mp3",
	"flac.flac":          "flac",
	"vorbis.ogg":         "ogg",
	"opus.opus":          "ogg",
	"wav.wav":            "wav",
	"wav_rf64.wav":       "wav",
	"avi.avi":            "avi",
	"aac.aac":            "aac",
	"m4a.m4a":            "mp4",
	"m4a_alac.m4a":       "mp4",
	"mp4_moov_end.mp4":   "mp4",
	"mp4_faststart.mp4":  "mp4",
	"mp4_fragmented.mp4": "mp4",
	"mp4_rotated.mp4":    "mp4",
	"mp4_multi.mp4":      "mp4",
	"mov_hevc_pcm.mov":   "mov",
	"mkv.mkv":            "matroska",
	"webm.webm":          "webm",

	"webm_no_duration.webm": "webm",
}

// known lists checks where we differ from the reference tool on purpose.
var known = map[string]string{
	// ffprobe extrapolates from the first frames; the file holds 3.03s of frames.
	"mp3_vbr_noxing.mp3/duration": "3.03",
	// ffprobe gives none; this is where the last Opus packet ends.
	"webm_no_duration.webm/duration": "1.008",
}

type probe struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		Type        string            `json:"codec_type"`
		Codec       string            `json:"codec_name"`
		SampleRate  string            `json:"sample_rate"`
		Channels    int               `json:"channels"`
		Width       int               `json:"width"`
		Height      int               `json:"height"`
		FrameRate   string            `json:"avg_frame_rate"`
		Tags        map[string]string `json:"tags"`
		Disposition map[string]int    `json:"disposition"`
	} `json:"streams"`
}

type reference struct {
	MIME       string          `json:"mime_type"`
	Tags       json.RawMessage `json:"tags"`
	TagSources []string        `json:"tag_sources"`
	Video      json.RawMessage `json:"video"`
	Pictures   []struct {
		MIME string `json:"mime"`
		Size int    `json:"size"`
	} `json:"pictures"`
}

func loadJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func near(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

func TestSamples(t *testing.T) {
	for name, format := range samples {
		t.Run(name, func(t *testing.T) {
			info, err := AnalyzeFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			if info.Format != format {
				t.Errorf("format = %q, want %q", info.Format, format)
			}
			if len(info.Warnings) > 0 {
				t.Errorf("unexpected warnings: %q", info.Warnings)
			}
			if info.Bitrate <= 0 {
				t.Errorf("bitrate = %d", info.Bitrate)
			}
			checkStreams(t, name, info)
			checkTags(t, name, info)
		})
	}
}

func checkStreams(t *testing.T, name string, info *Info) {
	var p probe
	loadJSON(t, "testdata/ffprobe/"+name+".json", &p)

	if v, ok := known[name+"/duration"]; ok {
		p.Format.Duration = v
	}
	if want, err := strconv.ParseFloat(p.Format.Duration, 64); err != nil {
		t.Errorf("no reference duration")
	} else if !near(info.Duration.Seconds(), want, 0.03) {
		t.Errorf("duration = %v, want %v", info.Duration.Seconds(), want)
	}

	var audio, video, subs int
	for _, s := range p.Streams {
		lang := s.Tags["language"]
		if lang == "und" {
			lang = ""
		}
		switch {
		case s.Type == "video" && s.Disposition["attached_pic"] == 1:
			// ffprobe models cover art as a video stream; we use Info.Pictures
		case s.Type == "audio":
			if audio >= len(info.Audio) {
				t.Fatalf("missing audio stream %d", audio)
			}
			a := info.Audio[audio]
			audio++
			if a.Codec != s.Codec || strconv.Itoa(a.SampleRate) != s.SampleRate || a.Channels != s.Channels || a.Language != lang {
				t.Errorf("audio = %+v, want %+v", a, s)
			}
		case s.Type == "video":
			if video >= len(info.Video) {
				t.Fatalf("missing video stream %d", video)
			}
			v := info.Video[video]
			video++
			num, den, _ := strings.Cut(s.FrameRate, "/")
			n, _ := strconv.ParseFloat(num, 64)
			d, _ := strconv.ParseFloat(den, 64)
			if v.Codec != s.Codec || v.Width != s.Width || v.Height != s.Height || !near(v.FrameRate, n/d, 0.01) || v.Language != lang {
				t.Errorf("video = %+v, want %+v", v, s)
			}
		case s.Type == "subtitle":
			if subs >= len(info.Subtitles) {
				t.Fatalf("missing subtitle stream %d", subs)
			}
			if u := info.Subtitles[subs]; u.Codec != s.Codec || u.Language != lang {
				t.Errorf("subtitle = %+v, want %+v", u, s)
			}
			subs++
		}
	}
	if len(info.Audio) != audio || len(info.Video) != video || len(info.Subtitles) != subs {
		t.Errorf("got %d/%d/%d audio/video/subtitle streams, want %d/%d/%d",
			len(info.Audio), len(info.Video), len(info.Subtitles), audio, video, subs)
	}
}

func checkTags(t *testing.T, name string, info *Info) {
	var r reference
	loadJSON(t, "testdata/reference/"+name+".json", &r)

	refTags := map[string][]string{}
	_ = json.Unmarshal(r.Tags, &refTags) // PHP writes an empty map as []
	if len(refTags["artist"]) > 0 {
		for key, want := range map[string]string{
			"title": "Café ☕ Title", "artist": "The Artist", "album": "An Album", "genre": "Rock",
			"date": "2024", "year": "2024", "track_number": "3", "totaltracks": "12",
		} {
			if got := info.Tags[key]; !slices.Equal(got, []string{want}) {
				t.Errorf("tag %s = %q, want [%q]", key, got, want)
			}
		}
		// ffmpeg writes comments as DESCRIPTION in Vorbis comments
		if info.Tags.Get("comment") != "A comment" && info.Tags.Get("description") != "A comment" {
			t.Errorf("comment missing from %q", info.Tags)
		}
	}
	for _, src := range r.TagSources {
		if src == "quicktime" && len(refTags["artist"]) == 0 {
			continue // getID3 counts track languages as tags; we keep them on the streams
		}
		if len(info.TagsBySource[src]) == 0 {
			t.Errorf("no tags from %s", src)
		}
	}

	if len(info.Pictures) != len(r.Pictures) {
		t.Fatalf("%d pictures, want %d", len(info.Pictures), len(r.Pictures))
	}
	for i, p := range r.Pictures {
		if got := info.Pictures[i]; got.MIMEType != p.MIME || len(got.Data) != p.Size {
			t.Errorf("picture %d = %s, %d bytes; want %s, %d", i, got.MIMEType, len(got.Data), p.MIME, p.Size)
		}
	}

	var video struct {
		Rotate int `json:"rotate"`
	}
	if json.Unmarshal(r.Video, &video) == nil && len(info.Video) > 0 && info.Video[0].Rotation != video.Rotate {
		t.Errorf("rotation = %d, want %d", info.Video[0].Rotation, video.Rotate)
	}
}

func TestErrors(t *testing.T) {
	if _, err := AnalyzeFile("testdata/generate.sh"); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("shell script: err = %v, want ErrUnknownFormat", err)
	}
	if _, err := AnalyzeFile("testdata/nope"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: err = %v", err)
	}
	if _, err := Analyze(strings.NewReader(""), 0); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("empty input: err = %v, want ErrUnknownFormat", err)
	}
	boom := errors.New("boom")
	if _, err := Analyze(failingReader{boom}, 1000); !errors.Is(err, boom) {
		t.Errorf("failing reader: err = %v, want boom", err)
	}
}

type failingReader struct{ err error }

func (f failingReader) ReadAt([]byte, int64) (int, error) { return 0, f.err }
