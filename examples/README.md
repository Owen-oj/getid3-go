# Examples

Run these from the root of the repository. The files in `testdata` work as input.

| Example | What it shows | Try it |
|---|---|---|
| [basic](basic/main.go) | The main facts about a file, and error handling | `go run ./examples/basic testdata/mp3_cbr.mp3` |
| [tracks](tracks/main.go) | Every audio, video and subtitle track, and every tag | `go run ./examples/tracks testdata/mkv.mkv` |
| [artwork](artwork/main.go) | Saving cover art as an image | `go run ./examples/artwork testdata/flac.flac cover` |
| [edit](edit/main.go) | Changing the title and cover of an MP3 or FLAC file | `go run ./examples/edit song.mp3 "New title" cover.jpg` |
| [scan](scan/main.go) | Cataloguing a folder as CSV, several files at a time | `go run ./examples/scan testdata` |
| [upload](upload/main.go) | Checking an uploaded video in a web server | `go run ./examples/upload` |
| [remote](remote/main.go) | Reading a file over HTTP or from S3 without downloading it all | `go run ./examples/remote https://example.com/film.mp4` |
