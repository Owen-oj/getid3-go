#!/usr/bin/env bash
# Regenerates the media files in this directory with ffmpeg in Docker, plus
# ffprobe's view of each one (testdata/ffprobe/*.json). The results are
# committed, so you only need this to add or change a sample.
set -euo pipefail
cd "$(dirname "$0")"
IMAGE=${IMAGE:-linuxserver/ffmpeg@sha256:b29672f46e7000720b90989f317688b01e815c395ebc1c1e82ebcecc95defa61}
host=$(pwd -W 2>/dev/null || pwd)

if [ "${1:-}" != inside ]; then
  MSYS_NO_PATHCONV=1 exec docker run --rm -v "$host:/t" --entrypoint bash "$IMAGE" /t/generate.sh inside
fi

ff() { ffmpeg -hide_banner -loglevel error -nostdin -y "$@"; }
A=(-f lavfi -i "sine=frequency=440:sample_rate=44100:duration=1")
A2=(-f lavfi -i "sine=frequency=880:sample_rate=48000:duration=1")
V=(-f lavfi -i "testsrc=size=160x120:rate=25:duration=1")
BE=(-fflags +bitexact -flags:v +bitexact -flags:a +bitexact)
TAGS=(-metadata "title=Café ☕ Title" -metadata "artist=The Artist" -metadata "album=An Album"
      -metadata "genre=Rock" -metadata "track=3/12" -metadata "date=2024" -metadata "comment=A comment")
H264=(-c:v libx264 -preset veryfast -crf 40 -pix_fmt yuv420p)

ff -f lavfi -i "testsrc=size=32x32:rate=1:duration=1" -frames:v 1 cover.png
COVER=(-i cover.png)
PIC=(-map 0:a -map 1:v -c:v copy -disposition:v attached_pic -metadata:s:v title=Front -metadata:s:v "comment=Cover (front)")

# MP3
ff "${A[@]}" "${COVER[@]}" "${PIC[@]}" -c:a libmp3lame -b:a 128k -ac 2 "${TAGS[@]}" -id3v2_version 3 -write_id3v1 1 mp3_cbr.mp3
ff "${A[@]}" -c:a libmp3lame -q:a 4 "${TAGS[@]}" -id3v2_version 4 mp3_vbr.mp3
ff -f lavfi -i "aevalsrc='if(lt(t,1),0,random(0)*sin(2000*t))':s=44100:d=3" -c:a libmp3lame -q:a 6 -write_xing 0 -id3v2_version 0 mp3_vbr_noxing.mp3
ff -f lavfi -i "sine=frequency=440:sample_rate=22050:duration=1" -c:a libmp3lame -b:a 32k -ac 1 -id3v2_version 0 mp3_mpeg2_mono.mp3

# FLAC, Ogg
ff "${A[@]}" "${COVER[@]}" "${PIC[@]}" -c:a flac "${TAGS[@]}" "${BE[@]}" flac.flac
ff "${A[@]}" -c:a libvorbis -q:a 2 -ac 2 "${TAGS[@]}" vorbis.ogg
ff "${A2[@]}" -c:a libopus -b:a 32k "${TAGS[@]}" opus.opus

# RIFF
ff "${A[@]}" -c:a pcm_s16le -ar 8000 "${TAGS[@]}" "${BE[@]}" wav.wav
ff "${A[@]}" -c:a pcm_s24le -ar 8000 -ac 2 -rf64 always wav_rf64.wav
ff "${V[@]}" "${A[@]}" -c:v mpeg4 -q:v 20 -c:a libmp3lame -b:a 64k "${TAGS[@]}" avi.avi

# AAC, MP4 family
ff "${A[@]}" -c:a aac -b:a 64k aac.aac
ff "${A[@]}" "${COVER[@]}" "${PIC[@]}" -c:a aac -b:a 64k "${TAGS[@]}" m4a.m4a
ff "${A[@]}" -c:a alac m4a_alac.m4a
ff "${V[@]}" "${A[@]}" "${H264[@]}" -c:a aac -b:a 64k "${TAGS[@]}" mp4_moov_end.mp4
ff "${V[@]}" "${A[@]}" "${H264[@]}" -c:a aac -b:a 64k -movflags +faststart mp4_faststart.mp4
ff "${V[@]}" "${A[@]}" "${H264[@]}" -g 10 -c:a aac -b:a 64k -movflags frag_keyframe+empty_moov+default_base_moof mp4_fragmented.mp4
ff -display_rotation 270 -i mp4_faststart.mp4 -c copy mp4_rotated.mp4
ff "${V[@]}" "${A[@]}" -c:v libx265 -x265-params log-level=error -preset ultrafast -crf 40 -pix_fmt yuv420p -tag:v hvc1 -c:a pcm_s16le -ar 8000 mov_hevc_pcm.mov
printf '1\n00:00:00,000 --> 00:00:00,900\nHello\n' > sub.srt
ff "${V[@]}" "${A[@]}" "${A2[@]}" -i sub.srt -map 0 -map 1 -map 2 -map 3 "${H264[@]}" -c:a aac -b:a 48k -c:s mov_text \
  -metadata:s:a:0 language=eng -metadata:s:a:1 language=fra -metadata:s:s:0 language=deu mp4_multi.mp4

# Matroska, WebM
ff "${V[@]}" "${A[@]}" "${A2[@]}" -i sub.srt -map 0 -map 1 -map 2 -map 3 "${H264[@]}" -c:a:0 aac -b:a:0 48k -c:a:1 flac -c:s srt \
  -metadata:s:a:0 language=eng -metadata:s:a:1 language=fra -metadata:s:s:0 language=deu "${TAGS[@]}" \
  -attach cover.png -metadata:s:t mimetype=image/png -metadata:s:t filename=cover.png mkv.mkv
ff "${V[@]}" "${A2[@]}" -c:v libvpx-vp9 -b:v 50k -deadline realtime -c:a libopus -b:a 32k "${TAGS[@]}" webm.webm
ffmpeg -hide_banner -loglevel error -nostdin "${V[@]}" "${A2[@]}" -c:v libvpx -b:v 50k -deadline realtime -c:a libopus -b:a 32k \
  -cluster_time_limit 200 -f webm - | cat > webm_no_duration.webm

rm sub.srt
mkdir -p ffprobe
for f in *.*; do
  case $f in *.sh|*.php|*.json|*.png) continue;; esac
  ffprobe -v error -of json -show_format -show_streams "$f" > "ffprobe/$f.json"
done
