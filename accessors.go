// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package getid3

import (
	"fmt"
	"time"
)

// The methods in this file answer common questions without indexing into the
// streams and tags. When a file does not have what is asked for they return a
// zero value. Those about audio and video describe the first such track; use
// Info.Audio and Info.Video to see the others.

func (i *Info) firstAudio() AudioStream {
	if len(i.Audio) == 0 {
		return AudioStream{}
	}
	return i.Audio[0]
}

func (i *Info) firstVideo() VideoStream {
	if len(i.Video) == 0 {
		return VideoStream{}
	}
	return i.Video[0]
}

// IsAudio reports whether the file has audio and no video.
func (i *Info) IsAudio() bool { return i.HasAudio() && !i.HasVideo() }

// IsVideo reports whether the file has video, with or without audio.
func (i *Info) IsVideo() bool { return i.HasVideo() }

// HasAudio reports whether there is an audio track.
func (i *Info) HasAudio() bool { return len(i.Audio) > 0 }

// HasVideo reports whether there is a video track. Cover art does not count.
func (i *Info) HasVideo() bool { return len(i.Video) > 0 }

// Playtime returns the duration as "3:45" or "1:02:03", or "" if it is not
// known.
func (i *Info) Playtime() string {
	if i.Duration <= 0 {
		return ""
	}
	s := int64(i.Duration.Round(time.Second) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// SizeForHumans returns the file size in a form like "4.20 MiB".
func (i *Info) SizeForHumans() string {
	if i.Size < 1024 {
		return fmt.Sprintf("%d B", i.Size)
	}
	size, unit := float64(i.Size)/1024, 0
	units := [...]string{"KiB", "MiB", "GiB", "TiB"}
	for size >= 1023.995 && unit < len(units)-1 { // would print as 1024.00
		size /= 1024
		unit++
	}
	return fmt.Sprintf("%.2f %s", size, units[unit])
}

// Title returns the title, or the file name if the file has none. Use
// Tags.Get("title") to tell the two apart.
func (i *Info) Title() string {
	if t := i.Tags.Get("title"); t != "" {
		return t
	}
	return i.Filename
}

// Artist returns the first artist. Tags["artist"] lists all of them.
func (i *Info) Artist() string { return i.Tags.Get("artist") }

// Album returns the album name.
func (i *Info) Album() string { return i.Tags.Get("album") }

// AlbumArtist returns the artist credited for the whole album.
func (i *Info) AlbumArtist() string { return i.Tags.Get("album_artist") }

// Composer returns the first composer.
func (i *Info) Composer() string { return i.Tags.Get("composer") }

// Year returns the four-digit year of release. Tags.Get("date") may be more
// precise.
func (i *Info) Year() string { return i.Tags.Get("year") }

// Genres returns every genre.
func (i *Info) Genres() []string { return i.Tags["genre"] }

// TrackNumber returns the position on the album, without the total, which is
// in Tags.Get("totaltracks").
func (i *Info) TrackNumber() string { return i.Tags.Get("track_number") }

// DiscNumber returns the position in a set of discs, without the total, which
// is in Tags.Get("totaldiscs").
func (i *Info) DiscNumber() string { return i.Tags.Get("disc_number") }

// Copyright returns the copyright notice.
func (i *Info) Copyright() string { return i.Tags.Get("copyright") }

// Comment returns the comment, or the description if there is no comment.
func (i *Info) Comment() string {
	if c := i.Tags.Get("comment"); c != "" {
		return c
	}
	return i.Tags.Get("description")
}

// Lyrics returns the embedded lyrics.
func (i *Info) Lyrics() string { return i.Tags.Get("lyrics") }

// BPM returns the tempo in beats per minute.
func (i *Info) BPM() string { return i.Tags.Get("bpm") }

// artwork returns the front cover, or the first picture if none is marked as
// such.
func (i *Info) artwork() Picture {
	for _, p := range i.Pictures {
		if p.Type == pictureTypes[3] {
			return p
		}
	}
	if len(i.Pictures) > 0 {
		return i.Pictures[0]
	}
	return Picture{}
}

// HasArtwork reports whether the file contains a picture.
func (i *Info) HasArtwork() bool { return len(i.Pictures) > 0 }

// ArtworkData returns the image file of the front cover, or of the first
// picture if there is no front cover.
func (i *Info) ArtworkData() []byte { return i.artwork().Data }

// ArtworkMIMEType returns the type of ArtworkData, such as "image/jpeg".
func (i *Info) ArtworkMIMEType() string { return i.artwork().MIMEType }

// AudioCodec returns the audio codec, such as "mp3", "aac" or "flac".
func (i *Info) AudioCodec() string { return i.firstAudio().Codec }

// SampleRate returns the number of audio samples per second.
func (i *Info) SampleRate() int { return i.firstAudio().SampleRate }

// AudioBitrate returns the bits per second of the audio track.
func (i *Info) AudioBitrate() int { return i.firstAudio().Bitrate }

// BitrateMode returns "cbr" or "vbr".
func (i *Info) BitrateMode() string { return i.firstAudio().BitrateMode }

// Channels returns the number of audio channels.
func (i *Info) Channels() int { return i.firstAudio().Channels }

// ChannelMode returns "mono" or "stereo", or "" for any other number of
// channels.
func (i *Info) ChannelMode() string {
	switch i.Channels() {
	case 1:
		return "mono"
	case 2:
		return "stereo"
	}
	return ""
}

// BitsPerSample returns the bit depth of lossless audio.
func (i *Info) BitsPerSample() int { return i.firstAudio().BitsPerSample }

// IsLossless reports whether the audio codec is lossless.
func (i *Info) IsLossless() bool { return i.firstAudio().Lossless }

// Encoder returns the software that encoded the audio, if it left its name.
func (i *Info) Encoder() string { return i.firstAudio().Encoder }

// VideoCodec returns the video codec, such as "h264", "hevc" or "vp9".
func (i *Info) VideoCodec() string { return i.firstVideo().Codec }

// VideoWidth returns the width in pixels, before any rotation.
func (i *Info) VideoWidth() int { return i.firstVideo().Width }

// VideoHeight returns the height in pixels, before any rotation.
func (i *Info) VideoHeight() int { return i.firstVideo().Height }

// VideoDimensions returns the width and height in pixels, before any rotation.
func (i *Info) VideoDimensions() (width, height int) { return i.VideoWidth(), i.VideoHeight() }

// FrameRate returns the average number of frames per second.
func (i *Info) FrameRate() float64 { return i.firstVideo().FrameRate }

// VideoBitrate returns the bits per second of the video track.
func (i *Info) VideoBitrate() int { return i.firstVideo().Bitrate }

// VideoRotation returns how many degrees clockwise the picture must be turned
// for display. Phones set this; at 90 and 270, width and height swap.
func (i *Info) VideoRotation() int { return i.firstVideo().Rotation }

// VideoAspectRatio returns the shape of the picture as "16:9", before any
// rotation.
func (i *Info) VideoAspectRatio() string {
	v := i.firstVideo()
	w, h := v.DisplayWidth, v.DisplayHeight
	if w <= 0 || h <= 0 {
		w, h = v.Width, v.Height
	}
	if w <= 0 || h <= 0 {
		return ""
	}
	a, b := w, h
	for b != 0 {
		a, b = b, a%b
	}
	return fmt.Sprintf("%d:%d", w/a, h/a)
}
