// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Derived from getID3 (module.audio-video.riff.php, module.audio-video.quicktime.php and module.audio-video.matroska.php) by James Heinrich.

package getid3

import (
	"fmt"
	"strings"
)

// Codec names follow FFmpeg. Identifiers missing from these tables are
// reported as they appear in the file.

var losslessCodecs = map[string]bool{
	"flac": true, "alac": true, "truehd": true, "mlp": true, "tta": true, "wavpack": true,
}

func isLossless(codec string) bool {
	return losslessCodecs[codec] || strings.HasPrefix(codec, "pcm_") && codec != "pcm_alaw" && codec != "pcm_mulaw"
}

// setBits records the bit depth, which means nothing for lossy codecs.
func (a *AudioStream) setBits(bits int) {
	a.Lossless = isLossless(a.Codec)
	if a.Lossless && bits > 0 && bits <= 64 {
		a.BitsPerSample = bits
	}
}

func pcmCodec(float, bigEndian bool, bits int) string {
	kind, order := "s", "le"
	if float {
		kind = "f"
	}
	if bigEndian {
		order = "be"
	}
	if bits <= 8 {
		return "pcm_s8"
	}
	return fmt.Sprintf("pcm_%s%d%s", kind, bits, order)
}

// waveCodec names a WAVEFORMATEX format tag.
func waveCodec(tag, bits int) string {
	switch tag {
	case 1:
		if bits <= 8 {
			return "pcm_u8"
		}
		return pcmCodec(false, false, bits)
	case 3:
		return pcmCodec(true, false, bits)
	}
	if c, ok := waveCodecs[tag]; ok {
		return c
	}
	return fmt.Sprintf("0x%04X", tag)
}

var waveCodecs = map[int]string{
	0x0002: "adpcm_ms", 0x0006: "pcm_alaw", 0x0007: "pcm_mulaw", 0x0011: "adpcm_ima_wav", 0x0031: "gsm_ms",
	0x0050: "mp2", 0x0055: "mp3", 0x00FF: "aac", 0x0160: "wmav1", 0x0161: "wmav2", 0x0162: "wmapro",
	0x0163: "wmalossless", 0x1610: "aac", 0x2000: "ac3", 0x2001: "dts", 0x674F: "vorbis", 0xF1AC: "flac",
}

// fourCC names a video codec identifier from AVI, MP4 or a Matroska VfW track.
func fourCC(id string) string {
	if c, ok := fourCCs[strings.ToLower(id)]; ok {
		return c
	}
	return clean(strings.ToValidUTF8(id, "?"))
}

var fourCCs = map[string]string{
	"\x00\x00\x00\x00": "rawvideo", "dib ": "rawvideo", "raw ": "rawvideo", "2vuy": "rawvideo", "yuy2": "rawvideo", "i420": "rawvideo", "yv12": "rawvideo",
	"avc1": "h264", "avc3": "h264", "h264": "h264", "x264": "h264", "davc": "h264",
	"hvc1": "hevc", "hev1": "hevc", "hevc": "hevc", "h265": "hevc", "x265": "hevc", "dvh1": "hevc", "dvhe": "hevc",
	"vvc1": "vvc", "vvi1": "vvc", "av01": "av1", "vp08": "vp8", "vp80": "vp8", "vp09": "vp9", "vp90": "vp9",
	"mp4v": "mpeg4", "fmp4": "mpeg4", "xvid": "mpeg4", "divx": "mpeg4", "dx50": "mpeg4", "mp4s": "mpeg4", "m4s2": "mpeg4",
	"div3": "msmpeg4v3", "mp43": "msmpeg4v3", "mp42": "msmpeg4v2", "mpg1": "mpeg1video", "mpg2": "mpeg2video", "mpeg": "mpeg2video",
	"h263": "h263", "s263": "h263", "wmv1": "wmv1", "wmv2": "wmv2", "wmv3": "wmv3", "wvc1": "vc1", "vc-1": "vc1",
	"jpeg": "mjpeg", "mjpg": "mjpeg", "mjpa": "mjpeg", "mjpb": "mjpegb", "mjp2": "jpeg2000", "png ": "png",
	"apch": "prores", "apcn": "prores", "apcs": "prores", "apco": "prores", "ap4h": "prores", "ap4x": "prores",
	"dvc ": "dvvideo", "dvcp": "dvvideo", "dvsd": "dvvideo", "dv25": "dvvideo", "avdn": "dnxhd", "avdh": "dnxhd",
	"cvid": "cinepak", "ffv1": "ffv1", "hfyu": "huffyuv", "ffvh": "ffvhuff", "svq1": "svq1", "svq3": "svq3", "theo": "theora",
}
