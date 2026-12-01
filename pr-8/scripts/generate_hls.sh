#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

DURATION="${1:-20}"
SOURCE="${2:-}"

mkdir -p hls

if [[ -z "$SOURCE" ]]; then
  WORKDIR="$(mktemp -d)"
  trap 'rm -rf "$WORKDIR"' EXIT
  SOURCE="$WORKDIR/test.mp4"
  echo "==> Генерую тестовий кліп ${DURATION}s у $SOURCE"
  ffmpeg -hide_banner -loglevel error -y \
    -f lavfi -i "testsrc2=size=1280x720:rate=30" \
    -f lavfi -i "sine=frequency=440:sample_rate=48000" \
    -t "$DURATION" -c:v libx264 -preset veryfast -b:v 900k -pix_fmt yuv420p \
    -g 120 -keyint_min 120 -sc_threshold 0 \
    -c:a aac -b:a 96k -shortest "$SOURCE"
fi

echo "==> Розбиваю $SOURCE на HLS (сегменти по 4 с)"
rm -f hls/segment_*.ts hls/playlist.m3u8
ffmpeg -hide_banner -loglevel error -y -i "$SOURCE" \
  -c:v copy -c:a copy \
  -hls_time 4 -hls_list_size 0 -hls_playlist_type vod \
  -hls_segment_filename "hls/segment_%03d.ts" \
  hls/playlist.m3u8

echo "==> Готово:"
ls -lh hls/
