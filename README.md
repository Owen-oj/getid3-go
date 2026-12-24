# getid3-go

Read tags, cover art and stream details from audio and video files, and edit
the tags of MP3 and FLAC files, in pure Go with no dependencies and no external
programs.

This is a Go port of the most useful parts of James Heinrich's PHP library
[getID3](https://github.com/JamesHeinrich/getID3). It is an independent project
and is not affiliated with getID3.

```go
info, err := getid3.AnalyzeFile("holiday.mp4")
if err != nil {
	log.Fatal(err)
}

info.Title()            // "Bohemian Rhapsody"
info.Artist()           // "Queen"
info.Playtime()         // "5:55"
info.VideoCodec()       // "h264"
info.VideoAspectRatio() // "16:9"
info.IsVideo()          // true
```

## Install

```
go get github.com/Owen-oj/getid3-go
```

Requires Go 1.22 or later. There is also a command that prints JSON:

```
go install github.com/Owen-oj/getid3-go/cmd/getid3@latest
getid3 song.mp3
```

## Supported formats

| Format | Tags read |
|---|---|
| MP3, MP2, MP1 | ID3v1, ID3v2.2 to 2.4, APE |
| FLAC | Vorbis comments, ID3, APE |
| Ogg Vorbis, Ogg Opus | Vorbis comments |
| WAV, including RF64 and BW64 | RIFF INFO, ID3v2 |
| AAC (ADTS) | ID3, APE |
| MP4, M4A, MOV, including fragmented files | iTunes and QuickTime metadata |
| Matroska, WebM, including live recordings | Matroska tags |
| AVI | RIFF INFO |

For each file you get the duration, bitrate and every audio, video and subtitle
track: codec, sample rate, channels, bit depth, picture size, frame rate,
rotation and language, where the format records them.

## Opening files

```go
info, err := getid3.AnalyzeFile("song.flac")     // a path
info, err := getid3.AnalyzeUpload(header)        // a *multipart.FileHeader from a web form
info, err := getid3.Analyze(readerAt, size)      // anything that is an io.ReaderAt
```

`Analyze` reads only the parts that hold metadata, so it suits S3 and other
remote storage; the [remote example](examples/remote/main.go) works with
presigned URLs. The exception is MP3 and AAC files that do not state their
length, where it has to step through the frames.

The [examples](examples) folder has a small program for each common task: reading
one file, listing tracks, saving artwork, editing tags, scanning a folder,
checking uploads and reading remote files.

## Methods

If a file does not have what you ask for, you get an empty string, zero or
`false`, never a panic. Audio and video methods describe the first track.

### File

| | Example |
|---|---|
| `IsAudio()` | `true` if there is audio and no video |
| `IsVideo()`, `HasVideo()` | `true` if there is a video track |
| `HasAudio()` | `true` if there is an audio track |
| `Playtime()` | `"3:45"`, `"1:02:03"` |
| `SizeForHumans()` | `"4.20 MiB"` |

These are fields, so they take no brackets: `Filename`, `Format` (`"mp4"`),
`MIMEType` (`"video/mp4"`), `Size` in bytes, `Duration` as a `time.Duration`,
and `Bitrate` in bits per second.

### Tags and artwork

| | Example |
|---|---|
| `Title()` | `"Bohemian Rhapsody"`, or the file name if there is no title |
| `Artist()`, `Album()`, `AlbumArtist()`, `Composer()` | `"Queen"` |
| `Year()` | `"1975"` |
| `Genres()` | `[]string{"Rock"}` |
| `TrackNumber()`, `DiscNumber()` | `"11"` |
| `Comment()` | falls back to the description |
| `Lyrics()`, `Copyright()`, `BPM()` | |
| `HasArtwork()`, `ArtworkData()`, `ArtworkMIMEType()` | front cover if there is one, otherwise the first picture |

### Audio

| | Example |
|---|---|
| `AudioCodec()` | `"mp3"`, `"aac"`, `"flac"` |
| `SampleRate()` | `44100` |
| `Channels()`, `ChannelMode()` | `2`, `"stereo"` |
| `AudioBitrate()`, `BitrateMode()` | `320000`, `"cbr"` |
| `IsLossless()`, `BitsPerSample()` | `true`, `24` |
| `Encoder()` | `"LAME3.100"` |

### Video

| | Example |
|---|---|
| `VideoCodec()` | `"h264"`, `"hevc"`, `"vp9"`, `"av1"` |
| `VideoWidth()`, `VideoHeight()`, `VideoDimensions()` | `1920`, `1080` |
| `VideoAspectRatio()` | `"16:9"` |
| `VideoRotation()` | `90` for a portrait phone video, whose width and height are given unrotated |
| `FrameRate()` | `29.97` |
| `VideoBitrate()` | `4500000` |

## Editing tags

MP3 and FLAC files can be changed:

```go
err := getid3.Edit("song.mp3").
	SetTitle("Bohemian Rhapsody").
	SetArtist("Queen").
	SetTrackNumber("11").
	SetArtwork(jpeg).
	Save()
```

There is a method for each of the tags above: `SetTitle`, `SetArtist`,
`SetAlbum`, `SetAlbumArtist`, `SetComposer`, `SetYear`, `SetGenres`,
`SetTrackNumber`, `SetDiscNumber`, `SetComment`, `SetLyrics`, `SetCopyright` and
`SetBPM`. `Set("mood", "calm")` stores any other tag, and `Remove("mood",
"comment")` removes tags.

- **Only what you change is changed.** Other tags, pictures and data are kept,
  even if this library does not understand them. The audio is copied byte for byte.
- **Every copy is updated.** If an MP3 has ID3v2, ID3v1 and APE tags, all of them
  get the new value. ID3v1 has room for only 30 characters.
- **Your file is safe.** `Save` writes a new file, reads it back to check it, and
  then swaps it in. If anything is wrong you get an error and the original stays as
  it was. This needs enough free space for a second copy.
- `SetArtwork` replaces the front cover and keeps other pictures. `RemoveArtwork`
  removes them all.

Files in other formats return `ErrCannotEdit`.

## Going further

**Every track.** `info.Audio`, `info.Video` and `info.Subtitles` list all
tracks, with their language and name. `info.Pictures` lists all pictures.

**Every tag.** `info.Tags` holds all tags under common names, each with one or
more values: `info.Tags.Get("replaygain_track_gain")`, `info.Tags["artist"]`.
Totals are there too, as `totaltracks` and `totaldiscs`. `info.TagsBySource`
keeps each tag format separate, under the names getID3 uses.

**Codec names** are the ones FFmpeg uses: `h264`, `aac`, `pcm_s16le`.

**Errors.** `ErrUnknownFormat` means the file is not a supported format.
`ErrMalformed` means it is, but no stream could be read; you still get whatever
was found. Smaller problems are listed in `Info.Warnings` with a nil error.

**Untrusted files.** Sizes in the file are checked before anything is
allocated, no single element over 64 MiB is loaded, and the work done per file
is bounded. The parsers are fuzz tested.

## Not supported

- Editing anything but MP3 and FLAC
- WMA/WMV, FLV, MPEG-PS and MPEG-TS
- Ogg files holding only Speex, FLAC or Theora
- Free-format MP3, and QuickTime files with a compressed index
- HE-AAC that does not declare itself, which is reported at half its sample rate

## Coming from laravel-getid3

The methods follow [laravel-getid3](https://github.com/Owen-oj/laravel-getid3)
without the `get` prefix: `getTitle()` is `Title()`. The exceptions:

| laravel-getid3 | getid3-go |
|---|---|
| `new GetId3($path)` | `getid3.AnalyzeFile(path)` |
| `GetId3::fromUploadedFile($file)` | `getid3.AnalyzeUpload(header)` |
| `GetId3::fromDiskAndPath($disk, $path)` | `getid3.Analyze(readerAt, size)` |
| `getFileFormat()`, `getMimeType()`, `getFileSize()`, `getBitrate()` | fields `Format`, `MIMEType`, `Size`, `Bitrate` |
| `getFileSizeForHumans()` | `SizeForHumans()` |
| `getPlaytimeSeconds()` | `Duration.Seconds()` |
| `getCopyrightInfo()` | `Copyright()` |
| `getArtwork()` | `base64.StdEncoding.EncodeToString(info.ArtworkData())` |
| `getMd5Data()`, `getSha1Data()`, `getEncoderOptions()` | not available |

`TrackNumber()` and `DiscNumber()` leave out the total: `"4"`, not `"4/12"`.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) before sending a pull request.

`go test ./...` needs nothing but Go. Test files are generated by
`testdata/generate.sh` (Docker), which also records what ffprobe reports.
`testdata/reference.php` records what getID3 reports. The tests compare against
both.

## Licence

[Mozilla Public License 2.0](LICENSE), one of the licences getID3 is offered
under. You can use this library in closed-source programs; changes to its own
files must stay under the MPL.
